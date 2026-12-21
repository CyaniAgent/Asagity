// Package runner starts, stops and inspects services per runtime mode.
//
// Managed processes (canonical short keys; see service.go for display names):
//
//	core      - Core Engine, Go verse-engine daemon (HTTP on SERVER_PORT)
//	service   - Service Modules, C# Verse.Api via dotnet (HTTP on VERSE_API_PORT)
//	db        - Database, postgres container (production only)
//	cache-db  - Valkey, redis container (production only)
package runner

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"github.com/CyaniAgent/Asagity/core/src/Verse.Cli/internal/config"
	"github.com/CyaniAgent/Asagity/core/src/Verse.Cli/internal/engineapi"
	"github.com/CyaniAgent/Asagity/core/src/Verse.Cli/internal/mode"
	"github.com/CyaniAgent/Asagity/core/src/Verse.Cli/internal/process"
)

// LiteDeveloperPassword is the fixed, dev-only password of the account that
// the engine seeds into the lite SQLite database. The engine owns the
// authoritative copy (core/src/Verse.Engine/internal/platform/database/seed.go);
// keep both in sync.
const LiteDeveloperPassword = "Asagity-dev1234"

// ForMode lists the services that should run under md.
func ForMode(md mode.Mode) []string {
	switch md {
	case mode.Lite:
		return []string{Core, Service}
	default: // dev and production both run the full containerized stack
		return []string{DB, CacheDB, Core, Service}
	}
}

// Runner supervises services for one config.
type Runner struct {
	cfg  *config.Config
	proc *process.Manager
}

// New creates a runner (creating .verse pid/log dirs).
func New(cfg *config.Config) (*Runner, error) {
	proc, err := process.New(cfg.VerseDir)
	if err != nil {
		return nil, err
	}
	return &Runner{cfg: cfg, proc: proc}, nil
}

// Proc exposes the process manager (logs/status reuse it).
func (r *Runner) Proc() *process.Manager { return r.proc }

// EngineURL is the engine base URL.
func (r *Runner) EngineURL() string { return "http://127.0.0.1:" + r.cfg.EnginePort }

// APIURL is the Verse.Api base URL.
func (r *Runner) APIURL() string { return "http://127.0.0.1:" + r.cfg.APIPort }

// Start boots svc (or every service for md when svc is "all"/"").
func (r *Runner) Start(svc string, md mode.Mode) error {
	key, ok := Normalize(svc)
	if !ok {
		return fmt.Errorf("unknown service %q (want all|core|service|db|cache-db)", svc)
	}
	targets := ForMode(md)
	if key != AllServices {
		targets = []string{key}
	}
	var failed []string
	for _, t := range targets {
		if err := r.startOne(t, md); err != nil {
			fmt.Printf("[FAIL] %s: %v\n", DisplayName(t), err)
			failed = append(failed, t)
			continue
		}
	}
	if len(failed) > 0 {
		return fmt.Errorf("failed: %s", join(failed))
	}
	return nil
}

func (r *Runner) startOne(svc string, md mode.Mode) error {
	switch svc {
	case Core:
		return r.startEngine(md)
	case Service:
		return r.startAPI(md)
	case DB, CacheDB:
		return r.resolveDatabaseService(ComposeService(svc), md)
	default:
		return fmt.Errorf("unknown service %q (want all|core|service|db|cache-db)", svc)
	}
}

// startEngine builds the daemon once and runs the single binary directly
// (never `go run`: its child would outlive the supervised parent).
// BuildEngine compiles the Go engine into .verse/bin/verse-engine.
// Shared by /start (which then spawns the binary) and the termity
// "/dev build core" command.
func (r *Runner) BuildEngine() error {
	dir := filepath.Join(r.cfg.ProjectRoot, "core", "src", "Verse.Engine")
	if _, err := os.Stat(dir); err != nil {
		return fmt.Errorf("engine dir missing: %s", dir)
	}
	bin := filepath.Join(r.cfg.VerseDir, "bin", "verse-engine")
	if err := streamCmd(dir, "go", "build", "-o", bin, "./cmd/verse-engine"); err != nil {
		return fmt.Errorf("build verse-engine: %w", err)
	}
	return nil
}

// BuildAPI publishes Verse.Api (Release + ReadyToRun, Debug fallback).
// Shared by /start and "/dev build service".
func (r *Runner) BuildAPI() error {
	srcDir := filepath.Join(r.cfg.ProjectRoot, "core", "src")
	if _, err := os.Stat(filepath.Join(srcDir, "Verse.Api", "Verse.Api.csproj")); err != nil {
		return fmt.Errorf("Verse.Api missing under %s", srcDir)
	}
	_, err := r.publishAPI(srcDir)
	return err
}

