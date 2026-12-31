package repo

import (
	"gitea-ext/module/repo/domain"
	"gitea-ext/module/repo/infras"
	"gitea-ext/module/repo/interfaces"
	"gitea-ext/module/repo/server"
	"gitea-ext/pkg/config"
	"gitea-ext/pkg/gitea"
	"gorm.io/gorm"
)

type Module struct {
	Service    *domain.Service
	Controller *interfaces.Controller
	Reconciler *server.Reconciler
}

func NewModule(db *gorm.DB, client *gitea.Client, cfg config.Config) (*Module, error) {
	if e := infras.AutoMigrate(db); e != nil {
		return nil, e
	}
	s := domain.NewService(infras.NewRepository(db), client, cfg.CacheTTL, cfg.ManagedTopic)
	return &Module{s, interfaces.NewController(s, cfg, client.HasStaticToken()), &server.Reconciler{Service: s, Interval: cfg.ReconcileInterval}}, nil
}
