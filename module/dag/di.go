package dag

import (
	"gitea-ext/module/dag/domain"
	"gitea-ext/module/dag/infras"
	"gitea-ext/module/dag/interfaces"
	"gitea-ext/pkg/config"
	"gitea-ext/pkg/gitea"
)

type Module struct {
	Service    *domain.Service
	Controller *interfaces.Controller
}

func NewModule(client *gitea.Client, guard domain.RepoGuard, cfg config.Config) *Module {
	s := domain.NewService(infras.Repository{Client: client}, cfg.CacheTTL, guard)
	return &Module{s, interfaces.NewController(cfg, s, guard)}
}
