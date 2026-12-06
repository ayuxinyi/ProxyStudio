//go:build windows

package proxy

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"sort"
	"strings"
	"sync"
	"time"
)

type TrafficLog struct {
	Done       bool      `json:"done"`
	ID         uint64    `json:"id"`
	Started    time.Time `json:"started"`
	Method     string    `json:"method"`
	Target     string    `json:"target"`
	Status     string    `json:"status"`
	Upload     int64     `json:"upload"`
	Download   int64     `json:"download"`
	DurationMS int64     `json:"durationMs"`
}
type TrafficSession struct {
	AppID    string       `json:"appId"`
	Name     string       `json:"name"`
	Endpoint string       `json:"endpoint"`
	Upstream string       `json:"upstream"`
	Started  time.Time    `json:"started"`
	Open     bool         `json:"open"`
	Active   int          `json:"active"`
	Requests uint64       `json:"requests"`
	Upload   int64        `json:"upload"`
	Download int64        `json:"download"`
	Logs     []TrafficLog `json:"logs"`
}
type relay struct {
	ledger    *trafficLedger
	handlers  sync.WaitGroup
	mu        sync.Mutex
	state     TrafficSession
	server    *http.Server
	transport *http.Transport
	conns     map[net.Conn]bool
	slots     chan struct{}
}

func newRelay(id, name, upstream string) (*relay, error) {
	return newRelayWithLedger(id, name, upstream, nil)
}
func newRelayWithLedger(id, name, upstream string, ledger *trafficLedger) (*relay, error) {
	l, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		return nil, err
	}
	u := &url.URL{Scheme: "http", Host: upstream}
	r := &relay{ledger: ledger, state: TrafficSession{AppID: id, Name: name, Endpoint: l.Addr().String(), Upstream: upstream, Started: time.Now(), Open: true, Logs: []TrafficLog{}}, conns: map[net.Conn]bool{}, slots: make(chan struct{}, 64)}
	// HTTP connections are not pooled across requests: each counter belongs to one log entry.
	r.transport = &http.Transport{Proxy: http.ProxyURL(u), DisableKeepAlives: true, DisableCompression: true, ResponseHeaderTimeout: 30 * time.Second, DialContext: func(ctx context.Context, network, address string) (net.Conn, error) {
		c, e := (&net.Dialer{Timeout: 10 * time.Second}).DialContext(ctx, network, address)
		if e != nil {
			return nil, e
		}
		id, _ := ctx.Value(trafficCounterKey{}).(uint64)
		return &meteredConn{Conn: c, r: r, id: id}, nil
	}}
	r.server = &http.Server{Handler: r, ReadHeaderTimeout: 10 * time.Second, IdleTimeout: 60 * time.Second, MaxHeaderBytes: 64 << 10, ConnState: func(c net.Conn, s http.ConnState) {
		r.mu.Lock()
		defer r.mu.Unlock()
		if s == http.StateClosed {
			delete(r.conns, c)
		} else {
			r.conns[c] = true
		}
	}}
	go r.server.Serve(l)
	return r, nil
}
func (r *relay) close() {
	r.mu.Lock()
	r.state.Open = false
	conns := make([]net.Conn, 0, len(r.conns))
	for c := range r.conns {
		conns = append(conns, c)
	}
	r.mu.Unlock()
	r.server.Close()
	r.transport.CloseIdleConnections()
	for _, c := range conns {
		c.Close()
	}
	r.handlers.Wait()
}
func (r *relay) snapshot() TrafficSession {
	r.mu.Lock()
	defer r.mu.Unlock()
	s := r.state
	s.Logs = append([]TrafficLog{}, r.state.Logs...)
	for i := range s.Logs {
		if !s.Logs[i].Done {
			s.Logs[i].DurationMS = time.Since(s.Logs[i].Started).Milliseconds()
		}
	}
	return s
}
func (r *relay) bytes(id uint64, n int, up bool) {
	if n <= 0 {
		return
	}
	if r.ledger != nil {
		r.ledger.add(r.state.AppID, r.state.Name, n, up)
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if up {
		r.state.Upload += int64(n)
	} else {
		r.state.Download += int64(n)
	}
	for i := range r.state.Logs {
		if r.state.Logs[i].ID == id {
			if up {
				r.state.Logs[i].Upload += int64(n)
			} else {
				r.state.Logs[i].Download += int64(n)
			}
			break
		}
	}
}
func (r *relay) status(id uint64, value string, done bool) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if done {
		r.state.Active--
	}
	for i := range r.state.Logs {
		if r.state.Logs[i].ID == id {
			r.state.Logs[i].Status = value
			r.state.Logs[i].Done = done
			r.state.Logs[i].DurationMS = time.Since(r.state.Logs[i].Started).Milliseconds()
			break
		}
	}
}

