package gitea

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestAccessiblePagination(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/v1/repos/search" || r.URL.Query().Get("limit") != "50" || r.URL.Query().Has("topic") {
			t.Error(r.URL)
		}
		var data []map[string]string
		switch r.URL.Query().Get("page") {
		case "1":
			for range 50 {
				data = append(data, map[string]string{"full_name": "alice/demo"})
			}
		case "2":
			data = append(data, map[string]string{"full_name": strings.ToUpper("alice/demo")})
		default:
			t.Error(r.URL)
		}
		json.NewEncoder(w).Encode(map[string]any{"ok": true, "data": data})
	}))
	defer srv.Close()
	rows, e := NewClient(srv.URL, srv.URL, "token").ListAccessibleRepos(t.Context(), AuthHeaders{})
	if e != nil || len(rows) != 1 || rows[0].FullName != "alice/demo" {
		t.Fatal(rows, e)
	}
}
