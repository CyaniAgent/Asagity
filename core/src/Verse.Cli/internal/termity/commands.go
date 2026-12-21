package termity

import (
	"bufio"
	"fmt"
	"os"
	"strings"
	"time"

	"github.com/CyaniAgent/Asagity/core/src/Verse.Cli/internal/config"
	"github.com/CyaniAgent/Asagity/core/src/Verse.Cli/internal/doctor"
	"github.com/CyaniAgent/Asagity/core/src/Verse.Cli/internal/engineapi"
	"github.com/CyaniAgent/Asagity/core/src/Verse.Cli/internal/mode"
	"github.com/CyaniAgent/Asagity/core/src/Verse.Cli/internal/modulemgr"
	"github.com/CyaniAgent/Asagity/core/src/Verse.Cli/internal/process"
	"github.com/CyaniAgent/Asagity/core/src/Verse.Cli/internal/runner"
	"github.com/CyaniAgent/Asagity/core/src/Verse.Cli/internal/termity/nlp"
)

// Env is the handler environment: config, runner, the mutable session mode
// (changed by /mode) and reply language (changed by /lang). The Live hooks are
// injected by the TUI (nil in tests / plain runs): they receive an already
// colorized line and push it into the transcript immediately, so long
// operations stream progress instead of dumping it all at the end.
type Env struct {
	Cfg        *config.Config
	Runner     *runner.Runner
	Mode       mode.Mode
	Lang       nlp.Lang        // session preference: auto or a locked language
	ActiveLang nlp.Lang        // language of the current command (set by dispatch)
	DBCreds    runner.DBConfig // collected by the /db install prompts (never journaled)
	st         styles

	LiveRunner func(line string)      // runner progress ([OK] engine starting...)
	LiveLog    func(svc, line string) // service log tail lines
}

// handlerLang returns the language for a handler's user-visible lines.
func handlerLang(env *Env) nlp.Lang {
	if env == nil {
		return nlp.En
	}
	if env.ActiveLang != "" && env.ActiveLang != nlp.Auto {
		return env.ActiveLang
	}
	if env.Lang != "" && env.Lang != nlp.Auto {
		return env.Lang
	}
	return nlp.En
}

// streamRunner runs fn while forwarding every line it prints to LiveRunner.
// When a live sink is attached the lines are NOT returned (the transcript
// already has them); without one they are collected as before.
func (e *Env) streamRunner(fn func()) []string {
	var live func(string)
	if e.LiveRunner != nil {
		live = e.LiveRunner
	}
	lines := captureStream(fn, live)
	if live != nil {
		return nil
	}
	return lines
}

// Outcome is one command result: colored lines for the transcript plus the
// success flag journaled to the session file. Follow/Unfollow request live
// log tails from the TUI layer (Supervisor-style streaming).
type Outcome struct {
	OK       bool
	Lines    []string
	Follow   []string // start tailing these services' logs after success
	Unfollow bool     // detach all log tails
}

// command is one /verb in the registry.
type command struct {
	Name    string
	Usage   string
	Desc    string
	Confirm bool // inline y/N confirmation before running (destroy)
	Run     func(args []string, env *Env) Outcome
}

// registry is the command table; order drives /help. Built in init() because
// cmdHelp renders the registry itself (a package-var initializer referring to
// a function that reads the same var is an initialization cycle).
var registry []*command

