package controller_test

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"multi-tenant-hybrid-search/apperror"
	"multi-tenant-hybrid-search/constants"
	"multi-tenant-hybrid-search/domain"
	"multi-tenant-hybrid-search/http/controller"
	"multi-tenant-hybrid-search/http/middleware"
	"multi-tenant-hybrid-search/http/router"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"multi-tenant-hybrid-search/driver/auth"
)

type fakeSearch struct {
	res       []domain.SearchResult
	err       error
	calls     int
	gotID     domain.Identity
	gotQuery  string
	gotLimit  *int
	gotMethod string
}

func (f *fakeSearch) Semantic(_ context.Context, id domain.Identity, q string, l *int) ([]domain.SearchResult, error) {
	return f.record("semantic", id, q, l)
}

func (f *fakeSearch) Keyword(_ context.Context, id domain.Identity, q string, l *int) ([]domain.SearchResult, error) {
	return f.record("keyword", id, q, l)
}

func (f *fakeSearch) Hybrid(_ context.Context, id domain.Identity, q string, l *int) ([]domain.SearchResult, error) {
	return f.record("hybrid", id, q, l)
}

func (f *fakeSearch) record(method string, id domain.Identity, q string, l *int) ([]domain.SearchResult, error) {
	f.calls++
	f.gotMethod, f.gotID, f.gotQuery, f.gotLimit = method, id, q, l
	return f.res, f.err
}

func searchHarness(t *testing.T) (http.Handler, *fakeSearch, string, *bytes.Buffer) {
	t.Helper()
	authn, err := auth.New("0123456789abcdef0123456789abcdef")
	if err != nil {
		t.Fatal(err)
	}
	tok, _ := authn.Issue(domain.Identity{UserID: testUID, TenantID: testTID}, time.Hour)
	svc := &fakeSearch{}
	logs := &bytes.Buffer{}
	log := slog.New(slog.NewTextHandler(logs, nil))
	r := router.New(log, middleware.Auth(authn), router.Controllers{Search: controller.NewSearchController(svc)})
	return r, svc, tok, logs
}

func post(h http.Handler, body, tok string) *httptest.ResponseRecorder {
	return postTo(h, "/api/v1/search/semantic", body, tok)
}

// searchPaths maps each search endpoint to the use-case method it must call.
var searchPaths = map[string]string{
	"/api/v1/search/semantic": "semantic",
	"/api/v1/search/keyword":  "keyword",
	"/api/v1/search":          "hybrid",
}

func postTo(h http.Handler, path, body, tok string) *httptest.ResponseRecorder {
	req := httptest.NewRequest("POST", path, strings.NewReader(body))
	if tok != "" {
		req.Header.Set("Authorization", "Bearer "+tok)
	}
	w := httptest.NewRecorder()
	h.ServeHTTP(w, req)
	return w
}

func msg(t *testing.T, w *httptest.ResponseRecorder) string {
	t.Helper()
	var b map[string]string
	if err := json.Unmarshal(w.Body.Bytes(), &b); err != nil {
		t.Fatalf("not a JSON error body: %q", w.Body)
	}
	return b["error"]
}

func TestSemanticSearchSuccessShape(t *testing.T) {
	h, svc, tok, _ := searchHarness(t)
	svc.res = []domain.SearchResult{{DocumentID: docUUID, Title: "Account Recovery Guide", Score: 0.9}}
	w := post(h, `{"query":"How can I recover my account?","limit":5}`, tok)
	if w.Code != 200 {
		t.Fatalf("status %d %s", w.Code, w.Body)
	}
	var out struct {
		Results []map[string]any `json:"results"`
		Total   int              `json:"total"`
	}
	_ = json.Unmarshal(w.Body.Bytes(), &out)
	if out.Total != 1 || len(out.Results) != 1 || out.Results[0]["document_id"] != docUUID ||
		out.Results[0]["title"] != "Account Recovery Guide" || out.Results[0]["score"] != 0.9 || len(out.Results[0]) != 3 {
		t.Errorf("body: %s", w.Body)
	}
	if svc.gotID.TenantID != testTID || svc.gotQuery != "How can I recover my account?" || svc.gotLimit == nil || *svc.gotLimit != 5 {
		t.Errorf("service got %+v %q %v", svc.gotID, svc.gotQuery, svc.gotLimit)
	}
}

func TestSemanticSearchEmptyIsEmptyArray(t *testing.T) {
	h, svc, tok, _ := searchHarness(t)
	svc.res = nil
	w := post(h, `{"query":"x"}`, tok)
	if w.Code != 200 || strings.TrimSpace(w.Body.String()) != `{"results":[],"total":0}` {
		t.Errorf("empty = %d %s", w.Code, w.Body)
	}
	if svc.gotLimit != nil {
		t.Error("absent limit must be passed as nil")
	}
}

