package runner

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"net/http"
	"net/http/cgi"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestEnvironment(t *testing.T) {
	keys := []string{"RUNNER_TOKEN", "GITEA_TOKEN", "GITEA_TOKEN_X", "CUSTOM_RUN", "CUSTOM_GIT"}
	if os.Getenv("CHECK_CHILD_ENV") == "1" {
		for _, k := range keys {
			if _, ok := os.LookupEnv(k); ok {
				os.Exit(1)
			}
		}
		return
	}
	t.Setenv("CHECK_CHILD_ENV", "1")
	for _, k := range keys {
		t.Setenv(k, rand.Text())
	}
	exe, _ := os.Executable()
	cmd, e := (CommandAdapter{Command: []string{exe, "-test.run=^TestEnvironment$", "--", "{{role}}-{{model}}-{{effort}}-{{work_dir}}"}}).BuildCommand(TaskRequest{Role: "executor", Model: "m", Effort: "high", WorkDir: "dir"})
	if e != nil || cmd.Args[2] != "executor-m-high-dir" {
		t.Fatal("template")
	}
	l := LocalProcessExecutor{TokenEnvs: keys[3:]}
	out, e := l.Run(t.Context(), t.TempDir(), cmd)
	if e != nil || out.ExitCode != 0 {
		t.Fatal("child environment check failed")
	}
}
func TestAdapters(t *testing.T) {
	for role, mode := range map[string]string{"arbiter": "read-only", "planner": "read-only", "reviewer": "read-only", "executor": "workspace-write"} {
		r := TaskRequest{Role: role, Model: "m", Effort: "high", WorkDir: "dir", Prompt: "task"}
		c, _ := CodexAdapter{}.BuildCommand(r)
		if c.Name != "codex" || strings.Join(c.Args, " ") != "exec -s "+mode+" -m m -c model_reasoning_effort=high -C dir -" || c.Stdin != "task" {
			t.Fatal(c)
		}
		c, _ = ClaudeAdapter{}.BuildCommand(r)
		if c.Name != "claude" || strings.Join(c.Args, " ") != "-p --model m" || c.Stdin != "task" {
			t.Fatal(c)
		}
	}
	for _, a := range []Adapter{CodexAdapter{}, ClaudeAdapter{}, CommandAdapter{}} {
		for _, s := range []string{"Quota", "Rate limit", "429", "Usage limit"} {
			if a.ClassifyResult(1, "", s).Outcome != OutcomeQuotaExceeded {
				t.Fatal(s)
			}
		}
	}
}

type fakeExecutor struct{ push, clean bool }

