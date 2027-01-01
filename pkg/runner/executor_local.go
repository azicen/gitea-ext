package runner

import (
	"bytes"
	"context"
	"encoding/base64"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

type LocalProcessExecutor struct {
	WorkRoot     string
	GiteaBaseURL string
	TokenEnvs    []string
	mu           sync.Mutex
}

func (l *LocalProcessExecutor) env() []string {
	return filteredEnv(os.Environ(), l.TokenEnvs)
}

func filteredEnv(source, tokenEnvs []string) []string {
	deny := map[string]bool{"RUNNER_TOKEN": true, "GITEA_TOKEN": true}
	for _, s := range tokenEnvs {
		deny[strings.ToUpper(s)] = true
	}
	env := []string{}
	for _, v := range source {
		k, _, _ := strings.Cut(v, "=")
		k = strings.ToUpper(k)
		if !deny[k] && !strings.HasPrefix(k, "GITEA_TOKEN_") && !strings.HasPrefix(k, "GIT_CONFIG_") {
			env = append(env, v)
		}
	}
	return env
}
func (l *LocalProcessExecutor) Run(ctx context.Context, dir string, s CommandSpec) (RunOutput, error) {
	cmd := exec.CommandContext(ctx, s.Name, s.Args...)
	cmd.Dir = dir
	cmd.Env = l.env()
	cmd.Stdin = strings.NewReader(s.Stdin)
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	cmd.WaitDelay = 2 * time.Second
	e := cmd.Run()
	var exit *exec.ExitError
	if errors.As(e, &exit) {
		e = ctx.Err()
	}
	return RunOutput{cmd.ProcessState.ExitCode(), stdout.String(), stderr.String()}, e
}
func (l *LocalProcessExecutor) git(ctx context.Context, dir, token string, args ...string) (string, error) {
	cmd := exec.CommandContext(ctx, "git", append([]string{"-c", "core.hooksPath=" + os.DevNull, "-c", "credential.helper=", "-c", "http.followRedirects=false"}, args...)...)
	cmd.Dir = dir
	cmd.Env = append(l.env(), "GIT_TERMINAL_PROMPT=0")
	if token != "" {
		key := "http.extraHeader"
		if l.GiteaBaseURL != "" {
			key = "http." + strings.TrimRight(l.GiteaBaseURL, "/") + "/.extraHeader"
		}
		auth := base64.StdEncoding.EncodeToString([]byte("oauth2:" + token))
		cmd.Env = append(cmd.Env, "GIT_CONFIG_COUNT=1", "GIT_CONFIG_KEY_0="+key, "GIT_CONFIG_VALUE_0=Authorization: Basic "+auth)
	}
	b, e := cmd.Output()
	if e != nil {
		return "", fmt.Errorf("git %s failed", args[0])
	}
	return strings.TrimSpace(string(b)), nil
}
func (l *LocalProcessExecutor) Prepare(ctx context.Context, s WorkSpec) (string, func(), error) {
	if !segment.MatchString(s.Owner) || !segment.MatchString(s.Repo) || s.Branch == "" || strings.HasPrefix(s.Branch, "-") {
		return "", nil, errors.New("invalid work spec")
	}
	if l.GiteaBaseURL != "" && (!validURL(s.CloneURL) || !strings.HasPrefix(s.CloneURL, strings.TrimRight(l.GiteaBaseURL, "/")+"/")) {
		return "", nil, errors.New("unexpected clone URL")
	}
	root, e := filepath.Abs(l.WorkRoot)
	if e != nil {
		return "", nil, e
	}
	mirror := filepath.Join(root, "mirrors", s.Owner, s.Repo+".git")
	dir := filepath.Join(root, "wt", fmt.Sprintf("dispatch-%d", s.DispatchID))
	l.mu.Lock()
	defer l.mu.Unlock()
	for _, p := range []string{mirror, dir} {
		if e = os.MkdirAll(filepath.Dir(p), 0700); e != nil {
			return "", nil, e
		}
	}
	if _, e = os.Stat(mirror); os.IsNotExist(e) {
		_, e = l.git(ctx, "", s.Token, "clone", "--bare", "--", s.CloneURL, mirror)
	} else if e == nil {
		var remote string
		remote, e = l.git(ctx, mirror, "", "remote", "get-url", "origin")
		if filepath.ToSlash(remote) != filepath.ToSlash(s.CloneURL) {
			return "", nil, errors.New("unexpected remote")
		}
	}
	if e != nil {
		return "", nil, e
	}
	// Bare clones have no default remote-tracking refspec.
	if _, e = l.git(ctx, mirror, s.Token, "fetch", "--prune", "origin", "+refs/heads/*:refs/remotes/origin/*"); e != nil {
		return "", nil, e
	}
	if _, e = l.git(ctx, mirror, "", "worktree", "add", "-B", s.Branch, dir, "origin/"+s.BaseBranch); e != nil {
		return "", nil, e
	}
	return dir, func() {
		l.mu.Lock()
		defer l.mu.Unlock()
		c, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		l.git(c, mirror, "", "worktree", "remove", "--force", dir)
	}, nil
}
func (l *LocalProcessExecutor) CommitAndPush(ctx context.Context, dir, branch, message, token string) (bool, error) {
	status, e := l.git(ctx, dir, "", "status", "--porcelain")
	if e != nil || status == "" {
		return false, e
	}
	if _, e = l.git(ctx, dir, "", "add", "-A"); e != nil {
		return false, e
	}
	if _, e = l.git(ctx, dir, "", "-c", "user.name=gitea-ext-runner", "-c", "user.email=runner@example.invalid", "commit", "-m", message); e != nil {
		return false, e
	}
	_, e = l.git(ctx, dir, token, "push", "-u", "origin", "HEAD:refs/heads/"+branch)
	return true, e
}
