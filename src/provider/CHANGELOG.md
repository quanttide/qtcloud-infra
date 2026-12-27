# CHANGELOG

## [0.2.0-alpha.1] - 2026-12-27

### Added

- 网关路由多 `parameters`（声明的查询/请求头参数：`name`／`location`／`required`）——传统网关默认丢未声明参数，
  这张表是正本的一部分（`PUT /desired` 校验名字、位置三选一、同名同位置不重复；漂移按规范化串比）
- CDN 域名多 `certificate_expires_at`（RFC3339）与 `cname`：证书到期是时钟不是差异、CNAME 是解析指向的依据
- 观测快照多采集元数据：`PUT /observed` 可带 `collected_at`／`collected_by`／`source`，`GET /observed` 回声
- 探测快照 `GET /probes`／`PUT /probes`（整份替换）：一条条 URL + 状态码 + 检查时间 + 版本，未上报 404
- `GET /drift` 多 `warnings`（并在 `summary.warnings` 计数）：`certificate_expiring`（到期不足 60 天或已过期，
  带 `expires_at` 与 `days_left`）与 `probe_unhealthy`（探测状态码非 200）；提醒不改变四态漂移语义
- 存储多 `probes` 集合与 `infra_meta` 的 `probes` 记录
- 测试：参数校验与差异、证书字段校验与差异、探测模型、探测与采集元数据的 HTTP 契约、warnings 两类

## [0.1.0-alpha.1] - 2026-12-27

### Added

- provider 服务端骨架：`quanttide-core-toolkit` 的 `server` / `httpx` / `config` / `storage` / `repo`，
  `quanttide-auth-toolkit` 的 `identity` 远程校验（`Authorization` 原样交 `/userinfo`，access token 与 PAT 通吃；`/healthz` 公开）
- 正本模型（按资源标识存，不按版本锚定）：网关路由（`id` / `service` / `gateway_group` / `method` / `path` /
  `backend_service` / `auth_type` / `timeout` / `visibility`）与 CDN 域名（`domain` / `origin_bucket` /
  `cache_policy` / `certificate` / `state`），desired 与 observed 分集合存
- HTTP API：`GET/PUT /desired`（幂等整份替换）、`GET/PUT /observed`（观测快照上报）、`GET /drift`（desired vs 最近观测）、
  `GET /changes` 与 `PATCH /changes/{id}`（期望变更 + 执行结果）、`GET /routes`（`?service=` 过滤，跨仓路由单一来源）
- 静态校验：route id / method+path（按路径参数形状）唯一、路径参数名与现网一致、已发布路径不可改（改路径=重建）、
  鉴权类型与可见性枚举；domain 唯一、回源桶引用格式、`online` 必填证书
- 不调阿里云云 API（网关 / CDN）：不引入云 API SDK；观测只来自 cli / CI / agent 上报（仅存储走 core OSS 驱动）
- `Dockerfile`（多阶段静态编译）与 provider 级 `README` / `CHANGELOG`