func TestSemanticSearchRequiresAuth(t *testing.T) {
	h, svc, _, _ := searchHarness(t)
	for _, tok := range []string{"", "garbage"} {
		w := post(h, `{"query":"x"}`, tok)
		if w.Code != 401 || msg(t, w) != "unauthorized" || w.Header().Get("WWW-Authenticate") != "Bearer" {
			t.Errorf("token %q = %d %s", tok, w.Code, w.Body)
		}
	}
	if svc.calls != 0 {
		t.Error("service called without auth")
	}
}

func TestSemanticSearchBadRequests(t *testing.T) {
	h, svc, tok, _ := searchHarness(t)
	cases := []struct{ name, body, msg string }{
		{"unknown field tenant_id", `{"query":"x","tenant_id":"y"}`, `invalid request body: unknown field "tenant_id"`},
		{"bad JSON", `{"query":`, "invalid request body"},
		{"wrong type query", `{"query":5}`, "invalid request body"},
		{"wrong type limit", `{"query":"x","limit":"ten"}`, "invalid request body"},
		{"empty body", ``, "invalid request body"},
		{"trailing data", `{"query":"x"} {}`, "invalid request body"},
	}
	for _, c := range cases {
		w := post(h, c.body, tok)
		if w.Code != 400 || msg(t, w) != c.msg {
			t.Errorf("%s: %d %s, want 400 %q", c.name, w.Code, w.Body, c.msg)
		}
	}
	if svc.calls != 0 {
		t.Errorf("service called %d times for bad requests", svc.calls)
	}
}

func TestSemanticSearchOversizedBody413(t *testing.T) {
	h, svc, tok, _ := searchHarness(t)
	w := post(h, `{"query":"`+strings.Repeat("a", constants.MaxSearchBodyBytes)+`"}`, tok)
	if w.Code != http.StatusRequestEntityTooLarge || msg(t, w) != "request body too large" || svc.calls != 0 {
		t.Errorf("oversized = %d %.60s calls=%d", w.Code, w.Body, svc.calls)
	}
}

func TestSemanticSearchErrorMapping(t *testing.T) {
	h, svc, tok, logs := searchHarness(t)

	svc.err = apperror.NewValidationError("query is required")
	if w := post(h, `{"query":""}`, tok); w.Code != 400 || msg(t, w) != "query is required" {
		t.Errorf("invalid = %d %s", w.Code, w.Body)
	}
	svc.err = apperror.NewValidationError(constants.MsgLimitInvalid)
	if w := post(h, `{"query":"x","limit":0}`, tok); w.Code != 400 || msg(t, w) != constants.MsgLimitInvalid {
		t.Errorf("limit = %d %s", w.Code, w.Body)
	}

	svc.err = apperror.Unavailable(errors.New("dial tcp ollama:11434: connection refused"))
	w := post(h, `{"query":"x"}`, tok)
	if w.Code != 503 || msg(t, w) != "embedding service unavailable" || strings.Contains(w.Body.String(), "ollama") {
		t.Errorf("unavailable = %d %s", w.Code, w.Body)
	}
	if !strings.Contains(logs.String(), "connection refused") {
		t.Error("embedding failure cause must be logged")
	}

	svc.err = errors.New("pq: password=secret host=10.0.0.5")
	w = post(h, `{"query":"x"}`, tok)
	if w.Code != 500 || msg(t, w) != "internal error" || strings.Contains(w.Body.String(), "secret") {
		t.Errorf("internal = %d %s", w.Code, w.Body)
	}
	_ = io.Discard
}

// ---- Phase 5: keyword and hybrid ----

// Each path must reach its own use-case method, with the tenant from the token and the parsed query.
func TestEachSearchPathCallsItsOwnUsecase(t *testing.T) {
	for path, want := range searchPaths {
		h, svc, tok, _ := searchHarness(t)
		svc.res = []domain.SearchResult{{DocumentID: docUUID, Title: "Account Recovery Guide", Score: 0.0325}}
		w := postTo(h, path, `{"query":"  recover my account  ","limit":5}`, tok)
		if w.Code != 200 {
			t.Errorf("%s: status %d %s", path, w.Code, w.Body)
			continue
		}
		if svc.gotMethod != want {
			t.Errorf("%s called %q, want %q", path, svc.gotMethod, want)
		}
		if svc.gotID.TenantID != testTID {
			t.Errorf("%s: tenant = %q, want the token's", path, svc.gotID.TenantID)
		}
		if svc.gotQuery != "recover my account" {
			t.Errorf("%s: query = %q, want it trimmed", path, svc.gotQuery)
		}
		if svc.gotLimit == nil || *svc.gotLimit != 5 {
			t.Errorf("%s: limit = %v", path, svc.gotLimit)
		}
	}
}

