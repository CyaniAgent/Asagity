# .NET 层安全修复路线图（.NET Security Fix Roadmap）

> 状态：Phase 0 已完成并验证 · 更新 2026-12-12
> 来源：`CVE-2026-128145` / `GHSA-jhxf-6qff-p2jg`（NuGet `NU1903` High）审计 +
> [`docs/fix-plan/2026-12-09-review-followups.md`](../fix-plan/2026-12-09-review-followups.md) §2–3
> 范围：`core/src` 的 .NET 栈（Api / Modules / Data / Shared / Tests）、CI（`.github/workflows/develop-build-check.yml`）、容器（`container/`）
> 状态标记：`[x]` 已修复并验证 · `[~]` 进行中 · `[ ]` 待修复
> 关联：Go 侧同类 JSON DoS（`GO-2026-7038`）已随 toolchain `go1.26.12` / 容器 `golang:1.27.5` 处理（提交 `11b5153`、`2085c3c`）。本文只跟踪 .NET 层及其基础设施。

---

## 1. 漏洞清单

### Phase 0 — 阻断级（依赖 + 运行时 + 凭证）

| 编号 | 问题 | 等级 | 证据 |
|---|---|---|---|
| S0-01 | `Microsoft.Bcl.Cryptography 10.0.2`（由 `Microsoft.IdentityModel.Tokens 8.23.0` 传递引入）触发 `NU1903`；即使 `System.IdentityModel.Tokens.Jwt` 已升 8.25.0，仍解析到 10.0.2 | **High** | `dotnet list package --vulnerable --include-transitive`；`project.assets.json` 的 `Microsoft.IdentityModel.Tokens/8.23.0 → Microsoft.Bcl.Cryptography 10.0.2` |
| S0-02 | 运行时 `10.0.14`（`10.0.0–10.0.15` 均受影响）；CI `setup-dotnet@v6` 用 `10.0.x` + `global.json` 浮动，不能保证修复版 | **High** | `dotnet --list-runtimes`；workflow `dotnet-version: '10.0.x'` |
| S0-03 | 容器 `DOTNET_ASPNET_IMAGE=mcr.microsoft.com/dotnet/aspnet:10.0-alpine` 浮动 tag，可能解析到受影响 runtime | **High** | `container/build.env`、`Dockerfile`、两份 compose |
| S0-04 | `JwtSecrets.DefaultSecret = "asagity_secret_miku_39"` 硬编码且 .NET 侧无生产校验；Go 侧有 `weakSecrets` + ≥32 字节拒绝，双栈水位不对称 → 可伪造 `grp=admin` token | **Critical** | `Verse.Shared/JwtSecrets.cs:13-27`；对比 `config.go:54,104-114` |

### Phase 1 — 应用级 P0/P1（来自 fix-plan §2–3，代码逐条核实仍未修）

| 编号 | 问题 | 证据位置 |
|---|---|---|
| F-10 | 验证码 5 次失败后 `AttemptCount` 无清零，冷却期后永久锁死 | `AuthService.cs:368-375, 386-390` |
| F-11 | refresh 轮换只 `Revoke`，不写 `replaced_by_token_id`、不传 `deviceId` | `AuthService.cs:136-142`；`RefreshTokenStore.cs:144-160` |
| F-12 | `users.email` 无唯一索引，并发注册可重复 | `VerseDbContext.cs:53-54` |
| F-13 | 无 `X-Device-Fingerprint` 头 → 直接签 token，新设备挑战可绕过 | `AuthService.cs:97-125` |
| F-14 | 未知用户短路跳过 PBKDF2，账号枚举时序侧信道 | `AuthService.cs:92` |
| F-15 / F-19 | 10 处 `catch (Exception ex) => Fail(..., ex.Message)`，内部错误原文泄露给未认证调用方 | `AuthModule.cs:43,52,66,88,104,120,134,149,164,178` |
| F-16 / F-17 | `resend_available_at` / IP / UserAgent 未填充；Auth 测试未覆盖验收清单 | `AuthService.cs`、`AuthServiceTests.cs` |

### Phase 2 — 加固（P2）

| 编号 | 问题 |
|---|---|
| P2-01 | 缺安全响应头中间件（`X-Content-Type-Options`、`X-Frame-Options`、CSP） |
| P2-02 | .NET 侧无显式 CORS 白名单（Go 侧已有 `CORS_ALLOWED_ORIGINS`） |
| P2-03 | 无限流中间件；现有 `RATE_LIMITED` 只是业务错误码。限流必须用 `Connection.RemoteIpAddress`，**不得直接信任 `X-Forwarded-For`** |
| P2-04 | `JwtMiddleware` 未校验 issuer/audience（自签 token 当前可接受，需显式记录决策或补校验） |

---

## 2. Phase 0 — 阻断级修复步骤（本轮执行）

### S0-01 [x] 钉死 `Microsoft.Bcl.Cryptography 10.0.16`

