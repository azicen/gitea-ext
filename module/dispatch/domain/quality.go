package domain

import (
	"context"
	repo "gitea-ext/module/repo/domain"
	"gitea-ext/pkg/gitea"
	"sync"
)

type Quality struct {
	settings   *repo.Service
	client     *gitea.Client
	locks      sync.Map
	scheduling sync.Map
}

func (s *Service) ConfigureQuality(settings *repo.Service, client *gitea.Client) {
	s.quality.settings = settings
	s.quality.client = client
}

type CIInput struct {
	State      string `json:"state"`
	LogExcerpt string `json:"log_excerpt"`
}
type ReviewInput struct {
	Verdict         string `json:"verdict"`
	SummaryMD       string `json:"summary_md"`
	PostGiteaReview bool   `json:"post_gitea_review"`
}

// Serialize decisions per repository and reload after waiting for earlier reports.
func (s *Service) transition(ctx context.Context, id int64, fn func(*DispatchRun, repo.RepoConfig) (UpdateInput, *CreateInput, error)) (*DispatchRun, error) {
	run, err := s.Get(ctx, id)
	if err != nil {
		return nil, err
	}
	lock, _ := s.quality.locks.LoadOrStore(run.RepoID, new(sync.Mutex))
	mu := lock.(*sync.Mutex)
	mu.Lock()
	defer mu.Unlock()
	run, err = s.Get(ctx, id)
	if err != nil {
		return nil, err
	}
	cfg := repo.RepoConfig{AutoMerge: true}
	if s.quality.settings != nil {
		st, e := s.quality.settings.Resolve(ctx, run.RepoID, run.Owner, run.Repo, gitea.AuthHeaders{})
		if e != nil {
			return nil, e
		}
		run.Owner, run.Repo = st.Owner, st.Repo
		cfg = st.Config
	}
	if err = cfg.ValidatePolicy(); err != nil {
		return nil, err
	}
	patch, next, err := fn(run, cfg)
	if err != nil {
		return nil, err
	}
	var result *DispatchRun
	err = s.repo.Transaction(ctx, func(tx Repository) error {
		svc := NewService(tx)
		var e error
		result, e = svc.Update(ctx, id, patch)
		if e == nil && next != nil {
			result, e = svc.Create(ctx, *next)
		}
		return e
	})
	return result, err
}

func followUp(run *DispatchRun, limit int, stage, feedback string) *CreateInput {
	in := &CreateInput{RepoID: run.RepoID, Owner: run.Owner, Repo: run.Repo, Title: run.Title, Tier: run.Tier, IssueNumbers: run.IssueNumbers,
		Status: StatusQueued, Branch: run.Branch, PRNumber: run.PRNumber, PRURL: run.PRURL, ReworkRound: run.ReworkRound, Stage: stage}
	switch {
	case stage == "reviewing":
		in.Role = "reviewer"
		in.ExcludeAgent = run.AgentName
		in.PromptMD = "只读审查 PR 差异，核对关联工单的验收要求。"
		if feedback != "" {
			in.PromptMD += "\nCI 检查结果：\n" + feedback
		}
	case run.ReworkRound >= limit:
		in.Role = "arbiter"
		in.Stage = "escalated"
		in.PromptMD = "返工已达上限，请裁决任务难度或指定智能体。\n" + feedback
	default:
		in.Role = "executor"
		in.ReworkRound++
		in.PromptMD = "在原 PR 分支修复问题并重新测试。\n" + feedback
	}
	return in
}

func (s *Service) ReportCI(ctx context.Context, id int64, in CIInput) (*DispatchRun, error) {
	return s.transition(ctx, id, func(run *DispatchRun, cfg repo.RepoConfig) (UpdateInput, *CreateInput, error) {
		if run.Role != "executor" || (run.Stage != "" && run.Stage != "pr_open" && run.Stage != "ci_pending") || (in.State != "success" && in.State != "failure") {
			return UpdateInput{}, nil, ErrInvalid
		}
		stage := "ci_" + in.State
		status := StatusSucceeded
		next := "reviewing"
		if in.State == "failure" {
			next = "reworking"
			status = StatusFailed
		}
		return UpdateInput{Stage: &stage, Status: &status}, followUp(run, cfg.MaxReworkRounds, next, in.LogExcerpt), nil
	})
}

func (s *Service) ReportReview(ctx context.Context, id int64, in ReviewInput) (*DispatchRun, error) {
	return s.transition(ctx, id, func(run *DispatchRun, cfg repo.RepoConfig) (UpdateInput, *CreateInput, error) {
		if run.Role != "reviewer" || run.ReviewVerdict != "" || (in.Verdict != "approved" && in.Verdict != "changes_requested") {
			return UpdateInput{}, nil, ErrInvalid
		}
		status, stage := StatusSucceeded, "reviewed"
		patch := UpdateInput{Status: &status, Stage: &stage, ReviewVerdict: &in.Verdict, OutputMD: &in.SummaryMD}
		client := s.quality.client
		available := client != nil && run.PRNumber > 0
		if available && in.PostGiteaReview {
			event := "APPROVED"
			if in.Verdict == "changes_requested" {
				event = "REQUEST_CHANGES"
			}
			if err := client.CreatePullRequestReview(ctx, run.Owner, run.Repo, run.PRNumber, event, in.SummaryMD); err != nil {
				return patch, nil, err
			}
		}
		if in.Verdict == "changes_requested" {
			return patch, followUp(run, cfg.MaxReworkRounds, "reworking", in.SummaryMD), nil
		}
		if available && cfg.AutoMerge && !cfg.Paused {
			merged, conflict, sha, err := client.MergePullRequest(ctx, run.Owner, run.Repo, run.PRNumber, cfg.MergeStyle, run.Title)
			if err != nil {
				return patch, nil, err
			}
			if conflict {
				return patch, followUp(run, cfg.MaxReworkRounds, "rebasing", "合并冲突，请在原分支 rebase 到最新目标分支并解决冲突。"), nil
			}
			if merged {
				stage = "merged"
				patch.MergeSHA = &sha
				if s.quality.settings != nil {
					s.quality.settings.TriggerReconcileAsync(run.Owner, run.Repo, true, run.RepoID)
				}
			}
		}
		return patch, nil, nil
	})
}
