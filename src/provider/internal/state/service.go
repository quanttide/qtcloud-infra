// Package state 是 provider 的核心服务：按资源标识持久化 desired / observed /
// changes，并计算 drift。
//
// 正本（desired）与观测（observed）都按资源标识存，不按版本锚定：
//   - 网关路由按 Route.ID 存（desired_gateway_routes / observed_gateway_routes）
//   - CDN 域名按域名存（desired_cdn_domains / observed_cdn_domains）
//
// 本服务不调用阿里云云 API（网关 / CDN）：期望由人/工具写入，观测由 cli / CI / agent 上报。
package state

import (
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/quanttide/quanttide-core-toolkit/packages/go/pkg/repo"
	"github.com/quanttide/quanttide-core-toolkit/packages/go/pkg/storage"

	"github.com/quanttide/qtcloud-infra/provider/internal/cdn"
	"github.com/quanttide/qtcloud-infra/provider/internal/change"
	"github.com/quanttide/qtcloud-infra/provider/internal/gateway"
	"github.com/quanttide/qtcloud-infra/provider/internal/probe"
)

const (
	CollectionDesiredRoutes   = gateway.CollectionDesiredRoutes
	CollectionObservedRoutes  = gateway.CollectionObservedRoutes
	CollectionDesiredDomains  = cdn.CollectionDesiredDomains
	CollectionObservedDomains = cdn.CollectionObservedDomains
	CollectionChanges         = change.Collection
	CollectionProbes          = probe.Collection
	CollectionMeta            = "infra_meta"
)

const (
	metaDesired  = "desired"
	metaObserved = "observed"
	metaProbes   = "probes"
)

// 状态不存在。
var (
	ErrDesiredNotFound  = errors.New("desired not found")
	ErrObservedNotFound = errors.New("observed not found")
	ErrProbesNotFound   = errors.New("probes not found")
)

// ValidationError 是业务校验失败（对外 400 invalid_request）。
type ValidationError struct{ Message string }

func (e *ValidationError) Error() string { return e.Message }

func invalidf(format string, args ...any) error {
	return &ValidationError{Message: fmt.Sprintf(format, args...)}
}

// meta 是每一侧快照的元记录：写下来的时刻，加上上报人写的「什么时候采的、谁采的、哪来的」。
// 没有采集元数据时只能看「最近一次上报」，判不出这份现状是不是几天前的旧账。
type meta struct {
	ID          string     `json:"id"`
	At          time.Time  `json:"at"`
	CollectedAt *time.Time `json:"collected_at,omitempty"`
	CollectedBy string     `json:"collected_by,omitempty"`
	Source      string     `json:"source,omitempty"`
}

// Service 持有 desired / observed / changes 的读写与校验。
type Service struct {
	desiredRoutes   *repo.Collection[gateway.Route]
	desiredDomains  *repo.Collection[cdn.Domain]
	observedRoutes  *repo.Collection[gateway.ObservedRoute]
	observedDomains *repo.Collection[cdn.Domain]
	changes         *repo.Collection[change.Change]
	probes          *repo.Collection[probe.Probe]
	meta            *repo.Collection[meta]

	mu  sync.Mutex
	now func() time.Time
}

// NewService 构造服务；存储走 quanttide-core storage。
func NewService(st storage.Storage) *Service {
	return &Service{
		desiredRoutes:   repo.NewCollection[gateway.Route](st, CollectionDesiredRoutes),
		desiredDomains:  repo.NewCollection[cdn.Domain](st, CollectionDesiredDomains),
		observedRoutes:  repo.NewCollection[gateway.ObservedRoute](st, CollectionObservedRoutes),
		observedDomains: repo.NewCollection[cdn.Domain](st, CollectionObservedDomains),
		changes:         repo.NewCollection[change.Change](st, CollectionChanges),
		probes:          repo.NewCollection[probe.Probe](st, CollectionProbes),
		meta:            repo.NewCollection[meta](st, CollectionMeta),
		now:             func() time.Time { return time.Now().UTC() },
	}
}

