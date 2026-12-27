# CHANGELOG

## [Unreleased]

### Removed

- 删掉 `examples/` 整块：`opencode/`（kind 与 FC 两套部署，围绕外部 AI 编码工具，文档里 `cd fc` 与目录 `fass/` 已自相矛盾）、`local/`（本机 WiFi 诊断脚本，与基础设施云无关）、`prototype/`（意图转状态机的概念演示）、`aliyun/`（账单查询脚本，本轮一并清掉）。这些都是 2026 年 4–5 月的探索，与仓现在的事对不上；需要时按 git 历史取回。

### Added

- provider `0.2.0-alpha.1`：路由多 `parameters`（声明的查询/请求头参数）、CDN 域名多 `certificate_expires_at` 与 `cname`、观测快照多采集元数据（`collected_at`／`collected_by`／`source`）、新增探测快照 `GET/PUT /probes`、`GET /drift` 多 `warnings`（`certificate_expiring` 60 天窗口与 `probe_unhealthy` 两类，不塞进四态漂移）
- cli `0.2.0-alpha.1`：`probes get|put <文件>`
- `scripts/api-gateway/deploy.sh`：补 `/qtcloud-infra/probes`（GET／PUT）两条网关路由；`ServiceTimeout` 由 `60`（毫秒，即 60ms）改 `60000`——82 条路由后 `/drift` 与整份 `PUT /observed` 都在一秒内收 `D504TO`
- `scripts/bootstrap/seed_cloud_state.py`：把 code / devops / infra 三个云的整份现网情况（路由 + 参数 + 发布状态、CDN 域名 + 证书到期 + CNAME、探测 9 条）登记进 provider 并回写变更
- `src/cli/`：qtcloud-infra 的命令行端位（Rust，lib + bin，`0.1.0-alpha.1`）——命令面只调 provider 现有接口：`whoami`、`routes [--service]`、`desired get|put`、`observed get|put`、`drift`、`changes list|report`；令牌沿用共享凭据文件，网关 504 自动重试，写侧整份替换；本机假 provider 的进程级测试 15 条；`release-cli.yml` 由 `cli/*` tag 触发四道门 + 两平台二进制 + crates.io
- `src/provider/`：qtcloud-infra 的 provider 服务端（Go）——desired / observed / drift / changes 状态与静态校验，`GET /routes` 跨仓路由单一来源；`quanttide-core-toolkit` 骨架 + `quanttide-auth-toolkit` identity 远程校验；不调阿里云 API（观测由 cli / CI / agent 上报）
- `scripts/bootstrap/`：网关路由自举纳管脚本——把现网 `qtcloud-infra`（10 条）与 `qtcloud-devops`（46 条）路由写入 provider desired / observed，drift=0，结果为记录见该目录 README
- `assets/skills/`：基础设施对象侧的可复用技能，命名 `qtcloud-infra-<对象>`——`api-gateway`、`function-compute`、`object-storage`，规则见该目录 README