func init() {
	registry = []*command{
		{
			Name:  "start",
			Usage: "/start [prod|dev|lite] [service]",
			Desc:  "start services (default: session mode, all)",
			Run:   cmdStart,
		},
		{
			Name:  "stop",
			Usage: "/stop [service]",
			Desc:  "stop services gracefully (default: all)",
			Run:   cmdStop,
		},
		{
			Name:  "restart",
			Usage: "/restart [prod|dev|lite] [service]",
			Desc:  "restart services (default: session mode, all)",
			Run:   cmdRestart,
		},
		{
			Name:    "destroy",
			Usage:   "/destroy [service]",
			Desc:    "force-kill services, no grace period (emergency)",
			Confirm: true,
			Run:     cmdDestroy,
		},
		{
			Name:  "status",
			Usage: "/status",
			Desc:  "three-level status: process, port, /healthz + RSS",
			Run:   cmdStatusLines,
		},
		{
			Name:  "health",
			Usage: "/health",
			Desc:  "probe Core Engine + Service Modules /healthz",
			Run:   cmdHealthLines,
		},
		{
			Name:  "doctor",
			Usage: "/doctor",
			Desc:  "environment and service diagnostics",
			Run:   cmdDoctorLines,
		},
		{
			Name:  "logs",
			Usage: "/logs [-f] <core|service|off>",
			Desc:  "last 50 log lines; -f follows live, off detaches",
			Run:   cmdLogsLines,
		},
		{
			Name:  "dev",
			Usage: "/dev <build [core|service|web|all]|cache-clean>",
			Desc:  "dev tools: git-aware build, redundant cache cleanup",
			Run:   cmdDev,
		},
		{
			Name:  "deps",
			Usage: "/deps [install|verify] [go|dotnet|all]",
			Desc:  nlp.T("desc.deps", nlp.En),
			Run:   cmdDeps,
		},
		{
			Name:  "app",
			Usage: "/app <list|enable|disable> [name]",
			Desc:  "manage installed .aap applications",
			Run:   cmdAppLines,
		},
		{
			Name:  "db",
			Usage: "/db",
			Desc:  "database mode, path and seeded account",
			Run:   cmdDBLines,
		},
		{
			Name:  "mode",
			Usage: "/mode [prod|dev|lite]",
			Desc:  "show or switch the session mode",
			Run:   cmdMode,
		},
		{
			Name:  "lang",
			Usage: "/lang [auto|zh|en|ja]",
			Desc:  nlp.T("help.lang", nlp.En),
			Run:   cmdLang,
		},
		{
			Name:  "recent",
			Usage: "/recent [id]",
			Desc:  "list past sessions; with id, show its command flow",
			Run:   cmdRecent,
		},
		{
			Name:  "help",
			Usage: "/help",
			Desc:  "this help",
			Run:   cmdHelp,
		},
		{
			Name:  "exit",
			Usage: "/exit",
			Desc:  "leave the CLI (also /q, /quit, Ctrl+C / Ctrl+D)",
			Run:   cmdExit,
		},
	}
}

// commandNames returns every verb for suggestions/completion.
func commandNames() []string {
	out := make([]string, 0, len(registry))
	for _, c := range registry {
		out = append(out, c.Name)
	}
	return out
}

// lookup resolves an exact verb; empty string when unknown.
func lookup(name string) *command {
	for _, c := range registry {
		if c.Name == name {
			return c
		}
	}
	return nil
}

// suggest returns the closest verb within edit distance 2 ("" when none).
// Damerau distance (adjacent transposition counts 1) so common typos like
// "stauts" resolve to "status" rather than tying with "start".
func suggest(name string) string {
	if name == "" {
		return ""
	}
	best, bestD := "", 3
	for _, c := range registry {
		if d := damerauLevenshtein(name, c.Name); d < bestD {
			best, bestD = c.Name, d
		}
	}
	return best
}

// levenshtein is the classic edit distance (small strings only).
func levenshtein(a, b string) int {
	ra, rb := []rune(a), []rune(b)
	prev := make([]int, len(rb)+1)
	cur := make([]int, len(rb)+1)
	for j := range prev {
		prev[j] = j
	}
	for i := 1; i <= len(ra); i++ {
		cur[0] = i
		for j := 1; j <= len(rb); j++ {
			cost := 1
			if ra[i-1] == rb[j-1] {
				cost = 0
			}
			cur[j] = min3(prev[j]+1, cur[j-1]+1, prev[j-1]+cost)
		}
		prev, cur = cur, prev
	}
	return prev[len(rb)]
}

// damerauLevenshtein is the optimal string alignment distance: levenshtein
// plus adjacent-transposition = 1.
func damerauLevenshtein(a, b string) int {
	ra, rb := []rune(a), []rune(b)
	la, lb := len(ra), len(rb)
	d := make([][]int, la+1)
	for i := range d {
		d[i] = make([]int, lb+1)
		d[i][0] = i
	}
	for j := range d[0] {
		d[0][j] = j
	}
	for i := 1; i <= la; i++ {
		for j := 1; j <= lb; j++ {
			cost := 1
			if ra[i-1] == rb[j-1] {
				cost = 0
			}
			d[i][j] = min3(d[i-1][j]+1, d[i][j-1]+1, d[i-1][j-1]+cost)
			if i > 1 && j > 1 && ra[i-1] == rb[j-2] && ra[i-2] == rb[j-1] {
				d[i][j] = min(d[i][j], d[i-2][j-2]+1)
			}
		}
	}
	return d[la][lb]
}

func min3(a, b, c int) int {
	if b < a {
		a = b
	}
	if c < a {
		a = c
	}
	return a
}

