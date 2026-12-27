package state

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strings"
	"time"

	"github.com/quanttide/quanttide-core-toolkit/packages/go/pkg/httpx"
	"github.com/quanttide/quanttide-core-toolkit/packages/go/pkg/storage"

	"github.com/quanttide/qtcloud-infra/provider/internal/cdn"
	"github.com/quanttide/qtcloud-infra/provider/internal/gateway"
	"github.com/quanttide/qtcloud-infra/provider/internal/probe"
)

// Register 在 mux 上挂载状态路由（路径直挂，不带 /api 前缀）：
//
//	GET   /desired             读取期望状态
//	PUT   /desired             幂等整份替换期望状态
//	GET   /observed            读取最近观测快照
//	PUT   /observed            幂等整份替换观测快照（cli / CI / agent 上报）
//	GET   /drift               desired 与最近观测的漂移
//	GET   /routes              列出期望路由（?service= 过滤；跨仓路由单一来源）
//	GET   /changes             列出变更记录（?status=&kind=&resource= 过滤）
//	PATCH /changes/{id}        回写执行结果
//	GET   /probes              读取最近一次探测快照
//	PUT   /probes              幂等整份替换探测快照（非 200 进 drift 的 warnings）
func (s *Service) Register(mux *http.ServeMux) {
	mux.HandleFunc("GET /desired", s.handleGetDesired)
	mux.HandleFunc("PUT /desired", s.handlePutDesired)
	mux.HandleFunc("GET /observed", s.handleGetObserved)
	mux.HandleFunc("PUT /observed", s.handlePutObserved)
	mux.HandleFunc("GET /drift", s.handleGetDrift)
	mux.HandleFunc("GET /routes", s.handleListRoutes)
	mux.HandleFunc("GET /changes", s.handleListChanges)
	mux.HandleFunc("PATCH /changes/{id}", s.handlePatchChange)
	mux.HandleFunc("GET /probes", s.handleGetProbes)
	mux.HandleFunc("PUT /probes", s.handlePutProbes)
}

type desiredRequest struct {
	Routes     []gateway.Route `json:"routes"`
	CDNDomains []cdn.Domain    `json:"cdn_domains"`
}

type desiredResponse struct {
	Routes     []gateway.Route `json:"routes"`
	CDNDomains []cdn.Domain    `json:"cdn_domains"`
	UpdatedAt  time.Time       `json:"updated_at"`
}

type observedRequest struct {
	Routes      []gateway.ObservedRoute `json:"routes"`
	CDNDomains  []cdn.Domain            `json:"cdn_domains"`
	CollectedAt *time.Time              `json:"collected_at"`
	CollectedBy string                  `json:"collected_by"`
	Source      string                  `json:"source"`
}

type observedResponse struct {
	Routes      []gateway.ObservedRoute `json:"routes"`
	CDNDomains  []cdn.Domain            `json:"cdn_domains"`
	ObservedAt  time.Time               `json:"observed_at"`
	CollectedAt time.Time               `json:"collected_at"`
	CollectedBy string                  `json:"collected_by,omitempty"`
	Source      string                  `json:"source,omitempty"`
}

type probesRequest struct {
	Probes      []probe.Probe `json:"probes"`
	CollectedBy string        `json:"collected_by"`
	Source      string        `json:"source"`
}

type probesResponse struct {
	Probes      []probe.Probe `json:"probes"`
	ReportedAt  time.Time     `json:"reported_at"`
	CollectedAt time.Time     `json:"collected_at"`
	CollectedBy string        `json:"collected_by,omitempty"`
	Source      string        `json:"source,omitempty"`
}

type driftSummary struct {
	Routes     int `json:"routes"`
	CDNDomains int `json:"cdn_domains"`
	Warnings   int `json:"warnings"`
}

type driftResponse struct {
	DesiredUpdatedAt time.Time           `json:"desired_updated_at"`
	ObservedAt       time.Time           `json:"observed_at"`
	Routes           []gateway.DriftItem `json:"routes"`
	CDNDomains       []cdn.DriftItem     `json:"cdn_domains"`
	Warnings         []Warning           `json:"warnings"`
	Summary          driftSummary        `json:"summary"`
}

type patchChangeRequest struct {
	Status     *string `json:"status"`
	Result     *string `json:"result"`
	ReportedBy *string `json:"reported_by"`
}