func (f *fakeExecutor) Prepare(context.Context, WorkSpec) (string, func(), error) {
	return "dir", func() { f.clean = true }, nil
}
func (f *fakeExecutor) Run(context.Context, string, CommandSpec) (RunOutput, error) {
	return RunOutput{Stdout: "assessment"}, nil
}
func (f *fakeExecutor) CommitAndPush(context.Context, string, string, string, string) (bool, error) {
	f.push = true
	return true, nil
}
func TestDaemon(t *testing.T) {
	for _, scenario := range []string{"create", "reuse", "arbiter"} {
		t.Run(scenario, func(t *testing.T) {
			token := rand.Text()
			t.Setenv("RUNNER_TOKEN", token)
			ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
			defer cancel()
			role := "executor"
			if scenario == "arbiter" {
				role = scenario
			}
			var registered, claimed bool
			var posts, gets int
			var patch payload
			const branch = "agent/test/issue-8"
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				path := strings.TrimPrefix(r.URL.Path, "/api/v1")
				if !strings.HasPrefix(path, "/repos/") && r.Header.Get("Authorization") != "Bearer "+token {
					t.Error("missing runner auth")
				}
				enc := json.NewEncoder(w)
				switch r.Method + " " + path {
				case "POST /runners/register":
					registered = true
				case "POST /dispatches/claim":
					if claimed {
						w.WriteHeader(204)
						cancel()
						return
					}
					if !registered {
						t.Error("unexpected claim")
					}
					claimed = true
					enc.Encode(payload{"id": 1, "agent_name": "test", "owner": "a", "repo": "b", "role": role, "issue_numbers": []int{8}})
				case "GET /repos/a/b":
					enc.Encode(payload{"default_branch": "main"})
				case "GET /repos/a/b/pulls":
					gets++
					if scenario == "reuse" {
						enc.Encode([]payload{{"number": 9, "head": payload{"ref": branch}, "html_url": "link"}})
					} else {
						w.Write([]byte("[]"))
					}
				case "POST /repos/a/b/pulls":
					posts++
					var body map[string]string
					if json.NewDecoder(r.Body).Decode(&body) != nil || !strings.Contains(body["body"], "Closes #8") || body["head"] != branch || body["base"] != "main" {
						t.Error("bad PR")
					}
					enc.Encode(payload{"number": 9, "html_url": "link"})
				case "POST /dispatches/1/heartbeat":
				case "PATCH /dispatches/1":
					if json.NewDecoder(r.Body).Decode(&patch) != nil {
						t.Error("bad patch")
					}
					w.WriteHeader(204)
				default:
					t.Error(path)
					w.WriteHeader(404)
				}
			}))
			f := &fakeExecutor{}
			d, e := NewDaemon(Config{PollIntervalSeconds: 1, RunnerID: "test", ControlPlaneURL: srv.URL, Agents: []AgentConfig{{Name: "test", Adapter: "codex", Roles: []string{role}}}}, f)
			if e != nil {
				t.Fatal(e)
			}
			e = d.Run(ctx)
			srv.Close()
			if e != nil || !f.clean || patch["status"] != "succeeded" || patch["output_md"] != "assessment" {
				t.Fatal(e, patch)
			}
			if role == "arbiter" {
				if f.push || gets+posts != 0 || patch["stage"] != "done" {
					t.Fatal("read only")
				}
				return
			}
			if !f.push || gets != 1 || posts != map[string]int{"create": 1}[scenario] || patch["stage"] != "pr_open" || patch["pr_number"] != float64(9) || patch["pr_url"] != "link" || patch["branch"] != branch {
				t.Fatal(patch)
			}
		})
	}
}
func TestWorktree(t *testing.T) {
	ctx := t.Context()
	l := LocalProcessExecutor{WorkRoot: t.TempDir()}
	src := t.TempDir()
	for _, args := range [][]string{{"init", "-b", "main"}, {"-c", "user.name=test", "-c", "user.email=test@example.invalid", "commit", "--allow-empty", "-m", "initial"}} {
		if _, e := l.git(ctx, src, "", args...); e != nil {
			t.Fatal(e)
		}
	}
	gitPath, e := exec.LookPath("git")
	if e != nil {
		t.Fatal(e)
	}
	srv := httptest.NewServer(&cgi.Handler{Path: gitPath, Args: []string{"http-backend"}, Env: []string{"GIT_HTTP_EXPORT_ALL=1", "GIT_PROJECT_ROOT=" + filepath.ToSlash(src), "REMOTE_USER=test"}})
	defer srv.Close()
	for i := range 2 {
		s := WorkSpec{Owner: "a", Repo: "b", Branch: "topic", BaseBranch: "main", CloneURL: srv.URL + "/.git", DispatchID: int64(i + 1)}
		dir, cleanup, e := l.Prepare(ctx, s)
		if e != nil {
			t.Fatal(e)
		}
		if i == 0 {
			if e = os.WriteFile(filepath.Join(dir, "file"), []byte("content"), 0600); e != nil {
				t.Fatal(e)
			}
		}
		changed, e := l.CommitAndPush(ctx, dir, s.Branch, "change", "")
		cleanup()
		if e != nil || changed != (i == 0) {
			t.Fatal(changed, e)
		}
		if _, e = os.Stat(dir); !os.IsNotExist(e) {
			t.Fatal("cleanup")
		}
	}
}
func TestConfig(t *testing.T) {
	c, e := LoadConfig("../../deploy/runner.example.json")
	if e != nil || len(c.Agents) != 5 || c.GiteaBaseURL != "https://git.example.com" || c.Agents[0].TimeoutSeconds != 900 || c.LeaseSeconds != 120 {
		t.Fatal("config defaults", e)
	}
}
