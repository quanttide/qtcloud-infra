package handler

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/quanttide/quanttide-auth-toolkit/packages/go/pkg/identity"
	"github.com/quanttide/quanttide-core-toolkit/packages/go/pkg/storage"

	"github.com/quanttide/qtcloud-infra/provider/internal/config"
	"github.com/quanttide/qtcloud-infra/provider/internal/version"
)

func newTestServer(t *testing.T) (*httptest.Server, *config.Config) {
	t.Helper()

	idSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/qtcloud-auth/userinfo" {
			http.NotFound(w, r)
			return
		}
		if r.Header.Get("Authorization") != "Bearer tok" {
			w.WriteHeader(http.StatusUnauthorized)
			_ = json.NewEncoder(w).Encode(map[string]string{"error": "invalid_token"})
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(identity.User{Sub: "u1", Username: "alice", Role: "admin"})
	}))
	t.Cleanup(idSrv.Close)

	st, err := storage.New(storage.Config{Driver: "file", Path: t.TempDir()})
	if err != nil {
		t.Fatalf("storage.New: %v", err)
	}
	t.Cleanup(func() { _ = st.Close() })

	cfg := &config.Config{APIBaseURL: idSrv.URL}
	app := NewApp(cfg, st)
	srv := httptest.NewServer(app.Handler())
	t.Cleanup(srv.Close)
	return srv, cfg
}

func doRequest(t *testing.T, srv *httptest.Server, method, path, token, body string) (*http.Response, []byte) {
	t.Helper()
	var rdr io.Reader
	if body != "" {
		rdr = strings.NewReader(body)
	}
	req, err := http.NewRequest(method, srv.URL+path, rdr)
	if err != nil {
		t.Fatalf("NewRequest: %v", err)
	}
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	if body != "" {
		req.Header.Set("Content-Type", "application/json")
	}
	resp, err := srv.Client().Do(req)
	if err != nil {
		t.Fatalf("Do %s %s: %v", method, path, err)
	}
	defer resp.Body.Close()
	raw, err := io.ReadAll(resp.Body)
	if err != nil {
		t.Fatalf("ReadAll: %v", err)
	}
	return resp, raw
}

func decodeErrorCode(t *testing.T, raw []byte) string {
	t.Helper()
	var body struct {
		Error struct {
			Code string `json:"code"`
		} `json:"error"`
	}
	if err := json.Unmarshal(raw, &body); err != nil {
		t.Fatalf("解析错误体失败：%v（%s）", err, raw)
	}
	return body.Error.Code
}

func TestHealthzPublic(t *testing.T) {
	srv, _ := newTestServer(t)
	resp, raw := doRequest(t, srv, http.MethodGet, "/healthz", "", "")
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("status = %d, body=%s", resp.StatusCode, raw)
	}
	var body map[string]any
	if err := json.Unmarshal(raw, &body); err != nil {
		t.Fatalf("解析 healthz 失败：%v", err)
	}
	if body["status"] != "ok" || body["version"] != version.Version {
		t.Fatalf("healthz 内容不对：%v", body)
	}
}

func TestAuthRequired(t *testing.T) {
	srv, _ := newTestServer(t)
	resp, raw := doRequest(t, srv, http.MethodGet, "/desired", "", "")
	if resp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("status = %d, body=%s", resp.StatusCode, raw)
	}
	if code := decodeErrorCode(t, raw); code != "authorization_required" {
		t.Fatalf("code = %q", code)
	}
	if resp.Header.Get("WWW-Authenticate") == "" {
		t.Fatal("401 应带 WWW-Authenticate")
	}
}

func TestMe(t *testing.T) {
	srv, _ := newTestServer(t)
	resp, raw := doRequest(t, srv, http.MethodGet, "/me", "tok", "")
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("status = %d, body=%s", resp.StatusCode, raw)
	}
	var body identity.User
	if err := json.Unmarshal(raw, &body); err != nil {
		t.Fatalf("解析 /me 失败：%v", err)
	}
	if body.Sub != "u1" || body.Role != "admin" {
		t.Fatalf("/me 内容不对：%+v", body)
	}
}

