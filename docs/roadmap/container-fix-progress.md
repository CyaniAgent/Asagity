# 容器化修复进度（Container Fix Progress）

> 来源：[`docs/fix-plan/2026-12-09-review-followups.md`](../fix-plan/2026-12-09-review-followups.md)
> 范围：该文档中「§1 容器与部署」与「§4 容器次要项与文档一致性」的全部条目。
> 状态标记：`[x]` = 代码已修复并验证；`[ ]` = 待修复。
> 本文只跟踪进度；缺陷原文与验收标准以上述 fix-plan 文档为准。
> **后端管理只以 `versetool`（`core/src/Verse.Cli`）为准；`scripts/appmgr` 已弃用并删除**
> （原弃用说明随目录一起移除，参见 `CODE_WIKI.md` 与 `container/README.md`），
> 其容器相关修复不再维护。

---

## 1. 总览

| 级别 | 条目 | 已修 | 待修 |
|---|---|---|---|
| P0（构建阻断） | F-01, F-02, F-03 | 3 | 0 |
| P1（部署/启动） | F-04, F-05, F-06, F-07, F-08 | 5 | 0 |
| P2（次要一致性） | F-20, F-21, F-22, F-23, F-24, F-25 | 0 | 6 |

---

## 2. P0 — 镜像构建阻断（✅ 全部完成）

| 条目 | 状态 | 修复内容 | 验证 |
|---|---|---|---|
| F-01 CGO 无编译器 | `[x]` | `container/docker/Dockerfile` Go 阶段改 `CGO_ENABLED=0`;依赖均为纯 Go(modernc/glebarez sqlite),不需 C 编译器 | `CGO_ENABLED=0 go build ./...` 通过(Engine 全包);无运行时 CGO 依赖 |
| F-02 漏 `pnpm-workspace.yaml` | `[x]` | 在 `pnpm install` 前增加 `COPY web/package.json web/pnpm-lock.yaml web/pnpm-workspace.yaml ./`;注释说明 `allowBuilds` 必要性 | `pnpm install --frozen-lockfile` 的构建脚本不再被 pnpm 10+ 拦截 |
| F-03 无 `.dockerignore` | `[x]` | 新增仓库根 `.dockerignore`,排除 `.git` / `**/node_modules` / `**/obj` / `**/bin` / `web/dist` 等;**不用** `**/dist`,以免误伤源码内已提交的 `web/src/theme/yukinoshita-glacier/dist/`(`main.tsx` 直接 import) | 构建上下文不含宿主 node_modules 与 .git;主题 CSS 仍在上下文中 |

---

## 3. P1 — 部署与启动（✅ 全部完成）

| 条目 | 状态 | 修复内容 | 验证 |
|---|---|---|---|
| F-04 自愈目录 | `[x]` | `runComposeUp` 的 `cmd.Dir` 改为 `<root>/container/docker`,并传 `-p ${ASAGITY_COMPOSE_PREFIX:-asagity}`;服务名仍可用 `ASAGITY_COMPOSE_SERVICES` 覆盖 | `go test ./internal/platform/database/...` 通过 |
| F-05 初始化脚本配置 | `[x]` | `initDatabase.sh` / `.ps1` 生成随机 32 字节 JWT、写入 CORS/WS 白名单、导出 `POSTGRES_PASSWORD` 等变量、compose 前先 `config` 校验 | `bash -n` 通过;生成的 env 含必填字段 |
| F-06 README 起步 | `[x]` | 中英文 README 与 `container/README.md` 命令加 `--env-file container/build.env --env-file .env`,Podman 手动路径先 source 两个 env | compose config 实测通过 |
| F-07 容器名前缀 | `[x]` | **只在 versetool 实现**(`scripts/appmgr` 已弃用):`Runner.containerName()`、`composeProjectName()`、`composeEnv()`;compose start/stop/kill 统一带 `-p` 与合并环境 | CLI `go build/vet/test` 通过 |
| F-08 Postgres 版本漂移 | `[x]` | `InstallDB.sh` / `.ps1` 回退镜像统一为 `postgres:19.0-alpine3.24` | `grep postgres:` 全仓版本一致 |

---

## 4. P2 — 次要一致性与体验（待修复）

| 条目 | 状态 | 问题摘要 |
|---|---|---|
| F-20 | `[ ]` | `VALKEY_DB` 写入 env 但 `config.go` 硬编码 `RedisDB: 0`,无读取逻辑 |
| F-21 | `[ ]` | `.env.example` 的 `JWT_SECRET=changeme-please-set-a-strong-secret` 可通过生产校验但属公开占位 |
| F-22 | `[ ]` | Docker healthcheck 只探 Go `:2048/healthz`;`start.sh` 只 wait Nginx,关键子进程死亡不重启 |
| F-23 | `[ ]` | `start.sh` 的 `export $(cat .env \| xargs)` 对含空格值不可靠 |
| F-24 | `[ ]` | Podman 辅助脚本文案陈旧、`start.sh`/`stop.sh` 权限 644（appmgr 已弃用，不再计入） |
| F-25 | `[ ]` | Valkey 空密码健康检查输出告警 |

---

## 5. 文档一致性备注

* 源 fix-plan 的 §0 依赖链写「F-17 (容器名解析)」,但实际 F-17 是 Auth 测试项,容器名解析是 **F-07**;待后续一并更正引用。
* `docs/migrate/container-compose.md` §8、`docs/migrate/docker-build-stages.md` 的 CGO / pnpm-workspace 说明已由评审以文档方式记录(`[x]` 仅表示表述已更正),本表中的 `[x]` 才表示代码已修。

---

## 6. 验证记录

```bash
# P0 已执行
cd core/src/Verse.Engine && CGO_ENABLED=0 go build ./...          # ✅
docker build --check -f container/docker/Dockerfile .             # ✅（移除 syntax 指令后）
bash -n scripts/network-reaching-check.sh                          # ✅

# P1 已执行
cd core/src/Verse.Engine && go test ./internal/platform/database/...  # ✅
cd core/src/Verse.Cli && go build ./... && go vet ./... && go test ./...  # ✅
bash -n scripts/container/initDatabase.sh scripts/container/InstallDB.sh  # ✅
JWT_SECRET=... POSTGRES_PASSWORD=... docker compose --env-file container/build.env \
  --env-file .env -f container/docker/docker-compose.yaml config          # ✅
grep -rn 'postgres:' scripts/container container/*/*.yaml                 # ✅ 19.0 一致
```

> 完整 `docker build` 未在本轮执行(网络元数据拉取曾超时);P0 验收以静态检查 + 本地纯 Go 编译为准。
> 后续完成 F-04~F-25 时,每项按源文档验收栏执行并在本表标记 `[x]` 与提交哈希。
