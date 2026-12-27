# qtcloud-infra CLI

量潮基础设施云命令行。命令面只调 provider 现有接口：读期望状态（desired）、观测快照（observed）、漂移（drift）、跨仓路由正本（routes）与变更记录（changes），写侧是整份替换 desired／observed 与回写变更执行结果。provider 不调阿里云——执行动作在 cli／脚本／控制台那一侧，这里只登记期望、看漂移、留回执。

当前版本 `0.1.0-alpha.1`。默认走标准网关 `https://api.quanttide.com/qtcloud-infra`，`--api-base` 或 `QTCLOUD_INFRA_API_BASE_URL` 可覆盖（本地开发指 `http://localhost:8080`）。

## 安装

```bash
cargo install qtcloud-infra-cli
```

或从 [Releases](https://github.com/quanttide/qtcloud-infra/releases) 取二进制：`qtcloud-infra-linux-x86_64`、`qtcloud-infra-windows-x86_64.exe`（macOS 用 `cargo install`）。

## 用法

```bash
qtcloud-infra --version
qtcloud-infra whoami                                  # GET /me
qtcloud-infra routes [--service <service>]            # GET /routes，跨仓路由单一来源
qtcloud-infra desired  get                            # GET /desired
qtcloud-infra desired  put <文件.json>                # PUT /desired，整份替换
qtcloud-infra observed get                            # GET /observed
qtcloud-infra observed put <文件.json>                # PUT /observed，整份替换
qtcloud-infra drift                                   # GET /drift
qtcloud-infra changes  list [--status <状态>] [--kind <种类>] [--resource <标识>]
qtcloud-infra changes  report <id> --status <applied|failed> [--result <说明>] [--by <回写人>]
qtcloud-infra probes   get                            # GET /probes，最近一次探测快照
qtcloud-infra probes   put <文件.json>                # PUT /probes，整份上报
```

## 令牌

`/healthz` 之外都要令牌：`Authorization: Bearer <令牌>`，provider 把它发给身份云 `/userinfo` 验。令牌取自共享凭据文件——`QTCLOUD_CREDENTIALS` 优先，默认 `~/.config/quanttide/credentials.json`，按身份云地址分节（`<基址 origin>/qtcloud-auth`，`QTCLOUD_AUTH_URL` 可覆盖）。没有令牌时直接报错并说明先跑 `qtcloud-auth login`，本命令不自动登录。

## 三条要知道的语义

- **`put` 是整份替换，不是按 id 合并**：清单里漏一条等于删一条，provider 会把它落成一条 `delete` 变更。改之前先 `get` 拿全量，只动要动的那条。
- **网关会回 504**：那是瞬时抖动（`/healthz` 200 就说明容器活着），每条请求自动重试，最多 5 次、间隔 1 秒。
- **到期与健康不进四态漂移**：`drift` 另带 `warnings`——`certificate_expiring`（`certificate_expires_at` 距今不足 60 天）与 `probe_unhealthy`（探测状态码非 200）。证书到期是时钟不是差异，别拿 `missing`/`changed` 去读它。

## 退出码

| 码 | 含义 |
|:--:|------|
| 0 | 跑通 |
| 1 | 取令牌失败、请求失败或服务端回错误（stderr 有 `错误：…`） |
| 2 | 用法错（clap 的 `unrecognized subcommand`／缺参数） |

## 开发

```bash
cargo build            # 构建
cargo test             # 测试（本机假 provider，禁真实网络）
cargo fmt --check
cargo clippy --all-targets --locked -- -D warnings
```