// captureStream redirects stdout+stderr while fn runs, splitting the output
// into lines. When onLine is non-nil it is called for EACH line as it
// arrives (streaming, Supervisor-style); the full slice is returned either
// way so callers without a live sink can batch it. The runner reports
// progress with fmt.Printf, so this keeps TUI rendering intact without
// rewriting the runner.
func captureStream(fn func(), onLine func(string)) []string {
	oldOut, oldErr := os.Stdout, os.Stderr
	r, w, err := os.Pipe()
	if err != nil {
		fn()
		return nil
	}
	os.Stdout, os.Stderr = w, w
	done := make(chan []string, 1)
	go func() {
		var lines []string
		sc := bufio.NewScanner(r)
		sc.Buffer(make([]byte, 0, 64*1024), 1024*1024)
		for sc.Scan() {
			if t := strings.TrimRight(sc.Text(), "\r"); t != "" {
				lines = append(lines, t)
				if onLine != nil {
					onLine(t)
				}
			}
		}
		done <- lines
	}()
	fn()
	_ = w.Close()
	os.Stdout, os.Stderr = oldOut, oldErr
	return <-done
}

// capture is the batch variant of captureStream (no live sink).
func capture(fn func()) []string {
	return captureStream(fn, nil)
}

// resolveTarget parses "[prod|dev|lite] [service]" against the session
// default, mirroring the argument form of `versetool start`.
func resolveTarget(args []string, def mode.Mode) (string, mode.Mode, bool) {
	svc, md := "all", def
	if len(args) > 0 {
		if m, ok := mode.Alias(args[0]); ok {
			md = m
			if len(args) > 1 {
				svc = args[1]
			}
		} else {
			svc = args[0]
		}
	}
	key, ok := runner.Normalize(svc)
	if !ok {
		return "", md, false
	}
	return key, md, true
}

// serviceArg validates a bare "[service]" argument (stop/destroy).
func serviceArg(args []string) (string, bool) {
	if len(args) == 0 {
		return runner.AllServices, true
	}
	return runner.Normalize(args[0])
}

func invalidUsage(env *Env, usage string) Outcome {
	return Outcome{OK: false, Lines: []string{
		env.st.warn.Render(nlp.Tf("usage.line", handlerLang(env), usage))}}
}

// cmdStart implements /start (async; the caller runs it in a goroutine).
// Progress streams live; on success the TUI attaches to the service logs.
func cmdStart(args []string, env *Env) Outcome {
	svc, md, ok := resolveTarget(args, env.Mode)
	if !ok {
		return invalidUsage(env, "/start [prod|dev|lite] [service]")
	}
	env.streamRunner(func() { _ = env.Runner.Start(svc, md) })
	return Outcome{OK: true, Follow: loggable(svc)}
}

func cmdStop(args []string, env *Env) Outcome {
	svc, ok := serviceArg(args)
	if !ok {
		return invalidUsage(env, "/stop [service]")
	}
	env.streamRunner(func() { env.Runner.Stop(svc) })
	return Outcome{OK: true, Unfollow: true}
}

func cmdRestart(args []string, env *Env) Outcome {
	svc, md, ok := resolveTarget(args, env.Mode)
	if !ok {
		return invalidUsage(env, "/restart [prod|dev|lite] [service]")
	}
	env.streamRunner(func() { _ = env.Runner.Restart(svc, md) })
	return Outcome{OK: true, Follow: loggable(svc)}
}

func cmdDestroy(args []string, env *Env) Outcome {
	svc, ok := serviceArg(args)
	if !ok {
		return invalidUsage(env, "/destroy [service]")
	}
	env.streamRunner(func() { env.Runner.Destroy(svc) })
	return Outcome{OK: true, Unfollow: true}
}

// loggable maps a start target to the services whose logs are worth tailing
// (only core and service write log files; db/cache-db are docker compose).
func loggable(svc string) []string {
	switch svc {
	case runner.Core, runner.Service:
		return []string{svc}
	default: // "all"
		return []string{runner.Core, runner.Service}
	}
}

func cmdStatusLines(_ []string, env *Env) Outcome {
	st := env.Runner.Status()
	lang := handlerLang(env)
	head := fmt.Sprintf("%-16s %-9s %-7s %-7s %-10s",
		nlp.T("col.service", lang), nlp.T("col.process", lang),
		nlp.T("col.port", lang), nlp.T("col.health", lang), nlp.T("col.rss", lang))
	lines := []string{
		env.st.dim.Render(head),
		env.st.dim.Render(strings.Repeat("─", 56)),
	}
	for _, svc := range runner.All {
		lv := st[svc]
		rss := "-"
		if lv.RSSKB > 0 {
			rss = fmt.Sprintf("%.1f MB", float64(lv.RSSKB)/1024.0)
		}
		lines = append(lines, fmt.Sprintf("%s %s %s %s %s",
			padCell(localizedService(svc, lang), 16),
			upDownCell(env.st, lv.Process, 7),
			upDownCell(env.st, lv.Port, 7),
			healthCell(env.st, lv.Health, svc, 7),
			padCell(rss, 10),
		))
	}
	return Outcome{OK: true, Lines: lines}
}

