package runner

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"time"

	"github.com/CyaniAgent/Asagity/core/src/Verse.Cli/internal/process"
)

// Database installation providers for `versetool db install` / REPL `/db install`.
const (
	DBProviderDocker  = "docker"
	DBProviderPodman  = "podman"
	DBProviderPackage = "package"
	DBProviderPanel   = "panel"
	DBProviderApple   = "apple"
	DBProviderManual  = "manual"
)

// DBConfig is the PostgreSQL/Valkey connection configuration collected during
// installation and written to .env.
type DBConfig struct {
	Host           string
	Port           int
	Name           string
	User           string
	Password       string
	ValkeyPort     int
	ValkeyPassword string
}

// DefaultDBConfig returns the local-development defaults.
func DefaultDBConfig() DBConfig {
	return DBConfig{Host: "127.0.0.1", Port: 5432, Name: "asagity_db", User: "asagity", ValkeyPort: 6379}
}

func (c DBConfig) IsZero() bool {
	return c.Host == "" && c.Port == 0 && c.Name == "" && c.User == "" && c.Password == ""
}

// ParseDBInstallArgs accepts an optional provider token. Empty means "let the
// caller ask" (the REPL shows a selection menu).
func ParseDBInstallArgs(args []string) (string, bool) {
	if len(args) == 0 {
		return "", true
	}
	if len(args) > 1 {
		return "", false
	}
	switch strings.ToLower(strings.TrimSpace(args[0])) {
	case DBProviderDocker, DBProviderPodman, DBProviderPackage, DBProviderPanel, DBProviderManual:
		return strings.ToLower(strings.TrimSpace(args[0])), true
	case "pkg", "packagemanager", "package-manager":
		return DBProviderPackage, true
	case "apple", "apple-container", "container":
		return DBProviderApple, true
	}
	return "", false
}

// ---------- platform detection (pure helpers where possible) ----------

type Platform struct {
	GOOS     string
	Arch     string
	DistroID string
	Manager  string
	MacMajor int
}

// ParseOSRelease extracts ID and ID_LIKE from /etc/os-release content.
func ParseOSRelease(content string) (id, idLike string) {
	for _, line := range strings.Split(content, "\n") {
		for _, kv := range []struct {
			prefix string
			out    *string
		}{{"ID=", &id}, {"ID_LIKE=", &idLike}} {
			if strings.HasPrefix(line, kv.prefix) {
				*kv.out = strings.Trim(strings.TrimSpace(strings.TrimPrefix(line, kv.prefix)), "\"'")
			}
		}
	}
	return strings.ToLower(id), strings.ToLower(idLike)
}

// ManagerForDistro maps a distro id (with ID_LIKE fallback) to a package manager.
func ManagerForDistro(id, idLike string) string {
	candidates := append([]string{id}, strings.Fields(idLike)...)
	for _, c := range candidates {
		switch c {
		case "debian", "ubuntu", "raspbian", "linuxmint", "pop", "elementary":
			return "apt"
		case "fedora", "rhel", "centos", "rocky", "alma", "almalinux", "ol", "nobara":
			return "dnf"
		case "arch", "manjaro", "endeavouros", "garuda":
			return "pacman"
		case "opensuse", "opensuse-leap", "opensuse-tumbleweed", "sles":
			return "zypper"
		}
	}
	return ""
}

// ParseSwVersMajor extracts the major version from `sw_vers -productVersion`.
func ParseSwVersMajor(out string) int {
	fields := strings.Fields(out)
	for _, f := range fields {
		head := strings.Split(f, ".")[0]
		if n, err := strconv.Atoi(head); err == nil && n > 0 {
			return n
		}
	}
	return 0
}

// DetectPlatform probes the host operating system.
func DetectPlatform() Platform {
	p := Platform{GOOS: runtime.GOOS, Arch: runtime.GOARCH}
	switch p.GOOS {
	case "linux":
		if data, err := os.ReadFile("/etc/os-release"); err == nil {
			p.DistroID, _ = ParseOSRelease(string(data))
			p.Manager = ManagerForDistro(p.DistroID, parseIDLike(string(data)))
		}
	case "darwin":
		if out, err := exec.Command("sw_vers", "-productVersion").Output(); err == nil {
			p.MacMajor = ParseSwVersMajor(string(out))
		}
	}
	return p
}

func parseIDLike(content string) string {
	_, like := ParseOSRelease(content)
	return like
}

