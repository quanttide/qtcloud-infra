// Package gateway 定义 API 网关路由的正本模型、静态校验与漂移计算。
//
// 路由按资源标识（Route.ID，如网关 API 名）存，不按版本锚定。
// 期望（desired）记录要交付的路由清单，由人/工具写入；观测（observed）记录来自
// 网关回读（cli / CI / agent 上报）。本包不调用任何阿里云 API。
package gateway

import (
	"fmt"
	"regexp"
	"sort"
	"strings"
)

// 路由在 storage 中的集合名（键：<集合>/<id>.json，id 即 Route.ID）。
const (
	CollectionDesiredRoutes  = "desired_gateway_routes"
	CollectionObservedRoutes = "observed_gateway_routes"
)

// Route 是网关路由的正本条目，字段对齐网关 API 定义：
// 网关分组 + 方法 + 路径 + 后端服务 + 鉴权 + 超时 + 可见性。
type Route struct {
	ID             string `json:"id"`
	Service        string `json:"service"`
	GatewayGroup   string `json:"gateway_group"`
	Method         string `json:"method"`
	Path           string `json:"path"`
	BackendService string `json:"backend_service"`
	AuthType       string `json:"auth_type"`
	Timeout        int    `json:"timeout"`
	Visibility     string `json:"visibility"`
	// Parameters 是网关路由上声明的请求参数（查询串或请求头）。传统网关默认丢弃未声明的参数，
	// 所以「声明了哪些参数」属于正本：少了它，参数被丢只能在线上撞见。
	Parameters []Parameter `json:"parameters,omitempty"`
}

// Parameter 是一条声明的请求参数。
type Parameter struct {
	Name     string `json:"name"`
	Location string `json:"location"`
	Required bool   `json:"required,omitempty"`
}

// 参数位置三选一：查询串、请求头、路径（路径参数已写在 path 里，这里可登记是否必填）。
var parameterLocations = map[string]bool{
	"QUERY": true, "HEAD": true, "PATH": true,
}

