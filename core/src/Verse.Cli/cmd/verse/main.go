// Command versetool (Verse tool) manages the Asagity server lifecycle.
//
// Dual form: with arguments it runs one command and exits (script-friendly);
// without arguments on a TTY it opens the Termity Base CLI — a semantic
// /command REPL (/help inside) with a per-run session journal (/recent).
//
// Global flag:
//
//	--mode=dev|lite|production   overrides everything for this run.
//
// Services: core (Core Engine, Go daemon :SERVER_PORT), service (Service
// Modules, C# :VERSE_API_PORT), db + cache-db containers (production only).
package main

import (
	"bufio"
	"fmt"
	"io"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/CyaniAgent/Asagity/core/src/Verse.Cli/internal/config"
	"github.com/CyaniAgent/Asagity/core/src/Verse.Cli/internal/doctor"
	"github.com/CyaniAgent/Asagity/core/src/Verse.Cli/internal/engineapi"
	"github.com/CyaniAgent/Asagity/core/src/Verse.Cli/internal/mode"
	"github.com/CyaniAgent/Asagity/core/src/Verse.Cli/internal/modulemgr"
	"github.com/CyaniAgent/Asagity/core/src/Verse.Cli/internal/process"
	"github.com/CyaniAgent/Asagity/core/src/Verse.Cli/internal/runner"
	"github.com/CyaniAgent/Asagity/core/src/Verse.Cli/internal/termity"
)

const usage = `versetool - Verse tool, the Asagity server manager

Usage:
  versetool [--mode=<dev|lite|production>] <command> [args]
  versetool                          interactive Termity Base CLI (TTY only)

Interactive mode (Termity Base CLI):
  run versetool with no arguments on a terminal to open the REPL:
    /start /stop /restart /destroy /status /health /doctor
    /logs /dev /app /db /mode /recent /help /exit
  every run is a fresh session (input history resets); the command journal
  is persisted under .verse/sessions/ and browsable with /recent.
  scripts keep the argument form below — it is unchanged.

Service keys (arguments): core | service | db | cache-db | all
Display names: Core Engine | Service Modules | Database | Valkey

Commands:
  start [prod|dev|lite] [service]   start services (default: prod, all)
  stop [all|core|service|db|cache-db] stop services (default: all)
  destroy [-y] [all|core|service|db|cache-db]  force-kill, asks y/N; -y for scripts
  restart [prod|dev|lite] [service] restart services (default: prod, all)
  status                              three-level status: process, port, /healthz
  logs <core|service>                 print last 50 log lines
  health                              check Core Engine + Service Modules /healthz
  doctor                              environment and service diagnostics
  deps [install|verify] [go|dotnet|all]  download Go + .NET dependencies (default: install all)
  app list                            list installed .aap applications
  app enable <name>                   enable an application
  app disable <name>                  disable an application
  db status                           show database mode, path and seeded account
  db start [all|db|cache-db]          start database containers (reuse existing when present)
  db stop [all|db|cache-db]           stop our database containers (foreign ones untouched)
  db setenv [docker|podman|package|auto]  show/set DB_RUNTIME preference (default auto)
  db install [provider]               install/configure PostgreSQL + Valkey (docker|podman|package|panel|apple|manual)
  help                                show this help

Start shorthands (service defaults to all):
  start          production
  start prod     production (PostgreSQL + Valkey via docker)
  start dev      dev stack (PostgreSQL + Valkey, disposable tmpfs data)
  start lite     developing lite (SQLite + in-process cache)
  start dev service  dev mode, Service Modules only

Mode precedence: --mode flag > start shorthand > ASAGITY_MODE > production.
status/logs/health/doctor resolve the mode the usual way (--mode > ASAGITY_MODE > production).

Ports: Core Engine :SERVER_PORT (default 2048), Service Modules :VERSE_API_PORT (default 2050).
`

func main() {
	if err := run(os.Args[1:]); err != nil {
		fmt.Fprintln(os.Stderr, "versetool: "+err.Error())
		os.Exit(1)
	}
}

