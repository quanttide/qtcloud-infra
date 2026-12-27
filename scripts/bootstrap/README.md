# 自举实验：网关路由纳管

把现网网关里 **qtcloud-infra**（provider 自身路由）与 **qtcloud-devops**（首个跨仓 service）的路由
纳管为 qtcloud-infra provider 的 desired / observed，验证「跨仓路由单一来源」。
provider 不调阿里云；本脚本是实验期的网关读写胶水，正式同步后续由 cli scope 的 `gateway sync` 承接。

## 两个脚本

| 脚本 | 管什么 |
|---|---|
| `seed_gateway_routes.py` | 头一轮自举：网关分组 `qtcloud` 下 `qtcloud-infra` + `qtcloud-devops` 的路由 → provider 的 desired / observed（正文字段只有路由基础七项） |
| `seed_cloud_state.py` | 现行口径：**code / devops / infra 三个云**的整份现网情况——77 条路由（连声明的 `parameters` 与发布状态）、6 条 CDN 域名（连证书到期、CNAME、回源桶）、9 条探测（三个 provider 的 `/healthz` 与六个域名根），写 desired / observed / probes |

```bash
# 默认读 ~/.config/quanttide/credentials.json 里 qtcloud-auth 的 PAT；也支持 QTCLOUD_INFRA_TOKEN / QTCLOUD_TOKEN
python3 scripts/bootstrap/seed_cloud_state.py            # 三个云整份登记
python3 scripts/bootstrap/seed_cloud_state.py --dry-run  # 只看现网清单，不写 provider
python3 scripts/bootstrap/seed_gateway_routes.py         # 头一轮那版（infra + devops 路由）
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

## 三云登记结果（2026-12-27，provider 0.2.0-alpha.1 / cli 0.2.0-alpha.1）

`seed_cloud_state.py` 把 code / devops / infra 三个云的整份现网情况登记进 provider：

| 项 | 结果 |
|----|------|
| 网关路由 | 82 条：`qtcloud-code` 24 + `qtcloud-devops` 46 + `qtcloud-infra` 12，每条带声明的 `parameters` 与 `deployed` |
| CDN 域名 | 6 条（两个云的 site／lite／studio），带 `certificate_expires_at`、`cname` 与回源桶 |
| 探测 | 9 条：三个 provider 的 `/healthz`（都是 200，版本 `0.2.0-alpha.1`／`0.1.0-alpha.1`）与六个域名根 |
| `GET /drift` | `{routes: 0, cdn_domains: 0, warnings: 0}` |
| `GET /changes` | 88 条 create 变更 → 全部回写 `applied` |
| 回读 `/routes?service=` | code 24 ／ devops 46 ／ infra 12 |

两个坑：

- **网关 `ServiceTimeout` 的单位是毫秒**：`scripts/api-gateway/deploy.sh` 原来写 `60`（＝60ms），
  数据一多 `/drift` 与整份 `PUT /observed` 一秒内就收 `D504TO`（`x-ca-error-code: D504TO`、
  文案「Backend service request timeout」）。改成 `60000` 后同一批数据全绿。
  判法：走网关 504 而**直连 FC 同路径 200**，就是网关侧超时不是应用坏。
- **整份写入经网关可能超时但已落盘**：服务端处理不因客户端断开而中止，所以 `PUT /desired`／
  `/observed` 第一次超时后**别急着重发**，隔一会儿 `GET` 回读确认落没落，再往下走。

## 头一轮实验结果（2026-12-27，provider v0.1.0-alpha.1）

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
