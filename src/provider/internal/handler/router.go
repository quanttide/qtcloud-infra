// Package handler 装配 provider 的 HTTP 应用：core server 骨架、CORS、
// 身份校验、健康检查与状态路由。
package handler

import (
	"net/http"

	"github.com/quanttide/quanttide-auth-toolkit/packages/go/pkg/identity"
	"github.com/quanttide/quanttide-core-toolkit/packages/go/pkg/httpx"
	"github.com/quanttide/quanttide-core-toolkit/packages/go/pkg/server"
	"github.com/quanttide/quanttide-core-toolkit/packages/go/pkg/storage"

	"github.com/quanttide/qtcloud-infra/provider/internal/auth"
	"github.com/quanttide/qtcloud-infra/provider/internal/config"
	"github.com/quanttide/qtcloud-infra/provider/internal/state"
	"github.com/quanttide/qtcloud-infra/provider/internal/version"
)

// NewApp 按 quanttide-core 的 provider 规范骨架装配应用：
// server.App + CORS + identity 远程校验 + GET /healthz + GET /me + 状态路由。
func NewApp(cfg *config.Config, st storage.Storage) *server.App {
	app := server.New()
	app.Use(httpx.CORS{AllowedOrigins: cfg.AllowedOrigins, Envelope: httpx.Nested}.Middleware)
	app.Use(auth.New(cfg.APIBaseURL).Middleware)
	app.Healthz(func() map[string]any {
		return map[string]any{
			"status":  "ok",
			"version": version.Version,
		}
	})
	app.Handle("GET /me", handleMe)
	state.NewService(st).Register(app.Mux)
	return app
}

// handleMe 返回当前登录人的账号信息（身份由 auth 中间件注入）。
func handleMe(w http.ResponseWriter, r *http.Request) {
	user, ok := auth.UserFromContext(r.Context())
	if !ok {
		identity.WriteHTTPError(w, identity.ErrUnauthorized)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, user)
}