func run(argv []string) error {
	modeFlag, rest := splitModeFlag(argv)
	if len(rest) == 0 {
		return interactive(modeFlag)
	}

	cfg, err := config.Load()
	if err != nil {
		return err
	}
	md := mode.Resolve(modeFlag, cfg.Env["ASAGITY_MODE"])
	r, err := runner.New(cfg)
	if err != nil {
		return err
	}

	switch rest[0] {
	case "start":
		svc, md := resolveStart(rest[1:], modeFlag)
		key, ok := runner.Normalize(svc)
		if !ok {
			return unknownService(svc)
		}
		return r.Start(key, md)
	case "stop":
		key, ok := runner.Normalize(svcArg(rest))
		if !ok {
			return unknownService(svcArg(rest))
		}
		r.Stop(key)
		return nil
	case "destroy":
		// -y/--yes skips the prompt so automation can recover a wedged
		// stack without a TTY; interactive use always asks.
		svc, skipPrompt := "all", false
		for _, a := range rest[1:] {
			switch a {
			case "-y", "--yes":
				skipPrompt = true
			default:
				svc = a
			}
		}
		key, ok := runner.Normalize(svc)
		if !ok {
			return unknownService(svc)
		}
		if !skipPrompt && !confirmed(os.Stdin,
			fmt.Sprintf("force-kill %s (no graceful shutdown)", runner.DisplayName(key))) {
			fmt.Println("aborted")
			return nil
		}
		r.Destroy(key)
		return nil
	case "restart":
		svc, md := resolveStart(rest[1:], modeFlag)
		key, ok := runner.Normalize(svc)
		if !ok {
			return unknownService(svc)
		}
		return r.Restart(key, md)
	case "status":
		return cmdStatus(r)
	case "logs":
		if len(rest) < 2 {
			return fmt.Errorf("usage: versetool logs <core|service>")
		}
		key, ok := runner.Normalize(rest[1])
		if !ok || (key != runner.Core && key != runner.Service) {
			return fmt.Errorf("usage: versetool logs <core|service>")
		}
		return cmdLogs(r, key)
	case "health":
		return cmdHealth(r)
	case "doctor":
		checks := doctor.Run(cfg, r, md)
		doctor.Print(checks)
		if !doctor.Overall(checks) {
			return fmt.Errorf("doctor found failing checks (mode=%s)", md)
		}
		return nil
	case "deps":
		return cmdDeps(r, rest[1:])
	case "app":
		return cmdApp(cfg, rest[1:])
	case "db":
		if len(rest) > 1 {
			switch rest[1] {
			case "install":
				return cmdDBInstall(cfg, r, rest[2:])
			case "start":
				return cmdDBStart(cfg, r, md, rest[2:])
			case "stop":
				return cmdDBStop(cfg, r, rest[2:])
			case "setenv":
				return cmdDBSetenv(cfg, rest[2:])
			}
		}
		return cmdDB(cfg, r, md)
	case "help", "-h", "--help":
		fmt.Print(usage)
		return nil
	default:
		return fmt.Errorf("unknown command %q\n\n%s", rest[0], usage)
	}
}

// resolveStart parses [mode-alias] [service] after start/restart.
// Bare start/restart means production + all services; an explicit --mode
// flag always wins; ASAGITY_MODE is intentionally not consulted here so the
// start line alone fully determines the mode.
func resolveStart(args []string, flagVal string) (svc string, md mode.Mode) {
	svc, md = "all", mode.Production
	validFlag := false
	if m, ok := mode.Parse(flagVal); ok {
		md, validFlag = m, true
	}
	rest := args
	if len(rest) > 0 {
		if m, ok := mode.Alias(rest[0]); ok {
			if !validFlag {
				md = m
			}
			rest = rest[1:]
		}
	}
	if len(rest) > 0 {
		svc = rest[0]
	}
	return svc, md
}

