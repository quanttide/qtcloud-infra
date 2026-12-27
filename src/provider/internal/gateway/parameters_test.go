package gateway

import "testing"

func TestParametersNormalizeAndValidate(t *testing.T) {
	// 乱序、带空白、位置小写 → 规范化后按位置与名字排序。
	got := NormalizeParameters([]Parameter{
		{Name: " deliverable ", Location: "query"},
		{Name: "If-Match", Location: "HEAD"},
		{Name: "codebase", Location: "QUERY", Required: true},
		{Name: "codebase", Location: "QUERY"},
	})
	want := []Parameter{
		{Name: "If-Match", Location: "HEAD"},
		{Name: "codebase", Location: "QUERY", Required: true},
		{Name: "deliverable", Location: "QUERY"},
	}
	if len(got) != len(want) {
		t.Fatalf("NormalizeParameters = %+v", got)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("第 %d 项 = %+v，期望 %+v", i, got[i], want[i])
		}
	}

	r := testRoute("a", "svc", "g", "GET", "/a", 60)
	r.Parameters = []Parameter{{Name: "codebase", Location: "query"}, {Name: "If-Match", Location: "HEAD"}}
	r.Normalize()
	if ParametersCanonical(r.Parameters) != "HEAD:If-Match,QUERY:codebase" {
		t.Fatalf("规范化后 parameters = %+v", r.Parameters)
	}
	if err := ValidateRoute(r); err != nil {
		t.Fatalf("合法参数被判错：%v", err)
	}

	bad := []Parameter{{Name: "codebase", Location: "COOKIE"}}
	if err := ValidateParameters("a", bad); err == nil {
		t.Fatal("未知 location 应被校验拦下")
	}
	if err := ValidateParameters("a", []Parameter{{Name: "bad name", Location: "QUERY"}}); err == nil {
		t.Fatal("含空格的参数名应被校验拦下")
	}
	if err := ValidateParameters("a", []Parameter{
		{Name: "codebase", Location: "QUERY"}, {Name: "codebase", Location: "QUERY"},
	}); err == nil {
		t.Fatal("同名同位置重复应被校验拦下")
	}
}

func TestParametersFieldDiff(t *testing.T) {
	a := testRoute("a", "svc", "g", "GET", "/a", 60)
	b := a
	b.Parameters = []Parameter{{Name: "codebase", Location: "QUERY"}}

	diffs := FieldDiffs(a, b)
	if len(diffs) != 1 || diffs[0].Field != "parameters" {
		t.Fatalf("FieldDiffs = %+v，期望只有 parameters", diffs)
	}
	if diffs[0].Desired != "" || diffs[0].Observed != "QUERY:codebase" {
		t.Fatalf("parameters 差异 = %+v", diffs[0])
	}

	c := a
	c.Parameters = []Parameter{{Name: "codebase", Location: "QUERY"}}
	if got := FieldDiffs(c, b); len(got) != 0 {
		t.Fatalf("参数一致不该出差异：%+v", got)
	}
}
