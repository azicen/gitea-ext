package runner

import (
	"context"
	"time"
)

type Outcome string

const (
	OutcomeSucceeded     Outcome = "succeeded"
	OutcomeBlocked       Outcome = "blocked"
	OutcomeQuotaExceeded Outcome = "quota_exceeded"
	OutcomeFailed        Outcome = "failed"
)

type TaskRequest struct {
	DispatchID                                        int64
	Owner, Repo, Role, WorkDir, Prompt, Model, Effort string
	Timeout                                           time.Duration
	IssueNumbers                                      []int64
}
type TaskResult struct {
	Outcome         Outcome
	Summary, Output string
	DurationMs      int64
	ExitCode        int
}
type CommandSpec struct {
	Name  string
	Args  []string
	Stdin string
}
type WorkSpec struct {
	DispatchID                                       int64
	Owner, Repo, CloneURL, BaseBranch, Branch, Token string
}
type RunOutput struct {
	ExitCode       int
	Stdout, Stderr string
}
type Adapter interface {
	BuildCommand(TaskRequest) (CommandSpec, error)
	ClassifyResult(int, string, string) TaskResult
}
type Executor interface {
	Prepare(context.Context, WorkSpec) (string, func(), error)
	Run(context.Context, string, CommandSpec) (RunOutput, error)
}
type Publisher interface {
	CommitAndPush(context.Context, string, string, string, string) (bool, error)
}

func IsReadOnlyRole(role string) bool {
	return role == "arbiter" || role == "reviewer" || role == "planner"
}

type differ interface {
	DiffFromBase(context.Context, string, string, int) (string, error)
}

type rebaser interface {
	RebaseOntoBase(context.Context, string, string) (bool, []string, error)
	FinishRebase(context.Context, string) error
	ForcePush(context.Context, string, string, string) error
}
