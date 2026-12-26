variable "region" {
  description = "阿里云地域"
  type        = string
  default     = "cn-hangzhou"
}

# ---- provider（FC custom-container）----

variable "provider_bucket_name" {
  description = "provider 的私有 OSS 桶：只存运行时数据（desired / observed / changes），不放代码包；命名规范 <应用>-provider"
  type        = string
  default     = "qtcloud-infra-provider"
}

variable "image" {
  description = "provider 的 FC 容器镜像（ACR 地址）。由 deploy-provider.yml 注入"
  type        = string
  default     = ""
}

variable "oss_endpoint" {
  description = "阿里云 OSS Endpoint（QTCLOUD_OSS_ENDPOINT）"
  type        = string
  default     = "oss-cn-hangzhou.aliyuncs.com"
}

variable "oss_access_key_id" {
  description = "provider 运行时访问 OSS 的 AccessKey ID（会明文落入 tfstate）"
  type        = string
  sensitive   = true
  default     = ""
}

variable "oss_access_key_secret" {
  description = "provider 运行时访问 OSS 的 AccessKey Secret（会明文落入 tfstate）"
  type        = string
  sensitive   = true
  default     = ""
}

variable "fc_memory" {
  description = "FC 函数内存（MB）"
  type        = number
  default     = 512
}

variable "fc_timeout" {
  description = "FC 函数超时（秒）"
  type        = number
  default     = 60
}
