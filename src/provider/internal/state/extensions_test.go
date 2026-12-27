package state

import (
	"errors"
	"testing"
	"time"

	"github.com/quanttide/quanttide-core-toolkit/packages/go/pkg/storage"

	"github.com/quanttide/qtcloud-infra/provider/internal/cdn"
	"github.com/quanttide/qtcloud-infra/provider/internal/gateway"
	"github.com/quanttide/qtcloud-infra/provider/internal/probe"
)

func TestObservedCollectedMetadata(t *testing.T) {
	s := newTestService(t)
	collected := time.Date(2026, 12, 27, 6, 0, 0, 0, time.UTC)

	if _, err := s.PutObserved(ObservedInput{
		Routes:      []gateway.ObservedRoute{},
		CDNDomains:  []cdn.Domain{},
		CollectedAt: &collected,
		CollectedBy: " hermes ",
		Source:      " aliyun cdn ",
	}); err != nil {
		t.Fatalf("PutObserved: %v", err)
	}

	st, err := s.Observed()
	if err != nil {
		t.Fatalf("Observed: %v", err)
	}
	if !st.CollectedAt.Equal(collected) {
		t.Fatalf("CollectedAt = %v，期望 %v", st.CollectedAt, collected)
	}
	if st.CollectedBy != "hermes" || st.Source != "aliyun cdn" {
		t.Fatalf("采集元数据 = %q / %q", st.CollectedBy, st.Source)
	}
	if st.ObservedAt.IsZero() {
		t.Fatal("ObservedAt 应记上报时刻")
	}

	// 不写采集元数据时，collected_at 按上报时刻兜底。
	if _, err := s.PutObserved(ObservedInput{CDNDomains: []cdn.Domain{}}); err != nil {
		t.Fatalf("PutObserved: %v", err)
	}
	st, err = s.Observed()
	if err != nil {
		t.Fatalf("Observed: %v", err)
	}
	if st.CollectedAt.IsZero() || st.CollectedBy != "" {
		t.Fatalf("兜底采集元数据 = %+v", st)
	}
}

func TestProbesLifecycle(t *testing.T) {
	s := newTestService(t)
	if _, err := s.Probes(); !errors.Is(err, ErrProbesNotFound) {
		t.Fatalf("未上报时 err = %v，期望 ErrProbesNotFound", err)
	}

	if _, err := s.PutProbes(ProbeInput{
		Probes: []probe.Probe{
			{ID: "healthz:qtcloud-code", URL: "https://api.quanttide.com/qtcloud-code/healthz", Status: 200, CheckedAt: "2026-12-27T07:00:00Z", Version: "0.1.0-alpha.1"},
			{ID: "cdn:code.cloud.quanttide.com", URL: "https://code.cloud.quanttide.com/", Status: 200, CheckedAt: "2026-12-27T07:00:00Z"},
		},
		CollectedBy: "hermes",
		Source:      "curl",
	}); err != nil {
		t.Fatalf("PutProbes: %v", err)
	}
	st, err := s.Probes()
	if err != nil {
		t.Fatalf("Probes: %v", err)
	}
	if len(st.Probes) != 2 || st.Probes[0].ID != "cdn:code.cloud.quanttide.com" {
		t.Fatalf("探测清单 = %+v", st.Probes)
	}
	if st.CollectedBy != "hermes" || st.Source != "curl" {
		t.Fatalf("采集元数据 = %q / %q", st.CollectedBy, st.Source)
	}

	if _, err := s.PutProbes(ProbeInput{Probes: []probe.Probe{
		{ID: "x", URL: "ftp://bad", Status: 200, CheckedAt: "2026-12-27T07:00:00Z"},
	}}); err == nil {
		t.Fatal("非法探测应被校验拦下")
	}
}

func TestDriftWarnings(t *testing.T) {
	s := newTestService(t)
	s.now = func() time.Time { return time.Date(2026, 12, 27, 0, 0, 0, 0, time.UTC) }

	domain := testDomain("code.cloud.quanttide.com", "qtcloud-code-site", cdn.StateOnline)
	domain.CertificateExpiresAt = "2027-01-10T00:00:00Z" // 14 天后：进 60 天窗口
	far := testDomain("devops.cloud.quanttide.com", "qtcloud-devops-site", cdn.StateOnline)
	far.CertificateExpiresAt = "2027-06-01T00:00:00Z" // 超出窗口，不报

	if _, err := s.PutDesired(DesiredInput{CDNDomains: []cdn.Domain{domain, far}}); err != nil {
		t.Fatalf("PutDesired: %v", err)
	}
	if _, err := s.PutObserved(ObservedInput{CDNDomains: []cdn.Domain{domain, far}}); err != nil {
		t.Fatalf("PutObserved: %v", err)
	}
	if _, err := s.PutProbes(ProbeInput{Probes: []probe.Probe{
		{ID: "healthz:qtcloud-devops", URL: "https://api.quanttide.com/qtcloud-devops/healthz", Status: 504, CheckedAt: "2026-12-27T00:00:00Z"},
		{ID: "healthz:qtcloud-code", URL: "https://api.quanttide.com/qtcloud-code/healthz", Status: 200, CheckedAt: "2026-12-27T00:00:00Z"},
	}}); err != nil {
		t.Fatalf("PutProbes: %v", err)
	}

	drift, err := s.Drift()
	if err != nil {
		t.Fatalf("Drift: %v", err)
	}
	if len(drift.Warnings) != 2 {
		t.Fatalf("warnings = %+v，期望 2 条", drift.Warnings)
	}
	if drift.Warnings[0].Kind != WarningCertificateExpiring || drift.Warnings[0].ResourceID != "code.cloud.quanttide.com" {
		t.Fatalf("第一条 warning = %+v", drift.Warnings[0])
	}
	if drift.Warnings[0].DaysLeft == nil || *drift.Warnings[0].DaysLeft != 14 {
		t.Fatalf("days_left = %v", drift.Warnings[0].DaysLeft)
	}
	if drift.Warnings[1].Kind != WarningProbeUnhealthy || drift.Warnings[1].Message != "HTTP 504" {
		t.Fatalf("第二条 warning = %+v", drift.Warnings[1])
	}
	// 提醒不进四态漂移：两侧内容一致，路由与域名都不该有漂移项。
	if len(drift.Routes) != 0 || len(drift.CDNDomains) != 0 {
		t.Fatalf("四态漂移不该受提醒影响：%+v / %+v", drift.Routes, drift.CDNDomains)
	}
}

var _ = storage.ErrNotFound
