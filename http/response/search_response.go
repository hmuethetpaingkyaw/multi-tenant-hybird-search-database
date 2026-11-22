package response

import "multi-tenant-hybrid-search/domain"

type SearchResultDTO struct {
	DocumentID string  `json:"document_id" example:"3f8a1c52-7d0e-4b8e-9a53-2c1d5e6f7a80"`
	Title      string  `json:"title" example:"Account Recovery Guide"`
	Score      float64 `json:"score" example:"0.83"`
}

type SearchResponse struct {
	Results []SearchResultDTO `json:"results"`
	Total   int               `json:"total" example:"1"`
}

// ToSearchResponse never returns a nil Results slice, so no matches is [] and not null.
func ToSearchResponse(results []domain.SearchResult) SearchResponse {
	items := make([]SearchResultDTO, 0, len(results))
	for _, r := range results {
		items = append(items, SearchResultDTO{DocumentID: r.DocumentID, Title: r.Title, Score: r.Score})
	}
	return SearchResponse{Results: items, Total: len(items)}
}
