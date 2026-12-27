package state

import (
	"net/http"
	"strings"
	"testing"
)

func TestProbesHTTPContract(t *testing.T) {
	mux := newStateMux(t)

	if rec := doState(t, mux, http.MethodGet, "/probes", ""); rec.Code != http.StatusNotFound {
		t.Fatalf("未上报时 GET /probes = %d，期望 404", rec.Code)
	}

	body := `{"probes":[{"id":"healthz:qtcloud-code","url":"https://api.quanttide.com/qtcloud-code/healthz","status":200,"checked_at":"2026-12-27T07:00:00Z","version":"0.1.0-alpha.1"}],"collected_by":"hermes","source":"curl"}`
	if rec := doState(t, mux, http.MethodPut, "/probes", body); rec.Code != http.StatusOK {
		t.Fatalf("PUT /probes = %d：%s", rec.Code, rec.Body.String())
	}
	rec := doState(t, mux, http.MethodGet, "/probes", "")
	if rec.Code != http.StatusOK {
		t.Fatalf("GET /probes = %d", rec.Code)
	}
	if !strings.Contains(rec.Body.String(), `"collected_by":"hermes"`) {
		t.Fatalf("响应未回声采集元数据：%s", rec.Body.String())
	}

	// 未知字段照旧拒收。
	if rec := doState(t, mux, http.MethodPut, "/probes", `{"probes":[],"unknown":1}`); rec.Code != http.StatusBadRequest {
		t.Fatalf("未知字段应回 400，得到 %d", rec.Code)
	}
	// 校验失败回 400 invalid_request。
	bad := `{"probes":[{"id":"x","url":"ftp://bad","status":200,"checked_at":"2026-12-27T07:00:00Z"}]}`
	rec = doState(t, mux, http.MethodPut, "/probes", bad)
	if rec.Code != http.StatusBadRequest || errorCode(t, rec) != "invalid_request" {
		t.Fatalf("非法探测应回 400 invalid_request：%d %s", rec.Code, rec.Body.String())
	}
}

func TestDriftHTTPWarningsField(t *testing.T) {
	mux := newStateMux(t)
	desired := `{"cdn_domains":[{"domain":"code.cloud.quanttide.com","origin_bucket":"qtcloud-code-site","certificate":"*.cloud.quanttide.com","certificate_expires_at":"2027-01-10T00:00:00Z","state":"online"}]}`
	if rec := doState(t, mux, http.MethodPut, "/desired", desired); rec.Code != http.StatusOK {
		t.Fatalf("PUT /desired = %d：%s", rec.Code, rec.Body.String())
	}
	observed := `{"cdn_domains":[{"domain":"code.cloud.quanttide.com","origin_bucket":"qtcloud-code-site","certificate":"*.cloud.quanttide.com","certificate_expires_at":"2027-01-10T00:00:00Z","state":"online"}],"collected_by":"hermes"}`
	if rec := doState(t, mux, http.MethodPut, "/observed", observed); rec.Code != http.StatusOK {
		t.Fatalf("PUT /observed = %d：%s", rec.Code, rec.Body.String())
	}

	rec := doState(t, mux, http.MethodGet, "/observed", "")
	if !strings.Contains(rec.Body.String(), `"collected_by":"hermes"`) {
		t.Fatalf("GET /observed 未回声采集元数据：%s", rec.Body.String())
	}

	rec = doState(t, mux, http.MethodGet, "/drift", "")
	if rec.Code != http.StatusOK {
		t.Fatalf("GET /drift = %d", rec.Code)
	}
	if !strings.Contains(rec.Body.String(), `"warnings":`) || !strings.Contains(rec.Body.String(), `"warnings":`) {
		t.Fatalf("drift 响应缺 warnings：%s", rec.Body.String())
	}
}
