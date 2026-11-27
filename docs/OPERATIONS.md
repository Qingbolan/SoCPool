# 部署与恢复

## 本机 SoCLaaS 密钥管理

`soclaas` 模式下，启动时读取本机密钥配置，按所有者匹配原始 Key。登录、会话验证和模型调用均检查本地授权状态。网关不会在每次登录时向上游验证 Key。上游撤销密钥时，请同步暂停对应资源。轮换时更新 `.local/soclaas/keys.env` 并重启网关，旧 Key 及其登录会话随即失效。

请求按调用者记账。网关按调度结果读取实际出借方或本人的上游凭据，客户端无需知道其他成员的密钥。

## 真实接入

1. 使用独立生产数据库、备份和 secret 注入。不要复制开发 `.env`。
2. 将 profile 改为 `production`，配置 HTTPS `public_url`、OIDC issuer/client ID 和 client secret 环境变量。设置全局 `SOCPOOL_ACCESS_PASSWORD`，并为每位成员在 `tenants[].token_env` 指向的环境变量中配置独立的原始网关 token。登录时先校验这两项，再核对 OIDC 已验证邮箱与该成员的登记邮箱。更换统一密码并重启网关后，所有旧控制台会话失效。
3. 配置部署允许的 upstream origin 和 `secret_env` 白名单。客户端不能指定上游 URL、认证头或代理。
4. 为每个 grant 登记项目、所有者、受益成员、授权依据、模型/端点、共享属性、到期日及所有适用 quota domain。个人模式使用本人独占资源。
5. 在 quota domain 中记录上游确认的 RPS、并发、窗口、token 上限和配置来源。相同项目多把 key 必须引用同一个项目域。
6. 只有提供方确认最长执行期限后才设置 `confirmed_upstream_max_execution`。此时从本地发起算起保留 `attempt_timeout + confirmed_upstream_max_execution`，Mock 默认合计 180 秒。未确认时设为 `0s`，本地超时或取消后按 `scheduler.unknown_hold` 暂留并发，默认 30 秒。重启恢复按原结束时间计算，无结束时间的中断请求从首次恢复终结时计算。释放仅归还本地并发，不撤销请求速率消耗，不证明远端已停止，也不重放请求。
7. 通过管理员 capability refresh，在同一调度/预算账本内执行模型发现；然后小流量验证 JSON、SSE、401/403、429 与撤销行为。
8. 分别保存 Mock 和真实接入的测量清单。真实配额和吞吐不能从 Mock 算例推断。

网关必须置于 TLS 反向代理之后；示例 Nginx 是仅绑定 loopback 的本地开发配置。生产 OIDC cookie 为 Secure/HttpOnly/SameSite，写接口检验 CSRF。反向代理须关闭 SSE 缓冲，read timeout 覆盖网关策略。

## 单活动调度器与升级

- 先停止接纳、隔离旧实例出口，再启动新实例。不要以 PostgreSQL advisory lock 代替网络隔离。
- 独立迁移进程持 advisory migration lock。迁移按编号执行；网关检查最终版本。
- 先部署增加字段/索引的迁移，再迁移数据和消费者；破坏性收缩须独立发布。
- 配置文件中的 grant/domain 用于初次登记；运行中授权状态以数据库为准，避免重启自动撤销管理员的暂停决定。
- RPS、并发和预算可通过带 If-Match 的 quota API 修改；既有消耗和在途占用保留。冻结 run 遇到相关版本变更将以 run_policy_changed 终结尚未发起的请求，需要新建 run。窗口长度不支持在线修改；调整前停止旧实例、备份并核对持久 reservations，新窗口必须包含未过期消耗。

## 备份与还原演练

```bash
pg_dump --format=custom --file=socpool-backup.dump "$DATABASE_URL"
# 向一个新的空数据库还原，禁止直接覆盖活动数据库：
pg_restore --no-owner --dbname="$SOCPOOL_RESTORE_DATABASE_URL" socpool-backup.dump
```