// DesiredInput 是 PUT /desired 的输入。
type DesiredInput struct {
	Routes     []gateway.Route
	CDNDomains []cdn.Domain
}

// ObservedInput 是 PUT /observed 的输入；采集元数据可省，省了就按上报时刻算。
type ObservedInput struct {
	Routes      []gateway.ObservedRoute
	CDNDomains  []cdn.Domain
	CollectedAt *time.Time
	CollectedBy string
	Source      string
}

// DesiredState 是 desired 的聚合视图。
type DesiredState struct {
	Routes     []gateway.Route
	CDNDomains []cdn.Domain
	UpdatedAt  time.Time
}

// ObservedState 是 observed 的聚合视图。
type ObservedState struct {
	Routes      []gateway.ObservedRoute
	CDNDomains  []cdn.Domain
	ObservedAt  time.Time
	CollectedAt time.Time
	CollectedBy string
	Source      string
}

// DriftState 是 desired 与最近观测的差异视图，外加到期与健康两类提醒。
type DriftState struct {
	DesiredUpdatedAt time.Time
	ObservedAt       time.Time
	Routes           []gateway.DriftItem
	CDNDomains       []cdn.DriftItem
	Warnings         []Warning
}

// Warning 是到期与健康类的提醒：它不是「声明与现网不一致」的差异，是随时钟或探测变的事实。
type Warning struct {
	Kind       string `json:"kind"`
	ResourceID string `json:"resource_id"`
	Message    string `json:"message"`
	ExpiresAt  string `json:"expires_at,omitempty"`
	DaysLeft   *int   `json:"days_left,omitempty"`
}

const (
	// WarningCertificateExpiring 是证书到期提醒（不足 CertificateWarnDays 天，或已过期）。
	WarningCertificateExpiring = "certificate_expiring"
	// WarningProbeUnhealthy 是探测非 200。
	WarningProbeUnhealthy = "probe_unhealthy"
	// CertificateWarnDays 是证书到期提前多少天开始报。
	CertificateWarnDays = 60
)

// ProbeInput 是 PUT /probes 的输入。
type ProbeInput struct {
	Probes      []probe.Probe
	CollectedBy string
	Source      string
}

// ProbeState 是探测快照的聚合视图。
type ProbeState struct {
	Probes      []probe.Probe
	ReportedAt  time.Time
	CollectedAt time.Time
	CollectedBy string
	Source      string
}

// ChangeFilter 是 GET /changes 的过滤条件。
type ChangeFilter struct {
	Status   string
	Kind     string
	Resource string
}

// PatchChangeInput 是 PATCH /changes/{id} 的输入；字段按需提供。
type PatchChangeInput struct {
	Status     *string
	Result     *string
	ReportedBy *string
}

// Desired 读取整份期望状态；未写入返回 ErrDesiredNotFound。
func (s *Service) Desired() (*DesiredState, error) {
	at, err := s.readMeta(metaDesired)
	if errors.Is(err, storage.ErrNotFound) {
		return nil, ErrDesiredNotFound
	}
	if err != nil {
		return nil, err
	}
	routes, err := s.desiredRoutes.List()
	if err != nil {
		return nil, err
	}
	domains, err := s.desiredDomains.List()
	if err != nil {
		return nil, err
	}
	return &DesiredState{
		Routes:     sortedRoutes(routes),
		CDNDomains: sortedDomains(domains),
		UpdatedAt:  at,
	}, nil
}

