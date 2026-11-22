-- BM25 keyword index for ParadeDB pg_search (Phase 5). Covers title and content; `id` is the index's
-- unique key column and is what `@@@` and paradedb.score() are applied to.
--
-- No `key_field` option: it is deprecated and a no-op as of pg_search 0.26.0 (passing it logs a WARNING).
--
-- One global index, like the HNSW one. Tenant isolation still comes from RLS, but unlike HNSW the RLS
-- predicate is pushed *into* the scan as a Tantivy `always_filters` heap filter, so top-N keyword searches
-- cannot be starved by another tenant's better-scoring rows. No iterative-scan equivalent is needed.
CREATE INDEX documents_bm25_idx ON documents USING bm25 (id, title, content);
