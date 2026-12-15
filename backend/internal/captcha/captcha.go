// Package captcha is an invisible proof-of-work challenge, compatible in
// spirit with ALTCHA (https://altcha.org, MIT): no image to read, no puzzle,
// no third-party service, no cookie. The browser spends about half a second
// finding a number; a script that wants to send thousands of requests pays
// that price thousands of times, on top of the rate limits.
//
//	challenge = hex(SHA-256(salt + number)),  number secret in [0, max]
//	signature = hex(HMAC-SHA-256(key, challenge))
//
// The salt carries its expiry; a solved challenge is accepted once (the
// caller records the signature).
package captcha

import (
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"math/big"
	"net/url"
	"strconv"
	"strings"
	"time"
)

// Challenge is what the browser receives.
type Challenge struct {
	Algorithm string `json:"algorithm"`
	Challenge string `json:"challenge"`
	MaxNumber int64  `json:"maxnumber"`
	Salt      string `json:"salt"`
	Signature string `json:"signature"`
}

// Solution is what the browser sends back (base64 JSON, X-Captcha header).
type Solution struct {
	Algorithm string `json:"algorithm"`
	Challenge string `json:"challenge"`
	Number    int64  `json:"number"`
	Salt      string `json:"salt"`
	Signature string `json:"signature"`
}

type Issuer struct {
	key       []byte
	maxNumber int64
	ttl       time.Duration
	now       func() time.Time
}

// New returns an issuer. maxNumber sets the work (the browser tries max/2
// numbers on average); 50 000 is about half a second.
func New(key []byte, maxNumber int64, ttl time.Duration) *Issuer {
	return &Issuer{key: key, maxNumber: maxNumber, ttl: ttl, now: time.Now}
}

func (i *Issuer) sign(s string) string {
	m := hmac.New(sha256.New, i.key)
	m.Write([]byte(s))
	return hex.EncodeToString(m.Sum(nil))
}

func hash(salt string, n int64) string {
	sum := sha256.Sum256([]byte(salt + strconv.FormatInt(n, 10)))
	return hex.EncodeToString(sum[:])
}

// New creates a challenge.
func (i *Issuer) New() (Challenge, error) {
	raw := make([]byte, 12)
	if _, err := rand.Read(raw); err != nil {
		return Challenge{}, err
	}
	n, err := rand.Int(rand.Reader, big.NewInt(i.maxNumber+1))
	if err != nil {
		return Challenge{}, err
	}
	salt := hex.EncodeToString(raw) + "?expires=" + strconv.FormatInt(i.now().Add(i.ttl).Unix(), 10)
	ch := hash(salt, n.Int64())
	return Challenge{Algorithm: "SHA-256", Challenge: ch, MaxNumber: i.maxNumber, Salt: salt, Signature: i.sign(ch)}, nil
}

var (
	ErrMissing = errors.New("captcha missing")
	ErrInvalid = errors.New("captcha invalid")
	ErrExpired = errors.New("captcha expired")
)

// Verify checks a solution (the X-Captcha header value) and returns its
// signature and expiry, to be recorded as used.
func (i *Issuer) Verify(header string) (signature string, expires time.Time, err error) {
	if header == "" {
		return "", time.Time{}, ErrMissing
	}
	if len(header) > 2048 {
		return "", time.Time{}, ErrInvalid
	}
	data, err := base64.StdEncoding.DecodeString(header)
	if err != nil {
		return "", time.Time{}, ErrInvalid
	}
	var s Solution
	if json.Unmarshal(data, &s) != nil || s.Algorithm != "SHA-256" || s.Number < 0 || s.Number > i.maxNumber {
		return "", time.Time{}, ErrInvalid
	}
	_, query, ok := strings.Cut(s.Salt, "?")
	if !ok {
		return "", time.Time{}, ErrInvalid
	}
	params, err := url.ParseQuery(query)
	if err != nil {
		return "", time.Time{}, ErrInvalid
	}
	exp, err := strconv.ParseInt(params.Get("expires"), 10, 64)
	if err != nil {
		return "", time.Time{}, ErrInvalid
	}
	expires = time.Unix(exp, 0)
	if i.now().After(expires) {
		return "", time.Time{}, ErrExpired
	}
	if !hmac.Equal([]byte(i.sign(s.Challenge)), []byte(s.Signature)) || !hmac.Equal([]byte(hash(s.Salt, s.Number)), []byte(s.Challenge)) {
		return "", time.Time{}, ErrInvalid
	}
	return s.Signature, expires, nil
}
