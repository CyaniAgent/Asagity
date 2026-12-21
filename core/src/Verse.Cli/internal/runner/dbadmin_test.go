package runner

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/CyaniAgent/Asagity/core/src/Verse.Cli/internal/process"
)

func TestNormalizeDBRuntime(t *testing.T) {
	cases := map[string]string{
		"docker": "docker", "podman": "podman", "package": "package",
		"pkg": "package", "auto": "auto", "": "auto", "AUTO": "auto",
	}
	for in, want := range cases {
		if got, ok := NormalizeDBRuntime(in); !ok || got != want {
			t.Errorf("NormalizeDBRuntime(%q) = (%q,%v), want (%q,true)", in, got, ok, want)
		}
	}
	if _, ok := NormalizeDBRuntime("kubernetes"); ok {
		t.Error("kubernetes should not normalize")
	}
	if got := OrderedRuntimes(DBRuntimePodman); len(got) != 2 || got[0] != "podman" {
		t.Errorf("podman order = %v", got)
	}
	if got := OrderedRuntimes(DBRuntimeAuto); len(got) != 2 || got[0] != "docker" {
		t.Errorf("auto order = %v", got)
	}
	if got := OrderedRuntimes(DBRuntimePackage); len(got) != 0 {
		t.Errorf("package order = %v, want empty", got)
	}
}

func TestParseDBTargets(t *testing.T) {
	cases := []struct {
		args []string
		want []string
		ok   bool
	}{
		{nil, []string{DB, CacheDB}, true},
		{[]string{"all"}, []string{DB, CacheDB}, true},
		{[]string{"db"}, []string{DB}, true},
		{[]string{"cache-db"}, []string{CacheDB}, true},
		{[]string{"valkey"}, []string{CacheDB}, true},
		{[]string{"core"}, nil, false},
		{[]string{"db", "extra"}, nil, false},
	}
	for _, c := range cases {
		got, ok := ParseDBTargets(c.args)
		if ok != c.ok || strings.Join(got, ",") != strings.Join(c.want, ",") {
			t.Errorf("ParseDBTargets(%v) = %v,%v, want %v,%v", c.args, got, ok, c.want, c.ok)
		}
	}
}

func TestSetEnvValue(t *testing.T) {
	path := filepath.Join(t.TempDir(), ".env")
	if err := os.WriteFile(path, []byte("# keep\nDB_RUNTIME=docker\nOTHER=1\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := SetEnvValue(path, "DB_RUNTIME", "podman"); err != nil {
		t.Fatal(err)
	}
	if err := SetEnvValue(path, "NEW_KEY", "x"); err != nil {
		t.Fatal(err)
	}
	data, _ := os.ReadFile(path)
	text := string(data)
	for _, want := range []string{"# keep", "OTHER=1", "DB_RUNTIME=podman", "NEW_KEY=x"} {
		if !strings.Contains(text, want) {
			t.Errorf("missing %q in:\n%s", want, text)
		}
	}
	if strings.Contains(text, "DB_RUNTIME=docker") {
		t.Errorf("old value survived:\n%s", text)
	}
}

func TestPIDRecordRoundtripAndValidation(t *testing.T) {
	mgr, err := process.New(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	// Spawn a fake "postgres" process via argv[0] override.
	cmd := exec.Command("sleep", "30")
	cmd.Args[0] = "postgres"
	if err := cmd.Start(); err != nil {
		t.Skipf("sleep unavailable: %v", err)
	}
	defer func() { _ = cmd.Process.Kill() }()
	if err := mgr.WritePID(DB, cmd.Process.Pid); err != nil {
		t.Fatal(err)
	}
	if got := mgr.PidOf(DB); got != cmd.Process.Pid {
		t.Errorf("PidOf = %d, want %d", got, cmd.Process.Pid)
	}
	if !pidLooksLikeDB(cmd.Process.Pid, DB) {
		t.Error("fake postgres process not recognized")
	}
	if pidLooksLikeDB(os.Getpid(), DB) {
		t.Error("test binary must not look like postgres")
	}
	mgr.ClearPID(DB)
	if pid := mgr.PidOf(DB); pid != 0 {
		t.Errorf("PidOf after clear = %d, want 0", pid)
	}
}
