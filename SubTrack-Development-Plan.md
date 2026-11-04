# SubTrack 产品开发计划书

> 版本：v1.1（补充周期锚点、退款模型、付款不可变边界、金额选型等实现决策）\
> 产品定位：Personal Subscription Management\
> 当前阶段：Personal Edition（个人版优先）\
> 技术路线：Go + PostgreSQL + React + TypeScript\
> 架构原则：Workspace-first、Modular Monolith、API-first

------------------------------------------------------------------------

## 1. 项目概述

### 1.1 项目目标

SubTrack
是一款面向个人用户的订阅管理工具，用于集中记录和管理用户购买的数字服务及周期性支出，例如：

-   软件与开发工具：JetBrains、GitHub、Figma 等
-   云服务与基础设施：AWS、Cloudflare、VPS、对象存储等
-   域名与托管服务
-   AI 服务与 API：模型订阅、API 额度及周期性套餐
-   流媒体、娱乐、效率工具及其他数字会员

产品帮助用户回答以下问题：

1.  我目前订阅了哪些服务？
2.  每月、每年实际需要承担多少订阅成本？
3.  接下来有哪些续费、扣费或到期事项？
4.  历史上已经为这些服务实际支付了多少钱？
5.  哪些订阅已经取消、暂停或不再使用？

### 1.2 产品边界

SubTrack
是个人财务记录与订阅管理工具，不是支付平台，也不是向客户售卖套餐的订阅计费系统。

第一阶段不接入外部服务商的支付网关，不代替用户付款。用户手动记录自己向外部服务商支付的费用。

必须区分两类账务：

-   `payment_records`：用户向 JetBrains、AWS
    等外部服务商支付的实际费用。
-   未来 SaaS 商业化的 `platform_payments`：用户向 SubTrack
    平台支付的产品费用。

两者属于完全不同的业务域，不得混用。

### 1.3 产品原则

-   **Personal First**：先做好个人用户体验，不提前建设复杂的企业管理功能。
-   **Workspace-first**：从第一天开始以 Workspace 作为业务数据隔离边界，为未来多租户演进留出空间。
-   **Privacy First**：用户数据私有，避免不必要的数据采集。
-   **Self-host Friendly**：支持 Docker Compose 部署，降低自托管成本。
-   **API First**：前后端通过稳定的 REST API 通信。
-   **Accurate Finance**：金额、周期、汇率和历史支付记录必须准确。
-   **Lightweight**：第一版不引入不必要的微服务、Redis 或复杂基础设施。

------------------------------------------------------------------------

## 2. 产品范围与版本规划

### 2.1 第一版（Personal Edition）

第一版面向个人用户，必须实现完整的核心订阅管理闭环：

-   用户注册、登录、退出及基础账户管理
-   注册后自动创建个人 Workspace
-   订阅服务的创建、查看、编辑、归档
-   订阅周期、续费日期和自动续费状态管理
-   分类和支付方式管理
-   实际付款记录
-   Dashboard 费用概览
-   月均费用、年度费用和历史实际支出
-   未来付款预测
-   即将续费和到期提醒
-   基础多币种支持
-   基础设置和数据导出
-   Docker Compose 自托管部署

第一版不要求用户理解 Workspace 概念。用户登录后直接进入自己的个人空间。

### 2.2 后续版本

----------------------------------------------------------------------------------------------------------
  阶段                    重点                    主要内容
----------------------- ----------------------- ----------------------------------------------------------
  Phase 1                 Core Foundation         工程初始化、认证、Workspace、订阅 CRUD、分类、支付方式

  Phase 2                 Finance & Intelligence  付款记录、周期计算、Dashboard、分析、多币种、提醒

  Phase 3                 Product Experience      导入导出、邮件/Webhook、标签、审计、国际化、备份恢复

  Phase 4                 Collaboration           Workspace 成员邀请、角色权限、协作

  Phase 5                 SaaS                    Tenant、多租户、平台后台、产品套餐、平台账单和商业化能力

不要为了未来 SaaS 而推迟个人版上线。未来功能通过新增 Tenant 层和协作能力扩展，不重写核心订阅与付款业务。

------------------------------------------------------------------------

## 3. 用户与 Workspace 架构

### 3.1 第一版设计

第一版只有个人 Workspace，但数据库从第一天就采用 Workspace-first 结构。

核心关系：

``` text
User
 └── Workspace（个人空间）
      ├── Workspace Member（当前用户，owner）
      ├── Subscriptions
      ├── Payment Records
      ├── Categories
      ├── Payment Methods
      ├── Tags
      ├── Reminder Rules
      └── Settings
```

注册成功后，在同一业务流程中：

1.  创建 User。
2.  创建一个 `type = personal` 的 Workspace。
3.  创建 Workspace Member，角色为 `owner`。
4.  初始化默认分类、支付方式或提醒规则。
5.  将用户引导至 Dashboard。

Workspace 对用户透明，但在 API、数据库和业务服务中必须始终存在。

### 3.2 Workspace 数据隔离要求

所有 Workspace 级业务表都必须包含：

``` sql
workspace_id UUID NOT NULL REFERENCES workspaces(id)
```

