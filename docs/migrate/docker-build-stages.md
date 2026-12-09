# Docker 构建阶段拆分与并行化方案（Build Stages Migration）

> 状态：**阶段拆分方案待实施；中国镜像源支持已实施；P0 构建阻断已修复**（2026-12-09）
> 已实施：`scripts/network-reaching-check.sh`、Dockerfile 镜像参数、Compose build args、
> `.env.example` 示例、versetool `runner.go` 的 Valkey 命名修正（`scripts/appmgr` 已弃用）；
> `CGO_ENABLED=0`、`pnpm-workspace.yaml`、根 `.dockerignore`（进度见 `docs/roadmap/container-fix-progress.md`）。
> 依据：当前 `container/docker/Dockerfile`、`core/src/Verse.slnx`、`web/package.json`、
> `docs/architecture/tech-stack-audit.md`，以及 Docker / .NET / pnpm 官方文档（见 §2）
> 目标：把现有 4 阶段构建拆成可单独 `--target`、可并行、缓存友好的阶段 DAG。
>
> **事实更正（2026-12-09）**：正文多处称 `GOTOOLCHAIN=local` 用来「避免下载旧工具链」，
> 这个理由不成立——Go 只在所需版本**高于**本地版本时才下载新工具链，镜像自带的
> 1.27.4 不会去拉 `toolchain go1.26.11`。保留该变量无害，但不应据此推断存在下载风险。
> 另：Go 阶段 `CGO_ENABLED=1`、前端缺 `pnpm-workspace.yaml`、无 `.dockerignore` 三处阻断
> 已按 F-01/F-02/F-03 修复（2026-12-09）。

---

## 1. 命名映射（用户要求 → 本方案）

| 用户命名 | 本方案阶段名 | 职责 |
|---|---|---|
| 后端/服务端构建 | `server-builder` | 汇总后端全部产物（引擎 + .NET 服务 + API），供 runtime 一次性 COPY |
| ├ Go 核心服务构建 | `engine-builder` | 编译 Go Verse Engine（eventbus / ws / search / federation / queue / cache / mode） |
| ├ .NET 服务模块与 App 环境 | `service-builder` | 还原并编译 `Verse.Shared` / `Verse.Data` / 9 个 `Verse.Modules` / `Verse.Cli` 相关程序集 |
| └ API 层构建 | `api-builder` | 发布 `Verse.Api`（公共 REST 入口、中间件、包络、模块装配）为可运行产物 |
| 前端界面构建 | `interface-builder` | 汇总前端产物，内部再拆 deps / theme / typecheck / test / build |
| 运行时环境 | `runtime` | ASP.NET Alpine + Nginx，只接收产物，不装构建工具 |

当前状态：`Dockerfile` 只有 `builder-backend` / `builder-api` / `builder-frontend` / `runtime`
四个阶段，且后端 Go 与 .NET 串行书写、无缓存挂载；根 `.dockerignore` 已在 2026-12-09 补齐。

---

## 2. 调研结论（官方文档要点）

