package gateway

import (
	"reflect"
	"testing"
)

func TestPathParams(t *testing.T) {
	tests := []struct {
		name    string
		path    string
		want    []string
		wantErr bool
	}{
		{name: "root", path: "/", want: nil},
		{name: "static", path: "/healthz", want: nil},
		{name: "params", path: "/repos/{repo}/scopes/{scope}", want: []string{"repo", "scope"}},
		{name: "wildcard", path: "/files/*", want: nil},
		{name: "param and wildcard", path: "/repos/{repo}/*", want: []string{"repo"}},
		{name: "no leading slash", path: "repos/x", wantErr: true},
		{name: "empty param", path: "/repos/{}/x", wantErr: true},
		{name: "bad param", path: "/repos/{1id}", wantErr: true},
		{name: "duplicate param", path: "/repos/{id}/{id}", wantErr: true},
		{name: "empty segment", path: "/repos//x", wantErr: true},
		{name: "trailing slash", path: "/repos/x/", wantErr: true},
		{name: "wildcard not last", path: "/files/*/x", wantErr: true},
		{name: "malformed brace", path: "/repos/{id", wantErr: true},
		{name: "query in path", path: "/repos?id=1", wantErr: true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := PathParams(tt.path)
			if tt.wantErr {
				if err == nil {
					t.Fatalf("PathParams(%q) 期望报错，得到 %v", tt.path, got)
				}
				return
			}
			if err != nil {
				t.Fatalf("PathParams(%q) 意外报错：%v", tt.path, err)
			}
			if !reflect.DeepEqual(got, tt.want) {
				t.Fatalf("PathParams(%q) = %v, 期望 %v", tt.path, got, tt.want)
			}
		})
	}
}

func TestPathShape(t *testing.T) {
	if got := PathShape("/repos/{repo}/scopes/{scope}"); got != "/repos/{}/scopes/{}" {
		t.Fatalf("PathShape = %q", got)
	}
}

func TestNormalize(t *testing.T) {
	r := Route{
		ID:             " a ",
		Service:        " svc ",
		GatewayGroup:   " g ",
		Method:         " get ",
		Path:           " /x/{id} ",
		BackendService: " b ",
		AuthType:       " ANONYMOUS ",
		Timeout:        60,
		Visibility:     " PUBLIC ",
	}
	r.Normalize()
	if r.ID != "a" || r.Service != "svc" || r.GatewayGroup != "g" || r.Method != "GET" ||
		r.Path != "/x/{id}" || r.BackendService != "b" || r.AuthType != "anonymous" || r.Visibility != "public" {
		t.Fatalf("Normalize 结果不对：%+v", r)
	}

	in := []Route{r}
	out := NormalizeRoutes(in)
	if len(out) != 1 || !reflect.DeepEqual(out[0], r) {
		t.Fatalf("NormalizeRoutes = %+v", out)
	}
	obs := NormalizeObservedRoutes([]ObservedRoute{{Route: r, Deployed: true}})
	if len(obs) != 1 || obs[0].ID != "a" || !obs[0].Deployed {
		t.Fatalf("NormalizeObservedRoutes = %+v", obs)
	}
}

func TestChangedFields(t *testing.T) {
	a := testRoute("a", "svc", "g", "GET", "/a", 60)
	b := a
	b.Path = "/b"
	b.Timeout = 30
	fields := ChangedFields(a, b)
	if len(fields) != 2 || fields[0] != "path" || fields[1] != "timeout" {
		t.Fatalf("ChangedFields = %v", fields)
	}
	if fields := ChangedFields(a, a); len(fields) != 0 {
		t.Fatalf("相同路由 ChangedFields = %v", fields)
	}
}

func testRoute(id, service, group, method, path string, timeout int) Route {
	return Route{
		ID:             id,
		Service:        service,
		GatewayGroup:   group,
		Method:         method,
		Path:           path,
		BackendService: "svc",
		AuthType:       "anonymous",
		Timeout:        timeout,
		Visibility:     "public",
	}
}

