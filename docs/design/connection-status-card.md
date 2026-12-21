# 连接状态按钮与状态卡片方案（2026-12-15）

- 项目：Asagity；分支：`Dev`；状态：**已实施（2026-12-15）**，浏览器实测通过（见文末实施记录）。
- 范围：顶栏连接状态的交互形态 + 点击后弹出的「服务状态卡片」。
- 落点：`web/src/components/topbar/ConnectionPill.tsx`、`web/src/stores/system.ts`、`web/src/lib/backend.ts`。

## 1. 需求

1. 连接态图标从信息型 `<span role="img">` 改为**按钮**，视觉不变（纯图标、无容器），与通知铃铛一致。
2. 点击后在图标**下方**弹出卡片。
3. 卡片显示三项指标：`系统核心` / `服务与 App 环境` / `API`，每项状态为 `在线` / `维护` / `离线`。
4. 卡片底部提供「重新检测」按钮。

## 2. 调研与依据

### 2.1 Modern Web Guidance（本轮已检索并读全文）

- `declarative-dialog-popover-control`：按钮通过 `popovertarget` / `commandfor` 声明式控制 popover；浏览器负责焦点与 ARIA 绑定。不要在同一按钮上同时用 `popovertarget` 和 `commandfor`，会双开合。
- `tooltip`：区分 tooltip（按钮做什么）、toggletip（i/? 解释信息）与 inline content（行动所需信息）。本卡片含三条状态 + 操作按钮，属于 **popover 内容，不是 tooltip**；因此不能用 `popover="hint"` / `interestfor` 做 hover 触发，必须点击。
- `menu`：本卡片是内容展示 + 一个动作，不是命令菜单，不用 `role="menu"` / `menuitem` / focusgroup。
- `card`：卡片根用 `<article>`；状态行是简单内容，用 `<dl>`（每项 dt/dd）或 `<ul>`；区域直接子元素，不套 `.card__body` 包装；按容器宽度自适应（本卡固定宽度，单列即可）。
- `content-first-noise-reduction`：次级信息收进 popover，持久栏保持紧凑（现有顶栏 56px 已满足 <12% 视口）。
- `color`（与 W3C WCAG 2.2 SC 1.4.1 一手文档一致）：**不能只靠颜色区分状态**，必须有文本/图标形状等第二通道；非文字对比 ≥3:1。

### 2.2 一手 Web 文档

- MDN《Using the Popover API》（2026-12-10 更新）：`popover="auto"` 支持 light-dismiss、Esc 关闭、焦点归还触发器；`popovertarget` 建立隐式锚点与 ARIA expanded 绑定；popover 默认居中，需定位规则贴近触发器；动画需 `@starting-style` + `display`/`overlay` + `transition-behavior: allow-discrete`。
- W3C WCAG 2.2《Use of Color》：`Color is not used as the only visual means of conveying information...` —— 状态必须同时有文字与形状。

## 3. 现状盘点（数据源）

| 指标候选 | 现有数据 | 可用性 |
| --- | --- | --- |
| Go engine（:2048，`/healthz`） | `isEngineOnline`、`backendStatus` | 真实探针，5s 心跳（`system.ts:191-217`） |
| .NET API（:2050，`/healthz-api`） | `isApiOnline`、`backendStatus` | 真实探针 |
| 服务与 App 环境 | `hostInfo`（`/api/system/environment`）、`isFrontendOnlyMode`、`isDevMode` | 有 hostInfo 抓取，但**没有维护态字段** |
| 维护态 | 无 | 后端当前未暴露 maintenance 标志 |

**结论**：三项指标中只有两项有现成健康探针；「服务与 App 环境」可借 `hostInfo` 可用性代表「环境信息可读」，但维护态**无数据源**。按诚实 doctrine，**缺数据一律显示「—」/未知，不臆造维护态**。

## 4. 决策记录（用户已确认）

