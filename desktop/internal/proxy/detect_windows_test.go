package proxy

import (
	"context"
	"testing"
)

func TestSoftwareForPrefersGUIAncestor(t *testing.T) {
	procs := map[uint32]procInfo{
		10: {name: "explorer", parent: 1},
		20: {name: "v2rayN", parent: 10},
		30: {name: "xray", parent: 20},
		40: {name: "sing-box", parent: 1},
		50: {name: "verge-mihomo", parent: 60},
		60: {name: "clash-verge-service", parent: 1},
		70: {name: "chrome", parent: 1},
	}
	cases := map[uint32]string{30: "v2rayN", 40: "Sing-box", 50: "Clash Verge"}
	for pid, want := range cases {
		if got, ok := softwareFor(pid, procs); !ok || got != want {
			t.Errorf("pid %d: got %q, want %q", pid, got, want)
		}
	}
	if _, ok := softwareFor(70, procs); ok {
		t.Error("chrome must not be treated as a proxy client")
	}
}

// Live check against this machine; only logs, never fails on environment differences.
func TestDetectProxyLive(t *testing.T) {
	r, err := DetectProxy(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	t.Logf("%+v", r)
}