所有业务查询必须显式限定 `workspace_id`。后端不得直接信任客户端提交的 Workspace ID，必须通过当前用户的成员关系验证其访问权限。

建议在认证中间件或 Workspace 授权层完成：

``` text
Request
  -> Authenticate User
  -> Resolve Requested Workspace
  -> Verify Workspace Membership
  -> Build Authorized Request Context
  -> Handler / Service
```

业务 Service 显式接收已授权的 `workspaceID`，不要在 Repository 中隐式使用全局用户状态。

前端 Query Key 必须包含 Workspace ID，避免切换空间时出现缓存串数据。

### 3.3 未来多租户升级路径

未来需要支持 SaaS 多租户时，再增加：

-   `tenants`
-   `tenant_members`
-   `workspaces.tenant_id`
-   Tenant 层级的角色、配额和订阅关系

迁移时为现有用户创建默认 Tenant，并将其现有个人 Workspace 关联到该
Tenant。原有订阅、付款、分类等业务数据仍然归属于原
Workspace，不需要重建。

第一版不实现完整 Tenant、SaaS 套餐、平台计费、配额和运营后台。

------------------------------------------------------------------------

## 4. 功能需求

### 4.1 Dashboard

Dashboard 是登录后的首页，重点展示当前订阅状态和近期支出。

核心指标：

-   Active Subscriptions：当前有效订阅数量
-   Monthly Cost：按订阅周期归一化后的月均成本
-   Yearly Cost：按订阅周期归一化后的年均成本
-   Upcoming Payments：近期预计付款金额
-   Expiring Soon：即将到期的订阅数量
-   Total Spent：历史实际付款累计金额

图表和列表：

-   最近 12 个月实际支出趋势
-   未来 12 个月预计支出趋势
-   分类费用分布
-   币种分布
-   即将续费列表
-   订阅状态分布

**关键口径：**

-   Monthly Cost / Yearly Cost
    是根据当前有效订阅及其周期计算出的归一化成本，不等于当月实际扣款。
-   Total Spent 只能根据真实付款记录计算。
-   Forecast 是根据当前订阅信息推算的未来支出。
-   Actual 是根据真实付款记录统计的历史支出。
-   Forecast 与 Actual 必须在界面和 API 中明确区分。

### 4.2 Subscription Management

订阅记录至少包含：

  字段                   说明
---------------------- ----------------------------
  name                   服务名称，必填
  logo_url               服务图标，可选
  website_url            官方网站
  management_url         管理或取消订阅的入口
  description            服务描述
  category_id            所属分类
  amount                 当前周期价格
  currency               ISO 4217 币种代码
  billing_interval       周期数值，例如 1、3、6、12
  billing_unit           day、week、month、year
  start_date             订阅开始日期
  current_period_start   当前计费周期开始时间
  current_period_end     当前计费周期结束时间
  next_billing_date      下次预计续费日期
  trial_end              试用结束日期，可选
  auto_renew             是否自动续费
  cancel_at_period_end   是否在当前周期结束时取消
  payment_method_id      默认付款方式，可选
  status                 订阅状态
  notes                  备注

状态建议：

-   `trial`
-   `active`
-   `paused`
-   `cancelled`
-   `expired`

取消自动续费不代表订阅立即失效。若用户仍处于已付款周期内，应保留当前有效期，并通过 `cancel_at_period_end` 表达计划在周期结束时取消。

订阅详情页应展示基本信息、当前周期、下次续费、付款历史及关键变更记录。

### 4.3 计费周期

不要将季度、半年等周期硬编码为独立枚举。

使用：

``` text
billing_interval + billing_unit
```

例如：

  表达       billing_interval billing_unit
-------- ------------------ --------------
  每天                      1 day
  每周                      1 week
  每月                      1 month
  每季度                    3 month
  每半年                    6 month
  每年                      1 year
  每两年                    2 year

周期计算必须处理：

-   月末日期，例如 1 月 31 日续费
-   闰年和 2 月 29 日
-   时区与夏令时
-   暂停和恢复
-   用户修改订阅周期
-   用户手动调整续费日期
-   取消自动续费与周期结束

不要简单地使用固定天数模拟一个月或一年。对于月度周期，应定义明确的月末截断规则，例如 1 月 31 日的下一个月度日期为 2 月最后一天。

**周期锚点规则（v1.1 决策）：**

- 采用 **clamping 锚点不重置**策略：记住订阅 `start_date` 的 day-of-month 作为锚点，月末截断不改变锚点。例如 1/31 开始的月付：1/31 → 2/28（或 2/29）→ 3/31，而不是 3/28。
- 跨周期累进时，每次从"原始锚点 + N × interval"计算理论日期，再对当月做截断，而不是从上一个截断结果继续加（避免 2/28 → 3/28 的锚点漂移）。
- 周 / 日周期不存在截断问题，直接加自然天数。
- 暂停后恢复：恢复时以恢复日为新的 `current_period_start`，但锚点 day-of-month 保留；恢复后的下一次续费按新起点 + interval 计算。
- 用户手动调整续费日期：以手动指定日期为新的 `current_period_start`，锚点同步更新为该日期的 day-of-month（用户手动操作视为显式重置）。
- 所有周期推算必须经由 **同一个 `pkg/recurrence` 纯函数库**（单一事实来源）。订阅服务、付款记录的 `billing_period_start/end`、Forecast、提醒任务一律调用它，禁止各处自行实现周期加法。