| 来源 | 关键规则 |
|---|---|
| [Docker: Multi-stage builds](https://docs.docker.com/build/building/multi-stage/) | 用 `AS <name>` 命名阶段；BuildKit **只构建目标阶段依赖的阶段**，`--target` 可停在中途（legacy builder 会构建全部前置阶段）；`FROM <前阶段>` 可复用阶段；`COPY --from=<image>` 可跨镜像取文件 |
| [Docker: Optimize cache usage](https://docs.docker.com/build/cache/optimize/) | 先 COPY 依赖清单再装依赖、后 COPY 源码；用 `RUN --mount=type=cache` 持久化 Go/NuGet/npm/pnpm 包缓存；用 `RUN --mount=type=bind` 避免把源码写入缓存层；用 `.dockerignore` 缩小上下文；CI 用 `--cache-from/--cache-to` 外部缓存 |
| [Docker: buildx build 参考](https://docs.docker.com/reference/cli/docker/buildx/build/) | `--target` 选阶段；`--call=targets` 列出所有阶段；`--call=outline` 列出目标可用的 ARG；`--no-cache-filter=stage1,stage2` 只让指定阶段跳过缓存；`--build-context name=path` 可注入额外上下文；`--platform` 多架构 |
| [Microsoft: Containerize a .NET app](https://learn.microsoft.com/en-us/dotnet/core/docker/build-container) | 先 `dotnet restore` 独立成层，再 `dotnet publish -o out`；运行时镜像 tag 必须与 TFM 对应（本项目 `net10.0` → `10.0-alpine`）；建议镜像引用带 digest；可用 `ENTRYPOINT ["dotnet","App.dll"]` |
| [pnpm: Working with Docker](https://pnpm.io/docker) | 用 BuildKit cache mount 共享 pnpm store（不要把预热的 store 烤进镜像层）；`pnpm-workspace.yaml` 必须在 install 前 COPY；CI 可用 `pnpm fetch` + `pnpm install --offline`；多项目 monorepo 可用 `pnpm deploy --prod` |

补充事实（来自本仓库）：

* `core/src/Verse.slnx` 含 13 个项目：`Verse.Api`、`Verse.Data`、`Verse.Shared`、`Verse.Tests` + 9 个模块。
* `Verse.Api.csproj:26-38` 通过 `ProjectReference` 引用全部 9 个模块 + Shared + Data —— **.NET 模块与 API 是同一次编译图，不是独立可部署二进制**。
* `core/src/Verse.Engine/go.mod:3,9` 钉 `go 1.26.1` + `toolchain go1.26.11`；镜像已升到 1.27.4，需用 `GOTOOLCHAIN=local` 避免运行时再下载旧工具链。
* `web/package.json:8` 的 `build` = `tsc --noEmit && node scripts/buildx.mjs build`；`:16-17` 还有 `theme:palette` / `theme:build`，主题 CSS 已提交在 `web/src/theme/yukinoshita-glacier/dist/`。
* 仓库根目录 `.dockerignore` 已补齐（2026-12-09），排除 `.git`、`**/node_modules`、`**/obj`、
  `**/bin`、`web/dist`；注意不能用 `**/dist`，源码内 `web/src/theme/.../dist/` 被主入口直接 import。
* 镜像版本统一到 `container/build.env`（2026-12-09，方案 A）：Docker/Podman 通过 `--env-file`
  读取；Dockerfile 的 `ARG` 默认值与 Compose 的 `${...:-默认}` 只是文件缺失时的兜底，
  不再是日常改版本的地方。镜像站覆盖仍来自根 `.env`（`network-reaching-check.sh --print-env`）。

---

## 3. 构建依赖图（DAG）

```mermaid
flowchart LR
  GB[go-base<br/>golang:1.27.4-alpine + git/make] --> ED[engine-deps<br/>go mod download]
  ED --> EB[engine-builder<br/>go build → /out/verse-engine]
  EB --> ET[engine-test<br/>go test ./...]
  ED --> ET

  DB[dotnet-base<br/>sdk:10.0-alpine] --> SD[service-deps<br/>dotnet restore]
  SD --> SB[service-builder<br/>dotnet build → /out/service]
  SB --> AB[api-builder<br/>dotnet publish → /out/api]
  SD --> AB

  NB[node-base<br/>node:26-alpine + pnpm] --> ID[interface-deps<br/>pnpm install --frozen-lockfile]
  ID --> IT[interface-theme<br/>pnpm theme:build (可选)]
  ID --> IC[interface-typecheck<br/>tsc --noEmit]
  ID --> IX[interface-test<br/>vitest]
  IT --> IB[interface-builder<br/>vite build → /out/interface]
  IC --> IB
  IX --> IB

  EB --> SERVER[server-builder<br/>汇总 /out/server]
  AB --> SERVER
  SERVER --> RT[runtime-base<br/>ASP.NET Alpine + Nginx 配置]
  IB --> RT
  RT --> R[runtime<br/>COPY 产物 + start.sh]
```

**并行机会**：三条根链（`go-base` / `dotnet-base` / `node-base`）互不依赖，BuildKit 自动并行；
`interface-typecheck`、`interface-test`、`interface-builder` 同依赖 `interface-deps`，可并行；
`engine-test` 与 `api-builder` 可并行。串行只发生在真实数据依赖处。

---

## 4. 阶段清单

| 阶段 | 依赖 | 输出 | 默认构建 | 说明 |
|---|---|---|---|---|
| `go-base` | — | 工具镜像 | 是 | `ARG GO_VERSION=1.27.4` |
| `engine-deps` | go-base | 模块缓存 | 是 | 只 COPY `go.mod`/`go.sum` |
| `engine-builder` | engine-deps | `/out/verse-engine` | 是 | bind mount 源码 |
| `engine-test` | engine-deps | 测试结果 | **否** | 仅 `--target engine-test` 时跑 |
| `dotnet-base` | — | SDK 镜像 | 是 | `ARG DOTNET_VERSION=10.0` |
| `service-deps` | dotnet-base | NuGet 缓存 | 是 | 只 COPY `*.csproj` + `global.json` + `Directory.Build.props` |
| `service-builder` | service-deps | `/out/service` | 是 | 编译模块图，验证 .NET 层 |
| `api-builder` | service-deps | `/out/api` | 是 | `dotnet publish`，可运行产物 |
| `server-builder` | engine-builder + api-builder | `/out/server` | 是 | 仅 COPY 汇总，不编译 |
| `node-base` | — | pnpm 镜像 | 是 | `ARG NODE_VERSION=26` |
| `interface-deps` | node-base | `node_modules` | 是 | cache mount 存 pnpm store |
| `interface-theme` | interface-deps | 生成 CSS | 是* | CSS 已入库，可降级为可选 |
| `interface-typecheck` | interface-deps | — | 否 | tsc 只检查 |
| `interface-test` | interface-deps | — | 否 | vitest |
| `interface-builder` | interface-deps(+theme) | `/out/interface` | 是 | Vite 产物 |
| `interface`（可选汇总） | interface-builder | `/out/web` | 否 | 便于 `--target interface` |
| `runtime-base` | — | 基础运行时 | 是 | Nginx 配置 / `start.sh` |
| `runtime` | server-builder + interface-builder + runtime-base | 最终镜像 | 是 | 默认目标 |

\* 若主题 CSS 已提交且不改主题配置，可把 `interface-theme` 从默认链中摘出，进一步减少构建时间。

---

## 5. 关键实现草案

> 以下为方案片段，非本轮落地代码。实施时再写入 `container/docker/Dockerfile`。

### 5.1 顶部指令与阶段文档串

```dockerfile
# syntax=docker/dockerfile:1.10
ARG GO_VERSION=1.27.4
ARG NODE_VERSION=26
ARG DOTNET_VERSION=10.0

# go-base is the shared Go toolchain stage for Verse Engine builds
FROM golang:${GO_VERSION}-alpine AS go-base
RUN apk add --no-cache git make
```

阶段名前一行注释会成为 `--call=targets` / `--call=outline` 的描述，便于 CI 发现可用目标。

### 5.2 Go 链

```dockerfile
FROM go-base AS engine-deps
WORKDIR /src/engine
COPY core/src/Verse.Engine/go.mod core/src/Verse.Engine/go.sum ./
RUN --mount=type=cache,target=/go/pkg/mod \
    --mount=type=cache,target=/root/.cache/go-build \
    GOTOOLCHAIN=local go mod download

FROM go-base AS engine-builder
WORKDIR /src/engine
RUN --mount=type=bind,source=core/src/Verse.Engine,target=/src/engine \
    --mount=type=cache,target=/go/pkg/mod \
    --mount=type=cache,target=/root/.cache/go-build \
    GOTOOLCHAIN=local CGO_ENABLED=0 GOOS=linux \
    go build -o /out/verse-engine ./cmd/verse-engine
```

要点：`GOTOOLCHAIN=local` 强制使用镜像自带 1.27.4，避免 go.mod 的 `toolchain go1.26.11`
触发二次下载；源码用 bind mount，输出写到 `/out`（挂载只读，不能写回挂载点）。

### 5.3 .NET 链

```dockerfile
FROM mcr.microsoft.com/dotnet/sdk:${DOTNET_VERSION}-alpine AS dotnet-base

FROM dotnet-base AS service-deps
WORKDIR /src
COPY global.json ./
COPY core/src/Directory.Build.props ./core/src/
COPY core/src/Verse.Shared/Verse.Shared.csproj ./core/src/Verse.Shared/
COPY core/src/Verse.Data/Verse.Data.csproj ./core/src/Verse.Data/
COPY core/src/Verse.Modules/ ./core/src/Verse.Modules/   # 只含 csproj 时用更精确的多条 COPY
RUN --mount=type=cache,target=/root/.nuget/packages \
    dotnet restore core/src/Verse.Api/Verse.Api.csproj

FROM dotnet-base AS service-builder
WORKDIR /src
RUN --mount=type=bind,source=core/src,target=/src/core/src \
    --mount=type=bind,source=global.json,target=/src/global.json \
    --mount=type=cache,target=/root/.nuget/packages \
    dotnet build core/src/Verse.Api/Verse.Api.csproj -c Release --no-restore -o /out/service

FROM dotnet-base AS api-builder
WORKDIR /src
RUN --mount=type=bind,source=core/src,target=/src/core/src \
    --mount=type=bind,source=global.json,target=/src/global.json \
    --mount=type=cache,target=/root/.nuget/packages \
    dotnet publish core/src/Verse.Api/Verse.Api.csproj -c Release --no-restore -o /out/api
```

要点：`dotnet restore` 独立成层，只在 csproj 变化时失效；`service-builder` 与 `api-builder`
都 `--no-restore`；NuGet 包走 cache mount。注意 `PublishReadyToRun=true`（`Verse.Api.csproj:19`）
在 alpine 上可能需要显式 RID（如 `linux-musl-x64`），实施时用 `dotnet publish -r linux-musl-x64
--self-contained false` 验证，否则 R2R 可能被忽略或报错。

### 5.4 前端链

```dockerfile
FROM node:${NODE_VERSION}-alpine AS node-base
RUN corepack enable && corepack prepare pnpm@latest --activate

FROM node-base AS interface-deps
WORKDIR /src/web
COPY web/package.json web/pnpm-lock.yaml web/pnpm-workspace.yaml ./
RUN --mount=type=cache,id=pnpm,target=/var/cache/pnpm \
    pnpm install --store-dir /var/cache/pnpm --frozen-lockfile

FROM node-base AS interface-theme
WORKDIR /src/web
COPY --from=interface-deps /src/web/node_modules ./node_modules
COPY web/ ./
RUN pnpm theme:build

FROM interface-deps AS interface-builder
COPY web/ ./
RUN node scripts/buildx.mjs build && cp -a dist /out/interface
```

要点：`pnpm-workspace.yaml` 必须在 install 前 COPY（pnpm 官方要求）；store 用 cache mount
而非烤进镜像层；`interface-typecheck` / `interface-test` 可同样 `FROM interface-deps` 后
`COPY web/ ./` 并并行执行。若保留 `interface-theme`，需让 `interface-builder` 依赖它，
避免主题 CSS 写入竞争（CSS 已入库时可直接跳过该阶段）。

### 5.5 汇总与运行时

```dockerfile
FROM scratch AS server-builder
COPY --from=engine-builder /out/verse-engine /server/verse-engine
COPY --from=api-builder /out/api /server/api

FROM scratch AS interface
COPY --from=interface-builder /out/interface /web

FROM mcr.microsoft.com/dotnet/aspnet:${DOTNET_VERSION}-alpine AS runtime-base
RUN apk add --no-cache ca-certificates tzdata bash curl nginx
COPY container/docker/nginx.conf /etc/nginx/http.d/default.conf  # 建议把 heredoc 拆成独立文件
COPY container/docker/start.sh /app/start.sh
RUN chmod +x /app/start.sh

FROM runtime-base AS runtime
COPY --from=server-builder /server /app
COPY --from=interface /web /app/frontend
COPY .env.example /app/backend/.env.example
EXPOSE 2000 2048 2050
HEALTHCHECK --interval=30s --timeout=10s --start-period=10s --retries=3 \
  CMD curl -sf http://localhost:2048/healthz || exit 1
CMD ["/app/start.sh"]
```

把 Nginx 配置与 `start.sh` 从 heredoc 拆成 `container/docker/` 下的真实文件，
可让它们自身进入层缓存、可被单独编辑和测试，也让 `runtime-base` 更清晰。

### 5.6 根目录 `.dockerignore`（新增）

```dockerignore
.git
.github
**/node_modules
**/dist
**/bin
**/obj
**/.turbo
**/coverage
*.db
*.log
web/.astro
web/playwright-report
web/test-results
container/*/*.log
.DS_Store
```

> 注意：`web/src/theme/yukinoshita-glacier/dist/` 是**源码内的提交产物**，不能被
> `**/dist` 误伤。实施时改为更精确的 `web/dist`（只忽略构建输出目录）或使用否定规则。

---

## 6. 并行性分析

| 组合 | 能否并行 | 原因 |
|---|---|---|
| `engine-deps` ↔ `service-deps` ↔ `interface-deps` | ✅ | 三棵依赖树无交叉，BuildKit 自动调度 |
| `interface-typecheck` / `interface-test` / `interface-builder` | ✅ | 都只依赖 `interface-deps`，且各自有独立源码副本 |
| `engine-test` ↔ `api-builder` | ✅ | 都只依赖各自 deps 阶段 |
| `service-builder` → `api-builder` | ❌ | API 发布需要模块程序集；但两者共享 restore 缓存，重复编译量有限 |
| `interface-theme` → `interface-builder` | ❌ | 主题生成会写 CSS，需串行以避免竞态（已入库时可跳过） |
| `server-builder` → `runtime` | ❌ | 真实数据依赖 |

**重要认知**：拆阶段本身不自动加速；加速来自 ① 依赖清单与源码分离带来的缓存命中，
② cache mount 持久化包缓存，③ 无关阶段不进入目标依赖图（BuildKit 行为），
④ 独立阶段可并行执行。把 `.NET` 拆成 service/api 两个**发布**阶段并不会让编译量减半，
它的价值是**缓存粒度与可单独验证**；若真要独立部署需架构层支持（见 §9）。

---

## 7. 缓存策略

| 工具 | 缓存挂载 | 备注 |
|---|---|---|
| Go | `/go/pkg/mod`、`/root/.cache/go-build` | 配合 `GOTOOLCHAIN=local` |
| .NET | `/root/.nuget/packages` | restore 与 publish 共用同一 id |
| pnpm | `/var/cache/pnpm`（`--store-dir` 同路径） | 不要预热进镜像层；CI 可用 `pnpm fetch` |
| Apt | `/var/cache/apt`、`/var/lib/apt` + `sharing=locked` | 并行构建时避免冲突 |

CI 建议：`docker buildx build --cache-from type=gha --cache-to type=gha,mode=max`，
或 registry 后端 `user/asagity:buildcache`；配合 `--call=targets` 做阶段发现、
`--no-cache-filter=interface-builder` 做定向失效。

---

## 8. 构建命令矩阵

```bash
# 发现可用目标与参数（无需构建）
docker buildx build --call=targets -f container/docker/Dockerfile .
docker buildx build --call=outline --target runtime -f container/docker/Dockerfile .

# 只构建某个后端部分
docker buildx build --target engine-builder -t asagity/engine:dev .
docker buildx build --target service-builder -t asagity/service:dev .
docker buildx build --target api-builder -t asagity/api:dev .

# 只构建前端 / 只跑测试
docker buildx build --target interface-builder -t asagity/interface:dev .
docker buildx build --target engine-test .
docker buildx build --target interface-test .

# 完整镜像（默认目标 runtime）
docker buildx build --target runtime -t asagity:local \
  --cache-from type=gha --cache-to type=gha,mode=max .
```

---

## 9. 风险与约束

1. **Go 工具链钉死**：`go.mod:9` 写 `toolchain go1.26.11`，镜像已是 1.27.4；不设
   `GOTOOLCHAIN=local` 会在构建时额外下载旧工具链。后续应在 CI 通过时把 `go`/`toolchain`
   指令一并抬到 1.27.4。
2. **.NET 模块不是独立服务**：`Verse.Api` 通过 `ProjectReference` 链接全部模块；
   `service-builder` 与 `api-builder` 是编译图的不同切面，不是两个可独立部署的进程。
   若未来要真正独立，需要类似 AABP/AAP 的插件加载机制，超出本方案范围。
3. **R2R / RID**：`PublishReadyToRunComposite=true` 在 Alpine(musl) 上需要验证 RID；
   不指定可能静默关闭预编译。
4. **CGO 与多架构**：已改 `CGO_ENABLED=0` 并在本地 `go build ./...` 验证；纯 Go sqlite
   （modernc/glebarez）可正常工作，多架构不再需要交叉编译器。
5. **`.dockerignore`**：已补齐，使用精确 `web/dist` 而非 `**/dist`，避免误伤
   `web/src/theme/.../dist/` 这个被主入口 import 的已提交产物。
6. **主题生成竞态**：`pnpm theme:build` 写入源码树，若与 typecheck/build 并行会冲突；
   默认链应串行，或让每个阶段使用独立源码副本。
7. **测试阶段不进默认链**：`engine-test` / `interface-test` 仅在显式 `--target` 时运行；
   CI 应单独调用它们，避免拖慢生产镜像构建。

---

## 10. 实施顺序与验收

1. 新增根目录 `.dockerignore`（先排除明显噪声，保留主题 dist）。
2. 把 Nginx 配置与 `start.sh` 从 heredoc 拆为 `container/docker/` 下独立文件。
3. 按 §5 重写 `Dockerfile`，先完成三条 deps 链与 `engine-builder`/`api-builder`/`interface-builder`。
4. 加 `server-builder` / `interface` / `runtime-base` / `runtime` 汇总层。
5. 加 `engine-test` / `interface-test` / `interface-typecheck` / `interface-theme` 可选阶段。
6. 验证：

```bash
docker buildx build --call=targets -f container/docker/Dockerfile .   # 应列出全部阶段
docker buildx build --check -f container/docker/Dockerfile .           # 无 warning
docker buildx build --target engine-builder -t asagity/engine:dev .
docker buildx build --target api-builder -t asagity/api:dev .
docker buildx build --target interface-builder -t asagity/interface:dev .
docker buildx build --target runtime -t asagity:local .
```

验收标准：四个子目标都能独立成功；完整镜像与当前 `runtime` 行为一致
（2000/2048/2050 三端口、`/healthz`、`/api-net/`、`manifest.json`、`sw.js` 均可达）；
二次构建时间显著下降（依赖未变时 deps 阶段应显示 `CACHED`）。

---

## 11. 中国镜像源支持（2026-12-02 补充）

### 11.1 结论先行

**可以实现，但不建议把「IP 地区探测」直接写进 Dockerfile 作为唯一开关。**

技术上可行：在 `RUN` 里请求 `https://www.cloudflare.com/cdn-cgi/trace`，读 `loc=CN` 即可判断
（实测返回 `loc=US` 等字段）。但有三个硬问题：

1. **构建不可复现 / 网络依赖**：探测依赖外部服务可达；国内网络、CI 沙箱、`--network=host`
   策略都可能让它失败或超时。
2. **缓存污染**：如果探测写在某个 `RUN` 里、而该层命令行不含地区结果，BuildKit 会复用
   第一次构建（可能在海外）产出的层，导致国内构建拿到错误的代理配置。地区必须进入
   **build arg / 缓存键**才安全。
3. **隐私与第三方依赖**：把构建机出口 IP 交给第三方定位服务，对 CI/企业构建不理想。

**推荐模式**：把探测放在 **宿主机 / CI 脚本**，解析成显式 build arg 再传给 `docker buildx build`。
Dockerfile 只消费 `--build-arg`，默认全部走官方源；这样国内开发者一键加速，CI/发布
仍可固定官方源保证可复现。

### 11.2 工具与镜像源对照

| 用途 | 官方默认 | 中国镜像（已核实） | 注入方式 |
|---|---|---|---|
| Go modules | `https://proxy.golang.org,direct` | **`https://goproxy.cn,direct`**（goproxy.cn 官方站给出该配置；同时提供 `sum.golang.org` 校验和代理） | `ARG GOPROXY` → `ENV GOPROXY` 于 `engine-deps`/`engine-builder` |
| Alpine apk | `https://dl-cdn.alpinelinux.org/alpine` | `https://mirrors.tuna.tsinghua.edu.cn/alpine`（v3.24 状态 OK）、`https://mirrors.aliyun.com/alpine`、`https://mirrors.ustc.edu.cn/alpine` | `ARG ALPINE_MIRROR` + `sed` 改 `/etc/apk/repositories` |
| Docker Hub 基础镜像 | `golang:...` / `node:...` / `valkey:...` | **`https://docker.1ms.run`**（毫秒镜像，官网给出该加速地址，支持 Docker Hub/GCR/GHCR） | ① 推荐：daemon `registry-mirrors`；② 备选：`ARG *_BASE_IMAGE` 传入完整镜像路径 |
| pnpm / npm registry | `https://registry.npmjs.org` | **`https://registry.npmmirror.com`**（npmmirror 官方说明） | `ARG NPM_REGISTRY` → `ENV npm_config_registry` |
| NuGet | `https://api.nuget.org/v3/index.json` | **`https://mirrors.huaweicloud.com/repository/nuget/v3/index.json`**（已验证返回 v3 index） | `ARG NUGET_SOURCE` → `dotnet restore --source` |
| .NET 基础镜像 | `mcr.microsoft.com/dotnet/*` | 无等价 Docker Hub 镜像；`docker.1ms.run` 的加速范围不含 MCR | 保持 MCR，必要时走企业内网代理 |

> Docker 官方说明：`registry-mirrors` 只对中央 Hub 生效，不能镜像私有仓库；
> 镜像加速服务仍受 Docker Hub fair-use 策略约束。1ms.run 为第三方付费/限流服务，
> 生产使用前需确认服务条款与配额。

### 11.3 Dockerfile 接入方式（草案）

在阶段定义顶部增加带文档串的 ARG，使 `--call=outline` 可直接列出：

```dockerfile
# syntax=docker/dockerfile:1.10

# MIRROR selects official or China mirror defaults (official|cn)
ARG MIRROR=official
# GOPROXY is the Go module proxy
ARG GOPROXY=https://proxy.golang.org,direct
# NPM_REGISTRY is the pnpm/npm registry
ARG NPM_REGISTRY=https://registry.npmjs.org
# NUGET_SOURCE is the NuGet v3 source
ARG NUGET_SOURCE=https://api.nuget.org/v3/index.json
# ALPINE_MIRROR is the apk repository root
ARG ALPINE_MIRROR=https://dl-cdn.alpinelinux.org/alpine
# GO_BASE_IMAGE overrides the Go builder image (e.g. docker.1ms.run/library/golang:...)
ARG GO_BASE_IMAGE=golang:1.27.4-alpine
# NODE_BASE_IMAGE overrides the Node builder image
ARG NODE_BASE_IMAGE=node:26-alpine
```

在各 base 阶段消费：

```dockerfile
FROM ${GO_BASE_IMAGE} AS go-base
RUN sed -i "s@https://dl-cdn.alpinelinux.org/alpine@${ALPINE_MIRROR}@g" /etc/apk/repositories \
 && apk add --no-cache git make
ENV GOPROXY=${GOPROXY}

FROM ${NODE_BASE_IMAGE} AS node-base
RUN sed -i "s@https://dl-cdn.alpinelinux.org/alpine@${ALPINE_MIRROR}@g" /etc/apk/repositories \
 && corepack enable && corepack prepare pnpm@latest --activate
ENV npm_config_registry=${NPM_REGISTRY}

FROM mcr.microsoft.com/dotnet/sdk:10.0-alpine AS dotnet-base
# NuGet 源的切换放在 service-deps 的 restore RUN 里
```

`service-deps`：

```dockerfile
RUN --mount=type=cache,target=/root/.nuget/packages \
    dotnet restore core/src/Verse.Api/Verse.Api.csproj --source "${NUGET_SOURCE}"
```

> 注意：`dotnet restore --source` 会替换 nuget.config 中的源列表；若项目将来新增源，
> 需在参数里一并列出。换镜像后必须实测恢复成功（镜像可能有同步延迟）。

### 11.4 宿主机探测脚本（✅ 已实施）

已新增可执行脚本 **`scripts/network-reaching-check.sh`**。它不只判断地区，还会逐个探测
镜像端点，只输出**可达**的镜像参数；不可达的镜像自动回落到官方源。

```bash
# 人读报告
scripts/network-reaching-check.sh

# 直接喂给 buildx（stdout 只有 build-arg，无噪声）
mapfile -t BUILD_ARGS < <(scripts/network-reaching-check.sh --print-args)
docker buildx build "${BUILD_ARGS[@]}" -t asagity:local .

# 写入 .env 供 docker compose build 使用
scripts/network-reaching-check.sh --print-env >> .env
docker compose -f container/docker/docker-compose.yaml build asagity

# CI / 强制覆盖
ASAGITY_BUILD_REGION=CN scripts/network-reaching-check.sh --print-args
scripts/network-reaching-check.sh --region official --json
```

脚本默认用 Cloudflare trace 判 `loc=CN`；支持 `--region`、`--timeout`、`--json`、
`--print-env`、`--print-args`。中国 Alpine 源默认选**阿里云**（TUNA 的 APKINDEX 在本环境
返回 403，已改选实测 200 的 `mirrors.aliyun.com`）。

Dockerfile 已消费以下参数（全部有官方默认值）：`MIRROR`、`GOPROXY`、`ALPINE_MIRROR`、
`NPM_REGISTRY`、`NUGET_SOURCE`、`GO_BASE_IMAGE`、`NODE_BASE_IMAGE`、`DOTNET_SDK_IMAGE`、
`DOTNET_ASPNET_IMAGE`。两个 full compose 的 `build.args` 也已透传同名变量。

若不想改 `FROM`，也可以在宿主机 `/etc/docker/daemon.json` 配
`{"registry-mirrors":["https://docker.1ms.run"]}` 并重载 Docker，Dockerfile 里的
`golang:...` / `node:...` 会自动走加速；这是 Docker 官方支持的机制，也是**最省事**的方案。

### 11.5 风险与约束

1. **可复现性**：镜像源不同可能导致同一 tag 解析到不同包版本（尤其同步延迟的镜像）。
   发布/CI 建议固定官方源 + 外部缓存（`--cache-from/--cache-to`），国内镜像只用于本地开发。
2. **完整性校验**：Go 仍走 `sum.golang.org` 校验（goproxy.cn 提供代理）；pnpm 依赖 lockfile
   integrity；NuGet 镜像需确认包签名验证可用。不要为了加速关闭校验。
3. **lockfile 兼容性**：`pnpm install --frozen-lockfile` 切 registry 时若锁文件含绝对 tarball
   URL 可能失败；实施时用 `pnpm install --registry` 实测，必要时重新生成 lockfile。
4. **MCR 不覆盖**：.NET SDK/ASP.NET 基础镜像来自 `mcr.microsoft.com`，不是 Docker Hub，
   `docker.1ms.run` 不加速它；这部分只能走企业代理或保持原样。
5. **第三方服务条款**：1ms.run 有免费额度与付费通道，生产使用前确认配额与服务稳定性。
6. **不要在 `RUN` 里只做隐式探测**：即使要保留 `MIRROR=auto`，也必须把探测结果写进
   后续阶段的 ARG/缓存键，否则会复用错误地区的缓存层。

### 11.6 参考资料

* goproxy.cn：<https://goproxy.cn/>（官方 `GOPROXY=https://goproxy.cn,direct`）
* Alpine 官方镜像列表：<https://mirrors.alpinelinux.org/>
* Docker Hub 镜像与 daemon 配置：<https://docs.docker.com/registry/recipes/mirror/>
* 毫秒镜像：<https://docker.1ms.run/>（`https://docker.1ms.run`）
* npmmirror：<https://npmmirror.com/>（`https://registry.npmmirror.com`）
* 华为云 NuGet 镜像：<https://mirrors.huaweicloud.com/repository/nuget/v3/index.json>
* Cloudflare trace（地区探测数据源）：<https://www.cloudflare.com/cdn-cgi/trace>

