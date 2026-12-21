package nlp

import (
	"reflect"
	"strings"
	"testing"
)

func TestCatalogCompleteness(t *testing.T) {
	base := CatalogFor(En)
	for _, lang := range []Lang{Zh, Ja} {
		c := CatalogFor(lang)
		if len(c.Messages) != len(base.Messages) {
			t.Errorf("%s messages: %d keys, want %d", lang, len(c.Messages), len(base.Messages))
		}
		for key := range base.Messages {
			if c.Messages[key] == "" {
				t.Errorf("%s missing message %q", lang, key)
			}
		}
		if len(c.Verbs) != len(base.Verbs) {
			t.Errorf("%s verbs: %d keys, want %d", lang, len(c.Verbs), len(base.Verbs))
		}
		for _, verb := range CanonicalVerbs {
			if len(c.Verbs[verb]) == 0 {
				t.Errorf("%s missing verb aliases for %q", lang, verb)
			}
		}
		for kind, keys := range base.Slots {
			for key := range keys {
				if len(c.Slots[kind][key]) == 0 {
					t.Errorf("%s missing slot %s/%s", lang, kind, key)
				}
			}
		}
	}
	if len(CanonicalVerbs) != 17 {
		t.Errorf("CanonicalVerbs = %d, want 17", len(CanonicalVerbs))
	}
}

func TestDetect(t *testing.T) {
	cases := map[string]Lang{
		"启动核心引擎":                Zh,
		"start the core engine": En,
		"コアエンジンを起動して":           Ja,
		"start コアエンジン":          Ja,
		"":                      En,
	}
	for in, want := range cases {
		if got := Detect(in); got != want {
			t.Errorf("Detect(%q) = %s, want %s", in, got, want)
		}
	}
}

