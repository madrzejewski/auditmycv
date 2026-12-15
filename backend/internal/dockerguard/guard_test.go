package dockerguard

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

type roundTripFunc func(*http.Request) (*http.Response, error)

func (f roundTripFunc) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func TestContainerOperationsUseInspectedID(t *testing.T) {
	id := strings.Repeat("a", 64)
	g := Guard{client: &http.Client{Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
		if r.URL.Path != "/containers/atscan-example/json" {
			t.Fatal(r.URL.Path)
		}
		return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(`{"Id":"` + id + `","Config":{"Labels":{"org.atscan.sandbox":"1"}}}`))}, nil
	})}}
	r := httptest.NewRequest(http.MethodPost, "/v1.47/containers/atscan-example/start", nil)
	out, _ := http.NewRequestWithContext(context.Background(), r.Method, "http://docker"+r.URL.Path, nil)
	if err := g.allow(r, out, "/containers/atscan-example/start"); err != nil {
		t.Fatal(err)
	}
	if out.URL.Path != "/v1.47/containers/"+id+"/start" {
		t.Fatal(out.URL.Path)
	}
}

func TestAttachRequiresProtocolSwitch(t *testing.T) {
	for _, tc := range []struct {
		status              int
		connection, upgrade string
		allowed             bool
	}{
		{101, "keep-alive, Upgrade", "tcp", true},
		{200, "Upgrade", "tcp", false},
		{101, "keep-alive", "tcp", false},
		{101, "Upgrade", "", false},
	} {
		response := http.Response{StatusCode: tc.status, Header: http.Header{}}
		response.Header.Set("Connection", tc.connection)
		response.Header.Set("Upgrade", tc.upgrade)
		if acceptedAttach(&response) != tc.allowed {
			t.Errorf("unexpected attach decision for %d %q %q", tc.status, tc.connection, tc.upgrade)
		}
	}
}
