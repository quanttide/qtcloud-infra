# provider

qtcloud-infra 的服务端（provider）：按 `quanttide-core-toolkit` 的 provider 规范骨架，
用 HTTP 持有并下发**基础设施期望状态（desired）**、**观测快照（observed）**，
计算**漂移（drift）**并记录**变更与执行结果（changes）**。

## 定位

数据面服务，**不调用阿里云云 API（网关 / CDN）、不引入阿里云云 API SDK**：

- 期望（desired）由人或工具写入：网关路由清单 + CDN 域名；
- 观测（observed）由 cli / CI / agent 上报：网关与 CDN 的回读结果；
- provider 只做正本存储、静态校验、漂移计算与变更记录，执行动作在 cli；
- 持久化走 `quanttide-core storage`：本地/CI 用 `file`，生产用 OSS 驱动（只需 `QTCLOUD_OSS_*`，不调网关/CDN 云 API）。

身份校验交给 `github.com/quanttide/quanttide-auth-toolkit/packages/go`：默认走远程校验，
把 `Authorization` 头原样发给身份云 `GET /userinfo`（access token 与 PAT 通吃，撤销即时生效），
失败按 toolkit 约定写 401 / 502。`GET /healthz` 公开。

```
人 / 工具 ──PUT /desired──▶ provider ◀──PUT /observed── cli / CI / agent
                               │
                               ├─ GET /desired / GET /routes（跨仓路由单一来源）
                               ├─ GET /drift（desired vs 最近观测）
                               └─ GET /changes / PATCH /changes/{id}（执行结果）
```

## 运行

```bash
cd src/provider
go run ./cmd/server
```

环境变量：

| 变量 | 默认 | 说明 |
|------|------|------|
| `QTCLOUD_INFRA_ADDR` | `:8080` | 监听地址 |
| `QTCLOUD_INFRA_STORAGE_DRIVER` | `file` | 持久化驱动：`file` / `oss` |
| `QTCLOUD_INFRA_STORAGE_PATH` | `data` | `file` 为本地数据目录；`oss` 为桶名 |
| `QTCLOUD_INFRA_API_BASE_URL` | `https://api.quanttide.com` | API 网关基址，身份云基址派生为 `<base>/qtcloud-auth`（回退 `AUTH_API_BASE_URL`） |
| `QTCLOUD_OSS_ENDPOINT` | `oss-cn-hangzhou.aliyuncs.com` | OSS 接入点（仅 `oss` 驱动） |
| `QTCLOUD_OSS_ACCESS_KEY_ID` / `QTCLOUD_OSS_ACCESS_KEY_SECRET` | — | OSS 凭证（仅 `oss` 驱动） |
| `QTCLOUD_INFRA_ALLOWED_ORIGINS` | 空（放行任意来源） | CORS 白名单，逗号分隔 |

生产走 OSS 驱动：

```bash
QTCLOUD_INFRA_STORAGE_DRIVER=oss QTCLOUD_INFRA_STORAGE_PATH=qtcloud-infra-provider \
QTCLOUD_OSS_ACCESS_KEY_ID=... QTCLOUD_OSS_ACCESS_KEY_SECRET=... \
go run ./cmd/server
```

## API

路径直挂，**不带 `/api` 前缀**；错误体统一为两层 `{"error":{"code","message"}}`；
请求体拒绝未知字段、上限 1 MiB。

| 端点 | 说明 |
|------|------|
| `GET /healthz` | 健康检查（公开，`{"status":"ok","version":"..."}`） |
| `GET /me` | 当前登录人的账号信息 |
| `GET /desired` | 读取整份期望状态；未写入 404 |
| `PUT /desired` | 幂等整份替换期望状态：`{routes?, cdn_domains?}`；校验失败 400，变更写进 changes |
| `GET /observed` | 读取最近一次观测快照；未上报 404 |
| `PUT /observed` | 幂等整份替换观测快照：`{routes?, cdn_domains?, collected_at?, collected_by?, source?}`（后三项是采集元数据，可省，省了就按上报时刻算） |
| `GET /drift` | desired 与最近观测的漂移（任一侧未就绪 404） |
| `GET /routes` | 列出期望路由，`?service=` 过滤；跨仓路由单一来源（devops provider 与网关同步共用） |
| `GET /changes` | 列出变更记录，`?status=&kind=&resource=` 过滤；按创建时间倒序 |
| `PATCH /changes/{id}` | 回写执行结果：`{status?, result?, reported_by?}` |
| `GET /probes` | 最近一次探测快照（未上报 404）：`{probes[], reported_at, collected_at, collected_by?, source?}` |
| `PUT /probes` | 幂等整份替换探测快照：`{probes[], collected_by?, source?}`；校验 id 唯一、URL http(s)、status 100-599、checked_at RFC3339 |

## 正本模型

### 网关路由（按资源标识 `id` 存，不按版本锚定）

| 字段 | 说明 |
|------|------|
| `id` | 资源标识（如网关 API 名），全局唯一 |
| `service` | 所属 service（如 `qtcloud-devops`），路由按 service 登记 |
| `gateway_group` | 网关分组（如 `qtcloud`） |
| `method` | `GET` / `POST` / `PUT` / `PATCH` / `DELETE` / `HEAD` / `OPTIONS` |
| `path` | 以 `/` 开头，参数写作 `{name}`，通配符 `*` 只作最后一段 |
| `backend_service` | 后端服务标识 |
| `auth_type` | `anonymous` / `app` |
| `timeout` | 1–3600 秒 |
| `visibility` | `public` / `private` |
| `parameters` | 声明的请求参数表：`[{name, location, required?}]`，`location` 取 `QUERY`/`HEAD`/`PATH`（传统网关默认丢未声明的参数，所以这张表属正本） |