// PutDesired 幂等整份替换期望状态：校验 → 按资源标识落库 → 记录期望变更。
//
// 与当前期望内容一致时不改 updated_at、不新增变更记录。
func (s *Service) PutDesired(in DesiredInput) (*DesiredState, error) {
	routes := gateway.NormalizeRoutes(in.Routes)
	domains := cdn.NormalizeDomains(in.CDNDomains)

	s.mu.Lock()
	defer s.mu.Unlock()

	observed, err := s.observedRoutes.List()
	if err != nil {
		return nil, err
	}
	observedRoutes := make([]gateway.ObservedRoute, len(observed))
	for i := range observed {
		observedRoutes[i] = *observed[i]
	}
	if err := gateway.ValidateDesired(routes, observedRoutes); err != nil {
		return nil, &ValidationError{Message: err.Error()}
	}
	if err := cdn.ValidateDomains(domains); err != nil {
		return nil, &ValidationError{Message: err.Error()}
	}

	prevRoutes, err := s.desiredRoutes.List()
	if err != nil {
		return nil, err
	}
	prevDomains, err := s.desiredDomains.List()
	if err != nil {
		return nil, err
	}

	metaAt, metaErr := s.readMeta(metaDesired)
	hasMeta := metaErr == nil
	if metaErr != nil && !errors.Is(metaErr, storage.ErrNotFound) {
		return nil, metaErr
	}

	now := s.now()
	changes := diffRouteChanges(prevRoutes, routes, now)
	changes = append(changes, diffDomainChanges(prevDomains, domains, now)...)

	if len(changes) == 0 && hasMeta {
		return &DesiredState{
			Routes:     sortRouteValues(routes),
			CDNDomains: sortDomainValues(domains),
			UpdatedAt:  metaAt,
		}, nil
	}

	if err := replaceCollection(s.desiredRoutes, routes, func(r gateway.Route) string { return r.ID }); err != nil {
		return nil, err
	}
	if err := replaceCollection(s.desiredDomains, domains, func(d cdn.Domain) string { return d.Domain }); err != nil {
		return nil, err
	}
	if err := s.writeMeta(metaDesired, now); err != nil {
		return nil, err
	}
	for i := range changes {
		if _, err := s.changes.Create(&changes[i]); err != nil {
			return nil, err
		}
	}

	return &DesiredState{
		Routes:     sortRouteValues(routes),
		CDNDomains: sortDomainValues(domains),
		UpdatedAt:  now,
	}, nil
}

// Observed 读取最近一次上报的观测快照；未上报返回 ErrObservedNotFound。
func (s *Service) Observed() (*ObservedState, error) {
	record, err := s.readMetaRecord(metaObserved)
	if errors.Is(err, storage.ErrNotFound) {
		return nil, ErrObservedNotFound
	}
	if err != nil {
		return nil, err
	}
	routes, err := s.observedRoutes.List()
	if err != nil {
		return nil, err
	}
	domains, err := s.observedDomains.List()
	if err != nil {
		return nil, err
	}
	collectedAt := record.At
	if record.CollectedAt != nil {
		collectedAt = *record.CollectedAt
	}
	return &ObservedState{
		Routes:      sortedObservedRoutes(routes),
		CDNDomains:  sortedDomains(domains),
		ObservedAt:  record.At,
		CollectedAt: collectedAt,
		CollectedBy: record.CollectedBy,
		Source:      record.Source,
	}, nil
}

