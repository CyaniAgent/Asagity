# 顶栏与用户菜单设计方案（2026-12-14）

- 项目：Asagity；分支：`Dev`；状态：**第一版已实施（2026-12-14）**（顶栏 + 用户头像菜单已落地，见文末实施记录）。
- 范围：主外壳顶栏（`TopBar` 及右侧状态组件）+ 点击用户头像后的账户菜单。
- 相关实现落点：`web/src/components/topbar/{TopBar,BrandBlock,ConnectionPill,ThemeToggle,NotificationCenter,UserAvatar}.tsx`。

## 1. 目标与用户诉求

1. 顶栏右侧状态图标去掉外层药丸容器，只保留纯粹图标。
2. 删除顶栏深浅色切换按钮。
3. 顶栏左侧只显示实例 logo 与实例名称（不再显示 alias 第二行）。
4. 用户头像菜单结构：

   ```
   用户头像 + 昵称（同一行）
   ── 分隔符 ──
   其它用户列表（仅多用户时显示）
   多用户管理
   ── 分隔符 ──
   设置
   退出
   ```

## 2. 依据与出处

### 2.1 Modern Web Guidance（本轮已检索并读全文）

- `navbar`：一个语义 `<nav>` 树、持久栏跨尺寸自适应；当前页用 `aria-current="page"`，**不能只靠颜色**表示当前项。
- `menu`：菜单是单一 tab stop + 方向键导航的复合控件；触发器是普通 `<button>`，`ArrowDown` 进入菜单，`Esc` 关闭并归还焦点，`Tab` 离开菜单；**分组用 `<hr aria-hidden="true">`，不要用带样式的 `<div>`**；一组互斥项用 `role="menuitemradio"` + `aria-checked` 并放在带 `aria-label` 的 `role="group"` 内；勾选标记用 `[aria-checked="true"]::before` 渲染，不要额外图标重复播报；行内图标预留固定槽位，标签对齐。
- `icons`：装饰性图标必须 `aria-hidden="true"`；**图标型控件必须有可访问名称**（`aria-label` 或 CSS alt），所有图标在明暗两面均需 ≥3:1 对比度。
- `content-first-noise-reduction`：持久栏保持单行、高度 <12% 视口；次级 UI 收进 popover/drawer；不要常驻用户没要求的浮层。

### 2.2 Mastodon / Misskey 范式

账号菜单的成熟共识：身份区置顶（头像 + 显示名 + `@handle`）→ 账号切换分组 → 设置 / 退出置底并用分隔符隔开；条件项（多账号）不存在时不渲染。这与用户提出的顺序一致，判定为**妥当**。

> 诚实标注：本轮 `raw.githubusercontent.com` 的 Mastodon/Misskey 源码端点与 Mastodon 文档端点均超时/404，未能重新抓到一手源码行号；上述范式依据公开产品交互共识、此前已抓取的 Misskey `column.vue` 与指南条款，未编造具体源码引用。

## 3. 决策记录（用户已确认）

| 议题 | 决策 |
| --- | --- |
| 状态图标语义 | **信息型**：连接/dev 状态用 `role="img"` + `aria-label`，不可点击；只留纯图标 |
| 未读 badge | **保留**，数字 + 图标双通道，不靠颜色单通道；`bg-red-500` → `bg-bad` token |
| 主题切换按钮 | **删除顶栏按钮**，切换能力迁移到设置页（个性化），不丢功能 |
| 多用户项 | **禁用 + 开发中标记**；单用户不显示「其它用户列表」，「多用户管理」禁用并标 comingSoon |

## 4. 顶栏详细方案

### 4.1 左侧

只保留 `BrandBlock` 的 logo 与实例名，单行显示；alias 不再作为第二行常驻。alias 信息不丢弃：写入 logo/名称链接的 `title` 属性，并保留在 About 页。链接目标建议由 `/about` 改为 `/`（Mastodon/Misskey 惯例：点 logo 回首页）；此改为建议项，实施时若团队有意为 `/about` 可保留。

- logo 32px + 名称 15px/600，token 化 `text-fg`；`aria-label` 用实例名。
- 不新增副标题、状态点或彩色描边。

### 4.2 右侧（从左到右）

只保留三个元素：

