# SoCPool 共享推理网关
## 工程实现与实验测量规范

**设计评审稿 v1.0　·　2026 年 12 月 8 日　·　面向实现者、实验作者与服务维护者**

四位同学各有一个实验。周一上午只有 A 在跑一万个样本，下午 B、C、D 同时开始。如果上游给研究组的共享额度是每秒 16 次，上午 A 应能使用空余发起机会，下午四条持续积压的队列应各得到约每秒 4 次。B 的第一条请求不应排在 A 的第一万个样本之后。若四人合计只有每秒 4 次，系统应在同样条件下各分约每秒 1 次。

研究者还需要解释一次实验为什么变快。算法可能少调用了模型，也可能只是碰巧遇到空队列。SoCPool 为每次逻辑调用保存上游尝试明细，为每轮实验保存调度配置，允许研究者从原始记录独立复算结果。

| 实现决策 | 第一版的承诺 |
|---|---|
| 服务边界 | 一个 Go 网关、一个活动调度器、PostgreSQL 持久状态、React/TypeScript 控制台；Compose 部署 |
| 调度单位 | 一次上游尝试占一次发起机会。先选有资格的使用者，再选可承担该尝试的授权资源 |
| 科研数据 | 每个已接纳的逻辑调用都可追踪；失败、取消、结果未知、缺失计时均可计数 |
| 交付边界 | 本文规定实现与验收；16 req/s 是条件算例。尚无真实服务性能数据 |

### 阅读路径

**实现网关**　从 §1 的契约进入 §3–§9，完成一次请求的接纳、调度、执行、恢复与存储。  
**接入实验**　按 §10–§13 配置请求标识、计时、导出和对照组。  
**负责产品或运行**　从 §14–§17 的界面、周报、部署和验收开始。附录给出验证夹具及一手资料。

<!-- page -->

## 1　服务契约与证据边界

| 事项 | 已知事实或设计输入 | 工程处理 |
|---|---|---|
| 真实接口 | SoCLaaS 提供模型目录、Chat、Responses、Embeddings 等。模型能力随 key 而异；Responses 只支持上游声明的子集。[1–2] | 管理端按凭据刷新能力快照。网关发布各端点的实际支持矩阵 |
| 限流 | 官方 OpenAPI 对 429 的描述包含速率、配额、消费上限及并发。[2] | 保存上游状态与允许公开的原因字段。仅在已知约束域内做退避 |
| 共享资格 | 官网称密钥为个人 API key。所核对的公开资料未确认个人额度可跨人合并，也未给出四个独立 4 req/s 的保证。[1–2] | 默认运行 Mock。真实环境使用管理员给出的项目额度，或有明确共享范围的授权资源；个人模式供本人使用 |
| 4 req/s | 来自团队使用经验，窗口、突发容量、模型和配额主体有待核实 | 配额配置记录来源、生效时间、重置窗口与范围。真实值由上游确认 |
| 可用性 | 学生可以同时在网关外使用自己的凭据 | 基础份额以网关可支配容量为条件。向用户显示近期有效吞吐、约束原因及时间 |

**开通记录。** 由维护者登记项目、受益成员、资源所有者、授权编号、适用模型、共享/专属属性、独立或共同限额域、RPM/RPS/TPM、并发、预算周期、到期日和撤销联系人。未知字段显式标记。真实共享路由只使用范围和相关预算均已确定的资源；同一项目签发多把密钥仍可共用一个限额域。项目单凭据即可实现多用户公平。

**首版范围。** 支持 Chat 的 JSON 与 SSE、无状态 Responses 子集、Embeddings、模型目录、同步请求、可恢复异步批次、租户统计、仪表板与周报。输出含工具增量的流按事件类型记录。Rerank、音频、托管工具和有状态续聊留作能力扩展；收到未支持特性时在排队前返回具名错误。通用 Batch 是本地协议，见 §10。

**目标用户行为。** 研究者用网关令牌替换 SDK 凭据；大任务提交后可关闭客户端；同学可以查看自己的请求、实验、所贡献资源的总量；项目管理员可以暂停资源并查明积压原因。同步连接断开即取消，批作业生命周期独立于上传连接。

<!-- page -->

## 2　相关工作如何改变实现选择

| 正文证据 | 可用于 SoCPool 的结论 | 适用边界 |
|---|---|---|
| Shreedhar & Varghese，DRR，第 III–IV 节，Fig. 4、Lemma 2。每轮补充 quantum，未花完的差额结转，空队列复位；公平界针对持续积压的流和已知包长。[3] | 单位成本设为一次发起，量子为 1，等权 DRR 简化为活跃队列轮转。可以对连续发起序列编写确定性测试 | 上游不可抢占，完成时间可相差数十倍。该证明不产生 Token 公平或请求延迟上界 |
| Sheng 等，VTC，第 3–4 节、Algorithm 2。输入与输出按服务成本计量，解码中更新计数器，空闲客户端重入时抬升计数，避免积攒信用。[4] | 按用户分别报告输入、输出 Token；空闲租户不囤积调度轮次。用等请求数、不同输出长度的反例测试指标含义 | 外部网关无法控制连续批处理或逐 Token 调度。流事件还可能合并 Token，不继承其服务差上界 |
| Zhong 等，DistServe，第 6 节、Table 1、Fig. 7。实验区分首 Token 与后续生成目标，按工作负载指定 SLO，使用合成到达时刻。[5] | 同一模型也要区分短答、长输出、长提示词；同时报告负载、成功率、时延达标量 | 论文控制 GPU 放置、prefill 和 decode；本文只能观测网关边界。论文的 SLO 与加速数字不能移植 |
| LiteLLM Router 的部署组、路由策略及会话亲和性文档。[6] | 作为现有网关对照。用相同资源与负载测简单路由，评价新增租户调度和逐尝试账本的效果 | 部署分流解决资源选择。租户基础份额、计时边界及审计完整性要依本系统契约分别验收 |

**选择依据。** 如果瓶颈是每分钟 Token，两个请求不再等价。将 TPM 作为独立准入约束可防止超额，但不会自动使 Token 消耗相等。若将来合同改成按 Token 保障，必须重新定义成本、预留、超估退款与误差界，另设实验；此版本的对外保证始终使用“尝试发起次数”。

**工程对照。** 用直连 Mock 分离协议转发成本，用全局 FIFO 暴露大批量插队等待，用同资源轮询且无租户队列的网关分离资源均衡与租户公平；固定所有对照的上游限制与并发。这样可检验每个对象是否承担了必要职责。

<!-- page -->

## 3　公平目标与可行条件

把使用者记为 i，授权资源记为 j，合法路由由 E(i,j,模型,端点,策略版本) 给出。xᵢⱼ 为每秒分给该组合的尝试数，需求 dᵢ 为当前到达及积压所能使用的速率。不可路由的组合取零，各用户分配之和不超过其需求。对每个限额域 g，所有经过 g 的发起数共同受其上限约束。一条请求可能同时占用资源、项目及模型三个域。

**等权共享模型。** 在模型相同、成员对资源均可访问、并发与 TPM 足够、上线容量恒为 C 时，目标为 xᵢ = min(dᵢ, λ)，选择 λ 使总分配等于 min(C, Σdᵢ)。这是持续需求下的长期速率。四人各 4 的基础份额是容量充足时的公平份额；借用通过略过空队列自然实现，不积累归还债务。

| 稳态需求 A / B / C / D（次/秒） | 可用总额 | 理想发起速率 | 判定条件 |
|---|---:|---|---|
| 20 / 0 / 0 / 0 | 16 | 16 / 0 / 0 / 0 | A 有积压，均可借用 |
| 20 / 20 / 0 / 0 | 16 | 8 / 8 / 0 / 0 | 两队始终可调度 |
| 20 / 20 / 20 / 20 | 16 | 4 / 4 / 4 / 4 | 四队持续积压 |
| 20 / 2 / 1 / 3 | 16 | 10 / 2 / 1 / 3 | 低需求按时到达 |
| 20 / 20 / 20 / 20 | 4 | 1 / 1 / 1 / 1 | 共同项目上限为 4 |

