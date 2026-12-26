package cdn

import "testing"

func testDomain(domain, bucket, cert, state string) Domain {
	return Domain{
		Domain:       domain,
		OriginBucket: bucket,
		CachePolicy:  "default",
		Certificate:  cert,
		State:        state,
	}
}

func TestValidDomain(t *testing.T) {
	tests := []struct {
		domain string
		want   bool
	}{
		{"example.com", true},
		{"www.example.com", true},
		{"*.example.com", true},
		{"a.b", true},
		{"localhost", false},
		{"", false},
		{"-bad.com", false},
		{"bad-.com", false},
		{"bad..com", false},
		{".example.com", false},
		{"example.com.", false},
		{"example.com/path", false},
		{"EXAMPLE.COM", false},
	}
	for _, tt := range tests {
		if got := ValidDomain(tt.domain); got != tt.want {
			t.Errorf("ValidDomain(%q) = %v, 期望 %v", tt.domain, got, tt.want)
		}
	}
}

func TestValidBucket(t *testing.T) {
	tests := []struct {
		bucket string
		want   bool
	}{
		{"abc", true},
		{"qtcloud-infra", true},
		{"a1-b2-c3", true},
		{"ab", false},
		{"-abc", false},
		{"abc-", false},
		{"Abc", false},
		{"abc_def", false},
	}
	for _, tt := range tests {
		if got := ValidBucket(tt.bucket); got != tt.want {
			t.Errorf("ValidBucket(%q) = %v, 期望 %v", tt.bucket, got, tt.want)
		}
	}
}

func TestValidateDomains(t *testing.T) {
	tests := []struct {
		name    string
		domains []Domain
		wantErr bool
	}{
		{
			name:    "valid online",
			domains: []Domain{testDomain("example.com", "bucket-1", "cert-1", "online")},
		},
		{
			name:    "offline without certificate",
			domains: []Domain{testDomain("example.com", "bucket-1", "", "offline")},
		},
		{
			name:    "online without certificate",
			domains: []Domain{testDomain("example.com", "bucket-1", "", "online")},
			wantErr: true,
		},
		{
			name:    "duplicate domain",
			domains: []Domain{testDomain("example.com", "bucket-1", "cert-1", "online"), testDomain("example.com", "bucket-2", "cert-1", "online")},
			wantErr: true,
		},
		{
			name:    "bad bucket",
			domains: []Domain{testDomain("example.com", "BUCKET", "cert-1", "online")},
			wantErr: true,
		},
		{
			name:    "bad state",
			domains: []Domain{testDomain("example.com", "bucket-1", "cert-1", "up")},
			wantErr: true,
		},
		{
			name:    "bad domain",
			domains: []Domain{testDomain("localhost", "bucket-1", "cert-1", "online")},
			wantErr: true,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			err := ValidateDomains(tt.domains)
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
	desired := []Domain{
		testDomain("a.example.com", "bucket-a", "cert-1", "online"),
		testDomain("b.example.com", "bucket-b", "cert-1", "online"),
	}
	observed := []Domain{
		testDomain("a.example.com", "bucket-a", "cert-1", "offline"),
		testDomain("c.example.com", "bucket-c", "cert-1", "online"),
	}
	items := Drift(desired, observed)
	byID := make(map[string]DriftItem, len(items))
	for _, it := range items {
		byID[it.ID] = it
	}
	if got := byID["a.example.com"].State; got != DriftChanged {
		t.Fatalf("a 状态 = %q", got)
	}
	if got := byID["b.example.com"].State; got != DriftMissing {
		t.Fatalf("b 状态 = %q", got)
	}
	if got := byID["c.example.com"].State; got != DriftExtra {
		t.Fatalf("c 状态 = %q", got)
	}
}

func TestChangedFields(t *testing.T) {
	a := testDomain("a.example.com", "bucket-a", "cert-1", "online")
	b := a
	b.OriginBucket = "bucket-b"
	b.State = "offline"
	fields := ChangedFields(a, b)
	if len(fields) != 2 || fields[0] != "origin_bucket" || fields[1] != "state" {
		t.Fatalf("ChangedFields = %v", fields)
	}
}