| 元素 | 形态 | 语义 |
| --- | --- | --- |
| 连接状态 | 纯图标（signal / wifi_off）+ dev 态 terminal 图标 | `role="img"` + `aria-label`（如「服务器已连接」「开发模式」），**不可点击**；dev 文字去掉，信息进 tooltip/title |
| 通知 | 纯图标按钮 + 未读数字 badge | `<button type="button" aria-label="通知（3 条未读）" title="通知">`；badge 保留，`bg-bad` + `text-onbad` token |
| 用户头像 | 圆形头像按钮（保留现有 ring） | `<button type="button" aria-haspopup="menu" aria-expanded …>`，打开账户菜单 |

- **删除** `ThemeToggle` 组件从 `TopBar` 的装配（`ThemeToggle.tsx` 文件可保留，但不再挂载；主题切换入口移到设置页 `personalization`）。
- `ConnectionPill` 从 `<div class="rounded-full …">` 药丸改为非交互图标组；不再有背景、边框、阴影、模糊容器。若 dev 态需要两个图标（连接 + terminal），仍各自是纯图标，不加容器。
- `NotificationCenter` 触发按钮已是纯图标，去掉任何外层容器；未读 badge 不是容器，保留。
- 所有图标按钮 `aria-label` + `title` 齐备，保留 `focus-visible` 描边。

### 4.3 布局约束

顶栏 `<header>` 单行，`h-14`(56px)，在 900px 视口下 <12%；`flex items-center justify-between`；不做滚动隐藏（新外壳工作区独立滚动，顶栏不随内容滚）。

## 5. 用户菜单详细方案

### 5.1 结构（严格按用户顺序）

```
┌──────────────────────────────┐
│ [头像] 昵称 @username        │ ← 身份行（链接到个人页）
├──────────────────────────────┤ ← <hr aria-hidden="true">
│ ● CyaniAgent      ✓          │ ← 多用户：menuitemradio 组（当前项勾选）
│ ○ AnotherUser                 │
│ 多用户管理  [开发中]          │ ← 禁用命令（aria-disabled）
├──────────────────────────────┤
│ 设置                          │ ← 链接 → /settings/profile
│ 退出                          │ ← 危险命令，text-bad token
└──────────────────────────────┘
```

- **单用户时**：不渲染「其它用户列表」整组及其上方分隔符；只保留身份行 → 分隔符 → 设置 → 退出。
- **「多用户管理」**：作为禁用项常驻（用户要求的结构项），`aria-disabled="true"` + `title="开发中"`，视觉标 comingSoon 文案，避免误导为可用。

### 5.2 语义与交互（按 `menu` 指南）

- 容器：Astryx `Popover` / `DropdownMenu`，`popover="auto"` light-dismiss，`Esc` 关闭、焦点归还头像按钮。
- 菜单内部使用单一 `focusgroup="menu nomemory"`（`role="menu"/"menuitem"` 由原生推断；不支持时按指南 fallback 安装）。
- 身份行：`<a href="/user/{username}">`，带头像 + 名字 + `@handle`，属于菜单项（链接），点击后关闭菜单。
- 多用户组：`<div role="group" aria-label="切换账号">` 内放 `role="menuitemradio" aria-checked` 按钮；当前账号 `aria-checked="true"`，勾选标记由 CSS `[aria-checked="true"]::before` 渲染（`content: "✓" / ""`），**不要额外 Icon**；不能只靠颜色表示当前账号。
- 分隔符：`<hr aria-hidden="true">`，不用 div。
- 「设置」：`<a href="/settings/profile">`；「退出」：`<button type="button" class="text-bad hover:bg-bad/10">`（危险色走 token）。
- 行内图标固定槽位（`--menu-icon-size: 1.25rem`），标签左缘对齐；「开发中」提示放 `.hint` 尾槽并 `aria-hidden`。
- 键盘：`Tab` 到头像按钮不打开；`Enter/Space/ArrowDown` 打开，键盘打开焦点进首项；`ArrowUp/Down` 循环、`Home/End` 首末项、`Esc` 关闭归还焦点、`Tab` 离开菜单。
- 动效：≤150ms `opacity + translate`，`@starting-style` + `transition-behavior: allow-discrete` 分开声明；`prefers-reduced-motion` 下瞬开瞬关。

## 6. 主题令牌与禁止项

- 只走语义 token：`bg-sheet` / `text-fg` / `text-fgdim` / `border-line` / `bg-brand` / `text-bad` / `bg-bad/10` / `text-onbad`。
- **禁止** raw `gray-*`、`red-500`、`bg-white/40`、`backdrop-blur-*` 药丸容器、渐变与发光（design-standard §1.4）。
- 图标统一 `Icon.tsx` 的 Lucide 线性集，`fontSize` 16/18/20，无 emoji、无 filled 变体。

