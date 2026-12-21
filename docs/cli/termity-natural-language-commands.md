# Termity Natural-Language Command Interface — Design Plan

> Status: **Proposed (not yet implemented)** · drafted 2026-11-29
> Scope: `core/src/Verse.Cli` (versetool), interactive REPL only
> Related: [termity-base-cli.md](./termity-base-cli.md), [../core/versetool.md](../core/versetool.md)
> All Chinese/Japanese strings below are catalog data or example utterances; the prose is American English.

## 1. Summary

Extend the Termity Base CLI so a user can type a command in plain **Chinese, English or Japanese** without a leading `/`. The input is analyzed by an **offline, self-owned rule engine** that extracts one of the 15 existing commands plus its conditions (service, mode, flags, names), then hands `(verb, args)` to the existing `dispatch()` funnel. Replies are localized into the language of the input (or a session language locked with `/lang`).

Decisions confirmed with the project owner:

| Decision | Choice |
|---|---|
| Intent backend | Offline deterministic rules; no network, no API key, no new dependencies |
| Localization | Both input understanding **and** replies in zh / en / ja |
| Scope | REPL only; the argument form (`versetool start dev`) stays byte-for-byte unchanged |
| Language selection | Auto-detect per input, overridable with `/lang zh\|en\|ja\|auto` |

Non-goals: no LLM provider, no free-form shell execution, no changes to script-mode output, no rewrite of the runner/doctor business logic.

## 2. Research basis

- **Anthropic, "Building effective agents"**: prefer the simplest solution that works; the **routing** pattern (classify an input, then send it to a specialized handler) matches this feature exactly. Complexity should only be added when a simple solution is insufficient.
- **Anthropic, "Tool use with Claude"**: the industry-standard structured form for intent extraction is a strict tool schema returning `{verb, args}`. We adopt the **shape** (typed resolution, validated arguments, execution kept in Go) but deliberately do not call a model — the offline rule engine fills that role.
- **skills.sh agent-workflows catalog**: no reusable "natural language → CLI command" skill was found; the skill-creator evaluation loop (write realistic test prompts first, then iterate) is adopted for the test corpus in §11.
- `websearch` was unavailable (HTTP 402) during drafting; primary sources were fetched directly instead.

## 3. Current pipeline (as verified against source)

| Stage | Location | Note |
|---|---|---|
| Argument form | `cmd/verse/main.go` `run()` | Unchanged; `fmt.Printf` output stays English |
| REPL entry | `cmd/verse/main.go` `interactive()` → `termity.Run()` | TTY check; no numeric menu |
| Submit | `internal/termity/cli.go:409-454` `model.submit()` | **`:420-424` rejects any line lacking `/` — the insertion point** |
| Dispatch | `internal/termity/cli.go:459-476` `model.dispatch()` | Single funnel; journals raw command; runs handler in a goroutine |
| Registry | `internal/termity/commands.go:73-167` | 15 commands; `command{Name, Usage, Desc, Confirm, Run}` |
| Handlers | `cmdStart/cmdStop/cmdRestart/cmdDestroy`, `cmdStatusLines`, `cmdHealthLines`, `cmdDoctorLines`, `cmdLogsLines`, `cmdDev`, `cmdAppLines`, `cmdDBLines`, `cmdMode`, `cmdRecent`, `cmdHelp`, `cmdExit` | Reuse as-is |
| Live output | `Env.streamRunner` → `captureStream` → `liveMsg` | Stdout pipe; line-by-line streaming |
| Vocabulary | `runner.Normalize`/`DisplayName` (`service.go`), `mode.Alias` (`mode.go`), `damerauLevenshtein` (`commands.go`) | Directly reusable as slot dictionaries / typo fallback |
| Journal | `internal/termity/session.go` | Append-only JSONL under `.verse/sessions/` |

Notes that constrain the design:

- `destroy` is the only command with `Confirm: true`; `submit()` handles it at `cli.go:442-452` before dispatch.
- `exit` is short-circuited at `cli.go:427-430` and is not journaled.
- `start`/`stop`/`restart`/`destroy` handlers force `Outcome{OK:true}`; streamed `[FAIL]` lines are the real failure signal.
- The Go CLI currently has **zero** i18n infrastructure; all English strings are hard-coded. The web frontend has four locale JSON files but they are web-specific.

## 4. Architecture

New package `internal/termity/nlp`, standard library only:

```
internal/termity/nlp/
├── nlp.go          # Lang, Detect, Resolve pipeline
├── normalize.go    # full-width / punctuation / case / polite-suffix normalization
├── slots.go        # service / mode / flag / action / target / name extraction
├── catalog.go      # go:embed of the three JSON catalogs, T(key, lang)
├── catalog.en.json
├── catalog.zh.json
├── catalog.ja.json
└── nlp_test.go     # golden corpus + catalog completeness
```

Core API:

