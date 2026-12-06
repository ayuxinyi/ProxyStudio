// Package endpoint holds side-effect-free proxy address validation. Keep this
// Go implementation as the reference until the Rust core replaces it at cutover.
package endpoint

import (
	"errors"
	"fmt"
	"net"
	"strconv"
	"strings"
)

func ValidateEndpoint(value string, optional bool) error {
	if value == "" && optional {
		return nil
	}
	host, port, err := net.SplitHostPort(value)
	if err != nil || host == "" {
		return fmt.Errorf("地址应为 host:port，IPv6 使用 [::1]:端口")
	}
	p, err := strconv.Atoi(port)
	if err != nil || p < 1 || p > 65535 {
		return errors.New("端口必须在 1–65535 之间")
	}
	if net.ParseIP(host) == nil {
		if len(host) > 253 {
			return errors.New("主机名过长")
		}
		for _, label := range strings.Split(host, ".") {
			if label == "" || len(label) > 63 || strings.HasPrefix(label, "-") || strings.HasSuffix(label, "-") {
				return errors.New("主机名无效")
			}
			for _, r := range label {
				if !(r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' || r == '-') {
					return errors.New("主机名含非法字符")
				}
			}
		}
	}
	return nil
}
