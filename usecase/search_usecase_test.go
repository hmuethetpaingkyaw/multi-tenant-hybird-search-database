package usecase

import (
	"context"
	"errors"
	"math"
	"slices"
	"testing"

	"multi-tenant-hybrid-search/api/ollama/mock"
	"multi-tenant-hybrid-search/apperror"
	"multi-tenant-hybrid-search/constants"
	"multi-tenant-hybrid-search/domain"
	"multi-tenant-hybrid-search/repository/mock"
)

func TestSearchLimitDefaultsClampAndScope(t *testing.T) {
	big := 1000
	for _, c := range []struct {
		limit *int
		want  int
	}{{nil, 10}, {&big, 100}} {
		r := &mock_repository.MockSearchPort{}
		res, err := NewSearchUsecase(r, &mock_ollama.Fake{}).Semantic(context.Background(), ident, "recover account", c.limit)
		if err != nil || r.Limit != c.want || r.Scope != ident.TenantID || len(r.Vector) != constants.EmbeddingDimensions {
			t.Errorf("limit %v: repo limit=%d scope=%q vec=%d err=%v", c.limit, r.Limit, r.Scope, len(r.Vector), err)
		}
		if res == nil {
			t.Error("result must be a non-nil empty slice")
		}
	}
}

func TestSearchRejectsLimitBelowOneWithoutTouchingDependencies(t *testing.T) {
	zero := 0
	r, f := &mock_repository.MockSearchPort{}, &mock_ollama.Fake{}
	_, err := NewSearchUsecase(r, f).Semantic(context.Background(), ident, "q", &zero)
	if !errors.Is(err, apperror.ErrValidation) || err.Error() != constants.MsgLimitInvalid {
		t.Errorf("err = %v", err)
	}
	if r.Calls != 0 || f.Calls != 0 {
		t.Errorf("dependencies called (repo %d, embedder %d)", r.Calls, f.Calls)
	}
}

func TestSearchEmbeddingFailureIsUnavailableAndSkipsDatabase(t *testing.T) {
	r := &mock_repository.MockSearchPort{}
	_, err := NewSearchUsecase(r, &mock_ollama.Fake{Err: errors.New("down")}).Semantic(context.Background(), ident, "q", nil)
	if !errors.Is(err, apperror.ErrEmbeddingUnavailable) {
		t.Errorf("err = %v", err)
	}
	if r.Calls != 0 {
		t.Error("repository must not be called when embedding fails")
	}
}

func TestSearchPassesResultsThrough(t *testing.T) {
	r := &mock_repository.MockSearchPort{Results: []domain.SearchResult{{DocumentID: "d", Title: "t", Score: 0.9}}}
	res, err := NewSearchUsecase(r, &mock_ollama.Fake{}).Semantic(context.Background(), ident, "q", nil)
	if err != nil || len(res) != 1 || res[0].DocumentID != "d" {
		t.Errorf("res=%+v err=%v", res, err)
	}
}

// ---- Phase 5: keyword and hybrid ----

func res(id, title string) domain.SearchResult {
	return domain.SearchResult{DocumentID: id, Title: title}
}

func ids(rs []domain.SearchResult) []string {
	out := make([]string, len(rs))
	for i, r := range rs {
		out[i] = r.DocumentID
	}
	return out
}

func TestKeywordSearchNeverCallsTheEmbedder(t *testing.T) {
	r := &mock_repository.MockSearchPort{KeywordResults: []domain.SearchResult{res("d1", "Account Recovery Guide")}}
	f := &mock_ollama.Fake{Err: errors.New("ollama down")}
	got, err := NewSearchUsecase(r, f).Keyword(context.Background(), ident, "account recovery", nil)
	if err != nil {
		t.Fatalf("keyword search must survive an embedding outage: %v", err)
	}
	if f.Calls != 0 {
		t.Errorf("embedder called %d times, want 0", f.Calls)
	}
	if len(got) != 1 || got[0].DocumentID != "d1" {
		t.Errorf("results = %+v", got)
	}
	if r.KeywordQuery != "account recovery" || r.Scope != ident.TenantID {
		t.Errorf("port got query=%q scope=%q", r.KeywordQuery, r.Scope)
	}
}

func TestKeywordSearchLimitDefaultsClampsAndRejects(t *testing.T) {
	big, zero := 1000, 0
	for _, c := range []struct {
		limit *int
		want  int
	}{{nil, constants.DefaultSearchLimit}, {&big, constants.MaxSearchLimit}} {
		r := &mock_repository.MockSearchPort{}
		got, err := NewSearchUsecase(r, &mock_ollama.Fake{}).Keyword(context.Background(), ident, "q", c.limit)
		if err != nil || r.KeywordLimit != c.want {
			t.Errorf("limit %v: port limit=%d err=%v", c.limit, r.KeywordLimit, err)
		}
		if got == nil {
			t.Error("result must be a non-nil empty slice")
		}
	}
	r := &mock_repository.MockSearchPort{}
	_, err := NewSearchUsecase(r, &mock_ollama.Fake{}).Keyword(context.Background(), ident, "q", &zero)
	if !errors.Is(err, apperror.ErrValidation) || r.Calls != 0 {
		t.Errorf("limit 0: err=%v calls=%d", err, r.Calls)
	}
}

