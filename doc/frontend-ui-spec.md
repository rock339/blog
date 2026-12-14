# 前端 UI 与交互开发规范

> 版本：v1.0  
> 适用范围：桌面端与移动端 Web 界面  
> 强制级别：`MUST` 为强制规则，`SHOULD` 为默认规则；偏离 `SHOULD` 必须在代码注释中说明原因。  
> 冲突优先级：禁用项 > 显式数值规范 > 动效描述。  
> 参数说明：原文给出的数值全部保留；为实现可执行而补充的基线值统一以 `--ds-*` 变量提供，不得在组件内硬编码。

---

## 1. 全局设计变量

### 1.1 命名规范

所有设计变量使用统一前缀与分层命名：

```
--ds-{类别}-{语义}-{角色}-{状态}
```

| 类别 | 用途 | 示例 |
|---|---|---|
| `color` | 颜色 | `--ds-color-text-primary` |
| `space` | 间距 | `--ds-space-6` |
| `radius` | 圆角 | `--ds-radius-2` |
| `font` | 字体 | `--ds-font-size-body` |
| `size` | 尺寸 | `--ds-size-24` |
| `layout` | 布局 | `--ds-layout-chart-ratio` |
| `shadow` | 阴影 | `--ds-shadow-card` |
| `motion` | 动效 | `--ds-motion-duration-base` |
| `z` | 层级 | `--ds-z-sticky` |

规则：

1. `MUST` 组件样式只引用语义变量，禁止直接写十六进制色值、任意间距、任意圆角。
2. `MUST` 组件私有变量使用 `--ds-{组件名}-*`，例如 `--ds-sidebar-width`。
3. `MUST` 同一语义只保留一个变量名；禁止同义变量并存。
4. `MUST` 变量值带单位；`0` 除外。
5. `MUST` 主题差异只通过覆盖变量实现，禁止在组件内写 `.dark .component` 色值分支。

### 1.2 间距体系

统一间距刻度（单位 `px`）：

| 变量 | 值 | 用途 |
|---|---:|---|
| `--ds-space-1` | 4 | 组内最小间距、图标与徽标间距 |
| `--ds-space-2` | 8 | 同级元素默认间距、紧凑内边距 |
| `--ds-space-3` | 12 | 图标与文字间距、表单内间距 |
| `--ds-space-4` | 16 | 卡片内边距、页面横向内边距 |
| `--ds-space-6` | 24 | 卡片间隔、模块间隔、侧栏组间距 |
| `--ds-space-8` | 32 | 大模块间隔、图表区块间隔 |
| `--ds-space-10` | 40 | 顶栏控件高度、页面大区块间隔 |
| `--ds-space-12` | 48 | 页面级留白 |

强制规则：

1. `MUST` 所有 `margin`、`padding`、`gap` 只能取上述刻度；不得出现 `5px`、`7px`、`10px`、`14px`、`18px`、`20px` 等非刻度值。
2. `MUST` 所有间距为 `4` 或 `8` 的倍数；不规则值就近归入最近刻度，距离相等时取较小刻度。
3. `MUST` 卡片间隔为 `24px`（`--ds-space-6`）。
4. `MUST` 同级元素保持等距；组间间距大于组内间距。
5. `MUST` 侧边栏组内元素间距 `4px`，组间距 `24px`。
6. `MUST` 使用 `gap` 控制 flex/grid 子项间距，禁止用相邻 `margin` 模拟等距。
7. `MUST` 禁止使用负 `margin` 调整间距。
8. `SHOULD` 页面横向内边距桌面端 `24px`，移动端 `16px`。

### 1.3 字体规范

```css
--ds-font-sans: -apple-system, BlinkMacSystemFont, "Segoe UI", "PingFang SC",
  "Hiragino Sans GB", "Microsoft YaHei", ui-sans-serif, system-ui, sans-serif;
--ds-font-mono: ui-monospace, SFMono-Regular, "SF Mono", Menlo, Consolas,
  "Liberation Mono", monospace;

--ds-font-size-caption: 12px;
--ds-font-size-body: 14px;
--ds-font-size-subtitle: 16px;
--ds-font-size-title: 20px;
--ds-font-size-display: 32px;

--ds-line-height-caption: 16px;
--ds-line-height-body: 20px;
--ds-line-height-subtitle: 24px;
--ds-line-height-title: 28px;
--ds-line-height-display: 40px;
```

强制规则：

1. `MUST` 全局使用无衬线字体 `--ds-font-sans`。
2. `MUST` 所有数字统一使用等宽字体 `--ds-font-mono`，并启用等宽数字：
   ```css
   font-variant-numeric: tabular-nums;
   font-feature-settings: "tnum" 1;
   ```
3. `MUST` 指标值、表格数值、图表坐标轴、金额、百分比全部使用等宽数字，避免数值刷新时宽度跳动。
4. `MUST` sidebar 标签字号 `14px`、行高 `20px`；顶栏控件文字字号 `14px`、行高 `20px`。
5. `MUST` 标题使用均衡换行，禁止末尾单行仅剩一个词汇；实现方式见 4.5。
6. `MUST` 同一层级文字只使用一个字号与字重组合，不得混用。

### 1.4 色彩体系

#### 1.4.1 浅色主题（保持不变）

