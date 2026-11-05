# SubTrack — 项目规范（Claude/Agent 必读）

唯一权威产品文档：`SubTrack-Development-Plan.md`（v1.1）。
交接与近期状态：`HANDOFF.md`。架构审查结论：`docs/architecture/code-review.md`。

## 技术栈

Go 1.26（chi + pgx + sqlc + golang-migrate）· PostgreSQL · React 19 + TS（web/，规范见 `frontend-design-blueprint.md`）。
改后端 API 的完整闭环：migration → `sqlc generate` → repository → service → handler（typed DTO）→ `api/openapi.yaml` → `cd web && npm run generate`。漏任何一步类型断裂。

## 模块分层规范（成文规则，勿再逐模块发明）

两种合法形态，按域的写复杂度选择：

| 域特征 | 形态 | 现有先例 |
| --- | --- | --- |
| 多语句写、状态机、财务不变量 | **四层**：`domain.go` / `repository.go`（Repository 接口 + SQLCRepository）/ `service.go` / `handler.go` | `subscription`、`payment`、`identity`、`workspace` |
| 参考数据、只读聚合 | **单层**：service 直持 `*pgxpool.Pool`，一个文件 + handler | `category`、`currency`、`paymentmethod`、`analytics` |

跨域依赖：在**消费方**定义窄接口注入（先例：`payment.SubscriptionReader`），禁止在构造器里 `New` 别的域的服务（会造出游离实例）。
事务边界放 repository 内（先例：`identity.CreateRegistration`、`payment.CreateRefund` 的 FOR UPDATE、`subscription.UpdateWithPeriod`）。

## 装配规范

一切域模块注册只改 `internal/app/app.go`（组合根）。`cmd/api/main.go` 与 `internal/testsupport` 都经它挂载——
**新增模块绝不允许再分别改 main 与 testsupport**（历史上出过集成测试 404 的事故）。

## 共享助手（勿在域内重写）

- pgtype 转换：`internal/platform/database`（`PgUUID/UUIDFromPg/UUIDToPgPtr/TimeToPg/TimeToPgPtr/NumToPg/PgNumToDec`）
- DB 错误映射：`webutil.MapDBError`（ErrNoRows→404，23505→409，23503→400）
- 请求解析/校验错误：`internal/platform/webutil`；日期解析统一 `webutil.ParseDate`
- 金额/周期：只准走 `pkg/money` 与 `pkg/recurrence`（decimal，禁 float；日期加法禁手写）

## 验证（改任何 Go 代码后必跑）

```sh
go build ./... && go vet ./...
go test ./...
golangci-lint run ./...
SUBTRACK_DATABASE_URL=postgres://subtrack:<pw>@192.168.1.202:5432/subtrack?sslmode=disable \
  go test -tags=integration ./internal/...        # 集成测试是重构安全网
```

涉及并发/财务不变量的改动：先写能复现的红灯测试再修（先例：`TestRefundConcurrentDoesNotExceedCharge`）。

## 提交规范

英文 commit，正文列验证命令与结果（看 `git log` 风格）。结构迁移与行为修正分行提交，不混。
