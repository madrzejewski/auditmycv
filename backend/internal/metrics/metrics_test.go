package metrics

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/prometheus/client_golang/prometheus/testutil"
)

type testKey struct{}

func TestRouteLabels(t *testing.T) {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /api/scans/{id}", func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(http.StatusTeapot) })
	// An inner middleware that copies the request, as sessions do.
	inner := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		Route(mux).ServeHTTP(w, r.WithContext(context.WithValue(r.Context(), testKey{}, 1)))
	})
	h := Middleware(inner)
	for _, path := range []string{"/api/scans/123", "/api/scans/456", "/nope/random-1", "/nope/random-2"} {
		h.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest("GET", path, nil))
	}
	if got := testutil.ToFloat64(HTTPRequests.WithLabelValues("GET /api/scans/{id}", "418")); got != 2 {
		t.Fatalf("pattern label: got %v requests, want 2", got)
	}
	if got := testutil.ToFloat64(HTTPRequests.WithLabelValues("unmatched", "404")); got != 2 {
		t.Fatalf("unknown paths must share one label: got %v", got)
	}
}
