package mcp

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestRPC(t *testing.T) {
	h := Handler{Tools: []Tool{{Name: "echo", InputSchema: Object{"type": "object"}}}, Call: func(_ *http.Request, _ string, data json.RawMessage) (any, error) { return data, nil }}
	for _, tc := range []struct{ method, params, want string }{
		{"initialize", "{}", `"protocolVersion":"2025-03-26"`},
		{"tools/list", "{}", `"name":"echo"`},
		{"tools/call", `{"name":"echo","arguments":{"n":1}}`, `"text":"{\"n\":1}"`},
		{"tools/call", `{"name":"missing"}`, `"code":-32602`},
		{"unknown", "{}", `"code":-32601`},
	} {
		w := httptest.NewRecorder()
		h.ServeHTTP(w, httptest.NewRequest("POST", "/mcp", strings.NewReader(`{"jsonrpc":"2.0","id":"a","method":"`+tc.method+`","params":`+tc.params+`}`)))
		if !strings.Contains(w.Body.String(), tc.want) || !strings.Contains(w.Body.String(), `"id":"a"`) {
			t.Fatal(w.Body.String())
		}
	}
	w := httptest.NewRecorder()
	h.ServeHTTP(w, httptest.NewRequest("POST", "/mcp", strings.NewReader(`{"jsonrpc":"2.0","method":"notifications/initialized"}`)))
	if w.Code != 202 || w.Body.Len() != 0 {
		t.Fatal(w)
	}
}