// All three endpoints share one response shape.
func TestKeywordAndHybridResponseShape(t *testing.T) {
	for _, path := range []string{"/api/v1/search/keyword", "/api/v1/search"} {
		h, svc, tok, _ := searchHarness(t)
		svc.res = []domain.SearchResult{{DocumentID: docUUID, Title: "Account Recovery Guide", Score: 0.0325}}
		w := postTo(h, path, `{"query":"account"}`, tok)
		var out struct {
			Results []map[string]any `json:"results"`
			Total   int              `json:"total"`
		}
		_ = json.Unmarshal(w.Body.Bytes(), &out)
		if out.Total != 1 || len(out.Results) != 1 || out.Results[0]["document_id"] != docUUID ||
			out.Results[0]["title"] != "Account Recovery Guide" || out.Results[0]["score"] != 0.0325 || len(out.Results[0]) != 3 {
			t.Errorf("%s body: %s", path, w.Body)
		}

		svc.res = nil
		if w := postTo(h, path, `{"query":"x"}`, tok); strings.TrimSpace(w.Body.String()) != `{"results":[],"total":0}` {
			t.Errorf("%s empty = %s", path, w.Body)
		}
	}
}

// The validation, auth and size contract is identical on all three endpoints.
func TestAllSearchPathsShareTheRequestContract(t *testing.T) {
	for path := range searchPaths {
		h, svc, tok, _ := searchHarness(t)

		for _, bad := range []string{"", "garbage"} {
			if w := postTo(h, path, `{"query":"x"}`, bad); w.Code != 401 ||
				msg(t, w) != "unauthorized" || w.Header().Get("WWW-Authenticate") != "Bearer" {
				t.Errorf("%s token %q = %d %s", path, bad, w.Code, w.Body)
			}
		}

		for _, c := range []struct{ name, body, want string }{
			{"unknown field", `{"query":"x","tenant_id":"y"}`, `invalid request body: unknown field "tenant_id"`},
			{"bad JSON", `{"query":`, "invalid request body"},
			{"trailing data", `{"query":"x"} {}`, "invalid request body"},
			{"empty query", `{"query":"   "}`, "query is required"},
			{"limit zero", `{"query":"x","limit":0}`, constants.MsgLimitInvalid},
			{"query too long", `{"query":"` + strings.Repeat("a", constants.MaxQueryChars+1) + `"}`,
				"query must be at most 2000 characters"},
		} {
			if w := postTo(h, path, c.body, tok); w.Code != 400 || msg(t, w) != c.want {
				t.Errorf("%s %s: %d %s, want 400 %q", path, c.name, w.Code, w.Body, c.want)
			}
		}

		w := postTo(h, path, `{"query":"`+strings.Repeat("a", constants.MaxSearchBodyBytes)+`"}`, tok)
		if w.Code != http.StatusRequestEntityTooLarge || msg(t, w) != "request body too large" {
			t.Errorf("%s oversized = %d %.60s", path, w.Code, w.Body)
		}

		if svc.calls != 0 {
			t.Errorf("%s: use case called %d times for rejected requests", path, svc.calls)
		}
	}
}

// Hybrid surfaces an embedding outage as 503 with the cause logged but not leaked.
func TestHybridMapsEmbeddingOutageTo503(t *testing.T) {
	h, svc, tok, logs := searchHarness(t)
	svc.err = apperror.Unavailable(errors.New("dial tcp ollama:11434: connection refused"))
	w := postTo(h, "/api/v1/search", `{"query":"x"}`, tok)
	if w.Code != 503 || msg(t, w) != "embedding service unavailable" || strings.Contains(w.Body.String(), "ollama") {
		t.Errorf("hybrid unavailable = %d %s", w.Code, w.Body)
	}
	if !strings.Contains(logs.String(), "connection refused") {
		t.Error("cause must be logged")
	}
}

// Internal failures never leak their cause, on either new endpoint.
func TestKeywordAndHybridHideInternalErrors(t *testing.T) {
	for _, path := range []string{"/api/v1/search/keyword", "/api/v1/search"} {
		h, svc, tok, _ := searchHarness(t)
		svc.err = errors.New("pq: password=secret host=10.0.0.5")
		w := postTo(h, path, `{"query":"x"}`, tok)
		if w.Code != 500 || msg(t, w) != "internal error" || strings.Contains(w.Body.String(), "secret") {
			t.Errorf("%s internal = %d %s", path, w.Code, w.Body)
		}
	}
}
