package tests

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"multi-tenant-hybrid-search/api/ollama/mock"
	"multi-tenant-hybrid-search/driver/auth"
	"multi-tenant-hybrid-search/tests/testenv"
)

func idOf(rs []string, want string) bool {
	for _, r := range rs {
		if r == want {
			return true
		}
	}
	return false
}

// Fusion must lift a document that one half ranks highly even when the other half ranks it poorly,
// and a document found by both halves must outrank one found by only a single half.
func TestHybridSearchFusesBothHalves(t *testing.T) {
	e := testenv.Get(t)
	ctx := context.Background()
	testenv.ResetTenants(t, e)
	f := &mock_ollama.Fake{}

	// "both" shares wording with the query, so BM25 and the bag-of-words embedder both rank it first.
	both := mustCreate(t, e, f, testenv.TenA, "Account Recovery Guide", "recover your account password reset")
	// "keywordOnly" repeats a rare query term, so BM25 finds it; its wording is otherwise unrelated.
	keywordOnly := mustCreate(t, e, f, testenv.TenA, "Zarquon audit log", "zarquon zarquon zarquon")
	// Pure noise: neither half should rank it near the top.
	mustCreate(t, e, f, testenv.TenA, "Office parking policy", "where employees may park their cars")

	svc := searchSvc(e, e.App, f)
	res, err := svc.Hybrid(ctx, testenv.Ident(testenv.TenA), "recover account password zarquon", nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(res) == 0 {
		t.Fatal("no hybrid results")
	}
	got := make([]string, len(res))
	for i, r := range res {
		got[i] = r.DocumentID
	}
	if !idOf(got, both.ID) || !idOf(got, keywordOnly.ID) {
		t.Errorf("fusion lost a half's contribution: %v", titles(res))
	}
	// Found by both halves, so it must come first.
	if res[0].DocumentID != both.ID {
		t.Errorf("document found by both halves must rank first, got %v", titles(res))
	}
	// RRF scores are small sums of 1/(60+rank), never cosine-scale.
	if res[0].Score <= 0 || res[0].Score > 2.0/61 {
		t.Errorf("score %v is not an RRF score", res[0].Score)
	}
	for i := 1; i < len(res); i++ {
		if res[i].Score > res[i-1].Score {
			t.Errorf("scores must be descending: %+v", res)
		}
	}
}

// A document returned by both halves must appear exactly once.
func TestHybridSearchDeduplicatesDocuments(t *testing.T) {
	e := testenv.Get(t)
	ctx := context.Background()
	testenv.ResetTenants(t, e)
	f := &mock_ollama.Fake{}
	for i := 0; i < 5; i++ {
		mustCreate(t, e, f, testenv.TenA, "Account Recovery Guide", "recover your account password reset")
	}
	res, err := searchSvc(e, e.App, f).Hybrid(ctx, testenv.Ident(testenv.TenA), "recover account password", nil)
	if err != nil {
		t.Fatal(err)
	}
	seen := map[string]int{}
	for _, r := range res {
		seen[r.DocumentID]++
	}
	for id, n := range seen {
		if n != 1 {
			t.Errorf("document %s appeared %d times in the fused results", id, n)
		}
	}
	if len(res) != 5 {
		t.Errorf("want the 5 distinct documents, got %d", len(res))
	}
}

func TestHybridSearchNeverCrossesTenants(t *testing.T) {
	e := testenv.Get(t)
	ctx := context.Background()
	testenv.ResetTenants(t, e)
	f := &mock_ollama.Fake{}
	aDoc := mustCreate(t, e, f, testenv.TenA, "Account Recovery Guide", "recover your account password reset")
	bDoc := mustCreate(t, e, f, testenv.TenB, "Account Recovery Handbook", "recover your account password reset")
	svc := searchSvc(e, e.App, f)

	resB, err := svc.Hybrid(ctx, testenv.Ident(testenv.TenB), "recover account password", nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(resB) != 1 || resB[0].DocumentID != bDoc.ID {
		t.Fatalf("B must see only its own document, got %+v", resB)
	}
	for _, r := range resB {
		if r.DocumentID == aDoc.ID {
			t.Fatal("tenant B received tenant A's document")
		}
	}
	resC, err := svc.Hybrid(ctx, testenv.Ident(testenv.TenC), "recover account password", nil)
	if err != nil || resC == nil || len(resC) != 0 {
		t.Errorf("empty tenant = %v err=%v, want non-nil empty", resC, err)
	}
}

// With the embedding service down, hybrid fails closed rather than silently returning keyword-only results.
func TestHybridSearchFailsWhenEmbedderIsDown(t *testing.T) {
	e := testenv.Get(t)
	ctx := context.Background()
	testenv.ResetTenants(t, e)
	f := &mock_ollama.Fake{}
	mustCreate(t, e, f, testenv.TenA, "Account Recovery Guide", "recover your account")

	f.Err = errors.New("ollama down")
	if _, err := searchSvc(e, e.App, f).Hybrid(ctx, testenv.Ident(testenv.TenA), "account", nil); err == nil {
		t.Fatal("expected an error while the embedder is down")
	}
	// The keyword endpoint remains the working fallback.
	if res, err := searchSvc(e, e.App, f).Keyword(ctx, testenv.Ident(testenv.TenA), "account", nil); err != nil || len(res) != 1 {
		t.Errorf("keyword fallback = %v err=%v", titles(res), err)
	}
}

func TestHybridSearchOverHTTPFullStack(t *testing.T) {
	e := testenv.Get(t)
	testenv.ResetTenants(t, e)
	f := &mock_ollama.Fake{}
	authn, _ := auth.New("0123456789abcdef0123456789abcdef")
	r := testenv.NewRouter(slog.New(slog.NewTextHandler(io.Discard, nil)), e.App, authn, f, func(context.Context) error { return nil })
	tokFor := func(tn string) string {
		tok, _ := authn.Issue(testenv.Ident(tn), time.Hour)
		return tok
	}
	do := func(path, body, tok string) (int, string) {
		req := httptest.NewRequest("POST", path, strings.NewReader(body))
		req.Header.Set("Authorization", "Bearer "+tok)
		w := httptest.NewRecorder()
		r.ServeHTTP(w, req)
		return w.Code, w.Body.String()
	}

	if code, body := do("/api/v1/documents", `{"title":"Account Recovery Guide","content":"how to recover your account"}`, tokFor(testenv.TenA)); code != 201 {
		t.Fatalf("create = %d %s", code, body)
	}
	if code, _ := do("/api/v1/documents", `{"title":"Parking","content":"where to park"}`, tokFor(testenv.TenA)); code != 201 {
		t.Fatal("create 2")
	}

	code, body := do("/api/v1/search", `{"query":"How can I recover my account?"}`, tokFor(testenv.TenA))
	var out struct {
		Results []struct {
			Title string  `json:"title"`
			Score float64 `json:"score"`
		} `json:"results"`
		Total int `json:"total"`
	}
	_ = json.Unmarshal([]byte(body), &out)
	if code != 200 || out.Total == 0 || out.Results[0].Title != "Account Recovery Guide" {
		t.Fatalf("A hybrid search = %d %s", code, body)
	}
	if out.Results[0].Score <= 0 || out.Results[0].Score > 2.0/61 {
		t.Errorf("not an RRF score: %s", body)
	}
	if code, body = do("/api/v1/search", `{"query":"How can I recover my account?"}`, tokFor(testenv.TenB)); code != 200 ||
		strings.TrimSpace(body) != `{"results":[],"total":0}` {
		t.Errorf("B hybrid search = %d %s", code, body)
	}

	// The embedder going down turns hybrid into a 503 while keyword still answers.
	f.Err = errors.New("ollama down")
	if code, body = do("/api/v1/search", `{"query":"account"}`, tokFor(testenv.TenA)); code != 503 ||
		strings.TrimSpace(body) != `{"error":"embedding service unavailable"}` {
		t.Errorf("hybrid with embedder down = %d %s", code, body)
	}
	if code, _ = do("/api/v1/search/keyword", `{"query":"account"}`, tokFor(testenv.TenA)); code != 200 {
		t.Errorf("keyword with embedder down = %d, want 200", code)
	}
}
