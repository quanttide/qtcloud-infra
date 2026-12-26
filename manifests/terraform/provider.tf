# ============================================================
# provider（qtcloud-infra 服务端）—— 阿里云 FC 3.0 容器部署（ACR 镜像）
#
# 部署链路（.github/workflows/deploy-provider.yml）：
#   provider/** tag → go vet + test + tag/version/CHANGELOG 对齐
#   → 构建镜像推 ACR（<版本>-<短 commit> 不可变 tag）
#   → terraform apply（本文件）→ 回读 /healthz
#
# 前置：ACR 个人版仓库 quanttide/qtcloud-infra-provider 已由主账号创建
#       （PUBLIC，FC 免凭证直拉）；远程状态桶 quanttide-terraform-state 与
#       provider 数据桶 qtcloud-infra-provider 已存在。
#
# provider 桶 qtcloud-infra-provider 只存运行时数据（QTCLOUD_INFRA_STORAGE_DRIVER=oss）：
# desired / observed / changes 不进镜像；换代码只换镜像，改数据不发版。
# ============================================================

resource "alicloud_fcv3_function" "provider" {
  function_name        = "qtcloud-infra-provider"
  description          = "qtcloud-infra 服务端（基础设施期望状态 / 观测 / 漂移 / 变更）"
  runtime              = "custom-container"
  handler              = "index.handler" # custom-container 必填占位，实际由容器监听端口决定
  cpu                  = 0.5
  memory_size          = var.fc_memory
  disk_size            = 512
  timeout              = var.fc_timeout
  instance_concurrency = 10
  internet_access      = true

  custom_container_config {
    image = var.image
    port  = 8080
  }

  environment_variables = {
    QTCLOUD_INFRA_ADDR            = ":8080"
    QTCLOUD_INFRA_STORAGE_DRIVER  = "oss"
    QTCLOUD_INFRA_STORAGE_PATH    = var.provider_bucket_name
    QTCLOUD_INFRA_API_BASE_URL    = "https://api.quanttide.com"
    QTCLOUD_OSS_ENDPOINT          = var.oss_endpoint
    QTCLOUD_OSS_ACCESS_KEY_ID     = var.oss_access_key_id
    QTCLOUD_OSS_ACCESS_KEY_SECRET = var.oss_access_key_secret
  }

  tags = {
    App = "qtcloud-infra-provider"
    Env = "production"
  }
}

# HTTP 触发器：公开访问（authType=anonymous），对齐 toolkit aliyun-fc-service 的直连通道。
resource "alicloud_fcv3_trigger" "http" {
  function_name = alicloud_fcv3_function.provider.function_name
  trigger_name  = "http"
  trigger_type  = "http"
  qualifier     = "LATEST"
  trigger_config = jsonencode({
    authType           = "anonymous"
    disableURLInternet = false
    methods            = ["GET", "POST", "PUT", "PATCH", "DELETE", "HEAD", "OPTIONS"]
  })
}
