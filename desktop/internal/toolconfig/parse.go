// Package toolconfig decodes the output of read-only Git/npm configuration calls.
package toolconfig

import (
	"encoding/json"
	"errors"
	"strings"
)

type Value struct {
	Exists bool     `json:"exists"`
	Items  []string `json:"items"`
}

// ParseGitOutput is called only after the adapter handles a missing key or error.
// NUL separators preserve embedded newlines, multiple values and explicit empties.
func ParseGitOutput(output string) Value {
	return Value{Exists: true, Items: strings.Split(strings.TrimSuffix(output, "\x00"), "\x00")}
}

func ParseNpmOutput(output string) (map[string]Value, error) {
	var parsed map[string]*string
	if err := json.Unmarshal([]byte(output), &parsed); err != nil {
		return nil, errors.New("npm 用户代理配置不是受支持的字符串值")
	}
	values := map[string]Value{}
	for _, key := range []string{"proxy", "https-proxy"} {
		if parsed[key] == nil {
			values[key] = Value{}
		} else {
			values[key] = Value{Exists: true, Items: []string{*parsed[key]}}
		}
	}
	return values, nil
}