浅色主题沿用现有色值，不新增、不修改：

```css
:root,
[data-theme="light"] {
  --ds-color-bg-base: #f6f7f9;
  --ds-color-surface: #ffffff;
  --ds-color-surface-subtle: #f9fafb;
  --ds-color-surface-hover: #f2f4f7;
  --ds-color-surface-1: var(--ds-color-surface);
  --ds-color-surface-2: var(--ds-color-surface-subtle);

  --ds-color-text-primary: #171a1f;
  --ds-color-text-secondary: #5f6672;
  --ds-color-text-muted: #8a919d;

  --ds-color-border: #e3e6ea;
  --ds-color-border-strong: #d4d8de;

  --ds-color-accent: #1688f8;
  --ds-color-accent-hover: #0877e6;
  --ds-color-accent-soft: #eaf4ff;
}
```

#### 1.4.2 深色主题

```css
[data-theme="dark"] {
  --ds-color-bg-base: #121418;
  --ds-color-surface-1: #1b1e24;
  --ds-color-surface-2: #252931;
  --ds-color-surface: var(--ds-color-surface-1);
  --ds-color-surface-hover: #2b3038;

  --ds-color-text-primary: #e6e8ec;
  --ds-color-text-secondary: #aeb4be;
  --ds-color-text-muted: #8a919d;

  --ds-color-border: #2b3038;
  --ds-color-border-strong: #363c46;

  --ds-color-accent: #3a9aff;
  --ds-color-accent-hover: #5babff;
  --ds-color-accent-soft: #142a41;
}
```

层叠顺序固定为：

```
#121418（页面背景）→ #1B1E24（一级表面）→ #252931（二级表面）
```

强制规则：

1. `MUST` 深色背景使用 `#121418`，禁止使用纯黑 `#000000` 作为页面或卡片背景。
2. `MUST` 主文字使用 `#E6E8EC`；其与 `#121418` 的对比度约 `15.0:1`，满足“主文字对比度 ≥ 15:1”的基准要求。
   > `15:1` 以基准背景 `#121418` 为校验对象；在 `#1B1E24` / `#252931` 表面层按 WCAG AA `≥ 4.5:1` 校验。
3. `MUST` 次要文字与所在背景对比度 ≥ `4.5:1`。
4. `MUST` 所有文字与背景满足 WCAG AA：普通文字 ≥ `4.5:1`，大字号文字 ≥ `3:1`。
5. `MUST` 深色主题使用 `1px` 淡边框 `--ds-color-border` 表达层级，禁止以纯阴影作为主要分隔。
6. `MUST` 强调色柔化使用，不得使用荧光色或提高饱和度；深色强调色固定为 `#3a9aff`。
7. `MUST` 单一主色只用于选中态、主操作、关键数据；其余 UI 使用灰阶。成功/警告/错误等状态色只用于状态语义，不作为装饰色。
8. `MUST` 所有颜色进入主题变量；组件内禁止写死色值。
9. `MUST` 浅色主题保持不变，仅允许修改变量映射，不得修改浅色主题色值。

图表专用变量：

```css
:root,
[data-theme="light"] {
  --ds-color-chart-grid: rgba(95, 102, 114, 0.18);
  --ds-color-chart-new: var(--ds-color-accent);
  --ds-color-chart-old: var(--ds-color-text-muted);
  --ds-color-chart-segment-1: var(--ds-color-accent);
  --ds-color-chart-segment-2: var(--ds-color-text-secondary);
  --ds-color-chart-segment-3: var(--ds-color-text-muted);
  --ds-color-chart-segment-4: var(--ds-color-border-strong);
  --ds-color-on-light: #000000;
  --ds-color-on-dark: #ffffff;
  --ds-color-topbar-cover: transparent;
}

[data-theme="dark"] {
  --ds-color-chart-grid: rgba(174, 180, 190, 0.18);
  --ds-color-chart-new: var(--ds-color-accent);
  --ds-color-chart-old: var(--ds-color-text-muted);
  --ds-color-chart-segment-1: var(--ds-color-accent);
  --ds-color-chart-segment-2: var(--ds-color-text-secondary);
  --ds-color-chart-segment-3: var(--ds-color-text-muted);
  --ds-color-chart-segment-4: var(--ds-color-border-strong);
  --ds-color-on-light: #000000;
  --ds-color-on-dark: #ffffff;
  --ds-color-topbar-cover: transparent;
}
```

### 1.5 圆角体系

```css
--ds-radius-1: 4px;
--ds-radius-2: 8px;
--ds-radius-3: 12px;
--ds-radius-4: 16px;
```

强制规则：

1. `MUST` 同级元素圆角保持一致；卡片、面板、按钮、输入框默认使用 `--ds-radius-2`（`8px`）。
2. `MUST` 嵌套圆角保持同心，计算公式：
   ```
   外圆角半径 = 内圆角半径 + 内边距
   内圆角半径 = 外圆角半径 - 内边距
   ```
3. `MUST` 指标卡基准：内圆角 `8px`，内边距 `8px`，外圆角 `16px`。
4. `MUST` 只允许使用 `4 / 8 / 12 / 16px` 四档；禁止 `10px`、`14px`、`18px` 等非规范值。
5. `MUST` 同一级面板圆角一致，不得因内容不同修改圆角。