// padCell pads plain text to width BEFORE any ANSI wrapping — fmt width
// counts escape bytes, so styling must come after padding.
func padCell(s string, width int) string {
	if len(s) >= width {
		return s
	}
	return s + strings.Repeat(" ", width-len(s))
}

func upDownCell(st styles, ok bool, width int) string {
	if ok {
		return st.ok.Render(padCell("UP", width))
	}
	return st.fail.Render(padCell("DOWN", width))
}

func healthCell(st styles, health bool, svc string, width int) string {
	if svc != runner.Core && svc != runner.Service {
		return st.dim.Render(padCell("-", width))
	}
	if health {
		return st.ok.Render(padCell("UP", width))
	}
	return st.fail.Render(padCell("DOWN", width))
}

func cmdHealthLines(_ []string, env *Env) Outcome {
	core := process.HealthOK(env.Runner.EngineURL()+"/healthz", 3*time.Second)
	service := process.HealthOK(env.Runner.APIURL()+"/healthz", 3*time.Second)
	lang := handlerLang(env)
	lines := []string{
		nlp.Tf("health.line", lang, localizedService(runner.Core, lang), upDownCell(env.st, core, 0), env.Runner.EngineURL()),
		nlp.Tf("health.line", lang, localizedService(runner.Service, lang), upDownCell(env.st, service, 0), env.Runner.APIURL()),
	}
	return Outcome{OK: core, Lines: lines}
}

func cmdDoctorLines(_ []string, env *Env) Outcome {
	checks := doctor.Run(env.Cfg, env.Runner, env.Mode)
	lines := make([]string, 0, len(checks))
	ok := true
	for _, c := range checks {
		mark := env.st.ok.Render("✔")
		if !c.OK {
			mark = env.st.fail.Render("✘")
			ok = false
		}
		lines = append(lines, fmt.Sprintf("%s %-16s %s", mark, c.Name, c.Detail))
	}
	return Outcome{OK: ok, Lines: lines}
}

// cmdLogsLines prints the tail of a service log, or with "-f" switches to
// Supervisor-style live follow (tail first, then stream new lines until
// "/logs off" or Ctrl+C).
func cmdLogsLines(args []string, env *Env) Outcome {
	lang := handlerLang(env)
	follow := false
	if len(args) > 0 && args[0] == "-f" {
		follow = true
		args = args[1:]
	}
	if len(args) == 1 && args[0] == "off" {
		return Outcome{OK: true, Unfollow: true,
			Lines: []string{env.st.dim.Render(nlp.T("log.detached", lang))}}
	}
	if len(args) != 1 {
		return invalidUsage(env, "/logs [-f] <core|service|off>")
	}
	key, ok := runner.Normalize(args[0])
	if !ok || (key != runner.Core && key != runner.Service) {
		return invalidUsage(env, "/logs [-f] <core|service|off>")
	}
	data, err := os.ReadFile(env.Runner.Proc().LogFile(key))
	if err != nil {
		if follow {
			// No log yet (service not started) — still attach: the file may
			// appear when the service boots.
			return Outcome{OK: true, Follow: []string{key},
				Lines: []string{env.st.dim.Render(
					nlp.Tf("log.waiting", lang, localizedService(key, lang)))}}
		}
		return Outcome{OK: false, Lines: []string{
			env.st.fail.Render(nlp.Tf("log.none", lang, localizedService(key, lang), err))}}
	}
	all := strings.Split(strings.TrimRight(string(data), "\n"), "\n")
	if len(all) > 50 {
		all = all[len(all)-50:]
	}
	lines := make([]string, 0, len(all))
	for _, ln := range all {
		lines = append(lines, env.st.colorizeServiceLine(key, ln))
	}
	if len(lines) == 0 {
		lines = append(lines, env.st.dim.Render(nlp.T("log.empty", lang)))
	}
	if follow {
		// The TUI attaches the tail and prints its own "following" banner
		// when it processes this outcome — no duplicate footer here.
		return Outcome{OK: true, Follow: []string{key}, Lines: lines}
	}
	return Outcome{OK: true, Lines: lines}
}