`next_billing_date` 不应成为唯一的周期依据，应同时保留`current_period_start` 和 `current_period_end`。

### 4.4 Payment History

付款记录必须独立于订阅记录。

字段建议：

-   workspace_id
-   subscription_id，可选
-   amount
-   currency
-   paid_at
-   payment_method_id，可选
-   transaction_id，可选
-   billing_period_start，可选
-   billing_period_end，可选
-   status
-   notes
-   base_amount，可选
-   base_currency，可选
-   exchange_rate，可选
-   created_at
-   updated_at

付款记录代表已经发生的真实付款。不能因为修改订阅价格、周期或汇率而修改历史付款记录。

**付款记录不可变边界（v1.1 决策）：**

- `amount`、`currency`、`paid_at`、`base_amount`、`base_currency`、`exchange_rate` 一经写入不可修改。
- `PATCH /payments/{id}` 仅允许修改 `notes`、`payment_method_id`、`transaction_id`、`billing_period_start/end` 等元数据。
- 金额或日期录错的唯一修正方式：作废（软删除该记录）后新建正确记录。作废记录保留在库中并标记，不参与统计。
- API 层与 Repository 层都要拒绝元数据之外的修改请求。

**退款模型（v1.1 决策）：**

- `payment_records` 增加 `record_type` 字段：`charge`（付款，默认） / `refund`（退款）。
- 退款记录必须通过 `parent_payment_id` 引用原付款记录，且两者 `workspace_id`、`currency` 必须一致，退款金额 ≤ 原付款金额（数据库 CHECK 约束 + 应用层校验）。
- 退款不修改原付款记录，任何字段都不回写。
- 统计口径：`Total Spent = SUM(charge.amount) - SUM(refund.amount)`，退款挂在原付款的 `paid_at` 所在月份参与月度趋势。
- 删除（作废）一条 charge 时，如存在关联 refund，应先处理 refund（一并作废或拒绝操作），不得出现退款大于作废付款的悬空状态。

### 4.5 Categories

提供默认分类，也支持删除内置分类，用户可以自定义：

-   Software
-   Cloud
-   Hosting
-   Domain
-   AI
-   Entertainment
-   Productivity
-   Storage
-   Other

分类至少包含名称、图标、颜色、排序和 Workspace 归属。

### 4.6 Payment Methods

支持记录付款方式，也支持删除内置付款方式，例如：

-   Credit Card
-   Debit Card
-   PayPal
-   Alipay
-   WeChat Pay
-   Bank Transfer
-   Other

这里只记录付款方式的名称和必要的展示信息。不得保存银行卡完整卡号、CVV、支付密码等敏感支付凭证。

### 4.7 Multi-currency

-   Workspace 设置基础货币，例如 USD、CNY、EUR。
-   每个订阅和付款记录保留原始金额及币种。
-   Dashboard 统一转换为 Workspace 基础货币展示。
-   付款发生时保存汇率快照和换算结果。
-   后续汇率更新不得覆盖历史付款记录中的汇率快照。
-   第一版可支持手动设置或接入一个汇率数据源，不要为汇率系统引入复杂的多供应商架构。

金额必须使用 PostgreSQL `NUMERIC` 和 Go 精确十进制金额方案，禁止使用`float32` / `float64` 进行金额计算。

**金额实现选型（v1.1 决策）：**

- Go 侧统一使用 `shopspring/decimal`（`decimal.Decimal`），与 `NUMERIC(20,6)` 互转。
- 舍入策略：存储不预先舍入（保留数据库全精度）；仅在展示和归一化统计输出时使用 `RoundHalfUp`，金额保留 2 位小数（JPY 等零小数位币种按 ISO 4217 minor unit 处理）。
- API 输入输出一律使用字符串，Zod / 前端校验使用 `z.string().regex` 十进制格式，禁止 `Number`。
- 金额换算在 Service 层完成，Repository 只持久化结果。

**汇率获取与缺失回退（v1.1 决策）：**

- 第一版：内置静态 ISO 4217 币种表；汇率以手动录入为主，可选接入单一免费数据源（如 frankfurter.app），不做多供应商架构。
- `exchange_rates` 表唯一键 `(base_currency, quote_currency, rate_date)`。
- 创建付款记录需要汇率快照时：取 `rate_date <= paid_at` 的最近一条汇率；若仍无记录，则要求用户先手动补录汇率，接口返回明确错误，禁止使用 0 或 1:1 兜底。
- 汇率更新只插入新行，永不 UPDATE 既有行。

### 4.8 Reminders

第一版提供应用内提醒：

-   续费前 30 天
-   续费前 7 天
-   续费前 1 天
-   续费当天

提醒时间应可配置，并遵循 Workspace 时区。

提醒任务需要避免重复发送。应设计通知记录或唯一幂等键，保证同一订阅、同一续费周期、同一提醒规则不会被重复创建或发送。

