# Docker / Podman Compose 迁移修复方案（Container Compose Migration）

> 状态：**P0 / P1 / P2 全部已实施（2026-12-01 ~ 2026-12-02）；镜像版本已锁定到最新**
> 依据：`container/` 全目录、`docs/backend/architecture.md`、`docs/roadmap/backend.md`、
> `docs/review/2026.11.4.1.md`、`docs/fix-plan/tasks.md`、`README.md` / `README_CN.md`
> 范围：4 个 Compose 文件、`Dockerfile`、`Dockerfile-only-db`、Podman 启停脚本、容器文档
>
> **本轮新增的三条规约**：① Redis 相关字符统一改为 Valkey（不再提供 Redis 一方接入，
> 旧 `REDIS_*` 仅作兼容别名）；② 所有 Compose 共用统一网络 `verse.net`；③ .NET 层升级为
> “系统服务与 App 集成”的一等公民，必须随容器编排部署。

---

## 1. 现状盘点

| 文件 | 作用 | 当前可用性 |
|---|---|---|
| `container/docker/docker-compose.yaml` | DB + Valkey + 完整 app（自建镜像） | ❌ `config` 直接失败 |
| `container/docker/docker-compose-only-db.yaml` | 仅 DB + Valkey | ⚠️ 可起，有废弃字段 |
| `container/podman/podman-compose.yaml` | DB + Valkey + Go API（`go run .`） | ❌ `config` 失败；且无前端 |
| `container/podman/podman-compose-only-db.yaml` | 仅 DB + Valkey | ⚠️ 可起，有废弃字段 |
| `container/docker/Dockerfile` | 三阶段构建（Go / Node / Nginx 运行时） | ❌ Go 构建阶段路径已失效 |
| `container/docker/Dockerfile-only-db` | 声明 DB-only 镜像 | ❌ 死文件，从未被引用 |
| `container/podman/start.sh` / `stop.sh` | Podman 生命周期封装 | ⚠️ 绕不开 env_file 路径问题 |

### 实测验证结果

```bash
$ JWT_SECRET=testsecret docker compose -f container/docker/docker-compose.yaml config
service "asagity" depends on undefined service "valkey": invalid compose project

$ docker compose -f container/podman/podman-compose.yaml config
warning: the attribute `version` is obsolete, it will be ignored
env file .../container/podman/container/podman/podman.env not found

$ docker compose --project-directory . -f container/podman/podman-compose.yaml config
# 能过，但 ../../:/app 被解析成 /home/YunaAyase（宿主家目录），证明相对路径脆弱
```

---

## 1.5 已实施变更（P0 批次，2026-12-01）

| 变更 | 文件 |
|---|---|
| Compose 服务 `redis` → `valkey`；`VALKEY_ADDR/PASSWORD/PORT` 取代 `REDIS_*` | 4 个 compose 文件、`.env.example`、`container/podman/podman.env` |
| Go 配置优先读 `VALKEY_*`，`REDIS_*` 作为 deprecated 兜底 | `core/src/Verse.Engine/internal/platform/config/config.go` |
| 自愈/CLI 服务名与容器名同步：`up -d postgres valkey`、`asagity_valkey`、ComposeService→`valkey`、状态输出 `valkey` | `database.go`、`runner.go`、`service.go`(+test)、`main.go`、`commands.go` |
| 4 个 compose 全部声明并接入统一网络 `verse.net`（`name: verse.net`） | 4 个 compose 文件 |
| Podman `env_file` 改 `./podman.env`；`asagity` 服务改用与 Docker 相同的 `build:` 镜像，不再 `go run .` | `podman-compose.yaml`、`podman-compose-only-db.yaml` |
| .NET 纳入镜像：新增 SDK 构建阶段、`Verse.Api.dll` 随容器启动、暴露 2050 | `Dockerfile`、`docker-compose.yaml`、`podman-compose.yaml` |
| 补齐环境变量透传：`CORS_ALLOWED_ORIGINS` / `WS_ALLOWED_ORIGINS` / `ADMIN_BOOTSTRAP_PASSWORD` / `VERSE_API_PORT`（生产模式下 Go 引擎强制要求 CORS 白名单） | 两个 full compose |
| 删除全部废弃 `version` 字段 | 3 个 compose 文件（P2-4 提前完成） |
| 修复历史遗留：`chmod` 补 `RUN`、`.env.example` 改为根目录路径、Vite `dist/` 产物路径 | `Dockerfile` |

**本批次验证结果**