func TestValidateList(t *testing.T) {
	tests := []struct {
		name    string
		routes  []Route
		wantErr bool
	}{
		{
			name: "valid",
			routes: []Route{
				testRoute("a", "svc", "g", "GET", "/healthz", 60),
				testRoute("b", "svc", "g", "POST", "/healthz", 60),
				testRoute("c", "svc", "other", "GET", "/healthz", 60),
			},
		},
		{
			name:    "duplicate id",
			routes:  []Route{testRoute("a", "svc", "g", "GET", "/x", 60), testRoute("a", "svc", "g", "POST", "/y", 60)},
			wantErr: true,
		},
		{
			name:    "duplicate method+path in same group",
			routes:  []Route{testRoute("a", "svc", "g", "GET", "/x", 60), testRoute("b", "svc", "g", "GET", "/x", 60)},
			wantErr: true,
		},
		{
			name:    "same shape different param name in same group",
			routes:  []Route{testRoute("a", "svc", "g", "GET", "/x/{id}", 60), testRoute("b", "svc", "g", "GET", "/x/{uid}", 60)},
			wantErr: true,
		},
		{
			name:    "bad auth type",
			routes:  []Route{func() Route { r := testRoute("a", "svc", "g", "GET", "/x", 60); r.AuthType = "jwt"; return r }()},
			wantErr: true,
		},
		{
			name:    "bad timeout",
			routes:  []Route{testRoute("a", "svc", "g", "GET", "/x", 0)},
			wantErr: true,
		},
		{
			name:    "bad method",
			routes:  []Route{testRoute("a", "svc", "g", "TRACE", "/x", 60)},
			wantErr: true,
		},
		{
			name:    "bad visibility",
			routes:  []Route{func() Route { r := testRoute("a", "svc", "g", "GET", "/x", 60); r.Visibility = "public-ish"; return r }()},
			wantErr: true,
		},
		{
			name:    "missing service",
			routes:  []Route{func() Route { r := testRoute("a", "", "g", "GET", "/x", 60); return r }()},
			wantErr: true,
		},
		{
			name:    "missing gateway group",
			routes:  []Route{func() Route { r := testRoute("a", "svc", "", "GET", "/x", 60); return r }()},
			wantErr: true,
		},
		{
			name:    "missing backend service",
			routes:  []Route{func() Route { r := testRoute("a", "svc", "g", "GET", "/x", 60); r.BackendService = ""; return r }()},
			wantErr: true,
		},
		{
			name:    "bad id",
			routes:  []Route{func() Route { r := testRoute("bad/id", "svc", "g", "GET", "/x", 60); return r }()},
			wantErr: true,
		},
		{
			name:    "bad path",
			routes:  []Route{testRoute("a", "svc", "g", "GET", "no-slash", 60)},
			wantErr: true,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			err := ValidateList(tt.routes)
			if tt.wantErr && err == nil {
				t.Fatal("期望校验失败，实际通过")
			}
			if !tt.wantErr && err != nil {
				t.Fatalf("意外校验失败：%v", err)
			}
		})
	}
}

func TestValidateDesired(t *testing.T) {
	observed := []ObservedRoute{
		{Route: testRoute("a", "svc", "g", "GET", "/x/{id}", 60), Deployed: true},
		{Route: testRoute("d", "svc", "g", "GET", "/d/{id}", 60), Deployed: false},
	}

	tests := []struct {
		name    string
		routes  []Route
		wantErr bool
	}{
		{
			name:   "param name matches observed",
			routes: []Route{testRoute("a", "svc", "g", "GET", "/x/{id}", 60)},
		},
		{
			name:    "param name differs from observed same shape",
			routes:  []Route{testRoute("b", "svc", "g", "GET", "/x/{uid}", 60)},
			wantErr: true,
		},
		{
			name:    "published path changed",
			routes:  []Route{testRoute("a", "svc", "g", "GET", "/y/{id}", 60)},
			wantErr: true,
		},
		{
			name:   "unpublished path changed",
			routes: []Route{testRoute("d", "svc", "g", "GET", "/d2/{id}", 60)},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			err := ValidateDesired(tt.routes, observed)
			if tt.wantErr && err == nil {
				t.Fatal("期望校验失败，实际通过")
			}
			if !tt.wantErr && err != nil {
				t.Fatalf("意外校验失败：%v", err)
			}
		})
	}
}

func TestDrift(t *testing.T) {
	desired := []Route{
		testRoute("a", "svc", "g", "GET", "/a/{id}", 60),
		testRoute("b", "svc", "g", "GET", "/b", 60),
		testRoute("c", "svc", "g", "GET", "/c", 60),
		testRoute("d", "svc", "g", "GET", "/d", 60),
	}
	observed := []ObservedRoute{
		{Route: func() Route { r := testRoute("a", "svc", "g", "GET", "/a/{id}", 30); return r }(), Deployed: true},
		{Route: testRoute("c", "svc", "g", "GET", "/c", 60), Deployed: false},
		{Route: testRoute("d", "svc", "g", "GET", "/d", 60), Deployed: true},
		{Route: testRoute("e", "svc", "g", "GET", "/e", 60), Deployed: true},
	}

	items := Drift(desired, observed)
	states := make(map[string]DriftItem, len(items))
	for _, it := range items {
		states[it.ID] = it
	}
	if _, ok := states["d"]; ok {
		t.Fatal("d 无漂移，不应出现")
	}
	if got := states["a"].State; got != DriftChanged {
		t.Fatalf("a 状态 = %q, 期望 %q", got, DriftChanged)
	}
	if len(states["a"].Fields) != 1 || states["a"].Fields[0].Field != "timeout" {
		t.Fatalf("a 漂移字段 = %+v, 期望 timeout", states["a"].Fields)
	}
	if got := states["b"].State; got != DriftMissing {
		t.Fatalf("b 状态 = %q, 期望 %q", got, DriftMissing)
	}
	if got := states["c"].State; got != DriftNotDeployed {
		t.Fatalf("c 状态 = %q, 期望 %q", got, DriftNotDeployed)
	}
	if got := states["e"].State; got != DriftExtra {
		t.Fatalf("e 状态 = %q, 期望 %q", got, DriftExtra)
	}
}