func TestDesiredObservedDriftChangesFlow(t *testing.T) {
	srv, _ := newTestServer(t)

	// 未写入时 GET /desired 404。
	resp, raw := doRequest(t, srv, http.MethodGet, "/desired", "tok", "")
	if resp.StatusCode != http.StatusNotFound {
		t.Fatalf("GET /desired 未初始化 status = %d, body=%s", resp.StatusCode, raw)
	}

	desiredBody := `{
	  "routes": [{
	    "id": "qtcloud-devops-healthz",
	    "service": "qtcloud-devops",
	    "gateway_group": "qtcloud",
	    "method": "GET",
	    "path": "/qtcloud-devops/healthz",
	    "backend_service": "qtcloud-devops-fc",
	    "auth_type": "anonymous",
	    "timeout": 60,
	    "visibility": "public"
	  }],
	  "cdn_domains": [{
	    "domain": "example.com",
	    "origin_bucket": "qtcloud-site",
	    "cache_policy": "default",
	    "certificate": "cert-1",
	    "state": "online"
	  }]
	}`
	resp, raw = doRequest(t, srv, http.MethodPut, "/desired", "tok", desiredBody)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("PUT /desired status = %d, body=%s", resp.StatusCode, raw)
	}
	var desired struct {
		Routes     []map[string]any `json:"routes"`
		CDNDomains []map[string]any `json:"cdn_domains"`
		UpdatedAt  string           `json:"updated_at"`
	}
	if err := json.Unmarshal(raw, &desired); err != nil {
		t.Fatalf("解析 PUT /desired 失败：%v", err)
	}
	if len(desired.Routes) != 1 || len(desired.CDNDomains) != 1 || desired.UpdatedAt == "" {
		t.Fatalf("PUT /desired 响应不对：%s", raw)
	}

	// GET /routes 可按 service 过滤。
	resp, raw = doRequest(t, srv, http.MethodGet, "/routes?service=qtcloud-devops", "tok", "")
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("GET /routes status = %d, body=%s", resp.StatusCode, raw)
	}
	var routes []map[string]any
	if err := json.Unmarshal(raw, &routes); err != nil || len(routes) != 1 || routes[0]["id"] != "qtcloud-devops-healthz" {
		t.Fatalf("GET /routes 内容不对：%s", raw)
	}

	// 未上报观测时 GET /drift 404。
	resp, raw = doRequest(t, srv, http.MethodGet, "/drift", "tok", "")
	if resp.StatusCode != http.StatusNotFound {
		t.Fatalf("未上报观测时 GET /drift status = %d, body=%s", resp.StatusCode, raw)
	}

	observedBody := `{
	  "routes": [{
	    "id": "qtcloud-devops-healthz",
	    "service": "qtcloud-devops",
	    "gateway_group": "qtcloud",
	    "method": "GET",
	    "path": "/qtcloud-devops/healthz",
	    "backend_service": "qtcloud-devops-fc",
	    "auth_type": "anonymous",
	    "timeout": 30,
	    "visibility": "public",
	    "deployed": true
	  }],
	  "cdn_domains": []
	}`
	resp, raw = doRequest(t, srv, http.MethodPut, "/observed", "tok", observedBody)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("PUT /observed status = %d, body=%s", resp.StatusCode, raw)
	}

	resp, raw = doRequest(t, srv, http.MethodGet, "/drift", "tok", "")
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("GET /drift status = %d, body=%s", resp.StatusCode, raw)
	}
	var drift struct {
		Routes  []map[string]any `json:"routes"`
		Summary struct {
			Routes     int `json:"routes"`
			CDNDomains int `json:"cdn_domains"`
		} `json:"summary"`
	}
	if err := json.Unmarshal(raw, &drift); err != nil {
		t.Fatalf("解析 drift 失败：%v", err)
	}
	if drift.Summary.Routes != 1 || drift.Summary.CDNDomains != 1 {
		t.Fatalf("drift summary 不对：%s", raw)
	}

	// 变更记录：1 route create + 1 domain create，回写执行结果。
	resp, raw = doRequest(t, srv, http.MethodGet, "/changes", "tok", "")
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("GET /changes status = %d, body=%s", resp.StatusCode, raw)
	}
	var changes []map[string]any
	if err := json.Unmarshal(raw, &changes); err != nil || len(changes) != 2 {
		t.Fatalf("GET /changes 内容不对（期望 2 条）：%s", raw)
	}
	changeID, _ := changes[0]["id"].(string)
	if changeID == "" {
		t.Fatalf("变更缺少 id：%s", raw)
	}
	resp, raw = doRequest(t, srv, http.MethodPatch, "/changes/"+changeID, "tok",
		`{"status":"applied","result":"ok","reported_by":"cli"}`)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("PATCH /changes status = %d, body=%s", resp.StatusCode, raw)
	}
	var patched map[string]any
	if err := json.Unmarshal(raw, &patched); err != nil || patched["status"] != "applied" || patched["reported_by"] != "cli" {
		t.Fatalf("PATCH /changes 响应不对：%s", raw)
	}

	// 未知字段与非法 JSON 一律 400。
	resp, raw = doRequest(t, srv, http.MethodPut, "/desired", "tok", `{"routes":[],"cdn_domains":[],"extra":1}`)
	if resp.StatusCode != http.StatusBadRequest || decodeErrorCode(t, raw) != "invalid_request" {
		t.Fatalf("未知字段应 400 invalid_request，得到 %d %s", resp.StatusCode, raw)
	}
	resp, raw = doRequest(t, srv, http.MethodPut, "/desired", "tok", `{bad json`)
	if resp.StatusCode != http.StatusBadRequest || decodeErrorCode(t, raw) != "invalid_request" {
		t.Fatalf("非法 JSON 应 400 invalid_request，得到 %d %s", resp.StatusCode, raw)
	}
}