type trafficCounterKey struct{}
type meteredConn struct {
	net.Conn
	r  *relay
	id uint64
}

func (c *meteredConn) Write(p []byte) (int, error) {
	n, e := c.Conn.Write(p)
	c.r.bytes(c.id, n, true)
	return n, e
}
func (c *meteredConn) Read(p []byte) (int, error) {
	n, e := c.Conn.Read(p)
	c.r.bytes(c.id, n, false)
	return n, e
}

type measuredWriter struct {
	io.Writer
	r  *relay
	id uint64
	up bool
}

func (w measuredWriter) Write(p []byte) (int, error) {
	n, e := w.Writer.Write(p)
	w.r.bytes(w.id, n, w.up)
	return n, e
}

type flushWriter struct{ http.ResponseWriter }

func (w flushWriter) Write(p []byte) (int, error) {
	n, err := w.ResponseWriter.Write(p)
	if err == nil {
		err = http.NewResponseController(w.ResponseWriter).Flush()
	}
	return n, err
}

func stripHop(h http.Header) {
	for _, v := range h.Values("Connection") {
		for _, key := range strings.Split(v, ",") {
			h.Del(strings.TrimSpace(key))
		}
	}
	for _, key := range []string{"Connection", "Proxy-Connection", "Keep-Alive", "Proxy-Authenticate", "Proxy-Authorization", "TE", "Trailer", "Transfer-Encoding", "Upgrade"} {
		h.Del(key)
	}
}
func (r *relay) ServeHTTP(w http.ResponseWriter, req *http.Request) {
	if req.Method != http.MethodConnect && (req.URL.Scheme != "http" || req.URL.Host == "" || req.URL.User != nil) {
		http.Error(w, "HTTP proxy requests only", 400)
		return
	}
	target := req.URL.Host
	if req.Method == http.MethodConnect {
		target = req.Host
		if _, _, err := net.SplitHostPort(target); err != nil {
			http.Error(w, "CONNECT requires host:port", 400)
			return
		}
	}
	if len(target) > 512 {
		http.Error(w, "Target too long", 400)
		return
	}
	select {
	case r.slots <- struct{}{}:
		defer func() { <-r.slots }()
	default:
		http.Error(w, "Too many connections", 503)
		return
	}
	r.mu.Lock()
	if !r.state.Open {
		r.mu.Unlock()
		http.Error(w, "Relay closed", 503)
		return
	}
	r.handlers.Add(1)
	defer r.handlers.Done()
	r.state.Requests++
	id := r.state.Requests
	r.state.Active++
	r.state.Logs = append(r.state.Logs, TrafficLog{ID: id, Started: time.Now(), Method: req.Method, Target: target, Status: "连接中"})
	if len(r.state.Logs) > 200 {
		r.state.Logs = r.state.Logs[len(r.state.Logs)-200:]
	}
	r.mu.Unlock()
	status := "已结束"
	defer func() { r.status(id, status, true) }()
	if req.Method == http.MethodConnect {
		if err := r.tunnel(w, req, id); err != nil {
			status = "隧道失败或中断"
		}
		return
	}
	copyReq := req.Clone(context.WithValue(req.Context(), trafficCounterKey{}, id))
	copyReq.RequestURI = ""
	stripHop(copyReq.Header)

	resp, err := r.transport.RoundTrip(copyReq)
	if err != nil {
		status = "上游请求失败"
		http.Error(w, "Upstream proxy request failed", 502)
		return
	}
	defer resp.Body.Close()
	stripHop(resp.Header)
	for k, values := range resp.Header {
		for _, v := range values {
			w.Header().Add(k, v)
		}
	}
	w.WriteHeader(resp.StatusCode)
	status = fmt.Sprintf("HTTP %d", resp.StatusCode)
	r.status(id, status, false)
	if _, err = io.Copy(flushWriter{w}, resp.Body); err != nil {
		status += " · 传输中断"
	}
}