**异构边界。** A 只能使用 R1，B 可用 R1 和 R2，则先在可用候选中保留稀缺资源给 A，B 优先使用尚可用的 R2。首版按最少其他可用替代的队列数评价资源稀缺度，确定性平局按资源游标。该启发式不宣称任意资格图上的全局最优。实验模式采用同能力资源组或固定映射，让理论验收有确定条件。各组共用租户游标及上层限额域，避免拆分模型或批次取得额外轮次。

**非抢占边界。** A 已占满所有在途槽时，B 要等至少一个槽释放。基础份额从下一次可调度机会生效。在需要硬隔离的实验中为各租户预留独占在途槽，关闭借用；即使如此上游超时仍可影响完成量。按 Little 定律估算，稳定发起 16/s 且平均在途 30 s 时，平均约需 480 个槽。这个值用于容量推演，部署参数以授权并发、内存和压测为准。

<!-- page -->

## 4　调度循环与资源账本

**入口。** 每个租户只有一个活跃位置，租户内部按 (模型能力组、模式) 建就绪 FIFO。两级轮询先选租户，再选该租户可服务的子队列，批次、交互调用和重试共享这一位置。空队列移出环；重新到达加在环尾。重试按可重试时刻入队尾。每一轮至多扫描一次租户与候选资源；首版接受线性扫描，小规模部署需记录扫描次数与调度 CPU。

1. 到达、槽释放、额度就绪、取消或冷却结束唤醒单写者循环。先剔除过期及已撤销项，选轮到的首个可行租户。等待定时器期间不占 worker。
2. 筛选受益主体、用途、能力、预算、健康与模型版本相符的资源。在异构情况下先保护稀缺资源；同质且额度相同的候选按循环游标挑选；不同额度的同质候选按已发起数除以配置份额选最小值。恢复的资源从当前组归一化服务量起步，不追补离线期间次数。
3. 检查全局、模型、项目、资源及 benchmark 自身的速率、并发和预算。默认平滑间隔为 1/r、突发为 1；如合同规定滑动窗口，同时验证窗口内计数。原子预留所有域及一个执行槽，任一失败则不部分扣减。各资源可错开相位以减少微突发。
4. 对选中请求写入 dispatch intent、资源、代次和预算保留并提交；执行器确认开始，按实际发起时刻推进节拍，不积攒晚醒的空余 tick。无可用槽时不预发下一批许可证。租户与资源游标在成功交接后移动；数据库冲突时释放未发出的预留并重新选择。
5. 完成后按 attempt 一次性释放在途槽，核对 usage，写入结果或形成下一次合规重试。上游已消耗的发起机会不退。进入冷却后的新调度立即重新计算；已开始的请求按既定策略结束。

**发起时刻的所有权。** 由单个 dispatcher 串行进行“持久意图 → 交给已就绪 worker → 开始确认”，允许多个 worker 并行读响应。worker 紧邻进入 RoundTrip 前读取单调时钟并确认；调度器在收到确认后才允许同域下一张许可。限额账本按此边界验收；上游接收间距会受网络与连接池影响。用 Mock 的接收时间作为第二套外部验证。

**TPM 和预算。** 按上游合同窗口预留输入上界加输出上限及适用的其他计费项目。模型和分词器须匹配；缺少可靠上界或输出上限时，拒绝需硬预算保障的请求。缺失结算时保留保守预留直到窗口重置/人工核对；只有提供方规则允许才下调已占用量。日/月消费上限耗尽时暂停对应域，恢复时间未知则等待管理员。健康探测、模型发现等上游流量也占适用预算，单列 system 用量。

<!-- page -->

## 5　Go 对象模型与依赖方向

Go 使用带方法的结构体封装状态，在使用方定义窄接口。HTTP handler、数据库和 SMTP 是边界；公平策略可在无网络、无数据库的虚拟时钟下测试。一个对象只对自己能维持的不变量负责。

| 对象 / 包 | 拥有的状态与职责 | 绝不能绕开的约束 |
|---|---|---|
| Request / domain | 租户、逻辑请求、期限、状态版本；Start、Cancel、Finish 检查合法转移 | 终态不可改写；结果未知需显式新提交或有审计的对账事件 |
| Grant / quota | 凭据引用、受益范围、关联限额域、到期和配置版本 | 同一凭据轮换后仍属于原限额域 |
| FairQueue / scheduling | 活跃租户环、子队列、候选读视图，单写者维护 | 客户端、批次和实验标识均不能增大租户权重 |
| Dispatcher / dispatch | 当前许可、域节拍、尝试交接；组装 policy、repository、executor | 一次尝试获得全部适用许可；冻结的域不派发 |
| Executor / upstream | 共享 Transport、每次尝试的 context、响应解析、读写截止时间 | 每个 Body 关闭；单次调用不自行切换资源 |
| AttemptRecorder / telemetry | 进程和尝试范围内的事件、单调时钟、最终快照 | 未观测值用 NULL；关键状态持久化失败可见 |
| BatchService / batch | 批次接纳、子项取消、聚合终态、结果读取 | 只在提交事务成功后返回 202 |
| UsageQuery / reporting | 只读聚合、导出快照和报告版本，生成可复核数值 | tenant scope 由鉴权上下文提供 |
| ReportDelivery / mail | 周报唯一键、发送状态、SMTP 回执 | 报告仅投递给获准收件人；按报告版本去重 |

**依赖规则。** cmd/gateway 是组合根，读取强类型配置后组装对象；internal/domain 使用标准库值类型，internal/app 持有端口；internal/postgres、internal/upstream、internal/mail 实现边界。测试直接构造 FairQueue 和 FakeClock。web/src 按 overview、requests、experiments、reports 划分视图，共用 OpenAPI 生成的数据类型。

~~~go
// 接口草图。事务边界由方法签名表达；具体模型由 domain 定义。
type DispatchStore interface {
    Claim(ctx context.Context, plan Plan, expectedVersion int64) (Lease, error)
    CommitOutcome(ctx context.Context, lease Lease, outcome Outcome) error
}
type Upstream interface {
    Execute(ctx context.Context, call AuthorizedCall, sink ResponseSink) Outcome
}
type Clock interface { Now() time.Time }
~~~

**生命周期。** Main 创建一套连接池与 Transport。所有执行器由服务根 context 派生，再组合请求期限与单请求取消。调度器拥有可变队列与额度状态，worker 通过有界 channel 回传开始和结束。HTTP handler 只等待该请求的通知；后台 reporter 使用独立受限数据库连接，导出不会占光执行器连接。

<!-- page -->

## 6　接纳、转发与背压

**接纳顺序。** TLS → 网关令牌 → 租户与权限 → 方法/路径及大小 → JSON 结构与能力 → 幂等检查 → 队列容量 → 持久化请求元数据 → 调度。个人 token 与个人账户绑定，实验与 run 标签只做归属。限制 body、SSE 事件、等待连接数、租户队列、全局队列及磁盘水位，全部在配置中显式定义。解码时保留上游允许的扩展字段；协议版本、功能不匹配给出字段级错误。

| 路径 | 正文生命周期 | 断开、超时与流控 |
|---|---|---|
| 同步 JSON | 入队正文有界驻内存，元数据落盘。非流式响应有上限，验证结束后转发 | 客户端断开撤销排队或取消在途；重启无法恢复内存输入，终结为 interrupted 或 unknown |
| 同步 SSE | 增量读取、解析完整 SSE 帧、逐事件透传。独立有界缓冲并记录上下游阻塞 | 支持跨 chunk、CRLF、多行 data、注释、空 role、工具增量和末尾 usage。超限或持续慢读则取消并记录 partial |
| 异步批次 | 非流式 JSONL 逐行验证，加密持久化输入，结果按子项存储 | 提交成功后由服务接管。worker 按需读单项，客户端重连按游标读取结果 |