// BuildWeb runs the frontend build through Asagity BuildX (npm run build).
func (r *Runner) BuildWeb() error {
	dir := filepath.Join(r.cfg.ProjectRoot, "web")
	if _, err := os.Stat(filepath.Join(dir, "package.json")); err != nil {
		return fmt.Errorf("web dir missing: %s", dir)
	}
	if err := streamCmd(dir, "npm", "run", "build"); err != nil {
		return fmt.Errorf("build web: %w", err)
	}
	return nil
}

func (r *Runner) startEngine(md mode.Mode) error {
	if err := r.BuildEngine(); err != nil {
		return err
	}
	dir := filepath.Join(r.cfg.ProjectRoot, "core", "src", "Verse.Engine")
	bin := filepath.Join(r.cfg.VerseDir, "bin", "verse-engine")
	pid, err := r.proc.Spawn(Core, dir, map[string]string{
		"ASAGITY_MODE":     md.String(),
		"SERVER_PORT":      r.cfg.EnginePort,
		"LITE_SQLITE_PATH": r.cfg.LiteDBPath(),
		"APP_VERSION":      appVersion(r.cfg.ProjectRoot),
	}, bin, "--mode", md.String())
	if err != nil {
		return err
	}
	fmt.Printf("[OK] %s starting (pid %d, :%s, mode=%s)\n", DisplayName(Core), pid, r.cfg.EnginePort, md)
	if err := waitPort(r.cfg.EnginePort, 45*time.Second, DisplayName(Core), Core); err != nil {
		return err
	}
	r.printDeveloperHint(md)
	return nil
}

// printDeveloperHint shows the seeded developer account after the engine
// came up in lite mode, so a fresh checkout knows how to log in.
func (r *Runner) printDeveloperHint(md mode.Mode) {
	if md != mode.Lite {
		return
	}
	acc, err := engineapi.FetchDeveloperAccount(r.EngineURL(), 3*time.Second)
	if err != nil || !acc.Exists {
		return
	}
	fmt.Println()
	fmt.Println("  ┌─ lite developer account ─────────────────────────")
	fmt.Printf("  │ username : %s\n", acc.Username)
	fmt.Printf("  │ email    : %s\n", acc.Email)
	fmt.Printf("  │ group    : %s\n", acc.Group)
	fmt.Printf("  │ password : %s\n", LiteDeveloperPassword)
	fmt.Println("  └──────────────────────────────────────────────────")
	fmt.Println()
}

// appVersion resolves the true version string injected into spawned services
// as APP_VERSION. Priority mirrors scripts/version.sh (docs/architecture/
// versioning.md §4.1): explicit APP_VERSION env, then the /VERSION file
// (plan A fact source), then git-derived {UTC year}.{commit count}+{short
// sha}, else the "dev" sentinel (frontend renders "Ver. Dev").
func appVersion(projectRoot string) string {
	if v := strings.TrimSpace(os.Getenv("APP_VERSION")); v != "" {
		return v
	}
	if b, err := os.ReadFile(filepath.Join(projectRoot, "VERSION")); err == nil {
		if v := strings.TrimSpace(string(b)); v != "" {
			return v
		}
	}
	count := gitLine(projectRoot, "rev-list", "--count", "HEAD")
	sha := gitLine(projectRoot, "rev-parse", "--short=8", "HEAD")
	if count == "" || sha == "" {
		return "dev"
	}
	return fmt.Sprintf("%d.%s+%s", time.Now().UTC().Year(), count, sha)
}

// gitLine runs git in dir and returns the trimmed first line of stdout, or
// "" when git is unavailable (source tarball, git missing, no commits).
func gitLine(dir string, args ...string) string {
	out, err := exec.Command("git", append([]string{"-C", dir}, args...)...).Output()
	if err != nil {
		return ""
	}
	return strings.TrimSpace(string(out))
}

