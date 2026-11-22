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

// Keyword search ranks by BM25 and never touches the embedder.
func TestKeywordSearchRelevanceOrderAndLimit(t *testing.T) {
	e := testenv.Get(t)
	ctx := context.Background()
	testenv.ResetTenants(t, e)
	f := &mock_ollama.Fake{}
	mustCreate(t, e, f, testenv.TenA, "Account Recovery Guide", "how to recover your account and reset the password")
	mustCreate(t, e, f, testenv.TenA, "Quarterly sales report", "revenue figures for the European region")
	mustCreate(t, e, f, testenv.TenA, "Office parking policy", "where employees may park")
	svc := searchSvc(e, e.App, f)

	res, err := svc.Keyword(ctx, testenv.Ident(testenv.TenA), "account recovery", nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(res) == 0 || res[0].Title != "Account Recovery Guide" {
		t.Fatalf("most relevant first: got %v", titles(res))
	}
	for i := 1; i < len(res); i++ {
		if res[i].Score > res[i-1].Score {
			t.Errorf("scores must be descending: %+v", res)
		}
	}
	// BM25 scores are unbounded and positive; they are not cosine similarities.
	if res[0].Score <= 0 || res[0].DocumentID == "" {
		t.Errorf("bad first result: %+v", res[0])
	}

	one := 1
	if got, err := svc.Keyword(ctx, testenv.Ident(testenv.TenA), "account recovery", &one); err != nil || len(got) != 1 {
		t.Errorf("limit 1: %+v err=%v", got, err)
	}

	// Nothing matches: empty, non-nil, no error.
	got, err := svc.Keyword(ctx, testenv.Ident(testenv.TenA), "zzzznomatch", nil)
	if err != nil || got == nil || len(got) != 0 {
		t.Errorf("no match = %v err=%v, want non-nil empty", got, err)
	}
}

func TestKeywordSearchNeverCrossesTenants(t *testing.T) {
	e := testenv.Get(t)
	ctx := context.Background()
	testenv.ResetTenants(t, e)
	f := &mock_ollama.Fake{}
	aDoc := mustCreate(t, e, f, testenv.TenA, "Account Recovery Guide", "recover your account password reset")
	bDoc := mustCreate(t, e, f, testenv.TenB, "Account Recovery Handbook", "recover your account password reset")
	svc := searchSvc(e, e.App, f)

	resB, err := svc.Keyword(ctx, testenv.Ident(testenv.TenB), "account recovery password", nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(resB) != 1 || resB[0].DocumentID != bDoc.ID {
		t.Fatalf("B must see only its own document, got %+v", resB)
	}
	for _, r := range resB {
		if r.DocumentID == aDoc.ID {
			t.Fatalf("tenant B received tenant A's document")
		}
	}
	// Tenant C has nothing at all.
	resC, err := svc.Keyword(ctx, testenv.Ident(testenv.TenC), "account recovery password", nil)
	if err != nil || len(resC) != 0 {
		t.Errorf("empty tenant = %+v err=%v", resC, err)
	}
}

// Keyword search must keep working while the embedding service is down, and must not call it at all.
func TestKeywordSearchWorksWhileEmbedderIsDown(t *testing.T) {
	e := testenv.Get(t)
	ctx := context.Background()
	testenv.ResetTenants(t, e)
	f := &mock_ollama.Fake{}
	mustCreate(t, e, f, testenv.TenA, "Account Recovery Guide", "recover your account")

	f.Err = errors.New("ollama down")
	before := f.Calls
	res, err := searchSvc(e, e.App, f).Keyword(ctx, testenv.Ident(testenv.TenA), "account recovery", nil)
	if err != nil {
		t.Fatalf("keyword search must survive an embedding outage: %v", err)
	}
	if len(res) != 1 {
		t.Errorf("results = %v", titles(res))
	}
	if f.Calls != before {
		t.Errorf("embedder was called %d times during a keyword search", f.Calls-before)
	}
}

// The BM25 index is built from the documents table, so keyword search finds documents that have no
// embedding at all - unlike semantic search, which cannot see them.
func TestKeywordSearchFindsDocumentsWithoutEmbeddings(t *testing.T) {
	e := testenv.Get(t)
	ctx := context.Background()
	testenv.ResetTenants(t, e)
	f := &mock_ollama.Fake{}

	// Inserted directly: a pre-Phase-4 document, never embedded.
	var id string
	if err := e.Super.QueryRow(ctx,
		`INSERT INTO documents (tenant_id, title, content) VALUES ($1,'Legacy Account Notes','recover your account') RETURNING id::text`,
		testenv.TenA).Scan(&id); err != nil {
		t.Fatal(err)
	}
	svc := searchSvc(e, e.App, f)

	kw, err := svc.Keyword(ctx, testenv.Ident(testenv.TenA), "account recovery", nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(kw) != 1 || kw[0].DocumentID != id {
		t.Errorf("keyword search must find the unembedded document, got %v", titles(kw))
	}
	sem, err := svc.Semantic(ctx, testenv.Ident(testenv.TenA), "account recovery", nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(sem) != 0 {
		t.Errorf("semantic search should not see an unembedded document, got %v", titles(sem))
	}
}

// Query-DSL metacharacters are plain text, not syntax: no parse error, no field targeting.
func TestKeywordSearchTreatsQueryAsPlainText(t *testing.T) {
	e := testenv.Get(t)
	ctx := context.Background()
	testenv.ResetTenants(t, e)
	f := &mock_ollama.Fake{}
	mustCreate(t, e, f, testenv.TenA, "Account Recovery Guide", "recover your account")
	mustCreate(t, e, f, testenv.TenA, "Parking policy", "where to park")
	svc := searchSvc(e, e.App, f)

	// Each of these would be a parse ERROR or a field-targeted query if passed as query DSL.
	for _, q := range []string{"account AND OR (", `title:Parking`, `account"`, "~!@#$%^&*", "account^2 OR"} {
		res, err := svc.Keyword(ctx, testenv.Ident(testenv.TenA), q, nil)
		if err != nil {
			t.Errorf("query %q returned an error instead of results: %v", q, err)
			continue
		}
		if res == nil {
			t.Errorf("query %q returned nil", q)
		}
	}
	// "title:Parking" as plain text must not behave like a field query selecting the parking document.
	res, err := svc.Keyword(ctx, testenv.Ident(testenv.TenA), `title:Account`, nil)
	if err != nil {
		t.Fatal(err)
	}
	for _, r := range res {
		if r.Title == "Parking policy" {
			t.Errorf("field-targeting syntax leaked through: %v", titles(res))
		}
	}
}

func TestKeywordSearchOverHTTPFullStack(t *testing.T) {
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

	code, body := do("/api/v1/search/keyword", `{"query":"account recovery"}`, tokFor(testenv.TenA))
	var out struct {
		Results []struct{ Title string } `json:"results"`
		Total   int                      `json:"total"`
	}
	_ = json.Unmarshal([]byte(body), &out)
	if code != 200 || out.Total == 0 || out.Results[0].Title != "Account Recovery Guide" {
		t.Fatalf("A keyword search = %d %s", code, body)
	}
	// The same query as tenant B finds nothing of A's.
	if code, body = do("/api/v1/search/keyword", `{"query":"account recovery"}`, tokFor(testenv.TenB)); code != 200 ||
		strings.TrimSpace(body) != `{"results":[],"total":0}` {
		t.Errorf("B keyword search = %d %s", code, body)
	}
}