// ---------- environment / panel detection ----------

type Detected struct {
	Docker       bool
	Podman       bool
	Panel        string // "", "bt" or "1panel"
	PanelDB      bool   // the panel already has PostgreSQL/Valkey installed
	PkgInstalled bool   // a local PostgreSQL appears to be installed already
	WSL          bool
	Manager      string
}

func lookPath(name string) bool {
	_, err := exec.LookPath(name)
	return err == nil
}

// DetectEnvironment probes binaries, panels and local database presence.
func DetectEnvironment() Detected {
	p := DetectPlatform()
	d := Detected{
		Docker:  lookPath("docker"),
		Podman:  lookPath("podman"),
		Manager: p.Manager,
	}
	if panels := DetectPanels(); len(panels) > 0 {
		d.Panel = panels[0].Kind
		for _, panel := range panels {
			if panel.DBInstalled {
				d.PanelDB = true
			}
		}
	}
	if p.GOOS == "windows" {
		d.WSL = lookPath("wsl.exe") || lookPath("wsl")
	}
	d.PkgInstalled = lookPath("psql") || process.PortOpen("127.0.0.1", "5432", 300*time.Millisecond)
	return d
}

// PanelInfo describes a detected server panel.
type PanelInfo struct {
	Kind        string // "bt" or "1panel"
	DBInstalled bool
}

// DetectPanels looks for BT Panel and 1Panel installations.
func DetectPanels() []PanelInfo {
	return detectPanels("/www/server", "/opt/1panel")
}

func detectPanels(btServerDir, onePanelRoot string) []PanelInfo {
	var out []PanelInfo
	if exists(filepath.Join(btServerDir, "panel")) {
		out = append(out, PanelInfo{
			Kind:        "bt",
			DBInstalled: exists(filepath.Join(btServerDir, "pgsql")) || exists(filepath.Join(btServerDir, "redis")),
		})
	}
	if exists(onePanelRoot) && (exists(filepath.Join(onePanelRoot, "apps")) || exists(filepath.Join(onePanelRoot, "db"))) {
		pg, _ := filepath.Glob(filepath.Join(onePanelRoot, "apps", "*", "postgresql", "*"))
		vk, _ := filepath.Glob(filepath.Join(onePanelRoot, "apps", "*", "valkey", "*"))
		rd, _ := filepath.Glob(filepath.Join(onePanelRoot, "apps", "*", "redis", "*"))
		out = append(out, PanelInfo{Kind: "1panel", DBInstalled: len(pg)+len(vk)+len(rd) > 0})
	}
	return out
}

func exists(path string) bool {
	_, err := os.Stat(path)
	return err == nil
}

// ---------- provider options ----------

// ProviderOption is one install method offered to the user.
type ProviderOption struct {
	ID         string
	Default    bool
	GuidedOnly bool // v1: selection shows guidance instead of running an install
}

// OptionsForPlatform filters providers by platform compatibility. Pure, so the
// matrix is unit-testable.
func OptionsForPlatform(p Platform, det Detected) []ProviderOption {
	var opts []ProviderOption
	add := func(id string, guided bool) { opts = append(opts, ProviderOption{ID: id, GuidedOnly: guided}) }
	switch p.GOOS {
	case "linux":
		if det.Docker {
			add(DBProviderDocker, false)
		}
		if det.Podman {
			add(DBProviderPodman, false)
		}
		if det.Panel != "" {
			add(DBProviderPanel, false)
		}
		if p.Manager != "" || det.PkgInstalled {
			add(DBProviderPackage, false)
		}
		if len(opts) == 0 {
			add(DBProviderManual, true)
		}
	case "darwin":
		// Apple Container: Apple silicon + macOS 26 or later (upstream requirement).
		if p.Arch == "arm64" && p.MacMajor >= 26 {
			add(DBProviderApple, true) // v1: detect + guide only; run path is P2
		}
		// Docker Desktop supports the current and previous two macOS releases;
		// macOS 14 is the floor at the time of writing and rolls yearly.
		if p.MacMajor >= 14 {
			add(DBProviderDocker, false)
		}
		if p.MacMajor >= 12 {
			add(DBProviderPodman, false)
		}
		add(DBProviderManual, true)
	case "windows":
		add(DBProviderManual, true)
	default:
		add(DBProviderManual, true)
	}
	markDefault(opts)
	return opts
}