```go
type Lang string // "auto" | "zh" | "en" | "ja"

type Resolution struct {
    Cmd        string   // canonical verb from the registry
    Args       []string // canonical argument tokens
    Lang       Lang     // detected or session language
    Matched    string   // phrase that produced the match (echoed to the user)
    Confidence float64
    Ambiguous  []string // non-empty => ask, never execute
    NLRaw      string   // original input for the journal
}

func Detect(s string) Lang
func Resolve(line string, preferred Lang) (*Resolution, error) // ErrNoIntent | ErrAmbiguous | ErrBadSlot | ErrEmpty
```

`model.submit()` gains one branch: if the line starts with `/`, keep the existing fast path. Otherwise call `nlp.Resolve(line, env.Lang)`; on success echo the resolution and call `dispatch(cmd, args)` with the resolved command object; on error print a localized clarification with candidates. No handler changes.

## 5. Parsing pipeline ("extract the command and its conditions")

1. **Normalize** — full-width ASCII and CJK punctuation to ASCII equivalents, lowercase Latin text, collapse spaces, strip configurable trailing politeness markers (`请`, `してください`, `して`, `thanks`, `kbn` …). Implemented by hand; no `golang.org/x/text` dependency.
2. **Language detection** — count rune classes: kana ⇒ `ja`, Han ⇒ `zh`, Latin ⇒ `en`; mixed input uses the majority class. Slot dictionaries are language-agnostic (all three languages in one table), so `start コアエンジン` still parses.
3. **Intent routing** — each of the 15 verbs has per-language aliases in the catalog. Scan aliases longest-first over the normalized input. Equal-length hits on different verbs produce `Ambiguous`. Latin typos fall back to the existing `damerauLevenshtein` with threshold ≤ 2.
4. **Slot extraction** — per-command `ArgSpec` defines which slots are legal:

   | Command | Slots |
   |---|---|
   | `start` / `restart` | mode?, service? |
   | `stop` / `destroy` | service? |
   | `logs` | flag (`-f` / `off`)?, service? |
   | `dev` | subcommand (`build` / `cache-clean`)?, target? |
   | `app` | action (`list` / `enable` / `disable`)?, name? |
   | `mode` | mode? |
   | `recent` | session id? |
   | `status` / `health` / `doctor` / `help` / `exit` | none |

5. **Validation** — services through `runner.Normalize`, modes through `mode.Alias`; illegal slots produce a localized error listing accepted values. Unmatched free text is rejected unless the command accepts a name/id argument.
6. **Hand-off** — `(verb, args)` → `dispatch()`. Confirmation remains registry-driven; wording such as "force", "强制" or "強制" does **not** bypass the y/N prompt.

### 5.1 Tri-lingual catalog (data)

Representative verb aliases:

| Verb | zh-CN | en-US | ja-JP |
|---|---|---|---|
| `start` | 启动 / 开始 / 跑起来 / 起动 | start / boot / launch / bring up | 起動 / 開始 / スタート / 立ち上げる |
| `stop` | 停止 / 关掉 / 关闭 | stop / shut down / halt | 停止 / 終了 / シャットダウン |
| `restart` | 重启 / 重新启动 | restart / reboot | 再起動 / リスタート |
| `destroy` | 强杀 / 强制结束 / 紧急杀掉 | force kill / destroy | 強制終了 / キル |
| `status` | 状态 / 看状态 / 健康状态 | status / check state | 状態 / ステータス / 確認 |
| `health` | 健康检查 | health / health check | ヘルスチェック / 健全性 |
| `doctor` | 体检 / 诊断 | doctor / diagnostics | 診断 / ドクター |
| `logs` | 日志 / 看日志 / 跟踪日志 | logs / show logs / tail logs | ログ / ログを見る / 追随 |
| `dev` | 开发 / 构建 / 清缓存 | dev / build / cache clean | 開発 / ビルド / キャッシュ削除 |
| `app` | 应用 / 插件 | app / application | アプリ / アプリケーション |
| `db` | 数据库状态 | db / database status | DB / データベース状態 |
| `mode` | 模式 | mode | モード |
| `recent` | 历史会话 / 最近 | recent / history | 履歴 / 最近 |
| `help` | 帮助 / 说明 | help / usage | ヘルプ / 使い方 |
| `exit` | 退出 / 离开 | exit / quit / bye | 終了 / 退出 / さようなら |

Service slots:

| Key (canonical) | zh-CN | en-US | ja-JP |
|---|---|---|---|
| `core` | 核心引擎 / 核心 | Core Engine / core | コアエンジン / コア |
| `service` | 服务模块 / 服务 | Service Modules / service | サービスモジュール / サービス |
| `db` | 数据库 | Database / db | データベース / DB |
| `cache-db` | 缓存数据库 / 瓦力基 | Valkey / cache-db | バルキー / キャッシュデータベース |
| `all` | 所有 / 全部 | all / everything | すべて / 全部 |

Mode slots: `production | 生产 / 生产模式 | production / prod | 本番 / プロダクション`; `dev | 开发 / 开发模式 | dev / development | 開発 / 開発モード`; `lite | 轻量 | lite | ライト`. (The former databaseless mode was removed in Dec 2026.)

