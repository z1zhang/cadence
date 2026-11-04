# Notygo 前端设计蓝图（供另一系统复刻用）

> 目标：把本项目的设计风格、前后端结构、页面布局、组件体系、设计美学完整描述出来，让另一个系统上的 AI 能照此实现一套同风格的管理界面。
> 本项目本身是「Webhook 事件路由与通知推送系统」：接收 Webhook → 字段映射 → 规则匹配 → 模板渲染 → 多渠道投递。

---

## 1. 技术栈

| 层 | 选型 |
|---|---|
| 前端框架 | React 19 + TypeScript（`tsc -b` 严格构建） |
| 构建 | Vite 8 + `@vitejs/plugin-react` |
| 样式 | Tailwind CSS 4（`@import "tailwindcss"` + `@theme inline`，无 tailwind.config 文件）+ `tw-animate-css` |
| 组件基座 | shadcn/ui 风格（`components.json`），基于 radix-ui 原语 + CVA（class-variance-authority） |
| 路由 | react-router 7（`createBrowserRouter`，全部页面 `lazy()` + `Suspense`） |
| 数据层 | @tanstack/react-query 5（无全局状态库；所有请求/缓存/失效走 query） |
| 表单 | react-hook-form + zod（`@hookform/resolvers`） |
| 图标 | lucide-react（唯一图标库，尺寸用 `size-4` / `size-4.5` / `size-5`） |
| 通知 | sonner（toast） |
| Markdown/JSON | marked + dompurify（HTML 渲染一律先消毒） |
| 日期 | date-fns + react-day-picker |
| i18n | i18next + react-i18next（中/英两份 JSON，按命名空间拆分多个文件） |

部署形态：Go 后端把 Vite 构建产物（`web/dist`）嵌入二进制，单容器单端口（9003）跑前后端。

---

## 2. 后端结构（Go，供理解 API 契约）

```
cmd/server/main.go        入口：装配配置/DB/队列/路由
internal/
  api/                    HTTP 层：router.go(chi v5) + handler_*.go + middleware + response.go
  ingest/                 数据面：POST /endpoint/{slug} 的验证/限流/去重
  mapping/ rule/ template/ channel/ endpoint/   领域包（单数命名）
  processor/              事件处理管线：applyMapping → evaluateRules → renderTemplate
  delivery/ sender/ queue/  投递、发送器(钉钉/飞书/企微/Email/HTTP)、River 持久化队列
  storage/ audit/ secret/ errcode/ observability/ config/ backoff/ event/
migrations/               SQL 迁移（启动时自动执行）
```

**API 契约要点（前端视角）：**

- 控制面统一前缀 `/api/v1/*`，数据面是 `POST /endpoint/{slug}`，健康检查 `/healthz` `/readyz`。
- REST 资源：`endpoints / mappings / rules / templates / channels / events / deliveries / audit`，每个都是 `GET / POST /`（列表/创建）+ `GET/PUT/DELETE /{id}/`；channels 额外有 `POST /{id}/test`；events 有 `POST /{id}/replay`；deliveries 有 `POST /{id}/retry` 和 `POST /bulk-retry`。
- 只读端点：`/api/v1/queue/stats`、`/api/v1/system`、`/api/v1/dashboard/stats`。
- 预览端点（Playground/智能导入用）：`POST /api/v1/preview/{parse,mapping,template,delivery}`。
- 登录：`POST /api/v1/auth/login` → `{ token, expires_at }`；后续请求 `Authorization: Bearer <token>`；登录失败锁定（错误码 `AUTH_001`）。
- **分页响应统一**：`{ "data": [...], "total": n, "page": n, "size": n }`；请求参数 `?page=&size=`（默认 page=1, size=20, max=100）。
- **错误响应统一**：`{ "error": { "code": "XXX_001", "message": "..." } }`（结构化错误码 + 文本）。
- 删除/更新等敏感操作后端写审计日志。

---

## 3. 前端目录结构