// PutObserved 幂等整份替换观测快照（cli / CI / agent 上报）。
func (s *Service) PutObserved(in ObservedInput) (*ObservedState, error) {
	routes := gateway.NormalizeObservedRoutes(in.Routes)
	plain := make([]gateway.Route, len(routes))
	for i := range routes {
		plain[i] = routes[i].Route
	}
	if err := gateway.ValidateList(plain); err != nil {
		return nil, &ValidationError{Message: err.Error()}
	}
	domains := cdn.NormalizeDomains(in.CDNDomains)
	if err := cdn.ValidateDomains(domains); err != nil {
		return nil, &ValidationError{Message: err.Error()}
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	if err := replaceCollection(s.observedRoutes, routes,
		func(r gateway.ObservedRoute) string { return r.ID }); err != nil {
		return nil, err
	}
	if err := replaceCollection(s.observedDomains, domains,
		func(d cdn.Domain) string { return d.Domain }); err != nil {
		return nil, err
	}
	now := s.now()
	collectedAt := now
	if in.CollectedAt != nil {
		collectedAt = in.CollectedAt.UTC()
	}
	record := &meta{
		ID:          metaObserved,
		At:          now,
		CollectedAt: &collectedAt,
		CollectedBy: strings.TrimSpace(in.CollectedBy),
		Source:      strings.TrimSpace(in.Source),
	}
	if err := s.writeMetaRecord(record); err != nil {
		return nil, err
	}
	return &ObservedState{
		Routes:      sortObservedRouteValues(routes),
		CDNDomains:  sortDomainValues(domains),
		ObservedAt:  now,
		CollectedAt: collectedAt,
		CollectedBy: record.CollectedBy,
		Source:      record.Source,
	}, nil
}

// Drift 计算 desired 与最近观测的差异；任一未就绪返回对应哨兵错误。
func (s *Service) Drift() (*DriftState, error) {
	desiredAt, err := s.readMeta(metaDesired)
	if errors.Is(err, storage.ErrNotFound) {
		return nil, ErrDesiredNotFound
	}
	if err != nil {
		return nil, err
	}
	observedAt, err := s.readMeta(metaObserved)
	if errors.Is(err, storage.ErrNotFound) {
		return nil, ErrObservedNotFound
	}
	if err != nil {
		return nil, err
	}

	desiredRoutes, err := s.desiredRoutes.List()
	if err != nil {
		return nil, err
	}
	observedRoutes, err := s.observedRoutes.List()
	if err != nil {
		return nil, err
	}
	desiredDomains, err := s.desiredDomains.List()
	if err != nil {
		return nil, err
	}
	observedDomains, err := s.observedDomains.List()
	if err != nil {
		return nil, err
	}

	warnings := certificateWarnings(derefDomains(observedDomains), s.now())
	items, err := s.probes.List()
	if err != nil {
		return nil, err
	}
	probeValues := make([]probe.Probe, 0, len(items))
	for _, p := range items {
		probeValues = append(probeValues, *p)
	}
	warnings = append(warnings, probeWarnings(probeValues)...)
	sort.Slice(warnings, func(i, j int) bool {
		if warnings[i].Kind != warnings[j].Kind {
			return warnings[i].Kind < warnings[j].Kind
		}
		return warnings[i].ResourceID < warnings[j].ResourceID
	})

	return &DriftState{
		DesiredUpdatedAt: desiredAt,
		ObservedAt:       observedAt,
		Routes:           gateway.Drift(derefRoutes(desiredRoutes), derefObservedRoutes(observedRoutes)),
		CDNDomains:       cdn.Drift(derefDomains(desiredDomains), derefDomains(observedDomains)),
		Warnings:         warnings,
	}, nil
}

// Probes 读取最近一次上报的探测快照；未上报返回 ErrProbesNotFound。
func (s *Service) Probes() (*ProbeState, error) {
	record, err := s.readMetaRecord(metaProbes)
	if errors.Is(err, storage.ErrNotFound) {
		return nil, ErrProbesNotFound
	}
	if err != nil {
		return nil, err
	}
	items, err := s.probes.List()
	if err != nil {
		return nil, err
	}
	out := make([]probe.Probe, 0, len(items))
	for _, item := range items {
		out = append(out, *item)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].ID < out[j].ID })
	collectedAt := record.At
	if record.CollectedAt != nil {
		collectedAt = *record.CollectedAt
	}
	return &ProbeState{
		Probes:      out,
		ReportedAt:  record.At,
		CollectedAt: collectedAt,
		CollectedBy: record.CollectedBy,
		Source:      record.Source,
	}, nil
}

