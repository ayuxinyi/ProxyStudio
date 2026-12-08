package proxy

import (
	"bufio"
	"context"
	"crypto/tls"
	"crypto/x509"
	"encoding/json"
	"encoding/pem"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"os/exec"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

// The reference implementation is unchanged. All servers and forwarded tunnel
// destinations are loopback fixtures, never the production Internet target.
func TestRustHTTPProxyMatchesGo(t *testing.T) {
	executable := os.Getenv("PROXYSTUDIO_RUST_HTTP")
	if executable == "" {
		t.Skip("set PROXYSTUDIO_RUST_HTTP to proxy-http-check")
	}
	runRust := func(t *testing.T, input map[string]any) (ProbeResult, string) {
		t.Helper()
		ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
		defer cancel()
		data, _ := json.Marshal(input)
		cmd := exec.CommandContext(ctx, executable)
		cmd.Stdin = strings.NewReader(string(data) + "\n")
		output, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("Rust checker: %v: %s", err, output)
		}
		var wire struct {
			Value ProbeResult `json:"value"`
			Error string      `json:"error"`
		}
		if err := json.Unmarshal(output, &wire); err != nil {
			t.Fatalf("Rust JSON: %v: %s", err, output)
		}
		return wire.Value, wire.Error
	}
	transport := func(endpoint string, roots *x509.CertPool) *http.Transport {
		u, err := url.Parse(endpoint)
		if err != nil {
			t.Fatal(err)
		}
		return &http.Transport{Proxy: http.ProxyURL(u), TLSHandshakeTimeout: 5 * time.Second,
			ResponseHeaderTimeout: 8 * time.Second, TLSClientConfig: &tls.Config{RootCAs: roots, MinVersion: tls.VersionTLS12}}
	}
	compare := func(t *testing.T, endpoint, target string, roots *x509.CertPool, rootPEM string, success bool, status int) {
		t.Helper()
		goResult := probeHTTP(context.Background(), endpoint, target, transport(endpoint, roots))
		rustResult, err := runRust(t, map[string]any{"http": strings.TrimPrefix(endpoint, "http://"), "target": target, "rootPem": rootPEM})
		if err != "" {
			t.Fatal(err)
		}
		for name, result := range map[string]ProbeResult{"Go": goResult, "Rust": rustResult} {
			if result.Success != success || result.Endpoint != endpoint || result.Target != target || result.Message == "" || result.CheckedAt.IsZero() || result.DurationMS < 0 {
				t.Fatalf("%s result: %+v", name, result)
			}
			if status != 0 && result.Message != fmt.Sprintf("测试目标返回 HTTP %d", status) {
				t.Fatalf("%s status message: %s", name, result.Message)
			}
		}
	}

	// Environment proxies and NO_PROXY must never change the explicit route.
	for _, key := range []string{"HTTP_PROXY", "HTTPS_PROXY", "ALL_PROXY", "http_proxy", "https_proxy", "all_proxy"} {
		t.Setenv(key, "http://127.0.0.1:1")
	}
	t.Setenv("NO_PROXY", "*")
	t.Setenv("no_proxy", "*")

	for _, status := range []int{204, 302, 407, 502} {
		t.Run(fmt.Sprintf("http_%d", status), func(t *testing.T) {
			var calls, redirectHits atomic.Int32
			redirect := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { redirectHits.Add(1) }))
			defer redirect.Close()
			proxy := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				calls.Add(1)
				if r.Method != "GET" || r.URL.String() != "http://probe.invalid/test?q=1" {
					t.Errorf("unexpected proxy request: %s %s", r.Method, r.URL)
				}
				w.Header().Set("Location", redirect.URL)
				w.WriteHeader(status)
			}))
			defer proxy.Close()
			compare(t, proxy.URL, "http://probe.invalid/test?q=1", nil, "", status == 204, status)
			if calls.Load() != 2 || redirectHits.Load() != 0 {
				t.Fatalf("proxy/redirect calls: %d/%d", calls.Load(), redirectHits.Load())
			}
		})
	}

	var originHits atomic.Int32
	origin := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		originHits.Add(1)
		if r.Method != "GET" || r.RequestURI != "/generate_204" {
			t.Errorf("unexpected TLS request: %s %s", r.Method, r.RequestURI)
		}
		w.WriteHeader(204)
	}))
	defer origin.Close()
	rootPEM := string(pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: origin.Certificate().Raw}))
	roots := x509.NewCertPool()
	roots.AppendCertsFromPEM([]byte(rootPEM))
	var connectCalls atomic.Int32
	proxy := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		connectCalls.Add(1)
		if r.Method != "CONNECT" || r.Host != strings.TrimPrefix(origin.URL, "https://") {
			t.Errorf("unexpected CONNECT: %s %s", r.Method, r.Host)
			w.WriteHeader(502)
			return
		}
		// Never dial a caller-controlled destination: this fixture has one origin.
		upstream, err := net.Dial("tcp", strings.TrimPrefix(origin.URL, "https://"))
		if err != nil {
			t.Error(err)
			w.WriteHeader(502)
			return
		}
		defer upstream.Close()
		client, buffered, err := w.(http.Hijacker).Hijack()
		if err != nil {
			t.Error(err)
			return
		}
		defer client.Close()
		_, _ = buffered.WriteString("HTTP/1.1 200 Connection Established\r\n\r\n")
		_ = buffered.Flush()
		done := make(chan struct{})
		go func() { _, _ = io.Copy(upstream, buffered); upstream.Close(); close(done) }()
		_, _ = io.Copy(client, upstream)
		client.Close()
		<-done
	}))
	defer proxy.Close()
	t.Run("https_connect_verified_root", func(t *testing.T) {
		compare(t, proxy.URL, origin.URL+"/generate_204", roots, rootPEM, true, 204)
		if originHits.Load() != 2 || connectCalls.Load() != 2 {
			t.Fatalf("origin/CONNECT: %d/%d", originHits.Load(), connectCalls.Load())
		}
	})
	t.Run("https_untrusted_certificate", func(t *testing.T) {
		compare(t, proxy.URL, origin.URL+"/generate_204", nil, "", false, 0)
		if originHits.Load() != 2 {
			t.Fatal("untrusted certificate reached HTTP handler")
		}
	})
	t.Run("https_hostname_verification", func(t *testing.T) {
		// httptest certificate contains example.com and 127.0.0.1, not localhost.
		u, _ := url.Parse(origin.URL)
		target := "https://localhost:" + u.Port() + "/generate_204"
		mismatchProxy := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			upstream, err := net.Dial("tcp", strings.TrimPrefix(origin.URL, "https://"))
			if err != nil {
				t.Error(err)
				return
			}
			defer upstream.Close()
			client, buffered, err := w.(http.Hijacker).Hijack()
			if err != nil {
				t.Error(err)
				return
			}
			defer client.Close()
			_, _ = buffered.WriteString("HTTP/1.1 200 OK\r\n\r\n")
			_ = buffered.Flush()
			done := make(chan struct{})
			go func() { _, _ = io.Copy(upstream, buffered); upstream.Close(); close(done) }()
			_, _ = io.Copy(client, upstream)
			client.Close()
			<-done
		}))
		defer mismatchProxy.Close()
		compare(t, mismatchProxy.URL, target, roots, rootPEM, false, 0)
		if originHits.Load() != 2 {
			t.Fatal("hostname mismatch reached HTTP handler")
		}
	})
	for _, status := range []int{204, 302, 407, 502} {
		t.Run(fmt.Sprintf("connect_%d", status), func(t *testing.T) {
			var calls atomic.Int32
			p := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				calls.Add(1)
				if r.Method != "CONNECT" {
					t.Error(r.Method)
				}
				w.Header().Set("Location", origin.URL)
				w.WriteHeader(status)
			}))
			defer p.Close()
			compare(t, p.URL, origin.URL+"/generate_204", roots, rootPEM, false, 0)
			if calls.Load() != 2 || originHits.Load() != 2 {
				t.Fatal("CONNECT rejection retried or reached origin")
			}
		})
	}
	t.Run("closed_proxy_never_falls_back", func(t *testing.T) {
		var hits atomic.Int32
		live := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { hits.Add(1); w.WriteHeader(204) }))
		defer live.Close()
		closed, err := net.Listen("tcp", "127.0.0.1:0")
		if err != nil {
			t.Fatal(err)
		}
		address := closed.Addr().String()
		closed.Close()
		compare(t, "http://"+address, live.URL, nil, "", false, 0)
		if hits.Load() != 0 {
			t.Fatal("direct target fallback")
		}
	})
	t.Run("validation_and_url_errors_before_connection", func(t *testing.T) {
		for _, settings := range []Settings{{HTTP: "bad", SOCKS: "bad"}, {HTTP: "localhost:+80", SOCKS: "bad"}, {HTTP: "localhost:+80"}, {HTTP: "[localhost]:80"}} {
			_, goError := TestHTTPProxy(context.Background(), settings)
			_, rustError := runRust(t, map[string]any{"http": settings.HTTP, "socks": settings.SOCKS})
			if goError == nil || rustError == "" {
				t.Fatalf("error channel mismatch: %+v: %v/%s", settings, goError, rustError)
			}
			for _, prefix := range []string{"HTTP:", "SOCKS:", "parse "} {
				if strings.HasPrefix(goError.Error(), prefix) != strings.HasPrefix(rustError, prefix) {
					t.Fatalf("validation order: %v/%s", goError, rustError)
				}
			}
		}
	})

	// Production deadlines, not shortened test substitutes. Each pair runs
	// against Go and Rust, and verifies peer sockets close after the deadline.
	for _, phase := range []struct {
		name    string
		seconds int
	}{{"tls", 5}, {"headers", 8}, {"total", 10}} {
		t.Run("timeout_"+phase.name, func(t *testing.T) {
			listener, err := net.Listen("tcp", "127.0.0.1:0")
			if err != nil {
				t.Fatal(err)
			}
			defer listener.Close()
			closed := make(chan error, 2)
			go func() {
				for i := 0; i < 2; i++ {
					connection, err := listener.Accept()
					if err != nil {
						closed <- err
						return
					}
					go func() {
						defer connection.Close()
						_ = connection.SetDeadline(time.Now().Add(14 * time.Second))
						request, err := http.ReadRequest(bufio.NewReader(connection))
						if err != nil {
							closed <- err
							return
						}
						request.Body.Close()
						if phase.name == "tls" {
							_, err = io.WriteString(connection, "HTTP/1.1 200 OK\r\n\r\n")
							if err != nil {
								closed <- err
								return
							}
						}
						_, err = io.Copy(io.Discard, connection)
						closed <- err
					}()
				}
			}()
			endpoint := "http://" + listener.Addr().String()
			target := "https://probe.invalid/generate_204"
			if phase.name == "headers" {
				target = "http://probe.invalid/generate_204"
			}
			goResult := probeHTTP(context.Background(), endpoint, target, transport(endpoint, nil))
			rustResult, rustError := runRust(t, map[string]any{"http": listener.Addr().String(), "target": target})
			if rustError != "" {
				t.Fatal(rustError)
			}
			for name, result := range map[string]ProbeResult{"Go": goResult, "Rust": rustResult} {
				if result.Success || result.Message == "" || result.DurationMS < int64(phase.seconds*1000-200) || result.DurationMS > int64(phase.seconds*1000+2000) {
					t.Fatalf("%s %s deadline: %+v", name, phase.name, result)
				}
			}
			for i := 0; i < 2; i++ {
				if err := <-closed; err != nil {
					t.Fatalf("socket not closed cleanly: %v", err)
				}
			}
		})
	}
}