**幂等键落地（v1.1 决策）：** `notification_logs` 建立唯一约束 `(workspace_id, subscription_id, period_end, rule_offset_days)`，插入提醒时使用 `ON CONFLICT DO NOTHING`，由数据库层保证幂等。幂等键使用 `period_end`（周期结束日）而非具体提醒日期——用户手动调整续费日期后视为新周期，允许重新提醒。

邮件和 Webhook 放在后续阶段。

### 4.9 Analytics

分析页面至少区分：

-   Actual Spending：历史真实支出
-   Forecast Spending：未来预计支出
-   Monthly Average：订阅月均成本
-   Yearly Average：订阅年均成本
-   Category Breakdown：分类费用
-   Currency Breakdown：币种费用

任何图表都必须明确数据来源、时间范围和统计口径，避免将预计扣费误认为已经发生的付款。

### 4.10 导入与导出

第一版至少提供 JSON 全量导出，避免用户数据被产品锁定。

后续增加：

-   JSON 全量导入
-   CSV 导入
-   CSV 导出
-   导入预览、字段映射和错误报告

------------------------------------------------------------------------

## 5. 技术架构

### 5.1 总体架构

采用 **Modular Monolith（模块化单体）**，不采用微服务。

``` text
                 Browser
                    |
              React Web App
                    |
                REST API
                    |
             Go Application
                    |
     +--------------+--------------+
     |              |              |
  Identity      Workspace     Subscription
     |              |              |
  Payment       Analytics       Reminder
     |              |              |
     +--------------+--------------+
                    |
                PostgreSQL
                    |
             Background Worker
```

第一版可以由一个 Go 服务提供 API，并运行后台任务。部署时可根据需要拆成 API 和 Worker 两个进程，但不需要拆成多个独立微服务。

### 5.2 Backend

-   Language：Go
-   Router：Chi
-   PostgreSQL Driver：pgx
-   SQL Code Generation：sqlc
-   Migration：golang-migrate
-   Validation：go-playground/validator
-   Logging：slog
-   Configuration：koanf
-   Scheduler：robfig/cron
-   API Specification：OpenAPI 3.1

要求：

-   使用 Go Modules。
-   采用标准库优先的原则。
-   业务逻辑不依赖 HTTP Handler。
-   Repository 负责数据持久化，不承担业务决策。
-   Service 负责业务流程和事务边界。
-   Domain 层放置核心实体、规则和周期计算。
-   统一错误模型和日志字段。
-   API 使用版本前缀 `/api/v1`。
-   CRUD 查询一律走 sqlc；Analytics 聚合查询（多表 JOIN、汇率换算、时间序列）允许在 analytics repository 中手写 SQL（pgx 原生或 sqlc `:many`），不必强行 sqlc 化，但同样必须限定 `workspace_id` 并有集成测试。

### 5.3 Database

PostgreSQL 是唯一主数据库，不做 MySQL 双适配。

建议：

-   主键使用 UUID。
-   时间使用 `TIMESTAMPTZ`，数据库统一保存 UTC。
-   金额使用 `NUMERIC(20,6)` 或经过验证的精度方案。
-   币种使用 ISO 4217 三位代码。
-   可扩展配置使用 JSONB，但核心业务字段不要滥用 JSONB。
-   所有 Workspace 级表包含 `workspace_id`。
-   对高频过滤字段建立索引。
-   外键和唯一约束尽可能在数据库层保证。

重要的 Workspace 约束：

-   `categories` 应提供 `(id, workspace_id)` 唯一约束。
-   `subscriptions.category_id` 应通过复合外键关联同一 Workspace
    的分类。
-   `payment_methods` 同样需要 Workspace 级复合约束。
-   `payment_records(subscription_id, workspace_id)`
    应通过复合外键关联订阅，防止跨 Workspace 关联。
-   不允许仅依靠前端或应用层校验保证数据归属正确。

**约束与删除策略（v1.1 决策）：**

-   `billing_unit` 使用 CHECK 约束限定 `('day','week','month','year')`；`billing_interval > 0`；`subscriptions.status`、`payment_records.record_type`、`workspaces.type`、`workspace_members.role` 均使用 CHECK 枚举约束。
-   `subscriptions → workspaces`：`ON DELETE CASCADE`（Workspace 删除带走订阅）。
-   `payment_records.subscription_id`：`ON DELETE RESTRICT`——订阅存在有效付款记录时不可物理删除，必须先归档/作废处理付款，落实第 12.9 条。
-   `categories` / `payment_methods` 被订阅引用时的删除策略：默认 `ON DELETE SET NULL`，引用列必须可空。
-   "归档"是业务状态（`subscriptions.status = 'cancelled' / 'expired'`），"软删除"是数据层 `deleted_at`；两者不混用。`deleted_at` 仅用于用户主动删除，所有查询默认过滤 `deleted_at IS NULL`。
-   `payment_records` 增加 `record_type CHAR(1) CHECK (record_type IN ('charge','refund'))` 与 `parent_payment_id UUID NULL REFERENCES payment_records(id) ON DELETE RESTRICT`；`CHECK (record_type = 'charge' OR parent_payment_id IS NOT NULL)`；同 Workspace 同币种约束由应用层 + 触发校验保证。