| 议题 | 决策 |
| --- | --- |
| 图标形态 | 改为按钮，视觉不变（与通知一致） |
| 弹出位置 | 图标下方（placement `below`），Astryx `Popover` |
| 维护态定义 | **后端显式字段驱动**（`maintenance: true` 或健康端点 503）；当前无字段 → 显示「—」/未知，不臆造 |
| 重新检测 | 卡片 footer 加按钮，调用 `checkBackendHealth()`，带 loading 态与 `aria-label` |

## 5. 交互与视觉方案

### 5.1 触发器

- `ConnectionPill` 改为 `<button type="button">`（Astryx `IconButton` 或等价），保留现有图标与尺寸，**不添加药丸容器/背景/边框**。
- `aria-label` 为总体状态（如「服务状态：部分离线」），`aria-expanded` 由 Popover 绑定自动维护；`title` 保留原生 tooltip。
- 点击/Enter/Space 打开 popover；Esc / 外点 light-dismiss；关闭后焦点归还按钮（MDN：浏览器原生绑定，不再手写 document 级监听）。

### 5.2 状态卡片

```
┌──────────────────────────────────┐
│ 服务状态                         │ ← <h2> 标题
├──────────────────────────────────┤
│ ✓ 系统核心          在线         │
│ — 服务与 App 环境    —            │ ← 无数据时「—」
│ ✕ API               离线         │
├──────────────────────────────────┤
│ 最近检测 12:34:56   [重新检测]   │ ← <footer>
└──────────────────────────────────┘
```

- 卡片根 `<article>`，`bg-popover/95 border border-line rounded-2xl shadow-2xl`，宽约 280px，无渐变无发光。
- 内容用 `<dl>`：`<dt>` 放图标 + 名称，`<dd>` 放**文字状态**（在线/维护/离线/—）。
- 三态双通道（颜色 + 图标形状 + 文字）：
  - 在线：`check_circle` + `text-ok` + 文字「在线」
  - 维护：`warning`（TriangleAlert）+ `text-warn` + 文字「维护」
  - 离线：`wifi_off` / `error` + `text-bad` + 文字「离线」
  - 未知/缺数据：`help_outline` + `text-fgdim` + 文字「—」
- footer：最后检测时间（来自 heartbeat）+ `<button type="button">重新检测</button>`；按钮 `aria-label` 明确、`isLoading` 时禁用并显示旋转图标；不写 `aria-pressed`（动作按钮无开关态）。
- 所有图标来自 `Icon.tsx` 的 Lucide 线性集，装饰图标 `aria-hidden`，颜色仅冗余。

### 5.3 数据映射（诚实原则）

| 卡片项 | 数据源 | 状态判定 |
| --- | --- | --- |
| 系统核心 | `isEngineOnline` + 后端 maintenance 字段 | maintenance→维护；`true`→在线；`false`→离线；初始/未知→— |
| 服务与 App 环境 | `hostInfo` + 后端 maintenance 字段 | maintenance→维护；`hostInfo != null`→在线；明确探活失败→离线；无数据→— |
| API | `isApiOnline` + 后端 maintenance 字段 | 同上 |

- **维护态只在后端显式返回时显示**：健康端点 `503` 或 environment 返回 `maintenance: true`。前端**不把 dev / frontend-only 当作维护**（那是开发/回退态，语义不同）。
- 后端未给字段前，该项显示「—」，并在卡片底部注明「维护状态需后端支持」（可选，避免用户误以为故障）。
- `backendStatus` 的 `both/engine-only/api-only/offline` 继续作为总体状态文案来源，但**卡片三项按各自独立值展示**，不复用一个字段概括三项。

## 6. 实施步骤（待批准后执行）

