package process

import (
	"os"
	"strconv"
	"testing"
)

func TestPidOfFallsBackToLegacyStem(t *testing.T) {
	m, err := New(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	// A live pid: write our own process id under the legacy "engine" stem.
	pid := os.Getpid()
	if err := os.WriteFile(m.pidFile("engine"), []byte(strconv.Itoa(pid)), 0o644); err != nil {
		t.Fatal(err)
	}
	if got := m.PidOf("core"); got != pid {
		t.Errorf("PidOf(core) = %d, want %d (legacy engine.pid)", got, pid)
	}
	m.clearPid("core")
	if got := m.PidOf("core"); got != 0 {
		t.Errorf("PidOf(core) after clearPid = %d, want 0", got)
	}
	if _, err := os.Stat(m.pidFile("engine")); !os.IsNotExist(err) {
		t.Errorf("legacy pid file should be removed: %v", err)
	}
}

func TestLogFileFallsBackToLegacyStem(t *testing.T) {
	m, err := New(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	legacy := m.newLogFile("api")
	if err := os.WriteFile(legacy, []byte("old log"), 0o644); err != nil {
		t.Fatal(err)
	}
	if got := m.LogFile("service"); got != legacy {
		t.Errorf("LogFile(service) = %q, want legacy %q", got, legacy)
	}
	// Once the canonical file exists, it wins.
	canonical := m.newLogFile("service")
	if err := os.WriteFile(canonical, nil, 0o644); err != nil {
		t.Fatal(err)
	}
	if got := m.LogFile("service"); got != canonical {
		t.Errorf("LogFile(service) = %q, want canonical %q", got, canonical)
	}
}
