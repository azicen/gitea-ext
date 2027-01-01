package server

import (
	"context"
	"gitea-ext/module/repo/domain"
	"log"
	"time"
)

type Reconciler struct {
	Service  *domain.Service
	Interval time.Duration
}

func (r *Reconciler) Run(ctx context.Context) {
	if r.Interval <= 0 {
		return
	}
	initial := true
	for attempt := 0; ctx.Err() == nil; attempt++ {
		run, cancel := context.WithTimeout(ctx, 30*time.Second)
		created, updated, synced, e := r.Service.ReconcileAllManagedRepos(run)
		cancel()
		if created+updated+synced > 0 || e != nil {
			log.Printf("label reconciliation created=%d updated=%d synced=%d error=%v", created, updated, synced, e)
		}
		delay := r.Interval
		if initial && e != nil && attempt < 3 {
			delay = 5 * time.Second
		} else {
			initial = false
		}
		select {
		case <-ctx.Done():
			return
		case <-time.After(delay):
		}
	}
}
