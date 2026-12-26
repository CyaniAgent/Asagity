# Go 安全扫描修复路线图（Go Security Scan Roadmap）

> 状态：G0/G1/G2 已完成并验证 · 更新 2026-12-27
> 来源：CI `security` job（`.github/workflows/develop-build-check.yml`）红灯复盘
> 范围：`core/src/Verse.Engine`、`core/src/Verse.Cli`、CI security job
> 状态标记：`[x]` 已修复并验证 · `[~]` 进行中 · `[ ]` 待修复
> 关联：Go 依赖漏洞（govulncheck）已随 toolchain `go1.27.5` 与 `golang.org/x/net v0.65.0` 闭环（提交 `11b5153`、`2085c3c`、`1bf12be`）。本文只跟踪 **gosec 静态扫描**与 **CI 门禁结构**。

---

## 1. 复盘结论

按 CI 相同条件实测（`setup-go@v7` 读 `toolchain go1.27.5`、`govulncheck@v1.11.0`、漏洞库 2026-12-16）：

| 模块 | govulncheck | 退出码 |
|---|---|---|
| `Verse.Engine` | `No vulnerabilities found.` | 0 |
| `Verse.Cli`（CI 未覆盖，本地补扫） | `No vulnerabilities found.` | 0 |

**结论：govulncheck 侧无高危、无可达漏洞，上一批 12-08 stdlib 漏洞已全部修复。**

CI `security` job 标红的真实来源是同 job 先行的 **gosec**（`gosec -exclude-dir=pkg ./...`，exit 1）：

| 位置 | 规则 | 严重度 | 代码 |
|---|---|---|---|
| `internal/platform/database/database.go:374` | G204 (CWE-78) | MEDIUM / Confidence HIGH | `exec.Command(rt, "container", "exists", name)` |
| `internal/platform/database/database.go:378` | G204 (CWE-78) | MEDIUM / Confidence HIGH | `exec.Command(rt, "inspect", "-f", "{{.State.Running}}", name)` |
| `internal/platform/database/database.go:382` | G204 (CWE-78) | MEDIUM / Confidence HIGH | `exec.Command(rt, "start", name)` |

实际风险为低（静态误判）：`rt` 是硬编码字面量切片 `{"docker", "podman"}`；`exec.Command` 直接 `execve`、不经过 shell；`name` = 部署变量 `ASAGITY_COMPOSE_PREFIX` + 固定 `_<postgres|valkey>` 后缀，始终是单个 argv 元素。同文件 `:416`、`internal/runtime/runtime.go:164,172` 已有同类 `#nosec G204` 先例，此三处只是漏标。

## 2. 修复步骤

### G0 [x] P0 — gosec 注解收口（CI 立即转绿）

- 按既有规约在三处 `exec.Command` 上一行加 `#nosec G204 -- <理由>`：`rt` 仅来自固定白名单、参数无 shell、容器名由校验通过的前缀 + 固定服务名构成。
- **验收**：`gosec -exclude-dir=pkg ./...`（Verse.Engine）exit 0。

### G1 [x] P1 — 纵深加固

- 抽包级常量切片 `containerRuntimes = []string{"docker", "podman"}`，禁止再用局部字面量。
- 校验 `ASAGITY_COMPOSE_PREFIX`：1–63 字符、首字符为字母/数字、其余仅 `[A-Za-z0-9_-]`；不合规时回退 `"asagity"` 并打 WARNING（对齐 Go 侧 config 告警风格，不回显原值）。
- 新增单测：合法/非法前缀表驱动用例 + `composeProjectName()` 环境变量行为（合法保留、非法与缺失回退默认）。
- **验收**：新增单测通过；现有 `database` 包测试不回归。

### G2 [x] P2 — CI 门禁卫生

- `security` job 拆为 `security-gosec` 与 `security-govulncheck` 两个 job（后者矩阵覆盖 `Verse.Engine` + `Verse.Cli`），失败信号一眼可定位，不再把 gosec 红误认成 govulncheck 红。
- govulncheck 纳入 `Verse.Cli`（两模块均 exit 0）。gosec 纳入 `Verse.Cli` 的前提（零发现）**不成立**：本地实测 CLI 共 50 项（G204 子进程 22、G304 路径 12、G301/G302/G306 权限位 10、G703/G702 污点 3、G115 整数转换 2、G101 硬编码凭据 1），故本轮只拆 job、不加 CLI gosec 门禁；50 项分级处理列为后续项（其中 `internal/runner/runner.go:30` 的 dev 密码与 Engine `seed.go` 同源、已文档化）。
- **验收**：workflow YAML 解析通过；Engine gosec exit 0；两模块 govulncheck exit 0。

## 3. 验证门禁

```bash
export GOTOOLCHAIN=go1.27.5
# Verse.Engine
go build ./... && go vet ./... && go test ./...
gosec -exclude-dir=pkg ./...
govulncheck ./...
# Verse.Cli
go build ./... && go vet ./... && go test ./...
gosec -exclude-dir=pkg ./...
govulncheck ./...
```

## 4. 进度总览

| 阶段 | 条目 | 已修 | 待修 |
|---|---|---|---|
| G0 (P0) | gosec `#nosec` 收口 | 1 | 0 |
| G1 (P1) | 白名单常量 + 前缀校验 + 单测 | 1 | 0 |
| G2 (P2) | CI 拆分 + CLI govulncheck 纳入门禁 | 1 | 0 |
| 后续 | Verse.Cli gosec 50 项分级 | 0 | 1 |

实测（2026-12-27）：Engine gosec `Issues: 0`（Nosec 8→11）；Engine + CLI govulncheck 均 exit 0；Go build/vet/test 全过（见提交说明）。

---

## 5. 相关文档

- [`docs/roadmap/dotnet-security-fix-roadmap.md`](dotnet-security-fix-roadmap.md) — .NET 层同类修复路线图（Phase 0 已完成）
- [`docs/roadmap/container-fix-progress.md`](container-fix-progress.md) — 容器修复进度
- [`.github/workflows/develop-build-check.yml`](../../.github/workflows/develop-build-check.yml) — CI security job
