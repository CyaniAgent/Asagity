# Asagity Container Setup Guide

该目录包含 Asagity 的 Docker / Podman 编排配置。两套编排**共用统一网络 `verse.net`**，
编排内容器通过服务名（`postgres` / `valkey`）互相访问，无需依赖宿主端口映射。

## 目录结构

```
container/
├── docker/
│   ├── Dockerfile              # 多阶段镜像：Go Engine + .NET 服务 + Vite SPA + Nginx
│   ├── docker-compose.yaml     # 全栈：postgres + valkey + asagity
│   └── docker-compose-only-db.yaml
└── podman/
    ├── podman-compose.yaml     # 与 Docker 同拓扑，复用同一 Dockerfile
    ├── podman-compose-only-db.yaml
    ├── podman.env              # Podman 默认环境变量模板
    ├── start.sh
    └── stop.sh
```

## 快速开始

### Docker（全栈）

```bash
# 必填：JWT_SECRET（>=32 字节）与 POSTGRES_PASSWORD；生产还需 CORS_ALLOWED_ORIGINS
export JWT_SECRET="$(openssl rand -hex 32)"
export POSTGRES_PASSWORD="$(openssl rand -hex 24)"
docker compose --env-file container/build.env --env-file .env -f container/docker/docker-compose.yaml up -d --build

# 危险：down -v 会删除命名卷中的数据库与云盘数据，确认备份后再执行
docker compose -f container/docker/docker-compose.yaml down -v
```

### Podman（Linux 推荐）

```bash
cd container/podman && ./start.sh          # 读取项目根 .env 与 container/build.env 后启动
# 或手动（先 source 两个 env 文件，Compose 插值才能看到版本与密钥）：
set -a && . container/build.env && . .env && set +a
podman compose -f container/podman/podman-compose.yaml up -d --build

cd container/podman && ./stop.sh --volumes
```

仅需要数据库时改用 `*-only-db.yaml`（启动脚本 `scripts/container/*`、`versetool db/cache-db`、
`verse doctor` 自愈路径会用到）。`scripts/appmgr` 已弃用，勿再引用。

> **开机自启（rootless Podman）**：compose 已声明 `restart: unless-stopped`，但 rootless
> 容器的重启策略靠用户级 systemd 服务兑现，必须先启用 linger 才会在开机时拉起：
>
> ```bash
> sudo loginctl enable-linger "$USER"   # 一次性；versetool db install podman 检测到未启用时会提示
> loginctl show-user "$USER" -p Linger  # 应输出 Linger=yes
> ```
>
> 未启用 linger 时容器只会在首次登录后恢复。macOS / Windows 的 Podman Desktop
> 由虚拟机托管，不需要 linger。

## 版本统一（`container/build.env`）

所有镜像版本只在 `container/build.env` 定义一次,Docker 与 Podman 通过 `--env-file`
(或先 `source`)读取;Compose 里的 `${...:-默认值}` 与 Dockerfile 的 `ARG` 默认值只是
文件缺失时的兜底,不要再作为日常改版本的地方。

| 变量 | 用途 |
|---|---|
| `GO_BASE_IMAGE` / `NODE_BASE_IMAGE` | Go / Node 构建阶段基础镜像 |
| `DOTNET_SDK_IMAGE` / `DOTNET_ASPNET_IMAGE` | .NET 构建与运行时镜像 |
| `POSTGRES_IMAGE` / `VALKEY_IMAGE` | 运行时数据库与缓存镜像 |

> 镜像站开关(`GOPROXY` / `NPM_REGISTRY` / `ALPINE_MIRROR` / `*_BASE_IMAGE` 的加速前缀)
> 属于环境配置,放根目录 `.env`,由 `scripts/network-reaching-check.sh --print-env` 生成,
> 不要写进 `build.env`。上面的命令把 `build.env` 放前面、`.env` 放后面,因此根 `.env` 中的
> 镜像站值会覆盖 `build.env` 的同名版本值(这正是期望行为)。

## 服务与端口

| 服务 | 镜像/来源 | 容器 DNS 名 | 宿主端口 | 用途 |
|---|---|---|---|---|
| `postgres` | `postgres:19.0-alpine3.24` | `postgres` | 5432 | 主数据库 |
| `valkey` | `valkey:9.2.1-alpine` | `valkey` | 6379 | 缓存 / 队列 / EventBridge（不再提供 Redis 一方接入） |
| `asagity` | 本目录 `Dockerfile` | `asagity` | 2000 / 2048 / 2050 | Nginx SPA / Go Verse Engine / .NET 系统服务与 App 集成 |

容器网络统一为 `verse.net`（Compose 自动创建，显式 `name: verse.net`）。

### 锁定版本（2026-12-12 核对）

