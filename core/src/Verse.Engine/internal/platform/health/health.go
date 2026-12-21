// Package health builds the unified component health envelope used by the
// frontend's three-probe status card. See docs/architecture/health-probes.md.
package health

import (
	"time"

	"github.com/CyaniAgent/Asagity/core/src/Verse.Engine/internal/platform/mode"
)

const (
	StatusOK       = "ok"
	StatusDegraded = "degraded"

	CheckOK      = "ok"
	CheckError   = "error"
	CheckSkipped = "skipped"
)

// Check is a single probe result. Status is ok|error|skipped; skipped rows
// always carry a reason and are NOT counted toward component health.
type Check struct {
	Status string `json:"status"`
	Reason string `json:"reason,omitempty"`
}

// Report is the wire contract shared by engine/service/api probes.
type Report struct {
	Component   string           `json:"component"`
	Mode        string           `json:"mode"`
	Status      string           `json:"status"`
	Maintenance *bool            `json:"maintenance"` // nil = 开发中/未提供
	Version     string           `json:"version"`
	CheckedAt   string           `json:"checked_at"`
	Checks      map[string]Check `json:"checks"`
}

// HTTPStatus maps ok→200 and anything else→503.
func (r Report) HTTPStatus() int {
	if r.Status == StatusOK {
		return 200
	}
	return 503
}

// Core holds connection-state essentials owned by the Go engine.
type Core struct {
	EventBusOK  bool
	WebSocketOK bool
	SearchOK    bool
}

// EngineReport evaluates the engine probe for md. Production and dev check
// PostgreSQL and Valkey; lite skips both with an explicit reason.
func EngineReport(md mode.Mode, version string, dbProbe, valkeyProbe func() error, core Core) Report {
	eventBus := boolCheck(core.EventBusOK, "event bus not initialized")
	websocket := boolCheck(core.WebSocketOK, "websocket server not initialized")
	checks := map[string]Check{
		"process":   {Status: CheckOK},
		"event_bus": eventBus,
		"websocket": websocket,
	}
	if core.SearchOK {
		checks["search"] = Check{Status: CheckOK}
	} else {
		checks["search"] = Check{Status: CheckSkipped, Reason: "search index unavailable"}
	}

	if md.NeedsExternalServices() {
		checks["database"] = probeCheck(dbProbe)
		checks["valkey"] = probeCheck(valkeyProbe)
	} else {
		reason := "no external dependency: SQLite + in-memory cache"
		checks["database"] = Check{Status: CheckSkipped, Reason: reason}
		checks["valkey"] = Check{Status: CheckSkipped, Reason: reason}
	}

	status := StatusOK
	for _, c := range checks {
		if c.Status == CheckError {
			status = StatusDegraded
			break
		}
	}

	return Report{
		Component: "engine", Mode: md.String(), Status: status,
		Maintenance: nil, Version: version,
		CheckedAt: time.Now().UTC().Format(time.RFC3339), Checks: checks,
	}
}

func boolCheck(ok bool, failureReason string) Check {
	if ok {
		return Check{Status: CheckOK}
	}
	return Check{Status: CheckError, Reason: failureReason}
}

func probeCheck(probe func() error) Check {
	if probe == nil {
		return Check{Status: CheckSkipped, Reason: "probe unavailable"}
	}
	if err := probe(); err != nil {
		return Check{Status: CheckError, Reason: err.Error()}
	}
	return Check{Status: CheckOK}
}
