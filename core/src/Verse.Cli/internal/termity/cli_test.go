package termity

import (
	"strings"
	"testing"
	"time"

	"charm.land/bubbles/v2/textinput"
	"github.com/CyaniAgent/Asagity/core/src/Verse.Cli/internal/config"
	"github.com/CyaniAgent/Asagity/core/src/Verse.Cli/internal/mode"
	"github.com/CyaniAgent/Asagity/core/src/Verse.Cli/internal/runner"
	"github.com/CyaniAgent/Asagity/core/src/Verse.Cli/internal/termity/nlp"
)

func newTestModel(t *testing.T) model {
	t.Helper()
	verseDir := t.TempDir()
	cfg := &config.Config{VerseDir: verseDir, EnginePort: "2048", APIPort: "2050"}
	r, err := runner.New(cfg)
	if err != nil {
		t.Fatal(err)
	}
	sess, err := beginSession(verseDir, time.Now(), "lite", "2048", "2050")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(sess.Close)
	st := newStyles()
	return model{
		env:     &Env{Cfg: cfg, Runner: r, Mode: mode.Lite, Lang: nlp.Auto, st: st},
		st:      st,
		input:   textinput.New(),
		session: sess,
	}
}

func transcriptText(lines []string) string {
	return strings.Join(lines, "\n")
}

func TestSubmitNaturalLanguageRouting(t *testing.T) {
	m := newTestModel(t)
	m.input.SetValue("看状态")
	next, _ := m.submit()
	got := next.(model)
	if !strings.Contains(transcriptText(got.transcript), "→ /status") {
		t.Errorf("NL echo missing canonical command: %q", transcriptText(got.transcript))
	}
	if got.confirm != nil {
		t.Error("status must not request confirmation")
	}
}

func TestSubmitNaturalLanguageErrorIsLocalized(t *testing.T) {
	m := newTestModel(t)
	m.input.SetValue("启动服务")
	next, _ := m.submit()
	got := next.(model)
	if !strings.Contains(transcriptText(got.transcript), "多种可能") {
		t.Errorf("ambiguous hint not localized: %q", transcriptText(got.transcript))
	}
	if got.confirm != nil {
		t.Error("a parse error must never dispatch")
	}
}

func TestSubmitNaturalLanguageDestroyKeepsConfirmation(t *testing.T) {
	m := newTestModel(t)
	m.input.SetValue("强制杀掉服务模块")
	next, _ := m.submit()
	got := next.(model)
	if got.confirm == nil || got.confirm.Name != "destroy" {
		t.Fatalf("NL destroy must still enter confirmation: %+v", got.confirm)
	}
	if got.confirmMeta.NLRaw != "强制杀掉服务模块" || got.confirmMeta.Lang != nlp.Zh {
		t.Errorf("confirmation lost NL provenance: %+v", got.confirmMeta)
	}
	if !strings.Contains(transcriptText(got.transcript), "强制结束") {
		t.Errorf("confirmation prompt not localized: %q", transcriptText(got.transcript))
	}
}

func TestDispatchPersistsModeAndLang(t *testing.T) {
	m := newTestModel(t)
	m.env.Mode = mode.Production
	// dispatch passes a pointer, so a handler's state change must be visible
	// on the shared Env (the regression was a value copy in dispatch).
	lookup("mode").Run([]string{"dev"}, m.env)
	if m.env.Mode != mode.Lite {
		t.Errorf("handler did not persist /mode: %s", m.env.Mode)
	}

	m.env.Lang = nlp.Auto
	lookup("lang").Run([]string{"ja"}, m.env)
	if m.env.Lang != nlp.Ja {
		t.Errorf("handler did not persist /lang: %s", m.env.Lang)
	}
}

func TestSubmitSlashFastPathUnchanged(t *testing.T) {
	m := newTestModel(t)
	m.input.SetValue("/status")
	next, _ := m.submit()
	got := next.(model)
	if strings.Contains(transcriptText(got.transcript), "→ /status") {
		t.Error("slash commands must not print the NL echo")
	}
}
