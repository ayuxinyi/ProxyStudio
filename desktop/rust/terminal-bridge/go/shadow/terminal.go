// Package terminal runs the Go original and the Rust port of `internal/terminal/` side by side. Generated
// by rust-anything: import it in place of proxystudio/internal/terminal. RUST_ANYTHING_MODE=old|shadow|new.
package terminal

import (
	"encoding/json"
	"log"
	"os"
	"reflect"
	"sync/atomic"

	orig "proxystudio/internal/terminal"
	port "rust-anything.local/terminal_bridge"
)

var mode = func() string {
	if os.Getenv("RUST_ANYTHING_UNIT_TERMINAL_BRIDGE") == "original" {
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

type rustAnythingHeld struct{}

func (rustAnythingHeld) Write(p []byte) (int, error) { return len(p), nil }

func init() {
	if mode != "new" {
		port.RustAnythingStdout = rustAnythingHeld{}
	}
}

// TerminalCommand shadows the original `TerminalCommand`.
func TerminalCommand(shell string, httpEndpoint string, socksEndpoint string) (string, error) {
	if mode == "new" {
		n0, n1 := port.TerminalCommand(shell, httpEndpoint, socksEndpoint)
		return n0, n1
	}
	o0, o1 := orig.TerminalCommand(shell, httpEndpoint, socksEndpoint)
	if mode != "old" {
		func() {
			defer func() {
				if r := recover(); r != nil {
					compare("TerminalCommand", []any{"no panic"}, []any{r})
				}
			}()
			n0, n1 := port.TerminalCommand(shell, httpEndpoint, socksEndpoint)
			compare("TerminalCommand", []any{o0, errText(o1)}, []any{n0, errText(n1)})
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