1. `backend.ts` / `system.ts`：探针读取 `maintenance` 标志（503 或 JSON 字段），新增 `maintenance` 状态字段（默认 `null` 表示未知）；`checkBackendHealth()` 同步写入。
2. `ConnectionPill.tsx`：改为按钮 + Astryx `Popover placement="below"`，内容渲染 `ServiceStatusCard`。
3. 新建 `components/topbar/ServiceStatusCard.tsx`：`article` + `dl` 三行 + footer 重新检测按钮；令牌化状态样式；`aria-hidden` 装饰图标。
4. i18n 四语种新增 `statusCard.*`（标题 / 三项名称 / 三态文字 / 最近检测 / 重新检测 / 维护需后端支持）。
5. 验证：`tsc` / `vitest`（新增 store 维护态单测）/ `vite build` + Playwright 明暗断言（按钮可聚焦、popover 下方弹出、三行状态与双通道、重新检测更新、Esc 与焦点归还、0 控制台错误）。

## 7. 验收标准

| 项 | 标准 |
| --- | --- |
| 触发器 | 是 `<button>`；视觉与旧图标一致；无药丸容器；`aria-label` + `title` 齐备 |
| 弹层 | 点击下方弹出；`popover="auto"` light-dismiss；Esc 关闭并焦点归还；不覆盖触发器 |
| 卡片语义 | `<article>` 根 + `<h2>` + `<dl>`；状态含文字与图标形状，不只靠颜色 |
| 三态 | 在线/维护/离线三态各有独立图标 + 文字 + token 色；无数据源显示「—」 |
| 重新检测 | footer 按钮可用，点击调用 `checkBackendHealth()`，loading 态与 `aria-label` 正确 |
| 令牌 | 0 raw 色值 / 0 渐变 / 0 发光；明暗对比达标 |

## 8. 实施记录（2026-12-15）

| 落点 | 实施 |
| --- | --- |
| `lib/backend.ts` | 新增 `ComponentHealthReport` 类型、`SERVICE_HEALTH_PATH`(`/healthz-api/service`) 与 `probeComponentHealth()`（引擎 `{ok,data}` 与 .NET `OkAt` 同形 envelope） |
| `stores/system.ts` | `checkBackendHealth()` 并行抓 engine/service 报告 + API 探活；新增 `engineReport` / `serviceReport` / `lastHealthCheckAt`；后端口径为 `maintenance=true`→维护，`status ok`→在线，`degraded/error`→离线，`null`→— |
| `ConnectionPill.tsx` | 从 `role="img"` 改为 `IconButton` + Astryx `Popover placement="below"`，视觉不变（纯图标、无容器）；`aria-label` 保留总体状态 |
| `ServiceStatusCard.tsx` | 新建 `<article>` 卡片：`<h2>` + `<dl>` 三行（图标形状 + 文字状态 + token 色）+ 分隔线 + footer「重新检测」（`checkBackendHealth()`，loading 态）；缺数据显示「—」 |
| i18n 四语种 | `statusCard.*`（标题 / 三项 / 三态 / 最近检测 / 重新检测 / 维护需后端支持） |

**验证**：`tsc --noEmit` 0 / `vitest run` 87/87 / `vite build` ✓ 1.87s。
浏览器实测（OpenCode in-app browser）：连接图标已是 `<button>` 且 `aria-expanded` 正常；卡片在图标下方弹出；三项状态分别为「系统核心 / 服务与 App 环境 / API」且每项都有不同图标 + 文字 + token 色（明 `rgb(12,132,98)` / 暗 `rgb(82,210,164)`）；「重新检测」点击后更新时间（18:51:23→18:51:28）且状态刷新；`Esc` 关闭并把焦点归还触发器；明/暗截图正常；控制台 0 错误。

## 9. 风险与未决项

- 后端 `maintenance` 字段尚未定义：本方案只规定前端读取契约（`503` 或 JSON `maintenance: true`），需要后端配合；未实现前「维护」态不会出现，卡片显示「—」，这是预期行为。
- 「服务与 App 环境」目前以 `hostInfo` 可读性近似；若产品希望它代表别的维度（如前端资源/静态资源可用性），需重新定义探针，再改本方案 §5.3。