**连接管理。** 复用 Transport，限制 MaxConnsPerHost、空闲连接及等待；设置连接、TLS、首响应头、每次 I/O 空闲及总期限。流式按请求刷新写截止时间；反向代理关闭 SSE 缓冲，并使空闲期限覆盖网关策略。进程级常驻 worker 数量按在途上限配置；HTTP/2 连接数不等于可用流并发。监测连接等待、活动流、内存高水位及队列年龄。[7]

**流的完成语义。** Chat 使用能力配置中约定的结束标志；Responses 用相应终态事件。提前 EOF、部分工具参数、错误事件和取消单列。仅收到 HTTP 200 不足以记成功。下游响应头提交后无法修改状态码；关闭流并在详情记录失效阶段，只有协议支持时才发对应流内错误事件。上游成功但最后一次下游写失败时分别记录 upstream_outcome 和 delivery_outcome。

**转发边界。** 由服务构造目标 URL，固定 TLS host 和路径，禁用自动重定向；丢弃客户端的上游 Authorization、代理头、hop-by-hop 头和内部标签。只注入当前授权资源的凭据。传入本地 Idempotency-Key 只供本地去重；Go Transport 对带特定幂等头的请求存在条件重试行为，所以适配器应以断链夹具验证每个试图发出的 POST 对应一个有效尝试记录。[7]

**容量算例。** 设单个流保留 64 KiB 中转缓冲，480 个槽仅这一项就需 30 MiB。HTTP/TLS、JSON、请求正文、连接和 goroutine 栈另算。对排队仅保留有限同步正文；大实验走批处理。达到同步容量上限返回可识别错误和已有请求的查询方式，客户端不得无界重试。

<!-- page -->

## 7　失败、重试和崩溃恢复

| 观察结果 | 行为 | 留下的证据 |
|---|---|---|
| 参数无效、能力不符或 403 | 结束当前请求；确认有权限问题时冻结相应映射 | 拒绝阶段、规则版本、脱敏原因 |
| 401 / 凭据撤销 | 停用该凭据，阻止新派发并通知资源管理者 | 凭据版本、受影响域、处理时间 |
| 已识别的可恢复限速 | 冷却声明的限制域。允许重试的模式在原受限域恢复后重新竞争 | 429、域、Retry-After、实际等待 |
| 消费上限或原因不明的 429 | 已知硬上限等重置；未知范围暂停相关项目路由待核实 | 未知原因单列；同一失败不触发跨凭据重发 |
| DNS/握手失败且能证明未发送 | 在剩余期限、重试预算内重新入队 | 失败 attempt 与新 attempt 分行 |
| 5xx、超时、写出后断链 | 默认停止。能证明上游未执行或有经验证的幂等语义才允许自动重放 | 保留失败或 unknown；部分流已下发即终止 |
| 客户端取消、deadline 到达 | 解除排队或 cancel context；关闭连接并释放本地资源 | 区分本地取消、远端确认和潜在未结算成本 |

Retry-After 同时支持秒数及 HTTP 日期。无明确值时用有上界的指数退避加 full jitter；显式 Retry-After 是最早重试时刻，超出请求期限直接结束。默认 benchmark 只允许一次尝试；吞吐模式示例总计最多 2 次，并设置项目级重试限额，避免故障放大。客户端 SDK 显式配置重试为零；控制不了客户端时，通过幂等键识别重复并记录可观测边界。[8]

**持久状态转移。** queued → leased → sending → succeeded / failed / partial / unknown；可证明安全的失败经 retry_wait → queued。queued 和 retry_wait 可取消或过期；同步孤儿标 interrupted。leased 表示尚未授予执行权，sending 表示持久化发送意图后可能已经发送。所有转移带租户、期望状态和递增 version，检查影响行数。终态记录和结果引用在同一事务生效。取消与完成竞争由数据库提交顺序决定，cancel_requested 与最终结果独立。

**恢复规则。** 重启后只恢复还有正文的异步 queued、retry_wait，以及通过 fencing 回收、确认未到 sending 的 leased。上游已处理、本地未写结果是不可消除的窗口。过期 sending 进入 unknown，除非有提供方回查或经验证的幂等结果；不能默认为“未发出”。同步调用在发送前中断记 interrupted，越过发送意图后证据不足记 unknown。批次可带未知子项结束，用户按 custom_id 识别后决定是否以新键重跑。

**限额在重启后继续。** 启动先读取未到期预算、冷却、最近发起、未结束的执行意图和策略版本。用保守时刻重建窗口；遇到时钟异常按完整窗口等待。未知在途占用保留到管理员确认、提供方回查或经确认的上游最长执行期限，耗时未知不能直接清空。禁止双主发送；首版采取单实例和先停止/隔离旧实例再启动的运维约束。数据库租约防旧 worker 写回，本身不具备阻断旧进程向远端发包的能力。

<!-- page -->

## 8　PostgreSQL 数据模型与一致性

所有业务时间存 timestamptz，duration 用非负 bigint 微秒，API 转毫秒小数；真实未知允许 NULL。外部 ID 用 UUID，租户内别名另加唯一约束。核心关系如下，列出影响正确性的键，常规 created_at 等列省略。

| 表 | 关键字段、约束及关联 |
|---|---|
| tenants、members、tokens | 成员角色与报告收件策略；网关 token 只存可验证摘要、前缀、到期日、撤销日 |
| grants、grant_members、quota_domains、grant_domains | 授权属性、secret_ref、capability_snapshot、policy_version；多对多映射同一上级域。策略修改有独立审计记录 |
| experiments、runs | (tenant_id,id) 唯一；run 复合外键引用同租户 experiment；manifest、配置哈希、客户端起止及持续时间 |
| batches、batch_items | 批次归属、状态；UNIQUE(batch_id,custom_id)；每个子项唯一引用一个 request，允许按输入序号重组 |
| requests | tenant_id、run_id、batch_id、endpoint、model、kind、state、version、ready_at、deadline、payload_ref、result_ref、idem_digest、body_digest、outcomes |
| attempts | UNIQUE(request_id,ordinal)；grant_id、owner_snapshot、domain_snapshot、policy_version、lease_epoch、intent_at、start/end、duration、status、usage、measurement_quality |
| reservations、usage_events | 每条 attempt 对各适用域唯一预留；按 (attempt_id,domain_id,event_kind) 幂等结算。分域预算与供需双方的统计分别归集 |
| payloads、results | 密文、密钥版本、租户、字节数、到期日。MVP 使用限额的 PostgreSQL bytea；超大对象存储另行迁移 |
| reports、mail_outbox | 周界、收件人、报告版本、汇总快照；(project,recipient,week_start,version) 唯一；外发状态和回执独立 |
| audit_events、config_revisions | actor、租户范围、变更前后摘要与授权引用。调度与实验可由不可变版本追溯 |

**事务与索引。** 请求接纳使用 (tenant_id,endpoint,idem_digest) 非空部分唯一索引；同 key 同内容返回已有资源，同 key 异内容返回 409。接纳、租户及全局队列计数在同一事务，以固定顺序锁定计数行。生成摘要使用租户作用域 HMAC 和稳定的请求语义编码，排除临时传输头，包含影响实验归属、模式及输出的字段。同步推理默认不保存结果正文；已有请求的重复提交返回 409 与查询链接，避免客户端把元数据误当作模型回答。批次重放同内容返回原 batch_id。

**热点路径。** 建立部分索引 (tenant_id,capability_group,ready_at,created_at,id) WHERE state='queued'，(state,lease_until) 用于恢复，(tenant_id,run_id,created_at,id) 用于导出，(grant_id,start_at) 用于周报。元数据只加载各租户有限的队首，空环通知后回查数据库；周期补扫避免丢通知。用真实基数的 EXPLAIN ANALYZE 检查分页与排序。监控表和报表索引只按实际查询添加。

