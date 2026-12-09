# 2026-12-09 评审缺陷修复计划（Review Follow-ups）

> 来源：两轮独立子代理审查 —— .NET Auth S5b（会话 `ses_da84e9466ffeGYSEwt0ttZymRm`）
> 与容器/部署配置（会话 `ses_da84e679affeDD5Go9DCcxvJYi`），加上主代理复核。
> 范围：分支 `Dev`，基线提交 `dfef47a` 之后的工作区（`5f4fb1a` / `c308723` / `a4e35e4` / `ef182b6` 已提交）。
>
> **本轮决定：只记录、不修复代码。** 缺陷已写入 `docs/migrate/auth-to-dotnet.md` §11
> 与 `docs/migrate/container-compose.md` §8；本文是**唯一索引**，含未进入那两份清单的次要项。
> 状态标记：`[ ]` 待修复 / `[x]` 已在本轮以文档或注释方式处理（**不等于代码已修**）。
>
> 路径前缀：`<engine>` = `core/src/Verse.Engine/`，`<cli>` = `core/src/Verse.Cli/`，
> `<auth>` = `core/src/Verse.Modules.Verse.Module.Auth/`（注意实现文件在 `core/src/Verse.Modules/Verse.Module.Auth/`），
> `<web>` = `web/`。

---

## 0. 优先级总览

| 级别 | 含义 | 任务 |
| --- | --- | --- |
| **P0** | 镜像构建必失败 / 认证安全或状态机错误，阻断发布 | F-01, F-02, F-03, F-04, F-05, F-06, F-07, F-08 |
| **P1** | 功能不可用或数据不一致，需尽快修 | F-09, F-10, F-11, F-12, F-13, F-14, F-15 |
| **P2** | 次要一致性、可观测性、文档/注释、体验打磨 | F-16 … F-25 |

依赖链：

```
F-05 (邮箱唯一索引) ──> F-06 (挑战按 ID 隔离/指纹绑定) ──> F-07 (冷却重置)
F-08 (refresh 轮换字段) ──> F-14 (会话/设备测试)
F-01/F-02/F-03 (镜像可构建) ──> F-09/F-10 (Compose 路径与凭据) ──> F-11 (README 起步)
F-07 (容器名解析) ──> F-12 (prefix 自定义可用)
```

---

## 1. 容器与部署（P0/P1/P2）

### F-01 [P0] Docker Go 构建阶段 CGO 无编译器
- **证据**：`container/docker/Dockerfile:42` `CGO_ENABLED=1`，但 `:37` 只安装 `git make`；`golang:*-alpine` 无 C 编译器。已本地复现：`CC=/nonexistent CGO_ENABLED=1 go build ./cmd/verse-engine` → `cgo: C compiler not found`。
- **影响**：镜像构建必然失败。依赖均为纯 Go（modernc / glebarez sqlite），CGO 无必要。
- **建议**：改 `CGO_ENABLED=0`；若确需 CGO 则安装 `build-base musl-dev`。二选一并写进 `docs/migrate/docker-build-stages.md`。
- **验收**：`docker build -f container/docker/Dockerfile --target <go-stage> .` 成功。
- **状态**：`[x]`（代码已修；工作区未提交。进度见 `docs/roadmap/container-fix-progress.md`）

### F-02 [P0] 前端构建阶段漏 `pnpm-workspace.yaml`
- **证据**：`container/docker/Dockerfile:78-81` 只 COPY `package.json` + `pnpm-lock.yaml`，而 `web/pnpm-workspace.yaml` 含 `allowBuilds`（esbuild / @swc/core / sharp / @parcel/watcher）。`docs/migrate/docker-build-stages.md:265` 自承此点。
- **影响**：pnpm 10+ 拦截依赖构建脚本 → esbuild 二进制缺失 → `pnpm build`（`tsc && vite build`）失败。
- **建议**：在 `pnpm install` 前 COPY `web/pnpm-workspace.yaml`。
- **验收**：干净构建上下文中 `docker build --target <frontend-stage>` 成功，且产物 `dist/` 含 manifest / sw / icons / offline.html。
- **状态**：`[x]`（代码已修；工作区未提交。进度见 `docs/roadmap/container-fix-progress.md`）

