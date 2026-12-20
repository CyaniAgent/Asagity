package termity

import (
	"bytes"
	"fmt"
	"io"
	"os"
	"sort"
	"strings"
	"time"

	"charm.land/bubbles/v2/spinner"
	"charm.land/bubbles/v2/textinput"
	tea "charm.land/bubbletea/v2"
	"github.com/CyaniAgent/Asagity/core/src/Verse.Cli/internal/config"
	"github.com/CyaniAgent/Asagity/core/src/Verse.Cli/internal/mode"
	"github.com/CyaniAgent/Asagity/core/src/Verse.Cli/internal/runner"
	"github.com/CyaniAgent/Asagity/core/src/Verse.Cli/internal/termity/nlp"
)

// maxTranscript bounds the rendered history (older lines drop off-screen but
// stay in the session journal).
const maxTranscript = 500

// resultMsg carries an async command outcome back into the render loop.
type resultMsg struct {
	raw     string
	outcome Outcome
	took    time.Duration
}

// commandMeta carries natural-language provenance through dispatch and the
// confirmation flow into the session journal.
type commandMeta struct {
	NLRaw string
	Lang  nlp.Lang
}

// liveMsg is one streamed line: runner progress during a command, or a
// service log line from an attached follow tail.
type liveMsg struct {
	svc  string // "" for runner progress, service name for log tails
	line string // RAW (uncolored) line — styling happens on the render side
}

// model is the REPL state.
type model struct {
	env *Env
	st  styles

	input     textinput.Model
	spin      spinner.Model
	spinnerOn bool

	transcript []string
	history    []string // input history of THIS session only
	histIdx    int      // -1 = not navigating

	confirm     *command // pending destructive command awaiting y/N
	confirmArgs []string
	confirmMeta commandMeta
	dbFlow      *dbFlowState // pending /db install selection + credential prompts
	lastLang    nlp.Lang     // language of the most recent input (for UI lines)

	running      bool
	runningLabel string // "/verb" shown next to the spinner
	interrupt    bool   // Ctrl+C pressed while a command runs

	// Live log follow (Supervisor-style): attached service tails. Each
	// entry owns a stop channel; closing it ends that tail goroutine.
	following map[string]chan struct{}

	session *Session
	send    func(tea.Msg) // inject a message into the program from any goroutine

	width, height int
	quitting      bool
}

// Run launches the Termity Base CLI. Returns after /exit or Ctrl+C/D.
func Run(cfg *config.Config, r *runner.Runner, md mode.Mode) error {
	st := newStyles()
	lang, ok := nlp.ParseLang(os.Getenv("TERMITY_LANG"))
	if !ok {
		lang = nlp.Auto
	}

	sess, err := beginSession(cfg.VerseDir, time.Now(), md.String(), cfg.EnginePort, cfg.APIPort)
	if err != nil {
		return fmt.Errorf("session journal: %w", err)
	}

	ti := textinput.New()
	ti.Placeholder = "/help"
	ti.Prompt = ""
	ti.ShowSuggestions = true
	ti.SetSuggestions(slashedSuggestions())
	// Focus is a pointer method: it must run on the struct BEFORE the program
	// takes its first copy. Calling it inside Init() (value receiver) would
	// only set focus on a stack copy, and textinput drops every key while
	// unfocused.
	ti.Focus()

	sp := spinner.New(spinner.WithSpinner(spinner.Dot))
	sp.Style = st.accentText

	// The program is captured by reference so the model copy living INSIDE
	// bubbletea can still inject messages from handler/tail goroutines —
	// its own program field is nil (the struct was copied before assignment).
	var prog *tea.Program
	send := func(msg tea.Msg) {
		if prog != nil {
			prog.Send(msg)
		}
	}

	m := &model{
		env:       &Env{Cfg: cfg, Runner: r, Mode: md, Lang: lang, st: st},
		st:        st,
		input:     ti,
		spin:      sp,
		histIdx:   -1,
		session:   sess,
		following: map[string]chan struct{}{},
		send:      send,
		width:     80,
		height:    24,
	}
	m.env.LiveRunner = func(line string) { send(liveMsg{line: line}) }
	m.env.LiveLog = func(svc, line string) { send(liveMsg{svc: svc, line: line}) }

	// Lock the TUI renderer onto the real stdout BEFORE any command swaps
	// os.Stdout for output capture (capture() must not swallow TUI frames).
	prog = tea.NewProgram(*m, tea.WithOutput(os.Stdout))

	m.println(m.banner())
	m.println(st.dim.Render(nlp.Tf("hint.type_help", m.uiLang(), st.sessionID.Render(sess.ID))))

	if _, err := prog.Run(); err != nil {
		m.stopAllFollow()
		sess.Close()
		return err
	}
	m.stopAllFollow()
	sess.Close()
	// Epilogue on the real terminal, outside the alt-screen-free renderer.
	fmt.Printf("\n%s\n", m.st.dim.Render(
		nlp.Tf("bye", m.uiLang(), m.st.sessionID.Render(sess.ID), sess.Commands())))
	return nil
}

