package infras

import (
	"context"
	"errors"
	"gitea-ext/module/repo/domain"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
	"time"
)

type Repository struct{ db *gorm.DB }

func NewRepository(db *gorm.DB) *Repository { return &Repository{db} }
func (r *Repository) GetByID(ctx context.Context, id int64) (*domain.RepoConfig, bool, error) {
	var m RepoConfigModel
	q := r.db.WithContext(ctx).Where("repo_id = ?", id).Limit(1).Find(&m)
	if q.Error != nil || q.RowsAffected == 0 {
		return nil, false, q.Error
	}
	c := domain.RepoConfig(m)
	return &c, true, nil
}

func (r *Repository) Save(ctx context.Context, c domain.RepoConfig) (domain.RepoConfig, error) {
	m := RepoConfigModel(c)
	if c.RepoID <= 0 {
		return c, errors.New("invalid repository ID")
	}
	m.UpdatedAt = time.Now().UTC()
	err := r.db.WithContext(ctx).Clauses(clause.OnConflict{Columns: []clause.Column{{Name: "repo_id"}}, UpdateAll: true}).Create(&m).Error
	return domain.RepoConfig(m), err
}

func (r *Repository) List(ctx context.Context) ([]domain.RepoConfig, error) {
	return list(r.db.WithContext(ctx))
}

func (r *Repository) UpdateNames(ctx context.Context, id int64, o, n string) error {
	return r.db.WithContext(ctx).Model(&RepoConfigModel{}).Where("repo_id=?", id).Updates(map[string]any{"owner": o, "repo": n}).Error
}

func list(db *gorm.DB) ([]domain.RepoConfig, error) {
	var rows []domain.RepoConfig
	err := db.Model(&RepoConfigModel{}).Order("owner,repo").Find(&rows).Error
	return rows, err
}