### F-03 [P0] 无 `.dockerignore`，宿主 node_modules 覆盖镜像内安装
- **证据**：`Dockerfile:81` `COPY web/ ./`；仓库根无 `.dockerignore`；`core/src/` 的 `obj/bin` 同理，构建上下文还含 `.git`。
- **影响**：macOS/Windows 宿主的 esbuild/rollup 原生二进制会覆盖 Linux 版本，构建或运行期失败；镜像体积膨胀。
- **建议**：新增根 `.dockerignore`（`.git`、`**/node_modules`、`**/dist`、`**/obj`、`**/bin`、`*.log` 等）。
- **验收**：`docker build` 上下文不含 `node_modules` / `.git`；在 macOS/Windows 宿主上构建成功。
- **状态**：`[x]`（代码已修；工作区未提交。进度见 `docs/roadmap/container-fix-progress.md`）

### F-04 [P1] Engine Compose 自愈路径目录错误
- **证据**：`<engine>/internal/platform/database/database.go:266-280` 的 `findProjectRoot()` 返回含 `container/` 的仓库根；`:330` `cmd.Dir = projectRoot`，但 compose 文件在 `container/docker/`。
- **影响**：`docker compose up -d postgres valkey` 必定报 "no configuration file provided"，自愈逻辑形同虚设。
- **建议**：`cmd.Dir` 指向 `<repo>/container/docker`，并用 `ASAGITY_COMPOSE_PREFIX` 推导服务/容器名（与 F-17 协同）。
- **验收**：删除 DB 容器后触发自愈，容器成功拉起且探针通过。
- **状态**：`[x]`（代码已修；工作区未提交。进度见 `docs/roadmap/container-fix-progress.md`）

### F-05 [P1] DB 初始化脚本生成不可启动的配置
- **证据**：`scripts/container/initDatabase.sh:125` / `.ps1:103` 写 `JWT_SECRET=asagity_secret_miku_39`（`<engine>/internal/platform/config/config.go:55,105-107` 生产拒绝）且不写 `CORS_ALLOWED_ORIGINS`（`:118` 必填）；脚本在 `container/docker/` 执行 compose 但未导出 `POSTGRES_PASSWORD`，而 `docker-compose-only-db.yaml:7` 用 `${POSTGRES_PASSWORD:?…}`。
- **影响**：按脚本指引生成的环境无法启动，"Ready to start Asagity!" 误导。
- **建议**：生成强随机 JWT_SECRET、必填 CORS/WS origins、导出 POSTGRES_PASSWORD；启动前用 `docker compose config` 校验。
- **验收**：在干净环境跑 `initDatabase.sh` 后 `docker compose up -d` 成功、引擎 `/healthz` 200。
- **状态**：`[x]`（代码已修；工作区未提交。进度见 `docs/roadmap/container-fix-progress.md`）

### F-06 [P1] README 快速起步不读根 `.env`
- **证据**：`README.md:70` / `README_CN.md:69` 写 `cp .env.example .env && docker compose -f container/docker/docker-compose.yaml up -d`；`container/README.md:72` 自承 `-f` 改变 `.env` 搜索路径；`.env.example:21` `POSTGRES_PASSWORD=` 为空。
- **影响**：按文档操作必因 `:?` 校验失败。Podman 手动命令同样问题（`start.sh` 自己 source 根 `.env` 幸免）。
- **建议**：命令改 `docker compose --env-file .env -f container/docker/docker-compose.yaml up -d`，或在 `container/docker/` 放 `.env`；示例填占位强密码。
- **验收**：从 README 复制命令在干净 checkout 上一次成功。
- **状态**：`[x]`（代码已修；工作区未提交。进度见 `docs/roadmap/container-fix-progress.md`）

### F-07 [P1] 容器名硬编码破坏 `ASAGITY_COMPOSE_PREFIX`
- **证据（appmgr 已弃用，仅作历史记录）**：`scripts/appmgr/appmgr.go` 曾硬编码 `postgres` / `asagity_valkey`；当前维护路径是 `<cli>/internal/runner/runner.go`，`cfg.Env` 派生容器名并给 compose 传 `-p`。
- **影响**：默认 prefix 下 stop/logs 已失效；自定义 prefix 后全盘失效。
- **建议**：统一用 `docker compose -f … -p "$prefix" stop/logs/ps`，或从 `ASAGITY_COMPOSE_PREFIX` 推导容器名。
- **验收**：默认与自定义 prefix 两种情况下 start/stop/logs/status 全部正确。
- **状态**：`[x]`（代码已修；工作区未提交。进度见 `docs/roadmap/container-fix-progress.md`）

