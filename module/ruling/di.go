package ruling

import (
	repo "gitea-ext/module/repo/domain"
	"gitea-ext/module/ruling/domain"
	"gitea-ext/module/ruling/infras"
	"gitea-ext/module/ruling/interfaces"
	"gitea-ext/pkg/server"
	"gorm.io/gorm"
)

type Module struct {
	Service    *domain.Service
	Controller *interfaces.Controller
}

func NewModule(db *gorm.DB, a *server.Authenticator, repos *repo.Service) *Module {
	s := domain.NewService(infras.NewRepository(db))
	c := interfaces.NewController(s, a)
	c.Repos = repos
	return &Module{s, c}
}
