package domain

import (
	"context"
	"time"
)

type Repository interface {
	ListAccountTokens(context.Context) ([]AccountTokenSummary, error)
	UpsertAccountToken(context.Context, string, string) (AccountTokenSummary, error)
	DeleteAccountToken(context.Context, string) error
	GetAccountToken(context.Context, string) (string, error)
	Transaction(context.Context, func(Repository) error) error
	RegisterRunner(context.Context, string, []RunnerHarness) error
	HeartbeatRunner(context.Context, string) error
	ListRunners(context.Context) ([]AgentRunner, error)
	DeleteAgent(context.Context, string) error
	ListHarnesses(context.Context) ([]HarnessInfo, error)
	ListAgents(context.Context) ([]Agent, error)
	UpsertAgent(context.Context, Agent) error
	Cancel(context.Context, int64, time.Time) error
	ClaimDispatch(context.Context, ClaimInput) (*DispatchRun, error)
	HeartbeatDispatch(context.Context, int64, string, string, int) error
	Create(context.Context, *DispatchRun) error
	Get(context.Context, int64) (*DispatchRun, error)
	List(context.Context, ListFilter) ([]DispatchRun, error)
	Update(context.Context, int64, UpdateInput, time.Time) error
}