### F-08 [P1] Postgres 版本漂移
- **证据**：`InstallDB.sh:104` / `.ps1:115` 回退到 `postgres:18.3-alpine3.23`；四份 compose 与 `container/README.md:52` 均为 `postgres:19.0-alpine3.24`。
- **影响**：脚本创建的库与 compose 路径主版本不同，数据目录不兼容。
- **建议**：统一 19.0，或显式声明支持的版本范围并加迁移说明。
- **验收**：`grep -rn "postgres:" scripts/container container/*/*.yaml` 版本一致。
- **状态**：`[x]`（代码已修；工作区未提交。进度见 `docs/roadmap/container-fix-progress.md`）

---

## 2. .NET Auth S5b（P0/P1）

### F-09 [P0] `/api/auth/devices` 响应被前端误解析
- **证据**：`<auth>/AuthModule.cs:175` 返回 `ApiResults.Ok(new DeviceListResponse(devices))` → `{ok,data:{devices:[...]}}`；`web/src/components/termity/Termity.tsx:772-774` 取 `data.devices`（未拆 envelope 的 `data` 层）。同文件 `:737-738` 的 `me` 命令已正确拆包络。
- **影响**：设备列表永远显示"无设备"。
- **建议**：`const body = await res.json(); const devices = body.data?.devices ?? []`，并补前端测试。
- **验收**：有设备时 Termity `/devices` 正确列出；无设备时空列表文案正确。
- **状态**：`[ ]`（§11-1）

### F-10 [P0] 冷却期后无法重新验证（永久锁死）
- **证据**：`AuthService.cs:368-375` 检查 `CooldownUntil` 后即因 `AttemptCount >= MaxAttempts` 拒绝；计数只在 `:386-390` 递增，无任何路径清零；`AuthServiceTests.cs:294-312` 未做第 6 次尝试。
- **影响**：5 次失败后 challenge 永久不可用，"15 分钟冷却"只改变错误消息。
- **建议**：冷却到期时重置 `AttemptCount=0` 并清 `CooldownUntil`（或按策略发放新 challenge）；补"冷却后重试成功"用例。
- **验收**：5 次失败 → 等待/推进冷却 → 第 6 次验证成功。
- **状态**：`[ ]`（§11-2）

### F-11 [P0] Refresh 轮换违反数据模型契约
- **证据**：`RefreshTokenStore.cs:113-122` 未写 `replaced_by_token_id`；`AuthService.cs:136-142,395-399` 重签时只 revoke 旧 token 且不传 deviceId，设备链断裂。契约见 `docs/migrate/auth-data-model.md:155` / `auth-to-dotnet.md:183`。
- **影响**：轮换链无法审计、设备会话关联丢失。
- **建议**：轮换时写入 `ReplacedByTokenId` 并保留 deviceId；测试断言两字段。
- **验收**：轮换后旧 token 立即失效，`replaced_by_token_id` 指向新 token，device_id 保持一致。
- **状态**：`[ ]`（§11-3）

### F-12 [P0] `users.email` 无唯一索引
- **证据**：`VerseDbContext.cs:53-54` 仅索引 PubId / Username；`AuthService.cs:176-180,205-221` 只做前置查重；`AuthService.cs:88` 按邮箱解析任意一条。
- **影响**：并发注册可产生重复邮箱，登录行为不确定。
- **建议**：迁移加唯一索引 + 捕获并发冲突转 `REGISTRATION_FAILED`；敏感数据归一化（Trim+Lower）后入库。
- **验收**：并发两请求同邮箱只成功一个；重复邮箱注册返回约定错误码。
- **状态**：`[ ]`（§11-4）

