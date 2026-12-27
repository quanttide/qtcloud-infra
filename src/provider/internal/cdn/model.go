// Package cdn 定义 CDN 域名的正本模型、静态校验与漂移计算。
//
// 域名按资源标识（Domain，域名本身）存，不按版本锚定：期望（desired）记录
// 域名 → 回源桶、缓存策略、证书、期望状态；观测（observed）记录来自 CDN 回读。
// 本包不调用任何阿里云 API。
package cdn

import (
	"fmt"
	"regexp"
	"sort"
	"strings"
	"time"
)

// 域名在 storage 中的集合名（键：<集合>/<domain>.json）。
const (
	CollectionDesiredDomains  = "desired_cdn_domains"
	CollectionObservedDomains = "observed_cdn_domains"
)

// 域名状态。
const (
	StateOnline  = "online"
	StateOffline = "offline"
)

// Domain 是 CDN 域名的正本条目。desired 中的 State 是期望状态，
// observed 中的 State 是回读到的实际状态。
type Domain struct {
	Domain       string `json:"domain"`
	OriginBucket string `json:"origin_bucket"`
	CachePolicy  string `json:"cache_policy,omitempty"`
	Certificate  string `json:"certificate,omitempty"`
	// CertificateExpiresAt 是证书到期时刻（RFC3339）：到期不是「声明与现网不一致」的漂移，
	// 是时钟，所以单独记在这里，由 drift 的 warnings 提前 60 天报。
	CertificateExpiresAt string `json:"certificate_expires_at,omitempty"`
	// Cname 是 CDN 分配的 CNAME 目标：DNS 有没有指到它，看这条与解析结果对不上。
	Cname string `json:"cname,omitempty"`
	State string `json:"state"`
}

var (
	bucketPattern = regexp.MustCompile(`^[a-z0-9][a-z0-9-]{1,61}[a-z0-9]$`)
	states        = map[string]bool{StateOnline: true, StateOffline: true}
)

// Normalize 规范化字段（去空白、小写域名/桶名/状态），幂等。
func (d *Domain) Normalize() {
	d.Domain = strings.ToLower(strings.TrimSpace(d.Domain))
	d.OriginBucket = strings.ToLower(strings.TrimSpace(d.OriginBucket))
	d.CachePolicy = strings.TrimSpace(d.CachePolicy)
	d.Certificate = strings.TrimSpace(d.Certificate)
	d.CertificateExpiresAt = strings.TrimSpace(d.CertificateExpiresAt)
	d.Cname = strings.ToLower(strings.TrimSpace(d.Cname))
	d.State = strings.ToLower(strings.TrimSpace(d.State))
}

// NormalizeDomains 返回规范化后的副本。
func NormalizeDomains(in []Domain) []Domain {
	out := make([]Domain, len(in))
	for i := range in {
		out[i] = in[i]
		out[i].Normalize()
	}
	return out
}

// ValidateDomain 校验单个域名的结构字段。
func ValidateDomain(d Domain) error {
	if !ValidDomain(d.Domain) {
		return fmt.Errorf("域名不合法：%q", d.Domain)
	}
	if !ValidBucket(d.OriginBucket) {
		return fmt.Errorf("域名 %s 的 origin_bucket 引用格式不合法：%q（OSS 桶名 3-63 位小写字母/数字/连字符）",
			d.Domain, d.OriginBucket)
	}
	if len(d.CachePolicy) > 128 {
		return fmt.Errorf("域名 %s 的 cache_policy 过长（上限 128）", d.Domain)
	}
	if len(d.Certificate) > 256 {
		return fmt.Errorf("域名 %s 的 certificate 过长（上限 256）", d.Domain)
	}
	if !states[d.State] {
		return fmt.Errorf("域名 %s 的 state 不合法：%q（允许 online / offline）", d.Domain, d.State)
	}
	if d.State == StateOnline && d.Certificate == "" {
		return fmt.Errorf("域名 %s 状态为 online 但未登记证书", d.Domain)
	}
	if d.CertificateExpiresAt != "" {
		if _, err := time.Parse(time.RFC3339, d.CertificateExpiresAt); err != nil {
			return fmt.Errorf("域名 %s 的 certificate_expires_at 不是 RFC3339：%q", d.Domain, d.CertificateExpiresAt)
		}
	}
	if d.Cname != "" && (len(d.Cname) > 253 || strings.ContainsAny(d.Cname, "/ :")) {
		return fmt.Errorf("域名 %s 的 cname 不合法：%q（只要主机名，不带协议与端口）", d.Domain, d.Cname)
	}
	return nil
}

