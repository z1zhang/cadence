# Go 项目架构审查报告

> 审查日期：2026-11-05 · 审查范围：`cmd/` `internal/` `pkg/` `db/` `scripts/` 全部 Go 源码（约 11,000 行，含生成代码）
> 结论先行：**架构整体健康，适合长期维护，无 P0 缺陷**。主要风险集中在 4 个 P1：付款退款的并发竞态、订阅更新
> 的非事务双写、登录限流可被 X-Forwarded-For 绕过、以及 main 与测试装配的双份手工布线。

---

## 1. 审查摘要

SubTrack 是一个模块化单体（modular monolith）：`cmd/api` 作为组合根（composition root）手工装配各域模块，
每个域模块自带 `Routes()` 挂载到 chi 路由，共享设施在 `internal/platform/`，跨域纯库在 `pkg/`，
持久层由 sqlc 生成到 `internal/db/generated`。整体判断：

- **架构模式选择正确**。对这个规模（服务型单体、单交付物 HTTP API），模块化单体 + 每域模块自治是最合适的
  形态，没有过度分层、没有 DI 框架、没有为"将来可能的服务拆分"预付抽象税。
- **领域核心质量高**。`pkg/recurrence`（周期数学）与 `pkg/money`（decimal 纪律）是全项目正确性的根基，
  纯函数、文档完整、测试充分，是教科书级的领域包。
- **安全基线扎实**。bcrypt(12)、会话令牌只存 SHA-256、cookie 完整标志、CSRF 自定义头、统一错误封装
  不泄漏内部细节、JSON 体积上限 + 未知字段拒绝、工作区隔离 404-not-403 且有专项集成测试。
- **主要债务在"一致性"而非"方向"**：两种模块分层风格并存、main/testsupport 双份布线、少量
  配置表面与实际行为脱节、payment 域把 sqlc 类型泄漏进 service 层签名。这些都是可以在小 PR 内
  渐进收敛的，不需要推翻任何东西。

问题清单：**0 × P0，4 × P1，7 × P2，6 × P3**。

## 2. Skill 使用情况与审查依据

本次审查基于 `samber/cc-skills-golang` Skill 集，共加载 17 个 Skill，全部主文件（SKILL.md）已完整读取：

| Skill | 在本次审查中的用途 |
| --- | --- |
| `golang-how-to` | 编排入口，确定需要同时加载的 Skill 集合 |
| `golang-project-layout` | 目录布局、cmd/ 纪律、模块命名（含 `references/directory-layouts.md`） |
| `golang-design-patterns` | 架构分级、init() 滥用、资源上限（含 `references/architecture.md`） |
| `golang-naming` | 包/类型/错误/构造器命名规范 |
| `golang-code-style` | 控制流、早返回、变量声明（会话索引未更新，已直接从磁盘读取 SKILL.md 全文） |
| `golang-error-handling` | 错误包装、哨兵错误、单一处理规则 |
| `golang-dependency-injection` | 手工构造器注入的适用边界 |
| `golang-database` | pgx/sqlc、事务边界、连接池配置 |
| `golang-structs-interfaces` | 接口位置与大小、DTO 与领域类型 |
| `golang-concurrency` | goroutine 生命周期、优雅停机 |
| `golang-context` | Context 传播 |
| `golang-testing` | 表驱动、build tag、并行、竞态检测 |
| `golang-security` | 认证/CSRF/限流/注入威胁建模 |
| `golang-safety` | nil 陷阱、typed-nil、防御式设计 |
| `golang-lint` | .golangci.yml 覆盖度 |
| `golang-documentation` | 包文档/README 完整性 |
| `golang-refactoring` | 重构方案的分阶段落地方式 |

未加载的 Skill（`golang-grpc`、`golang-gopls`、`golang-samber-*`、`golang-continuous-integration` 等）
与本项目无直接关系：项目无 gRPC、无 DI 容器、无 CI 配置文件可审。`golang-code-style` 曾因会话
Skill 索引未刷新而无法经工具调用，已改为磁盘直读，内容完整，不构成缺失。

**规范与项目实际的冲突说明**（按指令 §二.6 要求逐条声明）：

1. **`pkg/errors.Error` 携带 HTTP 状态码**。设计模式 Skill 要求"领域层不依赖传输层"。本项目的领域错误
   直接内嵌 `Status int` + `Code string`。判定：**项目现状更合理**——单一 HTTP 交付物、无第二种传输协议，
   引入独立的错误→HTTP 映射层是无收益的抽象。记录为"已接受的权衡"，但若未来增加 CLI/消息队列入口，
   需要把 HTTP 映射移回 handler 层。