### F-13 [P0] 新设备挑战可绕过且未与指纹绑定
- **证据**：`AuthService.cs:97-114` 缺 `X-Device-Fingerprint` 时**直接签 token**（注释 `:105-107` 承认前端未发头）；`:241-248` 校验时未比对 `challenge.DeviceFingerprint`（创建于 `:327`）。
- **影响**：设备验证可被完全跳过；设备 A 的 challenge 可用于信任设备 B。
- **建议**：明确产品策略（是否强制新设备挑战）；强制后校验指纹一致性；前端补全请求头与验证 UI。设计争议见 `auth-to-dotnet.md` §6.2 / §8.2。
- **验收**：无头请求不签 token；指纹不匹配的 challenge 被拒。
- **状态**：`[ ]`（§11-5，**待产品拍板**）

### F-14 [P1] 时序侧信道（账号枚举）
- **证据**：`AuthService.cs:92` 未知用户短路，跳过 210k 轮 PBKDF2；虽错误文案统一（`:91`），响应时间可区分。
- **影响**：攻击者可枚举已注册账号。
- **建议**：未知用户用固定 dummy hash 走一次 `PasswordHasher.Verify`。
- **验收**：已知/未知用户登录请求耗时差异在阈值内。
- **状态**：`[ ]`（§11-6）

### F-15 [P1] SMTP 失败泄露内部错误且挑战 stranded
- **证据**：`AuthService.cs:339-340` 先入库 challenge 再发信；MailKit 抛错时 `<auth>/AuthModule.cs:88` 等返回 `Fail(401, LOGIN_FAILED, ex.Message)`；无重发端点。
- **影响**：未认证调用方看到原始 SMTP 错误；用户收不到验证码且无法重试。
- **建议**：发信失败返回通用文案 + 记录服务端日志；提供限流重发端点。
- **验收**：SMTP 不可用时响应不含异常原文；重发端点按 `resend_available_at` 限流。
- **状态**：`[ ]`（§11-7）

---

## 3. Auth 次要项与测试缺口（P1/P2）

### F-16 [P1] 未接线 / 未填充字段
- `SendLoginVerificationEmailAsync`（`AuthService.cs:274-286`）未接线；`resend_available_at` 从未设置或检查；`AuthDevice.IpAddress` / `UserAgent`（`:251-257`）未填充但 `DeviceResponse.IpAddress`（`:294`）暴露该字段。
- **验收**：新设备挑战发信路径可用；设备列表含审计字段。
- **状态**：`[ ]`（§11-8）

### F-17 [P1] Auth 测试未覆盖验收清单
- `AuthServiceTests.cs:256-378` 缺：过期、已验证、purpose 不符、冷却真实阻断、并发按 ID 隔离、指纹不符、`SendLoginVerificationEmailAsync`、设备清理计数、`202` 映射。
- **验收**：逐条对照 `auth-to-dotnet.md` §9 清单补齐；测试数随新增用例更新（§2 表已写 18 方法 / 21 用例）。
- **状态**：`[ ]`（§11-9）

### F-18 [P2] Auth 事件未发出
- 注册 / 登录 / 刷新事件（`user.registered` / `auth.login` / `auth.refresh`）仍未发出，经 Valkey Pub/Sub 桥接 Go EventBus 或 outbox 表（见 `auth-to-dotnet.md` §6.5）。
- **状态**：`[ ]`（§11-10，长期已知缺口）

### F-19 [P2] 通用异常文案模式
- `<auth>/AuthModule.cs:88,104,120,134,149,164,178` 将 `ex.Message` 直接返回给调用方，为既有模式，F-15 使其在新邮件路径上暴露。统一改为 `ApiResults.From(ex)` 或通用文案。
- **状态**：`[ ]`

---

## 4. 容器次要项与文档一致性（P2）

### F-20 [P2] `VALKEY_DB` 死配置
- `.env.example:16` 与两份 initDatabase 写入 `VALKEY_DB`，但 `<engine>/internal/platform/config/config.go:71` 硬编码 `RedisDB: 0`，无读取逻辑。
- **建议**：实现读取或删除该项。状态：`[ ]`

### F-21 [P2] 弱 `JWT_SECRET` 占位值
- `.env.example:25` `JWT_SECRET=changeme-please-set-a-strong-secret` 长度 35 字节，可通过 `config.go:113` 校验但属公开占位；`weakSecrets` 仅屏蔽两个已知值。
- **建议**：占位值改为明显无效格式（如含 `REPLACE_ME`）并在生产校验中拒绝。状态：`[ ]`