func slashedSuggestions() []string {
	out := make([]string, 0, len(registry))
	for _, c := range registry {
		out = append(out, "/"+c.Name)
	}
	return out
}

// startFollow attaches a Supervisor-style live tail of a service's log file.
// Idempotent: an already-tailed service is left alone. The tail goroutine
// polls (no fsnotify dependency), tolerates the file not existing yet, and
// resets on truncation/rotation.
func (m *model) startFollow(svc string) {
	if m.following == nil {
		m.following = map[string]chan struct{}{}
	}
	if _, live := m.following[svc]; live {
		return
	}
	stop := make(chan struct{})
	m.following[svc] = stop
	path := m.env.Runner.Proc().LogFile(svc)
	send := m.send
	st := m.st
	m.println(st.dim.Render(nlp.Tf("follow.start", m.uiLang(), localizedService(svc, m.uiLang()))))
	go tailFile(path, svc, stop, func(line string) {
		send(liveMsg{svc: svc, line: line}) // styled on the render side
	})
}

// stopFollow detaches one service tail.
func (m *model) stopFollow(svc string) {
	if stop, ok := m.following[svc]; ok {
		close(stop)
		delete(m.following, svc)
		m.println(m.st.dim.Render(nlp.Tf("follow.done", m.uiLang(), localizedService(svc, m.uiLang()))))
	}
}

// stopAllFollow detaches every tail (called on exit paths).
func (m *model) stopAllFollow() {
	for svc, stop := range m.following {
		close(stop)
		delete(m.following, svc)
	}
}

// followingList returns the attached services in stable order for the
// status row.
func (m *model) followingList() []string {
	if len(m.following) == 0 {
		return nil
	}
	out := make([]string, 0, len(m.following))
	for svc := range m.following {
		out = append(out, svc)
	}
	sort.Strings(out)
	return out
}

// tailFile streams newly appended lines of path to emit, starting at the
// current end of file. Polls every 300ms; exits when stop closes. Rotation
// is detected via inode identity (os.SameFile) — size comparison alone
// misses the case where the new file is LARGER than the old offset — and
// in-place truncation via the size shrinking below the offset.
func tailFile(path, svc string, stop <-chan struct{}, emit func(string)) {
	var offset int64
	var identity os.FileInfo // inode of the file currently being tailed
	if fi, err := os.Stat(path); err == nil {
		identity = fi
		offset = fi.Size() // follow new output only; use /logs for history
	}
	tick := time.NewTicker(300 * time.Millisecond)
	defer tick.Stop()
	var partial []byte // remainder of a line split across reads
	for {
		select {
		case <-stop:
			return
		case <-tick.C:
		}
		fi, err := os.Stat(path)
		if err != nil {
			continue // not created yet — keep waiting
		}
		rotated := identity != nil && !os.SameFile(identity, fi)
		if rotated || fi.Size() < offset {
			offset, partial = 0, nil // rotated (new inode) or truncated
		}
		identity = fi
		if fi.Size() == offset {
			continue
		}
		f, err := os.Open(path)
		if err != nil {
			continue
		}
		if _, err := f.Seek(offset, io.SeekStart); err == nil {
			chunk := make([]byte, fi.Size()-offset)
			if n, _ := f.Read(chunk); n > 0 {
				offset += int64(n)
				partial = append(partial, chunk[:n]...)
				for {
					i := bytes.IndexByte(partial, '\n')
					if i < 0 {
						break
					}
					line := strings.TrimRight(string(partial[:i]), "\r")
					partial = partial[i+1:]
					if line != "" {
						emit(line)
					}
				}
			}
		}
		_ = f.Close()
	}
}