```
web/src/
  main.tsx               入口
  app/                   router.tsx / providers.tsx(react-query) / theme.tsx / query-client.ts
  styles/globals.css     设计令牌（唯一全局样式文件）
  components/
    ui/                  shadcn 基础件：button input select dialog sheet table tabs tooltip …
    layout/              AppShell / PageHeader / ThemeToggle / LocaleSwitch
    data-display/        业务展示件：StatusBadge / OverflowBadges / JsonViewer / Pagination /
                         TruncatedId / TableSkeleton / DetailList / DateRangePicker /
                         ResizableSheet / CopyButton
    feedback/            ConfirmDialog / EmptyState / ErrorState / RefreshButton
    form/                MultiSelect / UnitInput
  features/<domain>/     每个域一个目录，一页一文件：dashboard/ endpoints/ mappings/ rules/
                         templates/ channels/ events/ deliveries/ audit/ playground/
                         settings/ auth/
  hooks/                 use-pagination / use-lookup（跨域 ID→名称 lookup）
  lib/                   api.ts（按资源封装的函数）/ api-client.ts（fetch 封装）/ types.ts /
                         formatters.ts / utils.ts(cn) / demo/（Netlify 演示模式的浏览器 mock 层）
  i18n/                  index.tsx + locales/zh.json + en.json（+ extra/ 按域拆分的补充包）
```

**数据层模式：**
- `api-client.ts`：单文件 fetch 封装 — Bearer 头、30s 超时（AbortController）、401 统一清 session 并跳 `/login?redirect=…`、错误解析成 `ApiError(status, code, message)`、`getErrorMessage()` 显示 `message（code）`。
- session 存 localStorage（`token` + `expiresAt`），`hasValidSession()` 校验有效期，`AuthGuard` 包路由。
- 每页典型 query 写法：`queryKey: ['mappings', page, size]`，增删改成功后 `invalidateQueries` 列表 key + `['lookup', 'mappings']`。
- `VITE_DEMO_MODE=true` 时 `request()` 动态 import 浏览器内 mock 层（localStorage 存数据），同一套 API 层零改动。

---

## 4. 设计令牌（globals.css 核心，可直接照抄）

Tailwind 4 写法：`:root` / `.dark` 定义 CSS 变量（OKLCH），`@theme inline` 映射为 Tailwind 颜色类。

```css
:root {
  --radius: 0.625rem;                 /* 10px 基准圆角 */
  --background: oklch(1 0 0);         /* 纯白 */
  --foreground: oklch(0.145 0 0);     /* 近黑 */
  --card: oklch(1 0 0);
  --primary: oklch(0.205 0 0);        /* 近黑主色（单色系，无品牌色） */
  --primary-foreground: oklch(0.985 0 0);
  --secondary/--muted/--accent: oklch(0.97 0 0);   /* 浅灰 */
  --muted-foreground: oklch(0.556 0 0);
  --destructive: oklch(0.577 0.245 27.325);
  --border/--input: oklch(0.922 0 0);
  --ring: oklch(0.708 0 0);
  /* chart-1..5、sidebar-* 同 shadcn 默认 */
}
.dark {
  --background: oklch(0.145 0 0);
  --card: oklch(0.205 0 0);
  --primary: oklch(0.922 0 0);        /* 深色模式主色反转近白 */
  --secondary/--muted/--accent: oklch(0.269 0 0);
  --border: oklch(1 0 0 / 10%);       /* 深色边框用半透明白 */
  --input: oklch(1 0 0 / 15%);
}
@custom-variant dark (&:is(.dark *));   /* class 切换深色，非 media */
```

**美学定调：shadcn「新灰度」风格 —— 全灰单色系，没有品牌色；语义色（sky/emerald/amber/red）只以 `/10` 透明底 + 700/400 双色文字出现在徽章上；卡片就是 `rounded-lg border bg-card`，不用重阴影；层次靠边框 + muted 背景而非投影。**

主题切换：`theme.tsx` 自研 Provider（light/dark/system 三态，localStorage `notygo-theme`），切主题时注入一帧 `transition:none` 的 style 让换色瞬时完成，`<html>` 加 `.dark` + `color-scheme`。

全局细节：
- 细滚动条：`scrollbar-width: thin`，胶囊滑块 `color-mix(in oklab, var(--muted-foreground) 40%, transparent)`，hover 70%。
- `prefers-reduced-motion: reduce` 时动画时长压到 0.01ms。
- `body { @apply bg-background text-foreground }`。

---

## 5. 应用骨架（AppShell）

整页 `flex h-dvh overflow-hidden`，左右两栏：