### F-22 [P2] 健康检查与进程监管不足
- `container/docker/Dockerfile:235` 只探 Go `:2048/healthz`，.NET 崩溃后容器仍 healthy（`/healthz-api` 已存在 `:173`）；`start.sh` 只 `wait "$NGINX_PID"`，engine/API 死亡不会重启容器。
- **建议**：健康检查覆盖两个端点；进程监管改为等待任一关键子进程退出。状态：`[ ]`

### F-23 [P2] `start.sh` env 导入对空格不可靠
- `Dockerfile:194` `export $(cat .env | grep -v '^#' | xargs)` 对 `ASAGITY_COMPOSE_SERVICES=postgres valkey` 这类值会拆错。默认镜像只复制 `.env.example` 故暂未触发；改用 `set -a; . ./.env; set +a`。状态：`[ ]`

### F-24 [P2] Podman 辅助脚本陈旧文案（appmgr 已弃用，不计入）
- `container/podman/start.sh:4,95-96`、`stop.sh:4` 仍写 "Redis" 与 `cd core && go run .`（现已全栈 compose + `core/src/Verse.Engine`）。另外 `container/podman/{start,stop}.sh` 权限为 `100644`，README 中 `./start.sh` 会失败（既有问题）。`scripts/appmgr` 已弃用，其文案不再计入本项。
- **状态**：`[ ]`

### F-25 [P2] Valkey 健康检查警告
- compose 中 `valkey-cli -a "${VALKEY_PASSWORD:-}" ping` 空密码时输出警告；可用 `REDISCLI_AUTH` 环境变量（迁移文档 P1-4 曾提出但未实现）。纯体验问题。状态：`[ ]`

---

## 5. 本轮已以文档/注释处理（非代码修复）

> 以下只表示**表述已更正**，对应代码缺陷仍在上面任务中。

- [x] `docs/migrate/auth-to-dotnet.md`：状态从"S5b 待实施"改为"主体已实施 + 缺口"，单测数 13 → 18 方法 / 21 用例，§2 表格（邮箱/设备/会话/devices）按实际实现改写，切流守则改为"全 10 条路径已切 .NET；路由可达 ≠ 功能完成"。
- [x] `docs/migrate/auth-data-model.md`：状态从"实现待排期"改为"已实施（四表 + migration）"。
- [x] `docs/migrate/container-compose.md`：弱凭据条目更新为"JWT / POSTGRES_PASSWORD 默认值均已清空"，并新增 §8 缺陷清单。
- [x] `docs/migrate/docker-build-stages.md`：更正 `GOTOOLCHAIN=local` 的理由（Go 只下载更高版本工具链），并注明 CGO / pnpm-workspace 两处构建阻断。
- [x] `<auth>/RefreshTokenStore.cs`、`Dtos.cs`、`<tests>/AuthServiceTests.cs`：过时注释（"单副本默认"/"6 位数字"/"仅用户名密码测试"）更正。
- [x] `<web>/src/lib/backend.ts`：注释改为"所有 /api/auth/* 由 .NET 独占，10 条路径均在集合中"。
- [x] `<web>/src/styles/globals.css`：`.playground-flavor` 的 `contrast-color()` 按 modern-web-guidance 包进 `@supports`，静态 fallback 留在外面（指南合规，非功能缺陷）。

---

## 6. 验收总纲

每完成一项任务：
1. 按任务"验收"栏执行；涉及后端的跑三端门禁 —— Go `go build/vet/test`（CLI + Engine）、.NET `dotnet build/test`、Web `pnpm exec tsc --noEmit && pnpm test && pnpm build`。
2. 涉及主题产物时跑 `pnpm theme:build` 并检查 dist 漂移（HEAD 曾出现 package.json 0.7.19 / dist 0.7.17 的漂移，已在本轮重生成）；`go mod tidy` 后必须 `git diff --exit-code -- go.mod go.sum`。
3. 每个修复独立提交，English Conventional Commit，commit body 引用 `F-xx` 编号与本文路径。
4. 修完后把本文对应条目标记为 `[x]` 并补上提交哈希；**只有代码真正修复才能标记 `[x]`**，文档/注释更正不算。
