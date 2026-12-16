package handler

import (
	"net/http"

	"github.com/CyaniAgent/Asagity/core/src/Verse.Engine/internal/module/instance/service"
	"github.com/CyaniAgent/Asagity/core/src/Verse.Engine/internal/platform/health"
	"github.com/CyaniAgent/Asagity/core/src/Verse.Engine/internal/platform/httpx"
)

type Handler struct {
	service *service.Service
	report  func() health.Report
}

func New(service *service.Service, report func() health.Report) *Handler {
	return &Handler{service: service, report: report}
}

func (h *Handler) Root(w http.ResponseWriter, r *http.Request) {
	httpx.WriteJSON(w, http.StatusOK, map[string]any{
		"name": "Asagity Core",
		"mode": "bootstrap",
	})
}

func (h *Handler) Health(w http.ResponseWriter, _ *http.Request) {
	report := h.report()
	httpx.WriteJSON(w, report.HTTPStatus(), report)
}

func (h *Handler) Version(w http.ResponseWriter, r *http.Request) {
	httpx.WriteJSON(w, http.StatusOK, h.service.Version())
}

func (h *Handler) Meta(w http.ResponseWriter, r *http.Request) {
	httpx.WriteJSON(w, http.StatusOK, h.service.Meta())
}

func (h *Handler) AdminInstanceSettings(w http.ResponseWriter, r *http.Request) {
	settings, err := h.service.GetAllSettings()
	if err != nil {
		httpx.WriteError(w, http.StatusInternalServerError, "INTERNAL_ERROR", err.Error())
		return
	}
	httpx.WriteJSON(w, http.StatusOK, settings)
}

func (h *Handler) AdminDatabaseStats(w http.ResponseWriter, r *http.Request) {
	stats, err := h.service.GetDatabaseStats()
	if err != nil {
		httpx.WriteError(w, http.StatusInternalServerError, "INTERNAL_ERROR", err.Error())
		return
	}
	httpx.WriteJSON(w, http.StatusOK, stats)
}

func (h *Handler) SystemEnvironment(w http.ResponseWriter, r *http.Request) {
	httpx.WriteJSON(w, http.StatusOK, h.service.SystemEnvironment())
}

// DeveloperAccount - GET /api/system/developer-account
// Reports the seeded administrator/developer account (no password).
func (h *Handler) DeveloperAccount(w http.ResponseWriter, r *http.Request) {
	httpx.WriteJSON(w, http.StatusOK, h.service.DeveloperAccount())
}