Flag slots: `-f | 实时 / 跟踪 / 跟随 | follow / tail / -f | リアルタイム / フォロー`; `off | 解除 / 停止跟随 | off / detach | オフ / 解除`.

Legacy tokens `engine` / `api` / `redis` remain accepted aliases (see `runner.Normalize`) but are not used in the catalog's primary column.

## 6. Localized replies

- `T(key, lang)` resolves from embedded JSON catalogs; all three catalogs must contain the same key set (enforced by a unit test); missing keys fall back to English.
- Localized surface (REPL only): submit errors, confirmation prompt, banner and epilogue, input placeholder, `Usage`/`Desc` strings rendered by `/help`, all handler `Lines` (status table header, health, logs errors, app/db/dev/recent output, mode switch notice).
- Intentionally **not** localized: `[OK]` / `[FAIL]` / `[WARN]` machine tokens, argument-form output, the canonical English `DisplayName(key)` used by tests and identity strings. A new `DisplayNameLocalized(key, lang)` is used only for natural-language replies, e.g. `核心引擎 / Core Engine`, `コアエンジン`.
- New 16th command `/lang [auto|zh|en|ja]`: `auto` (default) detects per input and replies in that language; an explicit choice locks the session language, analogous to how `/mode` mutates `Env.Mode`. `TERMITY_LANG` supplies the initial value. `Env` gains a `Lang` field.

## 7. Echo and journal

On a successful resolution the transcript shows the extracted command, e.g.:

```
21:30:12 启动核心引擎
  → /start core · zh · matched「启动」
```

`SessionEvent` (`internal/termity/session.go`) gains optional fields `lang` and `nl_raw`. `dispatch` keeps writing the canonical `raw` (`/start core`) so `/recent` remains replay-compatible; the detail view additionally prints `nl_raw` when present. Unknown JSON fields are ignored by older readers.

## 8. Test plan

1. **Catalog completeness**: identical key sets across `catalog.en.json`, `catalog.zh.json`, `catalog.ja.json`.
2. **Golden corpus (≥ 60 cases, table-driven)** in `nlp_test.go`, including:

   | Input | Expected |
   |---|---|
   | `启动核心引擎` | `/start core` |
   | `用开发模式启动服务模块` | `/start dev service` |
   | `看一下状态` | `/status` |
   | `跟踪核心引擎日志` | `/logs -f core` |
   | `start the database in production` | `/start prod db` |
   | `stop all services` | `/stop all` |
   | `コアエンジンを起動して` | `/start core` |
   | `サービスモジュールを停止してください` | `/stop service` |
   | `ステータスを確認` | `/status` |
   | `强制杀掉服务模块` | `/destroy service` + confirmation prompt (zh) |

   Plus ambiguous (`启动服务`), empty input, mixed-language input, unknown words, destructive wording and full-width punctuation variants.
3. **Safety**: a natural-language `destroy` must set `Confirm`; any resolution error must not reach `dispatch`.
4. **Regression**: all existing termity tests stay green; `versetool help` / `status` output is byte-identical to before the change.
5. **End-to-end**: a Python `pty` walkthrough of the REPL covering natural-language execution, echo, log follow, `/lang`, and the confirmation flow.

## 9. Documentation deliverables

| File | Content |
|---|---|
| `docs/cli/termity-natural-language-commands.md` | This document (American English prose; tri-lingual phrase tables are data) |
| `docs/cli/termity-nl-commands_CN.md` | Optional Chinese prose version of the same plan |
| `docs/cli/termity-base-cli.md` | Add `/lang`, the natural-language entry, and the safety rule (Chinese document) |
| `docs/core/versetool.md` | Add the new command count and the three-language capability (Chinese document) |

Repository language rule is respected: every non-`_CN` document uses American English prose.

## 10. Rollout

| Sprint | Work |
|---|---|
| S1 | `nlp` package, catalogs, golden tests; no UI wiring |
| S2 | Wire into `model.submit()`: echo, ambiguity clarification, `/lang`, journal fields; `/` fast-path regression |
| S3 | Full REPL reply localization, documentation sync, pty walkthrough |

## 11. Risks and mitigations

| Risk | Mitigation |
|---|---|
| Chinese has no word boundaries | Longest-match-first over alias lists; reject unmatched fragments |
| Japanese particles carry the object | Do not blindly delete them; configurable suffix rules only |
| Mixed-language input | Detect per sentence for reply language, but resolve slots from a language-agnostic dictionary |
| Ambiguous service wording (`启动服务`) | `Ambiguous` result + localized clarification; never guess |
| Destructive action via natural language | `Confirm` flag stays registry-driven; wording cannot bypass it |
| Offline vocabulary drift | Golden corpus and catalog completeness tests are the regression gate; add new phrases as test cases first |

## 12. Related documents

- [Termity Base CLI design](./termity-base-cli.md) — current REPL design, session journal and follow mechanics
- [versetool overview](../core/versetool.md) — command table and service naming rule (short keys for actions, full names for display)
- [Versioning](../architecture/versioning.md) — true version versus explanatory display, relevant to the banner/help text
