package domain

import (
	"context"
	"errors"
	repo "gitea-ext/module/repo/domain"
	"gitea-ext/pkg/gitea"
	"strings"
)

func (s *Service) AutoTick(ctx context.Context) error {
	configs, err := s.quality.settings.ListConfigs(ctx)
	if err != nil {
		return err
	}
	var errs []error
	for _, cfg := range configs {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		if err := s.schedule(ctx, cfg); err != nil {
			errs = append(errs, err)
		}
	}
	return errors.Join(errs...)
}
func (s *Service) AutoScheduleRepo(ctx context.Context, owner, name string) error {
	st, err := s.quality.settings.GetRepoStatus(ctx, owner, name)
	if err != nil {
		return err
	}
	return s.schedule(ctx, st.Config)
}
func (s *Service) schedule(ctx context.Context, cfg repo.RepoConfig) error {
	if !cfg.Enabled || cfg.Paused {
		return nil
	}
	if _, busy := s.quality.scheduling.LoadOrStore(cfg.RepoID, true); busy {
		return nil
	}
	defer s.quality.scheduling.Delete(cfg.RepoID)
	runs, err := s.repo.List(ctx, ListFilter{RepoID: cfg.RepoID})
	if err != nil {
		return err
	}
	var errs []error
	if cfg.EnableDispatches {
		if err := s.enqueueReady(ctx, cfg, runs); err != nil {
			errs = append(errs, err)
		}
	}
	for _, r := range runs {
		if r.Role == "executor" && r.Status == StatusSucceeded && r.Stage == "pr_open" && r.PRNumber > 0 {
			if err := s.advancePR(ctx, cfg, r); err != nil {
				errs = append(errs, err)
			}
		}
	}
	return errors.Join(errs...)
}

func (s *Service) enqueueReady(ctx context.Context, cfg repo.RepoConfig, runs []DispatchRun) error {
	issues, err := s.quality.client.ListIssues(ctx, cfg.Owner, cfg.Repo, gitea.AuthHeaders{})
	if err != nil {
		return err
	}
	// Runs are newest first. Older active claims still block the issue.
	blocked := map[int64]bool{}
	for _, r := range runs {
		for _, n := range r.IssueNumbers {
			if r.Status == StatusQueued || r.Status == StatusRunning {
				blocked[n] = true
				continue
			}
			if _, seen := blocked[n]; seen {
				continue
			}
			switch r.Stage {
			case "pr_open", "ci_pending", "ci_success", "reviewing", "reworking", "rebasing", "escalated", "reviewed":
				blocked[n] = true
			default:
				blocked[n] = false
			}
		}
	}
	for _, issue := range issues {
		if issue.State != "open" || issue.PullRequest != nil || blocked[issue.Number] {
			continue
		}
		ready, tier := false, "medium"
		for _, l := range issue.Labels {
			if l.Name == "status/ready" {
				ready = true
			}
			if t, ok := strings.CutPrefix(l.Name, "tier/"); ok && ValidTier(t) {
				tier = t
			}
		}
		if !ready {
			continue
		}
		_, err = s.Create(ctx, CreateInput{RepoID: cfg.RepoID, Owner: cfg.Owner, Repo: cfg.Repo, Title: issue.Title, Tier: tier, Role: "executor", Stage: "queued", Status: StatusQueued, IssueNumbers: []int64{issue.Number}, PromptMD: issue.Body})
		if err != nil {
			return err
		}
		blocked[issue.Number] = true
	}
	return nil
}

func (s *Service) advancePR(ctx context.Context, cfg repo.RepoConfig, r DispatchRun) error {
	c := s.quality.client
	pr, err := c.GetPullRequest(ctx, cfg.Owner, cfg.Repo, r.PRNumber)
	if err != nil {
		return err
	}
	switch {
	case pr.Merged || pr.State != "open":
		stage := "closed"
		if pr.Merged {
			stage = "merged"
		}
		_, err = s.Update(ctx, r.ID, UpdateInput{Stage: &stage})
		return err
	case pr.Draft:
		return nil
	case pr.Mergeable != nil && !*pr.Mergeable:
		_, err = s.transition(ctx, r.ID, func(run *DispatchRun, current repo.RepoConfig) (UpdateInput, *CreateInput, error) {
			if run.Stage != "pr_open" || current.Paused {
				return UpdateInput{}, nil, ErrInvalid
			}
			stage := "conflict"
			return UpdateInput{Stage: &stage}, followUp(run, current.MaxReworkRounds, "rebasing", "解决合并冲突并 rebase 到最新目标分支。"), nil
		})
		return err
	case pr.HeadSHA == "":
		return nil
	}
	cs, err := c.GetCombinedCommitStatus(ctx, cfg.Owner, cfg.Repo, pr.HeadSHA)
	if err != nil {
		return err
	}
	state := cs.State
	switch {
	case cs.TotalCount == 0:
		if cfg.RequireCI {
			return nil
		}
		state = "success"
	case state == "error":
		state = "failure"
	case state != "failure" && state != "success":
		return nil
	}
	var lines []string
	for _, check := range cs.Statuses {
		if check.State == state || state == "failure" && check.State == "error" {
			lines = append(lines, check.Context+" ("+check.State+"): "+check.Description)
		}
	}
	_, err = s.ReportCI(ctx, r.ID, CIInput{State: state, LogExcerpt: strings.Join(lines, "\n")})
	return err
}
