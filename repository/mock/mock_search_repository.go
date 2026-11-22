package mock_repository

import (
	"context"

	"multi-tenant-hybrid-search/domain"
)

// MockSearchPort records the last call to each method and returns its canned results.
// Semantic and Keyword have separate result slices so a hybrid test can give the two halves
// different rankings; Err is returned by both.
type MockSearchPort struct {
	Calls   int // total calls across both methods
	Scope   string
	Limit   int // last Semantic limit
	Vector  []float32
	Results []domain.SearchResult // returned by Semantic

	KeywordCalls   int
	KeywordQuery   string
	KeywordLimit   int
	KeywordResults []domain.SearchResult

	Err error
}

func (m *MockSearchPort) Semantic(_ context.Context, scope string, v []float32, limit int) ([]domain.SearchResult, error) {
	m.Calls++
	m.Scope, m.Vector, m.Limit = scope, v, limit
	return m.Results, m.Err
}

func (m *MockSearchPort) Keyword(_ context.Context, scope string, query string, limit int) ([]domain.SearchResult, error) {
	m.Calls++
	m.KeywordCalls++
	m.Scope, m.KeywordQuery, m.KeywordLimit = scope, query, limit
	return m.KeywordResults, m.Err
}
