# 分层健康探针方案（Health Probes）

> 状态：**方案定稿；维护态能力标记为「开发中」，其余按阶段实施**
> 日期：2026-12-15 · 范围：前端 store 在线探针、Go Engine / .NET 健康端点、网关与容器探针、CLI doctor
> UI 交互与卡片视觉见 [连接状态卡片方案](../design/connection-status-card.md)（本文只定义探针契约与数据层）。

## 1. 结论（TL;DR）

1. 在线探针由 **2 项（Engine / API）重构为 3 项**：
   **系统核心（Engine）**、**服务与 App 环境（Service）**、**API**。
   **服务侧以 .NET 为唯一目标形态**（`Verse.Modules` + .NET 侧 app 服务）；
   Go 侧业务模块随 S6–S8 终止开发，**不作为 Service 探针对象**。
2. **Go 侧 EventBus / WS / 搜索等连接态必备能力归系统核心（Engine）**，不划入 Service。
3. **Engine 探针按模式分级**：`production` 执行完整检测（含 PostgreSQL 与 Valkey）；
   `lite`（CLI `dev`）与 `databaseless` **跳过 DB / Valkey 检测**，因为开发态使用
   SQLite + 进程内缓存，没有可探的外部依赖。
4. **维护态标记为「开发中」**：后端目前**不暴露** `maintenance` 字段，前端不得臆造；
   卡片该维度按诚实原则显示「—」，直至后端实现后改用 503 + `maintenance:true`。
5. 三项各自独立判定，旧 `backendStatus` 四态降级为**派生兼容字段**，不再作为单一事实源。

## 2. 决策记录

| 议题 | 决策 |
|---|---|
| 三层映射 | 系统核心 = `Verse.Engine`（含 EventBus / WS / 搜索等连接态核心）；服务与 App 环境 = **.NET 服务侧**（`Verse.Modules` + .NET app 服务）；API = `Verse.Api` HTTP 面 |
| Go 侧业务模块 | 随 S6–S8 终止开发，属迁移遗留，**不纳入 Service 探针**；其连接态能力（EventBus/WS）已归入 Engine |
| Service 落点 | .NET 进程内的**独立路由** `/healthz/service`（API 与 Modules 同进程，靠路由语义区分） |
| 维护态 | **开发中（未实施）**；当前不注入任何字段，UI 显示「—」；实现契约预留为 503 + `maintenance:true` |
| Engine 按模式 | `production` 全检 DB+Valkey；`lite` / `databaseless` 跳过二者，标为 `skipped`，不据其判故障 |
| 存活性 vs 就绪性 | `/healthz` = liveness（进程活）；`/healthz/service` = readiness（模块 + 环境 + 生产依赖） |
| 旧字段 | `isEngineOnline` / `isApiOnline` / `backendStatus` 保留一个版本作派生兼容，避免双源 |

## 3. 三层探针职责

| 项 | 组件 | 路径（前端） | 后端 | 检查内容 |
|---|---|---|---|---|
| 系统核心 | `Verse.Engine` :2048 | `/healthz` | Go `instance/handler.Health`（当前硬编码 ok，需升级） | 进程/事件总线/WS/搜索索引；**production 额外查 PostgreSQL + Valkey** |
| 服务与 App 环境 | **.NET 服务侧**（`Verse.Modules` + .NET app 服务） | `/healthz-service`（新增） | .NET `/healthz/service`（新增） | .NET 模块装配、app 服务/后台任务、DbContext provider 可用、关键 env 校验；production 的 DB 连通性归 Engine，**此处不重复查 PG / Valkey** |
| API | `Verse.Api` :2050 | `/healthz-api`（已有） | .NET `/healthz`（`InstanceService.Health`，需补 component 字段） | HTTP 路由/中间件装配；**不查 DB**，避免与服务层重复 |

> 模式常量事实源：Go `internal/platform/mode`（`production` / `lite` / `databaseless`，
> CLI 别名 `dev`→`lite`），.NET `Verse.Data.RuntimeMode` 同值。
> `mode.NeedsExternalServices()` 仅在 `production` 为真——直接复用为「是否检查 DB/Valkey」判据。

