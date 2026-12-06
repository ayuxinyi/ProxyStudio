//go:build windows

package proxy

import (
	"bufio"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"
)

func TestRelayHTTPAndPrivacy(t *testing.T) {
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		if req.URL.Host != "target.invalid" || req.Header.Get("Proxy-Authorization") != "" || req.Header.Get("X-Hop") != "" {
			t.Error("proxy routing or hop headers incorrect")
		}
		body, _ := io.ReadAll(req.Body)
		if string(body) != "hello" {
			t.Error("body lost")
		}
		w.Write([]byte("world"))
	}))
	defer upstream.Close()
	r, err := newRelay("a", "Test", strings.TrimPrefix(upstream.URL, "http://"))
	if err != nil {
		t.Fatal(err)
	}
	defer r.close()
	u, _ := url.Parse("http://" + r.state.Endpoint)
	transport := &http.Transport{Proxy: http.ProxyURL(u)}
	defer transport.CloseIdleConnections()
	client := &http.Client{Transport: transport, Timeout: 3 * time.Second}
	req, _ := http.NewRequest("POST", "http://target.invalid/private?token=secret", strings.NewReader("hello"))
	req.Header.Set("Proxy-Authorization", "secret")
	req.Header.Set("Connection", "X-Hop")
	req.Header.Set("X-Hop", "secret")
	response, err := client.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	body, _ := io.ReadAll(response.Body)
	response.Body.Close()
	if string(body) != "world" {
		t.Fatal("response lost")
	}
	s := r.snapshot()
	if s.Upload <= 5 || s.Download <= 5 || s.Requests != 1 || s.Logs[0].Target != "target.invalid" {
		t.Fatalf("bad statistics: %+v", s)
	}
	r.close()
	if r.snapshot().Open {
		t.Fatal("closed relay marked open")
	}
}

func TestRelayCONNECTAndShutdown(t *testing.T) {
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		if req.Method != "CONNECT" || req.Host != "target.invalid:443" {
			t.Error("bad CONNECT")
		}
		c, rw, err := w.(http.Hijacker).Hijack()
		if err != nil {
			return
		}
		defer c.Close()
		rw.WriteString("HTTP/1.1 200 Connection Established\r\n\r\n")
		rw.Flush()
		io.Copy(c, rw)
	}))
	defer upstream.Close()
	r, err := newRelay("a", "Test", strings.TrimPrefix(upstream.URL, "http://"))
	if err != nil {
		t.Fatal(err)
	}
	defer r.close()
	c, err := net.Dial("tcp", r.state.Endpoint)
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	c.SetDeadline(time.Now().Add(3 * time.Second))
	fmt.Fprint(c, "CONNECT target.invalid:443 HTTP/1.1\r\nHost: target.invalid:443\r\n\r\n")
	reader := bufio.NewReader(c)
	response, err := http.ReadResponse(reader, &http.Request{Method: "CONNECT"})
	if err != nil || response.StatusCode != 200 {
		t.Fatal("CONNECT failed", err)
	}
	c.Write([]byte("hello"))
	b := make([]byte, 5)
	if _, err = io.ReadFull(reader, b); err != nil || string(b) != "hello" {
		t.Fatal("tunnel not forwarded", err)
	}
	s := r.snapshot()
	// The peer can read the bytes before the writer goroutine records its successful write.
	deadline := time.Now().Add(time.Second)
	for s.Download < 5 && time.Now().Before(deadline) {
		time.Sleep(time.Millisecond)
		s = r.snapshot()
	}
	if s.Active != 1 || s.Upload != 5 || s.Download != 5 {
		t.Fatalf("bad tunnel stats: %+v", s)
	}
	r.close()
	if _, err = reader.ReadByte(); err == nil {
		t.Fatal("shutdown left hijacked connection open")
	}
}

func TestRelayFailureDoesNotConnectDirectly(t *testing.T) {
	target := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { t.Error("direct fallback used") }))
	defer target.Close()
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { http.Error(w, "reject", 407) }))
	defer upstream.Close()
	r, err := newRelay("a", "Test", strings.TrimPrefix(upstream.URL, "http://"))
	if err != nil {
		t.Fatal(err)
	}
	defer r.close()
	u, _ := url.Parse("http://" + r.state.Endpoint)
	tr := &http.Transport{Proxy: http.ProxyURL(u)}
	defer tr.CloseIdleConnections()
	client := &http.Client{Transport: tr, Timeout: 3 * time.Second}
	resp, err := client.Get(target.URL)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != 407 {
		t.Fatal("proxy failure hidden")
	}
}

func TestPreflightRejectsMissingSOCKS(t *testing.T) {
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	dead, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	addr := dead.Addr().String()
	dead.Close()
	s := Settings{HTTP: l.Addr().String(), SOCKS: addr}
	if err = checkLaunchEndpoints(ManagedApp{Mode: "Env"}, s); err == nil {
		t.Fatal("closed SOCKS accepted")
	}
	if err = checkLaunchEndpoints(ManagedApp{Mode: "Env", Monitor: true}, s); err != nil {
		t.Fatal("observation should only use HTTP upstream", err)
	}
}
