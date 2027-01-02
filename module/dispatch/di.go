package dispatch

import (
	"gitea-ext/module/dispatch/domain"
	"gitea-ext/module/dispatch/infras"
	"gitea-ext/module/dispatch/interfaces"
	repo "gitea-ext/module/repo/domain"
	"gitea-ext/pkg/server"
	"gorm.io/gorm"
)

type Module struct {
	Service    *domain.Service
	Controller *interfaces.Controller
}

func NewModule(db *gorm.DB, a *server.Authenticator, repos *repo.Service) *Module {
	s := domain.NewService(infras.NewRepository(db))
	if repos != nil {
		s.ReconcileReleased = repos.ReconcileReleased
	}
	c := interfaces.NewController(s, a)
	c.Repos = repos
	return &Module{s, c}
}
