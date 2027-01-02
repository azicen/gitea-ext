package runner

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"gitea-ext/module/dispatch/domain"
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
func (f *fakeExecutor) Run(_ context.Context, _ string, cmd CommandSpec) (RunOutput, error) {
	if strings.Contains(cmd.Stdin, "Role: reviewer") {
		return RunOutput{Stdout: "VERDICT: APPROVED\nassessment"}, nil
	}
	return RunOutput{Stdout: "assessment"}, nil
}
func (f *fakeExecutor) CommitAndPush(context.Context, string, string, string, string) (bool, error) {
	f.push = true
	return true, nil
}
func TestDaemon(t *testing.T) {
	for _, scenario := range []string{"create", "reuse", "arbiter", "reviewer", "bound"} {
		t.Run(scenario, func(t *testing.T) {
			token := rand.Text()
			t.Setenv("RUNNER_TOKEN", token)
			ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
			defer cancel()
			role := "executor"
			if IsReadOnlyRole(scenario) {
				role = scenario
			}
			t.Setenv("GITEA_TOKEN", "")
			bound := scenario == "bound"
			bot := rand.Text()
			user := ""
			var pr int
			if bound {
				role = "reviewer"
				user = "bot"
				pr = 9
				t.Setenv("GITEA_TOKEN_BOT", bot)
			}
			var registered, claimed, posted bool
			var posts, gets int
			var patch, review payload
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
					enc.Encode(payload{"id": 1, "gitea_username": user, "pr_number": pr, "agent_name": "worker", "harness": "test", "owner": "a", "repo": "b", "role": role, "issue_numbers": []int{8}})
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
				case "POST /repos/a/b/pulls/9/reviews":
					var body map[string]string
					if r.Header.Get("Authorization") != "token "+bot || json.NewDecoder(r.Body).Decode(&body) != nil || body["event"] != "APPROVED" || body["body"] != "assessment" {
						t.Error("invalid bot review")
					}
					posted = true
				case "POST /dispatches/1/review":
					if posted != bound {
						t.Error("unexpected review order")
					}
					if r.URL.Path != "/api/v1/dispatches/1/review" || json.NewDecoder(r.Body).Decode(&review) != nil {
						t.Error("bad review")
					}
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
			d, e := NewDaemon(Config{PollIntervalSeconds: 1, RunnerID: "test", ControlPlaneURL: srv.URL, Harnesses: []HarnessConfig{{Name: "test", Adapter: "codex"}}}, f)
			if e != nil {
				t.Fatal(e)
			}
			e = d.Run(ctx)
			srv.Close()
			if e != nil || !f.clean || patch["status"] != "succeeded" || patch["output_md"] != "assessment" {
				t.Fatal(e, patch)
			}
			if role == "reviewer" && (review["verdict"] != "approved" || review["summary_md"] != "assessment" || review["post_gitea_review"] != !bound || patch["review_verdict"] != "approved") {
				t.Fatal(review, patch)
			}
			if IsReadOnlyRole(role) {
				if f.push || gets+posts != 0 || (role == "reviewer" && patch["stage"] != nil) || (role != "reviewer" && patch["stage"] != "done") {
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
	srv := gitServer(t, src)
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
		if i == 1 {
			if data, err := os.ReadFile(filepath.Join(dir, "file")); err != nil || string(data) != "content" {
				t.Fatal("missing topic change", err)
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
	if e != nil || len(c.Harnesses) != 6 || c.GiteaBaseURL != "https://git.example.com" || c.Harnesses[0].TimeoutSeconds != 900 || c.LeaseSeconds != 120 {
		t.Fatal("config defaults", e)
	}
}

func TestExtractCommitMessage(t *testing.T) {
	for input, want := range map[string]string{"notes\ncommit_message: fix: retry  \nmore": "fix: retry", "notes": "title", "COMMIT_MESSAGE: ": "title", "COMMIT_MESSAGE: " + strings.Repeat("x", 121): "title", "COMMIT_MESSAGE: a\rb": "title"} {
		if got := extractCommitMessage(input, "title"); got != want {
			t.Errorf("%q: got %q", input, got)
		}
	}
}

func TestParseReviewVerdict(t *testing.T) {
	for input, want := range map[string]string{"VERDICT: APPROVED": "approved", "VERDICT: REQUEST_CHANGES": "changes_requested", "maybe": "changes_requested", "VERDICT: APPROVED?": "changes_requested"} {
		if got, body := parseReviewVerdict(input + "\nnotes"); got != want || !strings.HasSuffix(body, "notes") {
			t.Errorf("%q: %q %q", input, got, body)
		}
	}
}

func TestRebaseConflict(t *testing.T) {
	ctx := t.Context()
	l := LocalProcessExecutor{WorkRoot: t.TempDir()}
	src := t.TempDir()
	git := func(args ...string) {
		if _, err := l.git(ctx, src, "", args...); err != nil {
			t.Fatal(args, err)
		}
	}
	git("init", "-b", "main")
	git("config", "user.name", "test")
	git("config", "user.email", "test@example.invalid")
	git("commit", "--allow-empty", "-m", "initial")
	write := func(dir, value string) {
		if err := os.WriteFile(filepath.Join(dir, "file"), []byte(value), 0600); err != nil {
			t.Fatal(err)
		}
	}
	git("checkout", "-b", "topic")
	write(src, "topic")
	git("add", "file")
	git("commit", "-m", "topic")
	git("checkout", "main")
	write(src, "base")
	git("add", "file")
	git("commit", "-m", "base")
	srv := gitServer(t, src)
	defer srv.Close()
	dir, cleanup, err := l.Prepare(ctx, WorkSpec{Owner: "a", Repo: "b", Branch: "topic", BaseBranch: "main", CloneURL: srv.URL + "/.git"})
	if err != nil {
		t.Fatal(err)
	}
	defer cleanup()
	if clean, files, err := l.RebaseOntoBase(ctx, dir, "main"); err != nil || clean || strings.Join(files, ",") != "file" {
		t.Fatal(clean, files, err)
	}
	write(dir, "resolved")
	if err := l.FinishRebase(ctx, dir); err != nil {
		t.Fatal(err)
	}
	if err := l.ForcePush(ctx, dir, "topic", ""); err != nil {
		t.Fatal(err)
	}
	git("merge-base", "--is-ancestor", "main", "topic")
}

func gitServer(t *testing.T, src string) *httptest.Server {
	t.Helper()
	gitPath, e := exec.LookPath("git")
	if e != nil {
		t.Fatal(e)
	}
	return httptest.NewServer(&cgi.Handler{Path: gitPath, Args: []string{"http-backend"}, Env: []string{"GIT_HTTP_EXPORT_ALL=1", "GIT_PROJECT_ROOT=" + filepath.ToSlash(src), "REMOTE_USER=test"}})
}

type waitingExecutor struct {
	fakeExecutor
	started chan struct{}
}

func (f *waitingExecutor) Run(ctx context.Context, _ string, _ CommandSpec) (RunOutput, error) {
	close(f.started)
	<-ctx.Done()
	return RunOutput{}, ctx.Err()
}
func TestHeartbeatConflictStopsExecution(t *testing.T) {
	f := &waitingExecutor{started: make(chan struct{})}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/v1/repos/a/b":
			json.NewEncoder(w).Encode(payload{"default_branch": "main"})
		case "/api/v1/dispatches/1/heartbeat":
			select {
			case <-f.started:
				w.WriteHeader(http.StatusConflict)
			default:
			}
		default:
			t.Errorf("unexpected %s %s", r.Method, r.URL.Path)
		}
	}))
	defer srv.Close()
	t.Setenv("RUNNER_TOKEN", rand.Text())
	a := HarnessConfig{Name: "test", Adapter: "codex", TimeoutSeconds: 30}
	d, err := NewDaemon(Config{RunnerID: "test", ControlPlaneURL: srv.URL, LeaseSeconds: 3, Harnesses: []HarnessConfig{a}}, f)
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	d.execute(ctx, a, &domain.DispatchRun{ID: 1, Owner: "a", Repo: "b", Role: "executor"})
	if ctx.Err() != nil || !f.clean || f.push {
		t.Fatal("execution did not stop cleanly")
	}
	select {
	case <-f.started:
	default:
		t.Fatal("execution never started")
	}
}

func TestAccountTokens(t *testing.T) {
	c := Config{AccountTokenEnvs: map[string]string{"bot-x": "CUSTOM_SECRET"}}
	h := HarnessConfig{GiteaTokenEnv: "HARNESS_SECRET"}
	c.Harnesses = []HarnessConfig{h}
	for _, k := range []string{"CUSTOM_SECRET", "GITEA_TOKEN_BOT_X", "HARNESS_SECRET", "GITEA_TOKEN"} {
		t.Setenv(k, "")
	}
	for _, k := range []string{"GITEA_TOKEN", "HARNESS_SECRET", "GITEA_TOKEN_BOT_X", "CUSTOM_SECRET"} {
		t.Setenv(k, k)
		want := k
		if k == "GITEA_TOKEN" || k == "HARNESS_SECRET" {
			want = "managed"
		}
		if resolveGiteaToken(c, h, "bot-x", "managed") != want {
			t.Fatal("wrong token priority", k)
		}
		if resolveGiteaToken(c, h, "bot-x", "") != k {
			t.Fatal(k)
		}
	}
	c.GiteaTokenEnv = "GLOBAL_SECRET"
	if got := filteredEnv([]string{"GLOBAL_SECRET=x", "GITEA_TOKEN_OTHER=x", "CUSTOM_SECRET=x", "HARNESS_SECRET=x", "SAFE=y"}, c.tokenEnvs()); len(got) != 1 || got[0] != "SAFE=y" {
		t.Fatal("unexpected child environment")
	}
}
