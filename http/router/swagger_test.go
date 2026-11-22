package router_test

import (
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"regexp"
	"sort"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/swaggo/swag"

	_ "multi-tenant-hybrid-search/docs/swagger"
	"multi-tenant-hybrid-search/http/controller"
	"multi-tenant-hybrid-search/http/router"
)

func fullRouter() *gin.Engine {
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	return router.New(log, func(*gin.Context) {}, router.Controllers{
		Health:   controller.NewHealthController(nil, log),
		Tenant:   controller.NewTenantController(nil),
		Document: controller.NewDocumentController(nil),
		Search:   controller.NewSearchController(nil),
	})
}

// Every registered route must be in the generated spec and vice versa. If this fails, run `make swagger`
// (and add annotations to the new handler).
func TestSpecMatchesRegisteredRoutes(t *testing.T) {
	param := regexp.MustCompile(`:([A-Za-z_]+)`)
	var routes []string
	for _, r := range fullRouter().Routes() {
		routes = append(routes, r.Method+" "+param.ReplaceAllString(r.Path, "{$1}"))
	}

	doc, err := swag.ReadDoc()
	if err != nil {
		t.Fatal(err)
	}
	var spec struct {
		Paths map[string]map[string]json.RawMessage `json:"paths"`
	}
	if err := json.Unmarshal([]byte(doc), &spec); err != nil {
		t.Fatal(err)
	}
	var documented []string
	for p, ops := range spec.Paths {
		for m := range ops {
			documented = append(documented, strings.ToUpper(m)+" "+p)
		}
	}
	sort.Strings(routes)
	sort.Strings(documented)
	if strings.Join(routes, "\n") != strings.Join(documented, "\n") {
		t.Fatalf("spec out of date (run make swagger)\nregistered:\n%s\ndocumented:\n%s",
			strings.Join(routes, "\n"), strings.Join(documented, "\n"))
	}
}

func TestSwaggerRoutesOnlyAfterRegister(t *testing.T) {
	get := func(r *gin.Engine, path string) *httptest.ResponseRecorder {
		w := httptest.NewRecorder()
		r.ServeHTTP(w, httptest.NewRequest(http.MethodGet, path, nil))
		return w
	}
	off := fullRouter()
	if w := get(off, "/swagger/index.html"); w.Code != http.StatusNotFound {
		t.Errorf("without RegisterSwagger: /swagger/index.html = %d, want 404", w.Code)
	}

	on := fullRouter()
	router.RegisterSwagger(on)
	if w := get(on, "/swagger/index.html"); w.Code != http.StatusOK {
		t.Errorf("/swagger/index.html = %d, want 200", w.Code)
	}
	w := get(on, "/swagger/doc.json")
	if w.Code != http.StatusOK || !json.Valid(w.Body.Bytes()) {
		t.Errorf("/swagger/doc.json = %d valid=%v", w.Code, json.Valid(w.Body.Bytes()))
	}
	if w := get(on, "/swagger"); w.Code != http.StatusFound || w.Header().Get("Location") != "/swagger/index.html" {
		t.Errorf("/swagger = %d -> %q", w.Code, w.Header().Get("Location"))
	}
}