// markDefault selects Docker when offered, otherwise the first option.
func markDefault(opts []ProviderOption) {
	for i := range opts {
		opts[i].Default = opts[i].ID == DBProviderDocker
	}
	for i := range opts {
		if opts[i].Default {
			return
		}
	}
	if len(opts) > 0 {
		opts[0].Default = true
	}
}

// AvailableProviders probes the host and returns the filtered option list.
func AvailableProviders() []ProviderOption {
	return OptionsForPlatform(DetectPlatform(), DetectEnvironment())
}

// ---------- package manager plans (pure) ----------

// PackagePlan is an ordered installation plan for one package manager.
type PackagePlan struct {
	Manager   string
	Install   [][]string
	Init      [][]string
	Start     [][]string
	ValkeyPkg string
}

// ValkeyPackageFor returns the preferred Valkey package name per manager.
func ValkeyPackageFor(manager string) string {
	switch manager {
	case "apt", "dnf", "yum", "pacman", "zypper":
		return "valkey"
	}
	return ""
}

func valkeyService(valkeyPkg string) string {
	if valkeyPkg == "redis" || valkeyPkg == "redis-server" {
		return "redis"
	}
	return "valkey"
}

// PackagePlanFor builds the install plan. Distro defaults for PostgreSQL are
// accepted as-is (the major version follows the distro).
func PackagePlanFor(manager, valkeyPkg string) PackagePlan {
	svc := valkeyService(valkeyPkg)
	switch manager {
	case "apt":
		return PackagePlan{Manager: manager, ValkeyPkg: valkeyPkg,
			Install: [][]string{{"apt-get", "update"}, {"apt-get", "install", "-y", "postgresql", valkeyPkg}},
			Start:   [][]string{{"systemctl", "enable", "--now", "postgresql", svc}}}
	case "dnf", "yum":
		return PackagePlan{Manager: manager, ValkeyPkg: valkeyPkg,
			Install: [][]string{{manager, "install", "-y", "postgresql-server", valkeyPkg}},
			Init:    [][]string{{"postgresql-setup", "--initdb"}},
			Start:   [][]string{{"systemctl", "enable", "--now", "postgresql", svc}}}
	case "pacman":
		return PackagePlan{Manager: manager, ValkeyPkg: valkeyPkg,
			Install: [][]string{{"pacman", "-S", "--needed", "--noconfirm", "postgresql", valkeyPkg}},
			Init:    [][]string{{"initdb", "-D", "/var/lib/postgres/data"}},
			Start:   [][]string{{"systemctl", "enable", "--now", "postgresql", svc}}}
	case "zypper":
		return PackagePlan{Manager: manager, ValkeyPkg: valkeyPkg,
			Install: [][]string{{"zypper", "--non-interactive", "install", "postgresql-server", valkeyPkg}},
			Init:    [][]string{{"postgresql-init"}},
			Start:   [][]string{{"systemctl", "enable", "--now", "postgresql", svc}}}
	}
	return PackagePlan{Manager: manager, ValkeyPkg: valkeyPkg}
}

// Display renders a plan step as a copy-pasteable command.
func displayCmd(argv []string, postgresUser bool) string {
	parts := append([]string{"sudo"}, argv...)
	if postgresUser {
		parts = []string{"sudo", "-u", "postgres"}
		parts = append(parts, argv...)
	}
	return strings.Join(parts, " ")
}

// CreateUserSQL returns idempotent SQL creating the user and database.
func CreateUserSQL(cfg DBConfig) string {
	user := strings.ReplaceAll(cfg.User, "'", "''")
	pass := strings.ReplaceAll(cfg.Password, "'", "''")
	name := strings.ReplaceAll(cfg.Name, "'", "''")
	return fmt.Sprintf(
		"DO $$ BEGIN IF NOT EXISTS (SELECT FROM pg_roles WHERE rolname = '%s') THEN CREATE ROLE \"%s\" LOGIN PASSWORD '%s'; END IF; END $$;\n"+
			"SELECT 'CREATE DATABASE \"%s\" OWNER \"%s\"' WHERE NOT EXISTS (SELECT FROM pg_database WHERE datname = '%s') \\gexec;",
		user, cfg.User, pass, cfg.Name, cfg.User, name)
}

// ---------- .env writing ----------