// banner is the startup header.
func (m model) banner() string {
	head := fmt.Sprintf("Termity Base CLI · asagity verse tool · mode=%s · lang=%s · %s :%s · %s :%s",
		m.env.Mode, m.env.Lang,
		runner.DisplayName(runner.Core), m.env.Cfg.EnginePort,
		runner.DisplayName(runner.Service), m.env.Cfg.APIPort)
	return m.st.header.Render(head)
}

// println appends rendered lines to the transcript (bounded).
func (m *model) println(lines ...string) {
	m.transcript = append(m.transcript, lines...)
	if len(m.transcript) > maxTranscript {
		m.transcript = m.transcript[len(m.transcript)-maxTranscript:]
	}
}

// Init starts the cursor blink (focus was already set on the input at
// construction time — see Run).
func (m model) Init() tea.Cmd {
	return textinput.Blink
}

// Update is the message pump.
func (m model) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		m.width, m.height = msg.Width, msg.Height
		return m, nil

	case resultMsg:
		m.running = false
		m.runningLabel = ""
		m.spinnerOn = false
		m.interrupt = false
		m.session.LogResult(msg.raw, msg.outcome.OK, msg.took)
		if len(msg.outcome.Lines) > 0 {
			m.println(msg.outcome.Lines...)
		}
		// Supervisor-style: a successful /start (or /logs -f) attaches live
		// log tails; /stop /destroy detach them.
		if msg.outcome.OK {
			for _, svc := range msg.outcome.Follow {
				m.startFollow(svc)
			}
			if msg.outcome.Unfollow {
				m.stopAllFollow()
			}
		}
		m.println("")
		return m, textinput.Blink

	case liveMsg:
		if msg.svc != "" {
			m.println(m.st.colorizeServiceLine(msg.svc, msg.line))
		} else {
			m.println(m.st.colorizeRunnerLine(msg.line))
		}
		return m, nil

	case spinner.TickMsg:
		if !m.spinnerOn {
			return m, nil
		}
		var cmd tea.Cmd
		m.spin, cmd = m.spin.Update(msg)
		return m, cmd

	case tea.KeyPressMsg:
		return m.handleKey(msg)
	}
	return m, nil
}

// handleKey routes keyboard input between REPL states.
func (m model) handleKey(msg tea.KeyPressMsg) (tea.Model, tea.Cmd) {
	// Global: Ctrl+D quits when idle; Ctrl+C interrupts running work first.
	if msg.String() == "ctrl+d" && !m.running {
		m.quitting = true
		return m, tea.Quit
	}
	if msg.String() == "ctrl+c" {
		if m.running && !m.interrupt {
			m.interrupt = true
			m.println(m.st.warn.Render(
				"⚠ command still running — its result will be discarded; Ctrl+C again to force quit"))
			return m, nil
		}
		// Idle with live log tails: first Ctrl+C detaches them (Supervisor
		// style), second one quits.
		if !m.running && len(m.following) > 0 {
			svcs := m.followingList()
			m.stopAllFollow()
			m.println(m.st.dim.Render(nlp.Tf("follow.all", m.uiLang(), strings.Join(svcs, ", "))))
			return m, nil
		}
		m.quitting = true
		return m, tea.Quit
	}

	if m.running {
		return m, nil // swallow input while a command runs
	}

	if m.dbFlow != nil {
		return m.handleDBFlow(msg)
	}

	if m.confirm != nil {
		return m.handleConfirm(msg)
	}

	switch msg.String() {
	case "enter":
		return m.submit()
	case "up":
		return m.historyMove(-1)
	case "down":
		return m.historyMove(1)
	case "tab":
		return m.complete(), nil
	}

	var cmd tea.Cmd
	m.input, cmd = m.input.Update(msg)
	return m, cmd
}