第一版可以暂不启用 PostgreSQL RLS，但必须保证所有查询显式携带 Workspace
范围，并通过自动化测试验证隔离。

### 5.4 Frontend

-   React
-   TypeScript
-   Vite
-   Tailwind CSS
-   shadcn/ui
-   TanStack Router
-   TanStack Query
-   TanStack Table
-   React Hook Form
-   Zod
-   Recharts
-   date-fns
-   i18next
-   Lucide

前端 API 类型尽量从 OpenAPI 生成，避免手动维护重复的数据结构。

**类型生成工具（v1.1 决策）：** 使用 `openapi-typescript` 从 `api/openapi.yaml` 生成 TS 类型，HTTP 客户端使用 `openapi-fetch`（无运行时开销、类型安全）。生成步骤纳入 `pnpm generate` 与 CI，禁止手写 API 类型。

### 5.5 Authentication

推荐使用服务端 Session：

-   浏览器通过 HttpOnly、Secure Cookie 保存 Session 标识。
-   Session 数据存储在 PostgreSQL。
-   配置 SameSite。
-   对有状态 Cookie 认证实现 CSRF 防护。第一版采用 `SameSite=Lax` Cookie + 所有非 GET 请求强制携带自定义 Header（`X-Requested-With: XMLHttpRequest`，前端统一注入），服务端校验缺失即拒绝；无需实现双提交 Token 表。
-   支持退出登录、Session 撤销和过期。
-   登录接口增加暴力尝试限制。
-   不将长期 JWT 放入 localStorage。

第一版可先实现邮箱和密码登录。邮箱验证、密码重置邮件可按部署需求安排，但认证模型应为后续扩展预留接口。

### 5.6 Deployment

使用 Docker Compose：

-   `subtrack`：Go API 和静态前端资源
-   `postgres`：PostgreSQL
-   可选 `worker`：后台任务进程

第一版默认不依赖 Redis。

要求：

-   提供生产 Dockerfile。
-   提供 `compose.yaml`。
-   提供 `.env.example`。
-   数据库持久化 Volume。
-   容器健康检查。
-   数据库迁移命令或启动前迁移流程。
-   日志输出到 stdout/stderr。
-   提供备份和恢复文档。
-   不将密钥、密码和真实环境配置提交到 Git。

------------------------------------------------------------------------

## 6. 建议数据库实体

第一版实体：

  实体                  用途
--------------------- ------------------------------------
  users                 用户账户
  sessions              登录会话
  workspaces            个人 Workspace
  workspace_members     Workspace 成员关系
  categories            订阅分类
  payment_methods       付款方式
  subscriptions         订阅主体
  payment_records       实际付款记录
  tags                  标签，允许延后
  subscription_tags     订阅与标签关系，允许延后
  exchange_rates        汇率数据，允许简化
  reminder_rules        提醒规则
  notification_logs     提醒发送记录
  subscription_events   订阅关键变更历史，可在第二阶段加入
  audit_logs            审计记录，后续完善

第一版不创建 `tenants` 和 `tenant_members`。

### 6.1 最小 Workspace Schema 示例

``` sql
CREATE TABLE workspaces (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    name VARCHAR(100) NOT NULL,
    type VARCHAR(20) NOT NULL DEFAULT 'personal',
    base_currency CHAR(3) NOT NULL DEFAULT 'USD',
    timezone VARCHAR(64) NOT NULL DEFAULT 'UTC',
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE TABLE workspace_members (
    workspace_id UUID NOT NULL REFERENCES workspaces(id) ON DELETE CASCADE,
    user_id UUID NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    role VARCHAR(20) NOT NULL DEFAULT 'owner',
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    PRIMARY KEY (workspace_id, user_id)
);
```

订阅表示例：

``` sql
CREATE TABLE subscriptions (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    workspace_id UUID NOT NULL REFERENCES workspaces(id),
    name VARCHAR(200) NOT NULL,
    amount NUMERIC(20,6) NOT NULL,
    currency CHAR(3) NOT NULL,
    billing_interval INTEGER NOT NULL DEFAULT 1,
    billing_unit VARCHAR(10) NOT NULL,
    status VARCHAR(20) NOT NULL DEFAULT 'active',
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    UNIQUE (id, workspace_id)
);

CREATE INDEX idx_subscriptions_workspace
    ON subscriptions(workspace_id);

CREATE INDEX idx_subscriptions_workspace_status
    ON subscriptions(workspace_id, status);
```

以上只是结构示意。正式迁移还必须补充 CHECK、外键、索引、软删除策略和完整业务字段。所有 SQL 变更必须通过版本化 migration 管理，不允许仅在开发数据库手工改表。

------------------------------------------------------------------------

## 7. Go 项目目录建议