```
4 × docker compose config                     ✅ 全部 exit 0，无 warning
go test (config/database/runner/cli/termity)   ✅ 全绿
dotnet publish Verse.Api.csproj -c Release     ✅ 成功
docker build -f container/docker/Dockerfile    ⏳ 后台执行中（完成后回填）
```

> 下文 P0/P1 的描述保留为**问题档案与决策依据**；其中标 ✅ 的条目已按本表实施。
> 注意：P2-1（弱凭据）已收敛——`podman.env` 中 JWT 默认值与 `POSTGRES_PASSWORD` 默认值均已清空，
> 生产模式由引擎强校验 `JWT_SECRET`；部署前必须显式注入两者（见 `podman.env` 注释）。

---

## 1.6 镜像版本锁定（2026-12-01 核对）

| 组件 | 旧值 | 新值 | 来源 |
|---|---|---|---|
| Go | `golang:1.26-alpine` | `golang:1.27.4-alpine` | go.dev Release History：go1.27.4（2026-11-10）为最新稳定版 |
| Node.js | `node:22-alpine` | `node:26-alpine` | nodejs.org Releases：v26.14.0（2026-11-30）为最新 LTS；v27 仍为 Alpha，生产不用 |
| .NET | `10.0-alpine`（保持） | `10.0-alpine`（最新补丁 10.0.15） | dotnet.microsoft.com：11.0 为 STS，项目 `net10.0` + `global.json` 10.0.0 仍锁 LTS，故不跨大版本 |
| PostgreSQL | `postgres:alpine` | `postgres:19.0-alpine3.24` | postgresql.org：19.0（2026-11-19 发布），Docker Hub tag 已确认 active |
| Valkey | `valkey:alpine` | `valkey:9.2.1-alpine` | valkey-io GitHub release 9.2.1（2026-11-26），Docker Hub tag 已确认 active |

> PostgreSQL 19 数据目录不向后兼容。若 `asagity_postgres_data` 卷由更早大版本创建，需先
> `pg_dump`/`pg_upgrade`；此前 `postgres:alpine` 实际也已指向 19.0，正常无需迁移。
>
> .NET 升级到 11.0 需同步改 13 个 csproj 的 `<TargetFramework>net10.0</TargetFramework>`、
> `global.json` 与 SDK/ASP.NET 镜像；本批次经确认选择留在 10.0 LTS。

---

## 2. P0 — 阻断级（先修，否则任何 compose 都起不来）

### P0-1 Docker Compose 服务名不一致（✅ 已修：统一为 `valkey`）

**证据**：`container/docker/docker-compose.yaml:26` 定义服务 `redis`（`container_name: asagity_valkey`），
但 `:72` 写 `depends_on: valkey`，`:57` 写 `REDIS_ADDR: valkey:6379`。Compose v2 把 `depends_on`
的键当服务名校验，所以 `config` 失败；即便绕过，容器网络里也没有 `valkey` 这个 DNS 名。
根因是 `docs/sql/migration.md:5` 只把**镜像**换成 `valkey/valkey`，服务名仍保留 `redis`。

**最终决策（受“Redis→Valkey 统一命名”规约驱动）**：把服务统一改名为 `valkey`，
`REDIS_ADDR` 同步改为 `VALKEY_ADDR: valkey:6379`。这要求同步修改所有按服务名编排的后端代码：
`database.go` 的 `up -d postgres valkey`、`runner/service.go` 的 `ComposeService`、`runner.go`
的 `asagity_valkey` 容器探测、CLI 状态输出。Go 配置侧优先读 `VALKEY_ADDR`，旧 `REDIS_ADDR`
保留为 deprecated 别名，避免存量部署失联。

### P0-2 Podman Compose env_file 路径（✅ 已修）

**证据**：`container/podman/podman-compose.yaml:10-11,37-38,62-63` 写
`env_file: ./container/podman/podman.env`。Compose 规范以**compose 文件所在目录**为 project
directory，于是解析成 `container/podman/container/podman/podman.env`。
`start.sh:61-62` 虽然 `cd ${PROJECT_ROOT}`，但并不会改变 Compose 的 project directory。

**修法**：三处统一改为相对 compose 文件自身的路径：

```diff
-       - ./container/podman/podman.env
+       - ./podman.env
```

后续建议（P1 阶段）：收敛为单一配置源——根 `.env` 为准，`env_file: ../../.env`，并从
`container/README.md:53-57` 删除"把 podman.env 拷到根目录"的指引。过渡期保留 `./podman.env`
更安全（新克隆仓库没有根 `.env`，只有 `.env.example`）。

