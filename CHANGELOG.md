# CHANGELOG

## [Unreleased]

### Removed

- 删掉 `examples/` 整块：`opencode/`（kind 与 FC 两套部署，围绕外部 AI 编码工具，文档里 `cd fc` 与目录 `fass/` 已自相矛盾）、`local/`（本机 WiFi 诊断脚本，与基础设施云无关）、`prototype/`（意图转状态机的概念演示）、`aliyun/`（账单查询脚本，本轮一并清掉）。这些都是 2026 年 4–5 月的探索，与仓现在的事对不上；需要时按 git 历史取回。

### Added

- `src/provider/`：qtcloud-infra 的 provider 服务端（Go）——desired / observed / drift / changes 状态与静态校验，`GET /routes` 跨仓路由单一来源；`quanttide-core-toolkit` 骨架 + `quanttide-auth-toolkit` identity 远程校验；不调阿里云 API（观测由 cli / CI / agent 上报）
- `scripts/bootstrap/`：网关路由自举纳管脚本——把现网 `qtcloud-infra`（10 条）与 `qtcloud-devops`（46 条）路由写入 provider desired / observed，drift=0，结果为记录见该目录 README
- `assets/skills/`：基础设施对象侧的可复用技能，命名 `qtcloud-infra-<对象>`——`api-gateway`、`function-compute`、`object-storage`，规则见该目录 README