var parameterNamePattern = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9_.-]*$`)

// NormalizeParameters 规范化参数表：去空白、位置大写、按位置与名字排序（比较才稳定）。
func NormalizeParameters(in []Parameter) []Parameter {
	if len(in) == 0 {
		return nil
	}
	out := make([]Parameter, 0, len(in))
	seen := make(map[string]bool, len(in))
	for _, item := range in {
		name := strings.TrimSpace(item.Name)
		location := strings.ToUpper(strings.TrimSpace(item.Location))
		if name == "" || location == "" {
			continue
		}
		key := location + " " + name
		if seen[key] {
			continue
		}
		seen[key] = true
		out = append(out, Parameter{Name: name, Location: location, Required: item.Required})
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Location != out[j].Location {
			return out[i].Location < out[j].Location
		}
		return out[i].Name < out[j].Name
	})
	return out
}

// ParametersCanonical 把参数表渲染成稳定字符串，用于字段差异比较
// （如 `HEAD:Authorization,QUERY:codebase,QUERY:deliverable`）。
func ParametersCanonical(in []Parameter) string {
	parts := make([]string, 0, len(in))
	for _, item := range NormalizeParameters(in) {
		part := item.Location + ":" + item.Name
		if item.Required {
			part += "!"
		}
		parts = append(parts, part)
	}
	return strings.Join(parts, ",")
}

// ValidateParameters 校验参数表：名字合法、位置在三值内、同名同位置不重复。
func ValidateParameters(routeID string, in []Parameter) error {
	seen := make(map[string]bool, len(in))
	for _, item := range in {
		if !parameterNamePattern.MatchString(item.Name) {
			return fmt.Errorf("路由 %s 的参数名不合法：%q", routeID, item.Name)
		}
		if !parameterLocations[item.Location] {
			return fmt.Errorf("路由 %s 的参数 %s 的 location 不合法：%q（允许 QUERY / HEAD / PATH）",
				routeID, item.Name, item.Location)
		}
		key := item.Location + " " + item.Name
		if seen[key] {
			return fmt.Errorf("路由 %s 的参数重复：%s %s", routeID, item.Location, item.Name)
		}
		seen[key] = true
	}
	return nil
}

// ObservedRoute 是网关回读的一条路由；除正本字段外带发布状态。
type ObservedRoute struct {
	Route
	Deployed bool `json:"deployed"`
}

var (
	idPattern    = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._:()-]*$`)
	paramPattern = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]*$`)

	methods = map[string]bool{
		"GET": true, "POST": true, "PUT": true, "PATCH": true,
		"DELETE": true, "HEAD": true, "OPTIONS": true,
	}
	authTypes = map[string]bool{
		"anonymous": true, "app": true,
	}
	visibilities = map[string]bool{
		"public": true, "private": true,
	}
)

// Normalize 规范化字段（去空白、大小写），幂等。
func (r *Route) Normalize() {
	r.ID = strings.TrimSpace(r.ID)
	r.Service = strings.TrimSpace(r.Service)
	r.GatewayGroup = strings.TrimSpace(r.GatewayGroup)
	r.Method = strings.ToUpper(strings.TrimSpace(r.Method))
	r.Path = strings.TrimSpace(r.Path)
	r.BackendService = strings.TrimSpace(r.BackendService)
	r.AuthType = strings.ToLower(strings.TrimSpace(r.AuthType))
	r.Visibility = strings.ToLower(strings.TrimSpace(r.Visibility))
	r.Parameters = NormalizeParameters(r.Parameters)
}

// Normalize 规范化内嵌路由字段。
func (o *ObservedRoute) Normalize() {
	o.Route.Normalize()
}

// NormalizeRoutes 返回规范化后的副本。
func NormalizeRoutes(in []Route) []Route {
	out := make([]Route, len(in))
	for i := range in {
		out[i] = in[i]
		out[i].Normalize()
	}
	return out
}

// NormalizeObservedRoutes 返回规范化后的副本。
func NormalizeObservedRoutes(in []ObservedRoute) []ObservedRoute {
	out := make([]ObservedRoute, len(in))
	for i := range in {
		out[i] = in[i]
		out[i].Normalize()
	}
	return out
}

// ValidateRoute 校验单条路由的结构字段。
func ValidateRoute(r Route) error {
	if !validID(r.ID) {
		return fmt.Errorf("路由 id 不合法：%q", r.ID)
	}
	if r.Service == "" {
		return fmt.Errorf("路由 %s 缺少 service", r.ID)
	}
	if r.GatewayGroup == "" {
		return fmt.Errorf("路由 %s 缺少 gateway_group", r.ID)
	}
	if !methods[r.Method] {
		return fmt.Errorf("路由 %s 的 method 不合法：%q", r.ID, r.Method)
	}
	if _, err := PathParams(r.Path); err != nil {
		return fmt.Errorf("路由 %s 的 path 不合法：%v", r.ID, err)
	}
	if r.BackendService == "" {
		return fmt.Errorf("路由 %s 缺少 backend_service", r.ID)
	}
	if !authTypes[r.AuthType] {
		return fmt.Errorf("路由 %s 的 auth_type 不合法：%q（允许 anonymous / app）", r.ID, r.AuthType)
	}
	if r.Timeout < 1 || r.Timeout > 3600 {
		return fmt.Errorf("路由 %s 的 timeout 不合法：%d（应为 1-3600 秒）", r.ID, r.Timeout)
	}
	if !visibilities[r.Visibility] {
		return fmt.Errorf("路由 %s 的 visibility 不合法：%q（允许 public / private）", r.ID, r.Visibility)
	}
	if err := ValidateParameters(r.ID, r.Parameters); err != nil {
		return err
	}
	return nil
}

// ValidateList 校验路由清单：逐条结构、id 唯一、同一网关分组内 method+path（按路径参数形状）唯一。
func ValidateList(routes []Route) error {
	ids := make(map[string]bool, len(routes))
	shapes := make(map[string]string, len(routes))
	for _, r := range routes {
		if err := ValidateRoute(r); err != nil {
			return err
		}
		if ids[r.ID] {
			return fmt.Errorf("路由 id 重复：%s", r.ID)
		}
		ids[r.ID] = true
		key := r.GatewayGroup + " " + r.Method + " " + PathShape(r.Path)
		if prev, ok := shapes[key]; ok {
			return fmt.Errorf("路由 method+path 重复：%s 与 %s 同为 %s %s（网关分组 %s）",
				prev, r.ID, r.Method, r.Path, r.GatewayGroup)
		}
		shapes[key] = r.ID
	}
	return nil
}

// ValidateDesired 在清单校验之外，对照现网观测校验两条正本约束：
//
//   - 路径参数名与现网一致：同分组、同方法、同路径形状的现网路由用哪个参数名，desired 沿用；
//   - 已发布路径不可改：已发布（deployed=true）的路由 id 若改 method/path，等于重建，必须换新 id。
func ValidateDesired(routes []Route, observed []ObservedRoute) error {
	if err := ValidateList(routes); err != nil {
		return err
	}

	type shapeKey struct {
		group  string
		method string
		shape  string
	}
	obsByID := make(map[string]ObservedRoute, len(observed))
	obsParams := make(map[shapeKey][]string, len(observed))
	for _, o := range observed {
		obsByID[o.ID] = o
		params, err := PathParams(o.Path)
		if err != nil {
			continue
		}
		obsParams[shapeKey{o.GatewayGroup, o.Method, PathShape(o.Path)}] = params
	}

	for _, r := range routes {
		params, _ := PathParams(r.Path)
		key := shapeKey{r.GatewayGroup, r.Method, PathShape(r.Path)}
		if want, ok := obsParams[key]; ok && !equalStrings(want, params) {
			return fmt.Errorf("路由 %s 的路径参数名 %v 与现网 %v 不一致，请沿用现网写法",
				r.ID, params, want)
		}
		if o, ok := obsByID[r.ID]; ok && o.Deployed {
			if o.Method != r.Method || o.Path != r.Path {
				return fmt.Errorf("路由 %s 已发布（%s %s），路径不可改；改路径等于重建，请换新 id 并删除旧路由",
					r.ID, o.Method, o.Path)
			}
		}
	}
	return nil
}

// PathParams 解析路径中的参数名（按出现顺序）并校验路径格式。
func PathParams(path string) ([]string, error) {
	if path == "" || path[0] != '/' {
		return nil, fmt.Errorf("必须以 / 开头")
	}
	if strings.ContainsAny(path, " \t\r\n?#\\") {
		return nil, fmt.Errorf("不能包含空白、?、# 或反斜杠")
	}
	if path == "/" {
		return nil, nil
	}
	rest := path[1:]
	if strings.HasSuffix(rest, "/") {
		return nil, fmt.Errorf("不能以 / 结尾")
	}
	segs := strings.Split(rest, "/")
	var params []string
	seen := make(map[string]bool)
	for i, seg := range segs {
		if seg == "" {
			return nil, fmt.Errorf("不能包含空路径段")
		}
		if seg == "*" {
			if i != len(segs)-1 {
				return nil, fmt.Errorf("通配符 * 只能出现在最后一段")
			}
			continue
		}
		if strings.ContainsAny(seg, "{}") {
			if len(seg) < 3 || seg[0] != '{' || seg[len(seg)-1] != '}' {
				return nil, fmt.Errorf("路径参数格式错误：%q", seg)
			}
			name := seg[1 : len(seg)-1]
			if !paramPattern.MatchString(name) {
				return nil, fmt.Errorf("路径参数名不合法：%q", name)
			}
			if seen[name] {
				return nil, fmt.Errorf("路径参数重复：%s", name)
			}
			seen[name] = true
			params = append(params, name)
			continue
		}
		if strings.Contains(seg, "*") {
			return nil, fmt.Errorf("通配符 * 只能单独成段")
		}
	}
	return params, nil
}

// PathShape 把路径参数名抹平为 {}，用于判重与现网参数名比对。
func PathShape(path string) string {
	segs := strings.Split(path, "/")
	for i, seg := range segs {
		if len(seg) >= 3 && seg[0] == '{' && seg[len(seg)-1] == '}' {
			segs[i] = "{}"
		}
	}
	return strings.Join(segs, "/")
}

// FieldDiff 是单个字段的期望值与观测值差异。
type FieldDiff struct {
	Field    string `json:"field"`
	Desired  any    `json:"desired"`
	Observed any    `json:"observed"`
}

// FieldDiffs 比较两条路由的全部正本字段。
func FieldDiffs(a, b Route) []FieldDiff {
	out := make([]FieldDiff, 0)
	add := func(field string, av, bv any) {
		if av != bv {
			out = append(out, FieldDiff{Field: field, Desired: av, Observed: bv})
		}
	}
	add("service", a.Service, b.Service)
	add("gateway_group", a.GatewayGroup, b.GatewayGroup)
	add("method", a.Method, b.Method)
	add("path", a.Path, b.Path)
	add("backend_service", a.BackendService, b.BackendService)
	add("auth_type", a.AuthType, b.AuthType)
	add("timeout", a.Timeout, b.Timeout)
	add("visibility", a.Visibility, b.Visibility)
	add("parameters", ParametersCanonical(a.Parameters), ParametersCanonical(b.Parameters))
	return out
}

// ChangedFields 返回两次正本之间变化的字段名。
func ChangedFields(before, after Route) []string {
	diffs := FieldDiffs(before, after)
	fields := make([]string, 0, len(diffs))
	for _, d := range diffs {
		fields = append(fields, d.Field)
	}
	return fields
}

// DriftItem 是一条路由的漂移。
type DriftItem struct {
	ID      string      `json:"id"`
	Service string      `json:"service,omitempty"`
	State   string      `json:"state"`
	Fields  []FieldDiff `json:"fields,omitempty"`
}

// 漂移状态。
const (
	DriftMissing     = "missing"      // desired 有，observed 没有
	DriftExtra       = "extra"        // observed 有，desired 没有
	DriftChanged     = "changed"      // 两侧都有但字段不同
	DriftNotDeployed = "not_deployed" // 字段一致但尚未发布
)

// Drift 计算 desired 与最近观测的差异（按 id 配对）。
func Drift(desired []Route, observed []ObservedRoute) []DriftItem {
	desiredByID := make(map[string]Route, len(desired))
	observedByID := make(map[string]ObservedRoute, len(observed))
	for _, d := range desired {
		desiredByID[d.ID] = d
	}
	for _, o := range observed {
		observedByID[o.ID] = o
	}

	out := make([]DriftItem, 0)
	for _, d := range desired {
		o, ok := observedByID[d.ID]
		if !ok {
			out = append(out, DriftItem{ID: d.ID, Service: d.Service, State: DriftMissing})
			continue
		}
		if diffs := FieldDiffs(d, o.Route); len(diffs) > 0 {
			out = append(out, DriftItem{ID: d.ID, Service: d.Service, State: DriftChanged, Fields: diffs})
			continue
		}
		if !o.Deployed {
			out = append(out, DriftItem{ID: d.ID, Service: d.Service, State: DriftNotDeployed})
		}
	}
	for _, o := range observed {
		if _, ok := desiredByID[o.ID]; !ok {
			out = append(out, DriftItem{ID: o.ID, Service: o.Service, State: DriftExtra})
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].ID < out[j].ID })
	return out
}

func validID(id string) bool {
	return id != "" && len(id) <= 128 && !strings.Contains(id, "..") && idPattern.MatchString(id)
}

func equalStrings(a, b []string) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}
