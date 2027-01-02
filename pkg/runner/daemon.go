package runner

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"gitea-ext/module/dispatch/domain"
	"gitea-ext/pkg/gitea"
	"log"
	"os"
	"slices"
	"strings"
	"sync"
	"unicode/utf8"

	"time"
)

type Daemon struct {
	cfg      Config
	control  *ControlClient
	executor Executor
}

func NewDaemon(c Config, ex Executor) (*Daemon, error) {
	if e := c.defaults(); e != nil {
		return nil, e
	}
	token := os.Getenv(c.RunnerTokenEnv)
	if strings.TrimSpace(token) == "" {
		return nil, errors.New("missing runner credential")
	}
	if ex == nil {
		ex = &LocalProcessExecutor{}
	}
	if l, ok := ex.(*LocalProcessExecutor); ok {
		l.WorkRoot = c.WorkRoot
		l.GiteaBaseURL = c.GiteaBaseURL
		l.TokenEnvs = append(l.TokenEnvs, c.tokenEnvs()...)
	}
	return &Daemon{c, NewControlClient(c.ControlPlaneURL, token), ex}, nil
}
func seconds(n int) time.Duration { return time.Duration(n) * time.Second }
func ticks(ctx context.Context, interval time.Duration, f func()) {
	ticker := time.NewTicker(interval)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			f()
		}
	}
}
func (d *Daemon) Run(ctx context.Context) error {
	c := d.cfg
	var caps []domain.RunnerHarness
	semaphores := map[string]chan struct{}{}
	tokenEnvs := c.tokenEnvs()
	for _, a := range c.Harnesses {
		models, efforts, modelEfforts := discoverCapabilitiesDetailed(a, tokenEnvs)
		caps = append(caps, domain.RunnerHarness{AvailableModels: models, AvailableEfforts: efforts, ModelEfforts: modelEfforts, Name: a.Name, Adapter: a.Adapter, MaxConcurrency: a.MaxConcurrency})
		semaphores[a.Name] = make(chan struct{}, a.MaxConcurrency)
	}
	if d.control.RegisterRunner(ctx, c.RunnerID, caps) != nil {
		return errors.New("runner registration failed")
	}
	var wg sync.WaitGroup
	wg.Go(func() {
		ticks(ctx, seconds(c.HeartbeatIntervalSeconds), func() {
			if d.control.HeartbeatRunner(ctx, c.RunnerID) != nil {
				log.Print("runner heartbeat failed")
			}
		})
	})
	poll := func() {
		var free []string
		for _, a := range c.Harnesses {
			if s := semaphores[a.Name]; len(s) < cap(s) {
				free = append(free, a.Name)
			}
		}
		if len(free) == 0 {
			return
		}
		v, e := d.control.ClaimDispatch(ctx, c.RunnerID, free, c.LeaseSeconds)
		if e != nil && e != ErrAgentBusy {
			log.Print("claim failed")
		}
		if e != nil || v == nil || !slices.Contains(free, v.Harness) {
			return
		}
		for _, a := range c.Harnesses {
			if a.Name == v.Harness {
				s := semaphores[a.Name]
				s <- struct{}{}
				wg.Go(func() { defer func() { <-s }(); d.execute(ctx, a, v) })
				return
			}
		}
	}
	poll()
	ticks(ctx, seconds(c.PollIntervalSeconds), poll)
	wg.Wait()
	return nil
}
func (a HarnessConfig) adapter() Adapter {
	switch a.Adapter {
	case "codex":
		return CodexAdapter{a.ExtraArgs}
	case "claude":
		return ClaudeAdapter{a.ExtraArgs}
	default:
		return CommandAdapter{a.Command, a.ExtraArgs}
	}
}
func (d *Daemon) execute(parent context.Context, a HarnessConfig, v *domain.DispatchRun) {
	start := time.Now()
	ctx, cancel := context.WithCancel(parent)
	defer cancel()
	lease := seconds(d.cfg.LeaseSeconds)
	var mu sync.Mutex
	stage := "preparing"
	renew := func(next string) bool {
		mu.Lock()
		defer mu.Unlock()
		if next != "" {
			stage = next
		}
		hb, stop := context.WithTimeout(ctx, lease/3)
		defer stop()
		if d.control.HeartbeatDispatch(hb, v.ID, d.cfg.RunnerID, stage, d.cfg.LeaseSeconds) != nil {
			cancel()
			return false
		}
		return true
	}
	poll, stopPolling := context.WithCancel(ctx)
	var wg sync.WaitGroup
	wg.Go(func() { ticks(poll, min(lease/3, 5*time.Second), func() { renew("") }) })
	token := resolveGiteaToken(d.cfg, a, v.GiteaUsername, v.GiteaToken)
	v.GiteaToken = ""
	api := gitea.NewClient(d.cfg.GiteaBaseURL, "", token)
	patch := d.perform(ctx, a, v, api, token, renew)
	stopPolling()
	wg.Wait()
	if ctx.Err() != nil || patch == nil {
		return
	}
	patch["duration_ms"] = time.Since(start).Milliseconds()
	patch["runner_id"] = d.cfg.RunnerID
	if parent.Err() != nil {
		return
	}
	if d.control.UpdateDispatch(parent, v.ID, patch) != nil {
		log.Printf("dispatch %d update failed", v.ID)
		return
	}
	if patch["status"] != "succeeded" && token != "" && len(v.IssueNumbers) > 0 {
		body := fmt.Sprintf("Dispatch #%d: %s (%s)", v.ID, patch["status"], stage)
		if api.CreateIssueComment(parent, v.Owner, v.Repo, v.IssueNumbers[0], body, gitea.AuthHeaders{}) != nil {
			log.Print("issue comment failed")
		}
	}
}
func (d *Daemon) perform(ctx context.Context, a HarnessConfig, v *domain.DispatchRun, api *gitea.Client, token string, advance func(string) bool) payload {
	branch := v.Branch
	if branch == "" {
		branch = fmt.Sprintf("agent/%s/dispatch-%d", a.Name, v.ID)
		if len(v.IssueNumbers) > 0 {
			branch = fmt.Sprintf("agent/%s/issue-%d", a.Name, v.IssueNumbers[0])
		}
	}
	stage := "preparing"
	fail := func(msg string) payload {
		return payload{"status": "failed", "stage": stage, "output_md": msg, "branch": branch}
	}
	if (v.Role != "executor" && !IsReadOnlyRole(v.Role)) || !segment.MatchString(v.Owner) || !segment.MatchString(v.Repo) {
		return fail("Invalid dispatch")
	}
	auth := gitea.AuthHeaders{}
	repo, e := api.GetRepo(ctx, v.Owner, v.Repo, auth)
	if e != nil {
		return fail("Repository lookup failed")
	}
	dir, cleanup, e := d.executor.Prepare(ctx, WorkSpec{v.ID, v.Owner, v.Repo, repo.CloneURL, repo.DefaultBranch, branch, token})
	if e != nil {
		return fail("Worktree preparation failed")
	}
	defer cleanup()
	stage = "running"
	if !advance(stage) {
		return nil
	}
	instruction := "Edit files only. Leave commit and push to the runner."
	if IsReadOnlyRole(v.Role) {
		instruction = "Read only. Return your assessment without modifying files."
	}
	prompt := fmt.Sprintf("Role: %s. %s If blocked, start with BLOCKED:\n%s/%s %v\n%s\n%s", v.Role, instruction, v.Owner, v.Repo, v.IssueNumbers, v.Title, v.PromptMD)

	var rb rebaser
	pushRebase := func(output string) payload {
		stage = "pushing"
		if !advance(stage) {
			return nil
		}
		if rb.ForcePush(ctx, dir, branch, token) != nil {
			return fail("Rebase push failed")
		}
		return payload{"status": "succeeded", "stage": "pr_open", "branch": branch, "pr_number": v.PRNumber, "pr_url": v.PRURL, "output_md": output}
	}
	switch v.Role {
	case "executor":
		if v.Stage == "rebasing" {
			rb, _ = d.executor.(rebaser)
			if rb == nil {
				return fail("Rebasing unavailable")
			}
			clean, files, err := rb.RebaseOntoBase(ctx, dir, repo.DefaultBranch)
			if err != nil {
				return fail("Rebase failed")
			}
			if clean {
				return pushRebase("Auto-rebased cleanly onto base branch")
			}
			prompt += "\nResolve all rebase conflicts, preserving intended changes on both sides. Leave staging, rebase --continue and pushing to the runner. Conflicted files:\n" + strings.Join(files, "\n")
		} else {
			prompt += "\nInclude a line \"COMMIT_MESSAGE: <type>: <concise summary>\" in your final response."
		}
	case "reviewer":
		prompt += "\nStart your final response with either \"VERDICT: APPROVED\" or \"VERDICT: REQUEST_CHANGES\" on the first line, followed by concise Markdown review notes."
		if source, ok := d.executor.(differ); ok {
			diff, err := source.DiffFromBase(ctx, dir, repo.DefaultBranch, 64*1024)
			if err != nil {
				return fail("Review diff failed")
			}
			prompt += "\nDiff from base:\n" + diff
		}
	}
	req := TaskRequest{v.ID, v.Owner, v.Repo, v.Role, dir, prompt, v.ModelName, v.Effort, seconds(a.TimeoutSeconds), v.IssueNumbers}
	run, stop := context.WithTimeout(ctx, req.Timeout)
	var result TaskResult
	if local, ok := d.executor.(*LocalProcessExecutor); ok && a.Adapter == "acp" {
		result, e = RunACP(run, a.Command, a.ExtraArgs, local.TokenEnvs, req)
	} else {
		adapter := a.adapter()
		cmd, err := adapter.BuildCommand(req)
		if err != nil {
			stop()
			return fail("Command construction failed")
		}
		var out RunOutput
		out, e = d.executor.Run(run, dir, cmd)
		result = adapter.ClassifyResult(out.ExitCode, out.Stdout, out.Stderr)
	}
	expired := run.Err() != nil
	stop()
	if e != nil || expired {
		return fail("Agent execution failed or timed out")
	}
	summary := cmp.Or(result.Summary, string(result.Outcome))
	if result.Outcome != OutcomeSucceeded {
		p := fail(string(result.Outcome) + "\n" + summary)
		if result.Outcome != OutcomeFailed {
			p["status"] = "blocked"
		}
		return p
	}
	done := payload{"status": "succeeded", "stage": "done", "output_md": summary}
	if v.Role == "reviewer" {
		verdict, body := parseReviewVerdict(summary)
		if token != "" && v.PRNumber > 0 {
			event := "APPROVED"
			if verdict == "changes_requested" {
				event = "REQUEST_CHANGES"
			}
			if api.CreatePullRequestReview(ctx, v.Owner, v.Repo, v.PRNumber, event, body) != nil {
				return fail("Gitea review submission failed")
			}
		}
		if d.control.SubmitReview(ctx, v.ID, verdict, body, token == "") != nil {
			return fail("Review submission failed")
		}
		delete(done, "stage")
		done["review_verdict"] = verdict
		done["output_md"] = body
	}
	if rb != nil {
		if rb.FinishRebase(ctx, dir) != nil {
			return fail("Rebase resolution failed")
		}
		return pushRebase(summary)
	}
	if v.Role != "executor" {
		return done
	}
	stage = "pushing"
	if !advance(stage) {
		return nil
	}
	pub, ok := d.executor.(Publisher)
	if !ok {
		return fail("Publishing unavailable")
	}
	title := cmp.Or(v.Title, fmt.Sprintf("Dispatch #%d", v.ID))
	changed, e := pub.CommitAndPush(ctx, dir, branch, extractCommitMessage(summary, title), token)
	if e != nil {
		return fail("Commit or push failed")
	}
	if !changed {
		return done
	}
	stage = "pr_creating"
	if !advance(stage) {
		return nil
	}
	pr, e := api.FindOpenPullRequest(ctx, v.Owner, v.Repo, branch, auth)
	if e != nil {
		return fail("Pull request lookup failed")
	}
	if pr == nil {
		body := summary
		for _, n := range v.IssueNumbers {
			body += fmt.Sprintf("\n\nCloses #%d", n)
		}
		created, e := api.CreatePullRequest(ctx, v.Owner, v.Repo, gitea.CreatePullRequestOption{Title: title, Body: body, Head: branch, Base: repo.DefaultBranch}, auth)
		if e != nil {
			return fail("Pull request creation failed")
		}
		pr = &created
	}
	done["stage"] = "pr_open"
	done["branch"] = branch
	done["pr_number"] = pr.Number
	done["pr_url"] = pr.HTMLURL
	return done
}

func extractCommitMessage(summary, fallback string) string {
	for line := range strings.Lines(summary) {
		key, msg, ok := strings.Cut(strings.TrimSpace(line), ":")
		if !ok || !strings.EqualFold(key, "COMMIT_MESSAGE") {
			continue
		}
		msg = strings.TrimSpace(msg)
		if msg != "" && !strings.ContainsAny(msg, "\x00\r\n\u2028\u2029") && utf8.RuneCountInString(msg) <= 120 {
			return msg
		}
		break
	}
	return fallback
}

func parseReviewVerdict(summary string) (string, string) {
	first, body, _ := strings.Cut(strings.TrimSpace(summary), "\n")
	switch strings.TrimSpace(first) {
	case "VERDICT: APPROVED":
		if !strings.Contains(strings.ToUpper(body), "VERDICT:") {
			return "approved", strings.TrimSpace(body)
		}
	case "VERDICT: REQUEST_CHANGES":
		return "changes_requested", strings.TrimSpace(body)
	}
	return "changes_requested", strings.TrimSpace(summary)
}
