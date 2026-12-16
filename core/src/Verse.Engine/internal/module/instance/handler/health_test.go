package handler

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/CyaniAgent/Asagity/core/src/Verse.Engine/internal/platform/health"
)

func TestHealthWritesEnvelopeAndStatus(t *testing.T) {
	report := health.Report{
		Component: "engine", Mode: "production", Status: health.StatusDegraded,
		Checks: map[string]health.Check{
			"database": {Status: health.CheckError, Reason: "postgres down"},
		},
	}
	h := New(nil, func() health.Report { return report })

	rr := httptest.NewRecorder()
	h.Health(rr, httptest.NewRequest(http.MethodGet, "/healthz", nil))

	if rr.Code != http.StatusServiceUnavailable {
		t.Fatalf("status = %d, want 503", rr.Code)
	}
	var envelope struct {
		OK   bool          `json:"ok"`
		Data health.Report `json:"data"`
	}
	if err := json.Unmarshal(rr.Body.Bytes(), &envelope); err != nil {
		t.Fatal(err)
	}
	if !envelope.OK || envelope.Data.Status != health.StatusDegraded {
		t.Fatalf("unexpected envelope: %s", rr.Body.String())
	}
	if envelope.Data.Checks["database"].Reason != "postgres down" {
		t.Fatal("failure reason must be exposed to the probe consumer")
	}
}

func TestHealthOkStatus(t *testing.T) {
	h := New(nil, func() health.Report {
		return health.Report{Status: health.StatusOK, Checks: map[string]health.Check{
			"process": {Status: health.CheckOK},
		}}
	})

	rr := httptest.NewRecorder()
	h.Health(rr, httptest.NewRequest(http.MethodGet, "/healthz", nil))
	if rr.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200", rr.Code)
	}
}