// handleConfirm evaluates the y/N answer for a destructive command.
func (m model) handleConfirm(msg tea.KeyPressMsg) (tea.Model, tea.Cmd) {
	switch msg.String() {
	case "enter":
		answer := strings.ToLower(strings.TrimSpace(m.input.Value()))
		m.input.Reset()
		m.input.ShowSuggestions = true
		pending, args, meta := m.confirm, m.confirmArgs, m.confirmMeta
		m.confirm, m.confirmArgs, m.confirmMeta = nil, nil, commandMeta{}
		if answer == "y" || answer == "yes" {
			return m.dispatch(pending, args, meta)
		}
		m.println(m.st.dim.Render(nlp.T("aborted", m.uiLang())))
		m.println("")
		return m, textinput.Blink
	case "esc":
		m.confirm, m.confirmArgs, m.confirmMeta = nil, nil, commandMeta{}
		m.input.Reset()
		m.input.ShowSuggestions = true
		m.println(m.st.dim.Render(nlp.T("aborted", m.uiLang())))
		return m, textinput.Blink
	}
	var cmd tea.Cmd
	m.input, cmd = m.input.Update(msg)
	return m, cmd
}

// submit parses the input line and dispatches or rejects it. A leading "/"
// keeps the original fast path; any other line goes through nlp.Resolve.
func (m model) submit() (tea.Model, tea.Cmd) {
	line := strings.TrimSpace(m.input.Value())
	if line == "" {
		return m, nil
	}
	m.input.Reset()
	m.histIdx = -1
	m.history = append(m.history, line)
	m.println(fmt.Sprintf("%s %s", m.st.timestamp.Render(nowClock()),
		m.st.accentText.Render(line)))
	m.lastLang = replyLang(m.env.Lang, line)

	var cmd *command
	var args []string
	var meta commandMeta

	if strings.HasPrefix(line, "/") {
		verb, a := splitCommand(line)
		if verb == "q" || verb == "quit" {
			verb = "exit"
		}
		if verb == "exit" {
			m.quitting = true
			return m, tea.Quit
		}
		cmd = lookup(verb)
		if cmd == nil {
			if s := suggest(verb); s != "" {
				m.println(m.st.warn.Render(nlp.Tf("err.unknown_suggest", m.uiLang(), verb, s)))
			} else {
				m.println(m.st.warn.Render(nlp.Tf("err.unknown", m.uiLang(), verb)))
			}
			m.println("")
			return m, textinput.Blink
		}
		args = a
	} else {
		res, err := nlp.Resolve(line, m.env.Lang)
		if err != nil {
			lang := replyLang(m.env.Lang, line)
			msg := err.Error()
			if re, ok := err.(*nlp.ResolveError); ok {
				lang = re.Lang
				msg = re.Message(lang)
			}
			m.println(m.st.warn.Render(msg))
			m.println("")
			return m, textinput.Blink
		}
		if res.Cmd == "exit" {
			m.quitting = true
			return m, tea.Quit
		}
		cmd = lookup(res.Cmd)
		if cmd == nil {
			m.println(m.st.warn.Render(nlp.T("err.no_intent", res.Lang)))
			m.println("")
			return m, textinput.Blink
		}
		args = res.Args
		m.lastLang = res.Lang
		meta = commandMeta{NLRaw: res.NLRaw, Lang: res.Lang}
		canonical := "/" + res.Cmd
		if len(args) > 0 {
			canonical += " " + strings.Join(args, " ")
		}
		m.println(m.st.dim.Render("  → " + nlp.Tf("echo.resolved", res.Lang, canonical, res.Matched)))
	}

	if cmd.Name == "db" && len(args) > 0 && args[0] == "install" {
		return m.startDBInstall(args[1:], meta)
	}

	if cmd.Confirm {
		m.confirm, m.confirmArgs, m.confirmMeta = cmd, args, meta
		m.input.Reset()
		// Hide command suggestions while answering y/N — otherwise the ghost
		// text of the first suggestion leaks into the confirm prompt.
		m.input.ShowSuggestions = false
		m.println(m.st.confirm.Render(
			nlp.Tf("confirm.destroy", replyLang(meta.Lang, line), serviceTarget(args, replyLang(meta.Lang, line)))))
		return m, textinput.Blink
	}
	return m.dispatch(cmd, args, meta)
}

// replyLang resolves Auto into the language of the current input.
func replyLang(preferred nlp.Lang, line string) nlp.Lang {
	if preferred == "" || preferred == nlp.Auto {
		return nlp.Detect(line)
	}
	return preferred
}

