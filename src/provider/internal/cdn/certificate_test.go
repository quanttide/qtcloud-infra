package cdn

import "testing"

func TestCertificateAndCnameFields(t *testing.T) {
	d := Domain{Domain: "code.cloud.quanttide.com", OriginBucket: "qtcloud-code-site", Certificate: "*.cloud.quanttide.com", State: StateOnline}
	d.Normalize()
	if err := ValidateDomain(d); err != nil {
		t.Fatalf("只填老字段应照旧合法：%v", err)
	}

	d.CertificateExpiresAt = " 2027-03-08T08:55:34Z "
	d.Cname = " Code.cloud.quanttide.com.W.kunlunea.com "
	d.Normalize()
	if d.CertificateExpiresAt != "2027-03-08T08:55:34Z" {
		t.Fatalf("certificate_expires_at 应去空白：%q", d.CertificateExpiresAt)
	}
	if d.Cname != "code.cloud.quanttide.com.w.kunlunea.com" {
		t.Fatalf("cname 应小写：%q", d.Cname)
	}
	if err := ValidateDomain(d); err != nil {
		t.Fatalf("合法证书字段被判错：%v", err)
	}

	bad := d
	bad.CertificateExpiresAt = "2027-03-08"
	if err := ValidateDomain(bad); err == nil {
		t.Fatal("非 RFC3339 的 certificate_expires_at 应被拦下")
	}
	badCname := d
	badCname.Cname = "https://code.cloud.quanttide.com/"
	if err := ValidateDomain(badCname); err == nil {
		t.Fatal("带协议的 cname 应被拦下")
	}

	other := d
	other.CertificateExpiresAt = "2027-04-01T00:00:00Z"
	diffs := FieldDiffs(d, other)
	if len(diffs) != 1 || diffs[0].Field != "certificate_expires_at" {
		t.Fatalf("FieldDiffs = %+v，期望只有 certificate_expires_at", diffs)
	}
}
