// Package auth 用 quanttide-auth-toolkit 的 identity 客户端校验调用方凭据。
//
// 采用默认的远程校验：把 Authorization 头原样交给身份云 /userinfo，
// access token 与 PAT（qtpat_）通吃，撤销即时生效。健康检查 /healthz 公开，
// 其余业务路由都要求有效身份。
package auth

import (
	"context"
	"net/http"
	"time"

	"github.com/quanttide/quanttide-auth-toolkit/packages/go/pkg/identity"
)

type userKey struct{}

// Authenticator 校验请求身份并注入 identity.User。
type Authenticator struct {
	client *identity.Client
}

// New 以 API 网关基址构造鉴别器；身份云地址由 identity.AuthBaseURL 派生。
func New(apiBaseURL string) *Authenticator {
	c := identity.New(identity.AuthBaseURL(apiBaseURL))
	// 容器冷启动后首个请求要现做 TLS 握手，默认 5 秒偏紧，按指南换 15 秒。
	c.HTTPClient = &http.Client{Timeout: 15 * time.Second}
	return &Authenticator{client: c}
}

// NewFromClient 用已有 identity 客户端构造鉴别器（测试用）。
func NewFromClient(client *identity.Client) *Authenticator {
	return &Authenticator{client: client}
}

// Middleware 包装路由：公开路径放行，其余走身份云校验；失败按 toolkit 约定写 401/502。
func (a *Authenticator) Middleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodOptions || r.URL.Path == "/healthz" {
			next.ServeHTTP(w, r)
			return
		}
		user, err := a.client.UserInfo(r.Context(), r.Header.Get("Authorization"))
		if err != nil {
			identity.WriteHTTPError(w, err)
			return
		}
		ctx := context.WithValue(r.Context(), userKey{}, user)
		next.ServeHTTP(w, r.WithContext(ctx))
	})
}

// UserFromContext 读取当前请求的账号信息。
func UserFromContext(ctx context.Context) (identity.User, bool) {
	u, ok := ctx.Value(userKey{}).(identity.User)
	return u, ok
}