// splitModeFlag extracts --mode=x / --mode x from the front of argv.
func splitModeFlag(argv []string) (string, []string) {
	var flagVal string
	var rest []string
	for i := 0; i < len(argv); i++ {
		a := argv[i]
		if a == "--mode" && i+1 < len(argv) {
			flagVal = argv[i+1]
			i++
			continue
		}
		if v, ok := strings.CutPrefix(a, "--mode="); ok {
			flagVal = v
			continue
		}
		rest = append(rest, a)
	}
	return flagVal, rest
}

// confirmed asks for an explicit y/N before an irreversible action.
// -y/--yes in args skips the prompt for scripted use.
func confirmed(in io.Reader, what string) bool {
	fmt.Printf("%s — continue? [y/N] ", what)
	line, _ := bufio.NewReader(in).ReadString('\n')
	switch strings.ToLower(strings.TrimSpace(line)) {
	case "y", "yes":
		return true
	default:
		return false
	}
}

func svcArg(rest []string) string {
	if len(rest) > 1 {
		return rest[1]
	}
	return "all"
}

func unknownService(svc string) error {
	return fmt.Errorf("unknown service %q (want all|core|service|db|cache-db)", svc)
}

func cmdStatus(r *runner.Runner) error {
	st := r.Status()
	fmt.Printf("%-16s %-9s %-7s %-7s %-10s\n", "SERVICE", "PROCESS", "PORT", "HEALTH", "RSS")
	fmt.Println(strings.Repeat("-", 56))
	for _, svc := range runner.All {
		lv := st[svc]
		fmt.Printf("%-16s %-9s %-7s %-7s %-10s\n",
			runner.DisplayName(svc), yesNo(lv.Process), yesNo(lv.Port), healthCell(svc, lv.Health), rssCell(lv.RSSKB))
	}
	return nil
}

// rssCell renders the resident memory of a process.
func rssCell(kb int) string {
	if kb <= 0 {
		return "-"
	}
	return fmt.Sprintf("%.1f MB", float64(kb)/1024.0)
}

func healthCell(svc string, ok bool) string {
	if svc == runner.DB || svc == runner.CacheDB {
		return "-"
	}
	return yesNo(ok)
}

func yesNo(ok bool) string {
	if ok {
		return "UP"
	}
	return "DOWN"
}

func cmdLogs(r *runner.Runner, svc string) error {
	if svc != runner.Core && svc != runner.Service {
		return fmt.Errorf("usage: versetool logs <core|service>")
	}
	out, err := process.Tail(r.Proc().LogFile(svc), 50)
	if err != nil {
		return fmt.Errorf("no logs for %s yet: %w", svc, err)
	}
	fmt.Print(out)
	return nil
}

func cmdHealth(r *runner.Runner) error {
	core := process.HealthOK(r.EngineURL()+"/healthz", 3*time.Second)
	service := process.HealthOK(r.APIURL()+"/healthz", 3*time.Second)
	fmt.Printf("%-16s %s (%s/healthz)\n", runner.DisplayName(runner.Core), yesNo(core), r.EngineURL())
	fmt.Printf("%-16s %s (%s/healthz)\n", runner.DisplayName(runner.Service), yesNo(service), r.APIURL())
	if !core {
		return fmt.Errorf("%s unhealthy", runner.DisplayName(runner.Core))
	}
	return nil
}

func cmdApp(cfg *config.Config, args []string) error {
	mgr, err := modulemgr.New(cfg.AppsDir)
	if err != nil {
		return err
	}
	if len(args) == 0 || args[0] == "list" {
		apps, err := mgr.List()
		if err != nil {
			return err
		}
		if len(apps) == 0 {
			fmt.Printf("no .aap applications installed under %s\n", cfg.AppsDir)
			return nil
		}
		for _, a := range apps {
			state := "enabled"
			if !a.Enabled {
				state = "disabled"
			}
			fmt.Printf("%-24s %-10s %s\n", a.Name, a.Version, state)
		}
		return nil
	}
	if len(args) < 2 {
		return fmt.Errorf("usage: versetool app <list|enable|disable> [name]")
	}
	switch args[0] {
	case "enable":
		if err := mgr.Enable(args[1]); err != nil {
			return err
		}
		fmt.Printf("[OK] app %s enabled\n", args[1])
		return nil
	case "disable":
		if err := mgr.Disable(args[1]); err != nil {
			return err
		}
		fmt.Printf("[OK] app %s disabled\n", args[1])
		return nil
	default:
		return fmt.Errorf("usage: versetool app <list|enable|disable> [name]")
	}
}

