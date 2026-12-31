package repo

import (
	"gitea-ext/module/repo/domain"
	"gitea-ext/module/repo/infras"
	"gitea-ext/module/repo/interfaces"
	"gitea-ext/module/repo/server"
	"gitea-ext/pkg/config"
	"gitea-ext/pkg/gitea"
	httpserver "gitea-ext/pkg/server"
	"gorm.io/gorm"
)

type Module struct {
	Service    *domain.Service
	Controller *interfaces.Controller
	Reconciler *server.Reconciler
}

func NewModule(db *gorm.DB, client *gitea.Client, cfg config.Config, a *httpserver.Authenticator) (*Module, error) {
	if e := infras.AutoMigrate(db); e != nil {
		return nil, e
	}
	s := domain.NewService(infras.NewRepository(db), client, cfg.CacheTTL, cfg.ManagedTopic)
	return &Module{s, interfaces.NewController(s, cfg, client.HasStaticToken(), a), &server.Reconciler{Service: s, Interval: cfg.ReconcileInterval}}, nil
}