**存储规模。** 16/s 连续运行一周约 968 万次尝试。若每次请求及尝试元数据合计 1 KiB，约 9.2 GiB/周，未计索引、WAL、备份、重试及批次正文。初版先保留全局唯一账本，按策略归档旧行；若迁移到时间分区，需要单独维护跨分区幂等/唯一键。聚合读可用衍生表，审计以 attempts 与原始事件为准。

<!-- page -->

## 9　持久队列、批次与事务样例

**提交。** 客户端上传 application/x-ndjson，每行包含 custom_id、endpoint、body；批次头指定实验、run 和幂等键。输入规模默认示例为每批 10,000 行 / 32 MiB，两者先到为限。流式解码写入 staging；行过大、ID 重复、特性不兼容或校验失败时返回行号，删除 staging。只有整批校验、归属检查与队列配额通过后，单次事务发布 batch 与子项。取消上传和临时文件回收有时限，重试提交不会产生半批。

**领取。** 租户和能力组由公平调度器先选好，数据库完成特定队首的 CAS。下列 SQL 为每个异步子项的事务骨架；参数来自服务器对象。领取后再检查有效授权及取消，commit 发送意图后才执行网络 I/O。

~~~sql
UPDATE requests
   SET state = 'leased', version = version + 1,
       lease_epoch = lease_epoch + 1, lease_until = $4
 WHERE id = $1 AND tenant_id = $2 AND state = 'queued'
   AND version = $3 AND ready_at <= clock_timestamp()
   AND deadline > clock_timestamp()
 RETURNING id, version, lease_epoch;
~~~

若零行受影响，重读队首；取消或已过期者交给状态机收尾。下一短事务按固定域 ID 顺序确认额度，插入 attempt 和 reservations，并以同一 lease_epoch 转 sending。worker 只在事务提交成功后发出。提交结果模糊时先回查，禁止据客户端超时另造一个 attempt。数据库不在网络 I/O 期间持锁。SKIP LOCKED 可用于批量领取邮件及清理任务；对全表直接抢最老推理请求会破坏租户次序。[9]

**完成。** 同一事务写最终 attempt、usage、结果、request 并推进 batch 计数。使用状态条件和唯一事件键防止重复计数。总子项 = 成功 + 确定失败 + 取消/过期 + partial/unknown + 未终结。最后一项归零时置 completed、completed_with_errors 或 cancelled；报告每种子状态原始个数。

**结果。** GET results 默认按输入序号分页，包含 custom_id、request_id、状态、错误或输出；游标包含 snapshot 和最后序号。运行中允许轮询增量完成流，使用单独的完成事件序列号。取消先阻止新的领取，向在途传播请求；公开 cancelling 直到所有子项有结论。异步 Batch 首版接受非流式调用，防止磁盘中间流过量。返回 410 表示结果正文已过期，遥测仍按独立保留期可查。

**示例输入与输出（各一行）。**

~~~json
{"custom_id":"q028","endpoint":"/v1/chat/completions","body":{"model":"mock-chat","messages":[{"role":"user","content":"2+2?"}]}}
~~~

~~~json
{"custom_id":"q028","request_id":"r28","state":"succeeded","output":{"choices":[{"message":{"role":"assistant","content":"4"}}]}}
~~~

<!-- page -->

## 10　HTTP 契约与接入方式

推理沿用 /v1；管理、科研和异步作业统一在 /api/v1。OpenAPI 将这两类路径分组；SDK 基址指向网关 /v1。认证统一 Authorization: Bearer，角色决定访问范围。以下 ID 为缩写示例。

| 方法及路径 | 输入、输出和主要状态 |
|---|---|
| GET /v1/models | 当前租户可路由模型目录及实际能力；区分有权限与临时冷却 |
| POST /v1/chat/completions、/v1/embeddings、/v1/responses | 成功返回对应模型协议；流式内容类型 text/event-stream。Responses MVP 仅无状态输入，store 强制 false，不接 previous_response_id、后台和托管工具 |
| POST /api/v1/batches | JSONL，必需 Idempotency-Key；202 + id、status_url。GET /batches/{id} 查状态；GET /batches/{id}/results 读结果；POST /batches/{id}/cancel 可重复调用 |
| POST /api/v1/experiments；GET /api/v1/experiments | 创建、分页查询有访问权的实验；POST /api/v1/experiments/{id}/runs 创建并冻结 manifest |
| POST /api/v1/runs/{id}/finish | 幂等提交客户端单调时钟测得的 wall_ms、完成状态和样本数；未提交则 wall_ms 为 null |
| GET /api/v1/requests/{id}、/{id}/attempts | 状态、计时、字段质量标志、顺序尝试与错误；运行中只有已观测字段 |
| GET /api/v1/experiments/{id}/stats、/api/v1/runs/{id}/stats、/api/v1/models/stats | 给出样本窗口、分母、单位、分位数、缺失数；按模型、方法、模式、结局筛选 |
| GET /api/v1/runs/{id}/timeline、/api/v1/experiments/{id}/export | 区间、可选父子依赖；CSV/JSONL 首发，Parquet 为扩展。冻结 snapshot 和记录版本 |
| GET /api/v1/usage、/api/v1/pool/status、/api/v1/events、/api/v1/reports | 个人或项目聚合、资源状态、控制台 SSE、已生成周报；报告按本人/角色取数 |
| POST /api/v1/grants；PATCH /api/v1/grants/{id} | 管理员创建和更新授权引用、范围和限额；If-Match 防互相覆盖。撤销与轮换保留历史版本；响应不含密钥 |

**实验调用。** X-Experiment-ID、X-Run-ID、X-Task-ID、X-Method-ID 接受有界字符集；检查 run 和 experiment 的归属与关联，标签不下发上游。客户端用 X-Request-ID 响应头回查。超限 413，能力不符 400，租户队列满 429，服务过载/不可用 503，排队超时 504，跨租户对象查询统一 404。错误体含 error.code、message、request_id、retryable；能确定时间才提供 Retry-After。

~~~python
from openai import OpenAI
client = OpenAI(base_url="http://localhost:8080/v1",
                api_key=gateway_token, max_retries=0)
raw = client.chat.completions.with_raw_response.create(
    model="mock-chat", messages=[{"role": "user", "content": "2+2?"}],
    extra_headers={"X-Experiment-ID": exp, "X-Run-ID": run,
                   "X-Task-ID": "q028", "X-Method-ID": "baseline"})
request_id = raw.headers["x-request-id"]
~~~

**列表协议。** 默认 100 行，最多 1,000；opaque cursor 绑定租户、筛选和排序。统计默认半开 UTC 区间 [from,to)，响应返回实际边界、as_of 和 schema_version。拒绝跨租户游标及混用快照。批次表中简写的子路径均以 /api/v1 为前缀。

<!-- page -->

## 11　实验计时字典

计时主体分为实验客户端、网关、上游三处。网关将进程内单调时间差落盘，同时保留 UTC 时间点、process_epoch 和测量质量。Go 的单调分量不会随序列化保留；跨进程事件用带质量标志的墙钟近似。发生时钟跳变且误差不可界定时，派生量置 NULL。明确区分 egress 完成和客户端消费完毕。[7]

| 字段（API 单位 ms） | 起止点与适用范围 |
|---|---|
| queue_time_ms | 每段 ready 入队至取得执行机会的等待之和，含重新排队。retry_wait 未就绪的区间只入退避项 |
| upstream_latency_ms | 成功 attempt 从即将调用 RoundTrip 到读完整响应并验证结束的时长；失败没有成功时长。包括网络、上游排队与受背压影响的读取 |
| upstream_total_ms | 所有有完整起止记录的 attempt 时长之和，含 429、超时等；存在未知区间时另返 observed_sum 与 missing_count，完整口径为 NULL |
| ttfb_ms | attempt 起点至 GotFirstResponseByte（首个响应头字节）；记录 1xx 情况。HTTP body 第一字节另记，不当作输出 |
| first_output_ms | 起点至读到首个符合预注册定义的非空语义增量。分别标 text、tool_arguments、reasoning；文本比较只选 text。普通 JSON 和 Embeddings 置 NULL |
| ttft_ms、tokens_per_second | 精确 Token 边界或上游明确给出的口径才填 ttft；首文本增量只填 first_output_ms。usage 可用时可另报 output_tokens / attempt_wall_s 的平均输出速率，并标明分母 |
| retry_wait_ms | 失败进入退避到重新就绪之和；定时器迟醒后可区分策略延迟与调度等待 |
| end_to_end_ms | 网关 handler 接收至响应最后写入返回或失败；批子项另记 job_latency_ms（接纳到子项终态） |
| gateway_exclusive_ms | 完整、互斥阶段划分后的其余网关驻留时间，包含鉴权、持久化及尾部写入等。不能解释为 CPU 时间 |
| client_wall_ms | 实验客户端记录整个 run 起止的单调差，覆盖本地计算、依赖等待及末尾消费 |