**桌面侧边栏（`<aside>`，md+ 显示）**
- 宽 `w-56`（展开）/ `w-14`（折叠），`border-r bg-sidebar`，`transition-[width] duration-200`。
- 顶部品牌区高 `h-14`：黑底白字圆角方块内一个粗体字符 logo + 「Notygo」`text-base font-semibold tracking-wide`。
- 导航分三组，中间用「日志」小节标题（`text-xs uppercase tracking-wide text-muted-foreground/70` + 小图标）和 `border-t` 分隔：
  1. 主配置：dashboard(Gauge) / endpoints(Plug) / mappings(Shuffle) / rules(Filter) / templates(FileText) / channels(Send)
  2. 日志：events(Bell) / deliveries(SendHorizontal) / audit(ScrollText)
  3. 底部：playground(Wand2) / settings(Settings)
- 导航项：`flex items-center gap-2.5 rounded-md px-2.5 py-1.5 text-sm text-muted-foreground hover:bg-accent hover:text-foreground`，active 态 `bg-accent font-medium text-foreground`。
- 折叠态只显示图标，hover 出右侧 Tooltip 显示页面名；底部一个 ghost 图标按钮（ChevronsLeft 旋转 180°）控制折叠。

**顶栏（`<header>`）**
- 高 `h-14`，`border-b bg-background px-4`；左侧手机端汉堡（md:hidden，开出 w-64 的左侧 Sheet 导航），中间当前页面标题 `text-sm font-semibold truncate`（由路由匹配导航项得出），右侧 `ml-auto` 依次：语言切换、主题切换、退出按钮（ghost sm）。

**内容区**
- `main` 是唯一滚动容器：`min-h-0 flex-1 overflow-y-auto [scrollbar-gutter:stable]`（防滚动条出现/消失抖动）。
- 内层 `mx-auto max-w-7xl space-y-5 p-4 md:p-6`，页面之间统一 `space-y-4`~`5` 节奏。

---

## 6. 页面模板（所有列表页共用一个骨架）

每个 CRUD 页面都长这样（顺序固定）：

```
PageHeader(title, description?, actions?)
  └ actions: [RefreshButton] [新建按钮(Plus + 文案, size=sm)]

<div class="rounded-lg border">        ← 表格外壳：一个圆角边框盒子
  ① isPending  → TableSkeleton          （三态互斥，填充在同一个盒子里）
  ② isError    → ErrorState(重试按钮)
  ③ 空数据     → EmptyState(图标+标题+描述+CTA)
  ④ 有数据     → Table（min-w-[520px]+，横向滚动）
</div>

total > 0 → Pagination（"1-20 / 共 53" + 每页条数 Select + 上下页 icon-sm 按钮）

弹窗三件套（受控）：
  - 新建/编辑 Dialog（react-hook-form + zod，提交中 Loader2 自旋 + 禁用）
  - ConfirmDialog（删除确认，destructive 按钮）
  - 智能导入折叠区（可选：Sparkles 图标 + ChevronDown 旋转）
```

**PageHeader**：`flex flex-wrap items-start justify-between gap-3 border-b pb-4`；标题 `text-lg font-semibold tracking-tight`，描述 `mt-0.5 text-sm text-muted-foreground`，右侧 actions `flex items-center gap-2`。

---

## 7. 表格设计（本项目最重的一块）

shadcn table 基础上做了三处定制，**这是视觉识别度最高的部分**：

1. **冻结列布局**：所有列都可见、不隐藏；首列 `sticky left-0 z-10`、操作列 `sticky right-0 z-10`（表头 z-20），中间列横向滚动。
2. **冻结阴影**：Table 组件运行时测量滚动位置/固定列宽，当内容真的被裁切时在固定列内侧渲染 4px 宽渐变（`from-foreground/15 to-transparent`，z-30、pointer-events-none），呈现「固定列悬浮于滑动内容之上」的效果；滚到头自动消失。
3. **圆角裁剪**：外壳 `overflow-hidden rounded-lg` + 四个角单元格 `rounded-tl-lg` 等，让不透明的 sticky 背景不压住外壳圆角。

行/单元格规格：
- 行 `border-b hover:bg-muted/50`；单元格 `px-3 py-2 whitespace-nowrap align-middle`；表头 `h-10 font-medium`。
- sticky 单元格的 hover 背景：`group-hover:bg-[color-mix(in_oklab,var(--color-muted)_50%,var(--color-background))]`（因为 `bg-muted/50` 会让 sticky 列下面的滚动内容透出来）。
- 操作列：`text-right`，编辑(Pencil) + 删除(Trash2, `text-destructive`) 两个 ghost `icon-sm` 按钮（`size-7`）。
- 空关联字段显示 `-`（text-muted-foreground）。
- 长内容三件套：截断 + Tooltip 全文 + 点击复制（见 TruncatedId）；多值 → OverflowBadges。