观测路由多一个 `deployed`（是否已发布）。

静态校验：

- `id` 唯一；同一网关分组内 `method + path`（按路径参数形状）唯一；
- 路径参数名与现网一致：同分组、同方法、同形状的已观测路由用哪个参数名，desired 沿用；
- 已发布路径不可改：`deployed=true` 的路由 `id` 若改 method/path 等于重建，必须换新 id；
- 字段大小写规范化（method 大写、auth_type/visibility 小写）后校验。

### CDN 域名（按域名存，不按版本锚定）

| 字段 | 说明 |
|------|------|
| `domain` | 域名（小写，至少两级，允许 `*.` 泛域名），唯一 |
| `origin_bucket` | 回源桶引用：OSS 桶名 3–63 位小写字母/数字/连字符 |
| `cache_policy` | 缓存策略（可选） |
| `certificate` | 证书（`state=online` 必填），写证书域（如 `*.cloud.quanttide.com`） |
| `certificate_expires_at` | 证书到期时刻（RFC3339）：到期是时钟不是差异，由 `drift` 的 warnings 报 |
| `cname` | CDN 分配的 CNAME 目标（只看主机名）：DNS 有没有指到它，拿这条与解析结果比 |
| `state` | `online` / `offline`；desired 是期望状态，observed 是实际状态 |

## 漂移（drift）

按资源标识配对 desired 与最近观测：

| 状态 | 含义 |
|------|------|
| `missing` | desired 有，observed 没有 |
| `extra` | observed 有，desired 没有 |
| `changed` | 两侧都有但正本字段不同；`fields` 列出逐字段差异 |
| `not_deployed` | 仅路由：正本一致但观测 `deployed=false` |

### 到期与健康提醒（`warnings`）

四态只描述「声明与现网不一致」；**证书到期与探测失败是随时间或探测变的事实，不塞进四态**，
单独由 `GET /drift` 的 `warnings` 数组回：

| kind | 触发 | 字段 |
|------|------|------|
| `certificate_expiring` | 观测到的 CDN 域名 `certificate_expires_at` 距 `now` 不足 60 天（或已过期） | `resource_id`＝域名，`message`，`expires_at`，`days_left`（负数＝已过期） |
| `probe_unhealthy` | 探测快照里 `status != 200` | `resource_id`＝探测 id，`message`＝`HTTP <status>` |

`summary.warnings` 给条数；`days_left` 与 60 天阈值写在 `internal/state/service.go`。

## 变更记录（changes）

`PUT /desired` 与上一次期望的差异自动落成变更记录：`kind`（`gateway_route` / `cdn_domain`）、
`resource_id`、`action`（`create` / `update` / `delete`）、`fields`、`before` / `after`、`status`
（`pending` / `applied` / `failed`）。执行后由 cli / CI / agent 调 `PATCH /changes/{id}`
回写 `status` / `result` / `reported_by`。内容一致的重放不新增变更、不刷新 `updated_at`。

## 存储集合

集合面键 `<集合>/<id>.json`（`quanttide-core storage`）：

| 集合 | 键 | 内容 |
|------|----|------|
| `desired_gateway_routes` | 路由 id | 期望路由 |
| `observed_gateway_routes` | 路由 id | 观测路由 |
| `desired_cdn_domains` | 域名 | 期望域名 |
| `observed_cdn_domains` | 域名 | 观测域名 |
| `changes` | UUID | 变更记录 |
| `probes` | 探测 id | 探测快照 |
| `infra_meta` | `desired` / `observed` / `probes` | 三侧最近写入时刻 + 采集元数据（`collected_at`／`collected_by`／`source`） |

## 部署

`Dockerfile` 构建镜像（HTTP 服务监听 8080）；生产形态沿用 qtcloud-devops provider：
ACR 镜像 → 阿里云 FC 3.0 `custom-container`，经系统 API 网关 `https://api.quanttide.com/qtcloud-infra` 暴露。

- `.github/workflows/deploy-provider.yml`：`provider/**` tag 触发 vet/test → 镜像推 ACR → terraform apply → 回读 `/healthz`；
- `manifests/terraform/`：FC 函数与 HTTP 触发器（环境变量已带 OSS storage 与 identity 网关基址）；
- `scripts/api-gateway/deploy.sh`：网关路由幂等登记与发布（透传 `Authorization` 与查询参数）。

## 自举实验

`scripts/bootstrap/seed_gateway_routes.py` 把网关现网的 `qtcloud-infra` 与 `qtcloud-devops` 路由纳管为
provider 的 desired / observed（drift=0，变更回写 applied），说明与结果见
[scripts/bootstrap/README.md](../../scripts/bootstrap/README.md)。

## 目录

```
src/provider/
├── Dockerfile              多阶段构建（FC 容器镜像）
├── cmd/server/main.go      装配：读配置 → 建存储 → NewApp → Run
└── internal/
    ├── config/             环境变量（core config）
    ├── version/            版本常量
    ├── auth/               identity 远程校验中间件（auth-toolkit）
    ├── gateway/            网关路由模型、校验、漂移
    ├── cdn/                CDN 域名模型、校验、漂移
    ├── change/             变更记录模型
    ├── state/              desired/observed/drift/changes 服务与 HTTP 路由
    └── handler/            NewApp：server.App + CORS + auth + /healthz + /me
```

## 测试

```bash
go vet ./...
go test ./...
```