**避免重复累加。** 对单个串行尝试链，可将生命周期按优先级分区：attempt 活动区间先占用，其余再按退避、就绪等待、网关其余时间归类。这样端到端 = upstream_total + retry_wait + queue_time + gateway_exclusive。流式读取与下游写入会重叠，另存 downstream_blocked_ms、buffer_high_watermark，只作诊断。同一请求若跨进程、样本不全或仍未终结，不返回精确分解。first_output 是 attempt 的内部里程碑，不能再加一次。

**防止慢客户端污染比较。** 记录慢写标志、上游读取暂停时间和响应模式。正式流式基准用持续消费的同一客户端，固定缓冲及 flush 规则。服务端若公开推理耗时，原样保留 provider_timing 和来源；GPU 计算与上游内部排队仅在具备对应观测时报告。零毫秒与未观测是不同取值。

<!-- page -->

## 12　查询、聚合与复算

以下是 GET /api/v1/requests/r28 的验收夹具。第一次尝试收到 429，300 ms 结束；退避 700 ms 后，第二次尝试在 8,900 ms 内成功。排队总计 2,500 ms，网关其余驻留 50 ms，合计 12,450 ms。attempts 子资源要能逐行重建这些数字。

~~~json
{
  "schema_version": 1, "request_id": "r28", "run_id": "run7",
  "status": "succeeded", "upstream_outcome": "success",
  "delivery_outcome": "complete", "attempt_count": 2,
  "timing": {"queue_time_ms": 2500, "retry_wait_ms": 700,
    "upstream_latency_ms": 8900, "upstream_total_ms": 9200,
    "gateway_exclusive_ms": 50, "end_to_end_ms": 12450,
    "first_output_ms": 1500, "ttft_ms": null},
  "usage": {"input_tokens": 2048, "output_tokens": 512,
    "scope": "successful_attempt", "source": "provider"},
  "measurement_quality": "complete", "ttft_missing_reason": "chunk_only"
}
~~~

| 实验级输出 | 可复算定义 |
|---|---|
| logical_calls / attempt_count | 前者计接纳的逻辑请求，含失败和取消；后者按确实开始的网关尝试计。只有发送意图、无开始证据的项另计 uncertain_starts |
| Cumulative API time | Σ 已知 attempt 时长，同时给出缺失数和完整率。实验默认包括失败及重试，可显式切换成功子集 |
| API active time | 对同一 run 所有 attempt 区间按起点排序，合并相交区间后求长度。端点缺失或时钟不可比时仅给带标签的可观测子集 |
| Effective parallelism | 对同一完整样本集用累计时长 / 区间并集；分母为零返回 NULL。四个同时开始的 5 s 调用应得 20 s、5 s、4 |
| Experiment wall-clock | 采用客户端提交的持续时间。网关首末请求跨度另列 gateway_span_ms；本地准备和收尾可能使两者差距很大 |
| Critical path | 可选上传任务与依赖 DAG、节点持续时间、重叠语义。校验无环后求最长有向加权路径；仅有 API 日志时返回 NULL |
| 成功率 / 分位数 | 完成率的分母为接纳的逻辑请求，分状态列出未终结项；特定时延的 p50/p95/p99 指定字段、结局和可观测样本数。固定使用 percentile_cont |
| Token / goodput | 分输入、输出、缓存及来源，未知不补零；goodput = 满足预注册 SLO 且成功的逻辑请求数 / 测量秒数。另报成功但无法判定 SLO 的数目 |

**从导出复算。** 导出 manifest.json 语义等价元数据（JSONL 首行为 manifest，CSV 配独立元数据响应），及 requests、attempts、runs 三种 record_type。以 (tenant_id,request_id) 关联，先对 attempts 聚合再 join，避免一次重试把逻辑调用重复计入。API 给出 filter、schema_version、policy_hash、as_of、每类行数和内容 SHA-256。客户端可核对摘要及样本数。Token 统计同时返回已知用量总和、覆盖率；无精确值时支持明确标记 estimated 的独立列。

**运行中查询。** 读事务采用一致快照。可恢复分页导出在后台生成不可变快照文件并按租户限额保存，返回 export_id、状态和时限；同一 export_id 所有页来自该快照。遥测补录创建新快照，保留旧报告的计算依据。

<!-- page -->

## 13　可复现的实验协议

**先写清要估计什么。** 对 Precedent 与 baseline，可以把同一 task 作为配对单位，以“达到同一正确性标准的任务完成时间”为主要结果，同时给出全部任务的通过率、失败数、超时数、总调用和 Token。若一种方法会拒答，须同时报覆盖率及正确覆盖的任务数。提前约定超时及拒答处理，不能通过丢弃困难样本获得更快的均值。

| 模式 | 冻结项 | 使用场景 |
|---|---|---|
| throughput | 总额度、租户轮转、可借用域、重试预算 | 离线生产，尽快清空积压 |
| benchmark | 固定每种方法的速率与并发、同模型/版本、同适配器、同超时与重试、网关缓存关闭 | 方法比较；保留相同合法资源集合并记录实际资源。外部负载仍可能变化 |
| isolation | 专属资源或独占配额、保留并发、禁止借用 | 需要消除本地邻居干扰。真实上游基础设施是否独占另记 |

**Manifest。** 固化程序 commit、数据集/任务集哈希、模型请求与返回 ID、可知的模型 revision、prompt 模板哈希、解码参数、seed 是否被上游支持、输入输出长度、客户端/网关版本、重试策略、并发、资源域与策略快照、缓存控制及上游缓存可见性。上游只有动态别名时标记 revision_unknown，按时间块交错运行，不声称精确复现模型权重。配置变化或研究者主动修改规则必须创建新 run。

**负载与比较。** 用同一输入和随机顺序，在多个时间块内做 A/B、B/A 交叉；别让 A 独占上午、B 独占晚间。预先定下重复次数、暖机时长、稳态窗口、超时和质量阈值。固定并发的闭环适合测“完成这个真实工作负载需多久”；固定到达计划的开环适合观察饱和及队列增长。开环记录 scheduled_at、submitted_at、accepted_at，单独报告生成器迟发和拒绝，防止因等待响应而自动降低施压。[5,10]

**统计。** 输出每个 task×run 的原始值；在预注册聚合层计算配对差或配对比，并按 task 或独立时间块聚类 bootstrap 95% 区间（示例 10,000 次重采样，固定 seed）。同一任务内的多次调用不作为独立实验重复。比值分母为零标缺失。只在共同成功集报告条件时延时，同时给出该集合占比和全样本成功率。尾延迟附有效样本量；样本稀少时保留原值并标记区间不稳定。

**预注册的解释。** 单人 16/s 对单人 4/s 测量资源配置的收益。声称“算法加速”应保持两边相同额度、并发、模型与任务判定。缓存预热效应、上游内部排队、模型动态路由和网络波动列为残余混杂因素。隔离这些因素需要上游观测或实验控制，网关导出只证明其可见的时间线。

<!-- page -->

## 14　控制台与交互设计

控制台服务三个问题：现在为何在排队，谁使用或贡献了多少额度，一轮实验的耗时能否复算。首页默认过去一小时，显示更新时间、时区与状态；任何图上选择时间区间，都同步到明细查询与导出。