func cmdAppLines(args []string, env *Env) Outcome {
	mgr, err := modulemgr.New(env.Cfg.AppsDir)
	if err != nil {
		return Outcome{OK: false, Lines: []string{env.st.fail.Render(err.Error())}}
	}
	if len(args) == 0 || args[0] == "list" {
		apps, err := mgr.List()
		if err != nil {
			return Outcome{OK: false, Lines: []string{env.st.fail.Render(err.Error())}}
		}
		if len(apps) == 0 {
			return Outcome{OK: true, Lines: []string{
				env.st.dim.Render(nlp.Tf("app.none", handlerLang(env), env.Cfg.AppsDir))}}
		}
		lines := make([]string, 0, len(apps))
		for _, a := range apps {
			state := env.st.ok.Render(nlp.T("app.enabled", handlerLang(env)))
			if !a.Enabled {
				state = env.st.dim.Render(nlp.T("app.disabled", handlerLang(env)))
			}
			lines = append(lines, fmt.Sprintf("%-24s %-10s %s", a.Name, a.Version, state))
		}
		return Outcome{OK: true, Lines: lines}
	}
	if len(args) < 2 {
		return invalidUsage(env, "/app <list|enable|disable> [name]")
	}
	var runErr error
	switch args[0] {
	case "enable":
		runErr = mgr.Enable(args[1])
	case "disable":
		runErr = mgr.Disable(args[1])
	default:
		return invalidUsage(env, "/app <list|enable|disable> [name]")
	}
	if runErr != nil {
		return Outcome{OK: false, Lines: []string{env.st.fail.Render(runErr.Error())}}
	}
	return Outcome{OK: true, Lines: []string{
		env.st.ok.Render(fmt.Sprintf("[OK] %s %s", args[0], args[1]))}}
}

// cmdDBInstall executes a confirmed /db install flow. Credentials arrive via
// env.DBCreds (collected by the model prompts) so the password never enters
// argv or the session journal.
func cmdDBInstall(args []string, env *Env) Outcome {
	provider := ""
	if len(args) > 1 {
		provider = args[1]
	}
	if provider == "" {
		return invalidUsage(env, "/db install [docker|podman|package|panel|apple|manual]")
	}
	lang := handlerLang(env)
	st := env.st
	cfg := env.DBCreds
	if cfg.IsZero() {
		cfg = runner.DefaultDBConfig()
	}
	platform := runner.DetectPlatform()
	envPath := ".env"
	if env.Cfg != nil {
		envPath = env.Cfg.ProjectRoot + "/.env"
	}
	var runErr error
	env.streamRunner(func() {
		fail := func(err error) {
			fmt.Printf("[FAIL] %s\n", nlp.Tf("deps.failed", lang, err))
			runErr = err
		}
		finish := func() {
			if err := runner.WriteDBEnv(envPath, cfg); err != nil {
				fail(err)
				return
			}
			if err := env.Runner.ProbeDB(cfg); err != nil {
				fail(err)
				return
			}
			fmt.Printf("[OK] %s\n", nlp.Tf("db.done", lang, cfg.Host, cfg.Port, cfg.Name, cfg.User))
		}
		switch provider {
		case runner.DBProviderDocker, runner.DBProviderPodman:
			fmt.Printf("[DEV] %s ...\n", nlp.Tf("deps.installing", lang, provider))
			if err := env.Runner.StartDBContainers(provider, cfg); err != nil {
				fail(err)
				return
			}
			fmt.Printf("[OK] %s\n", nlp.Tf("deps.installed", lang, provider))
			finish()
		case runner.DBProviderPackage:
			if runner.PackageInstalledNow() {
				fmt.Printf("%s\n", st.dim.Render(nlp.T("db.sql_hint", lang)))
				fmt.Printf("%s\n", runner.CreateUserSQL(cfg))
				finish()
			} else {
				manager := platform.Manager
				if manager == "" {
					manager = "apt"
				}
				plan := runner.PackagePlanFor(manager, runner.ValkeyPackageFor(manager))
				fmt.Printf("%s\n", st.dim.Render(nlp.T("db.package.guided", lang)))
				for _, argv := range append(append(plan.Install, plan.Init...), plan.Start...) {
					fmt.Printf("  sudo %s\n", strings.Join(argv, " "))
				}
			}
		case runner.DBProviderPanel:
			det := runner.DetectEnvironment()
			switch {
			case det.Panel == "":
				fmt.Printf("%s\n", st.dim.Render(nlp.T("db.panel.notfound", lang)))
			case !det.PanelDB:
				fmt.Printf("%s\n", st.dim.Render(nlp.Tf("db.panel.missing", lang, det.Panel)))
			default:
				finish()
			}
		case runner.DBProviderApple:
			fmt.Printf("%s\n", st.dim.Render(nlp.T("db.apple.guided", lang)))
		case runner.DBProviderManual:
			if platform.GOOS == "windows" {
				fmt.Printf("%s\n", st.dim.Render(nlp.T("db.windows.guided", lang)))
			} else if runner.PackageInstalledNow() {
				finish()
			} else {
				fmt.Printf("%s\n", st.dim.Render(nlp.T("db.manual.guided", lang)))
			}
		default:
			fail(fmt.Errorf("unknown provider %q", provider))
		}
	})
	_ = st
	return Outcome{OK: runErr == nil}
}