// A document found by both halves must appear once, scoring the sum of both reciprocal ranks, and
// outrank documents that only one half found.
func TestHybridFusesRanksDeduplicatesAndOrders(t *testing.T) {
	r := &mock_repository.MockSearchPort{
		KeywordResults: []domain.SearchResult{res("both", "Both"), res("kw", "Keyword only")},
		Results:        []domain.SearchResult{res("sem", "Semantic only"), res("both", "Both")},
	}
	got, err := NewSearchUsecase(r, &mock_ollama.Fake{}).Hybrid(context.Background(), ident, "account", nil)
	if err != nil {
		t.Fatal(err)
	}
	// both: rank 1 keyword + rank 2 semantic. sem: rank 1 semantic (1/61). kw: rank 2 keyword (1/62).
	// So the single-list document ranked 1st outranks the single-list document ranked 2nd.
	if want := []string{"both", "sem", "kw"}; !slices.Equal(ids(got), want) {
		t.Fatalf("order = %v, want %v", ids(got), want)
	}
	wantScores := []float64{1.0/61 + 1.0/62, 1.0 / 61, 1.0 / 62}
	for i, w := range wantScores {
		if math.Abs(got[i].Score-w) > 1e-12 {
			t.Errorf("%s score = %v, want %v", got[i].DocumentID, got[i].Score, w)
		}
	}
	if got[0].Title != "Both" {
		t.Errorf("title lost in fusion: %+v", got[0])
	}
}

func TestHybridBreaksScoreTiesByDocumentIDDeterministically(t *testing.T) {
	// Two documents at rank 1 of one list each: identical RRF scores, so the id decides.
	r := &mock_repository.MockSearchPort{
		KeywordResults: []domain.SearchResult{res("zzz", "Z")},
		Results:        []domain.SearchResult{res("aaa", "A")},
	}
	for i := 0; i < 20; i++ {
		got, err := NewSearchUsecase(r, &mock_ollama.Fake{}).Hybrid(context.Background(), ident, "q", nil)
		if err != nil {
			t.Fatal(err)
		}
		if want := []string{"aaa", "zzz"}; !slices.Equal(ids(got), want) {
			t.Fatalf("run %d: order = %v, want %v", i, ids(got), want)
		}
		if got[0].Score != got[1].Score {
			t.Fatalf("expected tied scores, got %v and %v", got[0].Score, got[1].Score)
		}
	}
}

func TestHybridEmbeddingFailureSkipsBothSearches(t *testing.T) {
	r := &mock_repository.MockSearchPort{}
	f := &mock_ollama.Fake{Err: errors.New("ollama down")}
	_, err := NewSearchUsecase(r, f).Hybrid(context.Background(), ident, "q", nil)
	if !errors.Is(err, apperror.ErrEmbeddingUnavailable) {
		t.Errorf("err = %v, want ErrEmbeddingUnavailable", err)
	}
	if r.Calls != 0 {
		t.Errorf("database was queried %d times despite the embedding failure", r.Calls)
	}
}

func TestHybridRejectsBadLimitBeforeEmbedding(t *testing.T) {
	zero := 0
	r, f := &mock_repository.MockSearchPort{}, &mock_ollama.Fake{}
	_, err := NewSearchUsecase(r, f).Hybrid(context.Background(), ident, "q", &zero)
	if !errors.Is(err, apperror.ErrValidation) || err.Error() != constants.MsgLimitInvalid {
		t.Errorf("err = %v", err)
	}
	if r.Calls != 0 || f.Calls != 0 {
		t.Errorf("dependencies called (repo %d, embedder %d)", r.Calls, f.Calls)
	}
}

// Each half must fetch at least its top-K, and more when the caller asks for more, so a large limit
// is not silently capped at the top-K default.
func TestHybridFetchTopKGrowsWithLimit(t *testing.T) {
	for _, c := range []struct{ limit, want int }{{5, constants.KeywordTopK}, {100, 100}} {
		r := &mock_repository.MockSearchPort{}
		l := c.limit
		if _, err := NewSearchUsecase(r, &mock_ollama.Fake{}).Hybrid(context.Background(), ident, "q", &l); err != nil {
			t.Fatal(err)
		}
		if r.KeywordLimit != c.want || r.Limit != c.want {
			t.Errorf("limit %d: fetched keyword=%d semantic=%d, want %d", c.limit, r.KeywordLimit, r.Limit, c.want)
		}
	}
}

func TestHybridTruncatesToLimitAndIsNeverNil(t *testing.T) {
	r := &mock_repository.MockSearchPort{
		KeywordResults: []domain.SearchResult{res("a", "A"), res("b", "B"), res("c", "C")},
		Results:        []domain.SearchResult{res("d", "D")},
	}
	two := 2
	got, err := NewSearchUsecase(r, &mock_ollama.Fake{}).Hybrid(context.Background(), ident, "q", &two)
	if err != nil || len(got) != 2 {
		t.Errorf("got %d results, want 2 (err=%v)", len(got), err)
	}
	empty := &mock_repository.MockSearchPort{}
	got, err = NewSearchUsecase(empty, &mock_ollama.Fake{}).Hybrid(context.Background(), ident, "q", nil)
	if err != nil || got == nil || len(got) != 0 {
		t.Errorf("empty hybrid = %v err=%v, want non-nil empty", got, err)
	}
}

func TestHybridPropagatesSearchErrors(t *testing.T) {
	boom := errors.New("db down")
	r := &mock_repository.MockSearchPort{Err: boom}
	if _, err := NewSearchUsecase(r, &mock_ollama.Fake{}).Hybrid(context.Background(), ident, "q", nil); !errors.Is(err, boom) {
		t.Errorf("err = %v, want %v", err, boom)
	}
}
