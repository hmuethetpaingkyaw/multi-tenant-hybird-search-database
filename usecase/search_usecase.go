package usecase

import (
	"context"
	"errors"
	"sort"

	"multi-tenant-hybrid-search/api/ollama"
	"multi-tenant-hybrid-search/apperror"
	"multi-tenant-hybrid-search/constants"
	"multi-tenant-hybrid-search/domain"
	"multi-tenant-hybrid-search/repository"
)

type SearchUsecase struct {
	searchPort repository.SearchPort
	embedder   ollama.EmbedderPort
}

func NewSearchUsecase(searchPort repository.SearchPort, embedder ollama.EmbedderPort) *SearchUsecase {
	return &SearchUsecase{searchPort: searchPort, embedder: embedder}
}

// Semantic finds the caller's documents closest in meaning to query. The query is embedded before any
// database transaction opens; embedding failures are reported as apperror.ErrEmbeddingUnavailable.
// A nil limit means the default; a limit above the maximum is clamped.
func (u *SearchUsecase) Semantic(ctx context.Context, id domain.Identity, query string, limit *int) ([]domain.SearchResult, error) {
	l := constants.DefaultSearchLimit
	if limit != nil {
		if *limit < 1 {
			return nil, apperror.NewValidationError("%s", constants.MsgLimitInvalid)
		}
		l = min(*limit, constants.MaxSearchLimit)
	}
	vec, err := u.embedder.EmbedQuery(ctx, query)
	if err != nil {
		if !errors.Is(err, apperror.ErrEmbeddingUnavailable) {
			err = apperror.Unavailable(err)
		}
		return nil, err
	}
	res, err := u.searchPort.Semantic(ctx, id.TenantID, vec, l)
	if err != nil {
		return nil, err
	}
	if res == nil {
		res = []domain.SearchResult{}
	}
	return res, nil
}

// resolveLimit turns the optional request limit into the effective one: absent means the default,
// below 1 is a validation error, above the maximum is clamped.
func resolveLimit(limit *int) (int, error) {
	if limit == nil {
		return constants.DefaultSearchLimit, nil
	}
	if *limit < 1 {
		return 0, apperror.NewValidationError("%s", constants.MsgLimitInvalid)
	}
	return min(*limit, constants.MaxSearchLimit), nil
}

// Keyword finds the caller's documents by BM25 relevance over title and content. It never calls the
// embedder, so keyword search keeps working while the embedding service is down.
func (u *SearchUsecase) Keyword(ctx context.Context, id domain.Identity, query string, limit *int) ([]domain.SearchResult, error) {
	l, err := resolveLimit(limit)
	if err != nil {
		return nil, err
	}
	res, err := u.searchPort.Keyword(ctx, id.TenantID, query, l)
	if err != nil {
		return nil, err
	}
	if res == nil {
		res = []domain.SearchResult{}
	}
	return res, nil
}

// Hybrid runs the keyword and semantic searches and fuses their rankings with RRF.
//
// The query is embedded before either search runs, so an embedding outage returns 503 without costing
// any database work. Each half fetches max(top-K, limit) rows so a large limit is not capped by the
// top-K defaults. Failures of either search propagate; there is no partial, silently degraded result.
func (u *SearchUsecase) Hybrid(ctx context.Context, id domain.Identity, query string, limit *int) ([]domain.SearchResult, error) {
	l, err := resolveLimit(limit)
	if err != nil {
		return nil, err
	}
	vec, err := u.embedder.EmbedQuery(ctx, query)
	if err != nil {
		if !errors.Is(err, apperror.ErrEmbeddingUnavailable) {
			err = apperror.Unavailable(err)
		}
		return nil, err
	}
	keyword, err := u.searchPort.Keyword(ctx, id.TenantID, query, max(constants.KeywordTopK, l))
	if err != nil {
		return nil, err
	}
	semantic, err := u.searchPort.Semantic(ctx, id.TenantID, vec, max(constants.SemanticTopK, l))
	if err != nil {
		return nil, err
	}
	return rrfFuse([][]domain.SearchResult{keyword, semantic}, constants.RRFK, l), nil
}

// rrfFuse merges ranked lists by Reciprocal Rank Fusion: a document scores 1/(k+rank) for every list it
// appears in, ranks being 1-based, and the contributions are summed. A document missing from a list
// contributes nothing for it, so appearing in both lists beats appearing in one.
//
// Documents are deduplicated by id. Ties break on document id so the order is deterministic.
// The result is never nil and holds at most limit entries.
func rrfFuse(lists [][]domain.SearchResult, k, limit int) []domain.SearchResult {
	type fused struct {
		result domain.SearchResult
		score  float64
	}
	byID := make(map[string]*fused)
	order := make([]*fused, 0)
	for _, list := range lists {
		for i, r := range list {
			f, seen := byID[r.DocumentID]
			if !seen {
				f = &fused{result: r}
				byID[r.DocumentID] = f
				order = append(order, f)
			}
			f.score += 1 / float64(k+i+1)
		}
	}
	out := make([]domain.SearchResult, 0, len(order))
	for _, f := range order {
		r := f.result
		r.Score = f.score
		out = append(out, r)
	}
	sort.SliceStable(out, func(i, j int) bool {
		if out[i].Score != out[j].Score {
			return out[i].Score > out[j].Score
		}
		return out[i].DocumentID < out[j].DocumentID
	})
	if len(out) > limit {
		out = out[:limit]
	}
	return out
}