2. **`pkg/` 存放内部共享库**。布局 Skill 规定 `pkg/` 只放对外部消费者有用的代码。`pkg/recurrence`、
   `pkg/money`、`pkg/errors` 实际是应用内部库。判定：**形式偏差、实质无害**——模块名 `subtrack`
   本来就不可被外部 import（非完整仓库路径），`pkg/` 在这里语义上等价于"跨域共享的稳定底层"。
   可保留，但应在文档中写明此约定，避免后人继续向 `pkg/` 添加杂物。
3. **`payment.Service` 无 Repository 接口、直接持池**，与 identity/subscription 的四层风格并存。
   两个 Skill 的结论方向不同（数据库 Skill 倾向 repository 边界；接口 Skill 警告"单一实现的接口是
   过早抽象"）。判定：**风格漂移本身是问题，单一风格哪种都行**——详见问题 A6。

## 3. 当前项目架构概览

```
请求 → chi Router (platform/httpserver: RequestID/RealIP/secureHeaders/requestLogger/Recoverer/Timeout)
     → /api/v1
       → identity.Middleware.RequireLogin      （会话认证 + CSRF 头校验）
       → workspace.Middleware.RequireWorkspace （解析+校验工作区，注入 ctx）
       → 各域 Handler（category / currency / paymentmethod / subscription / payment / analytics / importexport）
```

```
cmd/api/main.go ──── 组合根：config → pool → 各域 NewService/NewRepository/NewHandler → httpserver.New
cmd/migrate/main.go ─ 迁移 CLI（up/down/version/force）
scripts/bootstrap ─── 开发环境建库建角色
internal/
  identity/      域：注册（单事务建用户+工作区+种子数据）、登录、会话、改密
  workspace/     域：工作区解析与授权（middleware + service + repository）
  category/      域：参考数据 CRUD（单文件风格）
  currency/      域：币种配置与手动汇率（单文件风格）
  paymentmethod/ 域：参考数据 CRUD（单文件风格）
  subscription/  域：订阅 CRUD + 状态机 + 周期计算（四层风格）
  payment/       域：付款/退款，金额不可变核心（单文件 service + handler）
  analytics/     域：Actual(SQL)/Forecast(Go 推演) 严格分离
  importexport/  域：JSON 全量导出
  platform/      设施：httpserver / config / database / logger / security / webutil
  db/generated/  sqlc 生成代码
  testsupport/   集成测试装配（与 main.go 平行的第二份布线）
pkg/             recurrence / money / errors —— 跨域纯库
db/              migrations + queries
```

依赖方向（编译期）：`platform` ← 各域；`pkg` ← 各域；`workspace → identity`（中间件读取登录主体）；
`payment → subscription`（校验订阅存在性）；`importexport → payment`。**无循环依赖**，依赖方向整体
由外向内收敛，符合预期。

## 4. 当前目录结构分析

**符合规范的部分**：

- `cmd/` 只放 `main`，逻辑极少（main.go 149 行，纯装配）——布局 Skill 的硬规则 ✓
- `internal/` 承载全部私有代码 ✓；`internal/db/generated` 隔离生成代码 ✓
- 包名全部小写、单词、与目录一致（`identity`、`workspace`、`subscription`、`currency`…）✓
- 每个包有真实的包注释，说明"是什么 + 计划书引用 + 边界约定" ✓（文档 Skill 的要求超出预期地满足）
- `api/openapi.yaml` 单一事实源 + 前端类型生成 ✓
- Makefile / .golangci.yml / compose.yaml / Dockerfile 齐备 ✓

**问题**：

- **模块命名**：`go.mod` 的 module path 是裸 `subtrack`（go.mod:1）。命名/布局 Skill 要求 module path
  匹拟仓库 URL（如 `github.com/z1zhang/subtrack`）。当前是本地个人项目，影响仅限于将来发布/被 import
  时的迁移成本（P3）。
- **`internal/testsupport` 是第二份组合根**（详见 A4）——结构性问题，不是目录问题，但它的存在方式
  （手工复制 main.go 的装配代码）会让"新增模块要改两处"成为常态。
- 无 `utils/`、`common/` 之类的垃圾目录；`webutil` 名字具体（请求解析 + DB 错误映射），不属滥用 ✓。
- `scripts/bootstrap` 作为一次性命令放 `scripts/`，符合 12-factor（管理任务一次性进程）✓。

## 5. 架构设计问题

### A1（P1 · Architecture/Dependency）payment 域在构造器内部自行创建跨域依赖