// cmdDB reports the storage state of the instance: effective mode, database
// location and the seeded administrator/developer account. The CLI owns no
// database driver, so every fact comes from the engine's own endpoints.
// cmdDeps downloads (install) or checks (verify) Go and .NET dependencies
// sequentially: Go first, then .NET, stopping at the first failure. Script
// output stays English; the REPL handler drives the same steps with
// localized phase lines.
func cmdDeps(r *runner.Runner, args []string) error {
	action, target, ok := runner.ParseDepsArgs(args)
	if !ok {
		return fmt.Errorf("usage: versetool deps [install|verify] [go|dotnet|all]")
	}
	type step struct {
		name string
		goFn func() error
	}
	steps := []step{
		{"Go", r.InstallGoDependencies},
		{".NET", r.InstallDotNetDependencies},
	}
	if action == "verify" {
		steps = []step{
			{"Go", r.VerifyGoDependencies},
			{".NET", r.VerifyDotNetDependencies},
		}
	}
	for _, s := range steps {
		if target != runner.DepsAll && depsTargetName(target) != s.name {
			continue
		}
		verb := "installing"
		if action == "verify" {
			verb = "verifying"
		}
		fmt.Printf("[DEV] %s %s dependencies ...\n", verb, s.name)
		if err := s.goFn(); err != nil {
			return fmt.Errorf("%s dependencies: %w", s.name, err)
		}
		fmt.Printf("[OK] %s dependencies %s\n", s.name, depsPast(action))
	}
	return nil
}

func depsTargetName(target string) string {
	if target == runner.DepsDotNet {
		return ".NET"
	}
	return "Go"
}

func depsPast(action string) string {
	if action == "verify" {
		return "verified"
	}
	return "installed"
}