// PutProbes 幂等整份替换探测快照。
func (s *Service) PutProbes(in ProbeInput) (*ProbeState, error) {
	probes := probe.NormalizeProbes(in.Probes)
	if err := probe.ValidateList(probes); err != nil {
		return nil, &ValidationError{Message: err.Error()}
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	if err := replaceCollection(s.probes, probes, func(p probe.Probe) string { return p.ID }); err != nil {
		return nil, err
	}
	now := s.now()
	record := &meta{
		ID:          metaProbes,
		At:          now,
		CollectedAt: &now,
		CollectedBy: strings.TrimSpace(in.CollectedBy),
		Source:      strings.TrimSpace(in.Source),
	}
	if err := s.writeMetaRecord(record); err != nil {
		return nil, err
	}
	return &ProbeState{
		Probes:      probes,
		ReportedAt:  now,
		CollectedAt: now,
		CollectedBy: record.CollectedBy,
		Source:      record.Source,
	}, nil
}

// certificateWarnings 把「距到期不足 CertificateWarnDays 天」的域名挑出来。
func certificateWarnings(domains []cdn.Domain, now time.Time) []Warning {
	out := make([]Warning, 0)
	for _, d := range domains {
		if d.CertificateExpiresAt == "" {
			continue
		}
		expires, err := time.Parse(time.RFC3339, d.CertificateExpiresAt)
		if err != nil {
			continue
		}
		if expires.Sub(now) >= time.Duration(CertificateWarnDays)*24*time.Hour {
			continue
		}
		days := int(expires.Sub(now).Hours() / 24)
		message := fmt.Sprintf("证书 %s 将在 %d 天后到期（%s）", d.Certificate, days, d.CertificateExpiresAt)
		if days < 0 {
			message = fmt.Sprintf("证书 %s 已过期 %d 天（%s）", d.Certificate, -days, d.CertificateExpiresAt)
		}
		left := days
		out = append(out, Warning{
			Kind:       WarningCertificateExpiring,
			ResourceID: d.Domain,
			Message:    message,
			ExpiresAt:  d.CertificateExpiresAt,
			DaysLeft:   &left,
		})
	}
	return out
}

// probeWarnings 把非 200 的探测挑出来。
func probeWarnings(probes []probe.Probe) []Warning {
	out := make([]Warning, 0)
	for _, p := range probes {
		if p.Status == 200 {
			continue
		}
		out = append(out, Warning{
			Kind:       WarningProbeUnhealthy,
			ResourceID: p.ID,
			Message:    fmt.Sprintf("HTTP %d", p.Status),
		})
	}
	return out
}

// Routes 列出期望网关路由，可按 service 过滤（跨仓路由单一来源的读取入口）。
func (s *Service) Routes(service string) ([]gateway.Route, error) {
	service = strings.TrimSpace(service)
	items, err := s.desiredRoutes.List()
	if err != nil {
		return nil, err
	}
	out := make([]gateway.Route, 0, len(items))
	for _, r := range items {
		if service != "" && r.Service != service {
			continue
		}
		out = append(out, *r)
	}
	sort.Slice(out, func(i, j int) bool {
		a, b := out[i], out[j]
		if a.Service != b.Service {
			return a.Service < b.Service
		}
		if a.GatewayGroup != b.GatewayGroup {
			return a.GatewayGroup < b.GatewayGroup
		}
		if a.Path != b.Path {
			return a.Path < b.Path
		}
		if a.Method != b.Method {
			return a.Method < b.Method
		}
		return a.ID < b.ID
	})
	return out, nil
}

// Changes 列出变更记录，支持按 status / kind / resource 过滤；按创建时间倒序。
func (s *Service) Changes(f ChangeFilter) ([]change.Change, error) {
	f.Status = strings.ToLower(strings.TrimSpace(f.Status))
	f.Kind = strings.ToLower(strings.TrimSpace(f.Kind))
	f.Resource = strings.TrimSpace(f.Resource)
	if f.Status != "" && !change.ValidStatus(f.Status) {
		return nil, invalidf("status 过滤值不合法：%q（允许 pending / applied / failed）", f.Status)
	}
	if f.Kind != "" && !change.ValidKind(f.Kind) {
		return nil, invalidf("kind 过滤值不合法：%q（允许 gateway_route / cdn_domain）", f.Kind)
	}

	items, err := s.changes.List()
	if err != nil {
		return nil, err
	}
	out := make([]change.Change, 0, len(items))
	for _, c := range items {
		if f.Status != "" && c.Status != f.Status {
			continue
		}
		if f.Kind != "" && c.Kind != f.Kind {
			continue
		}
		if f.Resource != "" && c.ResourceID != f.Resource {
			continue
		}
		out = append(out, *c)
	}
	sort.Slice(out, func(i, j int) bool {
		if !out[i].CreatedAt.Equal(out[j].CreatedAt) {
			return out[i].CreatedAt.After(out[j].CreatedAt)
		}
		return out[i].ID > out[j].ID
	})
	return out, nil
}

// PatchChange 回写执行结果；记录不存在走 storage.ErrNotFound。
func (s *Service) PatchChange(id string, in PatchChangeInput) (*change.Change, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	ch, err := s.changes.Get(id)
	if err != nil {
		return nil, err
	}
	if in.Status != nil {
		st := strings.ToLower(strings.TrimSpace(*in.Status))
		if !change.ValidStatus(st) {
			return nil, invalidf("status 不合法：%q（允许 pending / applied / failed）", *in.Status)
		}
		ch.Status = st
	}
	if in.Result != nil {
		ch.Result = strings.TrimSpace(*in.Result)
	}
	if in.ReportedBy != nil {
		ch.ReportedBy = strings.TrimSpace(*in.ReportedBy)
	}
	ch.UpdatedAt = s.now()
	updated, err := s.changes.Update(id, ch)
	if err != nil {
		return nil, err
	}
	return updated, nil
}

func (s *Service) readMeta(id string) (time.Time, error) {
	m, err := s.readMetaRecord(id)
	if err != nil {
		return time.Time{}, err
	}
	return m.At, nil
}

// readMetaRecord 读整条元记录（时间 + 采集元数据）。
func (s *Service) readMetaRecord(id string) (*meta, error) {
	return s.meta.Get(id)
}

func (s *Service) writeMeta(id string, at time.Time) error {
	return s.writeMetaRecord(&meta{ID: id, At: at})
}

func (s *Service) writeMetaRecord(m *meta) error {
	return s.meta.Put(m.ID, m)
}

// replaceCollection 按资源标识整份替换集合：wanted 内的写入，多余删除。
func replaceCollection[T any](c *repo.Collection[T], items []T, key func(T) string) error {
	existing, err := c.List()
	if err != nil {
		return err
	}
	wanted := make(map[string]bool, len(items))
	for i := range items {
		k := key(items[i])
		wanted[k] = true
		if err := c.Put(k, &items[i]); err != nil {
			return err
		}
	}
	for _, old := range existing {
		k := key(*old)
		if wanted[k] {
			continue
		}
		if err := c.Delete(k); err != nil {
			return err
		}
	}
	return nil
}

func diffRouteChanges(prev []*gateway.Route, next []gateway.Route, now time.Time) []change.Change {
	prevByID := make(map[string]gateway.Route, len(prev))
	for _, r := range prev {
		prevByID[r.ID] = *r
	}
	nextByID := make(map[string]gateway.Route, len(next))
	for _, r := range next {
		nextByID[r.ID] = r
	}
	ids := make([]string, 0, len(prevByID)+len(nextByID))
	for id := range prevByID {
		ids = append(ids, id)
	}
	for id := range nextByID {
		if _, ok := prevByID[id]; !ok {
			ids = append(ids, id)
		}
	}
	sort.Strings(ids)

	out := make([]change.Change, 0)
	for _, id := range ids {
		old, hasOld := prevByID[id]
		nw, hasNew := nextByID[id]
		switch {
		case !hasOld && hasNew:
			out = append(out, newChange(change.KindGatewayRoute, change.ActionCreate, id, nil, nil, nw, now))
		case hasOld && !hasNew:
			out = append(out, newChange(change.KindGatewayRoute, change.ActionDelete, id, nil, old, nil, now))
		case hasOld && hasNew:
			if fields := gateway.ChangedFields(old, nw); len(fields) > 0 {
				out = append(out, newChange(change.KindGatewayRoute, change.ActionUpdate, id, fields, old, nw, now))
			}
		}
	}
	return out
}

func diffDomainChanges(prev []*cdn.Domain, next []cdn.Domain, now time.Time) []change.Change {
	prevByDomain := make(map[string]cdn.Domain, len(prev))
	for _, d := range prev {
		prevByDomain[d.Domain] = *d
	}
	nextByDomain := make(map[string]cdn.Domain, len(next))
	for _, d := range next {
		nextByDomain[d.Domain] = d
	}
	names := make([]string, 0, len(prevByDomain)+len(nextByDomain))
	for name := range prevByDomain {
		names = append(names, name)
	}
	for name := range nextByDomain {
		if _, ok := prevByDomain[name]; !ok {
			names = append(names, name)
		}
	}
	sort.Strings(names)

	out := make([]change.Change, 0)
	for _, name := range names {
		old, hasOld := prevByDomain[name]
		nw, hasNew := nextByDomain[name]
		switch {
		case !hasOld && hasNew:
			out = append(out, newChange(change.KindCDNDomain, change.ActionCreate, name, nil, nil, nw, now))
		case hasOld && !hasNew:
			out = append(out, newChange(change.KindCDNDomain, change.ActionDelete, name, nil, old, nil, now))
		case hasOld && hasNew:
			if fields := cdn.ChangedFields(old, nw); len(fields) > 0 {
				out = append(out, newChange(change.KindCDNDomain, change.ActionUpdate, name, fields, old, nw, now))
			}
		}
	}
	return out
}

func newChange(kind, action, resourceID string, fields []string, before, after any, now time.Time) change.Change {
	ch := change.Change{
		Kind:       kind,
		ResourceID: resourceID,
		Action:     action,
		Fields:     fields,
		Status:     change.StatusPending,
		CreatedAt:  now,
		UpdatedAt:  now,
	}
	if before != nil {
		ch.Before = mustRawJSON(before)
	}
	if after != nil {
		ch.After = mustRawJSON(after)
	}
	return ch
}

func mustRawJSON(v any) json.RawMessage {
	b, err := json.Marshal(v)
	if err != nil {
		return nil
	}
	return b
}

func sortRouteValues(in []gateway.Route) []gateway.Route {
	out := make([]gateway.Route, len(in))
	copy(out, in)
	sort.Slice(out, func(i, j int) bool { return out[i].ID < out[j].ID })
	return out
}

func sortObservedRouteValues(in []gateway.ObservedRoute) []gateway.ObservedRoute {
	out := make([]gateway.ObservedRoute, len(in))
	copy(out, in)
	sort.Slice(out, func(i, j int) bool { return out[i].ID < out[j].ID })
	return out
}

func sortDomainValues(in []cdn.Domain) []cdn.Domain {
	out := make([]cdn.Domain, len(in))
	copy(out, in)
	sort.Slice(out, func(i, j int) bool { return out[i].Domain < out[j].Domain })
	return out
}

func sortedRoutes(in []*gateway.Route) []gateway.Route {
	out := make([]gateway.Route, 0, len(in))
	for _, r := range in {
		out = append(out, *r)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].ID < out[j].ID })
	return out
}

func sortedObservedRoutes(in []*gateway.ObservedRoute) []gateway.ObservedRoute {
	out := make([]gateway.ObservedRoute, 0, len(in))
	for _, r := range in {
		out = append(out, *r)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].ID < out[j].ID })
	return out
}

func sortedDomains(in []*cdn.Domain) []cdn.Domain {
	out := make([]cdn.Domain, 0, len(in))
	for _, d := range in {
		out = append(out, *d)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Domain < out[j].Domain })
	return out
}

func derefRoutes(in []*gateway.Route) []gateway.Route {
	out := make([]gateway.Route, 0, len(in))
	for _, r := range in {
		out = append(out, *r)
	}
	return out
}

func derefObservedRoutes(in []*gateway.ObservedRoute) []gateway.ObservedRoute {
	out := make([]gateway.ObservedRoute, 0, len(in))
	for _, r := range in {
		out = append(out, *r)
	}
	return out
}

func derefDomains(in []*cdn.Domain) []cdn.Domain {
	out := make([]cdn.Domain, 0, len(in))
	for _, d := range in {
		out = append(out, *d)
	}
	return out
}