func dbEnvPairs(cfg DBConfig) [][2]string {
	return [][2]string{
		{"DB_HOST", cfg.Host},
		{"DB_PORT", strconv.Itoa(cfg.Port)},
		{"DB_USER", cfg.User},
		{"DB_PASSWORD", cfg.Password},
		{"DB_NAME", cfg.Name},
		{"VALKEY_ADDR", fmt.Sprintf("%s:%d", cfg.Host, cfg.ValkeyPort)},
		{"VALKEY_PASSWORD", cfg.ValkeyPassword},
		{"VALKEY_DB", "0"},
		{"POSTGRES_PORT", strconv.Itoa(cfg.Port)},
		{"POSTGRES_USER", cfg.User},
		{"POSTGRES_PASSWORD", cfg.Password},
		{"POSTGRES_DB", cfg.Name},
		{"VALKEY_PORT", strconv.Itoa(cfg.ValkeyPort)},
	}
}

// WriteDBEnv updates (or appends) the database keys in an .env file,
// preserving all other lines and comments.
func WriteDBEnv(path string, cfg DBConfig) error {
	pairs := dbEnvPairs(cfg)
	data, _ := os.ReadFile(path)
	seen := map[string]bool{}
	var lines []string
	for _, line := range strings.Split(string(data), "\n") {
		replaced := false
		for _, kv := range pairs {
			if strings.HasPrefix(line, kv[0]+"=") {
				lines = append(lines, kv[0]+"="+kv[1])
				seen[kv[0]] = true
				replaced = true
				break
			}
		}
		if !replaced {
			lines = append(lines, line)
		}
	}
	for _, kv := range pairs {
		if !seen[kv[0]] {
			lines = append(lines, kv[0]+"="+kv[1])
		}
	}
	content := strings.Join(lines, "\n")
	if !strings.HasSuffix(content, "\n") {
		content += "\n"
	}
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, []byte(content), 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, path)
}

// ---------- execution ----------

func streamCmdEnv(dir string, extra map[string]string, name string, args ...string) error {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Minute)
	defer cancel()
	cmd := exec.CommandContext(ctx, name, args...)
	cmd.Dir = dir
	cmd.Env = mergeEnvLocal(os.Environ(), extra)
	cmd.Stdout = os.Stdout
	cmd.Stderr = os.Stderr
	return cmd.Run()
}

func mergeEnvLocal(base []string, extra map[string]string) []string {
	out := append([]string(nil), base...)
	for k, v := range extra {
		prefix := k + "="
		replaced := false
		for i, e := range out {
			if strings.HasPrefix(e, prefix) {
				out[i] = prefix + v
				replaced = true
				break
			}
		}
		if !replaced {
			out = append(out, prefix+v)
		}
	}
	return out
}

func onlyDBComposeFile(root, engine string) string {
	if engine == DBProviderPodman {
		return filepath.Join(root, "container", "podman", "podman-compose-only-db.yaml")
	}
	return filepath.Join(root, "container", "docker", "docker-compose-only-db.yaml")
}

func waitTCP(host string, port int, timeout time.Duration) error {
	deadline := time.Now().Add(timeout)
	for time.Now().Before(deadline) {
		if process.PortOpen(host, strconv.Itoa(port), 500*time.Millisecond) {
			return nil
		}
		time.Sleep(500 * time.Millisecond)
	}
	return fmt.Errorf("%s:%d did not listen within %s", host, port, timeout)
}

// StartDBContainers brings up PostgreSQL + Valkey via the existing only-db
// compose files with the collected credentials.
func (r *Runner) StartDBContainers(engine string, cfg DBConfig) error {
	file := onlyDBComposeFile(r.cfg.ProjectRoot, engine)
	if _, err := os.Stat(file); err != nil {
		return fmt.Errorf("compose file missing: %s", file)
	}
	env := map[string]string{
		"POSTGRES_USER":     cfg.User,
		"POSTGRES_PASSWORD": cfg.Password,
		"POSTGRES_DB":       cfg.Name,
		"POSTGRES_PORT":     strconv.Itoa(cfg.Port),
		"VALKEY_PORT":       strconv.Itoa(cfg.ValkeyPort),
		"VALKEY_PASSWORD":   cfg.ValkeyPassword,
	}
	var err error
	switch engine {
	case DBProviderPodman:
		if lookPath("podman-compose") {
			err = streamCmdEnv(r.cfg.ProjectRoot, env, "podman-compose", "-f", file, "up", "-d")
		} else {
			// `podman compose` often delegates to docker-compose (which needs a
			// Docker socket), so fall back to native `podman run`.
			return r.startPodmanNative(cfg)
		}
	default:
		err = streamCmdEnv(r.cfg.ProjectRoot, env, "docker", "compose", "-f", file, "up", "-d", "--wait", "--wait-timeout", "180")
	}
	if err != nil {
		return fmt.Errorf("start %s containers: %w", engine, err)
	}
	if err := waitTCP(cfg.Host, cfg.Port, 60*time.Second); err != nil {
		return err
	}
	if err := waitTCP(cfg.Host, cfg.ValkeyPort, 30*time.Second); err != nil {
		return err
	}
	if engine == DBProviderPodman {
		maybePrintLingerHint(runtime.GOOS, os.Getenv("USER"))
	}
	return nil
}

