package mcp

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestBridge(t *testing.T) {
	calls := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls++
		if r.Method != "POST" || r.Header.Get("Content-Type") != "application/json" {
			t.Error("invalid POST")
		}
		if r.Header.Get("Authorization") == "Bearer old" {
			w.WriteHeader(401)
			return
		}
		if r.Header.Get("Authorization") != "Bearer new" {
			t.Error("wrong token")
		}
		var msg struct {
			Method string
			ID     json.RawMessage
		}
		if json.NewDecoder(r.Body).Decode(&msg) != nil {
			t.Error("invalid request")
		}
		switch msg.Method {
		case "notifications/initialized":
			w.WriteHeader(202)
		case "initialize", "tools/list":
			io.WriteString(w, "{\n\"jsonrpc\":\"2.0\",\"id\":"+string(msg.ID)+",\"result\":{}}")
		case "bad":
			io.WriteString(w, "private diagnostic")
		default:
			http.Error(w, "private diagnostic", 500)
		}
	}))
	defer srv.Close()
	token := "old"
	refreshes := 0
	cfg := BridgeConfig{Endpoint: srv.URL, TokenFunc: func(context.Context) (string, error) { return token, nil }, RefreshFunc: func(context.Context) error { refreshes++; token = "new"; return nil }}
	in, pw := io.Pipe()
	defer in.Close()
	go func() {
		defer pw.Close()
		io.WriteString(pw, `
{"jsonrpc":"2.0","method":"initialize","id":1}
{"jsonrpc":"2.0","method":"notifications/initialized"}
{"jsonrpc":"2.0","method":"tools/list","id":2}
{"jsonrpc":"2.0","method":"fail","id":"abc"}
{"jsonrpc":"2.0","method":"fail"}
{"jsonrpc":"2.0","method":"bad","id":4}
`)
	}()
	var out strings.Builder
	if err := RunBridge(context.Background(), cfg, in, &out); err != nil {
		t.Fatal(err)
	}
	lines := strings.Split(out.String(), "\n")
	if calls != 7 || refreshes != 1 || len(lines) != 5 || lines[4] != "" || strings.Contains(out.String(), "private") {
		t.Fatal(calls, refreshes, out.String())
	}
	for i, id := range []string{"1", "2", `"abc"`, "4"} {
		var msg struct{ ID, Error, Result json.RawMessage }
		if json.Unmarshal([]byte(lines[i]), &msg) != nil || string(msg.ID) != id || (msg.Error != nil) != (i >= 2) || (msg.Result != nil) != (i < 2) {
			t.Fatal(lines[i])
		}
	}
}