func (r *relay) tunnel(w http.ResponseWriter, req *http.Request, id uint64) error {
	ctx, cancel := context.WithTimeout(req.Context(), 10*time.Second)
	defer cancel()
	c, err := (&net.Dialer{}).DialContext(ctx, "tcp", r.state.Upstream)
	if err != nil {
		http.Error(w, "Upstream unavailable", 502)
		return err
	}
	defer c.Close()
	r.mu.Lock()
	if !r.state.Open {
		r.mu.Unlock()
		http.Error(w, "Relay closed", 503)
		return errors.New("closed")
	}
	r.conns[c] = true
	r.mu.Unlock()
	defer func() { r.mu.Lock(); delete(r.conns, c); r.mu.Unlock() }()
	c.SetDeadline(time.Now().Add(10 * time.Second))
	connect := &http.Request{Method: http.MethodConnect, URL: &url.URL{Opaque: req.Host}, Host: req.Host, Header: make(http.Header)}
	if err = connect.Write(c); err != nil {
		http.Error(w, "Upstream write failed", 502)
		return err
	}
	br := bufio.NewReader(c)
	response, err := http.ReadResponse(br, connect)
	if err != nil {
		http.Error(w, "Upstream handshake failed", 502)
		return err
	}
	if response.StatusCode != 200 {
		response.Body.Close()
		http.Error(w, "Upstream rejected tunnel", 502)
		return fmt.Errorf("CONNECT %d", response.StatusCode)
	}
	h, ok := w.(http.Hijacker)
	if !ok {
		return errors.New("hijack unavailable")
	}
	client, rw, err := h.Hijack()
	if err != nil {
		return err
	}
	defer func() { client.Close(); r.mu.Lock(); delete(r.conns, client); r.mu.Unlock() }()
	if _, err = rw.WriteString("HTTP/1.1 200 Connection Established\r\n\r\n"); err != nil {
		return err
	}
	if err = rw.Flush(); err != nil {
		return err
	}
	c.SetDeadline(time.Time{})
	r.status(id, "隧道传输中", false)
	finished := make(chan error, 1)
	go func() {
		_, e := io.Copy(measuredWriter{c, r, id, true}, rw)
		if tcp, ok := c.(*net.TCPConn); ok {
			tcp.CloseWrite()
		} else {
			c.Close()
		}
		finished <- e
	}()
	_, downErr := io.Copy(measuredWriter{client, r, id, false}, br)
	client.Close()
	c.Close()
	upErr := <-finished
	if downErr != nil {
		return downErr
	}
	return upErr
}

func (a *Apps) Traffic() []TrafficSession {
	a.mu.Lock()
	defer a.mu.Unlock()
	result := []TrafficSession{}
	for _, r := range a.relays {
		result = append(result, r.snapshot())
	}
	sort.Slice(result, func(i, j int) bool { return result[i].Started.After(result[j].Started) })
	return result
}
