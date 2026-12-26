output "provider_http_url" {
  description = "provider 的 FC HTTP 触发器公网地址（直连入口；对外统一走 API 网关 https://api.quanttide.com/qtcloud-infra）"
  value       = try(alicloud_fcv3_trigger.http.http_trigger[0].url_internet, "")
}

output "provider_function_name" {
  description = "provider 的 FC 函数名"
  value       = alicloud_fcv3_function.provider.function_name
}

# ============================================================
# API 网关输出（系统级网关组 qtcloud 的 /qtcloud-infra 前缀）
# 路由由 scripts/api-gateway/deploy.sh 幂等登记与发布，不进 terraform state；
# 这里只留域名与路由清单作审计记录。
# ============================================================
output "apigateway_domain" {
  description = "系统级 API 网关基址（/qtcloud-infra/* 转发到 provider 根路径）"
  value       = "https://api.quanttide.com/qtcloud-infra"
}

output "apigateway_apis" {
  description = "API 网关已登记的 /qtcloud-infra 路由清单（审计记录；网关配置在 state 之外）"
  value = [
    "GET /qtcloud-infra/healthz",
    "GET /qtcloud-infra/me",
    "GET /qtcloud-infra/desired",
    "PUT /qtcloud-infra/desired",
    "GET /qtcloud-infra/observed",
    "PUT /qtcloud-infra/observed",
    "GET /qtcloud-infra/drift",
    "GET /qtcloud-infra/routes",
    "GET /qtcloud-infra/changes",
    "PATCH /qtcloud-infra/changes/{id}",
  ]
}
