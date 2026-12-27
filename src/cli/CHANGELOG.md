# Changelog

## [0.2.0-alpha.1] - 2026-12-27

### 新增

- `probes get`／`probes put <文件>`：读写探测快照（`GET`／`PUT /probes`）——一条条 URL + 状态码 + 检查时间 + 版本，provider 拿它算健康警告（非 200 进 `drift` 的 `warnings`）
- 配合 provider `0.2.0-alpha.1` 的新字段：路由多 `parameters`（网关声明的查询/请求头参数）、CDN 域名多 `certificate_expires_at` 与 `cname`、`observed put` 可带 `collected_by`／`source`／`collected_at`——这些字段直接写在 `put` 的文件里，命令面不变

## [0.1.0-alpha.1] - 2026-12-27

### 新增

- `src/cli/`：qtcloud-infra 的命令行端位（Rust，lib + bin，`clap` + `ureq`）——命令面只调 provider 现有接口
  - `whoami`（`GET /me`）、`routes [--service]`（`GET /routes`）、`drift`（`GET /drift`）、
    `desired get|put`、`observed get|put`、`changes list [--status|--kind|--resource]`、
    `changes report <id> --status applied|failed [--result] [--by]`（`PATCH /changes/{id}`）
  - 令牌沿用共享凭据文件（`QTCLOUD_CREDENTIALS` → `~/.config/quanttide/credentials.json`，按身份云地址分节），缺令牌直接报错并指路 `qtcloud-auth login`
  - 网关 504 自动重试（最多 5 次、间隔 1 秒）；`put` 前先校 JSON 能否解析，字段合法性归 provider
  - 本机假 provider 的进程级测试 10 条 + 单元 5 条；`release-cli.yml`（tag `cli/*`）出四平台二进制与 Release
- 仓根 README 补端位表（provider／cli）

### 说明

- 该端位接的是 `qtfounder infra` 下线后的宿位，但**不含本地订阅调度**（订阅表、`emit` 接线那套随 `qtfounder infra` 一起下线）：本 CLI 只管 provider 的期望状态与漂移
