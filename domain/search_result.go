package domain

// SearchResult is one matching document. Higher Score is always better, but its scale depends on the
// search that produced it: cosine similarity in 0..1 (semantic), an unbounded BM25 relevance score
// (keyword), or a small Reciprocal Rank Fusion score such as 0.0325 (hybrid). Scores from different
// searches are not comparable.
type SearchResult struct {
	DocumentID string
	Title      string
	Score      float64
}
