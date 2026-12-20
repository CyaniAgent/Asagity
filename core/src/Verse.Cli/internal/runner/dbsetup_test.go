package runner

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestParseOSReleaseAndManager(t *testing.T) {
	id, like := ParseOSRelease("ID=ubuntu\nID_LIKE=debian\n")
	if id != "ubuntu" || like != "debian" {
		t.Errorf("ParseOSRelease = (%q,%q)", id, like)
	}
	cases := map[string]string{
		"ubuntu": "apt", "debian": "apt", "fedora": "dnf", "centos": "dnf",
		"rocky": "dnf", "arch": "pacman", "manjaro": "pacman",
		"opensuse-tumbleweed": "zypper", "alpine": "",
	}
	for distro, want := range cases {
		if got := ManagerForDistro(distro, ""); got != want {
			t.Errorf("ManagerForDistro(%s) = %q, want %q", distro, got, want)
		}
	}
	if got := ManagerForDistro("linuxmint", "ubuntu debian"); got != "apt" {
		t.Errorf("ID_LIKE fallback = %q, want apt", got)
	}
}

func TestParseSwVersMajor(t *testing.T) {
	if got := ParseSwVersMajor("26.0.1\n"); got != 26 {
		t.Errorf("got %d, want 26", got)
	}
	if got := ParseSwVersMajor("ProductVersion:\t14.5\n"); got != 14 {
		t.Errorf("got %d, want 14", got)
	}
}

func hasProvider(opts []ProviderOption, id string) bool {
	for _, o := range opts {
		if o.ID == id {
			return true
		}
	}
	return false
}

func TestOptionsForPlatform(t *testing.T) {
	// Linux with Docker: docker is offered and default.
	opts := OptionsForPlatform(Platform{GOOS: "linux", Manager: "apt"}, Detected{Docker: true, Podman: true, Manager: "apt"})
	if !hasProvider(opts, DBProviderDocker) || !opts[0].Default || opts[0].ID != DBProviderDocker {
		t.Errorf("linux docker default = %+v", opts)
	}
	// Linux with neither container runtime: package manager is the path.
	opts = OptionsForPlatform(Platform{GOOS: "linux", Manager: "dnf"}, Detected{Manager: "dnf"})
	if !hasProvider(opts, DBProviderPackage) {
		t.Errorf("linux no-runtime options = %+v", opts)
	}
	// macOS 26 arm64: apple container offered (guided-only in v1).
	opts = OptionsForPlatform(Platform{GOOS: "darwin", Arch: "arm64", MacMajor: 26}, Detected{})
	found := false
	for _, o := range opts {
		if o.ID == DBProviderApple {
			found = o.GuidedOnly
		}
	}
	if !found {
		t.Errorf("macOS 26 arm64 should offer guided apple container: %+v", opts)
	}
	// macOS 14 intel: no apple container, docker offered.
	opts = OptionsForPlatform(Platform{GOOS: "darwin", Arch: "amd64", MacMajor: 14}, Detected{})
	if hasProvider(opts, DBProviderApple) || !hasProvider(opts, DBProviderDocker) {
		t.Errorf("macOS 14 intel options = %+v", opts)
	}
	// macOS 12: podman + manual only.
	opts = OptionsForPlatform(Platform{GOOS: "darwin", Arch: "arm64", MacMajor: 12}, Detected{})
	if hasProvider(opts, DBProviderDocker) || hasProvider(opts, DBProviderApple) ||
		!hasProvider(opts, DBProviderPodman) || !hasProvider(opts, DBProviderManual) {
		t.Errorf("macOS 12 options = %+v", opts)
	}
	// Windows: manual only.
	opts = OptionsForPlatform(Platform{GOOS: "windows"}, Detected{WSL: true})
	if len(opts) != 1 || opts[0].ID != DBProviderManual {
		t.Errorf("windows options = %+v", opts)
	}
}

