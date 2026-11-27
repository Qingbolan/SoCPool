# 验收记录

日期：2026-12-08（Asia/Singapore）。此文件记录实际执行证据，不把代码存在等同于部署或真实服务已验收。

## 环境

- 本机 macOS 26.5.1 / arm64，Go 1.26.11，PostgreSQL 17.7（Homebrew），Python 3.14.6。
- PostgreSQL 执行池最多 16 个连接，报表池最多 3 个连接；64 个执行槽；独立 HTTP Mock 默认响应头延迟 100 ms。
- 开发数据位于独立 `socpool_final` 数据库；集成测试使用临时 `socpool_test_*`，实际崩溃测试使用 `socpool_crash_*`。不访问真实提供方。
- 当前仓库初始无 commit，基准清单如实记录 Git revision 不可用，以二进制 SHA-256 和配置哈希标识构建。

## 已执行的功能检查

| 检查 | 证据与范围 |
|---|---|
| Go race + PostgreSQL 集成 | `artifacts/final-race-integration.txt`；独立测试数据库，CAS、并发幂等、批次原子性、租户隔离、冻结策略、配额修改、分页、报告去重 |
| 真实 HTTP 冒烟 | `artifacts/http-smoke.txt`；Chat JSON/SSE、Responses、Embeddings、两行批次、幂等、统计、导出 checksum、跨租户 404 |
| 官方 Python SDK | `artifacts/sdk-smoke.json`；openai 3.66.0，Chat/Responses 普通及流式、Embeddings、Models，客户端重试为零 |
| 实际 SIGKILL | `artifacts/crash-recovery.json`；确认 network start 后杀掉专用网关，再启动。5 条接纳请求，1 条 unknown、4 条 succeeded，总尝试数仍为 5 |
| 浏览器 | `artifacts/browser-test.txt`；2 个 Playwright 场景：普通成员桌面/390px 手机布局、请求详情、实验指标与筛选导出；管理员资源/配额编辑入口、新 token 创建使用及撤销后 401；截图 `artifacts/console-desktop.png`、`artifacts/console-mobile.png` |
| 10,000 条边界 | `artifacts/resource-boundary.txt`；事务 COPY 写入 10,000 条请求/密文正文，计数一致；第 10,001 条因租户容量被拒绝；没有部分发布 |
| 备份还原 | `artifacts/backup-restore.json`；pg_dump/pg_restore 到独立数据库，33,510 条请求及容量/存储计数一致，恢复后通过网关成功读取加密批次结果 |
| 统计黄金夹具 | SQL 与内存聚合一致：四条 5 秒并行调用，累计 20 秒、并集 5 秒；缺测不会填零，开始周与接纳周分开归属 |
| 静态与依赖检查 | `artifacts/go-vet.txt`、`artifacts/govulncheck.json`、`artifacts/npm-audit.json`；Go 漏洞扫描没有 finding，npm audit 为零 |
| Compose 配置 | `docker compose --profile dev config --quiet` 返回 0；容器实际启动未验证，见后文 |

10,000 条接纳的 race 测试：事务写入约 5.54 秒；goroutine 5→5，执行连接 2，遗留事务 0。累计分配约 108 MB、测后 heap 46.5 MB、Go runtime Sys 62.0 MB；这些不是进程峰值 RSS，也不是执行完一万条的端到端性能。

## 计时校准

先声明：200 ms 注入延迟，网关观测允许绝对误差 20 ms，用于容纳本机调度、HTTP 与计时开销。先测 100 次直连，再测 20 次网关；结束恢复 100 ms 性能夹具。原始样本和主机负载在 `artifacts/timing-calibration.json`。

网关绝对误差 p50 **2.745 ms**、p95 **3.142 ms**、最大 **3.170 ms**，通过预先阈值。该指标不是 GPU 内部时间，也不是精确 TTFT。

## 五轮 HTTP 性能

五轮全部通过，共 **22,973 次**测量窗口内发起，Mock 独立接收总数逐轮完全一致。