``` text
subtrack/
├── cmd/
│   ├── api/
│   │   └── main.go
│   ├── worker/
│   │   └── main.go
│   └── migrate/
│       └── main.go
├── internal/
│   ├── platform/
│   │   ├── config/
│   │   ├── database/
│   │   ├── logger/
│   │   ├── httpserver/
│   │   └── security/
│   ├── identity/
│   ├── workspace/
│   ├── subscription/
│   ├── payment/
│   ├── category/
│   ├── paymentmethod/
│   ├── analytics/
│   ├── currency/
│   ├── reminder/
│   ├── notification/
│   ├── importexport/
│   ├── settings/
│   └── audit/
├── pkg/
│   ├── money/
│   ├── recurrence/
│   ├── pagination/
│   └── errors/
├── db/
│   ├── migrations/
│   ├── queries/
│   └── generated/
├── api/
│   └── openapi.yaml
├── web/
│   ├── src/
│   ├── public/
│   └── package.json
├── deployments/
│   └── docker/
├── scripts/
├── docs/
├── Makefile
├── Dockerfile
├── compose.yaml
├── .env.example
├── go.mod
└── README.md
```

模块内部建议按职责分层：

``` text
subscription/
├── domain/
├── service/
├── repository/
└── handler/
```

不要为了形式给每个模块创建大量空目录。随着功能落地再细化，但模块之间的依赖方向必须清晰。

------------------------------------------------------------------------

## 8. API 规划

统一前缀：`/api/v1`

### 8.1 Authentication

``` text
POST   /auth/register
POST   /auth/login
POST   /auth/logout
GET    /auth/session
POST   /auth/change-password       # 已登录修改密码
POST   /auth/forgot-password       # 后续
POST   /auth/reset-password        # 后续
```

系统接口（无版本前缀、无认证）：

``` text
GET    /healthz                    # 容器健康检查，返回数据库连通状态
```

### 8.2 Workspace

``` text
GET    /workspaces/current
PATCH  /workspaces/current
GET    /workspaces/current/members # 协作阶段
```

第一版可不提供 Workspace 切换 UI，但内部 API 和服务层应保留 Workspace 概念。

### 8.3 Subscriptions

``` text
GET    /subscriptions
POST   /subscriptions
GET    /subscriptions/{id}
PATCH  /subscriptions/{id}
DELETE /subscriptions/{id}
POST   /subscriptions/{id}/pause
POST   /subscriptions/{id}/resume
POST   /subscriptions/{id}/cancel
POST   /subscriptions/{id}/renew
```

### 8.4 Payments

``` text
GET    /payments
POST   /payments
GET    /payments/{id}
PATCH  /payments/{id}
DELETE /payments/{id}
```

对于已确认的真实付款，删除和修改应谨慎处理；后续可引入作废、退款等明确业务动作和审计记录。

### 8.5 Categories / Payment Methods

``` text
GET    /categories
POST   /categories
PATCH  /categories/{id}
DELETE /categories/{id}

GET    /payment-methods
POST   /payment-methods
PATCH  /payment-methods/{id}
DELETE /payment-methods/{id}
```

### 8.6 Analytics

``` text
GET    /analytics/overview
GET    /analytics/spending
GET    /analytics/categories
GET    /analytics/forecast
GET    /analytics/currencies
```

### 8.7 Reminders / Settings / Import & Export

``` text
GET    /reminders
PATCH  /reminders/settings

GET    /settings
PATCH  /settings

GET    /import-export/export
POST   /import-export/import
```

API 规范：

-   统一 JSON 格式和错误结构。
-   列表接口统一分页参数：`page`、`page_size`。
-   排序参数统一为 `sort_by`、`sort_order`。
-   日期时间使用 ISO 8601。
-   金额在 API 中使用字符串或明确的十进制格式，禁止经由 JavaScript Number 造成精度损失。
-   所有列表和详情查询均执行 Workspace 授权。
-   OpenAPI 文档与实际 API 同步维护。

------------------------------------------------------------------------

## 9. 前端页面与交互

### 9.1 路由规划

``` text
/login
/register
/forgot-password

/app/overview

/app/subscriptions
/app/subscriptions/new
/app/subscriptions/:subscriptionId

/app/payments
/app/analytics
/app/categories
/app/payment-methods
/app/notifications

/app/settings/general
/app/settings/appearance
/app/settings/currency
/app/settings/reminders
/app/settings/security
```

### 9.2 页面布局

采用克制、轻量的 SaaS 管理界面：

-   左侧 Sidebar
-   顶部 Header
-   主内容区
-   统一页面标题、描述和主要操作
-   支持 Light / Dark Mode
-   响应式布局
-   表格优先用于管理数据，卡片用于概览和移动端

视觉方向参考 Linear、Vercel：清晰的层级、克制的颜色、适当留白、避免过度装饰。

不要为了追求视觉效果牺牲信息密度和操作效率。

### 9.3 共享组件

建议优先建立：

-   `MoneyDisplay`
-   `CurrencySelect`
-   `BillingCycleBadge`
-   `SubscriptionStatus`
-   `SubscriptionForm`
-   `PaymentHistoryTable`
-   `UpcomingPaymentList`
-   `ExpenseChart`
-   `CategoryBadge`
-   `DateRangePicker`

### 9.4 状态管理

-   服务端数据：TanStack Query
-   表单：React Hook Form + Zod
-   URL 筛选条件：TanStack Router
-   当前用户：Auth Context
-   当前 Workspace：Workspace Context
-   局部交互状态：React state
-   Query Key 必须包含 Workspace ID。