备份包含账本和加密正文；解密密钥单独保管。还原演练应检查 migration version、request/attempt 行数、幂等唯一键和随机抽样密文解密。备份保留期也须遵守正文/遥测保留策略。

## 故障处理

| 信号 | 处理 |
|---|---|
| `/readyz` 503，账本写入失败 | 暂停新发起，检查 DB/WAL/连接池/磁盘；修复后重启并让恢复器对账未完成意图 |
| 可识别 429 | 检查域、Retry-After 和授权窗口；系统只在原资源恢复后重试 |
| 未知 429 | 域保持暂停。核对项目额度后使用 domain resume；不得轮换 key 绕过同一限制 |
| `unknown` 请求 | 不自动重跑。用 provider receipt 核查；以 reconciliation 增加证据/用量，必要时由实验者用新 key 显式提交新逻辑调用 |
| 本地 inflight 归零，但域 inflight 非零 | 可能存在未知远端执行。等待已确认上界，或通过带 evidence 的 reconciliation 释放 |
| grant 401/403 | 资源暂停。核实凭据/授权后通过版本化 grant 更新恢复 |
| `delivery_unknown` 邮件 | 先按稳定 Message-ID 查询 relay 回执，再由维护者决定补发。不要直接把所有未知邮件重置为 pending |
| export 超过原始行数/文件额度 | 按固定 UTC 半开窗口切分导出，每份保留 manifest 和 checksum；聚合查询仍可覆盖整个时间段 |

## 保留与容量

- 默认结果终态后保留 7 天，批次另有 24 小时执行期限与绝对过期时间。
- 请求/尝试元数据默认 90 天；报告与审计默认 12 个月。
- 未核对的未知远端占用不会因为普通元数据清理被悄悄释放。
- 清理按有界批次执行。正文过期仍可查询保留期内的元数据，结果接口返回 410。
- 保留密钥版本 1 的解密密钥直到对应正文/备份全部过期；更换加密主密钥前先安排显式重加密迁移。
- `max_queued_*` 保守限制所有未终结逻辑调用，包含在途，避免重试回队导致容量超界。
- 报表使用独立连接池；长导出不得借用所有执行连接。每批最多 10,000 行、32 MiB，单行/响应/SSE 帧另有上限。

## 测量

`make bench` 会生成四个持续积压队列，以网关实际 `start_at` 落入半开窗口的次数测量。Mock 在独立真值 JSONL 文件记录 received、headers、frame、closed；可用 `scripts/reconcile-benchmark.py` 核对外部接收间隔。

实验期间不要更改 Mock fixture、quota、CPU 配额或客户端消费策略。正式测量独立于编译和其他负载；如果发生并行负载，保留该轮并注明，不事后修改验收阈值。


### 监控口径

`/metrics` 仅管理员可读。request/attempt/429/缺测数量是当前保留窗口中的 gauge，清理后允许下降；不是永不回退的累计 counter。数据库写耗时 summary 观测 INSERT/UPDATE/DELETE/COPY 与 COMMIT，含数据库往返；不把它当成完整业务事务时延。进程重启后该 summary 和连接池计数重新开始。指标不含 request、run、tenant、prompt 或凭据标签。

### 本地故障与计时验证

`python3 scripts/crash-smoke.py` 使用本机 `/tmp` PostgreSQL socket，创建独立数据库和随机端口，实际 SIGKILL 在途网关后重启。只删除自己创建的临时数据库。

`python3 scripts/timing-calibration.py` 暂时切换本地 Mock 到 200 ms，先跑 100 次直连，再跑 20 次网关观测；结束恢复原夹具。不要与正式长测一起运行。

Mock 的 `enforce_limits` 是接收端严格限速故障夹具开关。默认无失败性能夹具关闭它，但仍鉴权并写真实接收日志；开启时，共同项目 16/s 和每资源 4/s 会独立拒绝过早到达。网关的契约边界是实际 RoundTrip 发起时间，接收间距另报网络抖动，不以一方时间冒充另一方。
