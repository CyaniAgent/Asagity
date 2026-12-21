# 浮层表面系统：消除「卡中卡」（2026-12-21）

- 项目：Asagity；分支：`Dev`；状态：**方案定稿，待实施**（本轮只调研与写文档，不改代码）。
- 相关文档：`docs/design/connection-status-card.md`、`docs/design/topbar-and-user-menu.md`。
- 落点：`ConnectionPill.tsx` / `ServiceStatusCard.tsx` / `UserAvatar.tsx` / 主题 `defineTheme`。

## 1. 问题诊断

当前两处浮层都是「外层 Astryx Popover surface + 内层自建卡/容器」：

| 位置 | 外层 | 内层 | 症状 |
| --- | --- | --- | --- |
| 连接状态卡 | `Popover`（自带 surface：底色/边框/圆角/阴影/padding） | `<article class="w-[280px] rounded-2xl border border-line bg-popover/95 p-4 shadow-2xl backdrop-blur-glassheavy">` | 两层边框、两层阴影、两层底色、双层 padding |
| 用户菜单 | `Popover`（同上） | `<div class="p-2">` + 每项 `rounded-lg px-3 py-2` | 双层 padding；每行都像小卡 |

根因：Astryx 的 `Popover` 已经提供完整 surface，我们把「卡片视觉」又实现了一遍。

## 2. 一手依据

### 2.1 Astryx 官方 Design Conventions（本轮实抓）

- 🟡 **Nested cards — "containers inside containers instead of spacing to group"**：明确列为间距异味，正确做法是用间距分组。
- **Minimize visuals per state**：同一状态不应有多重视觉表达。
- **Themes control look, core controls structure**：外观应由主题决定，不在调用点了一遍遍。
- **Design-vs-Structure Boundary**：改外观应在 Theme（`components: {popover: {base: {...}}}`），不是堆 className。
- `pnpm exec astryx component Popover` 官方示例：`padding={0}` + `content={<List>...}</List>`，**无任何内层 Card**。

### 2.2 Modern Web Guidance（本轮已检索并读全文）

- `card`：卡片是**视觉模式而非固定语义组件**；内容用 `<hgroup>`/`<dl>`/`<footer>` 直接子元素，"a lone `<p>` is the `<p>`"，不要 `.card__body` 包装。
- `css`：用 cascade layers（项目已有 `@layer theme, base, reset, astryx-base, astryx-theme, components, utilities`）、`:where()` 降特异、`revert-layer` 撤销，不用全局重置与 `!important` 大战。
- `usage-aware-component-variations`：用 `@container style(--surface-context: overlay)` 让组件按语义上下文切换变体，两侧解耦；带 `:where()` selector fallback。
- `viewport-aware-dropdowns`：浮层定位用 Popover + `position-area` + `position-try-fallbacks`，不手写 JS 坐标。
- `content-first-noise-reduction`：持久栏紧凑，次级信息收进按需浮层（已满足）。

## 3. 新设计系统的核心契约：Surface 层级

这是「基于 Astryx 打造新型设计系统」的地基——Astryx 提供结构与可访问性，主题提供 Glacier 视觉，我们不复制视觉层。

| 层级 | 名称 | 视觉 | 提供者 | 禁止 |
| --- | --- | --- | --- | --- |
| L0 | 页面底 | `bg-background-body` | 页面 | — |
| L1 | 结构容器 | `bg-sheet` + `border-line` + `rounded-2xl` | 页面布局 | 不在 L1 之外重复造底 |
| **L2** | **浮层表面** | `bg-popover` + `border-line` + `rounded-2xl` + `shadow-2xl` | **Astryx `Popover` 独占** | **L2 内不得再出现「边框+底色+阴影+padding」四件套的完整卡** |
| L3 | 行内态 | `bg-fg/5` / `bg-fg/10` alpha tint，无边框、无阴影 | 行/按钮 hover/selected | 不用实心底再做一张卡 |

**例外**：segmented / choice 控件（宽度预设等）可保留 token 边框作为控件边界（WCAG 3:1），
圆角按同心规则取 `rounded-lg`(8px = surface16 − padding8)；这不构成第二张卡。

**一句话规则：一个浮层只有一张卡，那张卡就是 Popover 的 surface。**

## 4. 重设计方案

### 4.1 主题层统一（治本）

在赛季主题 `yukinoshita-glacier.ts` 的 `defineTheme()` 加：

```
components: {
  popover: {
    base: {
      borderRadius: "16px",   // 项目 §2 container=16px；Astryx --radius-container 是 12px，不用
      backgroundColor: "var(--color-background-popover)",
      borderColor: "var(--color-border)",
      boxShadow: "var(--shadow-2xl)",             // 语义 elevation，不与 hairline 边框重复
    },
  },
}
```

- 所有浮层（状态卡 / 用户菜单 / 程序列表 / Tab 更多菜单）**一次到位**，调用点不再手写 surface 样式。
- 遵守 Astryx「Themes control look」与项目 design-tokens 的事实源地位；若主题字段 API 不支持某属性，退回 `xstyle`（StyleX 值），仍不写任意值。

### 4.2 状态卡改造（connection status）

- `Popover padding={4} width={280}`，删除 `ServiceStatusCard` 内层的 `article` 视觉类（保留 `<article>` 作为**无样式语义根**，或直接 `<section>`；视觉完全交给 surface）。
- 内容直接子元素：`<h2>` → `<dl>` 三行 → `<footer>`；`<hr aria-hidden>` 分隔（与方案一致）。
- 删除 `bg-popover/95`、`border`、`rounded-2xl`、`shadow-2xl`、`backdrop-blur-glassheavy` 全部内层视觉；状态行的图标+文字+token 色保留。