------------------------------------------------------------------------

## 10. 开发阶段与验收标准

### Phase 1：Core Foundation

任务：

1.  初始化 Go、React、TypeScript 工程。
2.  配置代码格式化、Lint、测试和构建命令。
3.  建立 PostgreSQL migration 和 sqlc。
4.  实现用户注册、登录、Session 和退出。
5.  注册后自动创建 Personal Workspace。
6.  实现 Workspace membership 授权。
7.  实现分类和付款方式 CRUD。
8.  实现订阅 CRUD。
9.  实现订阅列表、筛选、详情和表单。
10. 实现基础 Docker Compose 部署。

验收：

-   新用户注册后自动拥有个人 Workspace。
-   用户只能访问自己有权限的 Workspace 数据。
-   所有业务表具有 Workspace 归属。
-   订阅可以完整创建、查看、修改和归档。
-   数据库可以从空库通过 migration 初始化。
-   Docker Compose 可以完成首次启动。
-   核心功能具有自动化测试。

### Phase 2：Finance & Intelligence

任务：

1.  实现 Payment Records。
2.  实现周期计算模块。
3.  实现月均和年均费用计算。
4.  实现 Actual / Forecast 统计。
5.  实现 Dashboard。
6.  实现多币种基础能力。
7.  实现提醒规则和后台任务。
8.  实现应用内通知。

验收：

-   月末、闰年、时区等周期测试通过。
-   修改订阅价格不会改变历史付款。
-   修改汇率不会改变历史付款的换算快照。
-   Actual 只统计真实付款。
-   Forecast 只根据有效订阅和周期规则推算。
-   提醒任务具备幂等性，不会重复创建同一提醒。

### Phase 3：Product Experience

任务：

1.  JSON 全量导出和导入。
2.  CSV 导入和导出。
3.  标签系统。
4.  邮件和 Webhook 通知。
5.  订阅变更历史。
6.  审计日志。
7.  国际化。
8.  数据备份与恢复文档。
9.  完善移动端体验和可访问性。

验收：

-   用户可以导出并重新导入自己的数据。
-   导入失败时提供可理解的错误信息，不产生部分脏数据。
-   关键订阅变更可以追溯。
-   备份文件可以实际恢复。

### Phase 4：Collaboration

任务：

1.  Workspace 邀请成员。
2.  Workspace 成员列表。
3.  Owner、Admin、Member 等角色。
4.  成员移除和所有权转移。
5.  权限测试和审计。

### Phase 5：SaaS Multi-tenancy

仅在决定商业化后启动：

1.  新增 Tenant、Tenant Members。
2.  Workspace 增加 Tenant 归属。
3.  为现有用户和 Workspace 创建默认 Tenant。
4.  增加 Tenant 级角色和权限。
5.  增加 SaaS 产品套餐和功能配额。
6.  增加平台管理后台。
7.  增加 SubTrack 自身的账单和平台支付模块。
8.  增加租户生命周期、限额和运营能力。

迁移必须保持现有 Workspace 和业务数据 ID 不变，并提供回滚方案。

------------------------------------------------------------------------

## 11. 测试要求

至少覆盖以下层次：

### Unit Tests

-   金额精度和舍入
-   周期计算
-   月末和闰年
-   时区转换
-   月均 / 年均费用
-   付款统计
-   Forecast 生成
-   状态转换
-   提醒幂等键

### Integration Tests

-   PostgreSQL Repository
-   数据库 Migration
-   用户注册和 Workspace 初始化
-   Workspace 数据隔离
-   订阅与付款记录关联
-   事务回滚
-   JSON 导入导出

### API Tests

-   未登录请求
-   无权限 Workspace 请求
-   跨 Workspace 资源访问
-   参数验证
-   分页、筛选和排序
-   错误响应结构

### E2E Tests

至少覆盖：

1.  注册并登录。
2.  创建订阅。
3.  修改订阅。
4.  新增付款记录。
5.  查看 Dashboard。
6.  修改基础货币。
7.  设置提醒。
8.  导出数据。

**数据隔离是最高优先级测试项之一。** 必须专门构造两个用户和两个 Workspace，验证用户不能通过修改 URL、请求参数或资源 ID 访问其他用户的数据。

**测试基础设施（v1.1 决策）：**

-   Integration / Repository / Migration 测试使用 `testcontainers-go` 启动真实 PostgreSQL，禁止用 SQLite 模拟，禁止仅用 mock Repository 冒充隔离测试。
-   E2E 使用 Playwright。
-   纯函数模块（`pkg/recurrence`、`pkg/money`）以表驱动单元测试为主，必须覆盖月末、闰年、DST、锚点漂移的显式用例。

------------------------------------------------------------------------

## 12. 安全、数据与工程约束