### P0-3 Dockerfile 的 Go 构建路径已失效（✅ 已修）

**证据**：`container/docker/Dockerfile:10-15` 执行
`COPY core/go.mod core/go.sum ./` 与 `go build .`，但仓库中**不存在** `core/go.mod`。
实际模块为 `core/src/Verse.Engine/go.mod`（`go.sum` 同目录），入口是
`core/src/Verse.Engine/cmd/verse-engine/main.go:13`。

**修法**（替换 Stage 1，`Dockerfile:1-15`）：

```dockerfile
FROM golang:1.26-alpine AS builder-backend
WORKDIR /build/engine

COPY core/src/Verse.Engine/go.mod core/src/Verse.Engine/go.sum ./
RUN go mod download

COPY core/src/Verse.Engine/ ./
RUN CGO_ENABLED=1 GOOS=linux go build -o /out/verse-engine ./cmd/verse-engine
```

Runtime（`:46`）同步改为：

```dockerfile
COPY --from=builder-backend /out/verse-engine /app/backend/verse-engine
```

`start.sh`（`:123`）的 `./asagity-server &` 改为 `./verse-engine &`，healthcheck（`:148`）保持
探测 `:2048/healthz` 不变（新入口同样监听该端口）。

---

## 3. P1 — 功能与架构缺口

### P1-1 Podman 栈无前端且启动命令失效（✅ 方案 A 已实施）

`container/podman/podman-compose.yaml:58-60` 用 `golang:1.23-alpine` + `cd /app && go run .`，
而 `:87` 把 `../../:/app` 挂成仓库根目录——那里没有 go.mod。与 Dockerfile 的 Go 1.26 也不一致。

**决策点（需确认）**：

| 方案 | 做法 | 代价 |
|---|---|---|
| A（推荐） | Podman `asagity` 服务与 Docker 完全一致：`build: { context: ../../, dockerfile: container/docker/Dockerfile }`，去掉 `go run .`、直接复用同一镜像，暴露 2000 + 2048 + 2050 | 两份 compose 真正对齐，消除漂移 |
| B | Podman 只保留 DB + Valkey，前端/后端本地跑（回归文档原叙事） | 改动小，但 `start.sh` 帮助文本要改 |

### P1-2 .NET API 未进入容器（✅ 已实施：升级为系统服务 / App 集成宿主）

后端已是双引擎：Go Engine（`:2048`）与 ASP.NET Core `Verse.Api`（`core/src/Verse.Api/Program.cs:27-32`，
`:2050`）。当前 Dockerfile 只构建 Go server，镜像里没有 .NET，compose 也未暴露 2050。
`global.json:2-4` 要求 SDK 10.0.0。

**修法**：新增 SDK 构建阶段 + aspnet 运行时阶段：

```dockerfile
FROM mcr.microsoft.com/dotnet/sdk:10.0-alpine AS builder-api
WORKDIR /build
COPY global.json ./
COPY core/src/ ./src/
RUN dotnet publish src/Verse.Api/Verse.Api.csproj -c Release -o /out/api

# runtime（复用现有 alpine runtime 或改 FROM mcr.microsoft.com/dotnet/aspnet:10.0-alpine）
COPY --from=builder-api /out/api /app/api
```

`start.sh` 追加 `dotnet /app/api/Verse.Api.dll &`，`EXPOSE` 与 compose `ports` 增加 `2050`。
`.NET` 发布当前未经容器验证，实施时需单独跑一次 `docker build` 确认。

### P1-3 环境变量透传不全（✅ 已实施）

`.env.example:24-31` 声明了 `CORS_ALLOWED_ORIGINS`、`WS_ALLOWED_ORIGINS`、`ADMIN_BOOTSTRAP_PASSWORD`，
两个 compose 的 app 服务都没有透传；`VERSE_API_PORT` 同理；`APP_VERSION` 仅 Docker 有
（`docker-compose.yaml:62`），Podman 缺失（`docs/architecture/versioning.md:46` 已记录）。

**修法**：在 Docker 与 Podman 的 `asagity.environment` 中统一补：

```yaml
      CORS_ALLOWED_ORIGINS: ${CORS_ALLOWED_ORIGINS:-http://localhost:2000,http://127.0.0.1:2000}
      WS_ALLOWED_ORIGINS: ${WS_ALLOWED_ORIGINS:-http://localhost:2000,http://127.0.0.1:2000}
      ADMIN_BOOTSTRAP_PASSWORD: ${ADMIN_BOOTSTRAP_PASSWORD:-}
      VERSE_API_PORT: ${VERSE_API_PORT:-2050}
      APP_VERSION: ${APP_VERSION:-dev}
```

