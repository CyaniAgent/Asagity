package instance

import (
	"github.com/go-chi/chi/v5"

	"github.com/CyaniAgent/Asagity/core/src/Verse.Engine/internal/module/instance/handler"
	"github.com/CyaniAgent/Asagity/core/src/Verse.Engine/internal/module/instance/repository"
	"github.com/CyaniAgent/Asagity/core/src/Verse.Engine/internal/module/instance/service"
	"github.com/CyaniAgent/Asagity/core/src/Verse.Engine/internal/platform/authz"
	"github.com/CyaniAgent/Asagity/core/src/Verse.Engine/internal/platform/config"
	"github.com/CyaniAgent/Asagity/core/src/Verse.Engine/internal/platform/database"
	"github.com/CyaniAgent/Asagity/core/src/Verse.Engine/internal/platform/health"
	"github.com/CyaniAgent/Asagity/core/src/Verse.Engine/internal/platform/mode"
)

func Register(r *chi.Mux, cfg config.Config, clients *database.Clients, md mode.Mode, core health.Core) {
	repo := repository.New(clients)
	svc := service.NewWithClients(repo, cfg, clients)
	h := handler.New(svc, func() health.Report {
		return health.EngineReport(md, cfg.AppVersion,
			func() error { return database.ProbePostgres(cfg) },
			func() error { return database.ProbeRedis(cfg) }, core)
	})

	r.Get("/", h.Root)
	r.Get("/healthz", h.Health)
	r.Get("/api/meta/version", h.Version)
	r.Get("/api/meta/instance", h.Meta)

	r.Get("/api/system/environment", h.SystemEnvironment)
	r.Get("/api/system/developer-account", h.DeveloperAccount)

	r.With(authz.RequireAdmin()).Get("/api/admin/system/instance", h.AdminInstanceSettings)
	r.With(authz.RequireAdmin()).Get("/api/admin/system/database", h.AdminDatabaseStats)
	r.Get("/api/system/environment", h.SystemEnvironment)
}