| 页面 | 主信息与操作 | 数据来源与权限 |
|---|---|---|
| 资源池总览 | 已配置上限与实际发起速率双线；就绪数、最老等待、在途/上限、429 分类；资源按可用、冷却、暂停显示原因 | pool/status、usage、events。成员看到池级聚合和匿名资源；管理员可进入授权详情 |
| 我的用量 | 并列显示本人消费、贡献、借入与借出，按模型、状态和日切换；对已知 Token、尝试、成功分别计量 | usage。普通成员看自己的实验，无法从贡献详情读取他人正文或任务标签 |
| 请求详情 | 上方展示逻辑结局及 request_id；中间逐行列出 attempt、匿名资源、状态与时长；时间线区分排队、退避、调用与写回 | requests、attempts。可复制 ID 与筛选后的详情链接；缺失值显示“未观测”及原因 |
| 实验比较 | 两个 run 并排，先显示任务集、模型、并发、缓存和版本差异，再给覆盖率、wall-clock、调用量、p95 和累计时长 | runs/stats、timeline、export。采样分母、单位和方法置于表头或图注 |
| 报告与管理 | 周报预览、状态和历史，管理员登记授权、修改限额、暂停与轮换，变更前展示影响范围 | reports、grants、审计。危险修改要求明确目标与当前版本 |

**视觉约束。** 桌面使用窄导航、内容单列和 12 栅格。数值等宽对齐，表格按小数和单位对齐；请求数用整数，时长自动选择 ms/s，同一对比表固定单位。图形采用深蓝表示发起、青色表示完成、琥珀表示等待。错误同时有文本和形状。主趋势保留零基线或标识裁切；p95 不跨窗口取平均。小屏优先显示队列原因和单次追踪，长表可横滚。键盘可访问筛选、取消与导出；颜色不能单独承载状态。

**前端协议。** 首屏并行读取具有相同 as_of 的快照，服务端返回 snapshot_version。事件 SSE 使用单调 seq、租户过滤和 Last-Event-ID；重连窗口内按序增量，过期或断档则重取快照。刷新合并至每秒一次，图表看分钟桶，单次请求读明细。空样本、加载、鉴权过期、数据延迟、连接中断、全部不可路由都要有独立状态。显示“数据截至”以避免旧缓存表现为仍健康。

**界面验收任务。** 让一位成员从“今天延迟升高”定位到某个 run 的排队 p95，打开一条失败尝试并导出相同筛选的样本。随后切换到贡献页，应能解释“我的额度承担 500 次、本人实验发起 220 次”为什么可以并存。用受限账号验证每个跳转目标的服务端权限。

<!-- page -->

## 15　周报、权限与数据保留

**四个量用同一粒度核算。** 每次确认发起记一笔，记录消费租户、授权资源、资源所有者快照和归属类型。同一成员自己的资源为 self；使用另一成员明确共享资源为 borrowed，对方对应 lent；项目统一配额单列 project。个人 consumption = self + borrowed + project_used；个人 contribution = self + lent（按成员来源统计）。系统目录发现与健康检查另列，不混入研究者调用。全池成员借入合计应等于成员借出合计。失败的尝试仍占发起机会，成功逻辑调用另计。

**周界。** 例行报告周一 09:00 Asia/Singapore 触发，汇总本地上周一 00:00 至本周一 00:00 的半开区间，数据库转换为 UTC。尝试按 start_at 归属；逻辑提交量按 accepted_at，完成量按 finished_at，均在列名标清。周末开始、下周结束的尝试允许出现在不同事件计数周。生成时冻结 as_of，尚未结算的用量列 pending；迟到结算触发带版本号的更正报告。

**邮件内容。** 标题含周界和项目；正文展示本人逻辑调用、发起次数、贡献、借入/借出、已知 Token 与覆盖率、成功率的分母、延迟 p50/p95、失败类型以及本人控制台链接。管理员版按池聚合，发送给明确配置的收件人。邮件无 prompt、completion、密钥和跨租户细节。开发环境 SMTP 使用 Mailpit 或等价本地接收器。

**可靠投递。** 事务内生成报告及 outbox 行，后台定期补扫错过的周界。按唯一键领取、生成稳定 Message-ID、指数退避，超限进入待处理队列。SMTP 接受后、数据库确认前崩溃存在重复投递窗口；记录 delivery_unknown，先核查 relay 回执再决定补发，不承诺外部 exactly-once。退订或成员离组后发信前重验收件资格。

| 数据 | 首版建议默认值，可按项目调整 | 访问与删除 |
|---|---|---|
| 同步正文 / 上游凭据 | 正文只在内存；凭据由部署方 secret store 提供 | 仅指定执行器可解引用，UI 只见别名；轮换保持 domain ID |
| 异步正文与结果 | 终态后 7 天，另设绝对 TTL 与总字节上限 | 仅提交租户可读；加密密钥与数据库分离，逾期清理并保留钝化引用 |
| 请求与尝试元数据 | 90 天；正式 run 允许在删除前导出冻结快照 | 细粒度 ID 不进指标 label；审计访问、验证备份过期策略 |
| 周报告与审计 | 建议 12 个月，仅存聚合、策略与脱敏记录 | 成员仅本人，管理员按项目；删除策略也涵盖导出与备份 |

**身份。** 服务 token 用高熵随机值与服务侧摘要，明文只在发放时显示一次。浏览器走受控登录/OIDC（部署方提供）及 HttpOnly、Secure、SameSite cookie；修改接口检验 CSRF。查询层强制 tenant_id，复合外键拒绝错误归属。密钥禁止写入 URL、日志、导出、错误及 trace；管理接口引用固定的 secret 路径白名单。授权撤销阻止新的发起，已发送者记录撤销时点并尽力取消。

<!-- page -->

## 16　部署、容量与运行手册

**拓扑。** Compose 配置 gateway、postgres、反向代理；React 静态资源嵌入 Go 二进制以保持 API/UI 同版本。Mock 与本地邮件接收器只在 dev profile 启动。生产由部署者提供 TLS、secret store 与获准 SMTP。数据库、调试端口和指标仅向运维网络开放。迁移由单独进程持锁执行，服务初始化检查 schema 兼容性与配置哈希。

~~~yaml
profile: mock
timezone: Asia/Singapore
scheduler:
  active_instances: 1
  max_inflight: 64
  max_sync_waiters: 256
  max_queued_global: 50000
  max_queued_per_tenant: 12000
  queue_timeout_sync: 30s
  attempt_timeout: 90s
quota_domains:
  - {id: mock-project, starts_per_second: 16, burst: 1}
  - {id: mock-resource-a, starts_per_second: 4, burst: 1}
reports:
  schedule_local: "Monday 09:00"
  smtp_secret_ref: dev/mail
~~~

该片段为 Mock 配置节选。四资源夹具补齐 B、C、D 同型域，各资源同时绑定自身域与项目域。示例 64 个槽配合平均 30 秒响应最多支持约 2.13 次/秒的稳态完成；验证 16/s 使用短延迟 Mock，或在容量实验中显式配置足够槽位。不能把最大在途设为上游连接池容不下的数字再宣称吞吐已达标。

**启动与发布契约。** 项目应提供 make up-mock、make migrate、make test、make bench、make smoke、make down；这些是待实现的交付入口。smoke 完成一次 JSON、一次 SSE、一批两行和一次 stats 对账。迁移采用先添加可空列、部署双读/写、回填验证、再切换；破坏性收缩独立发布。镜像、依赖锁文件、时区数据、迁移号与基准 manifest 均固定。升级前做数据库备份并试还原，未知发送按 §7 回收。

**运行探针。** /livez 检查进程；/readyz 检查 DB、迁移、调度主身份及接纳能力。单个提供方冷却显示 degraded，管理查询仍可用。/metrics 暴露 request/attempt 计数、各类 429、队列年龄、inflight、worker 可用、测量缺失率、数据库写延迟、outbox 年龄。标签限 endpoint_group、mode、status_class 等有界枚举。