// startAPI builds Verse.Api once and runs the dll in-process
// (never `dotnet run`: same orphan-child problem as `go run`).
//
// The API is published in Release with ReadyToRun so the runtime does not pay
// JIT cost on every boot; the build falls back to a plain Debug build when
// publishing is unavailable (e.g. missing crossgen2 pack).
func (r *Runner) startAPI(md mode.Mode) error {
	srcDir := filepath.Join(r.cfg.ProjectRoot, "core", "src")
	apiDir := filepath.Join(srcDir, "Verse.Api")
	if _, err := os.Stat(filepath.Join(apiDir, "Verse.Api.csproj")); err != nil {
		return fmt.Errorf("Verse.Api missing under %s", srcDir)
	}

	dll, err := r.publishAPI(srcDir)
	if err != nil {
		return err
	}

	env := map[string]string{
		"ASAGITY_MODE":   md.String(),
		"VERSE_API_PORT": r.cfg.APIPort,
		"APP_VERSION":    appVersion(r.cfg.ProjectRoot),
	}
	for k, v := range dotNetRuntimeEnv(md) {
		env[k] = v
	}

	pid, err := r.proc.Spawn(Service, apiDir, env, "dotnet", dll)
	if err != nil {
		return err
	}
	fmt.Printf("[OK] %s starting (pid %d, :%s)\n", DisplayName(Service), pid, r.cfg.APIPort)
	return waitPort(r.cfg.APIPort, 90*time.Second, DisplayName(Service), Service)
}

// publishAPI publishes the API with ReadyToRun and returns the dll path.
func (r *Runner) publishAPI(srcDir string) (string, error) {
	publishDir := filepath.Join(r.cfg.VerseDir, "publish", "api")
	args := []string{
		"publish", "Verse.Api", "-c", "Release",
		"-o", publishDir,
		"-v", "q", "--nologo",
		"-p:PublishReadyToRun=true",
		"-p:PublishReadyToRunComposite=true",
	}
	if err := streamCmd(srcDir, "dotnet", args...); err != nil {
		// ReadyToRun needs a runtime identifier and the crossgen2 pack; fall
		// back to a plain Debug build so development still works offline.
		// The dotnet output already streamed above — no need to repeat it.
		fmt.Printf("[WARN] ReadyToRun publish failed (%v), falling back to debug build\n", err)
		if buildErr := streamCmd(srcDir, "dotnet", "build", "Verse.Api", "-v", "q", "--nologo"); buildErr != nil {
			return "", fmt.Errorf("build Verse.Api: %w", buildErr)
		}
		return filepath.Join(srcDir, "Verse.Api", "bin", "Debug", "net10.0", "Verse.Api.dll"), nil
	}
	return filepath.Join(publishDir, "Verse.Api.dll"), nil
}

// dotNetRuntimeEnv returns the runtime knobs that keep the .NET process
// small and predictable (see docs/backend/dotnet-performance.md).
//
//	dev / lite : workstation GC (fewer GC heaps and threads),
//	                    a bounded heap limit, no tiered-PGO background work.
//	production         : server GC for throughput, heap limit left at the
//	                    container default (75%).
func dotNetRuntimeEnv(md mode.Mode) map[string]string {
	if md == mode.Production {
		return map[string]string{
			"DOTNET_gcServer": "1",
		}
	}

	return map[string]string{
		"DOTNET_gcServer":               "0",
		"DOTNET_GCHeapHardLimitPercent": "60",
		"DOTNET_TieredPGO":              "0",
		"DOTNET_TieredCompilation":      "1",
		"DOTNET_ReadyToRun":             "1",
	}
}

// streamCmd runs a command in dir with its output wired straight to the
// current os.Stdout/os.Stderr. When the termity TUI redirects stdout to a
// pipe (its live capture), the file descriptor passes through to the child
// unchanged, so build progress streams line by line instead of being
// buffered until the command exits.
func streamCmd(dir, name string, args ...string) error {
	cmd := exec.Command(name, args...)
	cmd.Dir = dir
	cmd.Stdout = os.Stdout
	cmd.Stderr = os.Stderr
	return cmd.Run()
}

// waitPort reports displayName in progress text and the short key in the
// actionable `versetool logs <key>` hint.
func waitPort(port string, timeout time.Duration, displayName, key string) error {
	deadline := time.Now().Add(timeout)
	for time.Now().Before(deadline) {
		if process.PortOpen("127.0.0.1", port, 500*time.Millisecond) {
			fmt.Printf("[OK] %s is listening on :%s\n", displayName, port)
			return nil
		}
		time.Sleep(500 * time.Millisecond)
	}
	return fmt.Errorf("%s did not listen on :%s within %s (see `versetool logs %s`)", displayName, port, timeout, key)
}

