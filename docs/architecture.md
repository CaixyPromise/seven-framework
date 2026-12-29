# Architecture

## System boundary

Seven Framework is distributed as one Go API service plus Web assets. Nginx serves the SPA and forwards only `/api/` to the Go service. The Web build is not an npm package and the Go service does not embed or serve the SPA in the first public release.

## Go domain architecture

Application modules live under `seven-framework-server/internal/app`. A module may expose these layers:

- `controller`: HTTP entry points;
- `job`: scheduled entry points;
- `listener`: message-consumer entry points;
- `facade`: stable cross-module and external application contracts;
- `application`: use-case orchestration and transaction boundaries;
- `domain`: aggregates, value objects, policies, and core business rules;
- `infrastructure`: persistence and provider adapters.

Allowed directions are entry point to local facade/application, application to domain/facade, facade to domain, and domain to infrastructure ports. Infrastructure cannot import higher-level application packages. Cross-module use is through API or facade contracts rather than another module's internal application implementation.

The test suite contains import-boundary checks. A directory rename or provider integration must keep those checks green.

## Shared infrastructure

The bootstrap layer assembles modules and adapters. Shared infrastructure provides database access, caching, RabbitMQ, observability, security primitives, and HTTP protocol support. Optional infrastructure is activated by configuration; disabled features must not silently become partially active.

### 业务异步任务

使用 `internal/infrastructure/job/tasks`。在模块安装时注册一次处理函数，将返回的 `Enqueue` 方法传给需要提交任务的用例。下面用刷新索引举例，`service.RefreshIndex` 由业务模块实现。

```go
type RefreshIndex struct {
    OrganizationID int64 `json:"organizationId"`
    ItemID         int64 `json:"itemId"`
}

// 模块安装时注册，处理函数签名为 func(context.Context, RefreshIndex) error。
refresh, err := tasks.Register(deps.Infra.Tasks, "catalog.refresh.v1", service.RefreshIndex)
if err != nil {
    return err
}

// 业务事务中提交，返回错误时让整笔事务回滚。
return deps.Infra.Transactor.WithinTransaction(ctx, func(tx context.Context) error {
    if err := saveItem(tx, item); err != nil {
        return err
    }
    _, err := refresh.Enqueue(tx, RefreshIndex{OrganizationID: orgID, ItemID: item.ID})
    return err
})
```

- 任务跟随传入的事务提交或回滚。省略事务时立即写入 Outbox。任务名最长 64 个字符，以小写字母开头，可包含小写字母、数字、点、下划线和连字符。修改不兼容的参数时使用新名称，让旧处理函数先排空已有任务。
- 任务数据以 JSON 明文保存，含追踪信息最多 16 KiB。只传必要的业务编号，执行时重新校验组织、归属和业务状态。密码、验证码、令牌和文件内容请勿入队。
- 原有进程每秒扫描一次到期任务，每批最多 20 条、并发 4 个。没有注册任务时不启动轮询。关闭 `scheduler.enabled` 时仍能提交，需有同一部署范围内的实例开启调度并注册同名任务才能消费。
- 处理函数需响应 `ctx` 取消，单次上限为 30 秒或本轮调度剩余时间中的较短者。成功返回 `nil`。普通错误和 panic 最多重试 3 次，依次等待约 5 秒、30 秒和 2 分钟。确定无法恢复时返回 `tasks.Permanent(err)`。最终失败保留为 `DEAD`，按任务编号查 `business_task` 日志。
- 进程中断后，其他实例可在 Outbox 租约过期后重新领取，默认租期 10 分钟。外部操作可能已完成，处理函数应使用 `tasks.ID(ctx)` 或业务唯一键防止重复生效。每次主动提交都会获得新编号。

### 操作日志

已接入 `OperationLogger.Wrap` 的接口按操作性质记录。普通查询、预览和文件上传共用 256 条的内存队列。只读 POST 需在 `OperationLogSpec` 标记 `QueryOnly`。队列已满或写入失败时计数并输出告警，正常停机时在关闭数据库前尽量写完。

登录、导出和其他已接入的写操作只追加最终结果。成功为 1，失败为 0。操作开始前检查日志表及写入权限，检查失败返回 503。用户和权限管理中使用授权变更事务的操作，将成功审计和业务数据一起提交。审计写入失败会回滚变更，失败记录在事务外单独写入。

登录等涉及外部状态的操作在返回响应前同步写日志。写入失败时，已有任务队列只补写脱敏的结果摘要，用服务端生成的唯一编号防止重复，不重放业务。队列与日志表共用数据库，数据库整体中断时两者可能同时不可用，此时服务输出 `operation_audit_failed` 告警。进程在外部操作生效后、记录持久化前退出，也可能丢失该次记录。

数据库触发器禁止修改已有日志和删除关键审计。清理只影响明确标记为普通的日志。历史行默认保留，旧版没有最终结果的记录保留原值，不进入结果列表、详情和导出。执行迁移需要创建触发器的权限。升级时先停旧写入程序，执行迁移并启动新版。旧版会改写日志，迁移后不可直接切回。拥有修改表结构权限的数据库管理员仍能撤销这些限制。

## Database identity and relationship contract

Persisted internal entity IDs use signed `BIGINT` columns populated by the
shared Snowflake generator. External and protocol-owned identifiers may remain
strings, but their database columns must use a reviewed bounded `VARCHAR`;
identifier-shaped columns may never use `TEXT` or another unbounded text type.
API and Web boundaries preserve Snowflake values as decimal strings so
JavaScript cannot lose integer precision.

Database foreign keys are prohibited. Relationship ownership, existence
checks, atomic reference updates, and orphan cleanup belong to the application
transaction and maintenance workflows. CI scans every migration for unbounded
text IDs and scans all future migrations for new `FOREIGN KEY` or `REFERENCES`
declarations. MySQL and PostgreSQL clean-migration acceptance also inspect the
resulting schema and require zero text IDs and zero foreign keys.

## Web application

`seven-framework-web` is a React, TypeScript, Vite, Ant Design, and Pro Components application. It consumes same-origin `/api` routes in production. Runtime branding and feature availability come from API contracts rather than hard-coded private deployment values.
