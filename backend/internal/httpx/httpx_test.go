package httpx

import (
	"net/http/httptest"
	"net/netip"
	"testing"
)

func TestClientIP(t *testing.T) {
	trusted := []netip.Prefix{netip.MustParsePrefix("10.0.0.0/8")}
	r := httptest.NewRequest("GET", "/", nil)
	r.RemoteAddr = "203.0.113.9:1234"
	r.Header.Set("X-Forwarded-For", "1.2.3.4")
	if got := ClientIP(r, trusted); got.String() != "203.0.113.9" {
		t.Errorf("untrusted peer: XFF believed (%s)", got)
	}
	r.RemoteAddr = "10.0.0.2:1234"
	r.Header.Set("X-Forwarded-For", "6.6.6.6, 198.51.100.7, 10.0.0.5")
	if got := ClientIP(r, trusted); got.String() != "198.51.100.7" {
		t.Errorf("trusted proxy: got %s", got)
	}
}

func TestIPSubjectGroupsIPv6(t *testing.T) {
	k := []byte("0123456789abcdef0123456789abcdef")
	a := IPSubject(k, netip.MustParseAddr("2001:db8:1:2::1"))
	b := IPSubject(k, netip.MustParseAddr("2001:db8:1:2:ffff::9"))
	c := IPSubject(k, netip.MustParseAddr("2001:db8:1:3::1"))
	if a != b || a == c {
		t.Errorf("/64 grouping broken: %s %s %s", a, b, c)
	}
}

func TestLimiterPeek(t *testing.T) {
	l := NewLimiter(0.0001, 2) // practically no refill
	if !l.Peek("k") {
		t.Fatal("unknown key should have tokens")
	}
	l.Allow("k")
	l.Allow("k")
	if l.Peek("k") {
		t.Fatal("exhausted key should be refused")
	}
	if !l.Peek("other") {
		t.Fatal("keys are independent")
	}
}
