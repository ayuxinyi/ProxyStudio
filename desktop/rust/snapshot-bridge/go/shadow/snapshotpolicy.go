// Package snapshotpolicy runs the Go original and the Rust port of `internal/snapshotpolicy/` side by side. Generated
// by rust-anything: import it in place of proxystudio/internal/snapshotpolicy. RUST_ANYTHING_MODE=old|shadow|new.
package snapshotpolicy

import (
	"encoding/json"
	"log"
	"os"
	"reflect"
	"sync/atomic"

	orig "proxystudio/internal/snapshotpolicy"
	port "rust-anything.local/snapshot_bridge"
)

var mode = func() string {
	if os.Getenv("RUST_ANYTHING_UNIT_SNAPSHOT_BRIDGE") == "original" {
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

// SnapshotCompatibility shadows the original `SnapshotCompatibility`.
func SnapshotCompatibility(currentPlatform string, version int, platform string, networkService string, readableSystem bool) (bool, string) {
	if mode == "new" {
		n0, n1 := port.SnapshotCompatibility(currentPlatform, version, platform, networkService, readableSystem)
		return n0, n1
	}
	o0, o1 := orig.SnapshotCompatibility(currentPlatform, version, platform, networkService, readableSystem)
	if mode != "old" {
		func() {
			defer func() {
				if r := recover(); r != nil {
					compare("SnapshotCompatibility", []any{"no panic"}, []any{r})
				}
			}()
			n0, n1 := port.SnapshotCompatibility(currentPlatform, version, platform, networkService, readableSystem)
			compare("SnapshotCompatibility", []any{o0, o1}, []any{n0, n1})
		}()
	}
	return o0, o1
}

// ValidateFieldValue shadows the original `ValidateFieldValue`.
func ValidateFieldValue(scope string, allowed bool, exists bool, itemCount int) error {
	if mode == "new" {
		n0 := port.ValidateFieldValue(scope, allowed, exists, itemCount)
		return n0
	}
	o0 := orig.ValidateFieldValue(scope, allowed, exists, itemCount)
	if mode != "old" {
		func() {
			defer func() {
				if r := recover(); r != nil {
					compare("ValidateFieldValue", []any{"no panic"}, []any{r})
				}
			}()
			n0 := port.ValidateFieldValue(scope, allowed, exists, itemCount)
			compare("ValidateFieldValue", []any{errText(o0)}, []any{errText(n0)})
		}()
	}
	return o0
}

func errText(err error) any {
	if err == nil {
		return nil
	}
	return err.Error()
}