// cmdDBStart ensures the requested database services are running through
// the discovery layer (reuse/start ours, create via compose when absent).
func cmdDBStart(args []string, env *Env) Outcome {
	targets, ok := runner.ParseDBTargets(args[1:])
	if !ok {
		return invalidUsage(env, "/db start [all|db|cache-db]")
	}
	lang := handlerLang(env)
	var runErr error
	env.streamRunner(func() {
		for _, key := range targets {
			if err := env.Runner.StartDBService(key, env.Mode); err != nil {
				fmt.Printf("[FAIL] %s\n", nlp.Tf("deps.failed", lang, err))
				runErr = err
				return
			}
		}
	})
	return Outcome{OK: runErr == nil}
}

// cmdDBStop stops our database containers through the discovery layer.
// Foreign instances are reported and left untouched.
func cmdDBStop(args []string, env *Env) Outcome {
	targets, ok := runner.ParseDBTargets(args[1:])
	if !ok {
		return invalidUsage(env, "/db stop [all|db|cache-db]")
	}
	var runErr error
	env.streamRunner(func() {
		for _, key := range targets {
			if err := env.Runner.StopDBService(key); err != nil {
				runErr = err
				return
			}
		}
	})
	return Outcome{OK: runErr == nil}
}

// cmdSetenv shows or sets DB_RUNTIME (docker|podman|package|auto; default auto).
func cmdSetenv(args []string, env *Env) Outcome {
	lang := handlerLang(env)
	current := env.Runner.RuntimePreference()
	if len(args) < 2 {
		return Outcome{OK: true, Lines: []string{
			env.st.dim.Render(nlp.Tf("db.runtime_current", lang, current))}}
	}
	value, ok := runner.NormalizeDBRuntime(args[1])
	if !ok || len(args) > 2 {
		return invalidUsage(env, "/db setenv [docker|podman|package|auto]")
	}
	envPath := ".env"
	if env.Cfg != nil {
		envPath = env.Cfg.ProjectRoot + "/.env"
	}
	if err := runner.SetEnvValue(envPath, "DB_RUNTIME", value); err != nil {
		return Outcome{OK: false, Lines: []string{env.st.fail.Render(err.Error())}}
	}
	if env.Cfg != nil {
		if env.Cfg.Env == nil {
			env.Cfg.Env = map[string]string{}
		}
		env.Cfg.Env["DB_RUNTIME"] = value
	}
	return Outcome{OK: true, Lines: []string{
		env.st.ok.Render(nlp.Tf("db.runtime_set", lang, value))}}
}