### 1.6 尺寸规范

```css
--ds-size-16: 16px;
--ds-size-24: 24px;
--ds-size-32: 32px;

--ds-hit-area-min: 44px;
--ds-topbar-control-height: 40px;
--ds-sidebar-width: 240px;
--ds-sidebar-width-collapsed: 64px;
```

强制规则：

1. `MUST` 图标容器只允许 `16 / 24 / 32px` 三档；同类图标容器尺寸统一。
2. `MUST` 不规则尺寸就近归档：`< 20px` 归 `16px`，`20–27px` 归 `24px`，`≥ 28px` 归 `32px`；距离相等取较小档。
3. `MUST` 侧边栏图标为显式例外，固定 `20px`，不参与就近归档。
4. `MUST` 顶栏所有控件高度统一为 `40px`。
5. `MUST` 所有可点击元素最小点击区域为 `44 × 44px`；视觉控件可为 `40px`，但必须用透明伪元素或内边距补足命中区域。
6. `MUST` 侧边栏展开宽度 `240px`，收起宽度 `64px`。
7. `MUST` 收入构成堆叠条高度 `8px`，明细行高 `32px`。
8. `SHOULD` 销售趋势图最小高度 `240px`，随容器宽度自适应。

### 1.7 布局比例

```css
--ds-layout-chart-ratio: 2fr;
--ds-layout-composition-ratio: 1fr;
--ds-layout-gap: var(--ds-space-6);
```

强制规则：

1. `MUST` 桌面端下方图表区域占 `2/3`，收入构成区域占 `1/3`：
   ```css
   display: grid;
   grid-template-columns: var(--ds-layout-chart-ratio) var(--ds-layout-composition-ratio);
   gap: var(--ds-layout-gap);
   ```
2. `MUST` 图表区域与收入构成区域顶部对齐、卡片间距 `24px`。
3. `SHOULD` 视口宽度 `< 1024px` 时改为单列堆叠，顺序保持“图表 → 收入构成”，间距仍为 `24px`。

### 1.8 阴影与主题规则

```css
:root,
[data-theme="light"] {
  --ds-shadow-card:
    0 1px 2px rgba(15, 23, 42, 0.04),
    0 8px 24px rgba(15, 23, 42, 0.06);
  --ds-shadow-popover:
    0 16px 40px rgba(15, 23, 42, 0.16),
    0 2px 8px rgba(15, 23, 42, 0.06);
}

[data-theme="dark"] {
  --ds-shadow-card: none;
  --ds-shadow-popover: none;
}
```

强制规则：

1. `MUST` 浅色主题卡片使用多层柔和阴影替代实线边框，不得以 `1px` 实线边框作为主要分隔。
2. `MUST` 深色主题卡片使用 `1px` 淡边框，`--ds-shadow-card: none`。
3. `MUST` 阴影颜色必须随主题变化；深色主题禁止使用高不透明度纯黑阴影。
4. `MUST` 禁止玻璃拟态、装饰性渐变、三维效果。具体见 4.1。

### 1.9 全局变量清单

```css
:root {
  /* 间距 */
  --ds-space-1: 4px;
  --ds-space-2: 8px;
  --ds-space-3: 12px;
  --ds-space-4: 16px;
  --ds-space-6: 24px;
  --ds-space-8: 32px;
  --ds-space-10: 40px;
  --ds-space-12: 48px;

  /* 字体 */
  --ds-font-sans: -apple-system, BlinkMacSystemFont, "Segoe UI", "PingFang SC",
    "Hiragino Sans GB", "Microsoft YaHei", ui-sans-serif, system-ui, sans-serif;
  --ds-font-mono: ui-monospace, SFMono-Regular, "SF Mono", Menlo, Consolas,
    "Liberation Mono", monospace;
  --ds-font-size-caption: 12px;
  --ds-font-size-body: 14px;
  --ds-font-size-subtitle: 16px;
  --ds-font-size-title: 20px;
  --ds-font-size-display: 32px;
  --ds-line-height-caption: 16px;
  --ds-line-height-body: 20px;
  --ds-line-height-subtitle: 24px;
  --ds-line-height-title: 28px;
  --ds-line-height-display: 40px;

  /* 圆角 */
  --ds-radius-1: 4px;
  --ds-radius-2: 8px;
  --ds-radius-3: 12px;
  --ds-radius-4: 16px;

  /* 尺寸 */
  --ds-size-16: 16px;
  --ds-size-24: 24px;
  --ds-size-32: 32px;
  --ds-hit-area-min: 44px;
  --ds-topbar-control-height: 40px;
  --ds-sidebar-width: 240px;
  --ds-sidebar-width-collapsed: 64px;

  /* 布局 */
  --ds-layout-chart-ratio: 2fr;
  --ds-layout-composition-ratio: 1fr;
  --ds-layout-gap: var(--ds-space-6);
  --ds-z-sticky: 50;
}
```

颜色变量见 1.4，阴影变量见 1.8，动效变量见 4.2；以上清单为几何、字体与布局基础变量。

---

## 2. 组件开发规范

### 2.1 侧边栏

