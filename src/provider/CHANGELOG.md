# CHANGELOG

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
