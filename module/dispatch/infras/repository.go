package infras

import (
	"context"
	"gitea-ext/module/dispatch/domain"
	"gorm.io/gorm"
	"slices"
	"time"
)

type Repository struct{ db *gorm.DB }

func NewRepository(db *gorm.DB) *Repository { return &Repository{db} }
func (r *Repository) Create(ctx context.Context, v *domain.DispatchRun) error {
	return r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if err := tx.Create((*record)(v)).Error; err != nil {
			return err
		}
		links := make([]issue, 0, len(v.IssueNumbers))
		for _, n := range v.IssueNumbers {
			links = append(links, issue{v.ID, n})
		}
		if len(links) == 0 {
			return nil
		}
		return tx.CreateInBatches(links, 400).Error
	})
}
func (r *Repository) List(ctx context.Context, f domain.ListFilter) ([]domain.DispatchRun, error) {
	db := r.db.WithContext(ctx)
	q := db.Model(&record{})
	if f.RepoID > 0 {
		q = q.Where("repo_id=?", f.RepoID)
	} else {
		q = q.Where("owner=? AND repo=?", f.Owner, f.Repo)
	}
	if f.Status != "" {
		q = q.Where("status=?", f.Status)
	}
	if f.Agent != "" {
		q = q.Where("agent_name=?", f.Agent)
	}
	if f.IssueNumber > 0 {
		q = q.Where("id IN (?)", db.Model(&issue{}).Select("dispatch_id").Where("issue_number=?", f.IssueNumber))
	}
	return load(db, q.Order("created_at DESC, id DESC"))
}
func load(db, q *gorm.DB) ([]domain.DispatchRun, error) {
	var rows []record
	if err := q.Find(&rows).Error; err != nil {
		return nil, err
	}
	items := make([]domain.DispatchRun, len(rows))
	byID := make(map[int64]*domain.DispatchRun, len(rows))
	for i, row := range rows {
		items[i] = domain.DispatchRun(row)
		items[i].IssueNumbers = []int64{}
		byID[row.ID] = &items[i]
	}
	for batch := range slices.Chunk(rows, 500) {
		ids := make([]int64, len(batch))
		for i, row := range batch {
			ids[i] = row.ID
		}
		var links []issue
		if err := db.Where("dispatch_id IN ?", ids).Order("issue_number").Find(&links).Error; err != nil {
			return nil, err
		}
		for _, link := range links {
			item := byID[link.ParentID]
			item.IssueNumbers = append(item.IssueNumbers, link.IssueNumber)
		}

	}
	return items, nil
}
func (r *Repository) Get(ctx context.Context, id int64) (*domain.DispatchRun, error) {
	db := r.db.WithContext(ctx)
	items, err := load(db, db.Model(&record{}).Where("id=?", id))
	if err != nil {
		return nil, err
	}
	if len(items) == 0 {
		return nil, domain.ErrNotFound
	}

	return &items[0], nil
}
func (r *Repository) Update(ctx context.Context, id int64, in domain.UpdateInput, now time.Time) error {
	values := map[string]any{}
	if in.Tier != nil {
		values["tier"] = *in.Tier
	}
	if in.Effort != nil {
		values["effort"] = *in.Effort
	}
	if in.RunnerID != nil {
		values["runner_id"] = *in.RunnerID
	}
	if in.ReworkRound != nil {
		values["rework_round"] = *in.ReworkRound
	}
	if in.PreferredAgent != nil {
		values["preferred_agent"] = *in.PreferredAgent
	}
	if in.ExcludeAgent != nil {
		values["exclude_agent"] = *in.ExcludeAgent
	}
	if in.ReviewVerdict != nil {
		values["review_verdict"] = *in.ReviewVerdict
	}
	if in.MergeSHA != nil {
		values["merge_sha"] = *in.MergeSHA
	}
	if in.Branch != nil {
		values["branch"] = *in.Branch
	}
	if in.PRNumber != nil {
		values["pr_number"] = *in.PRNumber
	}
	if in.PRURL != nil {
		values["pr_url"] = *in.PRURL
	}
	if in.Stage != nil {
		values["stage"] = *in.Stage
	}
	if in.ModelName != nil {
		values["model_name"] = *in.ModelName
	}

	if in.OutputMD != nil {
		values["output_md"] = *in.OutputMD
	}
	if in.DurationMs != nil {
		values["duration_ms"] = *in.DurationMs
	}
	if in.Status != nil {
		values["status"] = *in.Status
		if *in.Status == domain.StatusQueued {
			values["finished_at"] = nil
			values["lease_expires_at"] = nil
		} else if *in.Status != domain.StatusRunning {
			values["finished_at"] = gorm.Expr("COALESCE(finished_at, ?)", now)
		}
	}
	if in.FinishedAt != nil {
		values["finished_at"] = *in.FinishedAt
	}
	if len(values) == 0 {
		return nil
	}
	values["updated_at"] = now
	return affected(r.db.WithContext(ctx).Model(&record{}).Where("id=? AND status<>?", id, domain.StatusCancelled).Updates(values))
}

func (r *Repository) Transaction(ctx context.Context, fn func(domain.Repository) error) error {
	return r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error { return fn(NewRepository(tx)) })
}

func (r *Repository) Cancel(ctx context.Context, id int64, now time.Time) error {
	q := r.db.WithContext(ctx).Exec(`UPDATE dispatch_runs SET status='cancelled',stage='cancelled',finished_at=?,updated_at=?,lease_expires_at=NULL WHERE id=? AND status IN ('queued','running')`, now, now, id)
	if q.Error == nil && q.RowsAffected == 0 {
		return domain.ErrInvalid
	}
	return q.Error
}