---

## 8. 组件清单与规格

### data-display（业务件）

| 组件 | 说明 |
|---|---|
| `StatusBadge` | 状态胶囊：`rounded-md px-2 py-0.5 text-xs font-medium` + 6px 圆点。五档语义色（`bg-sky-500/10 text-sky-700 dark:text-sky-400` 等）；三张映射表：event 状态(received/processing/completed/deduped/failed)、delivery 状态(pending→delivered/dead_letter)、audit 动作(create=绿/update=蓝/delete=红/login=灰/replay=retry=黄)。未知状态兜底 info。label 走 i18n `enums.*` |
| `OverflowBadges` | 徽章列表：默认最多 3 个 secondary Badge（`max-w-40` 内 truncate），超出折叠成 `+N` 徽章，hover Tooltip 竖排显示全部名称 |
| `JsonViewer` | 只读 JSON：`rounded-md border bg-muted/40 dark:bg-muted/20`，等宽字体，有效 JSON 美化打印，无效降级纯文本，右上角 hover 出 CopyButton，默认 max-h 240px 内部滚动，空值显示 `-` |
| `TruncatedId` | 长 ID：CSS 截断 + Tooltip 全文 + 点击复制（toast 反馈，`stopPropagation` 防触发行点击） |
| `CopyButton` | 复制小按钮（group hover 显现） |
| `Pagination` | 见上文模板；`sizeOptions=[10,20,50]`；范围文案 `start-end / total` 走 i18n |
| `TableSkeleton` | 表格骨架屏：cols/rows 数量的骨架行，挂在页面 Suspense fallback 和 isPending 两处 |
| `DetailList` | 详情 Sheet 里的 label/value 纵向列表 |
| `DateRangePicker` | 审计页日期范围（Popover + Calendar + 快捷区间） |
| `ResizableSheet` | 右侧详情抽屉：宽度可拖（左边缘拖柄，400–1200px，初始 800px），带 header(title/description)/footer |

### feedback

| 组件 | 说明 |
|---|---|
| `EmptyState` | 居中：圆形 muted 底 + 图标（默认 Inbox）、`text-sm font-medium` 标题、muted 描述、可选 CTA；`bordered` 变体带圆角边框（用于和边框表格对齐） |
| `ErrorState` | 错误占位：AlertTriangle 图标 + message + 重试按钮 |
| `RefreshButton` | 刷新按钮：icon+文案，fetching 时 Loader2 自旋，`variant` 可配（页面级 default / 卡片内 ghost） |
| `ConfirmDialog` | 删除确认：alert-dialog 封装，destructive 确认按钮，pending 时禁用 |

### form

| 组件 | 说明 |
|---|---|
| `MultiSelect` | 自制多选（无重依赖）：trigger 显示选中 Badge 列表可逐个移除，Popover 中勾选 |
| `UnitInput` | 带单位后缀的输入框（如秒/毫秒） |

### ui（shadcn 件，注意两处定制）

- **button sizes** 额外加了 `xs` / `icon-xs` / `icon-sm`（`size-8`）/ `icon-lg`；页面主操作用 `size="sm"`（h-8）。
- 其余 alert-dialog / badge / calendar / checkbox / dialog / dropdown-menu / input / password-input / label / popover / scroll-area / select / separator / sheet / skeleton / sonner / switch / table / tabs / textarea / tooltip 均为 shadcn 标准样式。

---

## 9. 各页面布局速览

