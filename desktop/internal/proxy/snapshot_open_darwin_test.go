package proxy

import (
	"bytes"
	"context"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"syscall"
	"testing"
	"time"
)

func TestMacSnapshotOpenAfterPathReplacement(t *testing.T) {
	if mode := os.Getenv("PROXYSTUDIO_SNAPSHOT_OPEN_CASE"); mode != "" {
		snapshotOpenReplacementCase(t, mode)
		return
	}
	executable, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	for _, mode := range []string{"normal", "regular", "symlink-original", "symlink-foreign", "fifo", "directory", "missing"} {
		t.Run(mode, func(t *testing.T) {
			// Bound and reap each child so a blocking open cannot strand the suite.
			ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
			defer cancel()
			cmd := exec.CommandContext(ctx, executable, "-test.run=^TestMacSnapshotOpenAfterPathReplacement$", "-test.v")
			cmd.Env = append(os.Environ(), "PROXYSTUDIO_SNAPSHOT_OPEN_CASE="+mode)
			cmd.WaitDelay = time.Second
			if output, err := cmd.CombinedOutput(); err != nil {
				t.Fatalf("snapshot open %s: %v (context: %v)\n%s", mode, err, ctx.Err(), output)
			}
		})
	}
}

func snapshotOpenReplacementCase(t *testing.T, mode string) {
	t.Helper()
	root := t.TempDir()
	path, original := filepath.Join(root, "selected.json"), filepath.Join(root, "original.json")
	contents := []byte("\ufeff{\"snapshot\":\"original\"}")
	if err := os.WriteFile(path, contents, 0600); err != nil {
		t.Fatal(err)
	}
	before, err := os.Lstat(path)
	if err != nil {
		t.Fatal(err)
	}
	if mode != "normal" {
		if err := os.Rename(path, original); err != nil {
			t.Fatal(err)
		}
	}
	foreign := filepath.Join(root, "foreign.json")
	foreignContents := []byte(`{"snapshot":"foreign"}`)
	switch mode {
	case "normal", "missing":
	case "regular":
		err = os.WriteFile(path, foreignContents, 0600)
	case "symlink-original":
		err = os.Symlink(original, path)
	case "symlink-foreign":
		if err = os.WriteFile(foreign, foreignContents, 0600); err == nil {
			err = os.Symlink(foreign, path)
		}
	case "fifo":
		err = syscall.Mkfifo(path, 0600)
	case "directory":
		err = os.Mkdir(path, 0700)
	default:
		t.Fatal("unknown fixture", mode)
	}
	if err != nil {
		t.Fatal(err)
	}
	selected, statErr := os.Lstat(path)
	if mode != "missing" && statErr != nil {
		t.Fatal(statErr)
	}
	// Exercise the same production open/identity step after Lstat, with the
	// replacement fixed in place instead of racing the scheduler.
	file, err := openSnapshotFile(path, before)
	if file != nil {
		defer file.Close()
	}
	if mode == "normal" {
		if err != nil {
			t.Fatal(err)
		}
		got, err := io.ReadAll(file)
		if err != nil || !bytes.Equal(got, contents) {
			t.Fatal("regular snapshot bytes changed", err)
		}
		var decoded map[string]string
		if err := readRegularJSON(path, &decoded); err != nil || decoded["snapshot"] != "original" {
			t.Fatal("ordinary snapshot JSON/BOM reading changed", err)
		}
	} else if err == nil {
		t.Fatalf("accepted %s replacement after the ordinary-file check", mode)
	}
	if mode == "missing" {
		if _, err := os.Lstat(path); !os.IsNotExist(err) {
			t.Fatal("missing snapshot path was recreated", err)
		}
	} else if after, err := os.Lstat(path); err != nil || !os.SameFile(selected, after) || selected.Mode() != after.Mode() {
		t.Fatal("replacement object was changed", err)
	}
	if mode != "normal" {
		if got, err := os.ReadFile(original); err != nil || !bytes.Equal(got, contents) {
			t.Fatal("original snapshot changed", err)
		}
		if after, err := os.Stat(original); err != nil || !os.SameFile(before, after) || before.Mode() != after.Mode() {
			t.Fatal("original snapshot identity changed", err)
		}
	}
	if mode == "symlink-foreign" {
		if got, err := os.ReadFile(foreign); err != nil || !bytes.Equal(got, foreignContents) {
			t.Fatal("foreign snapshot target changed", err)
		}
	}
	if mode == "regular" {
		if got, err := os.ReadFile(path); err != nil || !bytes.Equal(got, foreignContents) {
			t.Fatal("replacement snapshot bytes changed", err)
		}
	}
}