> 当前实现布局：桌面端使用顶部导航栏；移动端使用宽 `260px` 的左侧滑出抽屉。
> 本节侧栏尺寸与收起规则适用于移动抽屉及历史侧栏组件，桌面端不再使用常驻侧栏。

#### 2.1.1 结构与尺寸

```css
--ds-sidebar-width: 240px;
--ds-sidebar-width-collapsed: 64px;
--ds-sidebar-padding-x: var(--ds-space-4);      /* 16px */
--ds-sidebar-item-height: 44px;
--ds-sidebar-item-gap: var(--ds-space-1);       /* 4px */
--ds-sidebar-group-gap: var(--ds-space-6);      /* 24px */
--ds-sidebar-icon-size: 20px;
--ds-sidebar-icon-glyph: 18px;
--ds-sidebar-icon-gap: var(--ds-space-3);       /* 12px */
--ds-sidebar-radius: var(--ds-radius-2);        /* 8px */
--ds-sidebar-label-size: var(--ds-font-size-body);       /* 14px */
--ds-sidebar-label-line-height: var(--ds-line-height-body); /* 20px */
```

强制规则：

1. `MUST` 图标容器 `20 × 20px`，图标图形 `18 × 18px`；文字行高 `20px`。图标视觉高度小于文字行高，满足“图标略小于文字”。
2. `MUST` 图标与文字间距 `12px`。
3. `MUST` 侧栏左右留白一致，均为 `16px`。
4. `MUST` 行高 `44px`，内容垂直居中；文字行高 `20px`，上下留白各 `12px`（`(44 - 20) / 2`），且上下相等；行内采用：
   ```css
   display: grid;
   grid-template-columns: var(--ds-sidebar-icon-size) 1fr;
   column-gap: var(--ds-sidebar-icon-gap);
   align-items: center;
   min-height: var(--ds-sidebar-item-height);
   padding-inline: 0;
   ```
5. `MUST` 行内不额外增加左右 `padding`；左右留白统一由侧栏容器 `16px` 提供，保证左右相等。
6. `MUST` 标签单行显示，禁止换行；超出使用省略号。
7. `MUST` 组内元素间距 `4px`，组间间距 `24px`；组间必须大于组内。
8. `MUST` 同级面板圆角统一为 `8px`，不得单独调整某一分组圆角。
9. `MUST` 点击区域覆盖整行，最小 `44 × 44px`。
10. `MUST` 保留原有内容、配色与交互，只统一字号、圆角、间距。
11. `MUST` 选中项使用 `--ds-color-accent-soft` 背景与 `--ds-color-accent` 文字；未选中项使用灰阶级文字。

#### 2.1.2 对齐规则

1. `MUST` 同一级图标共用同一左对齐线。
2. `MUST` 同一级文字共用同一左对齐线。
3. `MUST` 图标垂直中心对齐文字首行垂直中心。
4. `MUST` 多行内容场景下，图标顶部与首行文字中心对齐，不得以整个文本块中心对齐。

#### 2.1.3 收起/展开

1. `MUST` 收起顺序：先隐藏文字，再收窄宽度。
2. `MUST` 展开顺序：先加宽宽度，再显示文字。
3. `MUST` 长列表整块滑动：只对导航内容容器应用统一 `transform`/`opacity` 过渡，禁止逐项播放入场动画。
4. `MUST` 收起/展开开关固定在侧栏底部，不随列表滚动移动。
5. `MUST` 收起状态宽度 `64px`，展开状态宽度 `240px`。
6. `MUST` 收起状态保留图标，隐藏文字；点击区域仍为整行。
7. `MUST` 收起时关闭已打开的子菜单。
8. `MUST` 动画期间使用 `overflow: hidden`，防止文字溢出。

### 2.2 指标卡片

#### 2.2.1 结构

```html
<div class="metric-card-support">
  <article class="metric-card">
    <slot name="icon" />
    <slot name="value" />
    <slot name="meta" />
    <slot name="chart" />
  </article>
</div>
```

```css
--ds-metric-card-inset: var(--ds-space-2);          /* 8px */
--ds-metric-card-padding: var(--ds-space-4);        /* 16px */
--ds-metric-card-radius-inner: var(--ds-radius-2);  /* 8px */
--ds-metric-card-radius-outer:
  calc(var(--ds-metric-card-radius-inner) + var(--ds-metric-card-inset)); /* 16px */
```

强制规则：

1. `MUST` 外层为灰色底托，内层为白色卡片；深色主题外层使用 `--ds-color-surface-1`，内层使用 `--ds-color-surface-2`。
2. `MUST` 内边距使用 `--ds-metric-card-inset`（`8px`）。
3. `MUST` 圆角满足外圆角 = 内圆角 + 内边距：
   ```css
   --ds-metric-card-radius-outer:
     calc(var(--ds-metric-card-radius-inner) + var(--ds-metric-card-inset)); /* 16px */
   ```
4. `MUST` 内层卡片内容内边距 `var(--ds-metric-card-padding)`（`16px`）。
5. `MUST` 所有数值使用等宽字体并启用 `tabular-nums`。
6. `MUST` 浅色主题使用柔和阴影，深色主题使用 `1px` 淡边框。

#### 2.2.2 四种变体

组件必须提供 `variant` 属性，枚举固定为以下 4 种：

