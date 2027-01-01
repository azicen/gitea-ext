package domain

import (
	"context"
	"time"
)

type Repository interface {
	Transaction(context.Context, func(Repository) error) error
	RegisterRunner(context.Context, string, []RunnerCapability) error
	HeartbeatRunner(context.Context, string) error
	ListRunners(context.Context) ([]AgentRunner, error)
	ListSlots(context.Context) ([]AgentSlot, error)
	UpsertSlot(context.Context, AgentSlot) error
	ClaimDispatch(context.Context, ClaimInput) (*DispatchRun, error)
	HeartbeatDispatch(context.Context, int64, string, string, int) error
	Create(context.Context, *DispatchRun) error
	Get(context.Context, int64) (*DispatchRun, error)
	List(context.Context, ListFilter) ([]DispatchRun, error)
	Update(context.Context, int64, UpdateInput, time.Time) error
}
