package mcp

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
)

type Object = map[string]any
type Tool struct {
	Name        string `json:"name"`
	Description string `json:"description"`
	InputSchema Object `json:"inputSchema"`
}
type Handler struct {
	Tools []Tool
	Call  func(*http.Request, string, json.RawMessage) (any, error)
}
type request struct {
	Version string          `json:"jsonrpc"`
	ID      json.RawMessage `json:"id"`
	Method  string          `json:"method"`
	Params  json.RawMessage `json:"params"`
}

func (h Handler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if r.Method != "POST" {
		w.Header().Set("Allow", "POST")
		w.WriteHeader(405)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	b, err := io.ReadAll(http.MaxBytesReader(w, r.Body, 4<<20))
	if err != nil {
		w.WriteHeader(413)
		return
	}
	var q request
	reply := func(key string, v any) { _ = json.NewEncoder(w).Encode(Object{"jsonrpc": "2.0", "id": q.ID, key: v}) }
	fail := func(code int, msg string) { reply("error", Object{"code": code, "message": msg}) }
	if !json.Valid(b) {
		fail(-32700, "Parse error")
		return
	}
	if json.Unmarshal(b, &q) != nil || q.Version != "2.0" || q.Method == "" {
		fail(-32600, "Invalid Request")
		return
	}
	if q.ID == nil {
		w.WriteHeader(202)
		return
	}
	switch q.Method {
	case "initialize":
		reply("result", Object{"protocolVersion": "2025-03-26", "capabilities": Object{"tools": Object{}}, "serverInfo": Object{"name": "gitea-ext", "version": "1.0.0"}})
	case "tools/list":
		reply("result", Object{"tools": h.Tools})
	case "tools/call":
		var p struct {
			Name      string
			Arguments json.RawMessage
		}
		if json.Unmarshal(q.Params, &p) != nil {
			fail(-32602, "Invalid params")
			return
		}
		if p.Arguments == nil {
			p.Arguments = json.RawMessage("{}")
		}
		if !bytes.HasPrefix(p.Arguments, []byte("{")) {
			fail(-32602, "Expected object arguments")
			return
		}
		for _, tool := range h.Tools {
			if tool.Name != p.Name {
				continue
			}
			v, err := h.Call(r, p.Name, p.Arguments)
			data, marshalErr := json.Marshal(v)
			if marshalErr != nil {
				fail(-32603, "Invalid tool result")
				return
			}
			text := string(data)
			if err != nil {
				text = err.Error()
			}
			reply("result", Object{"isError": err != nil, "content": []Object{{"type": "text", "text": text}}})
			return
		}
		fail(-32602, "Unknown tool")
	default:
		fail(-32601, "Method not found")
	}
}
