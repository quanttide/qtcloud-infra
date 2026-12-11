# CHANGELOG

## [Unreleased]

### Removed

- 删掉 `examples/` 整块：`opencode/`（kind 与 FC 两套部署，围绕外部 AI 编码工具，文档里 `cd fc` 与目录 `fass/` 已自相矛盾）、`local/`（本机 WiFi 诊断脚本，与基础设施云无关）、`prototype/`（意图转状态机的概念演示）、`aliyun/`（账单查询脚本，本轮一并清掉）。这些都是 2026 年 4–5 月的探索，与仓现在的事对不上；需要时按 git 历史取回。

### Added

- `assets/skills/`：基础设施对象侧的可复用技能，命名 `qtcloud-infra-<对象>`——`api-gateway`、`function-compute`、`object-storage`，规则见该目录 README
