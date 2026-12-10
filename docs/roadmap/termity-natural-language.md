# Roadmap: Termity Natural-Language Command Interface

> Status: **S1, S2 and S3 complete** · updated 2026-12-11
> Design source: [../cli/termity-natural-language-commands.md](../cli/termity-natural-language-commands.md)
> Scope: `core/src/Verse.Cli` (versetool), interactive REPL only. The argument
> form (`versetool start dev`) is intentionally untouched.
> Chinese/Japanese strings below are example utterances or catalog data; the
> prose is American English.

## 1. Goal and non-goals

Goal: let a user operate the Termity Base CLI in Chinese, English or Japanese
without typing `/`, with precise extraction of the command and its conditions
(service, mode, flags, names), and replies in the user's language.

Non-goals:

- No LLM call, no network, no API key, no new dependencies.
- No free-form shell execution; only the 15 existing registry verbs (plus
  `/lang`) can ever be dispatched.
- No change to script-mode output or behavior (`versetool status`, `help`, …).
- No rewrite of the runner/doctor/process business logic.

## 2. Phase status

| Phase | Content | Status | Verification |
|---|---|---|---|
| S1 | Offline `internal/termity/nlp` package, tri-lingual embedded catalogs, parse pipeline, golden corpus | ✅ Complete | 90-case golden corpus; catalog completeness; `go test ./...` |
| S2 | REPL wiring: NL branch in `submit()`, `/lang`, echo, localized errors/confirm, journal provenance | ✅ Complete | Unit tests + pty walkthrough (Chinese status + ambiguity) |
| S3 | Full REPL reply localization, documentation sync, regression hardening | ✅ Complete | 58 new catalog keys; localized help/status/logs/app/db/mode/recent/dev/UI chrome; catalog completeness + pty E2E |
| S4 | Optional future work (not committed): broader phrase coverage, session replay of NL input | 📋 Backlog | — |

## 3. What shipped in S1

- `internal/termity/nlp/nlp.go` — `Lang`, `Detect`, `Resolve`, `Resolution`,
  four localized `ResolveError` kinds, routing + slot extraction + validation.
- `internal/termity/nlp/normalize.go` — full-width folding, CJK punctuation,
  case/space normalization, stopword removal, ASCII word boundaries, Damerau
  typo fallback.
- `internal/termity/nlp/catalog.go` — `go:embed` of three JSON catalogs,
  `T`/`Tf`, merged tri-lingual aliases, canonical verb list (15).
- `catalog.en.json` / `catalog.zh.json` / `catalog.ja.json` — verb aliases,
  service/mode/flag/action/target slots, ambiguity hints, stopwords, messages.
- `nlp_test.go` — 90 golden utterances across zh/en/ja, plus detection,
  normalization, `ParseLang`, error, and safety tests.

Notable behavior: a condition-looking token (`数据库`, `模式`, `モード`) is
penalized during verb routing so `启动核心引擎` resolves to `start core`
rather than `db`/`mode`. Ambiguity is handled explicitly (`启动服务` asks for
clarification) and destructive wording never synthesizes `-y`.

## 4. What shipped in S2

| File | Change |
|---|---|
| `internal/termity/cli.go` | `submit()` routes non-`/` lines through `nlp.Resolve`; canonical echo (`→ /status（匹配「看状态」）`); `/lang` state; localized confirmation prompt; `commandMeta` carries NL provenance through the confirmation flow; `dispatch()` journals canonical `raw` plus `nl_raw`/`lang`; banner shows `lang=` |
| `internal/termity/commands.go` | `Env.Lang`; 16th command `/lang [auto\|zh\|en\|ja]` with `cmdLang`; `localizedService()` helper; `/recent <id>` displays the original utterance |
| `internal/termity/session.go` | `SessionEvent.Lang` / `SessionEvent.NLRaw` optional fields; `LogCommandWithMeta()` |
| `internal/termity/nlp/catalog.*.json` | Added `service.*` display names in all three languages |
| Tests | `cli_test.go` (NL routing, localized error, destroy confirmation, slash fast path), `TestCmdLang`, `TestSessionCommandWithNLMeta` |

Key contract: `auto` detects the language per input; an explicit `/lang`
choice locks replies for the session. `TERMITY_LANG` supplies the initial
value. `/` commands stay on the original fast path and produce no NL echo.

## 5. S3 checklist (completed)

1. **Complete REPL localization** ✅
   - 58 new `nlp.T` keys across all three catalogs cover help `Desc`, status/
     health columns, logs/app/db/mode/recent/dev messages, UI chrome, follow
     banners, errors and the session epilogue.
   - `[OK]`/`[FAIL]`/`[WARN]` machine tokens and script-mode English output
     stay unchanged.
2. **Service display localization** ✅
   - `localizedService()` is used in status tables, health rows, follow
     banners, confirm prompts, DB/dev output and the canonical echo.
   - `runner.DisplayName()` remains the canonical English identity for the
     script path and existing tests.
3. **Documentation sync** ✅
   - `docs/cli/termity-base-cli.md` and `docs/core/versetool.md` (Chinese)
     now document `/lang`, the natural-language entry and the safety rule.
   - This roadmap and `docs/cli/termity-natural-language-commands.md` (English)
     reflect the implemented key set.
4. **Regression hardening** ✅
   - `core/src/Verse.Cli/scripts/nl_e2e.py` is the committed pty walkthrough:
     zh status + ambiguity, en status, ja status, `/lang zh` lock and a final
     localized slash command.
   - `TestCatalogCompleteness` is the catalog drift gate; a new `cli-test`
     CI job runs `go test ./...`, builds the binary and executes the pty script.
   - A regression test pins that `/mode` and `/lang` mutations persist through
     `dispatch` (Env must stay a pointer).
5. **Acceptance** ✅
   - `gofmt -l`, `go vet ./...`, `go test ./...` clean.
   - `/` and script-mode behavior unchanged; natural-language `destroy` still
     enters the y/N confirmation and never synthesizes `-y`.

## 6. Risks and guardrails

| Risk | Guardrail |
|---|---|
| Ambiguous service wording | `ErrAmbiguous` + localized clarification; never guess |
| Destructive action phrased naturally | Confirmation is registry-driven; wording cannot bypass it |
| Language drift between meaning and parsing | Auto detection per input; `/lang` locks explicitly; echo shows the resolved canonical command |
| Catalog drift across languages | Unit test asserts identical key sets and non-empty values |
| Script-mode compatibility | Script path never imports `nlp` and keeps English output |

## 7. Verification evidence (S2)

- `go test ./internal/termity/...` — all tests pass, including 90 golden
  cases and the five new S2 tests.
- `go vet ./...` — clean; `gofmt -l` — empty.
- pty walkthrough:
  - input `看状态` → echo `→ /status（匹配「看状态」）` + full status table.
  - input `启动服务` → `这句话有多种可能：service, all。请说明得更具体一些。`
  - `/exit` → session epilogue with command count.
  - Committed `scripts/nl_e2e.py` passes the same checks for zh / en / ja plus
    a locked-language slash command.

## 8. Out of scope / future

- LLM-based fallback: explicitly rejected; the offline catalog is the single
  source of intent.
- Replay of a session from its natural-language input: `/recent` is view-only
  by design (see the base CLI design document).
- More than three languages: would require new catalogs and new detection
  rules, not just translations.