func cmdDBLines(args []string, env *Env) Outcome {
	if len(args) > 0 {
		switch args[0] {
		case "install":
			return cmdDBInstall(args, env)
		case "start":
			return cmdDBStart(args, env)
		case "stop":
			return cmdDBStop(args, env)
		case "setenv":
			return cmdSetenv(args, env)
		}
	}
	st := env.st
	lang := handlerLang(env)
	lines := []string{
		fmt.Sprintf("%-10s %s", localizedService(runner.Core, lang), env.Runner.EngineURL()),
		fmt.Sprintf("mode      : %s", env.Mode),
		nlp.Tf("db.runtime_line", lang, env.Runner.RuntimePreference()),
	}
	for _, key := range []string{runner.DB, runner.CacheDB} {
		if pid := env.Runner.DBPID(key); pid > 0 {
			lines = append(lines, nlp.Tf("db.pid_line", lang, localizedService(key, lang), pid))
		}
	}
	switch env.Mode {
	case mode.Lite:
		path := env.Cfg.LiteDBPath()
		note := ""
		if _, err := os.Stat(path); err != nil {
			note = st.dim.Render(nlp.T("db.not_created", lang))
		}
		lines = append(lines,
			fmt.Sprintf("lite path : %s%s", path, note),
			st.dim.Render("cache     : "+nlp.T("db.cache", lang)),
		)
	default:
		valkeyAddr := env.Cfg.Env["VALKEY_ADDR"]
		if valkeyAddr == "" {
			valkeyAddr = env.Cfg.Env["REDIS_ADDR"] // deprecated alias
		}
		lines = append(lines,
			fmt.Sprintf("postgres  : %s:%s/%s", env.Cfg.Env["DB_HOST"], env.Cfg.Env["DB_PORT"], env.Cfg.Env["DB_NAME"]),
			fmt.Sprintf("valkey    : %s", valkeyAddr),
		)
	}
	acc, err := engineapi.FetchDeveloperAccount(env.Runner.EngineURL(), 3*time.Second)
	switch {
	case err != nil:
		lines = append(lines, st.dim.Render(
			nlp.Tf("db.unreachable", lang, localizedService(runner.Core, lang))))
	case !acc.Exists:
		lines = append(lines, st.dim.Render(nlp.T("db.none", lang)))
	default:
		lines = append(lines,
			fmt.Sprintf("account   : %s <%s>", acc.Username, acc.Email),
			fmt.Sprintf("group     : %s (%s)", acc.Group, acc.GroupID),
		)
		if env.Mode == mode.Lite {
			lines = append(lines, fmt.Sprintf("password  : %s (fixed dev credential)", runner.LiteDeveloperPassword))
		}
	}
	return Outcome{OK: true, Lines: lines}
}

func cmdMode(args []string, env *Env) Outcome {
	lang := handlerLang(env)
	if len(args) == 0 {
		return Outcome{OK: true, Lines: []string{
			nlp.Tf("mode.current", lang, env.Mode)}}
	}
	m, ok := mode.Alias(args[0])
	if !ok {
		return invalidUsage(env, "/mode [prod|dev|lite]")
	}
	env.Mode = m
	return Outcome{OK: true, Lines: []string{
		env.st.ok.Render(nlp.Tf("mode.changed", lang, m))}}
}

// cmdLang shows or locks the reply language. Auto detects per input; an
// explicit language overrides detection for the whole session.
func cmdLang(args []string, env *Env) Outcome {
	if len(args) == 0 {
		lang := env.Lang
		if lang == "" {
			lang = nlp.Auto
		}
		shown := string(lang)
		if lang == nlp.Auto {
			shown = nlp.Tf("lang.show", nlp.En, shown)
		} else {
			shown = nlp.Tf("lang.show", lang, shown)
		}
		return Outcome{OK: true, Lines: []string{env.st.dim.Render(shown)}}
	}
	lang, ok := nlp.ParseLang(args[0])
	if !ok || len(args) > 1 || lang == "" {
		return invalidUsage(env, nlp.T("lang.help", nlp.En))
	}
	env.Lang = lang
	return Outcome{OK: true, Lines: []string{
		env.st.ok.Render(nlp.Tf("lang.set", lang, lang.String()))}}
}

// cmdDeps installs (or verifies) Go and .NET dependencies sequentially,
// failing fast like /dev build. Phase lines are localized; the underlying
// download/restore output streams through LiveRunner as usual.
func cmdDeps(args []string, env *Env) Outcome {
	action, target, ok := runner.ParseDepsArgs(args)
	if !ok {
		return invalidUsage(env, "/deps [install|verify] [go|dotnet|all]")
	}
	lang := handlerLang(env)
	steps := depsSteps(env.Runner, action, target)
	var runErr error
	env.streamRunner(func() {
		for _, step := range steps {
			fmt.Printf("[DEV] %s ...\n", nlp.Tf(depsVerbKey(action, "ing"), lang, step.name))
			if err := step.run(); err != nil {
				fmt.Printf("[FAIL] %s\n", nlp.Tf("deps.failed", lang, err))
				runErr = err
				return // fail-fast, mirroring /dev build
			}
			fmt.Printf("[OK] %s\n", nlp.Tf(depsVerbKey(action, "ed"), lang, step.name))
		}
	})
	return Outcome{OK: runErr == nil}
}

type depsStep struct {
	name string
	run  func() error
}

func depsVerbKey(action, suffix string) string {
	if action == "verify" {
		return "deps.verif" + suffix
	}
	return "deps.install" + suffix
}