| 页面 | 布局 |
|---|---|
| **Login** | 全屏居中 `bg-muted/40`：logo 方块 + 「Notygo」`text-2xl font-bold` + 副标题；表单卡片 `max-w-sm rounded-xl border bg-card p-6 shadow-sm`；输入框内嵌左侧图标；错误条 `bg-destructive/10 text-destructive`；按钮 `w-full` |
| **Dashboard** | 4 张统计卡（`grid-cols-2 xl:grid-cols-4`，每张 `rounded-lg border px-5 py-4`：左侧 40px 圆角色块图标 + 右侧 muted 标签 + `text-2xl font-semibold tabular-nums` 数字，四色语义图标底）→ 队列健康卡（标题栏带图标+刷新，内部每队列一行 muted 小胶囊「状态+计数」）→ 最近失败表格（行可点跳转） |
| **Endpoints** | 标准列表 + 表单 Dialog；重点：接入 URL 展示 + TruncatedId + 复制；token 只在创建后展示一次 |
| **Mappings** | 标准列表 + 大编辑 Dialog（`sm:max-w-2xl max-h-[90dvh]`）：名称、规则 MultiSelect + continue_on_match Switch 并排 `grid-cols-[1fr_160px]`；「智能导入」折叠区（粘贴 JSON → preview/parse → 建议字段列表：path 截断+Tooltip、类型彩色 Badge、样本值、已添加置灰 + ✓）；字段编辑器 = N 张 `rounded-lg border p-3` 卡片，每张内 2/3/2 列网格的 Input/Select + required Switch + 删除；行内校验（aria-invalid + 红字，半填行必须补全） |
| **Rules** | 列表 + 条件构建器：AND/OR 任意组合，11 种操作符下拉；条件必填校验 |
| **Templates** | 列表 + 编辑 Dialog：格式(纯文本/Markdown/HTML) Select、正文 Textarea；渲染预览走 preview 接口，HTML 一律 DOMPurify 后展示 |
| **Channels** | 列表 + **按渠道类型切换的模块化表单**（`modules/` 目录，每个模块实现统一接口：`formSchema` / `defaults` / `Fields`(表单 JSX) / `toConfig` / `fromConfig` / `validate`，镜像后端 sender 注册表；`index.ts` 组装 CHANNEL_TYPES/CHANNELS/统一 zod schema/默认值，**新增渠道 = 一个模块文件 + index.ts 一行注册**）；每行有「测试发送」；密钥字段用 `originalSecretRef` 记原值、留空 = 保持不变 |
| **Events** | 列表 + 顶部过滤行（状态/接入点 Select，「无过滤」用哨兵值 ALL）；行点击开 **ResizableSheet 详情**：原始 payload JsonViewer、映射结果、匹配规则、关联投递 OverflowBadges；可 Replay |
| **Deliveries** | 同 Events 模式：过滤 + 详情 Sheet + 单条/批量 Retry；渲染正文 RenderedBody（markdown→marked，html→DOMPurify，在沙箱容器中展示） |
| **Audit** | 列表 + DateRangePicker 日期范围过滤 + StatusBadge(动作) |
| **Playground** | 左右双栏调试器：左边贴 payload/选映射/规则/模板，右边实时结构分析 + 渲染结果 + 模拟投递预览 |
| **Settings** | 系统信息 + 修改密码等账户操作 |

---

## 10. 交互与工程约定（复刻时必须保持）

1. **加载四态**：pending=骨架屏（不是转圈）、error=ErrorState+重试、空=EmptyState+CTA、有数据=表格。四态互斥、填充同一个边框盒子。
2. **所有破坏性操作走 ConfirmDialog**；所有成功/失败反馈走 sonner toast，失败文案用 `getErrorMessage`（`消息（错误码）`）。
3. **表单**：react-hook-form + zod resolver；提交按钮 pending 时 Loader2 + disabled；Dialog `onOpenChange` 在 pending 时锁关闭。
4. **i18n 全覆盖**：页面无硬编码文案（中文为源语言，en 为翻译）；枚举状态/动作都有 `enums.*` 键；`t(key, fallback)` 兜底。
5. **无障碍**：图标按钮必须有 `aria-label`；DialogDescription 缺文案时用 `sr-only` 占位；`prefers-reduced-motion` 降级。
6. **ID 一律不整串展示**：截断 + tooltip + 点击复制。
7. **长列表一律分页**（不做无限滚动），分页状态收在 `usePagination` hook。
8. **跨域显示名称**用 `use-lookup` 的 options query（`['lookup', resource]`）+ `lookupName()`，避免 N+1 拉详情。
9. **路由级代码分割**：每页 lazy import，Suspense fallback 是 TableSkeleton。
10. Demo 模式（`VITE_DEMO_MODE`）通过在 fetch 封装层动态 import mock 实现纯前端演示站 —— 值得复刻这个分层：API 层与 UI 完全解耦。

---

## 11. 一句话美学总结

> shadcn/ui 灰度极简风：近黑主色、无边框阴影的 `rounded-lg border` 卡片、1.5 行高的紧凑表格、语义色只出现在 10% 透明底的圆点徽章上；信息密度优先（截断+tooltip+复制三件套、折叠徽章、sticky 首末列）；骨架屏而非 loading 圈；深浅主题 + 中英双语 + 无障碍细节全部内建；所有状态（加载/错误/空/成功）都有明确占位。