// podmanRunArgs builds the `podman run` argument lists for both databases.
// The restart policy matches the compose files (restart: unless-stopped) so
// the native fallback autostarts identically after a reboot.
func podmanRunArgs(cfg DBConfig) (pgArgs, vkArgs []string) {
	pgArgs = []string{
		"--restart", "unless-stopped",
		"-e", "POSTGRES_USER=" + cfg.User,
		"-e", "POSTGRES_PASSWORD=" + cfg.Password,
		"-e", "POSTGRES_DB=" + cfg.Name,
		"-e", "PGDATA=/var/lib/postgresql/data/pgdata",
		"-p", fmt.Sprintf("127.0.0.1:%d:5432", cfg.Port),
		"-v", "asagity_postgres_data:/var/lib/postgresql/data",
		"docker.io/library/postgres:19.0-alpine3.24",
	}
	vkArgs = []string{
		"--restart", "unless-stopped",
		"-p", fmt.Sprintf("127.0.0.1:%d:6379", cfg.ValkeyPort),
		"-v", "asagity_valkey_data:/data",
		"docker.io/valkey/valkey:9.2.1-alpine",
		"valkey-server", "--appendonly", "yes",
	}
	if cfg.ValkeyPassword != "" {
		vkArgs = append(vkArgs, "--requirepass", cfg.ValkeyPassword)
	}
	return pgArgs, vkArgs
}

// ParseLingerValue parses `loginctl show-user -p Linger --value` output.
func ParseLingerValue(out string) bool {
	return strings.TrimSpace(out) == "yes"
}

// LingerEnabled reports whether the current user's linger is on (Linux only;
// other platforms report false but callers gate on GOOS first).
func LingerEnabled() bool {
	out, err := exec.Command("loginctl", "show-user", os.Getenv("USER"), "-p", "Linger", "--value").Output()
	if err != nil {
		return false
	}
	return ParseLingerValue(string(out))
}

// maybePrintLingerHint reminds the user to enable linger so rootless Podman
// containers actually restart at boot. The program never runs sudo itself.
func maybePrintLingerHint(goos, user string) {
	if goos != "linux" || LingerEnabled() {
		return
	}
	fmt.Printf("[WARN] autostart: run `sudo loginctl enable-linger %s` so the containers restart at boot (currently linger is off)\n", user)
}

// startPodmanNative runs the same containers as the podman compose file via
// plain `podman run` (existing containers are started and have the restart
// policy applied in place).
func (r *Runner) startPodmanNative(cfg DBConfig) error {
	pgArgs, vkArgs := podmanRunArgs(cfg)
	ensure := func(name string, createArgs []string) error {
		if exec.Command("podman", "container", "exists", name).Run() == nil {
			if err := streamCmdEnv(r.cfg.ProjectRoot, nil, "podman", "start", name); err != nil {
				return err
			}
			if err := streamCmdEnv(r.cfg.ProjectRoot, nil, "podman", "update", "--restart", "unless-stopped", name); err != nil {
				fmt.Printf("[WARN] could not set restart policy on %s: %v\n", name, err)
			}
			return nil
		}
		return streamCmdEnv(r.cfg.ProjectRoot, nil,
			"podman", append([]string{"run", "-d", "--name", name}, createArgs...)...)
	}
	if err := ensure("asagity_postgres", pgArgs); err != nil {
		return fmt.Errorf("start podman postgres: %w", err)
	}
	if err := ensure("asagity_valkey", vkArgs); err != nil {
		return fmt.Errorf("start podman valkey: %w", err)
	}
	if err := waitTCP(cfg.Host, cfg.Port, 60*time.Second); err != nil {
		return err
	}
	if err := waitTCP(cfg.Host, cfg.ValkeyPort, 30*time.Second); err != nil {
		return err
	}
	maybePrintLingerHint(runtime.GOOS, os.Getenv("USER"))
	return nil
}

