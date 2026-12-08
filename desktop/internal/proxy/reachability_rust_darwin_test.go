package proxy

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"os"
	"os/exec"
	"sync"
	"testing"
	"time"
)

// Real macOS loopback sockets, the unchanged Go reachable function, and the
// Rust adapter. This neither constructs a system store nor writes user config.
func TestRustReachabilityMatchesGo(t *testing.T) {
	executable := os.Getenv("PROXYSTUDIO_RUST_NETWORK")
	if executable == "" {
		t.Skip("set PROXYSTUDIO_RUST_NETWORK to proxy-network-check")
	}
	var wait sync.WaitGroup
	listen := func(address string) net.Listener {
		t.Helper()
		listener, err := net.Listen("tcp", address)
		if err != nil {
			t.Fatal(err)
		}
		wait.Add(1)
		go func() {
			defer wait.Done()
			for {
				connection, err := listener.Accept()
				if err != nil {
					return
				}
				_ = connection.SetReadDeadline(time.Now().Add(2 * time.Second))
				var one [1]byte
				n, err := connection.Read(one[:])
				connection.Close()
				if n != 0 || err != io.EOF {
					t.Errorf("probe sent payload or did not close its socket: %d, %v", n, err)
				}
			}
		}()
		t.Cleanup(func() { listener.Close() })
		return listener
	}
	// Cleanup runs in reverse order: close both listeners before joining readers.
	t.Cleanup(wait.Wait)
	ipv4 := listen("127.0.0.1:0")
	ipv6 := listen("[::1]:0")
	_, port, err := net.SplitHostPort(ipv4.Addr().String())
	if err != nil {
		t.Fatal(err)
	}
	closed, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	closedAddress := closed.Addr().String()
	closed.Close()
	cases := []string{"", "bad", "localhost", "localhost:", "localhost:0", "localhost:65536", "localhost:-1",
		"http://localhost:80", "user@localhost:80", "host name:80", "localhost:80/path", "127.0.0.1: 80",
		"[::1]", "[::1]:0", closedAddress, ipv6.Addr().String()}
	for _, host := range []string{"127.0.0.1", "localhost", "[localhost]", "LOCALHOST", "[127.0.0.1]", "[::ffff:127.0.0.1]"} {
		for _, spelling := range []string{port, "+" + port, "000" + port} {
			cases = append(cases, host+":"+spelling)
		}
	}
	var input bytes.Buffer
	want := make([]bool, len(cases))
	for index, endpoint := range cases {
		want[index] = reachable(context.Background(), endpoint)
		if err := json.NewEncoder(&input).Encode(map[string]string{"endpoint": endpoint}); err != nil {
			t.Fatal(err)
		}
	}
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	command := exec.CommandContext(ctx, executable)
	command.Stdin = &input
	command.WaitDelay = time.Second
	var stderr bytes.Buffer
	command.Stderr = &stderr
	output, err := command.Output()
	if err != nil {
		t.Fatalf("Rust network checker: %v: %s", err, stderr.String())
	}
	decoder := json.NewDecoder(bytes.NewReader(output))
	for index, endpoint := range cases {
		var actual struct {
			Reachable *bool `json:"reachable"`
		}
		if err := decoder.Decode(&actual); err != nil || actual.Reachable == nil {
			t.Fatalf("invalid Rust result: %v, %s", err, output)
		}
		if *actual.Reachable != want[index] {
			t.Errorf("%q: Rust %t, Go %t", endpoint, *actual.Reachable, want[index])
		}
	}
	var extra any
	if err := decoder.Decode(&extra); err != io.EOF {
		t.Fatal("extra Rust results", err)
	}
	passed := 0
	for _, ok := range want {
		if ok {
			passed++
		}
	}
	if passed != 19 {
		t.Fatalf("expected 19 live loopback cases, got %d", passed)
	}
	t.Log(fmt.Sprintf("%d/%d exact Go/Rust TCP results; %d reachable, %d rejected/closed; no protocol payload", len(cases), len(cases), passed, len(cases)-passed))
}
