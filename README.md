# SoCPool

一个共享推理网关：先公平选择租户，再选择获准的上游资源；每次发起都写入可复算的尝试账本。

Go 网关 + PostgreSQL + React/TypeScript 控制台。默认只连接本地 Mock，不包含真实 SoCLaaS 凭据，不把多把个人密钥假定为独立额度。

## 启动

需要 Docker Compose。开发镜像、Go 工具链和前端依赖均有固定版本。

```bash
make up-mock
make smoke
```

- 控制台：<http://localhost:8080>
- 本地邮件：<http://localhost:8025>
- 控制台登录需要本人的原始 token 和统一访问密码 `SOCPOOL_ACCESS_PASSWORD`。首次运行会在 `.env` 中生成，文件权限为 `0600`。Mock 环境中 `SOCPOOL_TOKEN_A` 是管理员，B/C/D 是普通成员。已有环境运行 `python3 scripts/setup-env.py` 补齐缺失的密码，再重启网关。
- PostgreSQL 开发端口：`127.0.0.1:54329`。数据保存在 Compose volume，`make down` 不删除数据。

`make up-mock` 会先运行独立的迁移容器，再启动网关。网关自身只检查迁移版本，不在运行时擅自变更 schema。

### 宝塔部署

[线上控制台](https://socpool.silan.tech/) 和模型接口 `https://socpool.silan.tech/v1` 使用同一站点。上线和回滚步骤见 [宝塔部署说明](deploy/baota/README.md)。线上与本机的账本和限流状态独立，同一组密钥应统一使用一个网关。

### 本机 SoCLaaS 池

真实池只监听 <http://127.0.0.1:8081>，使用独立数据库 `socpool_soclaas`。8080 仍是 Mock。成员授权生效后，控制台可用本人的 SoCLaaS API Key 和统一密码登录。SDK 可直接使用同一把 Key 调用 `/v1`，无需密码。原有 SoCPool 登录和 API 令牌仍可使用。

A、B、C 的上游凭据依次由 `.local/soclaas/keys.env` 中的 `SOCLAAS_KEY_1`、`SOCLAAS_KEY_2`、`SOCLAAS_KEY_3` 提供。该文件只允许本机所有者读取，禁止提交。替换密钥后重启服务。浏览器注册只提交 `soclaas/a`、`soclaas/b`、`soclaas/c` 引用。服务端固定 [SoCLaaS API](https://soclaas.comp.nus.edu.sg/guides/api.html) 的 HTTPS 地址，网关自动拼接 `/v1/...`。

每个账号滚动一秒最多发起 4 次，同时最多 4 个在途请求。每个账号在滚动 60 秒内最多发起 200 次，全池按每秒 10 次平滑发起，并发上限仍为 12。分钟保护值根据运行记录设定，上游实际可用额度可能更低。轮到某成员时先用本人可用资源。本人额度已满或资源不可用时，才从授权范围内选择剩余资源，避开有本人任务正在等待的账号。同等可用的借出账号以相同份额轮转。窗口恢复后立即优先本人。

首次部署需要已经完成 `make env`、前端构建和密钥配置。在项目根目录执行下列命令。已注册的池重启只需最后一行。

```bash
createdb -h /tmp socpool_soclaas
go build -trimpath -o bin/socpool-local ./cmd/gateway
scripts/soclaas-local.sh -migrate
scripts/soclaas-local.sh
```

三人确认互借授权后，可在另一终端用 Chromium 从控制台注册 30 天的本地授权。脚本跳过已有资源，不自动续期。到期前可在 Resources 中复核授权并修改有效期。

```bash
set -a
source .env
set +a
node web/scripts/register-soclaas.mjs
```

### SemPrune 接入

如果 `OPENAI_API_KEY` 已是本人登记在池中的 SoCLaaS API Key，只需修改 SemPrune 的 `.env` 中的 `BASE_URL`，然后重启任务。

```dotenv
BASE_URL="http://127.0.0.1:8081/v1"
```

保留现有的 `OPENAI_API_KEY`、`MODEL`、`MAX_CONCURRENCY` 和 `EMBEDDING_MODEL`。已验证 JOLT 使用 `qwen3.6:35b` 和 `qwen3-embedding`。控制台的 **Overview** 显示自用、借入和借出次数。在 **Requests** 中点击请求编号，展开 **Attempt ledger** 查看每次上游调用。直连上游或命中 SemPrune 本地缓存的请求不会进入网关账本。

### 本地 Go / PostgreSQL 开发

需要 Go 1.26.11、Node 22 和 PostgreSQL 17；`go.mod` 指定工具链，旧版 Go 可自动下载。

```bash
make env
# 在 .env 中配置已有 PostgreSQL 数据库的 DATABASE_URL。
# 示例：postgres:///socpool_dev?host=/tmp
make build
set -a; source .env; set +a
bin/gateway -config configs/mock.yaml -migrate
bin/mock -listen 127.0.0.1:8091 -truth .local/mock-truth.jsonl
# 在另一终端加载相同 .env：
bin/gateway -config configs/mock.yaml
```

前端开发：`cd web && npm run dev`，API 自动代理到本地 8080。生产构建将静态资源嵌入网关二进制，避免 UI/API 版本错配。

## 使用

OpenAI SDK 的基址指向网关 `/v1`；关闭 SDK 重试，避免未知发送被客户端自动重放。

```python
import os
from openai import OpenAI

client = OpenAI(
    base_url="http://localhost:8080/v1",
    api_key=os.environ["SOCPOOL_TOKEN_A"],
    max_retries=0,
)
response = client.chat.completions.with_raw_response.create(
    model="mock-chat",
    messages=[{"role": "user", "content": "2+2?"}],
)
print(response.parse().choices[0].message.content)
print(response.headers["x-request-id"])
```

支持 Chat JSON/SSE、无状态 Responses JSON/SSE、Embeddings 和模型目录。Responses 使用 `store:false`；有状态续聊、后台执行、音频和托管工具在接纳前被拒绝。

### 可恢复批次

```jsonl
{"custom_id":"q001","endpoint":"/v1/chat/completions","body":{"model":"mock-chat","messages":[{"role":"user","content":"2+2?"}]}}
{"custom_id":"q002","endpoint":"/v1/embeddings","body":{"model":"mock-embedding","input":"shared inference"}}
```

向 `POST /api/v1/batches` 上传 JSONL，提供 `Idempotency-Key`。整批验证和数据库事务提交后才返回 202；可以关闭上传客户端。正文及结果以租户绑定的 AES-GCM 密文保存。批次结果按输入序号分页，游标不可跨租户/批次使用，过期正文返回 410。

同 key 同内容返回原批次；同 key 不同内容返回 409。同步调用不保存响应正文，因此幂等重复返回 409 和原请求查询位置。

### 实验

1. 在控制台创建 experiment 与 run。
2. 冻结程序 commit、数据集和模板哈希、模型、seed、方法配额及测量窗口。
3. 调用时传 `X-Experiment-ID`、`X-Run-ID`、`X-Task-ID`、`X-Method-ID`。
4. 用 `POST /api/v1/runs/{id}/finish` 提交客户端单调时钟测得的 `wall_ms`、`samples` 和终态。
5. 在控制台比较两个 run，或导出 JSONL/CSV 独立复算。

`throughput` 可借用空闲容量，已确认安全的失败最多重试一次；`benchmark` 使用 manifest 中各方法固定的速率/并发且只尝试一次；`isolation` 只路由到本人独占资源。批次和方法标签不会增加租户轮次。

## 保证与边界

- 公平计量单位是**尝试发起次数**，不是 token、完成次数或延迟。
- 一名租户只有一个活跃位置，模型子队列轮转；空队列不积攒信用。
- 项目、资源和 benchmark 域一起预留；平滑节拍无积攒的空闲 tick。可配置窗口计数、并发和硬 token 预算。
- 真实硬 token 预算缺乏经验证的分词/输出上界时会被拒绝。Mock 的合成上界不能当作真实模型计费证明。
- `sending` 表示可能已经发送。崩溃恢复将其终结为 `unknown`，不会自动重放。旧 lease epoch 无法写回结果。
- 取消本地请求不证明远端已经停止。未知远端在途保留到经确认的执行上界；未配置该上界时，等待有审计的人工核对。
- 单个活动调度器。数据库 advisory lock 防止同时启动；生产切换仍须先隔离旧进程的网络出口，数据库锁不等于网络 fencing。
- 已知 token 总量附覆盖率，缺测值为 `null`。首语义增量不是精确 TTFT。累计 API 时长与区间并集分别报告。
- SMTP 接受后、数据库确认前崩溃会留下 `delivery_unknown`；不会声称外部 exactly-once。

## 验证入口

```bash
make test          # 前端类型/构建 + Go race 测试
make integration   # 真实 PostgreSQL；临时创建并删除隔离测试数据库
make smoke         # JSON、SSE、Responses、Embeddings、批次、统计和导出对账
make bench         # 5 轮，每轮暖机 30 秒 + 测量 300 秒
```

SDK 验证：在独立 venv 安装 `tests/sdk-requirements.txt`，加载 `.env` 后运行 `python scripts/sdk-smoke.py`。实际进程崩溃和计时校准入口见运行手册。

浏览器测试：加载 `.env` 后运行 `cd web && npx playwright install chromium && npx playwright test`。截图和测量证据位于 `artifacts/`，不进入 Git。

`make integration` 需要 `DATABASE_URL` 指向允许创建测试数据库的本地/专用 PostgreSQL。测试只删除其自行创建的 `socpool_test_*` 数据库。

快速校准可用 `python3 scripts/bench.py --warmup 3 --duration 30 --rounds 1`。这不替代完整验收。长测应与构建、其他压测分开，保留失败轮次及主机条件。

## 文档

- [原始实现规范](docs/SoCPool-Implementation.md)
- [OpenAPI](docs/openapi.json) 与 [接口支持矩阵](docs/API.md)
- [架构与不变量](docs/ARCHITECTURE.md)
- [运行、恢复和真实接入](docs/OPERATIONS.md)
- [验收记录](docs/VALIDATION.md)
- [控制台视觉系统与参考](docs/DESIGN.md)

真实服务的额度、授权范围、TLS/OIDC/SMTP 和 secret references 由部署者提供。Mock 测量不代表 SoCLaaS 的性能或可共享配额。
