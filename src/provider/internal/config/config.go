// Package config 集中读取 provider 的环境变量配置。
//
// 持久化沿用 quanttide-core storage 的语义：QTCLOUD_INFRA_STORAGE_DRIVER 选驱动
// （默认 file），QTCLOUD_INFRA_STORAGE_PATH 是 file 驱动的数据目录、oss 驱动的桶名。
// 身份判定沿用 quanttide-auth identity 的远程校验：QTCLOUD_INFRA_API_BASE_URL（或
// AUTH_API_BASE_URL）是 API 网关基址，身份云地址由 toolkit 派生为 <base>/qtcloud-auth。
// OSS 连接信息沿用组织统一前缀 QTCLOUD_OSS_*。
package config

import (
	"strings"

	coreconfig "github.com/quanttide/quanttide-core-toolkit/packages/go/pkg/config"
)

// Config 是服务端全部配置。
type Config struct {
	// ListenAddr 监听地址，形如 ":8080"（QTCLOUD_INFRA_ADDR）。
	ListenAddr string

	// 持久化：file（默认）| oss（QTCLOUD_INFRA_STORAGE_DRIVER / QTCLOUD_INFRA_STORAGE_PATH）。
	StorageDriver string
	StoragePath   string

	// OSS 连接信息（仅 oss 驱动需要，组织统一前缀 QTCLOUD_OSS_*）。
	OSSEndpoint        string
	OSSAccessKeyID     string
	OSSAccessKeySecret string

	// APIBaseURL 是 API 网关基址，身份云基址由 identity.AuthBaseURL 派生。
	APIBaseURL string

	// AllowedOrigins 是 CORS 白名单（逗号分隔）；为空时由 core httpx.CORS 放行任意来源。
	AllowedOrigins []string
}

// Load 从环境变量加载配置，缺失时使用默认值。
func Load() *Config {
	env := coreconfig.OS()
	apiBase := env.String("QTCLOUD_INFRA_API_BASE_URL", "")
	if apiBase == "" {
		apiBase = env.String("AUTH_API_BASE_URL", "https://api.quanttide.com")
	}
	return &Config{
		ListenAddr:         env.String("QTCLOUD_INFRA_ADDR", ":8080"),
		StorageDriver:      env.String("QTCLOUD_INFRA_STORAGE_DRIVER", "file"),
		StoragePath:        env.String("QTCLOUD_INFRA_STORAGE_PATH", "data"),
		OSSEndpoint:        env.String("QTCLOUD_OSS_ENDPOINT", "oss-cn-hangzhou.aliyuncs.com"),
		OSSAccessKeyID:     env.String("QTCLOUD_OSS_ACCESS_KEY_ID", ""),
		OSSAccessKeySecret: env.String("QTCLOUD_OSS_ACCESS_KEY_SECRET", ""),
		APIBaseURL:         apiBase,
		AllowedOrigins:     splitComma(env.String("QTCLOUD_INFRA_ALLOWED_ORIGINS", "")),
	}
}

// splitComma 拆分逗号分隔的配置项，忽略空项。
func splitComma(raw string) []string {
	if raw == "" {
		return nil
	}
	parts := strings.Split(raw, ",")
	out := make([]string, 0, len(parts))
	for _, p := range parts {
		if p = strings.TrimSpace(p); p != "" {
			out = append(out, p)
		}
	}
	return out
}