`internal/payment/payment.go:129-134`：

```go
func NewService(pool *pgxpool.Pool) *Service {
	return &Service{
		pool: pool,
		subs: subscription.NewService(subscription.NewRepository(pool)),
	}
}
```

问题：
1. DI Skill 硬规则"依赖必须经构造器注入，禁止在组件内部创建"。这里 `payment.Service` 隐藏创建了
   一个 **全新的** `subscription.Service` 实例——main.go 里那份订阅服务与此份并存，将来任何
   订阅服务的行为（拦截器、缓存、事件钩子）都会出现"payment 走的是另一份"的分裂。
2. `parseCharge` 内部又临时构造 `workspace.NewRepository(s.pool)`（payment.go:288），同样的模式。
3. 演进影响：当 payment 需要事务（见 A2）时，`pool` 与 `subs` 两条独立连接路径会成为事务化的
   直接障碍——跨两个实例的代码无法放进同一个 `pgx.Tx`。

建议（目标形态）：

```go
// payment 侧定义自己需要的最小接口（接口在消费方定义 —— structs-interfaces Skill）
type SubscriptionReader interface {
    Get(ctx context.Context, wsID, id uuid.UUID) (subscription.Subscription, error)
}
type WorkspaceReader interface {
    GetByID(ctx context.Context, id uuid.UUID) (workspace.Workspace, error)
}

func NewService(pool *pgxpool.Pool, subs SubscriptionReader, ws WorkspaceReader) *Service
```

main.go 注入已有的 subscription 服务与 workspace repo。这同时把"payment 依赖 subscription 具体
实现"降为"依赖一个 4 行接口"，跨域耦合面收窄。

### A2（P1 · Architecture/Correctness）退款校验存在 check-then-act 竞态

`internal/payment/payment.go:379-423`（CreateRefund）：

```go
refunded, err := ...SumConfirmedRefundsForParent(...)   // 读
if m.Amount.GreaterThan(parent.Amount.Sub(refunded)) { return ...ErrConflict }  // 判
row, err := generated.New(s.pool).CreatePayment(ctx, params)                    // 写
```

读-判-写三步无事务、无锁。两个并发的退款请求可以同时通过 `≤ 可退余额` 检查，各自插入退款，
**合计超过原 charge 金额**——违反 v1.1 §4.7 的核心财务不变量"退款 ≤ 可退余额"。`Void`（payment.go:557-591）
的"先数退款再作废"是同一模式。数据库 Skill 对此有明确规则："读取即将修改的数据时使用
SELECT FOR UPDATE"。

风险定级说明：Personal Edition 单用户、单副本，被真实利用需要同一账号并发双开，因此不是 P0；
但这是**财务正确性**问题，集成测试不打并发路径所以永远绿，属于"测试护网之外的不变量"。

建议：`CreateRefund`/`Void` 包裹单事务，对 parent 行 `SELECT ... FOR UPDATE`
（sqlc 原生写 `FOR UPDATE` 即可），余额校验与插入在锁内完成。identity.CreateRegistration
（repository.go:76-154）已经示范了正确的 `Begin/defer rollback/Commit` 模式，照抄结构即可。

### A3（P1 · Architecture/Correctness）subscription.Update 双写无事务

`internal/subscription/service.go:318-328`：

```go
if err := s.repo.Update(ctx, merged); err != nil { ... }
if recomputePeriods {
    if err := s.repo.SetPeriod(ctx, merged); err != nil { ... }  // 第二次独立写
}
```

`UpdateSubscription` 与 `SetSubscriptionPeriod` 是两条独立语句。中间失败 ⇒ 数据半新半旧
（如金额已改、周期未重算）。同样地 `List + Count` 两查（service.go:173-181）有分页漂移的小风险
（同请求内 total 与 page 不一致，P3 级）。`Pause/Resume/Cancel/Renew` 都是单语句写，安全。

建议：给 Repository 增加一个事务型方法（或 repo 暴露 `WithTx`），把 Update+SetPeriod 合并为一个
原子操作。这条与 A1 相关：subscription 的事务化路径同样会被"repository 接口无事务语义"约束，
需要先决定事务归属层（建议：事务边界在 repository 内部，service 只描述业务步骤）。

### A4（P1 · Maintainability/Engineering）main.go 与 testsupport/server.go 双份手工布线

`cmd/api/main.go:85-110` 与 `internal/testsupport/server.go:61-95` 是两份各自维护的装配代码。
**这不是理论风险——本次审查前的开发中刚发生过**：新增 `internal/currency` 模块时只改了 main.go，
集成测试立即 404（currency 路由没挂），补改 testsupport 才恢复。每新增一个域模块，都要记得同步
两处；忘记的后果是测试悄悄偏离生产装配（测的是另一台机器）。

