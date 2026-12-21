package termity

import (
	"fmt"
	"os"
	"strings"
	"testing"

	"github.com/CyaniAgent/Asagity/core/src/Verse.Cli/internal/config"
	"github.com/CyaniAgent/Asagity/core/src/Verse.Cli/internal/mode"
	"github.com/CyaniAgent/Asagity/core/src/Verse.Cli/internal/runner"
	"github.com/CyaniAgent/Asagity/core/src/Verse.Cli/internal/termity/nlp"
)

func TestSplitCommand(t *testing.T) {
	cases := []struct {
		in   string
		verb string
		args []string
	}{
		{"/start dev", "start", []string{"dev"}},
		{"/start dev service", "start", []string{"dev", "service"}},
		{"/status", "status", nil},
		{"  /logs   core ", "logs", []string{"core"}},
		{"", "", nil},
		{"   ", "", nil},
		{"start", "start", nil}, // tolerated: no slash still strips
	}
	for _, c := range cases {
		verb, args := splitCommand(c.in)
		if verb != c.verb {
			t.Errorf("splitCommand(%q) verb = %q, want %q", c.in, verb, c.verb)
		}
		if strings.Join(args, " ") != strings.Join(c.args, " ") {
			t.Errorf("splitCommand(%q) args = %v, want %v", c.in, args, c.args)
		}
	}
}

func TestResolveTarget(t *testing.T) {
	cases := []struct {
		args    []string
		def     mode.Mode
		wantSvc string
		wantMd  mode.Mode
		wantOK  bool
	}{
		{nil, mode.Lite, "all", mode.Lite, true},
		{[]string{"dev"}, mode.Production, "all", mode.Dev, true},
		{[]string{"prod"}, mode.Lite, "all", mode.Production, true},
		{[]string{"lite"}, mode.Production, "all", mode.Lite, true},
		{[]string{"service"}, mode.Lite, "service", mode.Lite, true},
		{[]string{"dev", "service"}, mode.Production, "service", mode.Dev, true},
		{[]string{"lite", "core"}, mode.Production, "core", mode.Lite, true},
		{[]string{"engine"}, mode.Lite, "core", mode.Lite, true}, // legacy alias
		{[]string{"api"}, mode.Lite, "service", mode.Lite, true}, // legacy alias
		{[]string{"bogus"}, mode.Lite, "", mode.Lite, false},
		{[]string{"dev", "bogus"}, mode.Lite, "", mode.Dev, false},
	}
	for _, c := range cases {
		svc, md, ok := resolveTarget(c.args, c.def)
		if ok != c.wantOK || svc != c.wantSvc || md != c.wantMd {
			t.Errorf("resolveTarget(%v) = (%q, %v, %v), want (%q, %v, %v)",
				c.args, svc, md, ok, c.wantSvc, c.wantMd, c.wantOK)
		}
	}
}

func TestCmdLang(t *testing.T) {
	env := &Env{st: newStyles(), Lang: nlp.Auto}

	out := cmdLang(nil, env)
	if !out.OK || !strings.Contains(strings.Join(out.Lines, " "), "auto") {
		t.Errorf("cmdLang show = %+v", out)
	}

	out = cmdLang([]string{"zh"}, env)
	if !out.OK || env.Lang != nlp.Zh || !strings.Contains(strings.Join(out.Lines, " "), "回复语言") {
		t.Errorf("cmdLang zh = %+v, lang=%s", out, env.Lang)
	}

	out = cmdLang([]string{"ja"}, env)
	if !out.OK || env.Lang != nlp.Ja || !strings.Contains(strings.Join(out.Lines, " "), "応答言語") {
		t.Errorf("cmdLang ja = %+v, lang=%s", out, env.Lang)
	}

	out = cmdLang([]string{"bogus"}, env)
	if out.OK {
		t.Error("cmdLang bogus should be a usage error")
	}

	out = cmdLang([]string{"auto"}, env)
	if !out.OK || env.Lang != nlp.Auto {
		t.Errorf("cmdLang auto = %+v, lang=%s", out, env.Lang)
	}
}

