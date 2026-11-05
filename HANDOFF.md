# SubTrack 交接文档

> 写给下一个 AI。目标：不重读全部代码也能立即接手。
> 日期：2026-11-05 · 工作树干净
> **先读 `CLAUDE.md`（项目规范，已成文）**；架构审计与重构记录见 `docs/architecture/code-review.md`。

## 〇、2026-11-05 架构重构（已全部落地，8 个 commit）

按 `docs/architecture/code-review.md` 的路线完成：装配收敛到 `internal/app`
（main 与 testsupport 共用组合根）、payment 退款/作废事务化 + FOR UPDATE
（并发退款竞态有红灯测试 `TestRefundConcurrentDoesNotExceedCharge` 兜底）、
payment 跨域依赖改注入（`SubscriptionReader/WorkspaceReader`）、
subscription Update+SetPeriod 原子化（`UpdateWithPeriod`）、登录限流不再信任
X-Forwarded-For、连接池生命周期、订阅币种 ISO 4217 真表校验、配置死项清理
（Session.TTL 已接通）、pgtype/错误映射助手收编到 platform/database+webutil、
订阅 service 表驱动单测、GitHub Actions CI（`.github/workflows/ci.yml`，
含 postgres 服务 + 迁移 + 集成测试）。遗留：P3 级小项（module path 非仓库
URL、LICENSE/CHANGELOG、`SetSubscriptionPeriod` 查询名偏窄）见报告 §11。

## 一、这个项目是什么

**SubTrack** —— 个人订阅管理工具（记录你买了哪些数字服务、每月花多少钱、什么
时候续费）。用户手动记账，不是支付平台。

**唯一权威文档：`SubTrack-Development-Plan.md`（v1.1）**。它是产品计划书 +
工程规范 + 给执行 AI 的指令（§15）。v1.1 补充是我这轮加的：周期锚点、退款模型、
付款不可变边界、金额选型等 10 个实现决策，全部已落地。

**技术栈**：Go 1.26（Chi + pgx + sqlc + golang-migrate）· PostgreSQL ·
React 19 + TypeScript（react-router 7 · TanStack Query · Radix/shadcn ·
Tailwind v4 · openapi-fetch）。

## 二、做了什么（按重要度）

### 后端 —— Phase 1 全部完成，Phase 2 大部分完成

- **周期数学**：`pkg/recurrence`（单测试点：月末截断锚点不漂移，1/31 月付 →
  2/28 → 3/31；闰年；DST）+ `pkg/money`（decimal，禁止 float）。**这是全项目
  正确性的根基，任何日期加法必须走这里。**
- **Migration 0001-0003**：users/sessions/workspaces/categories/payment_methods/
  subscriptions（含 `anchor_date` 列，手动改续费日期=重置锚点）/payment_records
  （charge/refund + parent_payment_id + 汇率快照，复合外键防跨 workspace）。
- **模块**（全部按 domain/repository/service/handler 四层，typed DTO）：
  identity（bcrypt + session + CSRF 头 + 登录限流）、workspace（X-Workspace-ID
  服务端成员校验）、category、paymentmethod、subscription（状态机
  pause/resume/cancel/renew + 归档）、payment（退款 ≤ 可退余额、金额不可变、
  作废约束）、analytics（**Actual 只来自付款快照 / Forecast 只来自订阅推演，
  物理隔离**）、importexport（JSON 全量导出）。
- **测试**：11 个包的集成测试打真实 PG（`-tags=integration`），单测 + lint 全绿。
  隔离测试（两用户互访 → 404/403）是最高优先级项，已覆盖。
- **基建**：`cmd/migrate`（up/down/version/force）、`scripts/bootstrap`、
  `internal/platform/webutil`（共享错误映射/参数解析）、Dockerfile + compose.yaml。

### 前端 —— 两轮重做，最终形态按用户的设计蓝图

用户提供了 `frontend-design-blueprint.md`（他另一个项目 Notygo 的规范），前端
**照此复刻**（commit `f55cf07`）：`app/`（router/providers/theme/auth-guard）、
`features/<domain>/`、`components/{layout,data-display,feedback,ui}`、
react-router 7 路由级懒加载、AppShell（可折叠侧栏+顶栏+唯一滚动容器）、
四态互斥列表（骨架/错误/空/表格）、sticky 首末列表格、分页、圆点 StatusBadge、
中英 i18n、深浅主题。**改前端先读这份蓝图。**

### 环境事实（重要，别重新踩坑）

- **数据库**：用户的 PG 在 `192.168.1.202:5432`，专属角色 `subtrack`（密码在
  仓库根 `.env`，gitignored）。本机无 Docker。集成测试：
  `SUBTRACK_DATABASE_URL=postgres://subtrack:<pw>@192.168.1.202:5432/subtrack?sslmode=disable go test -tags=integration ./internal/...`
- **用户会自己跑 GoLand**：8080 端口经常被他的 GoLand 进程占着（进程名
  `___go_build_subtrack_cmd_api`）。别用 netstat 找不到 LISTENING 就以为端口空。
- **网络**：goproxy.cn 时好时坏；用户有 Clash（127.0.0.1:7897）。Go 依赖写
  `golang.org/x/crypto` 这种 vanity 路径时别写成 `github.com/golang.org/...`
  （会污染 VCS 缓存）。
- `.env` 已由 config 加载器自动读取（向上找两级目录），无需手动 export。
- sqlc v1.31 在 `$(go env GOPATH)/bin/sqlc`；可空 NUMERIC 没有 override，
  用 `payment.DecNum/pgNum` 转换（`internal/payment/payment.go`）。

## 三、还没做（按优先级）