| `variant` | 布局 | 必用插槽 |
|---|---|---|
| `default` | 图标、数值、说明纵向排列 | `icon`、`value`、`meta` |
| `compact` | 数值与说明横向排列 | `value`、`meta` |
| `comparison` | 两个数值并列并展示变化量 | `value`、`meta` |
| `chart` | 数值与迷你图表组合 | `value`、`chart` |

强制规则：

1. `MUST` 插槽名固定为 `icon`、`value`、`meta`、`chart`，不得新增第 5 个插槽。
2. `MUST` 四种变体共用同一外层底托、圆角、边框/阴影和间距变量。
3. `MUST` 变体切换只改变内部布局，不改变卡片外框尺寸规则。
4. `MUST` `comparison` 变体的两个数值均使用等宽字体，并右对齐。

### 2.3 销售趋势图

```css
--ds-chart-header-height: 40px;
--ds-chart-min-height: 240px;
```

强制规则：

1. `MUST` 复用指标卡片的统一底托结构：外层灰底托 + 内层白卡，圆角与内边距遵循 2.2。
2. `MUST` 标题、数值、时间范围控件、图例共用同一条水平中心线：
   ```css
   display: flex;
   align-items: center;
   min-height: var(--ds-chart-header-height); /* 40px */
   ```
3. `MUST` 图表网格只使用水平浅虚线：
   ```css
   stroke: var(--ds-color-chart-grid);
   stroke-width: 1;
   stroke-dasharray: 4 4;
   ```
4. `MUST` 新客户与老客户使用不同颜色：
   - 新客户：`var(--ds-color-chart-new)`（主强调色）；
   - 老客户：`var(--ds-color-chart-old)`（灰阶）。
5. `MUST` 图例圆点尺寸 `8 × 8px`，图例文字 `12px`，数字 `12px` 等宽字体。
6. `MUST` 坐标轴文字使用 `12px` 等宽字体，右对齐数值。
7. `MUST` 禁止使用渐变面积填充、玻璃拟态或 3D 效果。
8. `SHOULD` 图表最小高度 `var(--ds-chart-min-height)`（`240px`），宽度 `100%`。

### 2.4 收入构成组件

```css
--ds-composition-bar-height: 8px;
--ds-composition-row-height: 32px;
```

强制规则：

1. `MUST` 使用堆叠条形图展示占比，条形高度 `var(--ds-composition-bar-height)`（`8px`），圆角 `4px`。
2. `MUST` 条形段之间不设间隙，各段宽度之和为 `100%`。
3. `MUST` 条形下方或右侧展示明细列表，列表顺序与条形段顺序一致。
4. `MUST` 明细行高 `var(--ds-composition-row-height)`（`32px`），标签左对齐，数值右对齐。
5. `MUST` 所有金额、百分比使用等宽字体与 `tabular-nums`：
   ```css
   font-family: var(--ds-font-mono);
   font-variant-numeric: tabular-nums;
   text-align: right;
   ```
6. `MUST` 颜色只使用 `--ds-color-chart-segment-1` 到 `--ds-color-chart-segment-4`。
7. `MUST` 不能仅依赖颜色区分数据，明细列表必须提供文字标签。

### 2.5 顶栏

```css
--ds-topbar-height: 56px;
--ds-topbar-padding-x: var(--ds-space-4); /* 16px */
--ds-topbar-control-height: 40px;
```

强制规则：

1. `MUST` 所有控件高度统一为 `40px`。
2. `MUST` 图标按钮为 `40 × 40px`，圆角 `8px`。
3. `MUST` 搜索框折叠态与展开态高度均为 `40px`。
4. `MUST` 控件之间间距 `8px`，控件在顶栏内垂直居中。
5. `MUST` 顶栏高度为：
   ```
   var(--ds-topbar-height) = 40px（控件高度） + 8px × 2（上下内边距） = 56px
   ```
6. `MUST` 顶栏左右内边距 `var(--ds-topbar-padding-x)`（`16px`）。
7. `MUST` 顶栏吸顶时使用不透明背景 + `1px` 底边框，禁止使用 `backdrop-filter` 毛玻璃。
8. `MUST` 所有可点击控件最小命中区域 `44 × 44px`。

### 2.6 通用对齐规则

1. `MUST` 同类元素共用同一条对齐边。
2. `MUST` 同级元素共用同一条左对齐线。
3. `MUST` 图标对齐文字首行垂直中心。
4. `MUST` 数值列右对齐，文本列左对齐。
5. `MUST` 使用 grid/flex 实现对齐，禁止用绝对定位拼对齐。
6. `MUST` 同一行内不得混用不同的垂直对齐方式。

---

## 3. 交互行为规则

### 3.1 状态标记

组件必须使用明确的状态属性，禁止只靠 class 组合推断状态：

```html
<aside data-state="expanded|collapsed"></aside>
<li data-submenu="open|closed" aria-expanded="true|false"></li>
<div data-topbar-state="top|scrolled"></div>
<form data-search-state="closed|open"></form>
```

### 3.2 侧边栏子菜单安全三角

#### 3.2.1 几何定义

子菜单展开方向：

- 右侧弹出：近侧边缘为子菜单左边缘；
- 左侧弹出：近侧边缘为子菜单右边缘。