### P1-4 Redis 密码不同步（✅ 已实施：VALKEY_PASSWORD 透传到缓存容器）

Docker 的 `redis` 服务（`:26-43`）没有 `env_file` 也没有 `environment` 传 `REDIS_PASSWORD`，
其 `command` 里的 shell 读不到该变量 → 不启用 `requirepass`；而 app 服务（`:58`）拿到了
`${REDIS_PASSWORD}` → 一旦用户设密码，app 认证失败。Podman 因三个服务都挂了 `env_file` 不受影响。

**修法**：给 Docker 的 `redis` 服务补：

```yaml
    environment:
      REDIS_PASSWORD: ${REDIS_PASSWORD:-}
```

并把 healthcheck 改为用 `REDISCLI_AUTH` 语义，避免空密码时 `-a ""` 的告警：

```yaml
    healthcheck:
      test: ["CMD-SHELL", "REDISCLI_AUTH=\"$$REDIS_PASSWORD\" valkey-cli ping"]
```

---

## 4. P2 — 安全、运维与死代码

| ID | 问题 | 状态 |
|---|---|---|
| P2-1 | 弱凭据明文 | ✅ 已实施：4 个 compose 的 `POSTGRES_PASSWORD` / `JWT_SECRET` 改 `:?`；`.env.example`、`podman.env` 清空默认密码 |
| P2-2 | DB/Valkey 端口裸奔宿主 | ✅ 已实施：端口绑定 `127.0.0.1`，同栈内仍走服务名 `postgres` / `valkey` |
| P2-3 | 容器名与卷名全局固定 | ✅ 已实施：全部加 `${COMPOSE_PROJECT_NAME:-asagity}_` 前缀；README 增加 `down -v` 危险警告 |
| P2-4 | 废弃 `version` 字段 | ✅ 已实施：4 个 compose 均无 `version` |
| P2-5 | 死文件 `Dockerfile-only-db` | ✅ 已实施：文件已删除；`*-only-db.yaml` 保留 |
| P2-6 | 进程管理无 trap/wait | ✅ 已实施：两个 full compose 加 `init: true`；`start.sh` 后台化 Nginx、`wait` 并把 TERM/INT 转发给三个子进程 |
| P2-7 | `container/shared/` 文档占位 | ✅ 已实施：目录说明已从 README 移除 |
| P2-8 | `detectComposeCommand` 回退 v1、服务名写死 | ✅ 已实施：只保留 `docker compose v2`；服务名改 `postgres valkey`，可用 `ASAGITY_COMPOSE_SERVICES` 覆盖 |
| P2-9 | README 叙事矛盾 | ✅ 已实施：中英文 README 改为「Compose 起完整栈」，`versetool` 为独立本地开发路径 |
| P2-10 | 容器文档服务表/配置源 | ✅ 已实施：`container/README.md` 补全 `asagity` 服务、端口、必填变量与单一 `.env` 说明 |

### P2 实施补充（2026-12-02）

* `ASAGITY_COMPOSE_PREFIX` 决定容器名/卷名前缀，默认 `asagity`。没有复用 Compose 自带的
  `COMPOSE_PROJECT_NAME`，因为它会被自动设为 compose 文件所在目录名（`docker` / `podman`），
  会把容器变成 `docker_*` 并破坏 `scripts/appmgr` / `runner.go` 的探测。
* `ASAGITY_COMPOSE_SERVICES`（空格分隔，默认 `postgres valkey`）让 Go 自愈路径不再写死服务名。
* `start.sh` 现在 `wait "$NGINX_PID"`，配合 `init: true` 实现信号转发与进程回收。
* 未引入 `--health-cmd` 重启策略：`restart: unless-stopped` 仅处理容器退出，
  当前 healthcheck 仍用于状态呈现；若需 unhealthy 自动重启，后续接入外部编排或 autoheal 容器。
* 顺带统一了 `scripts/container/*` 中遗留的 Redis 命名与 `cd core && go run .` 提示：
  现在使用 `valkey` 服务/镜像/环境变量与 `cd core/src/Verse.Engine && go run ./cmd/verse-engine`。

---

## 5. 实施顺序

1. **P0-1 / P0-2**：让两个 `config` 命令通过（约 10 行改动，零架构决策）。
2. **P0-3**：修 `Dockerfile` 的 Go 构建路径，先确认 `docker build` 能过 Stage 1。
3. **P1-1**：确认 Podman 拓扑方案 A/B；若选 A，与 P1-2 一起改镜像。
4. **P1-2 / P1-3 / P1-4**：补 .NET、环境变量、Redis 密码。
5. **P2-1 ~ P2-10**：清理 + 文档同步，可与 P1 并行但需在验收前完成。