// uiLang is the language for TUI chrome that outlives a single command.
func (m model) uiLang() nlp.Lang {
	if m.env != nil && m.env.Lang != "" && m.env.Lang != nlp.Auto {
		return m.env.Lang
	}
	if m.lastLang != "" {
		return m.lastLang
	}
	return nlp.En
}

// dispatch runs the command handler on a goroutine and spins meanwhile.
// The handler swaps os.Stdout for capture; the renderer is pinned to the
// original stdout so TUI frames never leak into the pipe.
func (m model) dispatch(cmd *command, args []string, meta commandMeta) (tea.Model, tea.Cmd) {
	raw := "/" + cmd.Name
	if len(args) > 0 {
		raw += " " + strings.Join(args, " ")
	}
	if meta.NLRaw != "" {
		m.session.LogCommandWithMeta(raw, meta.NLRaw, meta.Lang.String())
	} else {
		m.session.LogCommand(raw)
	}
	m.running = true
	m.runningLabel = raw
	m.spinnerOn = true

	// Env must stay a pointer: /mode and /lang mutate session state in their
	// handlers. ActiveLang is refreshed for every command before the handler
	// runs; mutating commands therefore still persist their change.
	if meta.NLRaw != "" && meta.Lang != "" {
		m.env.ActiveLang = meta.Lang
	} else {
		m.env.ActiveLang = replyLang(m.env.Lang, raw)
	}
	env := m.env
	work := func() tea.Msg {
		start := time.Now()
		outcome := cmd.Run(args, env)
		return resultMsg{raw: raw, outcome: outcome, took: time.Since(start)}
	}
	return m, tea.Batch(m.spin.Tick, work)
}

// serviceTarget renders the confirmation target in the user's language.
func serviceTarget(args []string, lang nlp.Lang) string {
	if len(args) == 0 {
		return localizedService(runner.AllServices, lang)
	}
	if key, ok := runner.Normalize(args[0]); ok {
		return localizedService(key, lang)
	}
	return args[0]
}

// historyMove walks this session's input history (fresh on every CLI start).
func (m model) historyMove(delta int) (tea.Model, tea.Cmd) {
	if len(m.history) == 0 {
		return m, nil
	}
	idx := m.histIdx + delta
	switch {
	case idx < -1:
		return m, nil
	case idx >= len(m.history):
		return m, nil
	}
	m.histIdx = idx
	if idx == -1 {
		m.input.SetValue("")
	} else {
		m.input.SetValue(m.history[len(m.history)-1-idx])
	}
	return m, nil
}

// complete expands the input to the single matching suggestion.
func (m model) complete() tea.Model {
	val := m.input.Value()
	if val == "" || !strings.HasPrefix(val, "/") {
		return m
	}
	var match string
	count := 0
	for _, s := range commandNames() {
		name := "/" + s
		if strings.HasPrefix(name, val) {
			match = name
			count++
		}
	}
	if count == 1 {
		m.input.SetValue(match)
	}
	return m
}

// View renders: header, transcript (bottom-anchored), then confirm/input row.
func (m model) View() tea.View {
	if m.quitting {
		return tea.NewView("")
	}
	var b strings.Builder
	b.WriteString(m.banner())
	b.WriteString("\n\n")

	visible := m.height - 6
	if visible < 5 {
		visible = 5
	}
	lines := m.transcript
	if len(lines) > visible {
		lines = lines[len(lines)-visible:]
	}
	for _, ln := range lines {
		b.WriteString(ln)
		b.WriteString("\n")
	}

	b.WriteString(m.st.border.Render(strings.Repeat("─", max(8, m.width-1))))
	b.WriteString("\n")

	if m.dbFlow != nil {
		b.WriteString(m.st.prompt.Render("db ▸ "))
		b.WriteString(m.st.dim.Render(m.dbFlow.currentLabel(m.uiLang())))
		b.WriteString(m.input.View())
	} else if m.confirm != nil {
		b.WriteString(m.st.confirm.Render("confirm ▸ "))
		b.WriteString(m.input.View())
		b.WriteString(m.st.dim.Render(nlp.T("confirm.keys", m.uiLang())))
	} else if m.running {
		b.WriteString(m.spin.View() + " ")
		b.WriteString(m.st.dim.Render(m.runningLabel))
	} else {
		b.WriteString(m.st.prompt.Render("▸ "))
		b.WriteString(m.input.View())
	}
	if svcs := m.followingList(); len(svcs) > 0 {
		b.WriteString("\n")
		b.WriteString(m.st.dim.Render(nlp.Tf("live.status", m.uiLang(), strings.Join(svcs, " · "))))
	}
	return tea.NewView(b.String())
}