1.  密码使用经过验证的密码哈希算法存储，不保存明文。
2.  Cookie Session 使用 HttpOnly、Secure 和合适的 SameSite 策略。
3.  对 Cookie 认证实施 CSRF 防护。
4.  登录和敏感操作设置速率限制。第一版限流计数器存于 API 进程内存（单副本假设），需作为已知限制写入文档：多副本部署或拆分 worker 时需更换实现。
5.  `logo_url` / `website_url` 等用户提交的 URL 仅作为外链返回给前端渲染；服务端永不抓取这些 URL（防 SSRF），导入时仅做 `http(s)://` 格式校验。
5.  不在日志中输出密码、Session Token、API Key 等秘密。
6.  Workspace ID 必须经过服务端成员关系授权。
7.  数据库外键应防止跨 Workspace 关联。
8.  删除订阅默认采用软删除或归档策略。
9.  已确认的付款记录不能被订阅删除级联删除。
10. 历史付款金额、币种和汇率快照不得因后续配置变化而改变。
11. 用户删除前必须处理 Workspace 所有权和业务数据归属。
12. 数据库迁移必须版本化，并提供可重复执行的部署流程。
13. 所有环境变量提供 `.env.example`，不得提交真实密钥。
14. 对导入文件进行大小、格式和内容校验。
15. 对关键写操作使用事务，避免产生不完整业务状态。

------------------------------------------------------------------------

## 13. 非目标与明确禁止事项

第一版不要实现：

-   微服务拆分
-   Kubernetes 部署要求
-   Redis 强依赖
-   完整 Tenant / Tenant Member 系统
-   SaaS 套餐、在线支付和平台账单
-   复杂 RBAC 权限引擎
-   多数据库适配
-   复杂插件市场
-   自动登录第三方网站抓取订阅数据
-   自动代用户续费或付款
-   将预测扣费写入真实付款记录
-   使用浮点数处理金额
-   仅依赖前端保证 Workspace 数据隔离

如某项功能并非完成当前阶段验收所必需，应优先记录到后续计划，而不是擅自扩大第一版范围。

------------------------------------------------------------------------

## 14. 交付物要求

执行开发任务的 AI 应持续维护以下文档：

``` text
README.md
docs/
├── PRODUCT.md
├── ARCHITECTURE.md
├── DATABASE.md
├── API.md
├── DEVELOPMENT.md
├── DEPLOYMENT.md
├── SECURITY.md
└── ROADMAP.md
```

每个阶段完成后至少交付：

-   可运行的代码
-   数据库 migration
-   必要的自动化测试
-   更新后的 API 文档
-   本地开发和部署说明
-   当前阶段完成情况
-   已知问题和未完成事项

不要只生成大量代码而不验证。每个阶段都必须实际执行格式化、Lint、测试和构建，并报告命令及结果。

------------------------------------------------------------------------

## 15. 给执行 AI 的工作指令

你是 SubTrack 项目的主要工程实现者。请严格遵循本计划书，按阶段、按可验证的小任务推进，不要一次性生成整个项目后声称完成。

### 执行规则

1.  **先检查，再实现**：检查仓库现状、运行环境和已有文件。若仓库已有代码，不得未经检查直接覆盖。
2.  **先设计基础，再写业务**：先完成工程结构、配置、数据库迁移、日志、错误处理和测试框架。
3.  **分阶段提交成果**：每完成一个可独立验收的任务，就运行测试并总结变更。
4.  **保持架构一致**：使用 Go Modular Monolith；数据库使用 PostgreSQL；所有业务数据以 Workspace 隔离。
5.  **不提前实现 SaaS**：第一版只实现 Personal Workspace，不创建 Tenant 体系。
6.  **不擅自更换技术栈**：如确需调整，先说明原因、收益、代价和迁移影响。
7.  **避免过度设计**：优先实现清晰、可靠、可维护的最小方案。
8.  **重视数据正确性**：金额、汇率、周期、历史付款和时区必须有测试。
9.  **安全优先**：所有资源访问都必须验证 Workspace 权限。
10. **不伪造完成状态**：没有实际运行的测试不得报告为通过；无法验证的事项必须明确标注。

### 推荐执行顺序

``` text
Task 0  仓库检查与实施方案
Task 1  Monorepo / 工程初始化
Task 2  Go 基础设施与配置
Task 3  PostgreSQL、Migration、sqlc
Task 4  用户认证与 Session
Task 5  Personal Workspace 初始化与授权
Task 6  Categories / Payment Methods
Task 7  Subscription Domain 与周期计算（含 pkg/recurrence 全量测试，验收在本任务完成，不推迟到 Phase 2）
Task 8  Subscription API
Task 9  React 基础框架与认证页面
Task 10 Subscription 管理 UI
Task 11 Payment Records
Task 12 Dashboard 与 Analytics（先做口径纯函数 + 单元测试，再做查询与图表）
Task 13 Currency
Task 14 Reminder Worker
Task 15 JSON 导入导出
Task 16 Docker Compose 与部署文档
Task 17 全链路测试、安全检查和发布验收
```

每个任务开始前，先给出：

-   本任务目标
-   涉及文件和模块
-   数据库变更
-   API 或 UI 变化
-   测试计划
-   验收标准

完成后给出：

-   已完成内容
-   关键实现决策
-   变更文件清单
-   实际执行的测试命令及结果
-   未完成事项和风险
-   下一步建议

**最终目标：交付一个可本地开发、可 Docker Compose
自托管、数据隔离可靠、财务口径准确的 SubTrack Personal
Edition，而不是只交付原型或静态 UI。**