| 值班信号 | 首先检查 | 操作与恢复判据 |
|---|---|---|
| 压力上升，发起速率下降 | 域冷却、TPM、最长在途、连接等待 | 按原因暂停接纳或降低配置；队列年龄回落并与上游限制相符后恢复 |
| 存储满或关键账本不可写 | 数据盘、WAL、连接池、长事务 | 停止新发起；修复写路径、对账未终结尝试、再开放就绪 |
| 报表迟发或重复 | 未生成周界、outbox 状态、SMTP 回执 | 按唯一键补算，回执不明先核对；记录更正版本 |
| 服务需要重启 | 就绪状态、排队/执行中数量、未知在途 | 停接纳和派发，限时 drain；保留未结意图，确认旧进程已隔离后恢复 |

<!-- page -->

## 17　验收矩阵与实现顺序

以下阈值是设计目标。性能结果必须同时注明机器、Go/DB 版本、连接池、Mock 延迟分布、窗口、样本量与置信区间。速率按起始时刻进入半开窗口计算；窗口端点不重复计数。

| 验收项 | 夹具与判据 |
|---|---|
| 公平、借用、收回 | 四个同质域，无失败、固定服务时间、充足槽位。虚拟时钟四队持续积压时任意同一连续发起序列的服务数差 ≤1；单人→四人后，新成员在一轮合格发起机会内获服务 |
| 真实 HTTP 吞吐 | Mock 延迟 100 ms，16/s、64 槽，暖机 30 s，稳态 5 min，至少 5 轮。目标 ≥理论容量的 95%，四人每人稳态 4/s ±5%；报告每轮结果与接收端实际间距 |
| 硬上限与异构 | 共同项目 4/s、单资源 4/s、不可达模型、域过期、TPM 未知、并发 1。逐域对 dispatch 与 Mock 接收日志核对，记录网络抖动；无越权、无重复扣减，停用后无新增授权 |
| 实验时钟 | 注入 2500+700+9200+50 ms 夹具，精确还原；并发夹具累计 20 s/并集 5 s；HTTP handler 观测与 Mock 时间分别记录。虚拟时钟要求精确，真实时间记录容差及理由 |
| 协议兼容 | SDK Chat/Responses/Embeddings；SSE 分片、多行、工具、只给 role、延迟 usage、半流断开、慢读；状态及字段缺失语义符合 §6、§11 |
| 失败与持久性 | 在接纳提交、lease、发送意图、上游完成、结果提交、SMTP 回执前后分别终止进程；验证 unknown、可恢复队列、唯一终态及报告去重 |
| 安全与隔离 | 两租户复用 task_id，查询/导出/取消/订阅他人对象均不泄露；密钥轮换和撤销即时阻止新发起；日志、指标、报告无正文与凭据 |
| 资源边界 | 投入 10,000 子项和超限输入，观测 RSS、连接、goroutine、DB 行锁及清理。过载有界拒绝；取消/超时后活动槽回基线；go test -race 通过 |
| 对账与归档 | 每次已接纳请求有账本；缺测/未知有数量。全池借入=借出；重复完成事件不改计数。周界、过期结果 410、跨页快照和异步导出可复算 |

**实施顺序与交付物。**

1. **M0 契约。** 冻结授权模型、接口支持矩阵、计时词典、OpenAPI、SQL 初始迁移与 Mock 黄金夹具。评审时手工复算 §12 示例。
2. **M1 垂直切片。** 单租户同步 Chat → 真实 HTTP Mock → 写 attempt → 详情查询。用同一 request_id 串起故障与耗时。
3. **M2 公平与恢复。** 加入租户环、资源域、预算、并发、事务和恢复扫描。以虚拟时间、压力、断链和断电测试验收。
4. **M3 实验入口。** 支持 SSE、Embeddings、无状态 Responses、批次、实验 manifest、run 查询与导出。用同一数据集跑对照组并复算。
5. **M4 产品交付。** 集成仪表板、周报、告警、保留策略、备份恢复与 Compose。以普通成员和管理员身份分别走完整流程。
6. **M5 真实接入。** 维护者核对授权与限额域、小流量契约测试、对账和停用演练；在批准的预算内记录观测。分别发布 Mock 与真实结果。

<!-- page -->

## 附录 A　确定性夹具与账本核对

**最小调度夹具。** 预先生成 16 个同质发起机会，每个机会间隔 62.5 ms；按租户 A、B、C、D 入环，四个资源游标独立。一个阶段只有 A 在场；下一阶段 B、C、D 入环，A 持续积压。忽略网络、并发与启动开销。检查每个完整周期中 A 单独最多得 16 次、四人各得 4 次，负载侧四个资源各承担 4 次。独立游标可能使一个用户经常落在同一资源，对资源总量及租户总量分别验收。若需去相关，在 run manifest 记录对照组的资源轮换顺序。

**参考核对程序。** 在空 Python 3 环境可直接运行。它检验论文表格所需的计量口径和最简单的轮转性质；网络发送、队列恢复与认证仍需 §17 的集成测试。

~~~python
from collections import Counter, deque

def issue_slots(names, slots):
    active = deque(names)
    counts = Counter()
    for _ in range(slots):
        tenant = active[0]
        counts[tenant] += 1
        active.rotate(-1)
    return [counts[name] for name in names]

def active_ms(intervals):
    start = end = None
    total = 0
    for left, right in sorted(intervals):
        assert left <= right
        if end is None or left > end:
            if end is not None:
                total += end - start
            start, end = left, right
        else:
            end = max(end, right)
    return total if end is None else total + end - start

assert issue_slots("A", 16) == [16]
assert issue_slots("ABCD", 16) == [4, 4, 4, 4]
assert issue_slots("ABCD", 17) == [5, 4, 4, 4]
assert 2500 + 700 + (300 + 8900) + 50 == 12450
intervals = [(0, 5000)] * 4
assert sum(r - l for l, r in intervals) == 20000
assert active_ms(intervals) == 5000
assert active_ms([(0, 2), (1, 3), (6, 8)]) == 5
~~~

**复核查询。** 对已冻结 run，按 requests.tenant_id 与 run_id 过滤，LEFT JOIN 预聚合的 attempts。当 count(start_at) 小于 count(*)，同步报告 uncertain_starts；当 count(duration_us) 小于已开始次数，返回 duration_missing_count，完整时长列置空。把这些计数与 export 的行数、snapshot 和报告版本核对，可定位缺的是请求、尝试、时长还是提供方 usage。

<!-- page -->

## 附录 B　并发所有权与数据访问契约

**正常路径的交接。** SubmitHandler 调用 Admission.Accept(principal, command)，拿到 RequestID 和等待句柄；JobStore 提交后发 Ready 通知。Dispatcher 读取 FairQueue 的候选，QuotaLedger 在单写者循环内暂占域，Store.Claim 执行 CAS；Sender 在写好发送意图后取得正文及绑定版本的 secret。AttemptRecorder 随调用创建，Executor 在单一出口报告 Outcome。Store.CommitOutcome 写最终事实；通知等待者、更新轮转及派生统计可重做。HTTP 下游尾部写入在结束后以 delivery 事件补记，响应头只返回当时可知的数据。

| 对象协作接口 | 调用成功意味着什么 | 重入、故障、释放 |
|---|---|---|
| Admission.Accept(command) | 元数据及队列计数已提交；批次正文可恢复 | 幂等命中返回原对象。通知丢失由队首重扫补偿 |
| FairQueue.PeekEligible(view) | 给出计划及最近唤醒时刻，无外部 I/O | Peek 不推进公平计数，只有成功交接才 CommitTurn |
| QuotaLedger.TryReserve(plan) | 同时获得所有域的预留与槽，绑定 attempt 意图 | 发送前可 Abort；已发送只结算，不能退回发起机会 |
| DispatchStore.BeginSend(lease) | 授权版本与 lease_epoch 仍相符；发送意图及预算已持久化 | 返回值不明时回查；发送许可单次消费 |
| Executor.Execute(ctx, call, sink) | 返回上游结果、观测事件和下游交付状态 | 用 defer 关闭 Body、取消子 context；结束通知可依 attempt_id 重放 |
| UsageQuery.Export(scope, filter) | 从归属过滤后的冻结快照生成结果 | 独立资源限额，按 checksum、页数与行数检查 |

