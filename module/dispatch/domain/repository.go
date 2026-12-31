package domain

import (
	"context"
	"time"
)

type Repository interface {
	Create(context.Context, *DispatchRun) error
	Get(context.Context, int64) (*DispatchRun, error)
	List(context.Context, ListFilter) ([]DispatchRun, error)
	Update(context.Context, int64, UpdateInput, time.Time) error
}