func (r *Runner) composeFile() (string, error) {
	candidates := []string{
		filepath.Join(r.cfg.ProjectRoot, "container", "docker", "docker-compose-only-db.yaml"),
		filepath.Join(r.cfg.ProjectRoot, "container", "docker", "docker-compose.yaml"),
	}
	for _, c := range candidates {
		if _, err := os.Stat(c); err == nil {
			return c, nil
		}
	}
	return "", fmt.Errorf("no docker compose file found under container/docker")
}

// composeProjectName mirrors the ASAGITY_COMPOSE_PREFIX used by compose files
// for explicit container_name and volume names.
func (r *Runner) composeProjectName() string {
	prefix := strings.TrimSpace(r.cfg.Env["ASAGITY_COMPOSE_PREFIX"])
	if prefix == "" {
		prefix = "asagity"
	}
	return prefix
}

// composeEnv merges the host environment with the values resolved from root
// .env and container/build.env, so Compose interpolation sees secrets, mirror
// overrides and pinned versions without requiring an external --env-file.
func (r *Runner) composeEnv() []string {
	merged := map[string]string{}
	for _, entry := range os.Environ() {
		if i := strings.IndexByte(entry, '='); i > 0 {
			merged[entry[:i]] = entry[i+1:]
		}
	}
	for key, value := range r.cfg.Env {
		merged[key] = value
	}
	out := make([]string, 0, len(merged))
	for key, value := range merged {
		out = append(out, key+"="+value)
	}
	return out
}

// composeFileForMode picks the container file for a start: dev uses the
// disposable tmpfs variant, everything else the persistent only-db file.
func (r *Runner) composeFileForMode(md mode.Mode) (string, error) {
	if md == mode.Dev {
		dev := filepath.Join(r.cfg.ProjectRoot, "container", "docker", "docker-compose-dev-db.yaml")
		if _, err := os.Stat(dev); err == nil {
			return dev, nil
		}
		return "", fmt.Errorf("dev compose file missing: %s", dev)
	}
	return r.composeFile()
}

func (r *Runner) composeUp(svc string) error {
	return r.composeUpMode(svc, mode.Production)
}

func (r *Runner) composeUpMode(svc string, md mode.Mode) error {
	file, err := r.composeFileForMode(md)
	if err != nil {
		return err
	}
	// Stream output live (image pulls can take minutes; buffering hid all
	// progress and made cold starts look hung) and wait for healthchecks so
	// the engine never probes a still-initializing database. The timeout
	// turns a stalled pull into a clear error instead of an endless spinner.
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Minute)
	defer cancel()
	cmd := exec.CommandContext(ctx, "docker", "compose", "-p", r.composeProjectName(), "-f", file, "up", "-d", "--wait", "--wait-timeout", "180", svc)
	cmd.Dir = r.cfg.ProjectRoot
	cmd.Env = r.composeEnv()
	cmd.Stdout = os.Stdout
	cmd.Stderr = os.Stderr
	if err := cmd.Run(); err != nil {
		if ctx.Err() == context.DeadlineExceeded {
			return fmt.Errorf("docker compose up %s timed out after 10m0s (image pull may be stalled; check Docker Hub reachability and retry)", svc)
		}
		return fmt.Errorf("docker compose up %s: %w", svc, err)
	}
	fmt.Printf("[OK] %s container started\n", DisplayName(svc))
	return nil
}

func (r *Runner) composeStop(svc string) {
	if !dockerOK() {
		fmt.Printf("[SKIP] %s: docker unavailable\n", DisplayName(svc))
		return
	}
	file, err := r.composeFile()
	if err != nil {
		return
	}
	cmd := exec.Command("docker", "compose", "-p", r.composeProjectName(), "-f", file, "stop", ComposeService(svc))
	cmd.Dir = r.cfg.ProjectRoot
	cmd.Env = r.composeEnv()
	_ = cmd.Run()
	fmt.Printf("[STOP] %s container stopped\n", DisplayName(svc))
}

// Stop halts svc (or all four when svc is "all"/"").
func (r *Runner) Stop(svc string) {
	key, ok := Normalize(svc)
	if !ok {
		fmt.Printf("[WARN] unknown service %q\n", svc)
		return
	}
	targets := []string{key}
	if key == AllServices {
		targets = []string{Core, Service, CacheDB, DB}
	}
	for _, t := range targets {
		switch t {
		case Core, Service:
			_ = r.proc.Kill(t)
			fmt.Printf("[STOP] %s stopped\n", DisplayName(t))
		case DB, CacheDB:
			// Discovery-driven stop: works for compose, native-run and Podman
			// containers alike, and never touches foreign instances.
			_ = r.stopDatabaseService(ComposeService(t))
		}
	}
}

