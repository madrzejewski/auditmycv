package captcha

import (
	"encoding/base64"
	"encoding/json"
	"errors"
	"testing"
	"time"
)

func solve(t *testing.T, c Challenge) string {
	t.Helper()
	for n := int64(0); n <= c.MaxNumber; n++ {
		if hash(c.Salt, n) == c.Challenge {
			b, _ := json.Marshal(Solution{Algorithm: c.Algorithm, Challenge: c.Challenge, Number: n, Salt: c.Salt, Signature: c.Signature})
			return base64.StdEncoding.EncodeToString(b)
		}
	}
	t.Fatal("no solution")
	return ""
}

func TestRoundTrip(t *testing.T) {
	i := New([]byte("k"), 2000, time.Minute)
	c, err := i.New()
	if err != nil {
		t.Fatal(err)
	}
	sig, _, err := i.Verify(solve(t, c))
	if err != nil || sig != c.Signature {
		t.Fatalf("verify: %v", err)
	}
}

func TestRejects(t *testing.T) {
	i := New([]byte("k"), 2000, time.Minute)
	c, _ := i.New()
	good := solve(t, c)
	if _, _, err := New([]byte("other key"), 2000, time.Minute).Verify(good); !errors.Is(err, ErrInvalid) {
		t.Errorf("wrong key: %v", err)
	}
	later := New([]byte("k"), 2000, time.Minute)
	later.now = func() time.Time { return time.Now().Add(2 * time.Minute) }
	if _, _, err := later.Verify(good); !errors.Is(err, ErrExpired) {
		t.Errorf("expired: %v", err)
	}
	var s Solution
	raw, _ := base64.StdEncoding.DecodeString(good)
	_ = json.Unmarshal(raw, &s)
	s.Number++
	b, _ := json.Marshal(s)
	if _, _, err := i.Verify(base64.StdEncoding.EncodeToString(b)); !errors.Is(err, ErrInvalid) {
		t.Errorf("wrong number: %v", err)
	}
	if _, _, err := i.Verify(""); !errors.Is(err, ErrMissing) {
		t.Errorf("missing: %v", err)
	}
}