> 2026-11-05 晚：**Phase 2 全部收官 + Task 15 完成**。Task 14（提醒 Worker，
> migration 0005，`cmd/worker`，通知 API+铃铛 UI+提醒设置页）、Task 13（汇率
> 源，migration 0006：`exchange_rates` 带日期只插不改，付款自动冻结快照，
> 可选 frankfurter 每日刷新 `SUBTRACK_EXCHANGE_SOURCE=frankfurter`）、
> Task 15（JSON 导入：单事务+按名匹配+预览，`/settings/data` 页）均已落地。
> 剩余是 Phase 3：

1. **Reminder Worker（Task 14）**：后台任务（robfig/cron，依赖已装）扫
   `next_billing_date <= now` 的订阅推进周期 + 生成应用内提醒。幂等键设计已定
   （v1.1 §4.8：`notification_logs(workspace_id, subscription_id, period_end,
   rule_offset_days)` 唯一约束 + ON CONFLICT DO NOTHING）。查
   `ListActiveSubscriptionIDsDue`（查询已写好待用）。`reminder_rules`/
   `notification_logs` 表还没建（要 migration 0004）。
2. **汇率源（Task 13）**：**显示换算已完成（见下）**；剩余是付款侧汇率：
   建只插不改的 `exchange_rates` 表（`(base,quote,rate_date)` 唯一）+ 可选单一
   免费源（frankfurter.app）。**注意：付款快照永远不回填。**
   - 已落地（2026-11-05）：migration 0004（`workspaces.display_converted`
     开关 + `workspace_currencies` 手动汇率表）、`internal/currency` 模块
     （GET/POST/PATCH/DELETE /currencies + 内置 ISO 4217 表
     `pkg/money/codes.go`）、前端 `/settings/currency` 页（基础货币、全局
     换算开关、币种/汇率管理）、表单 `CurrencySelect`、`MoneyDisplay` 换算
     显示（BigInt 精确小数乘法，`web/src/lib/currency.ts`）。
3. **JSON 导入（Task 15 剩余）**：导出已完成（`/import-export/export`，格式
   `format_version: 1`）；导入要预览 + 字段映射 + 事务（失败不留脏数据）。
   `subscription.go` 的 `pkg/recurrence` 会帮忙重算周期。
4. ~~前端补页~~（**已完成，2026-11-05 晚**）：付款记录页 `/payments`（记付款/
   退款/作废，汇率字段按基础币种条件出现）、订阅编辑页
   `/subscriptions/:id/edit`（共享 `SubscriptionForm`）、分类页 `/categories`、
   付款方式页 `/payment-methods`。前端页面已齐，剩余是**付款详情/元数据编辑**
   （PATCH /payments/{id} 未接 UI）和 CSV/导入导出 UI。
5. **CSV 导入导出、标签、审计、邮件/Webhook**（Phase 3，计划书 §2.2）。
6. **Docker 验证**：Dockerfile/compose 只交付了文件，用户明确说自己验证。
   若他报告问题，检查 Dockerfile 三阶段（Go build → npm ci+build → alpine）
   的路径与 `SUBTRACK_WEB_DIST=/app/web/dist`。
7. 小事：~~表单 zod 消息~~已国际化（2026-11-05，schema 用 t() 构造）；后端错误
   详情仍是英文（服务端 i18n 需 Accept-Language 协商）；analytics/importexport
   的报表聚合仍是嵌套 map（已记录的偏差）；500KB chunk 警告——vendor index
   chunk ~590KB（react+router+i18n+zod 等，与本次改动无关），重图表/日历组件
   均已隔离在路由级懒加载 chunk 里。

## 四、怎么干活（用户的规矩，从对话里学的）

- **"先检查再实现"**：改前先跑 `go test ./...` + `go build ./...` +
  `golangci-lint run ./...`；改前端跑 `cd web && npm run build`。集成测试每
  个模块改完就跑，它是重构安全网（打 HTTP 行为，内层怎么改都不怕）。
- **不伪造完成状态**：测试没跑就不能说通过；sqlc generate 改查询后必须重新跑。
- 用户要"成品"和"最规范"：DTO 不要 map[string]any，模块四层，前端照蓝图，
  UI 一律组件库（无原生 select/confirm/alert）。
- 用户中文交流，界面中英双语（中文是源语言）。
- 提交信息用英文、详细列验证结果（看 git log 的风格）。
- 遇到依赖 404：先检查 import 路径拼写，再挂 Clash 代理重试。

## 五、常用命令速查

```sh
go run ./cmd/api                      # API :8080，读 .env，SPA 静态需 SUBTRACK_WEB_DIST=web/dist
go run ./cmd/migrate up               # 迁移（force 2 可修 dirty）
go test ./...                         # 单测
# 集成（见上）-tags=integration
"$(go env GOPATH)/bin/sqlc" generate  # 改 db/queries/*.sql 或 migrations 后
cd web && npm run dev                 # :5173 代理 /api → 8080
cd web && npm run generate            # 改 api/openapi.yaml 后 → src/api/schema.d.ts
cd web && npm run build               # tsc 严格 + vite
```

**改后端 API 的完整闭环**：migration → `sqlc generate` → repository.go →
service.go → handler.go（DTO）→ `api/openapi.yaml` 加端点 → `npm run generate`
→ 前端消费。漏任何一步都会类型断裂。

## 六、下一步建议（如果用户只说"继续"）

按上面的优先级顺序：先 Task 14（提醒 Worker，闭环后台任务），因为它带出
migration 0004 和 worker 进程装配，是 Phase 2 收官；然后 Task 13（汇率），
付款体验立刻变好；然后前端付款页 + 管理页，产品就"完整"了。