建议：把模块注册表提为一份代码，两个入口共用：

```
internal/app/app.go          // func RegisterModules(pool, log) []Module（或返回 *chi.Mux 片段）
cmd/api/main.go              // config + pool + app.Mount + httpserver
internal/testsupport/server.go // 同样调 app.Mount
```

这是 golang-refactoring Skill 的典型"纯结构迁移"：行为不变、有完整集成测试当安全网、
一次 PR 完成。是所有 P1 里**收益/成本比最高**的一项。

### A5（P1 · Security）登录限流键可被伪造的 X-Forwarded-For 稀释

链路：`httpserver.Router` 挂了 `middleware.RealIP`（server.go:45）→ chi 的 RealIP **无条件信任**
`X-Forwarded-For` 并改写 `r.RemoteAddr` → `security.ClientIP` 读 `RemoteAddr`（ratelimit.go）→
`identity/handler.go:131` 以 `"login:" + email + ":" + ip` 为限流键。

攻击：每个请求携带随机 `X-Forwarded-For: 1.2.3.4`（不停变换）→ 每次命中不同 key →
固定窗口计数器形同虚设 → 邮箱维度爆破不再受限。缓解因素：目标部署在无反向代理的自托管环境时
RemoteAddr 是真实的（RealIP 只在头存在时改写，攻击者直接连服务时仍可伪造头）；bcrypt cost 12
使在线爆破昂贵；Personal Edition 单账号目标面小。故定 P1 而非 P0。

建议（按部署形态选一）：
- 无代理部署：去掉 `middleware.RealIP`，`ClientIP` 直接用真实 RemoteAddr（默认建议）；
- 有代理部署：引入"受信代理跳数"配置（`cfg.HTTP.TrustedProxies`），只信最外一跳；
- 并把限流键改为纯 email 维度 + IP 作为二级惩罚维度。

## 6. Go 语言设计规范问题

### A6（P2 · Package Design）模块分层风格漂移：四层 vs 单层并存

项目声明（HANDOFF、subscription/domain.go:5-7）的规范是"domain/repository/service/handler 四层"，
实际存在两种形态：

| 形态 | 模块 | 说明 |
| --- | --- | --- |
| 四层 + Repository 接口 | identity、subscription、workspace | service 依赖接口，SQLCRepository 实现 |
| 单文件，service 直持 `*pgxpool.Pool` | category、currency、paymentmethod、analytics、payment、importexport | `generated.New(pool)` 直接散布在 service/handler 内 |

判定与建议：两种风格各自都"能打"——接口 Skill 警告单一实现+无 mock 的接口是过早抽象，数据库
Skill 又倾向 repository 边界。**问题不在选哪种，在于没有成文规则，导致每新增一个模块都要重新
发明一次决定**（currency 是今天刚写的，我选择了单层风格——因为 category 是最近的先例；
而 payment 作为最需要事务的域反而是单层，说明漂移已经在伤害判断）。建议写入 CLAUDE.md/AGENTS.md：

> 含多语句写或状态机的域（subscription、payment、未来的 reminder）→ 四层 + Repository 接口；
> 参考数据/只读聚合（category、paymentmethod、currency、analytics）→ 单层直持池。

### A7（P2 · Go Idiomatic）payment service 签名泄漏 sqlc 生成类型

`internal/payment/payment.go:224`：`parseCharge(...) (generated.CreatePaymentParams, error)`。
service 层（业务层）的内部函数以基础设施层生成的 DB 参数结构为返回值，把"如何持久化"焊进了
"如何校验业务"。当 payment 走向 repository 抽象（A1/A2 的前置）时，这是第一个要拆的点：
让 parseCharge 返回领域结构 `validatedCharge{...}`，repo 负责翻译成 params。

### A8（P2 · Go Idiomatic）`identity.Service.NewSession` 以字符串传递 UUID

`internal/identity/service.go:179`：`NewSession(ctx, userID string)`；调用方 handler.go:105 先
`result.User.ID.String()` 再被 service `uuid.Parse` 还原。类型应该在边界处终止，不应 string→UUID→
string 往返。改签名为 `uuid.UUID`，3 行 PR。

### A9（P2 · Maintainability）配置表面与实际行为脱节

`config.go` 定义并校验了三个无消费者的字段：
- `Session.TTL`（config.go:58）—— identity 用硬编码常量 `SessionTTL = 720h`（service.go:22），
  设 `SUBTRACK_SESSION_TTL` 无任何效果；