// Destroy force-kills svc (or all four when svc is "all"/""): SIGKILL with
// no grace period for core/service, `docker compose kill` for db/cache-db.
// Emergency counterpart of Stop — a wedged process that ignores SIGTERM
// still goes down.
func (r *Runner) Destroy(svc string) {
	key, ok := Normalize(svc)
	if !ok {
		fmt.Printf("[WARN] unknown service %q\n", svc)
		return
	}
	targets := []string{key}
	if key == AllServices {
		targets = []string{Core, Service, CacheDB, DB}
	}
	for _, t := range targets {
		switch t {
		case Core, Service:
			if r.proc.PidOf(t) == 0 {
				fmt.Printf("[KILL] %s not running\n", DisplayName(t))
				continue
			}
			r.proc.Destroy(t)
			fmt.Printf("[KILL] %s force-killed\n", DisplayName(t))
		case DB, CacheDB:
			r.composeKill(t)
			r.proc.ClearPID(t)
		}
	}
}

func (r *Runner) composeKill(svc string) {
	if !dockerOK() {
		fmt.Printf("[SKIP] %s: docker unavailable\n", DisplayName(svc))
		return
	}
	file, err := r.composeFile()
	if err != nil {
		return
	}
	cmd := exec.Command("docker", "compose", "-p", r.composeProjectName(), "-f", file, "kill", ComposeService(svc))
	cmd.Dir = r.cfg.ProjectRoot
	cmd.Env = r.composeEnv()
	_ = cmd.Run()
	fmt.Printf("[KILL] %s container killed\n", DisplayName(svc))
}

// Restart stops then starts svc.
func (r *Runner) Restart(svc string, md mode.Mode) error {
	r.Stop(svc)
	time.Sleep(500 * time.Millisecond)
	return r.Start(svc, md)
}

// Level is one rung of the three-level status probe.
type Level struct {
	Process bool // pid alive (containers: compose ps)
	Port    bool // TCP connect
	Health  bool // /healthz 200 (core/service only)
	RSSKB   int  // resident set size in kB (0 when unknown)
}

// Status probes every known service.
func (r *Runner) Status() map[string]Level {
	out := map[string]Level{}
	for _, svc := range All {
		out[svc] = r.probe(svc)
	}
	return out
}

func (r *Runner) probe(svc string) Level {
	var lv Level
	switch svc {
	case Core, Service:
		port := r.cfg.EnginePort
		base := r.EngineURL()
		if svc == Service {
			port = r.cfg.APIPort
			base = r.APIURL()
		}
		pid := r.proc.PidOf(svc)
		lv.Process = pid > 0
		lv.RSSKB = process.RSS(pid)
		lv.Port = process.PortOpen("127.0.0.1", port, 500*time.Millisecond)
		lv.Health = process.HealthOK(base+"/healthz", 3*time.Second)
	case DB:
		lv.Process = containerUp(r.containerName("postgres"))
		lv.Port = process.PortOpen("127.0.0.1", dbPort(r.cfg), 500*time.Millisecond)
	case CacheDB:
		lv.Process = containerUp(r.containerName("valkey"))
		lv.Port = process.PortOpen("127.0.0.1", "6379", 500*time.Millisecond)
	}
	return lv
}

func dbPort(cfg *config.Config) string {
	if p, ok := cfg.Env["DB_PORT"]; ok && p != "" {
		return p
	}
	return "5432"
}

// containerName resolves the compose-derived container name. Compose files use
// explicit container_name values based on ASAGITY_COMPOSE_PREFIX.
func (r *Runner) containerName(service string) string {
	prefix := strings.TrimSpace(r.cfg.Env["ASAGITY_COMPOSE_PREFIX"])
	if prefix == "" {
		prefix = "asagity"
	}
	return prefix + "_" + service
}

func containerUp(name string) bool {
	if dockerOK() {
		if out, err := exec.Command("docker", "ps", "--filter", "name="+name, "--format", "{{.Names}}").Output(); err == nil && len(out) > 0 {
			return true
		}
	}
	if lookPath("podman") {
		out, err := exec.Command("podman", "ps", "--filter", "name="+name, "--format", "{{.Names}}").Output()
		return err == nil && len(out) > 0
	}
	return false
}

func dockerOK() bool {
	return exec.Command("docker", "info").Run() == nil
}

func join(xs []string) string {
	out := ""
	for i, x := range xs {
		if i > 0 {
			out += ", "
		}
		out += x
	}
	return out
}
