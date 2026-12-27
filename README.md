# 量潮基础设施云

Quanttide Cloud Infrastructure

## 端位

| 端位 | 目录 | 说明 |
|---|---|---|
| provider | [`src/provider`](src/provider/README.md) | 期望状态与漂移的服务端（Go）：desired／observed／drift／changes 与 `GET /routes` 跨仓路由单一来源；不调阿里云 |
| cli | [`src/cli`](src/cli/README.md) | 命令行（Rust）：调 provider 现有接口——`whoami`／`routes`／`desired`／`observed`／`drift`／`changes`，写侧是整份替换与回写变更结果 |

## 技能集

基础设施对象侧的可复用技能收在 `assets/skills/`，命名固定为 `qtcloud-infra-<对象>`：`api-gateway`（网关路由）、`function-compute`（函数发布）、`object-storage`（桶与 CDN）。命名规则、结构与脱敏要求见 [assets/skills/README.md](assets/skills/README.md)。
