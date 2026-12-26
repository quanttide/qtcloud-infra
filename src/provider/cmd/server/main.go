// Command server 是 qtcloud-infra 的 provider 服务端入口。
//
// 装配只剩四步：读配置 → 建存储 → 装配路由与中间件 → 优雅启停。
// provider 不调用阿里云云 API（网关 / CDN）：desired 由人/工具写入，observed 由 cli / CI / agent 上报；
// 规范骨架（server.App / httpx / config / storage）来自 quanttide-core-toolkit，
// 身份校验（identity 远程 /userinfo）来自 quanttide-auth-toolkit。
package main

import (
	"context"
	"log"
	"os"
	"os/signal"
	"syscall"

	"github.com/quanttide/quanttide-core-toolkit/packages/go/pkg/storage"
	_ "github.com/quanttide/quanttide-core-toolkit/packages/go/pkg/storage/oss"

	"github.com/quanttide/qtcloud-infra/provider/internal/config"
	"github.com/quanttide/qtcloud-infra/provider/internal/handler"
	"github.com/quanttide/qtcloud-infra/provider/internal/version"
)

func main() {
	cfg := config.Load()

	st, err := storage.New(storage.Config{
		Driver:          cfg.StorageDriver,
		Path:            cfg.StoragePath,
		Endpoint:        cfg.OSSEndpoint,
		AccessKeyID:     cfg.OSSAccessKeyID,
		AccessKeySecret: cfg.OSSAccessKeySecret,
	})
	if err != nil {
		log.Fatalf("存储初始化失败：%v", err)
	}
	defer func() { _ = st.Close() }()

	app := handler.NewApp(cfg, st)

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	log.Printf("qtcloud-infra provider %s 启动，监听 %s", version.Version, cfg.ListenAddr)
	if err := app.Run(ctx, cfg.ListenAddr); err != nil {
		log.Fatal(err)
	}
}
