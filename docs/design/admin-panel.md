# 管理面板方案（2026-12-21）

- 项目：Asagity；分支：`Dev`；状态：**已实施（2026-12-21）**，浏览器实测通过（见文末验收记录）。
- 范围：操作系统式主页外壳中的「管理面板」自由窗口——双栏导航、单例、禁转标签页、与现有 panel 子页的接驳。
- 落点：
  - `web/src/components/admin/AdminPanel.tsx`（双栏外壳）
  - `web/src/components/windows/WindowManager.tsx`（窗口配置 / `disableTransfer` / 渲染）
  - `web/src/stores/pageStrip.ts`（`openTab` 防御守卫）
  - `web/src/stores/freeWindow.ts`（`SINGLETONS` 登记）
  - `web/src/types/windows.ts`（`ViewType = "admin_panel"`）
  - `web/src/components/taskmanager/taskManagerConfig.ts`、`web/src/components/welcome/welcomeConfig.ts`（入口）
  - `web/src/pages/panel/users/{page,[id]/page}.tsx`（可选 props，支持窗口内导航）

## 1. 需求与边界

1. 原「控制台」页（`/developer`）**废除**：路由、常量、更多菜单入口、页面文件全部删除。
2. 管理面板是**自由窗口**，且是 singleton；**禁止作为标签页打开**。
3. 布局为 **Android 16 设置应用式双栏**：左栏按类型均匀分组，右栏显示对应内容。
4. 开发期**暂时公开**，不做管理员鉴权；后端接口仍按各自权限返回。
5. 页面设计优先于标签枚举：人先看到「当前能做什么」，而不是一串 Tab 名。

## 2. 调研与依据

### 2.1 Misskey 控制面板（一手源码）

- `packages/frontend/src/pages/admin/` 目录列出约 30 个独立路由页：`abuses`、`announcements`、`emojis`、`federation`、`invites`、`modlog`、`net`、`users`、`settings/{email,instance,moderation,security,storage}` 等。
- `admin/index.vue` 采用双栏：左 `.nav` 为**分组导航**（顶部 banner + 若干 `MkInfo` 告警 + 按组排列的链接），右为当前页；窄屏下 `currentPage?.route.name == null` 时导航占满，进入具体页后收起。
- 取舍：Misskey 的分组是「业务模块」而非「设置类型」，且告警条占据首屏。Asagity 不需要复刻告警条（告警由顶栏通知中心承载），但沿用**左侧分组 + 右侧内容**的信息架构，并把分组改成**类型均匀分组**，避免部分组 1 项、部分组 9 项的失衡。

### 2.2 Android Settings 双栏

- Android 16 Settings 在大屏上是「左导航 / 右内容」双栏：左栏是稳定的类别列表，右栏随选择切换；返回由右栏顶部提供，不依赖全局后退。
- 取舍：不照搬 Android 的层级下钻全屏切换（那会丢失「左栏始终可见」的上下文），改为**右栏原地换页 + 面包屑 + 页内返回**，更符合本项目的自由窗口尺寸（1150×740）。

### 2.3 Modern Web Guidance

- `navbar`：导航保持单一语义树，链接留在 Tab 顺序中，**不用** `role="menubar"` / `focusgroup` / 方向键管理；当前页用 `aria-current="page"` 标记。
- 搜索框作为导航内的过滤控件，不是命令菜单；过滤后**只保留有结果的分组**，空组直接移除。
- 禁用项用原生 `disabled` + `aria-disabled` + `cursor-not-allowed` + 降低透明度表达「开发中」，**不加装饰徽章**（§4 减法铁律）——但为了可发现性，保留一行 `开发中` 文本作为第二通道（WCAG 不能只靠颜色/透明度）。

## 3. 信息架构（六组）

| 分组 | 项（已接页面 / 占位） |
| --- | --- |
| 概览 | 系统总览 |
| 用户与权限 | 用户管理、角色权限†、邀请码、自定义表情、头像装饰† |
| 内容治理 | 举报处理、审核日志、公告管理、广告投放† |
| 联邦与网络 | 联邦实例、网络拓扑、任务队列†、中继† |
| 平台设置 | 实例信息、审核设置、邮件服务器、对象存储、安全与验证、品牌与外观†、外部服务†、系统 Webhook†、性能监控† |
| 信息与维运 | 数据库†、文件管理† |

† = 占位项（`disabled`），有条目但无对应页面。已接页面直接 `lazy()` 复用 `web/src/pages/panel/` 现有实现。

## 4. 实现要点

