// Package toolconfig runs the Go original and the Rust port of `internal/toolconfig/` side by side. Generated
// by rust-anything: import it in place of proxystudio/internal/toolconfig. RUST_ANYTHING_MODE=old|shadow|new.
package toolconfig

import (
	"encoding/json"
	"log"
	"os"
	"reflect"
	"sync/atomic"

	orig "proxystudio/internal/toolconfig"
	port "rust-anything.local/toolconfig_bridge"
)

var mode = func() string {
	if os.Getenv("RUST_ANYTHING_UNIT_TOOLCONFIG_BRIDGE") == "original" {
		return "old"
	}
	if m := os.Getenv("RUST_ANYTHING_MODE"); m != "" {
		return m
	}
	return "shadow"
}()

// Calls and Mismatches count shadowed calls.
var Calls, Mismatches atomic.Int64

// convert moves a value between the original's and the wrapper's identical types.
func convert[T any](v any) T {
	var out T
	if text, err := json.Marshal(v); err == nil {
		_ = json.Unmarshal(text, &out)
	}
	return out
}

func compare(name string, expected, actual []any) {
	Calls.Add(1)
	if !reflect.DeepEqual(expected, actual) {
		if Mismatches.Add(1) <= 10 {
			log.Printf("[rust-anything] mismatch in %s: expected %v, got %v", name, expected, actual)
		}
	}
}

// Value is the original's type.
type Value = orig.Value

type rustAnythingHeld struct{}

func (rustAnythingHeld) Write(p []byte) (int, error) { return len(p), nil }

func init() {
	if mode != "new" {
		port.RustAnythingStdout = rustAnythingHeld{}
	}
}

// ParseGitOutput shadows the original `ParseGitOutput`.
func ParseGitOutput(output string) Value {
	if mode == "new" {
		n0 := port.ParseGitOutput(output)
		return convert[Value](n0)
	}
	o0 := orig.ParseGitOutput(output)
	if mode != "old" {
		func() {
			defer func() {
				if r := recover(); r != nil {
					compare("ParseGitOutput", []any{"no panic"}, []any{r})
				}
			}()
			n0 := port.ParseGitOutput(output)
			compare("ParseGitOutput", []any{o0}, []any{convert[Value](n0)})
		}()
	}
	return o0
}

// ParseNpmOutput shadows the original `ParseNpmOutput`.
func ParseNpmOutput(output string) (map[string]Value, error) {
	if mode == "new" {
		n0, n1 := port.ParseNpmOutput(output)
		return convert[map[string]Value](n0), n1
	}
	o0, o1 := orig.ParseNpmOutput(output)
	if mode != "old" {
		func() {
			defer func() {
				if r := recover(); r != nil {
					compare("ParseNpmOutput", []any{"no panic"}, []any{r})
				}
			}()
			n0, n1 := port.ParseNpmOutput(output)
			compare("ParseNpmOutput", []any{o0, errText(o1)}, []any{convert[map[string]Value](n0), errText(n1)})
		}()
	}
	return o0, o1
}

func errText(err error) any {
	if err == nil {
		return nil
	}
	return err.Error()
}
