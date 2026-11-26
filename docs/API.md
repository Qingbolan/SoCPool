# HTTP 支持矩阵

完整机器可读契约见 `openapi.json`，源生成器为 `scripts/generate-openapi.py`。运行 `npm run types`（在 web 目录）更新 TypeScript 类型。

SDK 通过 `Authorization: Bearer <key>` 调用模型，无需统一访问密码。在 `soclaas` 模式下，`/v1/*` 接受已登记且授权有效的本人 SoCLaaS API Key。仅凭该 Key 无法访问 `/api/v1/*`。网关令牌仍按原有权限使用。

浏览器先读取 `GET /auth/options`。向 `POST /auth/login` 提交 JSON 时，必填字段为 `token` 和 `password`（统一访问密码）。`token` 可填本人原始网关 token。当 `soclaas_key` 为 `true` 时，也可填本人已登记且授权有效的 SoCLaaS API Key。凭据错误、授权失效或使用控制台签发的 API token 登录均返回 401。启用 OIDC 时，浏览器需继续访问响应中的 `redirect`，完成同一成员的身份验证。登录成功后使用 HttpOnly cookie，写操作还需将 `/api/v1/me` 返回的 `csrf` 放入 `X-CSRF-Token`。

| 端点 | 支持 |
|---|---|
| `POST /v1/chat/completions` | JSON、SSE、function tool 增量、末尾 usage；保留允许的扩展字段 |
| `POST /v1/responses` | 无状态 JSON/SSE、function tools、`store:false` |
| `POST /v1/embeddings` | 非流式 JSON |
| `GET /v1/models` | 当前租户的授权模型及端点能力 |
| `POST /api/v1/batches` | JSONL；必须提供幂等键；整批原子接纳 |
| `GET /api/v1/batches/{id}` | 逐状态计数及聚合生命周期 |
| `GET /api/v1/batches/{id}/results` | 终结后按输入序号读取；`limit` 1–1000；签名 `cursor` |
| `POST /api/v1/batches/{id}/cancel` | 阻止队列发起并尽力取消在途 |
| `GET /api/v1/requests` | tenant scope，时间/模型/方法/模式/状态过滤，签名翻页游标 |
| `GET /api/v1/requests/{id}` | 请求状态、质量标志和计时 |
| `GET /api/v1/requests/{id}/attempts` | 逐次尝试；普通成员看到匿名资源别名 |
| `POST /api/v1/requests/{id}/cancel` | 同步/批子项均可单独取消 |
| `POST/GET /api/v1/experiments` | 创建/列出实验 |
| `POST/GET /api/v1/experiments/{id}/runs` | 冻结/列出 run |
| `GET /api/v1/runs/{id}` | manifest 和客户端结果 |
| `POST /api/v1/runs/{id}/finish` | `wall_ms`、`samples`、`status`；幂等且冲突可见 |
| `GET /api/v1/runs/{id}/stats` | 计数、分位数、token 覆盖率、累计/并集时长 |
| `GET /api/v1/experiments/{id}/stats` | 实验聚合 |
| `GET /api/v1/models/stats` | 模型及其他维度过滤后的聚合 |
| `GET /api/v1/runs/{id}/timeline` | attempt 时间区间及 process epoch |
| `GET /api/v1/experiments/{id}/export` | JSONL/CSV；大 JSONL 返回 export_id |
| `GET /api/v1/exports/{id}`、`/content` | 状态、期限、校验摘要和冻结文件 |
| `GET /api/v1/usage`、`/pool/status`、`/dashboard` | 个人用量、共享池状态、控制台快照 |
| `GET /api/v1/events` | tenant-filtered SSE；Last-Event-ID，过期窗口重取快照 |
| `GET /api/v1/reports` | 本人的报告版本及邮件状态 |
| `POST /api/v1/reports/generate` | 管理员补算上周报告；重复生成去重 |
| `PATCH /api/v1/reports/subscription` | 本人订阅开关 |
| `GET/POST /api/v1/tokens` | 本人 token 列表/创建；明文只在创建时返回 |
| `DELETE /api/v1/tokens/{id}` | 撤销本人 token |
| `GET/POST /api/v1/grants` | 查询授权摘要/管理员登记授权 |
| `PATCH /api/v1/grants/{id}` | 管理员版本化更新；必须 `If-Match` |
| `POST /api/v1/grants/{id}/refresh` | 管理员刷新模型目录；通过同一额度账本计为 system attempt |
| `GET /api/v1/quota-domains`、`PATCH /api/v1/quota-domains/{id}` | 管理员查询/修改额度；If-Match；保留窗口消耗和在途占用 |
| `POST /api/v1/quota-domains/{id}/resume` | 核实限制原因后恢复域，有审计 |
| `POST /api/v1/attempts/{id}/reconcile` | 管理员凭 evidence 补记 usage / 释放未知远端并发；不改写逻辑终态 |
| `GET /api/v1/audit` | 管理员查看脱敏审计 |
| `/livez`、`/readyz`、`/metrics` | 进程、数据库/主身份就绪和受保护指标 |