设子菜单打开瞬间的指针锚点为 `M(x, y)`，近侧边缘两个角点为 `A`、`B`，则安全区为：

```
安全区 = 当前子菜单矩形 ∪ 三角形 MAB
```

`M` 在子菜单打开时记录，关闭前保持固定；指针移动期间不重新设置锚点。指针在安全区内时，当前子菜单保持打开，不触发切换。

#### 3.2.2 判定算法

```js
function pointInTriangle(px, py, mx, my, ax, ay, bx, by) {
  const v0x = bx - mx;
  const v0y = by - my;
  const v1x = ax - mx;
  const v1y = ay - my;
  const v2x = px - mx;
  const v2y = py - my;

  const dot00 = v0x * v0x + v0y * v0y;
  const dot01 = v0x * v1x + v0y * v1y;
  const dot02 = v0x * v2x + v0y * v2y;
  const dot11 = v1x * v1x + v1y * v1y;
  const dot12 = v1x * v2x + v1y * v2y;

  const denominator = dot00 * dot11 - dot01 * dot01;
  if (Math.abs(denominator) < 1e-6) return false;

  const inv = 1 / denominator;
  const u = (dot11 * dot02 - dot01 * dot12) * inv;
  const v = (dot00 * dot12 - dot01 * dot02) * inv;
  return u >= 0 && v >= 0 && u + v <= 1;
}
```

调用时：

```js
const safe = pointInTriangle(pointerX, pointerY, anchorX, anchorY, edgeTopX, edgeTopY, edgeBottomX, edgeBottomY);
```

- `P` 为当前鼠标点；
- `M` 为子菜单打开时记录的固定锚点；
- `A`、`B` 为当前子菜单近侧边缘上下两个角点；
- 每次 `pointermove` 仅更新 `P`，不得重算 `M`；打开新的子菜单时重置 `M`。

#### 3.2.3 切换时序

1. `MUST` 指针在安全区或当前子菜单内：保持当前子菜单打开，不启动切换计时。
2. `MUST` 指针离开安全区：立即关闭当前子菜单。
3. `MUST` 指针离开安全区并落到另一个含子菜单的项上：启动 `300ms` 悬停确认计时；计时完成才打开新子菜单。
4. `MUST` 在 `300ms` 内指针返回安全区或当前子菜单：取消计时，保持原状态。
5. `MUST` 指针在 `300ms` 内离开目标项：取消计时，不打开新子菜单。
6. `MUST` 从无子菜单状态首次进入父项：直接打开，不等待 `300ms`。
7. `MUST` 指针移出整个侧边栏：关闭所有子菜单。
8. `MUST` 键盘焦点离开父项或子菜单：关闭子菜单。
9. `MUST` 触控端不启用悬停计时；点击父项切换打开/关闭，点击外部关闭。

### 3.3 侧边栏收起/展开

1. `MUST` 收起顺序：
   - 文字透明度 `1 → 0`，时长 `120ms`；
   - 文字 `visibility: hidden`；
   - 宽度 `240px → 64px`，时长 `200ms`；
   - 子菜单关闭。
2. `MUST` 展开顺序：
   - 宽度 `64px → 240px`，时长 `200ms`；
   - 延迟 `var(--ds-motion-delay-text)`（`80ms`）后文字透明度 `0 → 1`，时长 `120ms`。
3. `MUST` 长列表只对内容容器应用一次整体位移/透明度过渡，禁止逐项动画。
4. `MUST` 收起/展开期间保持当前滚动位置，不重置列表滚动。
5. `MUST` 开关固定在侧栏底部，使用 `position: sticky; bottom: 0`，不进入滚动容器。
6. `MUST` 容器动画期间设置 `overflow: hidden`，动画结束后恢复。
7. `MUST` 触控点击与键盘激活均可触发收起/展开；`Enter`、`Space` 等价。

### 3.4 顶栏交互状态

1. `MUST` 滚动位置 `scrollY = 0` 时为 `top` 状态；`scrollY > 64px` 时为 `scrolled` 状态。
2. `MUST` 顶栏吸顶时保持 `position: sticky; top: 0`，层级使用 `--ds-z-sticky`。
3. `MUST` 横向滚动标签在 `scrollWidth > clientWidth` 时启用边缘渐隐；不可滚动时关闭。
4. `MUST` 搜索框点击图标展开，再次点击图标或按 `Esc` 收起。
5. `MUST` 搜索框展开后自动聚焦输入框；收起后焦点返回触发按钮。
6. `MUST` 封面变化时重新提取主色，并更新顶栏文字颜色。
7. `MUST` 所有状态变化必须保留键盘与触控操作路径，不依赖 hover。

### 3.5 键盘与触控兼容

1. `MUST` 所有 hover 交互必须有 focus 与 tap 等价路径。
2. `MUST` 可交互元素使用原生 `button`、`a`、`input`，禁止用 `div` 模拟按钮。
3. `MUST` 焦点可见：
   ```css
   outline: 2px solid var(--ds-color-accent);
   outline-offset: 2px;
   ```
4. `MUST` `Esc` 关闭当前弹出层、子菜单或搜索框。
5. `MUST` 子菜单支持：
   - `Enter` / `Space`：打开或关闭；
   - `ArrowRight`：进入子菜单；
   - `ArrowLeft` / `Esc`：返回父项并关闭。