- `Session.Secret`（config.go:57）—— 全库无引用（会话是服务端存储，确实不需要 secret；那就不该配）；
- `HTTP.TrustedOrigins` + `OriginList()`（config.go:26-44）—— 无 CORS 中间件消费。

12-factor 与显式优先原则都要求：配置项要么真实生效，要么删除。当前状态会让运维者误以为改了
TTL。建议：`TTL` 接进 identity（NewService 选项或构造参数），`Secret` 删除，`TrustedOrigins`
留作 A5 的受信代理配置或删除。

### A10（P3 · Go Idiomatic）`webutil.ParseUUID` 静默吞掉非法 UUID

`webutil/webutil.go:62-71`：解析失败返回 `(nil, nil)`，注释说"调用方按上下文处理"。当前唯一
消费方是 importexport（导出场景可接受），但它是个公开导出函数，将来任何人调用都会掉进
"非法输入被当作空值"的坑。建议改为返回错误，或收敛为包内私有。

### A11（P3 · Go Idiomatic）零碎命名/语义问题

- `subscription.Service.Pause/Resume/Cancel` 通过 `repo.SetPeriod` 持久化**状态**（service.go:344 等）
  ——查询名叫 SetSubscriptionPeriod 却承担 status/cancel_at_period_end 写入。语义偏窄的名字
  让读者在状态机代码里找不到"status 在哪写的"。改名 `SetStateAndPeriod` 级别即可。
- `identity` 各处自备 `pgUUID/uuidFromPg`（repository.go:51-60），而 platform/database 已有
  `PgUUID/UUIDFromPg`；payment 又有 `pgNum/DecNum`、`uuidToPg/timeToPg`。转换助手三处开花，
  建议统一收进 `platform/database`（DecNum 属于它）。
- 每个域重复定义 5 行的 `statusResponse`/`scope()`。属"少量复制优于依赖"的可接受范围，不建议抽象
  ——但 `scope()` 有 5+ 份逐字复制的样板，若做 A4 的 app 包可顺带评估。

## 7. 业务模块边界分析

逐模块评估（边界清晰度、职责单一性、可独立演进性）：

| 模块 | 边界 | 评价 |
| --- | --- | --- |
| identity | ★★★ | 注册单事务、会话生命周期、限流齐全；唯一瑕疵是 NewSession 的 string 入参（A8）与 `SetMiddleware` 两段式初始化（handler.go:37——因 middleware↔service 互相需要，可接受，但构造器注入更干净） |
| workspace | ★★★ | 授权语义正确（404/403 策略有意识地区分存在性泄漏），中间件薄，ctx 注入是全项目正确的横切点 |
| subscription | ★★★ | 状态机+周期计算职责清晰，`Input` 的 PATCH-nil 语义统一；问题在 A3 双写与 `money.Validate` 只做语法校验（见 A13） |
| payment | ★★ | 财务不变量设计一流（不可变金额、退款快照继承、作废约束），但实现层把三条依赖线都握在手里（A1/A2/A7） |
| analytics | ★★★ | Actual/Forecast 物理隔离（SQL 聚合 vs Go 推演）是文档化的架构不变量，且注释在每个入口重复申明——极好 |
| category/currency/paymentmethod | ★★★ | 参考数据 CRUD，单层风格，无越界 |
| importexport | ★★ | 导出用 `map[string]any` 而非 typed DTO（export.go:34-40）——HANDOFF 已自我记录此偏差；泛型 `listAll` 分页器写得干净 |

**跨模块访问内部实现的情况**：`payment → subscription.Service.Get`（经具体类型，见 A1）是唯一
一处模块间深度耦合；`importexport → payment.DecNum`（payment.go:603 为此导出）是第二处——
DecNum 属于 pgtype 转换助手，应住在 platform/database（A11 顺带解决）。

**重复业务逻辑**：`parseDate` 在 subscription（service.go:29，调 webutil）与 payment
（payment.go:140，本地重写）各有一份，后者应直接用 `webutil.ParseDate`。mapDBError 的
pgx.ErrNoRows→ErrNotFound 映射在 5 个包里各写一份，webutil.MapDBError 已存在——统一引用即可。

## 8. 依赖关系分析

- **无循环依赖**（编译器已证明，Go 不允许）。潜在风险点：`workspace → identity`（读 Login）与
  任何 `identity → workspace` 的未来需求（如按工作区撤销会话）会在 workspace 形成环。
  预防方案：identity 侧用消费方接口（`WorkspaceScopedSessions`）即可破环，不必现在做。
