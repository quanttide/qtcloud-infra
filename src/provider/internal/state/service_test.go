package state

import (
	"errors"
	"testing"

	"github.com/quanttide/quanttide-core-toolkit/packages/go/pkg/storage"

	"github.com/quanttide/qtcloud-infra/provider/internal/cdn"
	"github.com/quanttide/qtcloud-infra/provider/internal/change"
	"github.com/quanttide/qtcloud-infra/provider/internal/gateway"
)

func newTestService(t *testing.T) *Service {
	t.Helper()
	st, err := storage.New(storage.Config{Driver: "file", Path: t.TempDir()})
	if err != nil {
		t.Fatalf("storage.New: %v", err)
	}
	t.Cleanup(func() { _ = st.Close() })
	return NewService(st)
}

func testRoute(id, service, group, method, path string, timeout int) gateway.Route {
	return gateway.Route{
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

func testDomain(domain, bucket, state string) cdn.Domain {
	return cdn.Domain{
		Domain:       domain,
		OriginBucket: bucket,
		CachePolicy:  "default",
		Certificate:  "cert-1",
		State:        state,
	}
}

func TestNotFoundBeforeWrites(t *testing.T) {
	s := newTestService(t)
	if _, err := s.Desired(); !errors.Is(err, ErrDesiredNotFound) {
		t.Fatalf("Desired() err = %v, 期望 ErrDesiredNotFound", err)
	}
	if _, err := s.Observed(); !errors.Is(err, ErrObservedNotFound) {
		t.Fatalf("Observed() err = %v, 期望 ErrObservedNotFound", err)
	}
	if _, err := s.Drift(); !errors.Is(err, ErrDesiredNotFound) {
		t.Fatalf("Drift() err = %v, 期望 ErrDesiredNotFound", err)
	}
}

func TestEmptyDesiredIsInitialized(t *testing.T) {
	s := newTestService(t)
	st, err := s.PutDesired(DesiredInput{})
	if err != nil {
		t.Fatalf("PutDesired: %v", err)
	}
	if len(st.Routes) != 0 || len(st.CDNDomains) != 0 {
		t.Fatalf("空 desired 应为空列表：%+v", st)
	}
	got, err := s.Desired()
	if err != nil {
		t.Fatalf("Desired: %v", err)
	}
	if !got.UpdatedAt.Equal(st.UpdatedAt) {
		t.Fatalf("UpdatedAt 不一致")
	}
}

func TestPutDesiredChangesAndIdempotency(t *testing.T) {
	s := newTestService(t)
	in := DesiredInput{
		Routes: []gateway.Route{
			testRoute("a", "svc", "g", "GET", "/a/{id}", 60),
			testRoute("b", "svc", "g", "GET", "/b", 60),
		},
		CDNDomains: []cdn.Domain{testDomain("a.example.com", "bucket-a", "online")},
	}

	st1, err := s.PutDesired(in)
	if err != nil {
		t.Fatalf("PutDesired: %v", err)
	}
	if len(st1.Routes) != 2 || len(st1.CDNDomains) != 1 {
		t.Fatalf("状态数量不对：%+v", st1)
	}

	changes, err := s.Changes(ChangeFilter{})
	if err != nil {
		t.Fatalf("Changes: %v", err)
	}
	if len(changes) != 3 {
		t.Fatalf("初次写入应产生 3 条期望变更，得到 %d", len(changes))
	}
	for _, c := range changes {
		if c.Status != change.StatusPending || c.Action != change.ActionCreate {
			t.Fatalf("变更应为 pending/create：%+v", c)
		}
		if len(c.After) == 0 {
			t.Fatalf("create 变更应带 after：%+v", c)
		}
	}

	// 幂等：相同内容再次 PUT，不刷新 updated_at、不新增变更。
	st2, err := s.PutDesired(in)
	if err != nil {
		t.Fatalf("第二次 PutDesired: %v", err)
	}
	if !st2.UpdatedAt.Equal(st1.UpdatedAt) {
		t.Fatalf("幂等 PUT 不应刷新 updated_at")
	}
	changes, _ = s.Changes(ChangeFilter{})
	if len(changes) != 3 {
		t.Fatalf("幂等 PUT 不应新增变更，得到 %d", len(changes))
	}

	// 修改一条路由的 timeout，只出一条 update 变更。
	in.Routes[0].Timeout = 30
	st3, err := s.PutDesired(in)
	if err != nil {
		t.Fatalf("第三次 PutDesired: %v", err)
	}
	if st3.UpdatedAt.Before(st1.UpdatedAt) {
		t.Fatalf("更新后 updated_at 应不早于旧值")
	}
	changes, _ = s.Changes(ChangeFilter{})
	if len(changes) != 4 {
		t.Fatalf("修改后应有 4 条变更，得到 %d", len(changes))
	}
	var update *change.Change
	for i := range changes {
		if changes[i].Action == change.ActionUpdate {
			update = &changes[i]
		}
	}
	if update == nil || update.ResourceID != "a" || len(update.Fields) != 1 || update.Fields[0] != "timeout" {
		t.Fatalf("update 变更不对：%+v", update)
	}
	if len(update.Before) == 0 || len(update.After) == 0 {
		t.Fatalf("update 变更应带 before/after：%+v", update)
	}

	// 删除一条路由。
	in.Routes = in.Routes[:1]
	if _, err := s.PutDesired(in); err != nil {
		t.Fatalf("第四次 PutDesired: %v", err)
	}
	changes, _ = s.Changes(ChangeFilter{})
	if len(changes) != 5 {
		t.Fatalf("删除后应有 5 条变更，得到 %d", len(changes))
	}
	var del *change.Change
	for i := range changes {
		if changes[i].Action == change.ActionDelete {
			del = &changes[i]
		}
	}
	if del == nil || del.ResourceID != "b" || len(del.Before) == 0 || len(del.After) != 0 {
		t.Fatalf("delete 变更不对：%+v", del)
	}
}

func TestPutDesiredValidation(t *testing.T) {
	s := newTestService(t)
	tests := []struct {
		name string
		in   DesiredInput
	}{
		{
			name: "duplicate route id",
			in: DesiredInput{Routes: []gateway.Route{
				testRoute("a", "svc", "g", "GET", "/a", 60),
				testRoute("a", "svc", "g", "GET", "/b", 60),
			}},
		},
		{
			name: "bad route auth type",
			in: DesiredInput{Routes: []gateway.Route{
				func() gateway.Route { r := testRoute("a", "svc", "g", "GET", "/a", 60); r.AuthType = "jwt"; return r }(),
			}},
		},
		{
			name: "bad domain bucket",
			in: DesiredInput{CDNDomains: []cdn.Domain{
				(func() cdn.Domain {
					d := testDomain("a.example.com", "bucket-a", "online")
					d.OriginBucket = "AB"
					return d
				})(),
			}},
		},
		{
			name: "online domain without certificate",
			in: DesiredInput{CDNDomains: []cdn.Domain{
				(func() cdn.Domain {
					d := testDomain("a.example.com", "bucket-a", "online")
					d.Certificate = ""
					return d
				})(),
			}},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, err := s.PutDesired(tt.in)
			var ve *ValidationError
			if !errors.As(err, &ve) {
				t.Fatalf("期望 ValidationError，得到 %v", err)
			}
		})
	}
}

func TestObservedAndDrift(t *testing.T) {
	s := newTestService(t)
	desired := DesiredInput{
		Routes: []gateway.Route{
			testRoute("a", "svc", "g", "GET", "/a/{id}", 60),
			testRoute("b", "svc", "g", "GET", "/b", 60),
		},
		CDNDomains: []cdn.Domain{testDomain("a.example.com", "bucket-a", "online")},
	}
	if _, err := s.PutDesired(desired); err != nil {
		t.Fatalf("PutDesired: %v", err)
	}
	if _, err := s.Drift(); !errors.Is(err, ErrObservedNotFound) {
		t.Fatalf("Drift 在未上报观测时应返回 ErrObservedNotFound，得到 %v", err)
	}

	observed := ObservedInput{
		Routes: []gateway.ObservedRoute{
			{Route: func() gateway.Route { r := testRoute("a", "svc", "g", "GET", "/a/{id}", 30); return r }(), Deployed: true},
			{Route: testRoute("c", "svc", "g", "GET", "/c", 60), Deployed: true},
		},
		CDNDomains: []cdn.Domain{testDomain("a.example.com", "bucket-a", "offline")},
	}
	if _, err := s.PutObserved(observed); err != nil {
		t.Fatalf("PutObserved: %v", err)
	}
	gotObs, err := s.Observed()
	if err != nil {
		t.Fatalf("Observed: %v", err)
	}
	if len(gotObs.Routes) != 2 || gotObs.ObservedAt.IsZero() {
		t.Fatalf("Observed 结果不对：%+v", gotObs)
	}

	drift, err := s.Drift()
	if err != nil {
		t.Fatalf("Drift: %v", err)
	}
	routeStates := map[string]string{}
	for _, it := range drift.Routes {
		routeStates[it.ID] = it.State
	}
	if routeStates["a"] != gateway.DriftChanged || routeStates["b"] != gateway.DriftMissing || routeStates["c"] != gateway.DriftExtra {
		t.Fatalf("路由漂移不对：%v", routeStates)
	}
	if len(drift.CDNDomains) != 1 || drift.CDNDomains[0].State != cdn.DriftChanged {
		t.Fatalf("域名漂移不对：%+v", drift.CDNDomains)
	}
}

func TestDesiredAgainstObservedConstraints(t *testing.T) {
	s := newTestService(t)
	if _, err := s.PutDesired(DesiredInput{Routes: []gateway.Route{
		testRoute("a", "svc", "g", "GET", "/a/{id}", 60),
	}}); err != nil {
		t.Fatalf("PutDesired: %v", err)
	}
	if _, err := s.PutObserved(ObservedInput{Routes: []gateway.ObservedRoute{
		{Route: testRoute("a", "svc", "g", "GET", "/a/{id}", 60), Deployed: true},
	}}); err != nil {
		t.Fatalf("PutObserved: %v", err)
	}

	// 已发布路径不可改。
	_, err := s.PutDesired(DesiredInput{Routes: []gateway.Route{
		testRoute("a", "svc", "g", "GET", "/a2/{id}", 60),
	}})
	var ve *ValidationError
	if !errors.As(err, &ve) {
		t.Fatalf("已发布路径改动应校验失败，得到 %v", err)
	}

	// 路径参数名与现网不一致。
	_, err = s.PutDesired(DesiredInput{Routes: []gateway.Route{
		testRoute("b", "svc", "g", "GET", "/a/{uid}", 60),
	}})
	if !errors.As(err, &ve) {
		t.Fatalf("路径参数名不一致应校验失败，得到 %v", err)
	}
}

func TestRoutesFilter(t *testing.T) {
	s := newTestService(t)
	if _, err := s.PutDesired(DesiredInput{Routes: []gateway.Route{
		testRoute("z", "s2", "g", "GET", "/z", 60),
		testRoute("a", "s1", "g", "GET", "/a", 60),
		testRoute("b", "s1", "g", "GET", "/b", 60),
	}}); err != nil {
		t.Fatalf("PutDesired: %v", err)
	}
	all, err := s.Routes("")
	if err != nil {
		t.Fatalf("Routes: %v", err)
	}
	if len(all) != 3 || all[0].ID != "a" || all[1].ID != "b" || all[2].ID != "z" {
		t.Fatalf("Routes 全量排序不对：%+v", all)
	}
	s1, err := s.Routes("s1")
	if err != nil {
		t.Fatalf("Routes(s1): %v", err)
	}
	if len(s1) != 2 || s1[0].Service != "s1" {
		t.Fatalf("Routes(s1) 不对：%+v", s1)
	}
	none, err := s.Routes("nope")
	if err != nil || len(none) != 0 {
		t.Fatalf("Routes(nope) = %v, %v", none, err)
	}
}

func TestChangesFilterAndPatch(t *testing.T) {
	s := newTestService(t)
	if _, err := s.PutDesired(DesiredInput{
		Routes:     []gateway.Route{testRoute("a", "svc", "g", "GET", "/a", 60)},
		CDNDomains: []cdn.Domain{testDomain("a.example.com", "bucket-a", "online")},
	}); err != nil {
		t.Fatalf("PutDesired: %v", err)
	}
	all, err := s.Changes(ChangeFilter{Kind: change.KindGatewayRoute})
	if err != nil || len(all) != 1 {
		t.Fatalf("按 kind 过滤不对：%v, %v", all, err)
	}
	ch := all[0]

	status := "applied"
	result := "deployed"
	by := "cli"
	updated, err := s.PatchChange(ch.ID, PatchChangeInput{
		Status:     &status,
		Result:     &result,
		ReportedBy: &by,
	})
	if err != nil {
		t.Fatalf("PatchChange: %v", err)
	}
	if updated.Status != change.StatusApplied || updated.Result != "deployed" || updated.ReportedBy != "cli" {
		t.Fatalf("PatchChange 结果不对：%+v", updated)
	}

	applied, err := s.Changes(ChangeFilter{Status: change.StatusApplied})
	if err != nil || len(applied) != 1 || applied[0].ID != ch.ID {
		t.Fatalf("按 status 过滤不对：%v, %v", applied, err)
	}
	if _, err := s.Changes(ChangeFilter{Status: "bogus"}); err == nil {
		t.Fatal("非法 status 过滤应报错")
	}

	bad := "bogus"
	if _, err := s.PatchChange(ch.ID, PatchChangeInput{Status: &bad}); err == nil {
		t.Fatal("非法 status 应报错")
	}
	if _, err := s.PatchChange("missing", PatchChangeInput{}); !errors.Is(err, storage.ErrNotFound) {
		t.Fatalf("不存在的变更应返回 storage.ErrNotFound，得到 %v", err)
	}
}