## 查询与错误

时间参数 `from`、`to` 使用 RFC3339，区间为 `[from,to)`。普通列表默认过去一小时；run/experiment 查询默认覆盖该对象的完整历史。`latency` 支持 `upstream_latency_ms`、`queue_time_ms`、`first_output_ms`、`end_to_end_ms`。

错误格式：

```json
{"error":{"code":"queue_capacity","message":"Queue or storage capacity reached","request_id":"","retryable":false}}
```

跨租户对象统一 404；过大输入 413；队列/存储过载 429；未支持功能 400；版本/幂等冲突 409；结果过期 410；状态账本不可写 503；排队超时 504。返回失败并不授权客户端自动重放 unknown。

## 导出校验

JSONL 第一行为 manifest，其 `content_sha256` 覆盖**第一行换行符后的全部字节**，不覆盖 manifest 本身。后续行的 `record_type` 为 request、attempt 或 run。一个逻辑请求有多次尝试时，先按 request_id 聚合 attempts，再关联 requests，避免重复计算逻辑调用。

CSV 的三列为 `record_type,id,data_json`，保留嵌套字段和空值语义。响应头包含快照、as_of、policy hash 与内容摘要；JSONL manifest 额外包含每种记录的行数。

## 不支持的首版功能

Rerank、音频、托管工具、有状态 Responses、Parquet 和 GPU 内部计时不在首版支持范围。依赖 DAG 未提供时 critical path 为 null。不会把首文本块时间报告成精确 token 时间。

实验、run、批次和报告列表均支持 `limit`（默认 100，最多 1000）和 `next_cursor`；游标绑定租户、资源、父对象与创建时间边界，24 小时过期。`GET /api/v1/usage?scope=pool` 只允许管理员读取无逐请求身份的全池聚合。管理员周报标记 `scope=pool`，成员报告标记 `personal`。

### 推理错误

已经收到上游 HTTP 4xx 或 5xx 响应时，网关使用相同的 HTTP 状态。可公开的上游机器错误码放在 `error.code`，保留整数或字符串类型。此时 `error.gateway_code` 保存网关分类。缺少安全的机器码时 `error.code` 使用网关分类。响应可包含 `error.type`、`error.upstream_status` 和有效的 `Retry-After`。上游原始消息、提示词和凭据不转发。尝试账本记录 `upstream_status`、`upstream_code`、`upstream_type` 和 `retry_after`。若 SSE 已经发出 200，后续上游错误帧通过脱敏的 `event: error` 返回，无法改变已发送的 HTTP 状态。

所有符合条件的路由均已被冻结时，新的同步请求返回 429 和 `quota_frozen`。全部暂时冷却时返回 429 和 `quota_cooldown`，并给出最早可用的 `Retry-After`。这两种情况均不会生成虚假上游尝试。正常请求节拍和并发排队仍由调度器控制。上游建立连接或等待响应头超时返回 504 和 `upstream_timeout`，普通网络错误返回 502。请用 `X-Request-ID` 查询账本，避免重复发起结果未知的请求。