- **platform 零业务依赖**（httpserver 通过 MountFunc 回调保持 domain-free，server.go:25 的设计
  是有意的且正确）✓
- **依赖深度浅**：handler→service→repo 三层封顶，无 A→B→C→D 链 ✓
- DI 形态：手工构造器注入，7 个服务、无生命周期管理需求（除 pool）——**规模判断正确，不引入
  wire/dig/fx 完全符合 DI Skill 的决策表**（<10 服务用手工）✓

## 9. 数据库与基础设施设计分析

**好的部分**：
- sqlc 而非 ORM，SQL 全部可见、参数化 ✓（数据库 Skill 的核心主张）
- 排序注入双重防护：Go 侧白名单（domain.go:129）+ SQL 侧 CASE WHEN 参数化（subscriptions.sql）✓
- 迁移走 golang-migrate + 版本化文件 + up/down 全回滚集成测试（migrations_integration_test.go
  用临时 scratch 库，绝不碰开发库——非常严谨）✓
- 池有 MaxConns/MinConns/Ping 验证、healthz 走 2s 超时 ✓
- identity 注册事务：Begin/defer rollback/Commit 的正确姿势 ✓

**问题**：

### A12（P2 · Engineering）连接池缺生命周期参数

`platform/database/database.go:27-33` 只设 MaxConns/MinConns。数据库 Skill 要求池必须配置
`MaxConnLifetime`/`MaxConnIdleTime`——长期运行下被 LB/防火墙静默掐断的陈旧连接会表现为周期性
偶发 500。加两行：

```go
poolCfg.MaxConnLifetime = 30 * time.Minute
poolCfg.MaxConnIdleTime = 5 * time.Minute
```

### A13（P2 · Correctness）订阅币种只做语法校验

`pkg/money/money.go:31-43` 的 `Validate` 只查"3 个大写字母"。`subscription.Create`
（service.go:72）据此接受任意拼写的"币种"（如 `CYN`——CNY 的手误）入库，污染后续所有
按币种聚合的统计。currency 域已有 `money.Known()` 的 ISO 4217 真表（codes.go），订阅创建/更新
应改用 Known 校验（或更进一步：校验币种在工作区已配置）。3 行改动 + 一个集成测试用例。

### A14（P3 · Security）SPA 静态服务的路径健壮性

`cmd/api/main.go:34-46` `spaHandler` 拼接 `dist + r.URL.Path` 后 os.Stat。`http.FileServer`
自身会拒绝含 `..` 的路径元素，故无可利用的遍历；但 os.Stat 的存在性探测先于 FileServer 的
拒绝发生。收紧方式：先 `path.Clean` 且拒绝含 `..` 的请求，或直接依赖 FileServer 而不做
Stat 探测。低风险，顺手修。

## 10. 可维护性与扩展性分析

**新增一个业务域的成本**（当前）：migration → queries → sqlc → 模块包 → openapi → 前端。
模块自身完全自治（Routes 自挂载），**除了必须改两个装配点**（main.go + testsupport，A4）。
这是当前唯一"加功能必须动多处"的结构性摩擦。

**测试护网质量**：11 个包的集成测试打真实 PG、覆盖每个端点的正常路径 + 隔离测试（两用户互访
404/403——计划书钦定的最高优先级项）。这是本项目最有价值的资产：A1-A4 的任何重构都有
HTTP 行为级安全网。短板：① 订阅 service 的合并/周期重算逻辑（service.go:187-329，143 行
纯业务规则）**没有单元测试**，只有穿过 HTTP 的间接覆盖——这正是 Repository 接口声称的
"unit-testable"从未兑现的地方；② Makefile 的 test 目标未带 `-race`（测试 Skill：CI 必跑
race），限流器、并发退款等恰是 race 敏感区；③ 无 CI 流水线（无 .github/）——lint/test/integration
全部依赖开发者手动执行（HANDOFF 的"用户规矩"部分补偿了这一点，但机器门禁缺位）。

**可演进性判断**：Phase 3 的标签、CSV 导入导出、提醒 Worker（Task 14）都能以"新模块"形态
滑入现有结构；提醒 Worker 需要 `cmd/worker` 新入口——届时 A4 的 app 包让 worker 复用域装配
而不重复布线，这也是做 A4 的第二个理由。

## 11. 问题清单及优先级

