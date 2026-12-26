package auth

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/quanttide/quanttide-auth-toolkit/packages/go/pkg/identity"
)

func newFakeIdentity(t *testing.T, handler http.HandlerFunc) *Authenticator {
	t.Helper()
	srv := httptest.NewServer(handler)
	t.Cleanup(srv.Close)
	client := identity.New(srv.URL)
	client.HTTPClient = srv.Client()
	return NewFromClient(client)
}

func TestMiddleware(t *testing.T) {
	a := newFakeIdentity(t, func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch r.Header.Get("Authorization") {
		case "Bearer good":
			_ = json.NewEncoder(w).Encode(identity.User{Sub: "u1", Username: "alice", Role: "admin"})
		case "Bearer revoked":
			w.WriteHeader(http.StatusUnauthorized)
			_ = json.NewEncoder(w).Encode(map[string]string{"error": "token_revoked"})
		case "Bearer expired":
			w.WriteHeader(http.StatusUnauthorized)
			_ = json.NewEncoder(w).Encode(map[string]string{"error": "token_expired"})
		default:
			w.WriteHeader(http.StatusUnauthorized)
			_ = json.NewEncoder(w).Encode(map[string]string{"error": "invalid_token"})
		}
	})

	tests := []struct {
		name       string
		path       string
		authHeader string
		wantStatus int
		wantCode   string
		wantCalled bool
	}{
		{name: "no token", path: "/desired", wantStatus: 401, wantCode: "authorization_required"},
		{name: "invalid token", path: "/desired", authHeader: "Bearer nope", wantStatus: 401, wantCode: "authorization_required"},
		{name: "revoked", path: "/desired", authHeader: "Bearer revoked", wantStatus: 401, wantCode: "token_revoked"},
		{name: "expired", path: "/desired", authHeader: "Bearer expired", wantStatus: 401, wantCode: "token_expired"},
		{name: "good", path: "/desired", authHeader: "Bearer good", wantStatus: 204, wantCalled: true},
		{name: "healthz bypass", path: "/healthz", wantStatus: 204, wantCalled: true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			called := false
			next := http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				called = true
				w.WriteHeader(http.StatusNoContent)
			})
			req := httptest.NewRequest(http.MethodGet, tt.path, nil)
			if tt.authHeader != "" {
				req.Header.Set("Authorization", tt.authHeader)
			}
			rec := httptest.NewRecorder()
			a.Middleware(next).ServeHTTP(rec, req)

			if rec.Code != tt.wantStatus {
				t.Fatalf("status = %d, 期望 %d（body: %s）", rec.Code, tt.wantStatus, rec.Body.String())
			}
			if called != tt.wantCalled {
				t.Fatalf("next called = %v, 期望 %v", called, tt.wantCalled)
			}
			if tt.wantCode != "" {
				var body struct {
					Error struct {
						Code string `json:"code"`
					} `json:"error"`
				}
				if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
					t.Fatalf("解析错误体失败：%v（%s）", err, rec.Body.String())
				}
				if body.Error.Code != tt.wantCode {
					t.Fatalf("code = %q, 期望 %q", body.Error.Code, tt.wantCode)
				}
			}
		})
	}
}

func TestMiddlewareInjectsUser(t *testing.T) {
	a := newFakeIdentity(t, func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(identity.User{Sub: "u1", Username: "alice"})
	})
	var got identity.User
	next := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		u, ok := UserFromContext(r.Context())
		if !ok {
			t.Error("上下文缺少身份")
		}
		got = u
		w.WriteHeader(http.StatusNoContent)
	})
	req := httptest.NewRequest(http.MethodGet, "/me", nil)
	req.Header.Set("Authorization", "Bearer good")
	rec := httptest.NewRecorder()
	a.Middleware(next).ServeHTTP(rec, req)
	if rec.Code != http.StatusNoContent {
		t.Fatalf("status = %d", rec.Code)
	}
	if got.Sub != "u1" || got.Username != "alice" {
		t.Fatalf("注入身份不对：%+v", got)
	}
}

func TestMiddlewareUpstreamDown(t *testing.T) {
	a := newFakeIdentity(t, func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusInternalServerError)
	})
	next := http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		t.Error("上游异常时不应放行")
		w.WriteHeader(http.StatusNoContent)
	})
	req := httptest.NewRequest(http.MethodGet, "/desired", nil)
	req.Header.Set("Authorization", "Bearer good")
	rec := httptest.NewRecorder()
	a.Middleware(next).ServeHTTP(rec, req)
	if rec.Code != http.StatusBadGateway {
		t.Fatalf("status = %d, 期望 502", rec.Code)
	}
}
