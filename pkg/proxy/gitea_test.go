package proxy

import (
	"io"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"
	"time"
)

const script = `<script src="/_ext/dispatch/embed.js" defer></script>`

func TestHTML(t *testing.T) {
	const issues = "/alice/demo/issues"
	for _, tc := range []struct{ method, path, want string }{
		{"GET", "/", "/"}, {"GET", "/alice/demo/dispatch", issues}, {"GET", "/alice/demo/dispatch/runners", issues},
		{"HEAD", "/alice/demo/dispatch/", issues}, {"GET", "/api/v1/repos/dispatch", "/api/v1/repos/dispatch"},
		{"GET", "/api/v1/dispatch", "/api/v1/dispatch"}, {"POST", "/a/b/dispatch", "/a/b/dispatch"},
		{"GET", "/a/b/dispatch/x/y", "/a/b/dispatch/x/y"},
	} {
		t.Run(tc.method+tc.path, func(t *testing.T) {
			upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.URL.Path != tc.want || r.URL.RawQuery != "x=1" || r.Method != tc.method {
					t.Errorf("unexpected request %s %s", r.Method, r.URL)
				}
				if r.Host != "example.org" || r.Header.Get("X-Forwarded-Host") != "example.net" || r.Header.Get("X-Forwarded-Proto") != "https" || r.Header.Get("X-Forwarded-For") != "192.0.2.2, 192.0.2.1" || r.Header.Get("Cookie") != "session=test" {
					t.Errorf("headers %v", r.Header)
				}
				if strings.HasPrefix(tc.want, "/api/") {
					if r.Header.Get("Accept-Encoding") != "gzip" {
						t.Error("lost encoding")
					}
				} else if r.Header.Get("Accept-Encoding") != "" {
					t.Error("compressed HTML")
				}
				w.Header().Set("Content-Type", "Text/HTML; charset=utf-8")
				io.WriteString(w, "<body>test</BoDy>")
			}))
			defer upstream.Close()
			req := httptest.NewRequest(tc.method, "http://example.org"+tc.path+"?x=1", nil)
			req.Header.Set("Accept", "text/html")
			req.Header.Set("Accept-Encoding", "gzip")
			req.Header.Set("X-Forwarded-Host", "example.net")
			req.Header.Set("X-Forwarded-Proto", "https")
			req.Header.Set("X-Forwarded-For", "192.0.2.2")
			req.Header.Set("Cookie", "session=test")
			w := httptest.NewRecorder()
			NewGitea(upstream.URL, "/_ext/dispatch").ServeHTTP(w, req)
			want := "<body>test" + script + "</BoDy>"
			if tc.method == "HEAD" {
				want = ""
			}
			if w.Code != 200 || w.Body.String() != want || (want != "" && w.Header().Get("Content-Length") != strconv.Itoa(len(want))) {
				t.Fatalf("%d %v %s", w.Code, w.Header(), w.Body.String())
			}
		})
	}
}

func TestStreaming(t *testing.T) {
	for _, path := range []string{"/api/v1/repos", "/assets/file", "/attachments/file", "/a/b.git/info/refs", "/a/b/git-upload-pack", "/a/b/git-receive-pack"} {
		t.Run(path, func(t *testing.T) {
			release := make(chan struct{})
			upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.Header.Get("Accept-Encoding") != "gzip" {
					t.Error("lost encoding")
				}
				typ := "application/octet-stream"
				if strings.HasPrefix(path, "/api/") {
					typ = "application/json"
				}
				w.Header().Set("Content-Type", typ)
				io.WriteString(w, `"</body>"`)
				w.(http.Flusher).Flush()
				<-release
			}))
			defer upstream.Close()
			front := httptest.NewServer(NewGitea(upstream.URL, "/ext"))
			defer front.Close()
			defer close(release)
			req, _ := http.NewRequest("GET", front.URL+path, nil)
			req.Header.Set("Accept", "text/html")
			req.Header.Set("Accept-Encoding", "gzip")
			client := http.Client{Timeout: 3 * time.Second}
			resp, err := client.Do(req)
			if err != nil {
				t.Fatal(err)
			}
			defer resp.Body.Close()
			b := make([]byte, 9)
			if _, err := io.ReadFull(resp.Body, b); err != nil || string(b) != `"</body>"` {
				t.Fatalf("stream %q %v", b, err)
			}
		})
	}
}

func TestSkipInjection(t *testing.T) {
	for _, tc := range []struct {
		status int
		body   string
	}{{200, script + "</body>"}, {200, "fragment"}, {404, "</body>"}} {
		upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Type", "text/html")
			w.WriteHeader(tc.status)
			io.WriteString(w, tc.body)
		}))
		w := httptest.NewRecorder()
		NewGitea(upstream.URL, "/_ext/dispatch").ServeHTTP(w, httptest.NewRequest("GET", "/", nil))
		upstream.Close()
		if w.Code != tc.status || w.Body.String() != tc.body {
			t.Fatal(w.Body.String())
		}
	}
}
