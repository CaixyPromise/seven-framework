# Configuration

## Filesystem contract

The service reads `application.yaml` and an optional profile file such as `application-prod.yaml` from the resolved configuration directory. Release packages include `application.example.yaml`; copy it to `application.yaml` before starting the service.

Resource resolution is deterministic:

1. explicit `--config-dir` and `--migrations-dir`;
2. `--home`;
3. `SEVEN_FRAMEWORK_HOME`;
4. the package root inferred from the executable in `bin/`.

The service does not use an arbitrary current working directory as a release fallback. Required directories and `application.yaml` are validated before bootstrap.

## Environment variables

Configuration keys are mapped to uppercase underscore environment variables. Examples:

```text
SERVER_PORT
SERVER_CONTEXTPATH
DATASOURCE_DRIVER
DATASOURCE_MYSQL_ENABLED
DATASOURCE_MYSQL_DSN
DATASOURCE_POSTGRES_ENABLED
DATASOURCE_POSTGRES_DSN
CACHE_REDIS_PASSWORD
RABBITMQ_URL
```

Use environment variables or a deployment secret manager for passwords, DSNs, cryptographic material, OAuth credentials, and notification-provider secrets. Do not place those values in images, archives, example files, or source control.

## Safe defaults

The public example binds to loopback, disables datasource, cache, RabbitMQ, Docker, setup, and login integrations, and does not contain credentials. Enable only the capabilities whose dependencies and security keys have been configured. Production security validation remains active and can reject incomplete or unsafe values.

## Local first-run configuration

Use `scripts/dev/init-local.sh` with exactly one MySQL or PostgreSQL DSN. It
creates `.local/configs/application.yaml`, a local master key, and an RSA
signing key pair with mode `0600`; `.local/` is ignored by Git. The generated
development configuration enables migrations, Redis, setup, login, and SSO.
RabbitMQ remains disabled unless `--rabbitmq-url` is supplied.

The initializer refuses to overwrite an existing configuration and never
prints secrets. Start it with `make -C seven-framework-server run-local`, then
create the first owner through `/setup`. These development defaults are not a
production deployment template.

## Local OAuth verification

Register the exact browser origin and callback path for each test client.
For a UI on port 39111 use `http://127.0.0.1:39111/oauth/landing/github`
and `http://127.0.0.1:39111/oauth/landing/google`. Start from Account Security
or the sign-in page. Opening a callback URL directly omits the one-time request state.

If consent succeeds but the server cannot exchange the code, check DNS from
the server environment. Some development proxies return addresses in
`198.18.0.0/15`, which the outbound policy blocks by default. Prefer public
DNS resolution for the provider endpoints. When using a trusted local proxy
that requires synthetic addresses, merge only the required hostnames into
the local configuration. This trust list also affects other outbound clients.

```yaml
microservice:
  outbound:
    trustedHosts:
      - github.com
      - api.github.com
      - oauth2.googleapis.com
      - openidconnect.googleapis.com
      - www.googleapis.com
```

Keep TLS verification enabled and leave the restricted address range blocked.
Restart the test instance and begin a fresh authorization. Check cancellation
before granting access, then bind, sign out and sign in again. Verify the
same platform user ID. Test provider revocation separately from local unbinding.

### GitHub 与 Google 授权维护

在个人中心的账号安全页可检查授权。平台使用登录授权时会向对应服务核对有效性。过期或收到 401 时需要重新授权，网络错误和限流保留原记录。解绑前需要完成二次验证，并保留当前平台可用的密码或通行密钥。解绑会结束该身份的登录会话。要撤销第三方应用的权限，还需在 GitHub 或 Google 的账号设置中移除应用。

以下命令在服务工作目录中执行。默认只检查登录授权的关联关系和重复范围，输出记录编号、版本和原因。invalid_identity 表示找不到可匹配的有效身份，duplicate_scope 表示同一身份有较新的同范围记录。先核实保留项，再逐条处理。保存命令输出到受控的运维日志，只有 committed 为 true 才表示已提交。回滚使用隔离时返回的 nextVersion 和 marker，记录已变化时需重新核查。

```sh
seven-framework-server oauth-audit --config-dir ./configs
seven-framework-server oauth-audit --config-dir ./configs --action quarantine --id "$ID" --version "$VERSION" --reason "$REASON"
seven-framework-server oauth-audit --config-dir ./configs --action rollback --id "$ID" --version "$NEXT_VERSION" --marker "$MARKER"
```

## 邮件恢复与调用追踪

通知模块沿用数据库事务内的投递记录和 Outbox。默认由当前进程处理，已启用 RabbitMQ 的安装继续使用各自范围的队列。无需新增服务或迁移表。验证码和普通投递在同一批次内分开处理，批次间仍可能排队。

| 发送结果 | 处理方式 |
| --- | --- |
| SMTP 明确接受 | 记录为已发送。实际进入邮箱的结果以邮件服务商为准 |
| 临时拒收或提交前网络中断 | 按发送规则重试。验证码最多再试两次，间隔约 3 秒、10 秒，每次检查有效期与验证步骤版本 |
| 永久拒收 | 检查地址与发送设置，停止自动重试 |
| 提交后失去响应，或发送中断超过 3 分钟 | 标记为结果待确认。后台约每 30 秒检查一次，按发送时间和收件地址核对服务商记录，避免重复发送 |

可观测中心每 30 秒刷新投递统计，点击数字旁的状态进入发送记录。查看需要投递列表权限，重新发送还需要渠道编辑权限。仅普通邮件临时失败且结束重试后允许手动操作，验证码需在原验证页面重新获取。重复操作以失败次数和当前状态校验。结果待确认的记录保留供核查。

Hub 和 Node 分别设置独立的服务名称，使用同一 OTLP HTTP 接收端。以下为示例，按实际部署替换地址。

```yaml
observability:
  tracing:
    enabled: true
    serviceName: seven-hub
    otlpEndpoint: https://collector.example.org/v1/traces
    sampleRatio: 0.1
```

未配置接收端时仍可按请求编号关联日志。配置后根请求默认全量采样，sampleRatio 可设置为 0 至 1，子请求沿用上游决定。诊断时用 1 验证请求、下游服务和数据库调用。异步首次执行沿用来源链路，重试通过 Span Link 关联来源。导出健康信息中的 lastSuccess 和 lastFailure 使用 Unix 毫秒时间，未发生时省略。前端可在构建时配置 VITE_TRACE_VIEWER_URL，使用受信任的 HTTPS 地址前缀，末尾自动追加调用链编号。

新面板使用 http_server_request_duration_seconds 与 scheduler_job_duration_seconds，已有毫秒指标继续提供。未匹配路由的指标统一归入 unmatched。