6. `MUST` 所有可点击元素最小命中区域 `44 × 44px`。
7. `MUST` 保持现有键盘与触控操作逻辑不变；新增动效不得改变事件顺序、焦点顺序与滚动行为。

---

## 4. 动效实现标准

### 4.1 禁用项与冲突消解

强制禁止：

1. `MUST NOT` 使用玻璃拟态：禁止 `backdrop-filter`、`-webkit-backdrop-filter`、半透明模糊玻璃层。
2. `MUST NOT` 使用装饰性渐变：禁止背景渐变、文字渐变、按钮渐变、卡片渐变、图表面积渐变。
3. `MUST NOT` 使用三维效果：禁止 `perspective`、`rotateX`、`rotateY`、`translateZ`、立体翻转、伪 3D 高光。
4. `MUST NOT` 使用纯黑页面背景 `#000000`。
5. `MUST NOT` 使用与主题无关的高饱和荧光色。

唯一功能例外：

- 横向滚动标签的边缘渐隐允许使用 `mask-image` 渐变作为功能性遮罩，且仅用于边缘提示；不得作为可见装饰填充。

冲突处理：

- “毛玻璃吸顶”与禁用玻璃拟态冲突时，按禁用项执行：使用不透明主题背景 + `1px` 底边框。
- “多层柔和阴影替代实线边框”仅适用于浅色主题；深色主题按 1.4.2 使用 `1px` 淡边框。
- 任何动效描述与禁用项冲突时，不得实现被禁止的效果。

高级感仅通过基础布局实现：间距、对齐、字重、灰阶、`1px` 边框、柔和阴影。

### 4.2 动效变量

```css
--ds-motion-duration-fast: 120ms;
--ds-motion-duration-base: 200ms;
--ds-motion-duration-slow: 300ms;
--ds-motion-duration-rebound: 160ms;
--ds-motion-delay-text: 80ms;

--ds-motion-ease-standard: cubic-bezier(0.2, 0, 0, 1);
--ds-motion-ease-decelerate: cubic-bezier(0, 0, 0.2, 1);
--ds-motion-ease-accelerate: cubic-bezier(0.4, 0, 1, 1);
--ds-motion-ease-spring: cubic-bezier(0.34, 1.56, 0.64, 1);

--ds-motion-stagger: 60ms;
--ds-motion-stagger-max: 300ms;
```

> 4.3 至 4.4 中列出的 `120ms / 200ms / 300ms / 160ms / 80ms` 均对应上述变量；代码必须引用变量，不得直接写字面量。

强制规则：

1. `MUST` 所有动效时长与缓动只能引用上述变量。
2. `MUST` 优先动画 `transform` 与 `opacity`；不得对 `width`、`height`、`top`、`left` 做高频动画。
3. `MUST` 动画元素在动画开始前设置 `will-change`，动画结束后移除。
4. `MUST` 支持 `prefers-reduced-motion: reduce`：将时长设为 `0ms`，取消位移、缩放与回弹。

### 4.3 顶栏六种标准动效

#### 4.3.1 弹性下划线

触发：顶部标签切换。

1. `MUST` 下划线高度 `2px`，圆角 `2px`，颜色 `--ds-color-accent`。
2. `MUST` 前沿先抵达：前沿使用 `120ms` + `--ds-motion-ease-decelerate`。
3. `MUST` 后沿跟随：后沿使用 `200ms` + `--ds-motion-ease-standard`，延迟 `60ms`。
4. `MUST` 先拉伸后回弹：横向缩放 `1 → 1.08 → 1`，回弹段 `160ms` + `--ds-motion-ease-spring`。
5. `MUST` 使用两层伪元素分别控制前沿与后沿；禁止使用渐变实现下划线。
6. `MUST` 下划线颜色只使用强调色，不随标签内容变色。

#### 4.3.2 边缘渐隐

触发：横向标签容器可滚动。

1. `MUST` 仅在 `scrollWidth > clientWidth` 时启用。
2. `MUST` 左右边缘渐隐宽度均为 `24px`。
3. `MUST` 使用功能性遮罩：
   ```css
   mask-image: linear-gradient(
     to right,
     transparent 0,
     #000 24px,
     #000 calc(100% - 24px),
     transparent 100%
   );
   ```
4. `MUST` 不可滚动时移除遮罩。
5. `MUST` 同时提供 `-webkit-mask-image` 同值声明，保证 Safari 生效。
6. `MUST` 该渐变只作为滚动提示，不得作为背景装饰。
7. `MUST` `#000` 仅用于遮罩 alpha 通道，不参与主题色板，不得作为可见背景色。

#### 4.3.3 大标题收缩

触发：页面向上滚动，且 `scrollY > 64px`。

1. `MUST` 标题字号 `32px → 20px`，向上位移 `-8px`。
2. `MUST` 顶栏背景从透明变为不透明主题背景。
3. `MUST` 顶栏底部出现 `1px` 边框 `--ds-color-border`。
4. `MUST` 回到顶部时标题恢复 `20px → 32px`，位移 `-8px → 0`。
5. `MUST` 回弹微放大：缩放 `1 → 1.02 → 1`，回弹段 `160ms`。
6. `MUST` 只动画 `transform`、`opacity`、`background-color`、`border-color`。

