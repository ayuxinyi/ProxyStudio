package proxy

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"syscall"
	"testing"
)

func TestMacSnapshotSymlinksAreIgnoredAndCannotBeRestored(t *testing.T) {
	root := t.TempDir()
	store := fake()
	service := New(root, store)
	external := Snapshot{
		Version: 3,
		Scopes: []ScopeState{{
			ID: "npm", Readable: true,
			Values: map[string]Value{"proxy": Text("http://external.invalid:80")},
		}},
	}
	externalPath := filepath.Join(root, "external-snapshot.json")
	if err := atomicJSON(externalPath, external); err != nil {
		t.Fatal(err)
	}
	externalBefore, err := os.ReadFile(externalPath)
	if err != nil {
		t.Fatal(err)
	}
	backups := filepath.Join(root, "backups")
	if err := os.MkdirAll(backups, 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(externalPath, filepath.Join(backups, "linked.json")); err != nil {
		t.Fatal(err)
	}

	listed, err := service.ListSnapshots()
	if err != nil {
		t.Fatal(err)
	}
	if len(listed) != 0 {
		t.Fatalf("symlink snapshot was listed: %+v", listed)
	}
	if _, err := service.Restore(context.Background(), "linked.json"); err == nil {
		t.Fatal("symlink snapshot was restored")
	}
	if store.writes != 0 {
		t.Fatalf("symlink snapshot reached configuration writes: %d", store.writes)
	}
	linkPath := filepath.Join(backups, "linked.json")
	if info, err := os.Lstat(linkPath); err != nil || info.Mode()&os.ModeSymlink == 0 {
		t.Fatal("foreign symlink was changed", err)
	}
	if got, err := os.Readlink(linkPath); err != nil || got != externalPath {
		t.Fatal("foreign symlink target was changed", err)
	}
	if got, err := os.ReadFile(externalPath); err != nil || !bytes.Equal(got, externalBefore) {
		t.Fatal("external snapshot target was changed", err)
	}
}

func TestMacSnapshotFIFOsAreIgnoredAndCannotBeRestored(t *testing.T) {
	root := t.TempDir()
	store := fake()
	service := New(root, store)
	backups := filepath.Join(root, "backups")
	if err := os.MkdirAll(backups, 0700); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(backups, "pipe.json")
	if err := syscall.Mkfifo(path, 0600); err != nil {
		t.Fatal(err)
	}
	before, err := os.Lstat(path)
	if err != nil {
		t.Fatal(err)
	}
	listed, err := service.ListSnapshots()
	if err != nil || len(listed) != 0 {
		t.Fatalf("FIFO snapshot was listed: %+v, %v", listed, err)
	}
	if _, err := service.Restore(context.Background(), "pipe.json"); err == nil || err.Error() != "快照必须是普通文件" {
		t.Fatal("FIFO snapshot was not rejected", err)
	}
	if store.writes != 0 {
		t.Fatalf("FIFO reached configuration writes: %d", store.writes)
	}
	if after, err := os.Lstat(path); err != nil || !os.SameFile(before, after) || after.Mode() != before.Mode() {
		t.Fatal("FIFO was changed", err)
	}
}

func TestMacSnapshotDirectoryHandleSurvivesParentReplacement(t *testing.T) {
	root := t.TempDir()
	store := fake()
	service := New(root, store)
	backups := filepath.Join(root, "backups")
	if err := os.MkdirAll(backups, 0700); err != nil {
		t.Fatal(err)
	}
	snapshot := Snapshot{Version: 3, Scopes: []ScopeState{{ID: "npm", Readable: true, Values: map[string]Value{"proxy": Text("http://original.invalid:80")}}}}
	if err := atomicJSON(filepath.Join(backups, "original.json"), snapshot); err != nil {
		t.Fatal(err)
	}
	external := filepath.Join(root, "external")
	if err := os.MkdirAll(external, 0700); err != nil {
		t.Fatal(err)
	}
	externalSnapshot := Snapshot{Version: 3, Scopes: []ScopeState{{ID: "npm", Readable: true, Values: map[string]Value{"proxy": Text("http://external.invalid:80")}}}}
	if err := atomicJSON(filepath.Join(external, "external.json"), externalSnapshot); err != nil {
		t.Fatal(err)
	}
	externalBefore, err := os.ReadFile(filepath.Join(external, "external.json"))
	if err != nil {
		t.Fatal(err)
	}
	directory, err := openSnapshotDirectory(root, false)
	if err != nil {
		t.Fatal(err)
	}
	defer directory.Close()
	if err := os.Rename(backups, filepath.Join(root, "backups-held")); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(external, backups); err != nil {
		t.Fatal(err)
	}
	listed, err := listSnapshotsFrom(directory, service.snapshotCompatibility)
	if err != nil || len(listed) != 1 || listed[0].ID != "original.json" {
		t.Fatalf("directory handle listed replacement target: %+v, %v", listed, err)
	}
	if report, err := service.restoreFromSnapshotDirectory(context.Background(), "original.json", directory); err != nil || report.Backup == "" {
		t.Fatalf("directory handle restore failed: %+v, %v", report, err)
	}
	if entries, err := os.ReadDir(filepath.Join(root, "backups-held")); err != nil || len(entries) != 2 {
		t.Fatalf("restore backup was not written to opened directory: %v", err)
	}
	if got, err := os.ReadFile(filepath.Join(external, "external.json")); err != nil || !bytes.Equal(got, externalBefore) {
		t.Fatal("external snapshot changed", err)
	}
	if entries, err := os.ReadDir(external); err != nil || len(entries) != 1 {
		t.Fatal("external directory changed", err)
	}
	if _, err := openSnapshotDirectory(root, false); err == nil {
		t.Fatal("initially replaced backups symlink was accepted")
	}
}
