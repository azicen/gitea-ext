package domain

import (
	"context"
	"time"
)

type Repository interface {
	Create(context.Context, *Ruling) error
	Get(context.Context, int64) (*Ruling, error)
	List(context.Context, ListFilter) ([]Ruling, error)
	Decide(context.Context, int64, DecideInput, time.Time) error
	AddAmendment(context.Context, *Amendment) error
}
