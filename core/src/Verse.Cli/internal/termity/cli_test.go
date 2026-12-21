package termity

import (
	"os"
	"path/filepath"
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
	lookup("mode").Run([]string{"lite"}, m.env)
	if m.env.Mode != mode.Lite {
		t.Errorf("handler did not persist /mode: %s", m.env.Mode)
	}

	m.env.Lang = nlp.Auto
	lookup("lang").Run([]string{"ja"}, m.env)
	if m.env.Lang != nlp.Ja {
		t.Errorf("handler did not persist /lang: %s", m.env.Lang)
	}
}

func TestDBInstallMenuAndCancel(t *testing.T) {
	m := newTestModel(t)
	m.input.SetValue("/db install")
	next, _ := m.submit()
	got := next.(model)
	if got.dbFlow == nil || !got.dbFlow.selecting {
		t.Fatalf("expected selection flow, got %+v", got.dbFlow)
	}
	if !strings.Contains(transcriptText(got.transcript), "Install database") {
		t.Errorf("menu title missing: %q", transcriptText(got.transcript))
	}
	next, _ = got.dbFlowCancel()
	got = next.(model)
	if got.dbFlow != nil {
		t.Error("cancel should clear the flow")
	}
	if !strings.Contains(transcriptText(got.transcript), "aborted") {
		t.Errorf("cancel did not print aborted: %q", transcriptText(got.transcript))
	}
}

func TestDBInstallFlowCollectsCredentialsWithoutJournalingPassword(t *testing.T) {
	m := newTestModel(t)
	m.input.SetValue("/db install docker")
	next, _ := m.submit()
	got := next.(model)
	if got.dbFlow == nil || got.dbFlow.selecting || len(got.dbFlow.prompts) != 3 {
		t.Fatalf("expected docker prompts, got %+v", got.dbFlow)
	}
	next, _ = got.dbFlowSubmit("mydb")
	got = next.(model)
	next, _ = got.dbFlowSubmit("myuser")
	got = next.(model)
	// Empty password must be rejected and stay in the flow.
	next, _ = got.dbFlowSubmit("")
	got = next.(model)
	if got.dbFlow == nil {
		t.Fatal("empty password should keep the flow open")
	}
	next, _ = got.dbFlowSubmit("testpass123")
	got = next.(model)
	if got.dbFlow != nil {
		t.Error("flow should finish after the password")
	}
	if got.env.DBCreds.Name != "mydb" || got.env.DBCreds.User != "myuser" || got.env.DBCreds.Password != "testpass123" {
		t.Errorf("creds = %+v", got.env.DBCreds)
	}
	// The journal records the canonical command but never the password.
	var journal strings.Builder
	_ = filepath.Walk(got.env.Cfg.VerseDir, func(path string, info os.FileInfo, err error) error {
		if err == nil && !info.IsDir() {
			data, readErr := os.ReadFile(path)
			if readErr == nil {
				journal.Write(data)
			}
		}
		return nil
	})
	if !strings.Contains(journal.String(), "/db install docker") {
		t.Errorf("journal missing canonical command:\n%s", journal.String())
	}
	if strings.Contains(journal.String(), "testpass123") {
		t.Errorf("password leaked into the journal:\n%s", journal.String())
	}
}

func TestSubmitNaturalLanguageDBInstall(t *testing.T) {
	m := newTestModel(t)
	m.input.SetValue("安装数据库")
	next, _ := m.submit()
	got := next.(model)
	if got.dbFlow == nil || !got.dbFlow.selecting {
		t.Fatalf("NL install should open the selection menu, got %+v", got.dbFlow)
	}
}

func TestSubmitQuitAliases(t *testing.T) {
	for _, line := range []string{"/q", "/quit", "/exit"} {
		m := newTestModel(t)
		m.input.SetValue(line)
		next, _ := m.submit()
		got := next.(model)
		if !got.quitting {
			t.Errorf("%s should quit like /exit", line)
		}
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
