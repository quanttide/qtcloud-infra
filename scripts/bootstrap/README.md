# 自举实验：网关路由纳管

把现网网关里 **qtcloud-infra**（provider 自身路由）与 **qtcloud-devops**（首个跨仓 service）的路由
纳管为 qtcloud-infra provider 的 desired / observed，验证「跨仓路由单一来源」。
provider 不调阿里云；本脚本是实验期的网关读写胶水，正式同步后续由 cli scope 的 `gateway sync` 承接。

## 用法

```bash
# 默认读 ~/.config/quanttide/credentials.json 里 qtcloud-auth 的 PAT；也支持 QTCLOUD_INFRA_TOKEN / QTCLOUD_TOKEN
python3 scripts/bootstrap/seed_gateway_routes.py
# 只看现网清单，不写 provider
python3 scripts/bootstrap/seed_gateway_routes.py --dry-run
```

| 环境变量 | 默认 | 说明 |
|----------|------|------|
| `QTCLOUD_INFRA_PROVIDER_URL` | `https://api.quanttide.com/qtcloud-infra` | provider 入口 |
| `QTCLOUD_GATEWAY_GROUP` | `qtcloud` | 系统级 API 网关分组 |
| `QTCLOUD_INFRA_TOKEN` / `QTCLOUD_TOKEN` | 读本机 credentials.json | 身份云 PAT |

流程：

1. `aliyun cloudapi` 读网关组 `qtcloud` 下 `/qtcloud-infra/*` 与 `/qtcloud-devops/*` 的现网路由；
2. 构造 desired / observed 两份清单（observed 带 `deployed`）；
3. 认证调 provider：`PUT /desired` → `PUT /observed` → `GET /drift` 必须为 0；
4. 把本轮 pending 变更回写执行结果（`PATCH /changes/{id}`，`status=applied`）；
5. 回读 `GET /routes?service=qtcloud-infra` / `?service=qtcloud-devops` 校验条数。

## 实验结果（2026-12-27，provider v0.1.0-alpha.1）

| 项 | 结果 |
|----|------|
| 现网路由 | 56 条：`qtcloud-infra` 10 + `qtcloud-devops` 46 |
| `PUT /desired` | 56 条；内容未变的重跑不刷新 `updated_at` |
| `PUT /observed` | 56 条，均 `deployed=true` |
| `GET /drift` | `{routes: 0, cdn_domains: 0}` |
| `GET /changes` | 首次 56 条 create → `applied`；幂等重跑 applied 0 条 |
| `GET /routes?service=` | `qtcloud-infra` 10 条；`qtcloud-devops` 46 条 |

结论：desired == observed == 现网网关；provider 自身与 qtcloud-devops 的路由已由同一份正本登记，
`GET /routes?service=qtcloud-devops` 可直接作为 devops provider 侧的路由来源。

## 边界

- 只纳管 Route 正本字段（网关分组 / 方法 / 路径 / 后端服务 / 鉴权 / 超时 / 可见性）；
  网关查询参数映射（`/routes` 的 `service`、`/changes` 的 `status/kind/resource`、
  devops `/releases` 的 `scope/status`）尚未进模型，脚本不改网关配置，只做现网 → provider 纳管。
- 网关读写依赖本机 `aliyun` CLI（云 API 用）；provider 侧只认 identity `/userinfo` 的 PAT。
- API 网关偶发 `D504TO`（后端超时）为瞬时抖动，脚本对 provider 调用内置 5 次重试。
