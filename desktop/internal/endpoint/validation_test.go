package endpoint

import (
	"strings"
	"testing"
)

func TestValidateEndpointContract(t *testing.T) {
	cases := []struct {
		value    string
		optional bool
		message  string
	}{
		{"", true, ""},
		{"localhost:1", false, ""},
		{"my-proxy.local:65535", false, ""},
		{"127.0.0.1:00080", false, ""},
		{"[::1]:80", false, ""},
		{"[::ffff:192.0.2.1]:443", false, ""},
		// Preserve Go's existing accepted syntax during migration.
		{"[localhost]:+80", false, ""},
		{strings.Repeat("a.", 125) + "abc:80", false, ""},
		{"", false, "地址应为 host:port，IPv6 使用 [::1]:端口"},
		{":80", false, "地址应为 host:port，IPv6 使用 [::1]:端口"},
		{"::1:80", false, "地址应为 host:port，IPv6 使用 [::1]:端口"},
		{"localhost:80]", false, "地址应为 host:port，IPv6 使用 [::1]:端口"},
		{"localhost:0", false, "端口必须在 1–65535 之间"},
		{"localhost:65536", false, "端口必须在 1–65535 之间"},
		{"localhost:-1", false, "端口必须在 1–65535 之间"},
		{"localhost:", false, "端口必须在 1–65535 之间"},
		{"localhost:８０", false, "端口必须在 1–65535 之间"},
		{strings.Repeat("a", 254) + ":80", false, "主机名过长"},
		{strings.Repeat("a", 64) + ":80", false, "主机名无效"},
		{"a..b:80", false, "主机名无效"},
		{"-host:80", false, "主机名无效"},
		{"host.:80", false, "主机名无效"},
		{"主机:80", false, "主机名含非法字符"},
		{"[fe80::1%en0]:80", false, "主机名含非法字符"},
	}
	for _, tc := range cases {
		t.Run(tc.value, func(t *testing.T) {
			message := ""
			if err := ValidateEndpoint(tc.value, tc.optional); err != nil {
				message = err.Error()
			}
			if message != tc.message {
				t.Fatalf("got %q, want %q", message, tc.message)
			}
		})
	}
}