func TestHelpLocalized(t *testing.T) {
	for _, tc := range []struct {
		lang nlp.Lang
		want string
	}{
		{nlp.En, "Termity Base CLI — commands"},
		{nlp.Zh, "指令列表"},
		{nlp.Ja, "コマンド一覧"},
	} {
		out := cmdHelp(nil, &Env{Lang: tc.lang, st: newStyles()})
		if !strings.Contains(strings.Join(out.Lines, " "), tc.want) {
			t.Errorf("cmdHelp(%s) missing %q: %q", tc.lang, tc.want, out.Lines)
		}
	}
}

func TestStatusHeaderLocalized(t *testing.T) {
	m := newTestModel(t)
	m.env.Lang = nlp.Ja
	out := cmdStatusLines(nil, m.env)
	joined := strings.Join(out.Lines, " ")
	for _, want := range []string{"サービス", "プロセス", "コアエンジン", "サービスモジュール"} {
		if !strings.Contains(joined, want) {
			t.Errorf("localized status missing %q: %q", want, joined)
		}
	}
}

func TestCmdDepsInvalidArgs(t *testing.T) {
	env := &Env{st: newStyles()}
	for _, args := range [][]string{{"bogus"}, {"install", "bogus"}, {"install", "go", "extra"}} {
		if out := cmdDeps(args, env); out.OK {
			t.Errorf("cmdDeps(%v) should be a usage error", args)
		}
	}
	if c := lookup("deps"); c == nil || c.Name != "deps" {
		t.Error("lookup(deps) failed")
	}
}

func TestCmdDBInstallUnknownProvider(t *testing.T) {
	env := &Env{st: newStyles()}
	if out := cmdDBInstall([]string{"install", "bogus"}, env); out.OK {
		t.Error("unknown provider should fail")
	}
}

func TestCmdDBAdminInvalidArgsAndSetenv(t *testing.T) {
	env := &Env{st: newStyles(), Cfg: &config.Config{ProjectRoot: t.TempDir(), Env: map[string]string{}}}
	if out := cmdDBStart([]string{"start", "bogus"}, env); out.OK {
		t.Error("cmdDBStart bogus should fail")
	}
	if out := cmdDBStop([]string{"stop", "bogus"}, env); out.OK {
		t.Error("cmdDBStop bogus should fail")
	}
	out := cmdSetenv([]string{"setenv", "podman"}, env)
	if !out.OK {
		t.Fatalf("cmdSetenv podman = %+v", out)
	}
	data, err := os.ReadFile(env.Cfg.ProjectRoot + "/.env")
	if err != nil || !strings.Contains(string(data), "DB_RUNTIME=podman") {
		t.Errorf("setenv did not persist: %v %q", err, data)
	}
	out = cmdSetenv([]string{"setenv", "bogus"}, env)
	if out.OK {
		t.Error("cmdSetenv bogus should fail")
	}
}

func TestServiceArg(t *testing.T) {
	if svc, ok := serviceArg(nil); !ok || svc != "all" {
		t.Errorf("serviceArg(nil) = (%q, %v), want (all, true)", svc, ok)
	}
	for _, known := range runner.All {
		if svc, ok := serviceArg([]string{known}); !ok || svc != known {
			t.Errorf("serviceArg(%q) = (%q, %v)", known, svc, ok)
		}
	}
	if _, ok := serviceArg([]string{"bogus"}); ok {
		t.Error("serviceArg(bogus) should fail")
	}
}

func TestSuggest(t *testing.T) {
	cases := []struct{ in, want string }{
		{"stauts", "status"},
		{"statsu", "status"},
		{"strt", "start"},
		{"exi", "exit"},
		{"hlep", "help"},
		{"", ""},
		{"xyzzy", ""}, // edit distance 3+ → no suggestion
	}
	for _, c := range cases {
		if got := suggest(c.in); got != c.want {
			t.Errorf("suggest(%q) = %q, want %q", c.in, got, c.want)
		}
	}
}

func TestLevenshtein(t *testing.T) {
	cases := []struct {
		a, b string
		want int
	}{
		{"", "", 0},
		{"abc", "abc", 0},
		{"abc", "abd", 1},
		{"kitten", "sitting", 3},
		{"status", "stauts", 2},
		{"", "abc", 3},
	}
	for _, c := range cases {
		if got := levenshtein(c.a, c.b); got != c.want {
			t.Errorf("levenshtein(%q, %q) = %d, want %d", c.a, c.b, got, c.want)
		}
	}
}

