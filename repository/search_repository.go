package repository

import (
	"context"
	"multi-tenant-hybrid-search/domain"
	"multi-tenant-hybrid-search/driver/db"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

// SearchPort runs searches under the caller's tenant context (scopeTenantID).
// Implementations must not add their own tenant filters.
type SearchPort interface {
	Semantic(ctx context.Context, scopeTenantID string, queryVector []float32, limit int) ([]domain.SearchResult, error)
	Keyword(ctx context.Context, scopeTenantID string, query string, limit int) ([]domain.SearchResult, error)
}

// SearchRepository implements SearchPort. Tenant isolation comes from RLS on both tables.
type SearchRepository struct{ pool *pgxpool.Pool }

func NewSearchRepository(pool *pgxpool.Pool) SearchPort { return &SearchRepository{pool: pool} }

// SemanticSQL finds the nearest chunks first (so the HNSW index can serve the ORDER BY ... LIMIT),
// then joins documents for titles. relaxed_order iterative scans may return slightly out-of-order
// rows, hence the final ORDER BY on distance.
const SemanticSQL = `
WITH nearest AS MATERIALIZED (
    SELECT e.document_id, e.embedding <=> $1::vector AS distance
    FROM document_embeddings e
    ORDER BY e.embedding <=> $1::vector
    LIMIT $2
)
SELECT d.id::text, d.title, 1 - n.distance
FROM nearest n JOIN documents d ON d.id = n.document_id
ORDER BY n.distance, d.id`

func (r *SearchRepository) Semantic(ctx context.Context, scope string, queryVector []float32, limit int) ([]domain.SearchResult, error) {
	out := []domain.SearchResult{}
	err := db.WithTenantTx(ctx, r.pool, scope, func(tx pgx.Tx) error {
		// With a global HNSW index and RLS filtering afterwards, a plain index scan stops after
		// hnsw.ef_search candidates, which can all belong to other tenants. Iterative scan keeps going.
		if _, err := tx.Exec(ctx, `SELECT set_config('hnsw.iterative_scan', 'relaxed_order', true)`); err != nil {
			return err
		}
		rows, err := tx.Query(ctx, SemanticSQL, vectorLiteral(queryVector), limit)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var res domain.SearchResult
			if err := rows.Scan(&res.DocumentID, &res.Title, &res.Score); err != nil {
				return err
			}
			out = append(out, res)
		}
		return rows.Err()
	})
	if err != nil {
		return nil, err
	}
	return out, nil
}

// KeywordSQL ranks documents by BM25 over title and content.
//
// The query text is bound as a parameter to paradedb.match, never interpolated into an `@@@ '<text>'`
// string: that form parses its right-hand side as query DSL, so "title:x" would target a field and
// ordinary input such as "account AND OR (" would raise a parse ERROR. paradedb.match treats the text as
// plain terms and simply matches nothing when it tokenizes to nothing.
//
// `should` is an OR across the two fields, so a document matching both scores higher than one matching
// either. No tenant predicate: RLS supplies it, and pg_search pushes it into the scan (see migration 6).
const KeywordSQL = `
SELECT d.id::text, d.title, paradedb.score(d.id)
FROM documents d
WHERE d.id @@@ paradedb.boolean(should => ARRAY[
    paradedb.match('title', $1),
    paradedb.match('content', $1)
])
ORDER BY paradedb.score(d.id) DESC, d.id
LIMIT $2`

func (r *SearchRepository) Keyword(ctx context.Context, scope string, query string, limit int) ([]domain.SearchResult, error) {
	out := []domain.SearchResult{}
	err := db.WithTenantTx(ctx, r.pool, scope, func(tx pgx.Tx) error {
		rows, err := tx.Query(ctx, KeywordSQL, query, limit)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var res domain.SearchResult
			if err := rows.Scan(&res.DocumentID, &res.Title, &res.Score); err != nil {
				return err
			}
			out = append(out, res)
		}
		return rows.Err()
	})
	if err != nil {
		return nil, err
	}
	return out, nil
}