// cmdDBInstall is the script-form guided database installer. Prompts run on
// stdin (a real terminal in script use); output stays English like the rest
// of the argument form.
func cmdDBInstall(cfg *config.Config, r *runner.Runner, args []string) error {
	provider, ok := runner.ParseDBInstallArgs(args)
	if !ok {
		return fmt.Errorf("usage: versetool db install [docker|podman|package|panel|apple|manual]")
	}
	platform := runner.DetectPlatform()
	det := runner.DetectEnvironment()
	reader := bufio.NewReader(os.Stdin)
	prompt := func(label, def string) string {
		if def != "" {
			fmt.Printf("%s [%s]: ", label, def)
		} else {
			fmt.Printf("%s: ", label)
		}
		line, _ := reader.ReadString('\n')
		line = strings.TrimSpace(line)
		if line == "" {
			return def
		}
		return line
	}
	promptPassword := func() string {
		for {
			fmt.Print("DB password: ")
			line, _ := reader.ReadString('\n')
			if pw := strings.TrimSpace(line); pw != "" {
				return pw
			}
			fmt.Println("  password is required")
		}
	}
	creds := runner.DefaultDBConfig()
	askContainer := func() {
		creds.Name = prompt("Database name", creds.Name)
		creds.User = prompt("DB user", creds.User)
		creds.Password = promptPassword()
	}
	askConnect := func() {
		creds.Host = prompt("PostgreSQL host", creds.Host)
		port := prompt("PostgreSQL port", fmt.Sprint(creds.Port))
		if n, err := strconv.Atoi(port); err == nil && n > 0 {
			creds.Port = n
		}
		creds.Name = prompt("Database name", creds.Name)
		creds.User = prompt("DB user", creds.User)
		creds.Password = promptPassword()
	}
	envPath := cfg.ProjectRoot + "/.env"
	finish := func() error {
		if err := runner.WriteDBEnv(envPath, creds); err != nil {
			return err
		}
		if err := r.ProbeDB(creds); err != nil {
			return err
		}
		fmt.Printf("[OK] database ready at %s:%d (db=%s user=%s). Next: versetool start prod\n",
			creds.Host, creds.Port, creds.Name, creds.User)
		return nil
	}

	if provider == "" {
		opts := runner.OptionsForPlatform(platform, det)
		if len(opts) == 0 {
			fmt.Println("No installable provider detected. See docs/setup/database-manual-install.md")
			return nil
		}
		fmt.Println("Install database — choose a provider (Enter = default):")
		defIdx := 0
		for i, o := range opts {
			marker := ""
			if o.Default {
				marker = " ⬅"
				defIdx = i
			}
			fmt.Printf("  %d) %s%s\n", i+1, o.ID, marker)
		}
		choice := prompt("Provider", fmt.Sprint(defIdx+1))
		n, err := strconv.Atoi(choice)
		if err != nil || n < 1 || n > len(opts) {
			return fmt.Errorf("invalid choice %q", choice)
		}
		provider = opts[n-1].ID
	}

	switch provider {
	case runner.DBProviderDocker, runner.DBProviderPodman:
		askContainer()
		fmt.Printf("[DEV] starting %s containers ...\n", provider)
		if err := r.StartDBContainers(provider, creds); err != nil {
			return err
		}
		return finish()
	case runner.DBProviderPackage:
		manager := platform.Manager
		if manager == "" {
			manager = det.Manager
		}
		if manager == "" {
			fmt.Println("No supported package manager detected. See docs/setup/database-manual-install.md")
			return nil
		}
		askConnect()
		fmt.Printf("[DEV] installing PostgreSQL + Valkey via %s (sudo may prompt) ...\n", manager)
		if err := r.RunPackageInstall(manager); err != nil {
			return err
		}
		if err := r.CreateDBUserViaSudo(creds); err != nil {
			return err
		}
		return finish()
	case runner.DBProviderPanel:
		switch {
		case det.Panel == "":
			fmt.Println("No BT Panel / 1Panel detected on this host.")
			return nil
		case !det.PanelDB:
			fmt.Printf("Panel [%s] detected but its PostgreSQL/Valkey is not installed yet — install them in the panel UI, then re-run: versetool db install panel\n", det.Panel)
			return nil
		}
		askConnect()
		return finish()
	case runner.DBProviderApple:
		fmt.Println("Apple Container needs macOS 26+ on Apple silicon. v1 guides you to Docker or Manual instead; see docs/setup/database-manual-install.md.")
		return nil
	case runner.DBProviderManual:
		if platform.GOOS == "windows" {
			fmt.Println("On Windows, run versetool inside WSL2 (Ubuntu) for the Linux flow, or follow docs/setup/database-manual-install.md.")
			return nil
		}
		if runner.PackageInstalledNow() {
			askConnect()
			return finish()
		}
		fmt.Println("Manual setup guide: docs/setup/database-manual-install.md — after installing, re-run: versetool db install manual")
		return nil
	}
	return fmt.Errorf("unknown provider %q", provider)
}

// cmdDBStart ensures the requested database services are running through
// the discovery layer (reuse/start ours, create via compose when absent).
func cmdDBStart(cfg *config.Config, r *runner.Runner, md mode.Mode, args []string) error {
	targets, ok := runner.ParseDBTargets(args)
	if !ok {
		return fmt.Errorf("usage: versetool db start [all|db|cache-db]")
	}
	for _, key := range targets {
		if err := r.StartDBService(key, md); err != nil {
			return err
		}
	}
	return nil
}

// cmdDBStop stops our database containers through the discovery layer.
// Foreign instances are reported and left untouched.
func cmdDBStop(cfg *config.Config, r *runner.Runner, args []string) error {
	targets, ok := runner.ParseDBTargets(args)
	if !ok {
		return fmt.Errorf("usage: versetool db stop [all|db|cache-db]")
	}
	for _, key := range targets {
		if err := r.StopDBService(key); err != nil {
			return err
		}
	}
	return nil
}

