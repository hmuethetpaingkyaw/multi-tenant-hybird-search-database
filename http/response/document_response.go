// Package response holds the HTTP response bodies (DTOs) and their converters.
package response

import (
	"time"

	"multi-tenant-hybrid-search/domain"
)

type DocumentDTO struct {
	ID        string    `json:"id" example:"3f8a1c52-7d0e-4b8e-9a53-2c1d5e6f7a80"`
	Title     string    `json:"title" example:"Account Recovery Guide"`
	Content   string    `json:"content" example:"If you forgot your password, reset it by email."`
	CreatedAt time.Time `json:"created_at" example:"2026-01-15T10:30:00Z"`
	UpdatedAt time.Time `json:"updated_at" example:"2026-01-15T10:30:00Z"`
}

type DocumentSummaryDTO struct {
	ID        string    `json:"id" example:"3f8a1c52-7d0e-4b8e-9a53-2c1d5e6f7a80"`
	Title     string    `json:"title" example:"Account Recovery Guide"`
	CreatedAt time.Time `json:"created_at" example:"2026-01-15T10:30:00Z"`
	UpdatedAt time.Time `json:"updated_at" example:"2026-01-15T10:30:00Z"`
}

// DocumentListResponse is one page of summaries with the effective paging values.
type DocumentListResponse struct {
	Documents []DocumentSummaryDTO `json:"documents"`
	Limit     int                  `json:"limit" example:"20"`
	Offset    int                  `json:"offset" example:"0"`
}

func ToDocumentDTO(d domain.Document) DocumentDTO {
	return DocumentDTO{ID: d.ID, Title: d.Title, Content: d.Content, CreatedAt: d.CreatedAt, UpdatedAt: d.UpdatedAt}
}

// ToDocumentListResponse never returns a nil Documents slice, so an empty page is [] and not null.
func ToDocumentListResponse(docs []domain.DocumentSummary, limit, offset int) DocumentListResponse {
	items := make([]DocumentSummaryDTO, 0, len(docs))
	for _, d := range docs {
		items = append(items, DocumentSummaryDTO{ID: d.ID, Title: d.Title, CreatedAt: d.CreatedAt, UpdatedAt: d.UpdatedAt})
	}
	return DocumentListResponse{Documents: items, Limit: limit, Offset: offset}
}
