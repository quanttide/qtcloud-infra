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
)

const (
	CollectionDesiredRoutes   = gateway.CollectionDesiredRoutes
	CollectionObservedRoutes  = gateway.CollectionObservedRoutes
	CollectionDesiredDomains  = cdn.CollectionDesiredDomains
	CollectionObservedDomains = cdn.CollectionObservedDomains
	CollectionChanges         = change.Collection
	CollectionMeta            = "infra_meta"
)

const (
	metaDesired  = "desired"
	metaObserved = "observed"
)

// 状态不存在。
var (
	ErrDesiredNotFound  = errors.New("desired not found")
	ErrObservedNotFound = errors.New("observed not found")
)

// ValidationError 是业务校验失败（对外 400 invalid_request）。
type ValidationError struct{ Message string }

func (e *ValidationError) Error() string { return e.Message }

func invalidf(format string, args ...any) error {
	return &ValidationError{Message: fmt.Sprintf(format, args...)}
}

type meta struct {
	ID string    `json:"id"`
	At time.Time `json:"at"`
}

// Service 持有 desired / observed / changes 的读写与校验。
type Service struct {
	desiredRoutes   *repo.Collection[gateway.Route]
	desiredDomains  *repo.Collection[cdn.Domain]
	observedRoutes  *repo.Collection[gateway.ObservedRoute]
	observedDomains *repo.Collection[cdn.Domain]
	changes         *repo.Collection[change.Change]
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
		meta:            repo.NewCollection[meta](st, CollectionMeta),
		now:             func() time.Time { return time.Now().UTC() },
	}
}

// DesiredInput 是 PUT /desired 的输入。
type DesiredInput struct {
	Routes     []gateway.Route
	CDNDomains []cdn.Domain
}

// ObservedInput 是 PUT /observed 的输入。
type ObservedInput struct {
	Routes     []gateway.ObservedRoute
	CDNDomains []cdn.Domain
}

// DesiredState 是 desired 的聚合视图。
type DesiredState struct {
	Routes     []gateway.Route
	CDNDomains []cdn.Domain
	UpdatedAt  time.Time
}

// ObservedState 是 observed 的聚合视图。
type ObservedState struct {
	Routes     []gateway.ObservedRoute
	CDNDomains []cdn.Domain
	ObservedAt time.Time
}

// DriftState 是 desired 与最近观测的差异视图。
type DriftState struct {
	DesiredUpdatedAt time.Time
	ObservedAt       time.Time
	Routes           []gateway.DriftItem
	CDNDomains       []cdn.DriftItem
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
	at, err := s.readMeta(metaObserved)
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
	return &ObservedState{
		Routes:     sortedObservedRoutes(routes),
		CDNDomains: sortedDomains(domains),
		ObservedAt: at,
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
	if err := s.writeMeta(metaObserved, now); err != nil {
		return nil, err
	}
	return &ObservedState{
		Routes:     sortObservedRouteValues(routes),
		CDNDomains: sortDomainValues(domains),
		ObservedAt: now,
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

	return &DriftState{
		DesiredUpdatedAt: desiredAt,
		ObservedAt:       observedAt,
		Routes:           gateway.Drift(derefRoutes(desiredRoutes), derefObservedRoutes(observedRoutes)),
		CDNDomains:       cdn.Drift(derefDomains(desiredDomains), derefDomains(observedDomains)),
	}, nil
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
	m, err := s.meta.Get(id)
	if err != nil {
		return time.Time{}, err
	}
	return m.At, nil
}

func (s *Service) writeMeta(id string, at time.Time) error {
	return s.meta.Put(id, &meta{ID: id, At: at})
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