func (s *Service) handleGetDesired(w http.ResponseWriter, _ *http.Request) {
	st, err := s.Desired()
	if err != nil {
		writeServiceError(w, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, desiredResponse{
		Routes:     st.Routes,
		CDNDomains: st.CDNDomains,
		UpdatedAt:  st.UpdatedAt,
	})
}

func (s *Service) handlePutDesired(w http.ResponseWriter, r *http.Request) {
	var req desiredRequest
	if !decodeJSON(w, r, &req) {
		return
	}
	st, err := s.PutDesired(DesiredInput{Routes: req.Routes, CDNDomains: req.CDNDomains})
	if err != nil {
		writeServiceError(w, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, desiredResponse{
		Routes:     st.Routes,
		CDNDomains: st.CDNDomains,
		UpdatedAt:  st.UpdatedAt,
	})
}

func (s *Service) handleGetObserved(w http.ResponseWriter, _ *http.Request) {
	st, err := s.Observed()
	if err != nil {
		writeServiceError(w, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, observedResponse{
		Routes:      st.Routes,
		CDNDomains:  st.CDNDomains,
		ObservedAt:  st.ObservedAt,
		CollectedAt: st.CollectedAt,
		CollectedBy: st.CollectedBy,
		Source:      st.Source,
	})
}

func (s *Service) handlePutObserved(w http.ResponseWriter, r *http.Request) {
	var req observedRequest
	if !decodeJSON(w, r, &req) {
		return
	}
	st, err := s.PutObserved(ObservedInput{
		Routes:      req.Routes,
		CDNDomains:  req.CDNDomains,
		CollectedAt: req.CollectedAt,
		CollectedBy: req.CollectedBy,
		Source:      req.Source,
	})
	if err != nil {
		writeServiceError(w, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, observedResponse{
		Routes:      st.Routes,
		CDNDomains:  st.CDNDomains,
		ObservedAt:  st.ObservedAt,
		CollectedAt: st.CollectedAt,
		CollectedBy: st.CollectedBy,
		Source:      st.Source,
	})
}

func (s *Service) handleGetProbes(w http.ResponseWriter, _ *http.Request) {
	st, err := s.Probes()
	if err != nil {
		writeServiceError(w, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, probesResponse{
		Probes:      st.Probes,
		ReportedAt:  st.ReportedAt,
		CollectedAt: st.CollectedAt,
		CollectedBy: st.CollectedBy,
		Source:      st.Source,
	})
}

func (s *Service) handlePutProbes(w http.ResponseWriter, r *http.Request) {
	var req probesRequest
	if !decodeJSON(w, r, &req) {
		return
	}
	st, err := s.PutProbes(ProbeInput{
		Probes:      req.Probes,
		CollectedBy: req.CollectedBy,
		Source:      req.Source,
	})
	if err != nil {
		writeServiceError(w, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, probesResponse{
		Probes:      st.Probes,
		ReportedAt:  st.ReportedAt,
		CollectedAt: st.CollectedAt,
		CollectedBy: st.CollectedBy,
		Source:      st.Source,
	})
}

func (s *Service) handleGetDrift(w http.ResponseWriter, _ *http.Request) {
	st, err := s.Drift()
	if err != nil {
		writeServiceError(w, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, driftResponse{
		DesiredUpdatedAt: st.DesiredUpdatedAt,
		ObservedAt:       st.ObservedAt,
		Routes:           st.Routes,
		CDNDomains:       st.CDNDomains,
		Warnings:         st.Warnings,
		Summary: driftSummary{
			Routes:     len(st.Routes),
			CDNDomains: len(st.CDNDomains),
			Warnings:   len(st.Warnings),
		},
	})
}

func (s *Service) handleListRoutes(w http.ResponseWriter, r *http.Request) {
	routes, err := s.Routes(r.URL.Query().Get("service"))
	if err != nil {
		writeServiceError(w, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, routes)
}

func (s *Service) handleListChanges(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	items, err := s.Changes(ChangeFilter{
		Status:   q.Get("status"),
		Kind:     q.Get("kind"),
		Resource: q.Get("resource"),
	})
	if err != nil {
		writeServiceError(w, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, items)
}

func (s *Service) handlePatchChange(w http.ResponseWriter, r *http.Request) {
	var req patchChangeRequest
	if !decodeJSON(w, r, &req) {
		return
	}
	updated, err := s.PatchChange(r.PathValue("id"), PatchChangeInput{
		Status:     req.Status,
		Result:     req.Result,
		ReportedBy: req.ReportedBy,
	})
	if err != nil {
		if errors.Is(err, storage.ErrNotFound) {
			writeError(w, http.StatusNotFound, "not_found", "变更记录不存在")
			return
		}
		writeServiceError(w, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, updated)
}

// decodeJSON 读取并解码 JSON 请求体（拒绝未知字段，限制 1 MiB）。
func decodeJSON(w http.ResponseWriter, r *http.Request, v any) bool {
	dec := json.NewDecoder(io.LimitReader(r.Body, 1<<20))
	dec.DisallowUnknownFields()
	if err := dec.Decode(v); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_request", "请求体不是合法 JSON")
		return false
	}
	return true
}

func writeError(w http.ResponseWriter, status int, code, message string) {
	httpx.WriteError(w, httpx.Nested, status, code, message)
}

func writeServiceError(w http.ResponseWriter, err error) {
	var ve *ValidationError
	switch {
	case errors.As(err, &ve):
		writeError(w, http.StatusBadRequest, "invalid_request", ve.Message)
	case errors.Is(err, ErrDesiredNotFound):
		writeError(w, http.StatusNotFound, "not_found", "尚未写入期望状态（PUT /desired）")
	case errors.Is(err, ErrObservedNotFound):
		writeError(w, http.StatusNotFound, "not_found", "尚未上报观测快照（PUT /observed）")
	case errors.Is(err, ErrProbesNotFound):
		writeError(w, http.StatusNotFound, "not_found", "尚未上报探测快照（PUT /probes）")
	case errors.Is(err, storage.ErrNotFound):
		writeError(w, http.StatusNotFound, "not_found", "记录不存在")
	default:
		msg := err.Error()
		if strings.TrimSpace(msg) == "" {
			msg = "内部错误"
		}
		writeError(w, http.StatusInternalServerError, "internal_error", msg)
	}
}
