# 架构与状态所有权

```mermaid
flowchart LR
  SDK[SDK / Console] --> HTTP[HTTP boundary]
  HTTP --> Admission[Admission validation]
  Admission --> PG[(PostgreSQL ledger)]
  PG --> Dispatcher[Single-writer Dispatcher]
  Dispatcher --> Queue[Tenant / subqueue round robin]
  Dispatcher --> Quota[Atomic quota ledger]
  Dispatcher --> Workers[Bounded workers]
  Workers --> Upstream[Shared HTTP Transport]
  Workers --> Dispatcher
  Dispatcher --> PG
  PG --> Reports[Snapshot queries / report outbox]
```

## 包的职责

| 包 | 拥有的内容 |
|---|---|
| `internal/domain` | 值类型、合法请求状态转移、授权资格与领域错误；只依赖标准库 |
| `internal/scheduling` | 租户环、子队列 FIFO、成功交接后推进游标 |
| `internal/quota` | 多域预留、节拍、窗口、token 预算、冷却与未知远端并发 |
| `internal/app` | 接纳校验、Dispatcher 生命周期、worker 交接与重试政策；通过窄接口访问数据库/上游 |
| `internal/postgres` | 事务、CAS、迁移、恢复、密文存储、只读聚合和 outbox 持久操作 |
| `internal/upstream` | 唯一上游适配器、HTTP trace、SSE 帧/工具参数校验、读写流控；一次调用不会切换资源 |
| `internal/reporting` | 可独立测试的计量词典、分位数、区间并集和聚合结果构造 |
| `internal/mail` | SMTP 交付边界与无正文的报告渲染 |
| `internal/secure` | 租户绑定 AES-GCM、HMAC 摘要、签名游标/会话 |
| `internal/httpapi` | 鉴权、tenant scope、协议响应、控制台/API 边界 |
| `cmd/gateway` | 组合根和服务生命周期 |
| `web/src` | overview、requests、experiments、reports 视图；类型由 OpenAPI 生成 |

## 请求生命周期

```mermaid
stateDiagram-v2
  [*] --> queued
  queued --> leased
  leased --> sending
  sending --> succeeded
  sending --> failed
  sending --> partial
  sending --> unknown
  sending --> retry_wait: proven safe / retry budget
  retry_wait --> queued
  queued --> cancelled
  queued --> expired
  retry_wait --> cancelled
  retry_wait --> expired
  leased --> queued: fenced recovery before sending
  leased --> interrupted: lost synchronous input
  queued --> interrupted: lost synchronous input
```

终态不可改写。人工 reconciliation 只能增加有依据的 usage 和释放未知并发；不会把 unknown 隐式改成 queued 或重新发送。

## 发起交接

1. 从当前租户的可行队首选择资源。`Peek` 不消费轮次。
2. 所有适用域一起暂占；没有部分扣减。
3. 在一个事务内 CAS 请求、提高 epoch、保存 sending intent、attempt 和域 reservations。
4. 交给已可执行的固定 worker。交接门绑定 request ID，其他 worker 的完成事件不能打开它。
5. worker 在进入网络调用前确认开始；Dispatcher 按这个开始时刻推进域节拍和租户轮次。
6. 发送意图已经持久化。开始时间遥测随后落盘；写入失败则停止新派发，并保守保留可能已发出的意图。
7. outcome、结果密文、usage event 和请求终态在一个事务提交。重复完成/CAS 失败不能重复释放或记账。

队列补扫在调度循环外读取数据库。扫描期间已完成或取消的 ID 会被记入本轮 tombstone，旧读视图不能把它们重新放回队列。

## 持久约束

- 请求幂等键：`(tenant_id, endpoint, idem_digest)` 部分唯一索引。
- 尝试序号：`(request_id, ordinal)` 唯一。
- 用量事件：`(attempt_id, domain_id, event_kind)` 唯一。
- 批次项目：`(batch_id, custom_id)` 唯一；请求和 run 均使用 tenant 复合外键。
- 周报：项目、收件人、周界和版本唯一。
- 队列/存储计数由数据库触发器随业务事务维护，避免按全表反复计数，也不会因通知丢失漂移。
- 大批次通过 PostgreSQL COPY 发布三类记录；仍然是一个事务，失败不会产生半批。
- 所有会改变容量或密文存储计数的事务，先通过 `beginCapacityTransaction` 获得同一事务级接纳锁，再接触请求、容量和存储行。接纳、完成、恢复、清理、导出遵守同一锁顺序，避免 COPY 接纳与完成提交互相等待。
- Schema 版本为 4；版本迁移由独立启动步骤完成，服务就绪检查核对版本。

## 计量

`upstream_latency_ms` 只在成功尝试上填写。`upstream_total_ms` 包括已知失败与重试区间；不完整区间保留缺失数。`first_output_ms` 是语义增量时刻，`output_kind` 区分文本、工具参数和 reasoning；`ttft_ms` 不会由 chunk 时间猜测。

SQL 聚合和内存黄金夹具共用 `reporting.Measurements` 的分母与输出构造。大规模周报由 PostgreSQL 计算分位数和区间并集，不把一周的全部 JSON 账本载入网关内存。

入站接纳时间、上游尝试时间和逻辑完成时间有各自的周界口径。报告把跨周的开始和完成分开统计。控制台概览使用同一只读 MVCC 快照内的 SQL 聚合和最近 8 条请求；分钟曲线按实际 start_at/end_at 分桶，不把跨分钟完成算入开始分钟。

## 资源边界

全部输入、事件、响应、队列、执行槽和存储容量在 YAML 中设置。同步正文只存在有界内存中。批次正文只在执行当前项时解密；报告和导出使用独立的小连接池。

原始账本快照有 100,000 个逻辑请求的单次读取上限；超过时按 UTC 时间区间切分导出。JSONL 大于 1,000 请求时生成异步冻结结果，受配置存储额度和生成期限限制。聚合查询不受这个原始行数上限影响。
