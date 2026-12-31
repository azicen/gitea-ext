package infras

import (
	"context"
	"gitea-ext/module/repo/domain"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
	"strings"
	"time"
)

type Repository struct{ db *gorm.DB }

func NewRepository(db *gorm.DB) *Repository { return &Repository{db} }
func (r *Repository) Get(ctx context.Context, o, n string) (*domain.RepoConfig, bool, error) {
	var m RepoConfigModel
	q := r.db.WithContext(ctx).Where("owner = ? AND repo = ?", strings.ToLower(o), strings.ToLower(n)).Limit(1).Find(&m)
	if q.Error != nil || q.RowsAffected == 0 {
		return nil, false, q.Error
	}
	c := domain.RepoConfig(m)
	return &c, true, nil
}

func (r *Repository) Upsert(ctx context.Context, c domain.RepoConfig) (domain.RepoConfig, error) {
	m := RepoConfigModel(c)
	m.Owner = strings.ToLower(c.Owner)
	m.Repo = strings.ToLower(c.Repo)
	m.UpdatedAt = time.Now().UTC()
	err := r.db.WithContext(ctx).Clauses(clause.OnConflict{Columns: []clause.Column{{Name: "owner"}, {Name: "repo"}}, UpdateAll: true}).Create(&m).Error
	return domain.RepoConfig(m), err
}

func (r *Repository) List(ctx context.Context) ([]domain.RepoConfig, error) {
	return list(r.db.WithContext(ctx))
}

func (r *Repository) ListEnabled(ctx context.Context) ([]domain.RepoConfig, error) {
	return list(r.db.WithContext(ctx).Where("enabled = ?", true))
}

func list(db *gorm.DB) ([]domain.RepoConfig, error) {
	var rows []domain.RepoConfig
	err := db.Model(&RepoConfigModel{}).Order("owner,repo").Find(&rows).Error
	return rows, err
}