### 4.1 双栏外壳

- 根 `<div class="flex h-full min-h-0">`；左 `nav` 固定 `w-64 lg:w-72`、`overflow-y-auto`、`border-r border-line`；右侧 `flex-1` 为「面包屑 + 内容区」。
- 左栏顶部搜索框（`type="search"`，`aria-label`）；`useMemo` 按 `t(labelKey).includes(q)` 过滤，**空组不渲染**。
- 分组标题用 `Text type="supporting" color="secondary"`；项用按钮，图标统一 Lucide 线性图标，选中态 `bg-brand/10` + `text-fgaccent`（§1.2 accent 主操作实底语义的轻量版），图标底 `bg-fg/5` 为 L3 alpha tint（§11）。
- 右栏面包屑：`管理面板 / {分组} / {当前项}`；用户详情态最后一段固定为「用户管理」。
- 内容用 `lazy` + `Suspense`，fallback 为品牌色旋转圈；占位项渲染居中图标 + 标题 + `开发中`。

### 4.2 现有页面接驳（不破坏原路由）

- `PanelUsersPage({ onOpenUser })`：行点击优先走 `onOpenUser(id)`，否则原 `router.push('/panel/users/:id')` 不变。
- `PanelUserDetailPage({ userId, onBack })`：`id = userId ?? params.id`；返回优先 `onBack()`，否则 `router.back()`。
- 这样同一份页面既能作为独立路由（历史行为），也能嵌在窗口里做页内导航。

### 4.3 禁转标签页（三道防线）

1. `WindowManager.getViewConfig("admin_panel").disableTransfer = true` —— UI 层隐藏「作为标签页打开」按钮。
2. `WindowManager.onSwitchMode` 首行 `if (win.viewType === "admin_panel") return;` —— 事件层防御。
3. `pageStrip.openTab` 遇到 `window/admin_panel` 直接转 `freeWindowStore.openFromContext("admin_panel")` —— store 层兜底，任何调用方都无法把它变成 Tab。
4. `freeWindow.SINGLETONS` 含 `admin_panel` —— 重复点击程序列表入口只聚焦既有窗口。

### 4.4 文案

四语种 `adminPanel.*`（zh-CN / en-US / zh-TW / ja-JP）统一在 `web/src/i18n/locale/*.json`；外壳不写死任何文案。

## 5. 验收记录（2026-12-21，浏览器实测）

环境：`npx vite --port 2001 --host 127.0.0.1`（临时 dev server，验收后已关闭）。

| 项 | 结果 |
| --- | --- |
| 程序列表出现「管理面板」入口 | ✅ |
| 点击后 singleton 自由窗口打开 | ✅ 重复点击仍 1 个 `.free-window-shell` |
| 双栏：左分组导航 + 右内容 | ✅ 左栏 6 组，右栏面包屑 + 内容 |
| 分组计数 | ✅ 概览 1 / 用户 5 / 内容 4 / 联邦 4 / 设置 9 / 维运 2 |
| 标题栏无「作为标签页打开」 | ✅ 仅 最小化 / 最大化 / 关闭 |
| 搜索「用户」过滤 | ✅ 仅剩「用户管理」与「用户与权限」组 |
| 用户管理 → 用户详情 → 返回 | ✅ 右栏原地换页，面包屑与 `aria-current` 正确复位 |
| 明暗双主题 | ✅ 暗色 body `rgb(0,20,33)` / 亮色 `rgb(237,241,246)` |
| 控制台 warning/error | ✅ 0 条 |
| `tsc --noEmit` | ✅ 0 error |
| `vitest run` | ✅ 87 / 87 |
| `vite build` | ✅ ✓ 1.84s |

截图归档：
- 亮色：`~/.cache/opencode/browser-exports/.../05b859ac.../0/screenshot.png`
- 暗色：`~/.cache/opencode/browser-exports/.../62075c9a.../0/screenshot.png`

## 6. 已知边界

- 现有 `web/src/pages/panel/` 子页仍是旧样式与 mock 数据，含 raw Tailwind 色值；本轮只完成**外壳与导航接驳**，不把这些页面视为已 token 化。
- 概览页指标卡「运行天数」在窄卡片内换行偏大，属于既有 panel 页样式，不在本轮外壳范围。
- 窗口 `bg-sheet/90 backdrop-blur` 会透出背后标签页的大字（如 Design Playground 标题）；这是全局窗口玻璃质感，非管理面板特有。
- 鉴权未做（开发期公开）；上线前需接入角色校验与后端权限。
