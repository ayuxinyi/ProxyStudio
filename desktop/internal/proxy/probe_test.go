package proxy

import (
	"context"
	"net/http"
	"net/http/httptest"
	"net/url"
	"testing"
)

func TestHTTPProbeUsesExplicitProxy(t *testing.T) {
	for _, status := range []int{204, 302, 407, 502} {
		t.Run(http.StatusText(status), func(t *testing.T) {
			calls := 0
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				calls++
				if r.URL.Host != "probe.invalid" {
					t.Errorf("unexpected target: %s", r.URL)
				}
				w.Header().Set("Location", "http://must-not-follow.invalid")
				w.WriteHeader(status)
			}))
			defer server.Close()
			u, _ := url.Parse(server.URL)
			r := probeHTTP(context.Background(), server.URL, "http://probe.invalid/test", &http.Transport{Proxy: http.ProxyURL(u)})
			if r.Success != (status == 204) || calls != 1 || r.Endpoint != server.URL || r.CheckedAt.IsZero() {
				t.Fatalf("unexpected result: %+v, calls %d", r, calls)
			}
		})
	}
}

func TestHTTPProbeCancellationAndValidation(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	u, _ := url.Parse("http://127.0.0.1:1")
	r := probeHTTP(ctx, u.String(), "https://probe.invalid", &http.Transport{Proxy: http.ProxyURL(u)})
	if r.Success || r.Message == "" {
		t.Fatalf("unexpected result: %+v", r)
	}
	if _, err := TestHTTPProxy(ctx, Settings{HTTP: "invalid"}); err == nil {
		t.Fatal("invalid endpoint accepted")
	}
}