**数据库关键约束示意。** 以下对象假设请求、尝试和报告表已按 §8 创建；它们分别防重放、并发重试、过期 worker 重复记账和周报重复投递。使用真实 PostgreSQL 做迁移与回滚演练，避免在纯内存仓库里看不到唯一性竞争。

~~~sql
CREATE UNIQUE INDEX requests_idempotent
    ON requests (tenant_id, endpoint, idem_digest)
    WHERE idem_digest IS NOT NULL;
CREATE UNIQUE INDEX attempts_ordinal
    ON attempts (request_id, ordinal);
CREATE UNIQUE INDEX usage_event_once
    ON usage_events (attempt_id, domain_id, event_kind);
CREATE UNIQUE INDEX reports_week_version
    ON reports (project_id, recipient_id, week_start, version);
~~~

**跨租户与竞争测试。** 两个数据库连接同时提交同 key 同 body，期望一条 request；同 key 异 body 得 409。worker A 的 lease 过期后，B 提升 epoch；A 提交旧结果，必须影响零行且不能更改用量。正式环境若有多个进程争抢发送资格，应先增加能从网络出口真正隔离旧主的机制，联合验证配额守恒后才能扩到多活动实例。

<!-- page -->

## 附录 C　按实验查询的客户端契约

以下响应描述一个合成 run：四个任务各发起一次请求，均于同一时刻开始，5 秒后结束。实验程序在调用前后合计另用 1 秒。这个例子约定所有请求成功、无重试、无缓存、时钟可比。它是接口验收向量，实验程序可以替换 run ID 读取真实值。

~~~http
GET /api/v1/runs/run-parallel/stats?latency=upstream_latency_ms
Authorization: Bearer <gateway-token>
~~~

~~~json
{
  "schema_version": 1, "run_id": "run-parallel",
  "mode": "benchmark", "snapshot_id": "fixture-parallel-v1",
  "as_of": "2026-12-08T02:00:06Z",
  "counts": {"logical_calls": 4, "attempt_starts": 4,
    "succeeded": 4, "failed": 0, "unknown": 0, "pending": 0},
  "latency": {"field": "upstream_latency_ms", "population": "succeeded",
    "unit": "ms", "observed": 4, "missing": 0,
    "p50": 5000, "p95": 5000, "p99": 5000},
  "parallelism": {"cumulative_api_ms": 20000, "api_active_ms": 5000,
    "effective_parallelism": 4, "intervals_missing": 0},
  "client_wall_ms": 6000, "critical_path_ms": null,
  "critical_path_missing_reason": "dependency_graph_absent"
}
~~~

**逐尝试与批量导出。** /requests/{id}/attempts 每行至少返回 ordinal、intent_at、start_at、end_at、duration_ms、upstream_status、failure_phase、retry_reason、grant_alias、measurement_quality。资源别名按授权范围暴露；原始供应方错误文本仅允许脱敏摘要。/experiments/{id}/export 默认同步返回有界 JSONL；超过同步阈值返回 202、export_id 和 /api/v1/exports/{id}。完成后 GET /api/v1/exports/{id}/content 下载冻结内容。快照固定后游标只能在同一版本继续；结果过期返回 410。

**阶段校准。** Mock 提供测试端控制面配置 header_delay、first_text_delay、inter_chunk_delay、chunk_count、usage_present、error_at 和 slow_reader。控制面只随 Mock 启用，按夹具种子确定请求行为。独立校验端记录接收、发送头、每帧交付系统调用及关闭时刻，输出到单独真值文件。在线网关不读取这些标签推断真实模型内部耗时。跨主机只比较各自测得的区间，单机集成测试才比较共享时钟的事件次序。

**误差验收方法。** 虚拟时钟断言精确值；真实 I/O 用长于时钟噪声的延迟（例如 200 ms），先对空载 Mock 做 100 次校准，记录计时分辨率、主机负载与直连波动。以预先冻结的容差检查注入延迟能否在指定字段被识别；给出遗漏率、绝对误差分布及已知背压案例。不得在看过待评系统的结果后放宽通过阈值。

<!-- page -->

## 附录 D　一手资料与查阅位置

查阅日期为 2026-12-08。公开接口定义、论文结论、设计选型、测试目标各自保留来源；后续真实接入时将 OpenAPI 快照、版本和实测清单加入部署记录。

1. **NUS SoCLaaS，服务首页与公开 API Reference。** 核对凭据归属、模型发现、能力随 key 变化，以及认证和资金策略的描述。[服务首页](https://soclaas.comp.nus.edu.sg/) · [API Reference](https://soclaas-api.comp.nus.edu.sg/)
2. **NUS SoCLaaS，OpenAPI。** 查 POST /v1/chat/completions 的 403、429、502–504，及 POST /v1/responses 的兼容范围。OpenAPI 可作协议测试输入，额度授权和限额数值须从项目配置核实。[上游规范](https://soclaas-api.comp.nus.edu.sg/openapi.json)
3. **M. Shreedhar、G. Varghese，Efficient Fair Queuing Using Deficit Round-Robin，IEEE/ACM Transactions on Networking，1996。** 第 III–IV 节、Fig. 4、Lemma 2 与 Theorem 3。本文借用活跃流轮转及差值分析的前提。[论文全文](https://web.stanford.edu/class/ee384x/EE384X/papers/DRR.pdf)
4. **Y. Sheng 等，Fairness in Serving Large Language Models，OSDI 2024。** 第 3 节服务成本、第 4 节 Algorithm 2；比较引擎级连续批处理计量与 HTTP 发起机会。[论文全文](https://www.usenix.org/system/files/osdi24-sheng.pdf)
5. **Y. Zhong 等，DistServe: Disaggregating Prefill and Decoding for Goodput-optimized Large Language Model Serving，OSDI 2024。** 第 6 节评测、Table 1 与 Fig. 7；按任务负载定义时延目标及到达过程。[论文全文](https://www.usenix.org/system/files/osdi24-zhong-yinmin.pdf)
6. **LiteLLM，Router — Load Balancing。** 查部署组、simple-shuffle、session affinity 和 weighted failover；用于选择工程对照与验证路由职责。[路由文档](https://docs.litellm.ai/docs/routing)
7. **Go 标准库，time、net/http/httptrace、net/http。** 分别查 Monotonic Clocks、GotFirstResponseByte、Transport 的条件重试及连接复用。HTTP trace 的回调可能并发，需要请求级同步。[time](https://pkg.go.dev/time#hdr-Monotonic_Clocks) · [httptrace](https://pkg.go.dev/net/http/httptrace) · [Transport](https://pkg.go.dev/net/http#Transport)
8. **IETF，RFC 9110，HTTP Semantics。** §9.2.2 的幂等与自动重试、§10.2.3 Retry-After 的两种取值；应用级重放还需要上游执行证据。[规范正文](https://www.rfc-editor.org/rfc/rfc9110.html)
9. **PostgreSQL，SELECT 的锁子句。** 查 NOWAIT 与 SKIP LOCKED 的不一致视图及适合队列型多消费者的适用条件。[官方手册](https://www.postgresql.org/docs/current/sql-select.html)
10. **vLLM，bench serve。** 查 request-rate、max-concurrency、有限提交速率和实际到达率差异；可作为负载生成对照，固定版本后写入 manifest。[基准工具文档](https://docs.vllm.ai/en/latest/cli/bench/serve/)

**评审出口。** 开发者交付 OpenAPI、迁移、Mock、测试、仪表板及运维入口；实验作者交付带 manifest、未知值计数与分母的可复算导出；资源维护者交付授权范围与真实限额记录。只有三者齐备，实测吞吐与时延才能正确归因。