func TestRegistryShape(t *testing.T) {
	if len(registry) == 0 {
		t.Fatal("registry empty")
	}
	seen := map[string]bool{}
	for _, c := range registry {
		if c.Name == "" || c.Usage == "" || c.Desc == "" || c.Run == nil {
			t.Errorf("command %+v incomplete", c)
		}
		if seen[c.Name] {
			t.Errorf("duplicate command %q", c.Name)
		}
		seen[c.Name] = true
	}
	for _, want := range []string{"start", "stop", "restart", "destroy", "status",
		"health", "doctor", "logs", "app", "db", "mode", "recent", "help", "exit"} {
		if !seen[want] {
			t.Errorf("registry missing /%s", want)
		}
	}
	// destroy is the only inline-confirmed verb.
	for _, c := range registry {
		if c.Name == "destroy" && !c.Confirm {
			t.Error("/destroy must require confirmation")
		}
		if c.Name != "destroy" && c.Confirm {
			t.Errorf("/%s unexpectedly requires confirmation", c.Name)
		}
	}
}

func TestLookup(t *testing.T) {
	if c := lookup("status"); c == nil || c.Name != "status" {
		t.Error("lookup(status) failed")
	}
	if c := lookup("nope"); c != nil {
		t.Error("lookup(nope) should be nil")
	}
	// lookup is exact-match, no fuzzy.
	if c := lookup("stauts"); c != nil {
		t.Error("lookup must not fuzzy-match")
	}
}

func TestCapture(t *testing.T) {
	// fn prints to stdout/stderr; capture must collect both and restore the streams.
	old := os.Stdout
	lines := capture(func() {
		fmt.Println("hello [OK] world")
		fmt.Fprintln(os.Stderr, "second line")
	})
	if os.Stdout != old {
		t.Fatal("capture did not restore os.Stdout")
	}
	if len(lines) != 2 || lines[0] != "hello [OK] world" || lines[1] != "second line" {
		t.Errorf("capture = %q", lines)
	}
}

func TestColorizeRunnerLine(t *testing.T) {
	s := newStyles()
	// Unstyled terminals (tests) still return a string containing the tag.
	cases := []struct{ in, tag string }{
		{"[OK] engine up", "[OK]"},
		{"[WARN] port busy", "[WARN]"},
		{"[KILL] pid 42", "[KILL]"},
		{"[SKIP] redis", "[SKIP]"},
		{"plain output", "plain output"},
	}
	for _, c := range cases {
		if got := s.colorizeRunnerLine(c.in); !strings.Contains(got, c.tag) {
			t.Errorf("colorizeRunnerLine(%q) = %q, want to contain %q", c.in, got, c.tag)
		}
	}
}

func TestModeSwitchOutcome(t *testing.T) {
	st := newStyles()
	env := &Env{Mode: mode.Lite, st: st}

	out := cmdMode(nil, env)
	if !out.OK || !strings.Contains(strings.Join(out.Lines, ""), "lite") {
		t.Errorf("cmdMode(nil) = %+v", out)
	}

	out = cmdMode([]string{"prod"}, env)
	if !out.OK || env.Mode != mode.Production {
		t.Errorf("cmdMode(prod) did not switch: ok=%v mode=%v", out.OK, env.Mode)
	}

	out = cmdMode([]string{"bogus"}, env)
	if out.OK {
		t.Error("cmdMode(bogus) should fail")
	}
}

func TestHelpListsEveryCommand(t *testing.T) {
	st := newStyles()
	out := cmdHelp(nil, &Env{st: st})
	if !out.OK {
		t.Fatal("help failed")
	}
	body := strings.Join(out.Lines, "\n")
	for _, c := range registry {
		if !strings.Contains(body, "/"+c.Name) {
			t.Errorf("help output missing /%s", c.Name)
		}
	}
}

func TestSlashedSuggestions(t *testing.T) {
	got := slashedSuggestions()
	if len(got) != len(registry) {
		t.Fatalf("suggestions = %d, want %d", len(got), len(registry))
	}
	for _, s := range got {
		if !strings.HasPrefix(s, "/") {
			t.Errorf("suggestion %q lacks slash", s)
		}
	}
}