| 轮次 | 发起数 A/B/C/D | 总速率 /s | 利用率 | 最小发起间距 ms | Mock 最小接收间距 ms |
|---|---|---:|---:|---:|---:|
| 1 | 1148 / 1148 / 1148 / 1149 | 15.309486 | 95.684% | 63.221 | 62.523 |
| 2 | 1151 / 1151 / 1152 / 1151 | 15.349485 | 95.934% | 63.225 | 61.399 |
| 3 | 1149 / 1150 / 1149 / 1149 | 15.323078 | 95.769% | 63.260 | 60.758 |
| 4 | 1147 / 1147 / 1147 / 1146 | 15.289490 | 95.559% | 63.246 | 62.184 |
| 5 | 1147 / 1148 / 1148 / 1148 | 15.302820 | 95.643% | 63.268 | 61.499 |

五轮平均总速率 **15.314872/s**；按轮均值做 10,000 次 bootstrap（seed 42）的 95% 区间为 **[15.298821, 15.333641]/s**。每轮四租户发起数最大差均为 1，每租户速率均在 3.8–4.2/s 内。这是本机 Mock 的五轮观测，不代表真实服务能力。

构建 SHA-256：`40da5d24f2e47b62a74c935cdc3b66da265bb18e1902e80851f86cbcb9fb6db7`。长测结束已重新核对二进制和冻结源码哈希，完全一致。原始窗口、主机负载、版本、run IDs、配额条件见 `artifacts/benchmark-final.json`；各资源接收端间距见 `artifacts/mock-reconciliation.json`。

最小 Mock 接收间距在部分轮次小于 62.5 ms，而网关最小发起间距全部大于 63.2 ms；这是两套独立观测，接收端结果如实保留，不能声称上游接收端严格无抖动。

条件：4 个持续积压租户、4 个同质资源、共同项目 16/s、每资源 4/s、64 槽；每轮暖机 30 秒、测量 300 秒。以单调时钟测窗口长度，以同机 UTC 半开区间筛选实际 start_at。目标总速率至少 15.2/s，各租户 4/s ±5%。

`enforce_limits=false` 对应文档中的无失败吞吐夹具；Mock 仍验证资源凭据并记录接收时间。严格接收限速属于单独故障夹具。网络接收间距可能小于网关发起间距，两者都保留，不用一方替代另一方。

长测每 30 秒采样 RSS：网关观测范围 **64.2–75.5 MiB**，Mock **17.1–17.7 MiB**；这是采样最大值，不是连续监测的严格峰值。证据为 `artifacts/benchmark-resource-samples.jsonl`。

长测后队列和本地在途均为 0，64 个执行槽全部可用，无遗留数据库事务。取消后保留的 7 个不确定远端占用，在配置的 180 秒保守窗口到期后全部归零；证据为 `artifacts/post-benchmark-health.json`。

## 失败记录

- 初期校准暴露了开始交接门被其他请求的完成事件提前打开；已改为 request ID 所有权，并有回归测试。旧数据保留在 `benchmark-calibration.json`。
- 早期五轮中有一轮与工具链构建并行，约 14.53/s，未达标；保留 `benchmark-full.json`，不当作通过证据。
- 严格接收限速与吞吐夹具混用的一轮：15.116/s、3 次 429；网关最小发起间隔 63.281 ms，Mock 最小接收间隔 60.867 ms。已保留 `benchmark-receipt-limit-failure.json`，后续按规范分离无失败吞吐与限额注入，不放宽 95% 判据。
- 中途两轮已通过，但第三轮接纳与完成提交出现数据库死锁：完成事务先占容量行再等接纳锁，COPY 事务反向等待。证据保留在 `benchmark-lock-order-failure.json` 和 `deadlock-evidence.txt`。已统一所有容量事务的锁顺序；确定性并发回归测试证明等待接纳锁时不会先占容量行。修复后重新执行整套五轮。

## 尚未验证的外部条件

- 本机 Docker daemon 的查询超时；只验证 Compose 配置和本地 Go/PostgreSQL 全链路，没有声称镜像 build/up 已通过。
- Mock 基准测试之外，本机 SoCLaaS 池已验证 A、B、C 的原始 Key 加统一密码登录、账本读取和模型列表访问。SemPrune JOLT 仅临时覆盖 `BASE_URL`，对话和向量请求均返回 HTTP 200，均归属 A。此项只验证接入功能，未测量真实服务吞吐或验证生产 OIDC、TLS 和 SMTP relay。
- 崩溃覆盖包括发送后实际 SIGKILL，以及数据库层 lease、终态 CAS 和 SMTP 不确定状态；尚未枚举每条 SQL 前后的全部断电组合。
- 原始导出有 100,000 请求和文件字节上限；大实验按固定时间窗口拆分。聚合统计没有这个原始行数上限。
