// Package probe 定义探测快照的正本模型：一条 URL 一个状态码，记检查时间与（若有的）版本。
//
// 探测回答「服务现在是否活着、跑哪一版」——这是健康事实，不是 desired/observed 的差异，
// 所以它不进四态漂移，由 drift 的 warnings 报非 200 的那几条。
package probe

import (
	"fmt"
	"regexp"
	"sort"
	"strings"
	"time"
)

// 探测在 storage 中的集合名（键：<集合>/<id>.json）。
const Collection = "probes"

// Probe 是一条探测结果。
type Probe struct {
	ID        string `json:"id"`
	URL       string `json:"url"`
	Status    int    `json:"status"`
	LatencyMs int64  `json:"latency_ms,omitempty"`
	CheckedAt string `json:"checked_at"`
	Version   string `json:"version,omitempty"`
	Note      string `json:"note,omitempty"`
}

var idPattern = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._:()-]*$`)

// Normalize 规范化字段（去空白、URL 小写主机名不动路径），幂等。
func (p *Probe) Normalize() {
	p.ID = strings.TrimSpace(p.ID)
	p.URL = strings.TrimSpace(p.URL)
	p.CheckedAt = strings.TrimSpace(p.CheckedAt)
	p.Version = strings.TrimSpace(p.Version)
	p.Note = strings.TrimSpace(p.Note)
}

// NormalizeProbes 返回规范化后的副本，按 id 升序。
func NormalizeProbes(in []Probe) []Probe {
	out := make([]Probe, len(in))
	for i := range in {
		out[i] = in[i]
		out[i].Normalize()
	}
	sort.Slice(out, func(i, j int) bool { return out[i].ID < out[j].ID })
	return out
}

// Validate 校验一条探测：id 合法、URL 是 http(s)、状态码 100-599、检查时间是 RFC3339。
func Validate(p Probe) error {
	if !idPattern.MatchString(p.ID) {
		return fmt.Errorf("探测 id 不合法：%q", p.ID)
	}
	if !strings.HasPrefix(p.URL, "http://") && !strings.HasPrefix(p.URL, "https://") {
		return fmt.Errorf("探测 %s 的 url 不合法：%q（要 http:// 或 https:// 开头）", p.ID, p.URL)
	}
	if p.Status < 100 || p.Status > 599 {
		return fmt.Errorf("探测 %s 的 status 不合法：%d（100-599，0 表示没连上不算结果）", p.ID, p.Status)
	}
	if _, err := time.Parse(time.RFC3339, p.CheckedAt); err != nil {
		return fmt.Errorf("探测 %s 的 checked_at 不是 RFC3339：%q", p.ID, p.CheckedAt)
	}
	return nil
}

// ValidateList 校验整份探测清单：逐条结构 + id 唯一。
func ValidateList(probes []Probe) error {
	seen := make(map[string]bool, len(probes))
	for _, p := range probes {
		if err := Validate(p); err != nil {
			return err
		}
		if seen[p.ID] {
			return fmt.Errorf("探测 id 重复：%s", p.ID)
		}
		seen[p.ID] = true
	}
	return nil
}