// ProbeDB checks TCP reachability of PostgreSQL (and runs pg_isready when present).
func (r *Runner) ProbeDB(cfg DBConfig) error {
	if err := waitTCP(cfg.Host, cfg.Port, 3*time.Second); err != nil {
		return err
	}
	if lookPath("pg_isready") {
		_ = exec.Command("pg_isready", "-h", cfg.Host, "-p", strconv.Itoa(cfg.Port)).Run()
	}
	return nil
}

func sudoPrefix() []string {
	if os.Geteuid() == 0 {
		return nil
	}
	return []string{"sudo"}
}

func runInherited(argv []string) error {
	if len(argv) == 0 {
		return fmt.Errorf("empty command")
	}
	cmd := exec.Command(argv[0], argv[1:]...)
	cmd.Stdin = os.Stdin
	cmd.Stdout = os.Stdout
	cmd.Stderr = os.Stderr
	return cmd.Run()
}

// RunPackageInstall executes a package plan with inherited stdio (script form
// only: sudo prompts work on the real terminal). Valkey falls back to the
// Redis package when the distro has no Valkey package.
func (r *Runner) RunPackageInstall(manager string) error {
	plan := PackagePlanFor(manager, ValkeyPackageFor(manager))
	run := func(argv []string, asPostgres bool) error {
		parts := sudoPrefix()
		if asPostgres {
			parts = append(parts, "-u", "postgres")
		}
		return runInherited(append(parts, argv...))
	}
	for _, argv := range plan.Install {
		if err := run(argv, false); err != nil {
			if plan.ValkeyPkg == "valkey" && argv[len(argv)-1] == "valkey" {
				fallback := PackagePlanFor(manager, "redis-server")
				fmt.Printf("[WARN] valkey package unavailable; falling back to redis-server (protocol-compatible, unofficial)\n")
				return r.RunPackageInstallPlan(fallback)
			}
			return fmt.Errorf("run %v: %w", argv, err)
		}
	}
	for _, argv := range plan.Init {
		if manager == "pacman" && exists("/var/lib/postgres/data/PG_VERSION") {
			continue
		}
		_ = run(argv, manager == "pacman") // initdb is best-effort; services differ per distro
	}
	for _, argv := range plan.Start {
		_ = run(argv, false)
	}
	return nil
}

// RunPackageInstallPlan executes an explicit plan (used for the redis fallback).
func (r *Runner) RunPackageInstallPlan(plan PackagePlan) error {
	run := func(argv []string, asPostgres bool) error {
		parts := sudoPrefix()
		if asPostgres {
			parts = append(parts, "-u", "postgres")
		}
		return runInherited(append(parts, argv...))
	}
	for _, argv := range plan.Install {
		if err := run(argv, false); err != nil {
			return fmt.Errorf("run %v: %w", argv, err)
		}
	}
	for _, argv := range plan.Init {
		_ = run(argv, plan.Manager == "pacman")
	}
	for _, argv := range plan.Start {
		_ = run(argv, false)
	}
	return nil
}

// CreateDBUserViaSudo creates the role/database through the postgres OS user
// (script form only; the REPL prints the same SQL for manual execution).
func (r *Runner) CreateDBUserViaSudo(cfg DBConfig) error {
	parts := append(sudoPrefix(), "-u", "postgres", "psql", "-v", "ON_ERROR_STOP=1")
	cmd := exec.Command(parts[0], append(parts[1:], "-c", CreateUserSQL(cfg))...)
	cmd.Stdin = os.Stdin
	cmd.Stdout = os.Stdout
	cmd.Stderr = os.Stderr
	if err := cmd.Run(); err != nil {
		return fmt.Errorf("create database user: %w", err)
	}
	return nil
}

// PackageInstalledNow reports whether a local PostgreSQL looks installed.
func PackageInstalledNow() bool {
	return lookPath("psql") || lookPath("postgres") ||
		process.PortOpen("127.0.0.1", "5432", 300*time.Millisecond)
}