- 在受影响且直接参与 token 链的项目加显式 `PackageReference`（直接引用优先于传递解析）：
  - `core/src/Verse.Api/Verse.Api.csproj`
  - `core/src/Verse.Modules/Verse.Module.Auth/Verse.Module.Auth.csproj`
  - `core/src/Verse.Tests/Verse.Tests.csproj`
- **验收**：`dotnet list Verse.slnx package --vulnerable --include-transitive` 不再出现 `NU1903` / `GHSA-jhxf-6qff-p2jg`；`project.assets.json` 解析到 `10.0.16`。

### S0-02 [x] CI 钉到含 runtime 10.0.16 的 SDK

- `.github/workflows/develop-build-check.yml` 的 `dotnet` job：`dotnet-version: '10.0.x'` → `'10.0.116'`，注释说明 10.0.116 内含 runtime 10.0.16（CVE-2026-128145 修复版）。
- **验收**：CI 日志显示 SDK 10.0.116 / runtime 10.0.16；`dotnet build Verse.slnx` 与 `dotnet test Verse.slnx --no-build` 通过。

### S0-03 [x] 容器运行时镜像钉到 10.0.16

- 四处默认值 `mcr.microsoft.com/dotnet/aspnet:10.0-alpine` → `...:10.0.16-alpine`：
  `container/build.env`、`container/docker/Dockerfile`、`container/docker/docker-compose.yaml`、`container/podman/podman-compose.yaml`
- 同步 `container/README.md` 锁定版本表。
- **验收**：`grep -rn 'aspnet:10.0-alpine' container/` 无残留；构建阶段 SDK 镜像也确认 ≥10.0.16（若浮动则一并钉）。

### S0-04 [x] JWT 默认密钥收口（双栈一致）

- `Verse.Shared/JwtSecrets.cs`：生产模式（`ASAGITY_MODE=production`）拒绝默认密钥与长度 < 32 的 secret；dev 模式保留回退但打 Warning。增加可注入 `mode` 的重载以便单测。
- `.env.example`：`JWT_SECRET` 占位改为含 `REPLACE_ME` 的明显无效格式。
- Go 侧 `internal/platform/config/config.go`：弱 secret 判断扩展为"含 `REPLACE_ME`"也拒绝，避免占位值在生产被当作合法密钥。
- **验收**：生产模式缺/弱/`REPLACE_ME` secret 启动失败；dev 行为不变；现有 Auth 测试全过。

---

## 3. Phase 1 — 应用级 P0/P1（Phase 0 完成后启动）

按 F-10 → F-11 → F-12 → F-13 → F-14 → F-15/F-19 顺序，每项独立提交并附回归测试：

- 冷却到期重置 `AttemptCount` / 清 `CooldownUntil`（验收：5 次失败 → 冷却结束 → 第 6 次成功）。
- 轮换写 `ReplacedByTokenId` 并保留 `deviceId`（验收：旧 token 立废、链可审计）。
- 新增邮箱唯一索引 EF migration（验收：并发同邮箱只成功一个）。
- 强制设备指纹头并校验 challenge 指纹绑定（F-13 需产品拍板后实施）。
- 未知用户名走固定 dummy hash（验收：登录耗时差不泄露账号存在性）。
- 除非预期失败，错误响应统一通用文案 + 服务端日志（F-15/F-19）。

## 4. Phase 2 — 加固

安全响应头中间件、显式 CORS 白名单、基于真实 remote address 的限流、补齐 Auth 测试矩阵（F-17）、`JwtMiddleware` issuer 决策。

## 5. 验证门禁

每完成一项，至少执行：

```bash
dotnet list Verse.slnx package --vulnerable --include-transitive   # 零 High
dotnet build Verse.slnx --nologo
dotnet test Verse.slnx --no-build --nologo
grep -rn 'aspnet:10.0-alpine' container/                            # 零残留
```

## 6. 进度总览

| 阶段 | 条目 | 已修 | 待修 |
|---|---|---|---|
| Phase 0 | S0-01 – S0-04 | 4 | 0 |

Phase 0 实测（2026-12-12）：`dotnet build Verse.slnx` 0 warning / 0 error；
`dotnet test` 79 passed；NuGet audit `NU1903` 归零（解析到 `Bcl.Cryptography 10.0.16`）；
Go `build / vet / test` 全过（含 `isWeakSecret` 双栈对称测试）。
| Phase 1 | F-10 – F-19 | 0 | 8 |
| Phase 2 | P2-01 – P2-04 | 0 | 4 |

---

## 7. 相关文档

- [`docs/fix-plan/2026-12-09-review-followups.md`](../fix-plan/2026-12-09-review-followups.md) — 缺陷原文与验收标准
- [`docs/migrate/auth-to-dotnet.md`](../migrate/auth-to-dotnet.md) — Auth 迁移与 §11 缺口
- [`docs/migrate/auth-data-model.md`](../migrate/auth-data-model.md) — 凭证隔离红线
- [`docs/roadmap/container-fix-progress.md`](container-fix-progress.md) — 容器修复进度（Go 基础镜像已升 1.27.5）
