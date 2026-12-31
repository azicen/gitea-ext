package ruling

import (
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

func NewModule(db *gorm.DB, a *server.Authenticator) *Module {
	s := domain.NewService(infras.NewRepository(db))
	return &Module{s, interfaces.NewController(s, a)}
}
