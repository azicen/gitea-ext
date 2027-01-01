package infras

import (
	"context"
	"gitea-ext/module/ruling/domain"
	"gorm.io/gorm"
	"slices"
	"time"
)

type Repository struct{ db *gorm.DB }

func NewRepository(db *gorm.DB) *Repository { return &Repository{db} }
func (r *Repository) Create(ctx context.Context, v *domain.Ruling) error {
	return r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		// Allocate the sequence in the first write, without a separate read snapshot.
		err := tx.Raw(`INSERT INTO rulings(repo_id,owner,repo,seq,code,title,category,status,arbiter,body_md,created_at,resolved_at,override_tier,override_agent)
SELECT ?,?,?,n,'R'||n,?,?,?,?,?,?,?,?,? FROM
(SELECT COALESCE(MAX(seq),0)+1 AS n FROM rulings WHERE repo_id=? AND (repo_id>0 OR (owner=? AND repo=?)))
RETURNING id,seq,code`, v.RepoID, v.Owner, v.Repo, v.Title, v.Category, v.Status, v.Arbiter, v.BodyMD, v.CreatedAt, v.ResolvedAt, v.OverrideTier, v.OverrideAgent, v.RepoID, v.Owner, v.Repo).Row().Scan(&v.ID, &v.Seq, &v.Code)
		if err != nil {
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
func (r *Repository) List(ctx context.Context, f domain.ListFilter) ([]domain.Ruling, error) {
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
	if f.Category != "" {
		q = q.Where("category=?", f.Category)
	}
	if f.IssueNumber > 0 {
		q = q.Where("id IN (?)", db.Model(&issue{}).Select("ruling_id").Where("issue_number=?", f.IssueNumber))
	}
	return load(db, q.Order("seq DESC"))
}
func load(db, q *gorm.DB) ([]domain.Ruling, error) {
	var rows []record
	if err := q.Find(&rows).Error; err != nil {
		return nil, err
	}
	items := make([]domain.Ruling, len(rows))
	byID := make(map[int64]*domain.Ruling, len(rows))
	for i, row := range rows {
		items[i] = domain.Ruling(row)
		items[i].IssueNumbers = []int64{}
		byID[row.ID] = &items[i]
	}
	for batch := range slices.Chunk(rows, 500) {
		ids := make([]int64, len(batch))
		for i, row := range batch {
			ids[i] = row.ID
		}
		var links []issue
		if err := db.Where("ruling_id IN ?", ids).Order("issue_number").Find(&links).Error; err != nil {
			return nil, err
		}
		for _, link := range links {
			item := byID[link.ParentID]
			item.IssueNumbers = append(item.IssueNumbers, link.IssueNumber)
		}
		var counts []struct {
			RulingID int64
			Total    int
		}
		if err := db.Model(&amendment{}).Select("ruling_id,count(*) AS total").Where("ruling_id IN ?", ids).Group("ruling_id").Scan(&counts).Error; err != nil {
			return nil, err
		}
		for _, c := range counts {
			byID[c.RulingID].AmendmentCount = c.Total
		}
	}
	return items, nil
}
func (r *Repository) Get(ctx context.Context, id int64) (*domain.Ruling, error) {
	db := r.db.WithContext(ctx)
	items, err := load(db, db.Model(&record{}).Where("id=?", id))
	if err != nil {
		return nil, err
	}
	if len(items) == 0 {
		return nil, domain.ErrNotFound
	}
	if err := db.Model(&amendment{}).Where("ruling_id=?", id).Order("id ASC").Find(&items[0].Amendments).Error; err != nil {
		return nil, err
	}
	items[0].AmendmentCount = len(items[0].Amendments)
	return &items[0], nil
}
func (r *Repository) AddAmendment(ctx context.Context, a *domain.Amendment) error {
	return r.db.WithContext(ctx).Create((*amendment)(a)).Error
}
func (r *Repository) Decide(ctx context.Context, id int64, in domain.DecideInput, now time.Time) error {
	result := r.db.WithContext(ctx).Model(&record{}).Where("id=? AND status=?", id, domain.StatusPending).Updates(map[string]any{"status": domain.StatusResolved, "category": in.Category, "user_decision_md": in.DecisionMD, "resolved_at": now, "override_tier": in.OverrideTier, "override_agent": in.OverrideAgent})
	if result.Error != nil {
		return result.Error
	}
	if result.RowsAffected == 0 {
		return domain.ErrConflict
	}
	return nil
}
