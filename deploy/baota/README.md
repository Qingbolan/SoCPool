# SoCPool 宝塔部署

站点为 `https://socpool.silan.tech`。宝塔继续管理证书、HTTP 跳转、验证目录和网站日志。该站点采用 `soclaas` 模式，网页登录使用本人有效的原始 Key 和共享密码，模型接口使用本人 Bearer Key。只应接入明确获准在此环境共享的凭据。模型客户端使用 `https://socpool.silan.tech/v1`。此站点未启用 OIDC。

## 文件和进程

- 静态资源位于 `/www/wwwroot/socpool.silan.tech/`。保留宝塔的 `.well-known`、`.user.ini` 等文件。站点目录为 root:www 0755。
- Go 程序位于站点的 `backend/gateway`。目录和程序均为 root:socpool 0750，Nginx 拒绝访问该路径。服务只监听 `127.0.0.1:18081`。
- `/etc/socpool/gateway.env` 仅 root 可读，systemd 加载密钥。线上加密密钥与 HMAC 密钥独立。更换上游 Key 后需重启服务。数据库恢复需要同一套加密密钥。
- `/etc/socpool/gateway.yaml` 由 `configs/soclaas.yaml` 配置监听地址、HTTPS 外部地址、48 个同步等待位与三条初始授权生成。首次迁移后在控制台管理授权和有效期。切勿导入本机的历史账本。线上 PostgreSQL 数据库和专用系统账号均为 `socpool`，通过本机 Unix socket 和 peer 认证连接。
- `/etc/systemd/system/socpool.service` 负责启动、资源限制和故障恢复。使用 `systemctl status socpool` 和 `curl -fsS http://127.0.0.1:18081/readyz` 检查服务。
- 宝塔的 `/www/server/panel/vhost/nginx/` 目录下，`0.socpool-limits.conf` 定义登录限流区，`extension/socpool.silan.tech/socpool.conf` 定义站点路由。认证、管理和模型请求关闭缓存与缓冲。不要在宝塔重复添加全站反向代理。

## 请求节拍

每个账号在滚动一秒内最多发起 4 次，在滚动一分钟内最多发起 200 次，并发最多 4 个。共享池每秒最多发起 10 次，并发最多 12 个。线上每个账号的历史配置中 `window_seconds=0` 使用账本默认的 60 秒。新部署的配置显式指定 60 秒。已有数据库的策略通过版本化管理接口更新，重新上传 YAML 不会覆盖已有策略。2026 年 12 月 23 日观察到 A 在滚动一分钟内第 211 次请求三次触发 429，200 是保护值，未确认上游具体限制。

`/v1/embeddings` 在以上总限额内最多并发 6 个，每个授权最多 2 个。同步排队最多 120 秒，单次调用最多 120 秒，等响应头或读取中断最多 110 秒。宝塔站点的 `proxy_read_timeout` 为 270 秒，覆盖排队和调用时间。

上游已明确返回的 HTTP 错误正常释放并发。结果未知的本地超时会暂留并发 30 秒，到期后调度器自动释放，账本保留原始状态。通过 `GET /api/v1/pool/status` 查看 `held`、`embedding_slots_used` 和 `embedding_slots_max`。向量占用包含尚在保留期内的向量请求。

## 升级和回滚

在 Mac 项目根目录构建。仅传输成品和需要更新的配置。

```sh
(cd web && npm run build)
go test ./...
go vet ./...
mkdir -p bin
CGO_ENABLED=0 GOOS=linux GOARCH=amd64 GOAMD64=v1 go build -trimpath -buildvcs=false -ldflags='-s -w' -o bin/socpool-linux-amd64 ./cmd/gateway
shasum -a 256 bin/socpool-linux-amd64
```

将成品上传到站点外的私有临时目录并核对 SHA-256。备份当前文件及必要的数据库快照。先发布带哈希的静态资源，目录用 0755、文件用 0644。检查无在途任务后原子替换程序，保留属组和执行权限。需要升级表结构时，在维护窗口停止服务后以 socpool 用户加载同一环境运行单次迁移。

```sh
systemd-run --wait --collect --uid=socpool --gid=socpool -p EnvironmentFile=/etc/socpool/gateway.env /www/wwwroot/socpool.silan.tech/backend/gateway -config /etc/socpool/gateway.yaml -migrate
systemctl restart socpool
curl -fsS http://127.0.0.1:18081/readyz
```

后端就绪后替换 index.html。仅当 Nginx 配置有变化时，执行 `/www/server/nginx/sbin/nginx -t && /www/server/nginx/sbin/nginx -s reload`。检查公网登录页、账本、模型列表与流式响应。若客户端得到 Cloudflare 1010，核对该主机 /v1/ 的浏览器完整性检查，源站无法处理尚未到达的请求。

升级异常时恢复上一版本的程序、页面与配置，并核对数据库版本兼容性。首次上线前的宝塔占位页和站点配置保存在 `/var/backups/socpool/initial/`。如需撤销首次上线，停止并禁用 socpool，撤下本项目两个 Nginx 扩展文件，恢复占位页并测试和重载 Nginx。保留数据库和密钥用于恢复。