// ---- /db install interactive flow (select provider, then credentials) ----

type dbPrompt struct {
	key    string // host | port | dbname | user | password
	def    string
	masked bool
}

type dbFlowState struct {
	selecting bool
	options   []runner.ProviderOption
	prompts   []dbPrompt
	idx       int
	provider  string
	creds     runner.DBConfig
	meta      commandMeta
}

func (f *dbFlowState) currentLabel(lang nlp.Lang) string {
	if f == nil {
		return ""
	}
	if f.selecting {
		return nlp.T("db.install.title", lang)
	}
	if f.idx < len(f.prompts) {
		p := f.prompts[f.idx]
		return nlp.Tf("db.prompt."+p.key, lang, p.def)
	}
	return ""
}

func containerPrompts(cfg runner.DBConfig) []dbPrompt {
	return []dbPrompt{
		{key: "dbname", def: cfg.Name},
		{key: "user", def: cfg.User},
		{key: "password", masked: true},
	}
}

func connectPrompts(cfg runner.DBConfig) []dbPrompt {
	return []dbPrompt{
		{key: "host", def: cfg.Host},
		{key: "port", def: fmt.Sprint(cfg.Port)},
		{key: "dbname", def: cfg.Name},
		{key: "user", def: cfg.User},
		{key: "password", masked: true},
	}
}

// startDBInstall begins the guided database installation. With no provider
// argument it shows the (compatibility-filtered) selection menu; with one it
// goes straight to that provider's credential prompts or guided dispatch.
func (m model) startDBInstall(args []string, meta commandMeta) (tea.Model, tea.Cmd) {
	provider, ok := runner.ParseDBInstallArgs(args)
	if !ok {
		m.println(m.st.warn.Render(nlp.Tf("usage.line", m.uiLang(),
			"/db install [docker|podman|package|panel|apple|manual]")))
		m.println("")
		return m, textinput.Blink
	}
	det := runner.DetectEnvironment()
	if provider == "" {
		opts := runner.OptionsForPlatform(runner.DetectPlatform(), det)
		if len(opts) == 0 {
			m.println(m.st.warn.Render(nlp.T("db.manual.guided", m.uiLang())))
			m.println("")
			return m, textinput.Blink
		}
		m.dbFlow = &dbFlowState{selecting: true, options: opts, creds: runner.DefaultDBConfig(), meta: meta}
		m.input.Reset()
		m.input.ShowSuggestions = false
		m.input.EchoMode = textinput.EchoNormal
		m.println(m.st.dim.Render(nlp.T("db.install.title", m.uiLang())))
		for i, o := range opts {
			marker := ""
			if o.Default {
				marker = " ⬅"
			}
			m.println(fmt.Sprintf("  %d) %s%s", i+1, nlp.T("provider."+o.ID, m.uiLang()), marker))
		}
		return m, textinput.Blink
	}
	return m.beginDBProvider(provider, det, meta)
}

// beginDBProvider either opens the credential prompts for a provider or
// dispatches its guided (print-only) handler immediately.
func (m model) beginDBProvider(provider string, det runner.Detected, meta commandMeta) (tea.Model, tea.Cmd) {
	platform := runner.DetectPlatform()
	guided := func() (tea.Model, tea.Cmd) {
		m.env.DBCreds = runner.DefaultDBConfig()
		return m.dispatch(lookup("db"), []string{"install", provider}, meta)
	}
	prompted := func(prompts []dbPrompt) (tea.Model, tea.Cmd) {
		m.dbFlow = &dbFlowState{prompts: prompts, provider: provider, creds: runner.DefaultDBConfig(), meta: meta}
		m.input.Reset()
		m.input.ShowSuggestions = false
		m.applyDBEcho()
		return m, textinput.Blink
	}
	switch provider {
	case runner.DBProviderApple:
		return guided()
	case runner.DBProviderManual:
		if platform.GOOS == "windows" || !runner.PackageInstalledNow() {
			return guided()
		}
		return prompted(connectPrompts(runner.DefaultDBConfig()))
	case runner.DBProviderPackage:
		if det.PkgInstalled {
			return prompted(connectPrompts(runner.DefaultDBConfig()))
		}
		return guided()
	case runner.DBProviderPanel:
		return prompted(connectPrompts(runner.DefaultDBConfig()))
	default: // docker, podman
		return prompted(containerPrompts(runner.DefaultDBConfig()))
	}
}