func TestNormalize(t *testing.T) {
	cases := map[string]string{
		"ＳＴＡＲＴ　ＣＯＲＥ":       "start core",
		"启动核心引擎。":          "启动核心引擎.",
		"  start   core  ": "start core",
		"コアエンジン、起動":        "コアエンジン,起動",
	}
	for in, want := range cases {
		if got := Normalize(in); got != want {
			t.Errorf("Normalize(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestParseLang(t *testing.T) {
	cases := map[string]Lang{
		"auto": Auto, "": Auto, "zh-CN": Zh, "中文": Zh,
		"en-US": En, "english": En, "ja": Ja, "日本語": Ja,
	}
	for in, want := range cases {
		got, ok := ParseLang(in)
		if !ok || got != want {
			t.Errorf("ParseLang(%q) = (%s,%v), want (%s,true)", in, got, ok, want)
		}
	}
	if _, ok := ParseLang("klingon"); ok {
		t.Error("ParseLang(klingon) should fail")
	}
}

func equalArgs(a, b []string) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

// goldenCase is one tri-lingual utterance with its canonical resolution.
type goldenCase struct {
	input string
	cmd   string
	args  []string
	lang  Lang
}

var golden = []goldenCase{
	// Chinese (zh-CN)
	{"启动核心引擎", "start", []string{"core"}, Zh},
	{"起动核心引擎", "start", []string{"core"}, Zh},
	{"开始服务模块", "start", []string{"service"}, Zh},
	{"用开发模式启动服务模块", "start", []string{"dev", "service"}, Zh},
	{"生产模式启动数据库", "start", []string{"prod", "db"}, Zh},
	{"启动所有服务", "start", []string{"all"}, Zh},
	{"请启动核心引擎", "start", []string{"core"}, Zh},
	{"启动核心引擎。", "start", []string{"core"}, Zh},
	{"停止核心引擎", "stop", []string{"core"}, Zh},
	{"关掉服务模块", "stop", []string{"service"}, Zh},
	{"停掉核心引擎", "stop", []string{"core"}, Zh},
	{"重启核心引擎", "restart", []string{"core"}, Zh},
	{"强杀服务模块", "destroy", []string{"service"}, Zh},
	{"强制杀掉服务模块", "destroy", []string{"service"}, Zh},
	{"强制结束服务模块", "destroy", []string{"service"}, Zh},
	{"强杀所有服务", "destroy", []string{"all"}, Zh},
	{"看状态", "status", nil, Zh},
	{"查看状态", "status", nil, Zh},
	{"健康检查", "health", nil, Zh},
	{"环境体检", "doctor", nil, Zh},
	{"看日志", "logs", nil, Zh},
	{"查看日志", "logs", nil, Zh},
	{"跟踪核心引擎日志", "logs", []string{"-f", "core"}, Zh},
	{"实时日志 服务模块", "logs", []string{"-f", "service"}, Zh},
	{"停止跟随日志", "logs", []string{"off"}, Zh},
	{"开发构建核心引擎", "dev", []string{"build", "core"}, Zh},
	{"清理缓存", "dev", []string{"cache-clean"}, Zh},
	{"列出应用", "app", []string{"list"}, Zh},
	{"启用应用 foo", "app", []string{"enable", "foo"}, Zh},
	{"禁用应用 foo", "app", []string{"disable", "foo"}, Zh},
	{"数据库状态", "db", nil, Zh},
	{"切换到开发模式", "mode", []string{"dev"}, Zh},
	{"最近会话", "recent", nil, Zh},
	{"帮助", "help", nil, Zh},
	{"退出", "exit", nil, Zh},
	{"安装依赖", "deps", []string{"install"}, Zh},
	{"安装 Go 依赖", "deps", []string{"install", "go"}, Zh},
	{"安装所有依赖", "deps", []string{"install"}, Zh},
	{"校验 Go 依赖", "deps", []string{"verify", "go"}, Zh},
	{"切换语言到中文", "lang", []string{"zh"}, Zh},
	{"启动数据库", "start", []string{"db"}, Zh},
	{"停止数据库", "stop", []string{"db"}, Zh},
	{"把运行时切到 Podman", "db", []string{"setenv", "podman"}, Zh},
	{"安装数据库", "db", []string{"install"}, Zh},
	{"用 Docker 安装数据库", "db", []string{"install", "docker"}, Zh},

	// English (en-US)
	{"start core engine", "start", []string{"core"}, En},
	{"start the core engine", "start", []string{"core"}, En},
	{"start service modules", "start", []string{"service"}, En},
	{"start core in lite mode", "start", []string{"lite", "core"}, En},
	{"start core in dev mode", "start", []string{"dev", "core"}, En},
	{"start database in production", "start", []string{"prod", "db"}, En},
	{"start everything", "start", []string{"all"}, En},
	{"please start the core engine", "start", []string{"core"}, En},
	{"stop core engine", "stop", []string{"core"}, En},
	{"shut down service modules", "stop", []string{"service"}, En},
	{"restart core", "restart", []string{"core"}, En},
	{"force kill service modules", "destroy", []string{"service"}, En},
	{"status", "status", nil, En},
	{"check state", "status", nil, En},
	{"health check", "health", nil, En},
	{"doctor", "doctor", nil, En},
	{"show logs", "logs", nil, En},
	{"tail logs for core engine", "logs", []string{"-f", "core"}, En},
	{"follow service modules logs", "logs", []string{"-f", "service"}, En},
	{"logs off", "logs", []string{"off"}, En},
	{"dev build core", "dev", []string{"build", "core"}, En},
	{"build service modules", "dev", []string{"build", "service"}, En},
	{"cache clean", "dev", []string{"cache-clean"}, En},
	{"list apps", "app", []string{"list"}, En},
	{"enable app foo", "app", []string{"enable", "foo"}, En},
	{"database status", "db", nil, En},
	{"switch to lite mode", "mode", []string{"lite"}, En},
	{"recent sessions", "recent", nil, En},
	{"help", "help", nil, En},
	{"quit", "exit", nil, En},
	{"strt core", "start", []string{"core"}, En},
	{"install dependencies", "deps", []string{"install"}, En},
	{"install .NET dependencies", "deps", []string{"install", "dotnet"}, En},
	{"verify go dependencies", "deps", []string{"verify", "go"}, En},
	{"check dependencies", "deps", []string{"verify"}, En},
	{"switch language to japanese", "lang", []string{"ja"}, En},
	{"switch runtime to auto", "db", []string{"setenv", "auto"}, En},
	{"stop valkey", "stop", []string{"cache-db"}, En},
	{"install database", "db", []string{"install"}, En},
	{"install database with podman", "db", []string{"install", "podman"}, En},

	// Japanese (ja-JP)
	{"コアエンジンを起動して", "start", []string{"core"}, Ja},
	{"コアエンジンを起動してください", "start", []string{"core"}, Ja},
	{"サービスモジュールを開始", "start", []string{"service"}, Ja},
	{"開発モードでコアエンジンを起動", "start", []string{"dev", "core"}, Ja},
	{"本番モードでデータベースを起動", "start", []string{"prod", "db"}, Ja},
	{"すべてを起動", "start", []string{"all"}, Ja},
	{"コアエンジンを停止", "stop", []string{"core"}, Ja},
	{"サービスモジュールを終了してください", "stop", []string{"service"}, Ja},
	{"コアエンジンを再起動", "restart", []string{"core"}, Ja},
	{"サービスモジュールを強制終了", "destroy", []string{"service"}, Ja},
	{"ステータスを確認", "status", nil, Ja},
	{"ヘルスチェック", "health", nil, Ja},
	{"診断", "doctor", nil, Ja},
	{"ログを見る", "logs", nil, Ja},
	{"コアエンジンのログを追随", "logs", []string{"-f", "core"}, Ja},
	{"ログのフォローを解除", "logs", []string{"off"}, Ja},
	{"開発 ビルド コアエンジン", "dev", []string{"build", "core"}, Ja},
	{"キャッシュ削除", "dev", []string{"cache-clean"}, Ja},
	{"アプリ一覧", "app", []string{"list"}, Ja},
	{"アプリを有効化 foo", "app", []string{"enable", "foo"}, Ja},
	{"データベース状態", "db", nil, Ja},
	{"開発モードに切り替え", "mode", []string{"dev"}, Ja},
	{"履歴", "recent", nil, Ja},
	{"ヘルプ", "help", nil, Ja},
	{"終了する", "exit", nil, Ja},
	{"依存関係をインストール", "deps", []string{"install"}, Ja},
	{"Goの依存関係をインストール", "deps", []string{"install", "go"}, Ja},
	{"依存関係を検証", "deps", []string{"verify"}, Ja},
	{"データベースをインストール", "db", []string{"install"}, Ja},
	{"データベースを停止", "stop", []string{"db"}, Ja},
}

func TestGoldenCorpus(t *testing.T) {
	if len(golden) < 60 {
		t.Fatalf("golden corpus has %d cases, want >= 60", len(golden))
	}
	for _, c := range golden {
		got, err := Resolve(c.input, Auto)
		if err != nil {
			t.Errorf("Resolve(%q): %v", c.input, err)
			continue
		}
		if got.Cmd != c.cmd {
			t.Errorf("Resolve(%q).Cmd = %q, want %q", c.input, got.Cmd, c.cmd)
		}
		if !equalArgs(got.Args, c.args) {
			t.Errorf("Resolve(%q).Args = %q, want %q", c.input, got.Args, c.args)
		}
		if got.Lang != c.lang {
			t.Errorf("Resolve(%q).Lang = %s, want %s", c.input, got.Lang, c.lang)
		}
		if got.Confidence <= 0 || got.NLRaw != c.input {
			t.Errorf("Resolve(%q): confidence=%v raw=%q", c.input, got.Confidence, got.NLRaw)
		}
	}
}

func TestExplicitLanguageOverride(t *testing.T) {
	got, err := Resolve("start core engine", Zh)
	if err != nil {
		t.Fatal(err)
	}
	if got.Lang != Zh {
		t.Errorf("explicit zh override = %s", got.Lang)
	}
	if got.Cmd != "start" || !reflect.DeepEqual(got.Args, []string{"core"}) {
		t.Errorf("override changed parsing: %q %q", got.Cmd, got.Args)
	}
}

func TestParseErrors(t *testing.T) {
	cases := []struct {
		input string
		kind  ErrorKind
		lang  Lang
	}{
		{"   ", ErrEmpty, En},
		{"xyzzy foobar", ErrNoIntent, En},
		{"启动服务", ErrAmbiguous, Zh},
		{"启动 未知条件", ErrBadSlot, Zh},
	}
	for _, c := range cases {
		_, err := Resolve(c.input, Auto)
		re, ok := err.(*ResolveError)
		if !ok {
			t.Errorf("Resolve(%q) error type = %T, want *ResolveError", c.input, err)
			continue
		}
		if re.Kind != c.kind {
			t.Errorf("Resolve(%q) kind = %s, want %s", c.input, re.Kind, c.kind)
		}
		if re.Lang != c.lang {
			t.Errorf("Resolve(%q) lang = %s, want %s", c.input, re.Lang, c.lang)
		}
		if strings.TrimSpace(re.Message(c.lang)) == "" {
			t.Errorf("Resolve(%q) localized message is empty", c.input)
		}
	}
}

func TestDestructiveWordingKeepsConfirmationContract(t *testing.T) {
	// S1 does not dispatch, so the safety contract is: destructive wording
	// resolves only to the destroy verb with a service argument. Any skip-y
	// wording is treated as an unknown slot rather than a "-y" flag.
	for _, input := range []string{"强制杀掉服务模块", "force kill service modules", "サービスモジュールを強制終了"} {
		got, err := Resolve(input, Auto)
		if err != nil {
			t.Errorf("Resolve(%q): %v", input, err)
			continue
		}
		if got.Cmd != "destroy" {
			t.Errorf("Resolve(%q).Cmd = %q, want destroy", input, got.Cmd)
		}
		for _, arg := range got.Args {
			if arg == "-y" || arg == "--yes" {
				t.Errorf("Resolve(%q) must not synthesize a confirmation skip flag", input)
			}
		}
	}
	_, err := Resolve("force kill service modules -y", Auto)
	if err == nil {
		t.Error("a -y slot must be rejected; confirmation stays in the REPL")
	}
}

func TestLocalizedMessages(t *testing.T) {
	for _, lang := range []Lang{En, Zh, Ja} {
		if got := T("err.empty", lang); got == "" || got == "err.empty" {
			t.Errorf("T(err.empty, %s) = %q", lang, got)
		}
	}
	if Tf("echo.resolved", En, "/start core", "start") == "" {
		t.Error("Tf should format a message")
	}
}