#### 4.3.4 吸顶层级

1. `MUST` 使用 `position: sticky; top: 0; z-index: var(--ds-z-sticky)`。
2. `MUST` 吸附状态使用不透明背景 `--ds-color-surface-1` 或 `--ds-color-bg-base`。
3. `MUST` 使用 `1px` 底部边框替代毛玻璃模糊。
4. `MUST NOT` 使用 `backdrop-filter: blur()`。

#### 4.3.5 搜索展开

触发：点击搜索图标或搜索按钮。

1. `MUST` 收起态：图标按钮 `40 × 40px`。
2. `MUST` 展开态：输入框宽度 `240px`，高度 `40px`，圆角 `8px`。
3. `MUST` 图标过渡：透明度 `1 → 0`，缩放 `1 → 0.8`，时长 `120ms`。
4. `MUST` 输入框宽度过渡：`40px → 240px`，时长 `200ms` + `--ds-motion-ease-decelerate`。
5. `MUST` 展开完成后聚焦输入框；按 `Esc` 或点击外部收起，焦点返回触发按钮。
6. `MUST` 不引入第三方形变库；通过透明度、缩放与宽度过渡实现“图标平滑变形”的视觉衔接。

#### 4.3.6 顶栏取色

触发：封面图或背景主色变化。

1. `MUST` 从封面图提取主色调：将封面缩放到 `16 × 16`，按 RGB 每通道 `16` 级量化，取出现频率最高的颜色，写入 `--ds-color-topbar-cover`。
2. `MUST` 计算主色的 WCAG 相对亮度 `L`，按亮度切换文字黑白：
   - `L > 0.179`：使用 `var(--ds-color-on-light)`（黑字）；
   - `L ≤ 0.179`：使用 `var(--ds-color-on-dark)`（白字）。
   该阈值是黑白对比度相等的临界点；也可直接比较黑、白两种文字与主色的对比度并取较高者。
3. `MUST` 校验文字与主色对比度 ≥ `4.5:1`；不足时放弃取色，回退到 `--ds-color-text-primary` + 不透明主题背景。
4. `MUST` 取色只改变顶栏背景与文字颜色，不改变其他组件主题。
5. `MUST NOT` 使用渐变遮罩压暗封面。

### 4.4 元素入场

1. `MUST` 模块按顺序错开入场：顶栏 → 指标卡 → 图表 → 收入构成。
2. `MUST` 单个模块动画：
   - 透明度 `0 → 1`；
   - 位移 `translateY(8px) → 0`；
   - 时长 `200ms`；
   - 缓动 `--ds-motion-ease-standard`。
3. `MUST` 延迟按模块索引递增，步长 `60ms`，最大延迟 `300ms`。
4. `MUST` 入场动画只在首次挂载或路由首次进入时播放；数据刷新不得重复播放。
5. `MUST` `prefers-reduced-motion: reduce` 时取消位移与延迟。

### 4.5 标题排版

1. `MUST` 标题使用均衡换行：
   ```css
   text-wrap: balance;
   ```
2. `MUST` 禁止标题最后一行只出现一个单词。
3. `MUST` 在 `320px / 375px / 768px / 1024px / 1440px` 五个宽度下检查换行结果。
4. `MUST` 出现单字末行时，优先将容器宽度调整到最近的 `8px` 倍数，或在 `20px` / `32px` 两档标题字号间切换；不得使用其他字号。
5. `MUST NOT` 为规避换行插入无意义 `<br>`；确需手动断行时，只能使用语义明确的换行容器。

### 4.6 视觉替代

1. `MUST` 浅色主题使用多层柔和阴影替代实线边框，阴影值使用 `--ds-shadow-card` / `--ds-shadow-popover`。
2. `MUST` 深色主题卡片与弹层使用 `1px` 淡边框替代纯阴影，阴影值为 `none`。
3. `MUST` 阴影必须适配背景：浅色背景使用低透明度蓝灰色阴影；深色背景禁止高不透明度黑色阴影。
4. `MUST` 卡片、弹层、下拉菜单使用同一套阴影变量，不得自定义第三套阴影。
5. `MUST` 禁止通过粗边框、强阴影、发光效果制造层级。

### 4.7 性能与验收

1. `MUST` 动画帧率保持在 `60fps`；不得在滚动事件中同步读写布局属性。
2. `MUST` 滚动监听使用 `requestAnimationFrame` 节流。
3. `MUST` 所有动效在 `prefers-reduced-motion: reduce` 下退化为基础显示，不丢失功能。
4. `MUST` 键盘焦点顺序与触控点击顺序保持一致。
5. `MUST` 验收时检查：
   - 无 `backdrop-filter`；
   - 无装饰性渐变；
   - 无 3D 变换；
   - 无硬编码色值与间距；
   - 卡片间隔 `24px`；
   - 顶栏控件高度 `40px`；
   - 侧栏图标 `20px`、图文间距 `12px`、子菜单切换 `300ms`；
   - 深色主文字 `#E6E8EC` 在 `#121418` 上对比度 ≥ `15:1`；
   - 深色次要文字对比度 ≥ `4.5:1`；
   - 标题在五个断点无单字末行。