// ValidateDomains 校验域名清单：逐条结构 + 域名唯一。
func ValidateDomains(domains []Domain) error {
	seen := make(map[string]bool, len(domains))
	for _, d := range domains {
		if err := ValidateDomain(d); err != nil {
			return err
		}
		if seen[d.Domain] {
			return fmt.Errorf("域名重复：%s", d.Domain)
		}
		seen[d.Domain] = true
	}
	return nil
}

// ValidDomain 校验域名格式：小写标签以点分隔，至少两级，允许 *. 泛域名前缀。
func ValidDomain(s string) bool {
	if s == "" || len(s) > 253 {
		return false
	}
	name := s
	if strings.HasPrefix(name, "*.") {
		name = name[2:]
	}
	if name == "" || strings.Contains(name, "*") || strings.HasPrefix(name, ".") || strings.HasSuffix(name, ".") {
		return false
	}
	labels := strings.Split(name, ".")
	if len(labels) < 2 {
		return false
	}
	for _, l := range labels {
		if len(l) == 0 || len(l) > 63 {
			return false
		}
		if l[0] == '-' || l[len(l)-1] == '-' {
			return false
		}
		for i := 0; i < len(l); i++ {
			c := l[i]
			if !((c >= 'a' && c <= 'z') || (c >= '0' && c <= '9') || c == '-') {
				return false
			}
		}
	}
	return true
}

// ValidBucket 校验 OSS 回源桶名：3-63 位小写字母、数字、连字符，首尾为字母或数字。
func ValidBucket(s string) bool {
	return len(s) >= 3 && len(s) <= 63 && bucketPattern.MatchString(s)
}

// FieldDiff 是单个字段的期望值与观测值差异。
type FieldDiff struct {
	Field    string `json:"field"`
	Desired  any    `json:"desired"`
	Observed any    `json:"observed"`
}

// FieldDiffs 比较两个域名的全部正本字段。
func FieldDiffs(a, b Domain) []FieldDiff {
	out := make([]FieldDiff, 0)
	add := func(field string, av, bv any) {
		if av != bv {
			out = append(out, FieldDiff{Field: field, Desired: av, Observed: bv})
		}
	}
	add("origin_bucket", a.OriginBucket, b.OriginBucket)
	add("cache_policy", a.CachePolicy, b.CachePolicy)
	add("certificate", a.Certificate, b.Certificate)
	add("certificate_expires_at", a.CertificateExpiresAt, b.CertificateExpiresAt)
	add("cname", a.Cname, b.Cname)
	add("state", a.State, b.State)
	return out
}

// ChangedFields 返回两次正本之间变化的字段名。
func ChangedFields(before, after Domain) []string {
	diffs := FieldDiffs(before, after)
	fields := make([]string, 0, len(diffs))
	for _, d := range diffs {
		fields = append(fields, d.Field)
	}
	return fields
}

// DriftItem 是一条域名的漂移。
type DriftItem struct {
	ID     string      `json:"id"`
	State  string      `json:"state"`
	Fields []FieldDiff `json:"fields,omitempty"`
}

// 漂移状态。
const (
	DriftMissing = "missing"
	DriftExtra   = "extra"
	DriftChanged = "changed"
)

// Drift 计算 desired 与最近观测的差异（按域名配对）。
func Drift(desired []Domain, observed []Domain) []DriftItem {
	desiredByDomain := make(map[string]Domain, len(desired))
	observedByDomain := make(map[string]Domain, len(observed))
	for _, d := range desired {
		desiredByDomain[d.Domain] = d
	}
	for _, o := range observed {
		observedByDomain[o.Domain] = o
	}

	out := make([]DriftItem, 0)
	for _, d := range desired {
		o, ok := observedByDomain[d.Domain]
		if !ok {
			out = append(out, DriftItem{ID: d.Domain, State: DriftMissing})
			continue
		}
		if diffs := FieldDiffs(d, o); len(diffs) > 0 {
			out = append(out, DriftItem{ID: d.Domain, State: DriftChanged, Fields: diffs})
		}
	}
	for _, o := range observed {
		if _, ok := desiredByDomain[o.Domain]; !ok {
			out = append(out, DriftItem{ID: o.Domain, State: DriftExtra})
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].ID < out[j].ID })
	return out
}