func TestDetectPanels(t *testing.T) {
	btRoot := t.TempDir()
	if err := os.MkdirAll(filepath.Join(btRoot, "panel"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(btRoot, "pgsql"), 0o755); err != nil {
		t.Fatal(err)
	}
	oneRoot := t.TempDir()
	if err := os.MkdirAll(filepath.Join(oneRoot, "apps", "local", "valkey", "valkey"), 0o755); err != nil {
		t.Fatal(err)
	}
	panels := detectPanels(btRoot, oneRoot)
	if len(panels) != 2 {
		t.Fatalf("panels = %+v, want bt+1panel", panels)
	}
	for _, p := range panels {
		if !p.DBInstalled {
			t.Errorf("panel %s should report DBInstalled", p.Kind)
		}
	}
	if got := detectPanels(t.TempDir(), t.TempDir()); len(got) != 0 {
		t.Errorf("empty roots = %+v, want none", got)
	}
}

func TestParseDBInstallArgs(t *testing.T) {
	cases := []struct {
		args     []string
		provider string
		ok       bool
	}{
		{nil, "", true},
		{[]string{"docker"}, "docker", true},
		{[]string{"podman"}, "podman", true},
		{[]string{"package"}, "package", true},
		{[]string{"pkg"}, "package", true},
		{[]string{"apple"}, "apple", true},
		{[]string{"container"}, "apple", true},
		{[]string{"manual"}, "manual", true},
		{[]string{"bogus"}, "", false},
		{[]string{"docker", "extra"}, "", false},
	}
	for _, c := range cases {
		got, ok := ParseDBInstallArgs(c.args)
		if ok != c.ok || (ok && got != c.provider) {
			t.Errorf("ParseDBInstallArgs(%v) = (%q,%v), want (%q,%v)", c.args, got, ok, c.provider, c.ok)
		}
	}
}

func TestWriteDBEnvPreservesContent(t *testing.T) {
	path := filepath.Join(t.TempDir(), ".env")
	initial := "# comment\nDB_PASSWORD=old\nOTHER=keep\n"
	if err := os.WriteFile(path, []byte(initial), 0o644); err != nil {
		t.Fatal(err)
	}
	cfg := DefaultDBConfig()
	cfg.Password = "s3cret"
	if err := WriteDBEnv(path, cfg); err != nil {
		t.Fatal(err)
	}
	data, _ := os.ReadFile(path)
	text := string(data)
	for _, want := range []string{"# comment", "OTHER=keep", "DB_PASSWORD=s3cret",
		"DB_NAME=asagity_db", "POSTGRES_PASSWORD=s3cret", "VALKEY_ADDR=127.0.0.1:6379"} {
		if !strings.Contains(text, want) {
			t.Errorf("written .env missing %q:\n%s", want, text)
		}
	}
	if strings.Contains(text, "old") {
		t.Errorf("old password survived:\n%s", text)
	}
}

func TestPodmanRunArgsRestartPolicy(t *testing.T) {
	pg, vk := podmanRunArgs(DefaultDBConfig())
	for name, args := range map[string][]string{"postgres": pg, "valkey": vk} {
		found := false
		for i, a := range args {
			if a == "--restart" && i+1 < len(args) && args[i+1] == "unless-stopped" {
				found = true
			}
		}
		if !found {
			t.Errorf("%s args missing --restart unless-stopped: %v", name, args)
		}
	}
	if !ParseLingerValue("yes\n") || ParseLingerValue("no\n") || ParseLingerValue("") {
		t.Error("ParseLingerValue mismatch")
	}
}

func TestPackagePlanFor(t *testing.T) {
	apt := PackagePlanFor("apt", "valkey")
	if len(apt.Install) != 2 || apt.Install[1][len(apt.Install[1])-1] != "valkey" {
		t.Errorf("apt plan = %+v", apt)
	}
	dnf := PackagePlanFor("dnf", "valkey")
	if len(dnf.Init) != 1 || dnf.Init[0][0] != "postgresql-setup" {
		t.Errorf("dnf plan = %+v", dnf)
	}
	pac := PackagePlanFor("pacman", "valkey")
	if len(pac.Install[0]) == 0 || pac.Install[0][0] != "pacman" {
		t.Errorf("pacman plan = %+v", pac)
	}
	if got := CreateUserSQL(DefaultDBConfig()); !strings.Contains(got, "CREATE DATABASE") {
		t.Errorf("CreateUserSQL = %q", got)
	}
}