| # | 优先级 | 类型 | 位置 | 问题 |
| --- | --- | --- | --- | --- |
| A2 | **P1** | Correctness/Architecture | payment.go:379-423, 557-591 | 退款余额校验 check-then-act 竞态，并发下可超退；Void 同型 |
| A3 | **P1** | Correctness/Architecture | subscription/service.go:318-328 | Update+SetPeriod 双写无事务，可致半更新状态 |
| A5 | **P1** | Security | httpserver/server.go:45 + identity/handler.go:131 | RealIP 无条件信任 XFF，稀释登录限流键 |
| A4 | **P1** | Maintainability | main.go vs testsupport/server.go | 双份组合根，新增模块需改两处（已有实际事故） |
| A1 | **P2→P1 边缘** | Dependency | payment.go:129-134, 288 | 构造器内部自建跨域 service/repo 实例 |
| A6 | **P2** | Package Design | 全局 | 四层/单层两种模块风格无成文规则 |
| A7 | **P2** | Go Idiomatic | payment.go:224 | service 签名返回 sqlc 生成类型 |
| A9 | **P2** | Maintainability | config.go:26-61 | Session.TTL/Secret、TrustedOrigins 无消费者 |
| A13 | **P2** | Correctness | money.go:31 + subscription/service.go:72 | 币种仅语法校验，拼写错误入库 |
| A12 | **P2** | Engineering | database/database.go:27-33 | 池缺 MaxConnLifetime/IdleTime |
| A15 | **P2** | Testing | subscription/service.go | 143 行合并/周期业务规则无单元测试 |
| A16 | **P2** | Engineering | Makefile、无 .github/ | 无 -race、无 CI 门禁 |
| A8 | **P3** | Go Idiomatic | identity/service.go:179 | UUID 以 string 往返传递 |
| A10 | **P3** | Go Idiomatic | webutil.go:62-71 | ParseUUID 静默吞非法输入 |
| A11 | **P3** | Go Idiomatic | 多处 | SetPeriod 语义窄名、pgtype 助手三处重复、parseDate/mapDBError 重复 |
| A14 | **P3** | Security | main.go:34-46 | SPA 路径 Stat 先于 FileServer 拒绝 |
| A17 | **P3** | Engineering | go.mod:1 | module path 非仓库 URL 形式 |
| A18 | **P3** | Documentation | 仓库根 | 无 LICENSE/CHANGELOG（个人项目可延后） |

## 12. 推荐的目标架构

**保持模块化单体不变。** 不引入 Clean Architecture 全套用例层、不引入 DI 框架、不拆微服务、
不为 payment 造 ports/adapters。目标形态只在现有骨架上做 5 处收敛：

1. **单一装配源**（A4）：`internal/app` 持有模块注册表，main 与 testsupport（与未来的 cmd/worker）
   共用。
2. **payment 域事务化 + 依赖注入**（A1+A2+A7）：提取 repository（含事务），跨域读取走消费方
   接口，`CreateRefund/Void` 在 `FOR UPDATE` 锁内完成校验与写入。
3. **subscription 域原子更新**（A3）：Update+SetPeriod 合并为单一事务方法。
4. **分层风格成文**（A6）：按"是否多语句写/状态机"二分，写进项目 agent-config（CLAUDE.md）。
5. **配置诚实化 + 限流可信化**（A9+A5）：删/接通无效配置项；RealIP 改为可配置信任。

## 13. 推荐的目标目录结构

```
subtrack/
├── cmd/
│   ├── api/main.go            # 不变（更薄：调 internal/app）
│   ├── migrate/main.go        # 不变
│   └── worker/main.go         # Task 14 落地时新增，复用 internal/app
├── internal/
│   ├── app/                   # 【新增】模块注册表：RegisterModules(pool, log) → chi 路由挂载
│   ├── identity/  workspace/  subscription/  payment/
│   │                          # 四层域：+ payment 补 repository.go + tx.go
│   ├── category/  currency/  paymentmethod/  analytics/  importexport/   # 单层域，不变
│   ├── platform/              # + database 收编 pgNum/DecNum 等 pgtype 助手
│   ├── db/generated/          # 不变
│   └── testsupport/           # 改为调 internal/app（自身只剩 HTTP 客户端与注册辅助）
├── pkg/                       # 不变（recurrence/money/errors），文档注明"内部共享库"语义
├── db/  api/  web/  scripts/  # 不变
```

目录层面**没有**需要移动的现有代码——这与"不为规范而重构"的约束一致；变动全部是
"包内新增文件 + 装配收敛"，不产生跨包搬迁。

## 14. 重构实施路线

按 golang-refactoring Skill 的纪律（结构/行为分离、每步绿、原子提交）排序，前两步互相独立
可并行，其余有依赖：

