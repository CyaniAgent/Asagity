package health

import (
	"errors"
	"testing"

	"github.com/CyaniAgent/Asagity/core/src/Verse.Engine/internal/platform/mode"
)

func healthyCore() Core {
	return Core{EventBusOK: true, WebSocketOK: true, SearchOK: true}
}

func okProbe() error { return nil }

func TestEngineReportProductionChecksDependencies(t *testing.T) {
	report := EngineReport(mode.Production, "v2026.Q4", okProbe, okProbe, healthyCore())

	if report.Component != "engine" || report.Mode != "production" || report.Status != StatusOK {
		t.Fatalf("unexpected report header: %+v", report)
	}
	if report.HTTPStatus() != 200 {
		t.Fatalf("HTTPStatus = %d, want 200", report.HTTPStatus())
	}
	if report.Maintenance != nil {
		t.Fatal("maintenance must stay nil while the capability is 开发中")
	}
	for _, name := range []string{"process", "event_bus", "websocket", "search", "database", "valkey"} {
		if got := report.Checks[name].Status; got != CheckOK {
			t.Errorf("checks[%s] = %q, want ok", name, got)
		}
	}
}

func TestEngineReportProductionDegradesOnDependencyFailure(t *testing.T) {
	report := EngineReport(mode.Production, "dev",
		func() error { return errors.New("postgres down") }, okProbe, healthyCore())

	if report.Status != StatusDegraded || report.HTTPStatus() != 503 {
		t.Fatalf("status = %q / HTTP %d, want degraded / 503", report.Status, report.HTTPStatus())
	}
	if got := report.Checks["database"]; got.Status != CheckError || got.Reason != "postgres down" {
		t.Errorf("database check = %+v", got)
	}
	if report.Checks["valkey"].Status != CheckOK {
		t.Error("valkey should still be reported independently")
	}
}

func TestEngineReportLiteSkipsExternalDependencies(t *testing.T) {
	forbid := func() error {
		t.Fatal("external probes must NOT run in lite mode")
		return nil
	}
	report := EngineReport(mode.Lite, "dev", forbid, forbid, healthyCore())

	if report.Status != StatusOK || report.HTTPStatus() != 200 {
		t.Fatalf("lite status = %q / HTTP %d", report.Status, report.HTTPStatus())
	}
	for _, name := range []string{"database", "valkey"} {
		check := report.Checks[name]
		if check.Status != CheckSkipped || check.Reason == "" {
			t.Errorf("checks[%s] = %+v, want skipped with reason", name, check)
		}
	}
}

func TestEngineReportMissingCoreDegradesEvenInLite(t *testing.T) {
	core := Core{EventBusOK: false, WebSocketOK: true, SearchOK: false}
	report := EngineReport(mode.Lite, "dev", okProbe, okProbe, core)

	if report.Status != StatusDegraded || report.HTTPStatus() != 503 {
		t.Fatalf("status = %q / HTTP %d, want degraded / 503", report.Status, report.HTTPStatus())
	}
	if report.Checks["search"].Status != CheckSkipped {
		t.Error("optional search failure must be skipped, not counted")
	}
}