---

## 6. 验收命令

```bash
# 1) 两个 compose 必须通过静态校验且无 warning
JWT_SECRET=testsecret docker compose -f container/docker/docker-compose.yaml config
docker compose --project-directory container/podman -f container/podman/podman-compose.yaml config

# 2) 镜像构建（含 .NET 阶段）
docker build -f container/docker/Dockerfile -t asagity:local .

# 3) 端到端启动
docker compose -f container/docker/docker-compose.yaml up -d
curl -fsS http://localhost:2000/healthz          # Go Engine
curl -fsS http://localhost:2000/manifest.json    # PWA manifest（上一轮修复产物路径后）
curl -fsS http://localhost:2000/sw.js            # Service Worker

# 4) 数据面
docker compose -f container/docker/docker-compose.yaml exec postgres \
  psql -U asagity -d asagity_db -c '\dt'
```

预期：`config` 无 `undefined service` / `env file not found` / `version obsolete` 报错；
容器 `ps` 中 app 为 healthy；三个 HTTP 探测均 200。

---

## 7. 不在本方案范围

- Web Push / VAPID 后端（PWA 安装不需要，见上一轮 PWA 方案）。
- `core/` 业务模块本身的迁移（见 `docs/migrate/auth-to-dotnet.md`）。
- CI 工作流改造（`.github/workflows/ci.yml`）——本方案只保证本地 `docker build` 可过。

---

## 8. 已知缺陷（2026-12-09 评审发现，待修复）

以下为已确认的功能性问题，本轮仅记录、不修改代码：

1. `container/docker/Dockerfile` Go 构建阶段 `CGO_ENABLED=1` 但未安装 C 编译器（alpine 基础镜像只有 `git make`），`runtime/cgo` 会编译失败；依赖均为纯 Go（modernc/glebarez sqlite），应改 `CGO_ENABLED=0` 或安装 `build-base musl-dev`。
2. 前端构建阶段只复制 `package.json` + `pnpm-lock.yaml`，漏了 `pnpm-workspace.yaml`（含 `allowBuilds`：esbuild / @swc/core / sharp / @parcel/watcher），pnpm 10+ 会拦截依赖构建脚本，导致 esbuild 缺失、`pnpm build` 失败。
3. 仓库无 `.dockerignore`，`COPY web/ ./` 会把宿主机 `node_modules` / `dist` 覆盖进镜像；`core/src/` 的 `obj/bin` 同理，且构建上下文携带 `.git`。
4. `database.go` 的 Compose 自愈路径在仓库根目录执行 `docker compose up -d postgres valkey`，但 compose 文件位于 `container/docker/`，根目录无配置文件，必然失败。
5. `initDatabase.sh` / `.ps1`、`InstallDB.sh` / `.ps1` 生成的 `.env` 使用弱 `JWT_SECRET`（生产模式被 `config.go` 拒绝）且缺 `CORS_ALLOWED_ORIGINS`；脚本在 `container/docker/` 运行 compose 时未导出 `POSTGRES_PASSWORD`（compose 用 `:?` 强校验），"Ready to start" 提示不可信。
6. `README.md` / `README_CN.md` 的快速起步 `cp .env.example .env && docker compose -f container/docker/docker-compose.yaml up -d` 不会读取根目录 `.env`（Compose 的 `-f` 改变搜索路径），且 `.env.example` 中 `POSTGRES_PASSWORD` 为空。
7. `scripts/appmgr/appmgr.go` 与 `runner/runner.go` 硬编码容器名（`postgres` / `asagity_valkey`），`ASAGITY_COMPOSE_PREFIX` 自定义后 stop/logs/status 全部失效。
8. `InstallDB.sh` / `.ps1` 的 Podman 回退使用 `postgres:18.3-alpine3.23`，与四份 compose 及文档的 `postgres:19.0-alpine3.24` 不一致。
9. 次要：`VALKEY_DB` 被写入 `.env.example` 与初始化脚本但 `config.go` 未读取（硬编码 0）；`.env.example` 的 `JWT_SECRET` 占位值 35 字节可通过生产校验但仍属公开占位；Dockerfile 健康检查只探 Go `:2048/healthz`，.NET 崩溃后容器仍 healthy；`start.sh` 的 `export $(cat …|xargs)` 对含空格的值不可靠。