func (m *model) applyDBEcho() {
	mode := textinput.EchoNormal
	if m.dbFlow != nil && !m.dbFlow.selecting && m.dbFlow.idx < len(m.dbFlow.prompts) &&
		m.dbFlow.prompts[m.dbFlow.idx].masked {
		mode = textinput.EchoPassword
	}
	m.input.EchoMode = mode
}

// handleDBFlow drives the /db install selection and credential prompts.
func (m model) handleDBFlow(msg tea.KeyPressMsg) (tea.Model, tea.Cmd) {
	switch msg.String() {
	case "esc":
		return m.dbFlowCancel()
	case "enter":
		return m.dbFlowSubmit(strings.TrimSpace(m.input.Value()))
	}
	var cmd tea.Cmd
	m.input, cmd = m.input.Update(msg)
	return m, cmd
}

func (m model) dbFlowCancel() (tea.Model, tea.Cmd) {
	m.dbFlow = nil
	m.input.Reset()
	m.input.ShowSuggestions = true
	m.input.EchoMode = textinput.EchoNormal
	m.println(m.st.dim.Render(nlp.T("aborted", m.uiLang())))
	return m, textinput.Blink
}

// dbFlowSubmit advances the flow with one submitted value. It is the single
// entry used by both keyboard handling and tests.
func (m model) dbFlowSubmit(value string) (tea.Model, tea.Cmd) {
	f := m.dbFlow
	if f == nil {
		return m, nil
	}
	m.input.Reset()
	lang := m.uiLang()

	if f.selecting {
		idx := -1
		for i, o := range f.options {
			if o.Default {
				idx = i
			}
		}
		if value != "" {
			n, err := parseChoice(value)
			if err != nil || n < 1 || n > len(f.options) {
				m.println(m.st.warn.Render(nlp.T("db.install.invalid", lang)))
				return m, textinput.Blink
			}
			idx = n - 1
		}
		provider := f.options[idx].ID
		meta := f.meta
		m.dbFlow = nil
		m.input.ShowSuggestions = true
		return m.beginDBProvider(provider, runner.DetectEnvironment(), meta)
	}

	if f.idx >= len(f.prompts) {
		return m, textinput.Blink
	}
	prompt := f.prompts[f.idx]
	assigned := value
	if assigned == "" {
		assigned = prompt.def
	}
	if prompt.masked && strings.TrimSpace(value) == "" {
		m.println(m.st.warn.Render(nlp.T("db.password_required", lang)))
		return m, textinput.Blink
	}
	switch prompt.key {
	case "host":
		f.creds.Host = assigned
	case "port":
		n, err := parseChoice(assigned)
		if err != nil || n <= 0 {
			m.println(m.st.warn.Render(nlp.T("db.invalid_value", lang)))
			return m, textinput.Blink
		}
		f.creds.Port = n
	case "dbname":
		f.creds.Name = assigned
	case "user":
		f.creds.User = assigned
	case "password":
		f.creds.Password = assigned
	}
	f.idx++
	if f.idx >= len(f.prompts) {
		creds, provider, meta := f.creds, f.provider, f.meta
		m.dbFlow = nil
		m.input.ShowSuggestions = true
		m.input.EchoMode = textinput.EchoNormal
		m.env.DBCreds = creds
		return m.dispatch(lookup("db"), []string{"install", provider}, meta)
	}
	m.applyDBEcho()
	return m, textinput.Blink
}

func parseChoice(s string) (int, error) {
	n := 0
	for _, r := range s {
		if r < '0' || r > '9' {
			return 0, fmt.Errorf("not a number")
		}
		n = n*10 + int(r-'0')
	}
	if s == "" {
		return 0, fmt.Errorf("empty")
	}
	return n, nil
}

// nowClock formats the transcript timestamp.
func nowClock() string {
	return time.Now().Format("15:04:05")
}

func max(a, b int) int {
	if a > b {
		return a
	}
	return b
}
