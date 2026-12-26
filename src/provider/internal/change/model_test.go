package change

import "testing"

func TestValidStatus(t *testing.T) {
	for _, s := range []string{"pending", "applied", "failed", " Applied ", "PENDING"} {
		if !ValidStatus(s) {
			t.Errorf("ValidStatus(%q) = false, 期望 true", s)
		}
	}
	for _, s := range []string{"", "done", "ok"} {
		if ValidStatus(s) {
			t.Errorf("ValidStatus(%q) = true, 期望 false", s)
		}
	}
}

func TestValidKind(t *testing.T) {
	for _, s := range []string{KindGatewayRoute, KindCDNDomain, "GATEWAY_ROUTE"} {
		if !ValidKind(s) {
			t.Errorf("ValidKind(%q) = false, 期望 true", s)
		}
	}
	for _, s := range []string{"", "route", "domain"} {
		if ValidKind(s) {
			t.Errorf("ValidKind(%q) = true, 期望 false", s)
		}
	}
}