| 步骤 | 内容 | 风险 | 验证 |
| --- | --- | --- | --- |
| ① A4 装配收敛 | 新建 internal/app，main/testsupport 改调它 | 低（纯结构迁移，集成测试即安全网） | `go test ./...` + integration 全绿 |
| ② A12 池参数 + A13 币种校验 + A8/A10/A14 小修 | 各自独立小 PR | 低 | 各配一个失败用例先行 |
| ③ A5 限流 | 去 RealIP 或受信代理配置；补一个"伪造 XFF 不改变限流键"的测试 | 低 | 单测 + 手工 curl |
| ④ A9 配置 | TTL 接通 identity / 删 Secret、TrustedOrigins | 低 | 单测 |
| ⑤ A1 payment 依赖注入 | 消费方接口 + main 注入 | 中 | 集成测试（行为不变） |
| ⑥ A2+A7 payment 事务化 | 提取 repo、FOR UPDATE、parseCharge 返回领域结构 | **中高**（触碰财务核心） | 先写并发退款失败用例（两个 goroutine 同时退满额），红→绿 |
| ⑦ A3 subscription 原子更新 | repo 增事务方法 | 中 | 先写"SetPeriod 失败则 Update 回滚"用例 |
| ⑧ A6 风格成文 + A11 助手收编 | 文档 + 小迁移 | 低 | — |
| ⑨ A15 单测补齐 + A16 CI | subscription service 表驱动单测；GitHub Actions 跑 lint+test+race+integration | 低 | CI 自身 |

⑥⑦ 是仅有的两处"行为修正型重构"（并发语义改变），必须先有红灯测试再动（refactoring Skill
的安全网门槛）。①-⑤ 均为行为保持型。

## 15. 当前架构中值得保留的设计

这些是审查中明确认定**正确且应作为项目规范延续**的：

1. **`pkg/recurrence` 的形态**：纯函数、零依赖、包注释即规格（月末锚点不漂移规则写进 doc）、
   309 行测试覆盖 DST/闰年/月末。"全项目日期加法只准走这里"的单一事实源纪律。
2. **`pkg/money` 的 decimal 纪律**：禁止 float、混币运算报错、存储不预舍入、展示时才
   RoundHalfUp、ISO 4217 minor units——每一层都有测试。
3. **analytics 的 Actual/Forecast 物理隔离**：SQL 聚合（快照金额）与 Go 推演（周期规则）
   分居两处且在每个入口注释申明——统计口径不可混淆的架构级保障。
4. **工作区隔离模型**：授权在中间件一次性解析、服务层拿 `Authorized` 即可信；404-vs-403
   的存在性不泄漏原则 + 专项隔离测试（计划书钦定最高优先级项，已兑现）。
5. **统一错误封装**（httpserver.RespondError）：领域错误带状态码直达，未知错误 500 且细节只进
   日志——error-handling Skill 的"不给用户暴露技术细节"和"单一处理规则"都满足。
6. **webutil 的边界守卫**：64KiB JSON 上限 + DisallowUnknownFields + 参数化排序白名单。
7. **每域 `Routes(r chi.Router)` 自挂载**：模块自治的组合根模式，main 保持纯装配。
8. **identity 的安全细节**：会话令牌只存哈希、改密撤销全部会话、限流键含 email+IP、
   bcrypt cost 12 且注明选型理由。
9. **迁移测试**：临时库 + 全 up/down 回滚验证，绝不触碰开发库。
10. **手工 DI 的克制**：没有引入任何 DI 框架——在 7 个服务的规模下这是正确判断而非偷懒。

## 16. 最终架构评价

**结论：架构合格且相当克制，适合长期维护，无需更换架构模式。**

- 方向对：模块化单体 + 域自治 + 纯领域库 + sqlc 直 SQL，与项目规模精确匹配，没有为想象中的
  未来预付复杂度。
- 底座硬：周期数学、金额精度、统计口径、工作区隔离——四个"数据正确性根基"全部有架构级
  保障和测试，这在同类个人项目里罕见。
- 债务集中且可偿还：四个 P1 全部有明确的、小 PR 尺度的修复路径，其中两个（A2/A3）是并发
  正确性缺口、两个（A4/A1）是装配与依赖卫生；没有一个是"需要重写"级别。
- 需要警惕的趋势只有一个：**规范靠记忆而非成文**（四层/单层的选择、双装配点、配置项存废都
  是"想做对但没落纸"的产物）。修掉 A4、写下 A6 的规则之后，这个代码库的演进成本会显著
  低于同类项目。

建议按 §14 顺序推进；等用户确认后进入重构阶段。
