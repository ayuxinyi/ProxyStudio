package proxy

import (
	"context"
	"fmt"
	"net/http"
	"net/url"
	"time"
)

const probeTarget = "https://www.gstatic.com/generate_204"

type ProbeResult struct {
	Endpoint   string    `json:"endpoint"`
	Target     string    `json:"target"`
	Success    bool      `json:"success"`
	Message    string    `json:"message"`
	DurationMS int64     `json:"durationMs"`
	CheckedAt  time.Time `json:"checkedAt"`
}

// Explicit proxy only: never fall back to the system proxy or a direct connection.
func probeHTTP(ctx context.Context, endpoint, target string, transport *http.Transport) ProbeResult {
	start := time.Now()
	r := ProbeResult{Endpoint: endpoint, Target: target, CheckedAt: start}
	defer transport.CloseIdleConnections()
	client := &http.Client{Transport: transport, Timeout: 10 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, target, nil)
	if err == nil {
		var response *http.Response
		response, err = client.Do(req)
		if err == nil {
			response.Body.Close()
			r.Success = response.StatusCode == http.StatusNoContent
			r.Message = fmt.Sprintf("测试目标返回 HTTP %d", response.StatusCode)
		}
	}
	if err != nil {
		r.Message = err.Error()
	}
	r.DurationMS = time.Since(start).Milliseconds()
	return r
}

func TestHTTPProxy(ctx context.Context, settings Settings) (ProbeResult, error) {
	if err := validateSettings(settings); err != nil {
		return ProbeResult{}, err
	}
	endpoint := "http://" + settings.HTTP
	u, err := url.Parse(endpoint)
	if err != nil {
		return ProbeResult{}, err
	}
	transport := &http.Transport{Proxy: http.ProxyURL(u), TLSHandshakeTimeout: 5 * time.Second, ResponseHeaderTimeout: 8 * time.Second}
	return probeHTTP(ctx, endpoint, probeTarget, transport), nil
}
