package server

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"testing/fstest"
	"time"

	"gitea-ext/internal/config"
	"gitea-ext/internal/dag"
	"gitea-ext/internal/gitea"
)

func TestHandlers(t *testing.T) {
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/api/v1/repos/alice/demo/projects":
			w.Write([]byte(`[{"id":1}]`))
		case "/api/v1/repos/alice/demo/projects/1/columns":
			w.Write([]byte(`[{"id":1}]`))
		case "/api/v1/repos/alice/demo/projects/1/columns/1/issues":
			w.Write([]byte(`[{"number":1}]`))
		case "/api/v1/repos/alice/demo/issues":
			_ = json.NewEncoder(w).Encode([]gitea.Issue{
				{Number: 1, Title: "T1", State: "closed"},
				{Number: 2, Title: "T2", State: "open"},
			})
		case "/api/v1/repos/alice/demo/issues/1/dependencies":
			_ = json.NewEncoder(w).Encode([]gitea.Issue{})
		case "/api/v1/repos/alice/demo/issues/2/dependencies":
			_ = json.NewEncoder(w).Encode([]gitea.Issue{{Number: 1}})
		default:
			http.NotFound(w, r)
		}
	}))
	defer upstream.Close()

	cfg := config.Config{
		BasePath:       "/_ext/dag",
		GiteaBaseURL:   upstream.URL,
		GiteaPublicURL: "https://git.example.com",
		GiteaToken:     "tok",
		CacheTTL:       time.Minute,
	}
	client := gitea.NewClient(cfg.GiteaBaseURL, cfg.GiteaPublicURL, cfg.GiteaToken)
	svc := dag.NewService(client, cfg.CacheTTL)
	staticFS := fstest.MapFS{
		"index.html": &fstest.MapFile{Data: []byte("<html>ok</html>")},
	}
	h := NewHandler(cfg, svc, staticFS)

	for _, endpoint := range []string{"dag", "ready"} {
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, httptest.NewRequest("GET", "/_ext/dag/api/v1/"+endpoint+"?owner=alice&repo=demo&scope=bad", nil))
		if rec.Code != 400 {
			t.Fatal(endpoint, rec.Code)
		}
	}
	scoped := httptest.NewRecorder()
	h.ServeHTTP(scoped, httptest.NewRequest("GET", "/_ext/dag/api/v1/ready?owner=alice&repo=demo&project=1&scope=project", nil))
	var result dag.ReadyResponse
	if json.Unmarshal(scoped.Body.Bytes(), &result) != nil || result.Scope != "project" || result.Count != 0 || len(result.Items) != 0 {
		t.Fatal(scoped.Body.String())
	}
	svc.InvalidateRepo("alice", "demo")
	// 1. Health endpoint at root and under base path.
	for _, p := range []string{"/healthz", "/_ext/dag/healthz"} {
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, p, nil))
		if rec.Code != http.StatusOK {
			t.Fatalf("GET %s = %d, want 200", p, rec.Code)
		}
	}

	// 2. Base path without trailing slash redirects preserving query string.
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/_ext/dag?owner=alice&repo=demo", nil))
	if rec.Code != http.StatusFound || rec.Header().Get("Location") != "/_ext/dag/?owner=alice&repo=demo" {
		t.Fatalf("redirect got %d location=%q", rec.Code, rec.Header().Get("Location"))
	}

	// 3. Missing params returns 400.
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/_ext/dag/api/v1/dag", nil))
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("missing params got %d, want 400", rec.Code)
	}

	// 4. DAG endpoint returns nodes & edges.
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/_ext/dag/api/v1/dag?owner=alice&repo=demo", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("dag endpoint got %d: %s", rec.Code, rec.Body.String())
	}
	var g dag.Graph
	if err := json.Unmarshal(rec.Body.Bytes(), &g); err != nil {
		t.Fatalf("decode dag: %v", err)
	}
	if g.Summary.Total != 2 || g.Summary.Ready != 1 {
		t.Fatalf("unexpected graph summary: %+v", g.Summary)
	}

	// 5. Ready endpoint.
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/_ext/dag/api/v1/ready?owner=alice&repo=demo", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("ready endpoint got %d", rec.Code)
	}

	// 6. Webhook invalidation.
	body := []byte(`{"repository":{"full_name":"alice/demo","name":"demo","owner":{"login":"alice"}}}`)
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/_ext/dag/api/v1/webhook", bytes.NewReader(body)))
	if rec.Code != http.StatusOK {
		t.Fatalf("webhook got %d: %s", rec.Code, rec.Body.String())
	}

	// 7. Static index served directly at "/" and "/_ext/dag/" without redirect loops.
	for _, p := range []string{"/", "/_ext/dag/"} {
		rec = httptest.NewRecorder()
		h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, p, nil))
		if rec.Code != http.StatusOK || rec.Body.String() != "<html>ok</html>" {
			t.Fatalf("GET %s = %d body=%q, want 200", p, rec.Code, rec.Body.String())
		}
	}
}
