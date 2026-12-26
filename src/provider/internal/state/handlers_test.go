package state

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func newStateMux(t *testing.T) *http.ServeMux {
	t.Helper()
	s := newTestService(t)
	mux := http.NewServeMux()
	s.Register(mux)
	return mux
}

func doState(t *testing.T, mux *http.ServeMux, method, path, body string) *httptest.ResponseRecorder {
	t.Helper()
	var rdr *strings.Reader
	if body != "" {
		rdr = strings.NewReader(body)
	} else {
		rdr = strings.NewReader("")
	}
	req := httptest.NewRequest(method, path, rdr)
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, req)
	return rec
}

func errorCode(t *testing.T, rec *httptest.ResponseRecorder) string {
	t.Helper()
	var body struct {
		Error struct {
			Code string `json:"code"`
		} `json:"error"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatalf("解析错误体失败：%v（%s）", err, rec.Body.String())
	}
	return body.Error.Code
}

func TestHandlersNotFound(t *testing.T) {
	mux := newStateMux(t)

	for _, path := range []string{"/desired", "/observed", "/drift"} {
		rec := doState(t, mux, http.MethodGet, path, "")
		if rec.Code != http.StatusNotFound {
			t.Fatalf("GET %s status = %d, body=%s", path, rec.Code, rec.Body.String())
		}
		if code := errorCode(t, rec); code != "not_found" {
			t.Fatalf("GET %s code = %q", path, code)
		}
	}

	rec := doState(t, mux, http.MethodGet, "/routes", "")
	if rec.Code != http.StatusOK || strings.TrimSpace(rec.Body.String()) != "[]" {
		t.Fatalf("GET /routes = %d %s", rec.Code, rec.Body.String())
	}
	rec = doState(t, mux, http.MethodGet, "/changes", "")
	if rec.Code != http.StatusOK || strings.TrimSpace(rec.Body.String()) != "[]" {
		t.Fatalf("GET /changes = %d %s", rec.Code, rec.Body.String())
	}
	rec = doState(t, mux, http.MethodPatch, "/changes/missing", "{}")
	if rec.Code != http.StatusNotFound || errorCode(t, rec) != "not_found" {
		t.Fatalf("PATCH 不存在的变更 = %d %s", rec.Code, rec.Body.String())
	}
}

func TestHandlersFlow(t *testing.T) {
	mux := newStateMux(t)

	desiredBody := `{
	  "routes": [{
	    "id": "a",
	    "service": "svc",
	    "gateway_group": "g",
	    "method": "GET",
	    "path": "/a/{id}",
	    "backend_service": "b",
	    "auth_type": "anonymous",
	    "timeout": 60,
	    "visibility": "public"
	  }],
	  "cdn_domains": [{
	    "domain": "a.example.com",
	    "origin_bucket": "bucket-a",
	    "cache_policy": "default",
	    "certificate": "cert-1",
	    "state": "online"
	  }]
	}`
	rec := doState(t, mux, http.MethodPut, "/desired", desiredBody)
	if rec.Code != http.StatusOK {
		t.Fatalf("PUT /desired = %d %s", rec.Code, rec.Body.String())
	}
	var desired struct {
		Routes     []map[string]any `json:"routes"`
		CDNDomains []map[string]any `json:"cdn_domains"`
		UpdatedAt  string           `json:"updated_at"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &desired); err != nil {
		t.Fatalf("解析 PUT /desired 失败：%v", err)
	}
	if len(desired.Routes) != 1 || len(desired.CDNDomains) != 1 || desired.UpdatedAt == "" {
		t.Fatalf("PUT /desired 响应不对：%s", rec.Body.String())
	}

	rec = doState(t, mux, http.MethodGet, "/desired", "")
	if rec.Code != http.StatusOK {
		t.Fatalf("GET /desired = %d %s", rec.Code, rec.Body.String())
	}
	rec = doState(t, mux, http.MethodGet, "/routes?service=svc", "")
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"id":"a"`) {
		t.Fatalf("GET /routes = %d %s", rec.Code, rec.Body.String())
	}
	rec = doState(t, mux, http.MethodGet, "/routes?service=other", "")
	if rec.Code != http.StatusOK || strings.TrimSpace(rec.Body.String()) != "[]" {
		t.Fatalf("GET /routes?service=other = %d %s", rec.Code, rec.Body.String())
	}

	observedBody := `{
	  "routes": [{
	    "id": "a",
	    "service": "svc",
	    "gateway_group": "g",
	    "method": "GET",
	    "path": "/a/{id}",
	    "backend_service": "b",
	    "auth_type": "anonymous",
	    "timeout": 30,
	    "visibility": "public",
	    "deployed": true
	  }],
	  "cdn_domains": []
	}`
	rec = doState(t, mux, http.MethodPut, "/observed", observedBody)
	if rec.Code != http.StatusOK {
		t.Fatalf("PUT /observed = %d %s", rec.Code, rec.Body.String())
	}
	rec = doState(t, mux, http.MethodGet, "/observed", "")
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"observed_at"`) {
		t.Fatalf("GET /observed = %d %s", rec.Code, rec.Body.String())
	}
	rec = doState(t, mux, http.MethodGet, "/drift", "")
	if rec.Code != http.StatusOK {
		t.Fatalf("GET /drift = %d %s", rec.Code, rec.Body.String())
	}
	var drift struct {
		Summary struct {
			Routes     int `json:"routes"`
			CDNDomains int `json:"cdn_domains"`
		} `json:"summary"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &drift); err != nil {
		t.Fatalf("解析 drift 失败：%v", err)
	}
	if drift.Summary.Routes != 1 || drift.Summary.CDNDomains != 1 {
		t.Fatalf("drift summary 不对：%s", rec.Body.String())
	}

	rec = doState(t, mux, http.MethodGet, "/changes?status=pending", "")
	if rec.Code != http.StatusOK {
		t.Fatalf("GET /changes = %d %s", rec.Code, rec.Body.String())
	}
	var changes []map[string]any
	if err := json.Unmarshal(rec.Body.Bytes(), &changes); err != nil || len(changes) != 2 {
		t.Fatalf("GET /changes 内容不对：%s", rec.Body.String())
	}
	rec = doState(t, mux, http.MethodGet, "/changes?status=bogus", "")
	if rec.Code != http.StatusBadRequest || errorCode(t, rec) != "invalid_request" {
		t.Fatalf("GET /changes 非法过滤 = %d %s", rec.Code, rec.Body.String())
	}

	id, _ := changes[0]["id"].(string)
	rec = doState(t, mux, http.MethodPatch, "/changes/"+id, `{"status":"bogus"}`)
	if rec.Code != http.StatusBadRequest || errorCode(t, rec) != "invalid_request" {
		t.Fatalf("PATCH 非法 status = %d %s", rec.Code, rec.Body.String())
	}
	rec = doState(t, mux, http.MethodPatch, "/changes/"+id, `{"status":"applied","result":"ok"}`)
	if rec.Code != http.StatusOK {
		t.Fatalf("PATCH /changes = %d %s", rec.Code, rec.Body.String())
	}
	rec = doState(t, mux, http.MethodPatch, "/changes/"+id, `{bad`)
	if rec.Code != http.StatusBadRequest || errorCode(t, rec) != "invalid_request" {
		t.Fatalf("PATCH 非法 JSON = %d %s", rec.Code, rec.Body.String())
	}
}

func TestHandlersBadRequests(t *testing.T) {
	mux := newStateMux(t)

	cases := []struct {
		name string
		body string
	}{
		{name: "bad json", body: `{bad`},
		{name: "unknown field", body: `{"routes":[],"cdn_domains":[],"extra":1}`},
		{name: "duplicate route id", body: `{"routes":[
			{"id":"a","service":"svc","gateway_group":"g","method":"GET","path":"/a","backend_service":"b","auth_type":"anonymous","timeout":60,"visibility":"public"},
			{"id":"a","service":"svc","gateway_group":"g","method":"GET","path":"/b","backend_service":"b","auth_type":"anonymous","timeout":60,"visibility":"public"}
		]}`},
	}
	for _, tt := range cases {
		t.Run(tt.name, func(t *testing.T) {
			rec := doState(t, mux, http.MethodPut, "/desired", tt.body)
			if rec.Code != http.StatusBadRequest || errorCode(t, rec) != "invalid_request" {
				t.Fatalf("PUT /desired = %d %s", rec.Code, rec.Body.String())
			}
		})
	}
}
