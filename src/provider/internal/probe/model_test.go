package probe

import "testing"

func TestProbeNormalizeAndValidate(t *testing.T) {
	p := Probe{ID: " healthz:qtcloud-code ", URL: " https://api.quanttide.com/qtcloud-code/healthz ", Status: 200, CheckedAt: " 2026-12-27T07:00:00Z "}
	p.Normalize()
	if p.ID != "healthz:qtcloud-code" || p.CheckedAt != "2026-12-27T07:00:00Z" {
		t.Fatalf("Normalize 结果不对：%+v", p)
	}
	if err := Validate(p); err != nil {
		t.Fatalf("合法探测被判错：%v", err)
	}

	cases := []struct {
		name string
		edit func(*Probe)
	}{
		{"id 不合法", func(x *Probe) { x.ID = "bad id" }},
		{"url 带协议以外", func(x *Probe) { x.URL = "ftp://x" }},
		{"status 越界", func(x *Probe) { x.Status = 0 }},
		{"checked_at 非 RFC3339", func(x *Probe) { x.CheckedAt = "2026-12-27" }},
	}
	for _, c := range cases {
		bad := p
		c.edit(&bad)
		if err := Validate(bad); err == nil {
			t.Fatalf("%s 应被校验拦下", c.name)
		}
	}

	dup := NormalizeProbes([]Probe{p, p})
	if err := ValidateList(dup); err == nil {
		t.Fatal("重复 id 应被校验拦下")
	}
}
