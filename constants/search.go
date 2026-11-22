package constants

const (
	DefaultSearchLimit = 10
	MaxSearchLimit     = 100
	MaxQueryChars      = 2000
)

// Reciprocal Rank Fusion tuning for hybrid search (Phase 5). These are the single place to change the
// ranking; they are deliberately not environment variables.
//
// RRFK damps the influence of top ranks: score(d) = sum over the lists containing d of 1/(RRFK + rank(d)),
// with rank 1-based. KeywordTopK and SemanticTopK are how many rows each half fetches before fusion;
// the caller's limit raises them when it is larger, so a big limit is never silently capped.
const (
	RRFK         = 60
	KeywordTopK  = 20
	SemanticTopK = 20
)