## 7. 实施步骤（待批准后执行）

1. `TopBar.tsx`：移除 `ThemeToggle` 装配；右侧改为状态图标组 + 通知 + 头像。
2. `ConnectionPill.tsx`：重写为非交互 `role="img"` 纯图标（连接状态 + dev 态 terminal），删除药丸容器与 dev 文字。
3. `BrandBlock.tsx`：删 alias 第二行；alias 写入 `title`；链接目标评估改 `/`。
4. `NotificationCenter.tsx`：badge 改 `bg-bad` token；确保 `aria-label` 含未读数；触发按钮保持纯图标。
5. `UserAvatar.tsx`：按 §5 重写菜单（Astryx Popover + focusgroup + radio 组 + `<hr>` + 禁用项）。
6. 设置页 `personalization`：补主题切换入口（顶栏删除后不丢功能）。
7. i18n：四语种补 `topbar.*` / `userMenu.*` 键（含「多用户管理」「开发中」「切换账号」）。
8. 回归：`tsc` / `vitest` / `vite build` + Playwright 明暗断言（顶栏元素数量、无药丸容器、菜单结构顺序、radio 勾选、键盘导航、0 控制台错误）。

## 8. 验收标准

| 项 | 标准 |
| --- | --- |
| 顶栏左侧 | 仅 logo + 实例名，无 alias 第二行 |
| 顶栏右侧 | 仅连接图标 / 通知 / 头像三项；无 ThemeToggle；无药丸容器（背景/边框/阴影/blur） |
| 状态语义 | 连接状态 `role="img"` + `aria-label`，不可点击；dev 文字不常驻 |
| 未读 badge | 保留，数字可见，`bg-bad` token，`aria-label` 含未读数 |
| 菜单结构 | 身份行 → `<hr>` → 多用户组（条件）→ `<hr>` → 设置 → 退出；单用户无多用户组 |
| 多用户 | 当前账号 `aria-checked="true"` 且 CSS 勾选标记；管理项 `aria-disabled` + 开发中 |
| 键盘 | `ArrowDown` 进入、`Esc` 归还、`Tab` 离开、`ArrowUp/Down/Home/End` 正常 |
| 令牌 | 0 raw 色值 / 0 渐变 / 0 发光；图标对比度 ≥3:1 |

## 9. 实施记录（2026-12-14）

| 落点 | 实施 |
| --- | --- |
| `TopBar.tsx` | 移除 `ThemeToggle` 装配；右侧仅 `ConnectionPill` / `NotificationCenter` / `UserAvatar` |
| `BrandBlock.tsx` | 去掉 alias 第二行，alias 写入外层 `title`；链接目标改 `/`（用户确认） |
| `ConnectionPill.tsx` | 重写为 `<span role="img" aria-label>` 纯图标组；dev 态只多 terminal 图标，无药丸/无文字 |
| `NotificationCenter.tsx` | badge 改 `bg-bad`/`text-onbad` token；`aria-label` 含未读数；触发按钮保留纯图标 |
| `UserAvatar.tsx` | Astryx `Popover` 菜单：身份行 → `<hr>` →（条件多用户组）→ 多用户管理（禁用 + 开发中）→ `<hr>` → 设置 → 退出；单选位固定 1.25rem 槽 + CSS `::before` 勾选 |
| `Icon.tsx` | 新增 `user_cog`（Lucide `UserCog`）映射（用户确认），用于多用户管理 |
| i18n 四语种 | `userMenu.account / switchAccount / manageAccounts / comingSoon` |

**验证**：`tsc --noEmit` 0 / `vitest run` 87/87 / `vite build` ✓ 1.46s；
Playwright 明版 **16/16**、暗版 **5/5** ALL PASS：无药丸容器、状态为信息型 img、主题按钮消失、
badge 走语义 token、菜单四项顺序与原生 `<hr>`、单用户无 radio、管理项禁用 + 开发中、
`user_cog` 图标存在、明暗计算值走赛季 token、0 控制台错误。
截图 `topbar-user-menu-{light,dark}.png`。分类 **verified**，无 revert。

## 10. 未决项

- 多用户真实数据源：当前无后端账号切换能力，菜单按禁用占位实现；未来接入时只需把
  禁用项改为真实 menuitemradio 组（`.user-menu-radio` 与 CSS 勾选标记已备好）并移除「开发中」提示。
