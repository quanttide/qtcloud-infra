package config

import "testing"

func clearEnv(t *testing.T) {
	t.Helper()
	for _, key := range []string{
		"QTCLOUD_INFRA_ADDR",
		"QTCLOUD_INFRA_STORAGE_DRIVER",
		"QTCLOUD_INFRA_STORAGE_PATH",
		"QTCLOUD_INFRA_API_BASE_URL",
		"QTCLOUD_INFRA_ALLOWED_ORIGINS",
		"AUTH_API_BASE_URL",
		"QTCLOUD_OSS_ENDPOINT",
		"QTCLOUD_OSS_ACCESS_KEY_ID",
		"QTCLOUD_OSS_ACCESS_KEY_SECRET",
	} {
		t.Setenv(key, "")
	}
}

func TestLoadDefaults(t *testing.T) {
	clearEnv(t)
	cfg := Load()
	if cfg.ListenAddr != ":8080" {
		t.Fatalf("ListenAddr = %q", cfg.ListenAddr)
	}
	if cfg.StorageDriver != "file" || cfg.StoragePath != "data" {
		t.Fatalf("storage = %q/%q", cfg.StorageDriver, cfg.StoragePath)
	}
	if cfg.APIBaseURL != "https://api.quanttide.com" {
		t.Fatalf("APIBaseURL = %q", cfg.APIBaseURL)
	}
	if len(cfg.AllowedOrigins) != 0 {
		t.Fatalf("AllowedOrigins = %v", cfg.AllowedOrigins)
	}
}

func TestLoadEnv(t *testing.T) {
	clearEnv(t)
	t.Setenv("QTCLOUD_INFRA_ADDR", ":9090")
	t.Setenv("QTCLOUD_INFRA_STORAGE_DRIVER", "oss")
	t.Setenv("QTCLOUD_INFRA_STORAGE_PATH", "qtcloud-infra-provider")
	t.Setenv("AUTH_API_BASE_URL", "https://auth.example.com")
	t.Setenv("QTCLOUD_OSS_ENDPOINT", "oss-cn-shanghai.aliyuncs.com")
	t.Setenv("QTCLOUD_OSS_ACCESS_KEY_ID", "ak")
	t.Setenv("QTCLOUD_OSS_ACCESS_KEY_SECRET", "sk")
	t.Setenv("QTCLOUD_INFRA_ALLOWED_ORIGINS", "https://a.example.com, https://b.example.com")

	cfg := Load()
	if cfg.ListenAddr != ":9090" || cfg.StorageDriver != "oss" || cfg.StoragePath != "qtcloud-infra-provider" {
		t.Fatalf("基础配置不对：%+v", cfg)
	}
	if cfg.APIBaseURL != "https://auth.example.com" {
		t.Fatalf("APIBaseURL 回退不对：%q", cfg.APIBaseURL)
	}
	if cfg.OSSEndpoint != "oss-cn-shanghai.aliyuncs.com" || cfg.OSSAccessKeyID != "ak" || cfg.OSSAccessKeySecret != "sk" {
		t.Fatalf("OSS 配置不对：%+v", cfg)
	}
	if len(cfg.AllowedOrigins) != 2 || cfg.AllowedOrigins[0] != "https://a.example.com" || cfg.AllowedOrigins[1] != "https://b.example.com" {
		t.Fatalf("AllowedOrigins = %v", cfg.AllowedOrigins)
	}

	// QTCLOUD_INFRA_API_BASE_URL 优先于 AUTH_API_BASE_URL。
	t.Setenv("QTCLOUD_INFRA_API_BASE_URL", "https://infra.example.com")
	if got := Load().APIBaseURL; got != "https://infra.example.com" {
		t.Fatalf("APIBaseURL 优先项不对：%q", got)
	}
}