### 4.3 用户菜单改造

- `Popover padding={2} width={272}`，删除内层 `<div class="p-2">`。
- 菜单项 `<a>/<button>` 直接作为 surface 子元素；默认态无背景，hover/selected 仅 L3 alpha tint（`hover:bg-fg/5`），不再每项 `rounded-lg` 小卡。
- `<hr aria-hidden>` 直接子元素；radio 组 `<div role="group">` 只做语义分组，不做视觉容器。

### 4.4 语义上下文自适应（可选增强，防未来复发）

在浮层根注入 `--surface-context: overlay`，让内部组件自动用紧凑密度，不靠调用点逐个传参：

```css
:where(.astryx-popover) { --surface-context: overlay; }
@container style(--surface-context: overlay) {
  .row { padding-block: var(--spacing-1); }   /* 紧凑行 */
}
```

- 按 `usage-aware-component-variations`，style query 是渐进增强；`:where()` 选择器作为 fallback，保证 Safari/Firefox 旧版也合规。
- 新增浮层时自动继承紧凑风格，杜绝「又套一张卡」的复发。

### 4.5 定位与动效

- 继续使用 Astryx `Popover placement="below"`（内部已有 Layer 碰撞/翻转），不写 JS 坐标。
- 若未来需要更细的碰撞，走 `viewport-aware-dropdowns`：`@supports (position-area: block-end)` 内加 `position-try-fallbacks: flip-block, flip-inline`，**不引入 polyfill**，不支持的浏览器保留 Astryx 原定位。
- 动效只走 Astryx 主题 motion token（已尊重 reduced-motion），不再自建。

## 5. 方案对比

| 方案 | 做法 | 评价 |
| --- | --- | --- |
| **A 主题 override + 单层 surface（推荐）** | 主题统一 Popover 外观；调用点删内层卡 | 治本、全局一致、符合 Astryx 与项目 token 架构 |
| B 仅删内层卡 | 只删 class，不动主题 | 治标，下次新浮层还会复制 Astryx 默认外观 |
| C 自建 Surface 组件 | 写一个我们的 `Surface` 包 Popover | 与 Astryx 双轨，维护成本高，违背"基于 Astryx" |

## 6. 实施步骤（待批准后执行）

1. 主题 `defineTheme` 加 `components.popover.base`（先确认 API 支持字段，必要时 `xstyle`）。
2. `ServiceStatusCard.tsx`：删内层视觉卡，`Popover padding={4}`，内容直挂 `<h2>/<dl>/<hr>/<footer>`。
3. `UserAvatar.tsx`：`Popover padding={2}`，删 `<div class="p-2">` 与每项小卡视觉，改 L3 hover tint。
4. 全局排查其它 `Popover` 调用点（NotificationCenter / TabMoreMenu / MoreMenuPopover / 程序列表），按同一契约收敛。
5. 可选：加 `--surface-context` style query + `:where()` fallback。
6. 验证：`tsc` / `vitest` / `vite build` + Playwright DOM 断言（浮层内**无第二套 border+bg+shadow 容器**、计算样式、明暗 token、键盘与 light-dismiss、0 控制台错误）。

## 7. 验收标准

| 项 | 标准 |
| --- | --- |
| 单层表面 | 每个 Popover 内 0 个带 `border + background + box-shadow` 的祖先容器 |
| padding | 内层不再有 `p-4`/`p-2` 等自建 padding；统一由 `Popover padding` 提供 |
| 主题统一 | Popover 外观在 `defineTheme` 一处定义；调用点 0 手写 surface class |
| 语义 | 状态卡 `<h2>/<dl>/<footer>` 直接子元素；菜单 `<hr aria-hidden>` 直接子元素 |
| L3 态 | hover/selected 仅 alpha tint，无实心底 + 边框 + 阴影 |
| 定位/动效 | 仍由 Astryx Popover 处理；0 自建坐标计算 |
| 回归 | 明暗双面、键盘、light-dismiss、0 控制台错误 |

## 8. 实施记录（2026-12-21）

- `defineTheme.components.popover.base` 统一 borderRadius(16px)/backgroundColor/borderColor/boxShadow，
  `pnpm theme:build` 重建产物（3 component overrides）。**注意** Astryx `--radius-container` 是 12px，
  与项目 §2 的 16px 不同，所以显式写 `16px`。
- `ServiceStatusCard.tsx`：删内层 `<article>` 视觉类，`Popover padding={4} width={280}`；
  `<h2>/<dl>/<hr>/<footer>` 直接子元素。
- `UserAvatar.tsx`：`Popover padding={2}`；删 `<div class="p-2">` _wrapper_ 与每项 `rounded-lg`，
  改 L3 alpha hover tint；`<hr aria-hidden>` 直接子元素。
- `TabMoreMenu.tsx` / `TaskManager.tsx`：同样删内层 `p-2` 与项 `rounded-lg`；分隔改 `<hr>`。
- **浏览器实测**：状态卡与用户菜单 popover 计算值 `bg=rgb(0,42,61)` / `radius=16px` /
  `padding=16px|8px`；两处浮层内「border+background+shadow」容器数 **0**（卡中卡消除）；
  明暗双面、键盘 Esc 与焦点归还、0 控制台错误。
- **门禁**：`tsc 0` / `vitest 87/87` / `vite build ✓ 1.96s`。

## 9. 未决项

- 主题 override 对 `backgroundColor`/`borderColor`/`boxShadow` 的支持程度需在实施时用 `pnpm exec astryx component Popover --detail full` + 浏览器计算值确认；不支持的字段走 `xstyle` 或语义 token class。
- 是否全局推广到所有 Popover 调用点（建议一次做完，避免双轨）。