// depsSteps expands a target into ordered steps: Go first, then .NET.
func depsSteps(r *runner.Runner, action, target string) []depsStep {
	goRun, dotnetRun := r.InstallGoDependencies, r.InstallDotNetDependencies
	if action == "verify" {
		goRun, dotnetRun = r.VerifyGoDependencies, r.VerifyDotNetDependencies
	}
	switch target {
	case runner.DepsGo:
		return []depsStep{{"Go", goRun}}
	case runner.DepsDotNet:
		return []depsStep{{".NET", dotnetRun}}
	default:
		return []depsStep{{"Go", goRun}, {".NET", dotnetRun}}
	}
}

// localizedService returns the full service name in the requested language.
// Unknown keys fall back to the canonical English display name.
func localizedService(key string, lang nlp.Lang) string {
	if v := nlp.T("service."+key, lang); v != "service."+key {
		return v
	}
	return runner.DisplayName(key)
}

func cmdRecent(args []string, env *Env) Outcome {
	st := env.st
	lang := handlerLang(env)
	if len(args) == 0 {
		all := recentSessions(env.Cfg.VerseDir)
		if len(all) == 0 {
			return Outcome{OK: true, Lines: []string{
				st.dim.Render(nlp.T("recent.none", lang))}}
		}
		if len(all) > 12 {
			all = all[:12]
		}
		lines := []string{
			st.dim.Render(fmt.Sprintf("%-10s %-20s %-11s %-6s %s",
				"SESSION", "STARTED", "MODE", "CMDS", "LAST")),
			st.dim.Render(strings.Repeat("─", 64)),
		}
		for _, m := range all {
			last := m.LastCommand
			if len(last) > 28 {
				last = last[:27] + "…"
			}
			lines = append(lines, fmt.Sprintf("%s %-20s %-11s %-6d %s",
				st.sessionID.Render(m.ID),
				m.StartedAt.Format("2006-01-02 15:04:05"),
				m.Mode, m.Commands, last))
		}
		return Outcome{OK: true, Lines: lines}
	}

	meta, ok := findSession(env.Cfg.VerseDir, args[0])
	if !ok {
		return Outcome{OK: false, Lines: []string{
			st.fail.Render(nlp.Tf("recent.not_found", lang, args[0]))}}
	}
	events := sessionEvents(meta.Path)
	lines := []string{
		st.periwinkle.Render(nlp.Tf("recent.session", lang,
			meta.ID, meta.StartedAt.Format("2006-10-02 15:04:05"), meta.Mode, meta.Commands)),
	}
	for _, ev := range events {
		switch ev.Type {
		case "command":
			ts := ""
			if t, err := time.Parse(time.RFC3339, ev.TS); err == nil {
				ts = t.Format("15:04:05")
			}
			lines = append(lines, fmt.Sprintf("%s %s",
				st.timestamp.Render(ts), st.accentText.Render(ev.Raw)))
			if ev.NLRaw != "" {
				lines = append(lines, st.dim.Render(
					fmt.Sprintf("    ↳ %s (%s)", ev.NLRaw, ev.Lang)))
			}
		case "result":
			mark := st.ok.Render("✔")
			if ev.OK != nil && !*ev.OK {
				mark = st.fail.Render("✘")
			}
			lines = append(lines, fmt.Sprintf("  %s %.1fs", mark,
				float64(ev.DurationMS)/1000.0))
		case "session_end":
			lines = append(lines, st.dim.Render(
				fmt.Sprintf("— ended · %d commands —", ev.Commands)))
		}
	}
	return Outcome{OK: true, Lines: lines}
}

func cmdHelp(_ []string, env *Env) Outcome {
	st := env.st
	lang := env.Lang
	if lang == "" || lang == nlp.Auto {
		lang = nlp.En
	}
	lines := []string{
		st.header.Render(nlp.T("help.title", lang)),
		"",
	}
	for _, c := range registry {
		desc := nlp.T("desc."+c.Name, lang)
		if desc == "desc."+c.Name {
			desc = c.Desc // fallback for a command added without a catalog key
		}
		lines = append(lines, fmt.Sprintf("  %s  %s",
			st.accentText.Render(fmt.Sprintf("%-34s", c.Usage)), st.dim.Render(desc)))
	}
	lines = append(lines,
		"",
		st.dim.Render(nlp.T("help.hint", lang)),
		st.dim.Render(nlp.T("help.scripts", lang)),
	)
	return Outcome{OK: true, Lines: lines}
}

func cmdExit(_ []string, _ *Env) Outcome { return Outcome{OK: true} }

// splitCommand parses "/verb arg arg" into verb + args.
func splitCommand(line string) (string, []string) {
	fields := strings.Fields(line)
	if len(fields) == 0 {
		return "", nil
	}
	verb := strings.TrimPrefix(fields[0], "/")
	return verb, fields[1:]
}