### 3.1 模式 × 检查矩阵

| 模式 | PostgreSQL | Valkey | 数据库形态 | Engine 判定 |
|---|---|---|---|---|
| `production` | ✅ 必查 | ✅ 必查 | 外部 PG + Valkey | 任一失败 → `degraded` + 503 |
| `lite`（`dev`） | ⏭ `skipped` | ⏭ `skipped` | SQLite 文件 + 内存缓存 | 仅看进程/core 检查 |
| `databaseless` | ⏭ `skipped` | ⏭ `skipped` | 纯 mock | 仅看 mock 进程存活 |

`skipped` 必须带 `reason`（如 `"lite mode: SQLite + in-memory cache, no external dependency"`），
**不能当作 ok 计分**，也不能当作离线。

## 4. 响应契约

三端点统一使用仓库既有成功包络 `{ok:true,data:...}`（`httpx.WriteJSON` / `ApiResults.Ok`），
`data` 内字段一致（`probeHealth` 只需解析一份）：

```json
{
  "ok": true,
  "data": {
    "component": "engine",
    "mode": "production",
    "status": "ok",
    "maintenance": null,
    "version": "2026.286+e0c63e9c",
    "checked_at": "2026-12-15T12:00:00Z",
    "checks": {
      "process":   { "status": "ok" },
      "database":  { "status": "ok" },
      "valkey":    { "status": "ok" }
    }
  }
}
```

| 字段 | 约定 |
|---|---|
| `status` | `ok` / `degraded` / `maintenance`（当前不会返回 maintenance） |
| `maintenance` | `null` = **开发中/未提供**；`false` = 正常；`true` = 维护中（未来） |
| HTTP | 200 = ok；503 = degraded 或维护中（body 保留同上结构） |
| `checks.*.status` | `ok` / `error` / `skipped`（skipped 附 `reason`） |

前端状态映射（与 UI 文档 §5.3 对齐）：

| 观测 | 卡片状态 |
|---|---|
| 200 且 `status=ok` | 在线 |
| 503 且 `maintenance=true`（未来） | 维护 |
| 网络失败 / 非 2xx 且无 maintenance 字段 | 离线 |
| 初始未探测 / `maintenance=null` 且无探针结果 | —（维护维度当前恒为「—」，能力标注开发中） |

## 5. 路由与代理

| 层 | 前端常量 | 网关 / dev proxy | 目标 |
|---|---|---|---|
| Engine | `ENGINE_HEALTH_PATH=/healthz` | nginx `location /healthz` | `127.0.0.1:2048/healthz` |
| Service | `SERVICE_HEALTH_PATH=/healthz-service`（新增） | nginx `location /healthz-service`（新增） | `127.0.0.1:2050/healthz/service`（新增） |
| API | `API_HEALTH_PATH=/healthz-api` | nginx `location /healthz-api` | `127.0.0.1:2050/healthz` |

- `web/vite.config.ts` 增 `/healthz-service` rewrite 到 `/healthz/service`（对齐现有 `/healthz-api` 做法）。
- `web/src/lib/backend.ts` 的 `toApiNetPath` 增三条 health 映射。
- 容器 `Dockerfile` 的 `HEALTHCHECK` 由单探 Engine 改为**三端点全探**（修复 F-22）；
  `start.sh` 的进程监管同步覆盖 Engine/API 子进程退出。

## 6. 前端 store 重构

```ts
type ComponentId = "engine" | "service" | "api";
type ComponentStatus = "online" | "maintenance" | "offline" | "unknown";

componentHealth: Record<ComponentId, ComponentStatus>;  // 单一事实源
lastHealthCheckAt: number | null;
```

- `checkBackendHealth()` 并发三路 `probeHealth`，解析统一包络写入 `componentHealth`，并记录时间。
- **维护维度当前不生成 `maintenance` 状态**（能力开发中）→ 恒为 `unknown`，卡片显示「—」。
- 兼容派生：`isEngineOnline = componentHealth.engine === "online"`，
  `isApiOnline = ...api...`，`isBackendOnline = any online`，`backendStatus` 由三值推导
  （全在线 → `both`；仅 engine → `engine-only`；仅 api → `api-only`；全离线 → `offline`；
  service 单独离线归入 `degraded` 展示，旧字段取最接近值）。
