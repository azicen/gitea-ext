package runner

import (
	"context"
	"encoding/json"
	"os"
	"strings"
	"testing"
	"time"
)

func TestACPHelperProcess(t *testing.T) {
	if os.Args[len(os.Args)-1] != "acp-helper" {
		return
	}
	for _, key := range []string{"RUNNER_TOKEN", "GITEA_TOKEN", "GITEA_TOKEN_ACP", "CUSTOM_ACP_TOKEN"} {
		if _, ok := os.LookupEnv(key); ok {
			os.Exit(2)
		}
	}
	dec, enc := json.NewDecoder(os.Stdin), json.NewEncoder(os.Stdout)
	read := func(id int, method string) acpObject {
		var m struct {
			JSONRPC, Method string
			ID              int
			Params, Result  acpObject
			Error           *acpError
		}
		if dec.Decode(&m) != nil || m.JSONRPC != "2.0" || m.ID != id || m.Method != method {
			os.Exit(3)
		}
		if id == 8 && (m.Error == nil || m.Error.Code != -32601) {
			os.Exit(4)
		}
		if method == "" {
			return m.Result
		}
		return m.Params
	}
	reply := func(id int, result any) { enc.Encode(acpObject{"jsonrpc": "2.0", "id": id, "result": result}) }
	if read(1, "initialize")["protocolVersion"] != float64(1) {
		os.Exit(5)
	}
	reply(1, acpObject{"protocolVersion": 1})
	dir, _ := read(2, "session/new")["cwd"].(string)
	want, err := os.Stat(dir)
	got, statErr := os.Stat(".")
	if err != nil || statErr != nil || !os.SameFile(want, got) {
		os.Exit(6)
	}
	reply(2, acpObject{"sessionId": "s", "models": acpObject{"availableModels": []acpObject{{"modelId": "a"}, {"id": "b"}, {"name": "c"}}}})
	role := os.Getenv("ACP_TEST_ROLE")
	if role == "" {
		os.Exit(0)
	}
	if read(3, "session/set_model")["modelId"] != "a" {
		os.Exit(7)
	}
	enc.Encode(acpObject{"jsonrpc": "2.0", "id": 3, "error": acpObject{"code": -32601, "message": "unsupported"}})
	p := read(4, "session/prompt")
	if p["sessionId"] != "s" || p["prompt"].([]any)[0].(map[string]any)["text"] != "hello" {
		os.Exit(8)
	}
	enc.Encode(acpObject{"jsonrpc": "2.0", "id": 8, "method": "unknown"})
	read(8, "")
	enc.Encode(acpObject{"jsonrpc": "2.0", "id": 9, "method": "session/request_permission", "params": acpObject{"options": []acpObject{{"kind": "other", "optionId": "fallback"}, {"kind": "allow_once", "optionId": "executor"}, {"kind": "reject_once", "optionId": "arbiter"}}}})
	outcome := read(9, "")["outcome"].(map[string]any)
	if outcome["outcome"] != "selected" || outcome["optionId"] != role {
		os.Exit(9)
	}
	for _, content := range []any{acpObject{"type": "text", "text": strings.Repeat("x", 70000)}, []acpObject{{"text": "ok"}}} {
		enc.Encode(acpObject{"jsonrpc": "2.0", "method": "session/update", "params": acpObject{"update": acpObject{"sessionUpdate": "agent_message_chunk", "content": content}}})
	}
	reply(4, acpObject{"stopReason": "end_turn"})
	os.Exit(0)
}

func TestACP(t *testing.T) {
	cmd := []string{os.Args[0], "-test.run=^TestACPHelperProcess$", "--"}
	extra := []string{"acp-helper"}
	for _, key := range []string{"RUNNER_TOKEN", "GITEA_TOKEN", "GITEA_TOKEN_ACP", "CUSTOM_ACP_TOKEN"} {
		t.Setenv(key, "")
	}
	t.Setenv("ACP_TEST_ROLE", "")
	models, _ := DiscoverCapabilities(HarnessConfig{Adapter: "acp", Command: cmd, ExtraArgs: extra, GiteaTokenEnv: "CUSTOM_ACP_TOKEN"})
	if strings.Join(models, ",") != "a,b,c" {
		t.Fatal(models)
	}
	for _, role := range []string{"executor", "arbiter"} {
		t.Run(role, func(t *testing.T) {
			t.Setenv("ACP_TEST_ROLE", role)
			ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
			defer cancel()
			result, err := RunACP(ctx, cmd, extra, []string{"CUSTOM_ACP_TOKEN"}, TaskRequest{Role: role, Model: "a", Prompt: "hello", WorkDir: t.TempDir()})
			if err != nil || result.Outcome != OutcomeSucceeded || result.Output != strings.Repeat("x", 70000)+"ok" {
				t.Fatal(err, result.Outcome, len(result.Output))
			}
		})
	}
}
