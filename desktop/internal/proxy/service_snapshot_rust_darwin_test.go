package proxy

import (
	"bytes"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"syscall"
	"testing"
	"time"
)

func TestRustServiceRejectsFIFOSnapshotsLikeGo(t *testing.T) {
	for _, connected := range []bool{false, true} {
		for _, operation := range []string{"list_snapshots", "restore"} {
			t.Run(fmt.Sprintf("%s/connected=%t", operation, connected), func(t *testing.T) {
				var want, got any
				if !t.Run("Go", func(t *testing.T) { want = fifoSnapshotTrace(t, false, connected, operation) }) {
					return
				}
				if !t.Run("Rust", func(t *testing.T) { got = fifoSnapshotTrace(t, true, connected, operation) }) {
					return
				}
				if !reflect.DeepEqual(got, want) {
					t.Fatalf("FIFO snapshot contract differs\nGo: %+v\nRust: %+v", want, got)
				}
			})
		}
	}
}

func fifoSnapshotTrace(t *testing.T, rust, connected bool, operation string) any {
	t.Helper()
	root, configs, data := isolatedServiceEnvironment(t)
	writeReadOnlyFixture(t, os.Getenv("GIT_CONFIG_GLOBAL"), []byte("[user]\nname = preserve\n[http]\nproxy = original\n"))
	writeReadOnlyFixture(t, os.Getenv("NPM_CONFIG_USERCONFIG"), []byte("registry=https://registry.example.invalid\n"))
	before := configTree(t, configs)
	backups := filepath.Join(data, "backups")
	snapshot := Snapshot{Version: 4, Platform: "darwin", CreatedAt: time.Date(2026, 12, 8, 0, 0, 0, 0, time.UTC)}
	if err := atomicJSON(filepath.Join(backups, "regular.json"), snapshot); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(backups, "pipe.json")
	if err := syscall.Mkfifo(path, 0600); err != nil {
		t.Fatal(err)
	}
	pipeBefore, err := os.Lstat(path)
	if err != nil {
		t.Fatal(err)
	}
	// A held writer distinguishes opening the pipe from waiting
	// for EOF. Its payload must never be consumed as a snapshot.
	var descriptor int
	payload := []byte(`{"version":4,"platform":"darwin","scopes":[]}`)
	if connected {
		descriptor, err = syscall.Open(path, syscall.O_RDWR|syscall.O_NONBLOCK, 0)
		if err != nil {
			t.Fatal(err)
		}
		syscall.CloseOnExec(descriptor)
		defer syscall.Close(descriptor)
		if count, err := syscall.Write(descriptor, payload); err != nil || count != len(payload) {
			t.Fatal("FIFO fixture write", count, err)
		}
	}
	requests := []map[string]any{{"op": operation, "id": "pipe.json"}, {"op": "inspect"}}
	var replies []map[string]any
	if rust {
		// A regression must fail this child and reap it rather than
		// strand the whole test suite on an unconnected FIFO.
		replies = runRustServiceWithin(t, data, requests, 3*time.Second)
	} else {
		replies = runGoService(t, data, requests)
	}
	if operation == "restore" {
		if replies[0]["error"] != "快照必须是普通文件" {
			t.Fatalf("FIFO restore was not rejected: %+v", replies[0])
		}
	} else {
		listed, ok := replies[0]["value"].([]any)
		if !ok || len(listed) != 1 || listed[0].(map[string]any)["id"] != "regular.json" || listed[0].(map[string]any)["compatible"] != true {
			t.Fatalf("list must retain only the regular snapshot: %+v", replies[0])
		}
	}
	if replies[1]["value"].(map[string]any)["attempts"] != float64(0) {
		t.Fatal("FIFO reached the system writer")
	}
	if !reflect.DeepEqual(configTree(t, configs), before) {
		t.Fatal("FIFO changed CLI configuration")
	}
	pipeAfter, err := os.Lstat(path)
	if err != nil || !os.SameFile(pipeBefore, pipeAfter) || pipeAfter.Mode() != pipeBefore.Mode() {
		t.Fatal("FIFO was replaced or changed", err)
	}
	entries, err := os.ReadDir(backups)
	if err != nil || len(entries) != 2 {
		t.Fatal("FIFO operation created a backup or changed the directory", err)
	}
	if connected {
		buffer := make([]byte, len(payload)+1)
		count, err := syscall.Read(descriptor, buffer)
		if err != nil || count != len(payload) || !bytes.Equal(buffer[:count], payload) {
			t.Fatal("FIFO payload was consumed", count, err)
		}
	}
	return normalizeService(replies, root, nil)
}