- `Termity vnet` 的 engine/api 两行保留，增加 service 行；不再直接读三路布尔。

## 7. 后端落地要点

1. **Go Engine**（`instance/handler.Health`）：注入 `cfg`/`mode`/`clients`，按 §3.1 矩阵检查；
   复用现有 `database.ProbePostgres` / `ProbeRedis`，并补 eventbus/WS/搜索健康位。
2. **.NET API**（`InstanceService.Health`）：补 `component:"api"` 与 `checked_at`，
   不查依赖，保持 liveness 轻量。
3. **.NET Service**（新增端点）：`IComponentHealthService` 检查 .NET 模块注册数量
   （`Verse.Api/Program.cs` 的 `AddXxxModule`）、.NET 侧 app 服务（后台任务/队列/邮件等已迁移项）、
   `VerseDbContext` provider 可用、必需 env（JWT/CORS/MODE）；production 下 PG / Valkey
   连通性由 Engine 承担，**此处只核服务装配与环境配置**。Go 侧业务模块正在终止开发，不纳入检查。
4. **CLI doctor**：`core-health` / `service-health` 改名为 `core-health` / `api-health`，
   新增 `modules-health` 探 `/healthz/service`；保留旧 key 作为 alias 一个版本。
5. **测试**：Go handler 按 mode 矩阵单测（production 全检 / lite 跳过）；.NET 端点单测
   （module count、DbContext、503 响应）；前端 store 三组件 × 三态 + 派生兼容单测。

## 8. 分阶段排期

| 阶段 | 内容 | 验收 |
|---|---|---|
| P0 | 本文定稿（维护态已标开发中） | 决策闭合 |
| P1 | Go Engine 健康端点按模式升级 + 统一包络 | ✅ 已完成（2026-12-16）：`platform/health` 聚合器 + lite 跳过 DB/Valkey + 单测 |
| P2 | .NET `/healthz/service` + API 端点补 component | ✅ 已完成（2026-12-17）：统一 `ComponentHealthReport`，lite 冒烟两端点 200；86 单测通过 |
| P3 | nginx / Vite / Dockerfile HEALTHCHECK / CLI doctor | 容器内三探针全绿；F-22 关闭 |
| P4 | 前端 store 三路探针 + 派生兼容 + 单测 | vitest 三态矩阵通过 |
| P5 | UI 卡片（按 `connection-status-card.md`） | 按钮/popover/四语/双通道/重新检测全过 |
| P6（开发中） | 维护态后端字段 + 管理员开关 | 实现后前端从「—」切到「维护」 |

## 9. 风险与未决

1. **迁移期遗留**：Go 仍保留 7 个业务模块，但服务侧已确定用 .NET 重构、Go 侧终止开发；
   探针**只覆盖 .NET 服务侧**，不把 Go 遗留模块算作 Service 成员，避免双口径。
2. **同进程区分**：API 与 .NET 服务模块共进程，Service 故障若由 AppDomain 级异常引起，
   可能同时打挂 API 探针——这是分层测试的边界，需靠 checks 细分定位。
3. **`skipped` 误判**：前端必须把 `skipped` 当「不适用」而非在线/离线，否则 lite 模式会被误报。
4. **心跳成本**：三路 × 5s 心跳 = 36 请求/分钟/客户端；沿用 2s 超时，必要时对 Service 降频。
5. **维护态开发中**：在 P6 前任何组件都不得返回 `maintenance:true`；UI 也不得把 dev / frontend-only
   当作维护态。

## 10. 相关文档

- [连接状态卡片方案（UI 交互）](../design/connection-status-card.md)
- [技术栈审计（分层红线）](./tech-stack-audit.md)
- [后端架构（现有 health 路径）](../backend/architecture.md)
- [后端路线图（readiness 待办）](../roadmap/backend.md)
- [12-09 评审跟进 F-22（容器健康检查）](../fix-plan/2026-12-09-review-followups.md)
- [前端探针实现](../../web/src/lib/backend.ts) · [状态 store](../../web/src/stores/system.ts)