| 组件 | 版本 | 依据 |
|---|---|---|
| Go | `1.27.5-alpine` | go.dev 2026-12-08 安全发布：1.27.5 修复 encoding/json GO-2026-7038（CVE-2026-97050）；1.27.0–1.27.4 受影响 |
| Node.js | `26-alpine` | nodejs.org：v26.14.0（2026-11-30）为最新 LTS；v27 仍是 Alpha |
| .NET | `sdk:10.0.116-alpine` / `aspnet:10.0.16-alpine` | dotnet.microsoft.com：10.0.16（2026-12-08 安全发布）修复 JSON/CBOR CPU DoS CVE-2026-128145；项目仍锁 net10.0 |
| PostgreSQL | `19.0-alpine3.24` | postgresql.org：19.0（2026-11-19 发布）为最新大版本 |
| Valkey | `9.2.1-alpine` | valkey-io GitHub release 9.2.1（2026-11-26） |

> 注意：PostgreSQL 大版本升级不能靠替换镜像完成。若卷 `asagity_postgres_data` 由更早
> 大版本（如 15/16）创建，需 `pg_dump`/`pg_upgrade` 迁移；本项目此前用 `postgres:alpine`
> 实际也已解析到 19.0，正常情况下无需额外操作。
Nginx 在同域暴露 `/api/`→Go Engine、`/api-net/`→.NET 服务、`/healthz` 与 `/healthz-api`，
与前端 Vite dev proxy 规则一致。

## 环境变量

复制 `container/podman/podman.env` 到项目根 `.env` 后修改；Docker 用户可直接用根 `.env`
（需通过 `--env-file .env` 或在 shell 中 export，因为 compose 文件位于子目录时不会自动读取根 `.env`）。

| 变量 | 默认 | 说明 |
|---|---|---|
| `JWT_SECRET` | **必填** | 32+ 字节强值；两个 compose 拒绝空值 |
| `POSTGRES_PASSWORD` | **必填** | 两个 compose 拒绝空值；同时作为 `DB_PASSWORD` 注入应用 |
| `VALKEY_ADDR` | `valkey:6379` | 缓存地址；旧 `REDIS_ADDR` 仅作兼容别名 |
| `VALKEY_PASSWORD` | 空 | 同时透传给缓存容器与引擎 |
| `CORS_ALLOWED_ORIGINS` | `http://localhost:2000,...` | 生产模式下 Go 引擎强制要求 |
| `WS_ALLOWED_ORIGINS` | 同 CORS | WebSocket Origin 白名单 |
| `ADMIN_BOOTSTRAP_PASSWORD` | 空 | 首启管理员密码，空则随机生成并打印一次 |
| `VERSE_API_PORT` | `2050` | .NET 系统服务端口 |
| `APP_VERSION` | `dev` | 可用 `scripts/version.sh` 输出注入 |
| `ASAGITY_COMPOSE_PREFIX` | `asagity` | 容器名与命名卷前缀；不要用 `COMPOSE_PROJECT_NAME`（Compose 会自动设为目录名 `docker`/`podman`） |
| `ASAGITY_COMPOSE_SERVICES` | `postgres valkey` | Go 自愈路径 `docker compose up -d` 的服务名，空格分隔 |

## 中国镜像源（构建加速）

`Dockerfile` 支持通过 build args 切换镜像源，默认值全部为官方源。
用仓库根目录脚本探测并注入：

```bash
# 报告 + 生成参数
scripts/network-reaching-check.sh

# 直接构建（只输出可达镜像的 --build-arg）
mapfile -t ARGS < <(scripts/network-reaching-check.sh --print-args)
docker buildx build "${ARGS[@]}" -t asagity:local .

# 写入 .env 后走 compose
scripts/network-reaching-check.sh --print-env >> .env
docker compose --env-file container/build.env --env-file .env -f container/docker/docker-compose.yaml build asagity
```

| 变量 | 官方默认 | 中国镜像 |
|---|---|---|
| `GOPROXY` | `https://proxy.golang.org,direct` | `https://goproxy.cn,direct` |
| `ALPINE_MIRROR` | `https://dl-cdn.alpinelinux.org/alpine` | `https://mirrors.aliyun.com/alpine` |
| `NPM_REGISTRY` | `https://registry.npmjs.org` | `https://registry.npmmirror.com` |
| `NUGET_SOURCE` | `https://api.nuget.org/v3/index.json` | `https://mirrors.huaweicloud.com/repository/nuget/v3/index.json` |
| `GO_BASE_IMAGE` / `NODE_BASE_IMAGE` | `golang:...` / `node:...` | `docker.1ms.run/library/...` |

> .NET SDK/ASP.NET 基础镜像来自 `mcr.microsoft.com`，不属于 Docker Hub，`docker.1ms.run` 无法加速。
> 生产/CI 建议固定官方源并用外部构建缓存，国内镜像主要用于本地开发加速。

## 前置条件

### Podman

```bash
# Linux
sudo apt-get install podman podman-compose
# macOS
brew install podman && podman machine init && podman machine start
```

### Docker

```bash
# Linux
sudo apt-get install docker.io docker-compose-plugin
# macOS/Windows：安装 Docker Desktop
```