// cmdDBSetenv shows or sets DB_RUNTIME in the root .env (default: auto).
func cmdDBSetenv(cfg *config.Config, args []string) error {
	if len(args) == 0 {
		pref := runner.DBRuntimeAuto
		if v, ok := runner.NormalizeDBRuntime(cfg.Env["DB_RUNTIME"]); ok {
			pref = v
		}
		fmt.Printf("DB_RUNTIME: %s\n", pref)
		return nil
	}
	if len(args) > 1 {
		return fmt.Errorf("usage: versetool db setenv [docker|podman|package|auto]")
	}
	value, ok := runner.NormalizeDBRuntime(args[0])
	if !ok || args[0] == "" {
		return fmt.Errorf("usage: versetool db setenv [docker|podman|package|auto]")
	}
	if err := runner.SetEnvValue(cfg.ProjectRoot+"/.env", "DB_RUNTIME", value); err != nil {
		return err
	}
	cfg.Env["DB_RUNTIME"] = value
	fmt.Printf("[OK] DB_RUNTIME=%s\n", value)
	return nil
}

func cmdDB(cfg *config.Config, r *runner.Runner, md mode.Mode) error {
	fmt.Printf("DATABASE STATUS (mode: %s)\n", md)
	fmt.Println(strings.Repeat("-", 52))
	fmt.Printf("  runtime     : %s\n", r.RuntimePreference())
	for _, key := range []string{runner.DB, runner.CacheDB} {
		if pid := r.DBPID(key); pid > 0 {
			fmt.Printf("  %-10s pid: %d\n", runner.DisplayName(key), pid)
		}
	}

	switch md {
	case mode.Lite:
		fmt.Printf("  engine      : %s\n", r.EngineURL())
		fmt.Printf("  sqlite path : %s\n", cfg.LiteDBPath())
		fmt.Printf("  cache       : in-process memory (no external service)\n")
	default:
		fmt.Printf("  engine      : %s\n", r.EngineURL())
		fmt.Printf("  postgres    : %s:%s/%s\n", cfg.Env["DB_HOST"], cfg.Env["DB_PORT"], cfg.Env["DB_NAME"])
		valkeyAddr := cfg.Env["VALKEY_ADDR"]
		if valkeyAddr == "" {
			valkeyAddr = cfg.Env["REDIS_ADDR"] // deprecated alias
		}
		fmt.Printf("  valkey      : %s\n", valkeyAddr)
	}

	acc, err := engineapi.FetchDeveloperAccount(r.EngineURL(), 3*time.Second)
	switch {
	case err != nil:
		fmt.Printf("  account     : %s unreachable (start it with `versetool start`)\n", runner.DisplayName(runner.Core))
		return nil
	case !acc.Exists:
		fmt.Println("  account     : none seeded yet")
		return nil
	default:
		fmt.Printf("  account     : %s <%s>\n", acc.Username, acc.Email)
		fmt.Printf("  group       : %s (%s)\n", acc.Group, acc.GroupID)
		if md == mode.Lite || md == mode.Dev {
			fmt.Printf("  password    : %s (fixed dev credential)\n", runner.LiteDeveloperPassword)
		}
	}
	return nil
}

// interactive runs the numbered menu when no command is given.
// interactive launches the Termity Base CLI (semantic /command REPL) when
// stdin+stdout are a TTY; scripted environments get guidance instead of a
// menu they cannot drive.
func interactive(modeFlag string) error {
	if !isTerminal(os.Stdin) || !isTerminal(os.Stdout) {
		fmt.Fprintln(os.Stderr,
			"versetool: interactive mode needs a TTY.\n"+
				"  use the argument form for scripts: versetool start dev, versetool status, ...")
		return nil
	}
	cfg, err := config.Load()
	if err != nil {
		return err
	}
	md := mode.Resolve(modeFlag, cfg.Env["ASAGITY_MODE"])
	r, err := runner.New(cfg)
	if err != nil {
		return err
	}
	return termity.Run(cfg, r, md)
}

// isTerminal reports whether f is attached to a character device.
func isTerminal(f *os.File) bool {
	info, err := f.Stat()
	if err != nil {
		return false
	}
	return info.Mode()&os.ModeCharDevice != 0
}
