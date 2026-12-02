package proxy

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"

	"golang.org/x/sys/windows"
)

func node(pid, parent uint32, birth, path string) ProcessNode {
	return ProcessNode{PID: pid, ParentPID: parent, Birth: birth, Path: path}
}
func TestActualTreeRejectsReusedParentAndSameName(t *testing.T) {
	root := node(10, 1, "200", "root.exe")
	all := []ProcessNode{root, node(11, 10, "210", "child.exe"), node(12, 11, "220", "grandchild.exe"), node(13, 10, "100", "stale.exe"), node(14, 1, "230", "root.exe")}
	tree := descendants(all, root)
	if len(tree) != 3 || tree[2].Depth != 2 || tree[2].PID != 12 {
		t.Fatalf("wrong descendants: %+v", tree)
	}
	if len(descendants(all, node(10, 1, "199", "root.exe"))) != 0 {
		t.Fatal("reused root accepted")
	}
}
func TestChangedTreeNeedsNewApproval(t *testing.T) {
	approved := []ProcessNode{node(1, 0, "100", "a.exe")}
	if sameTargets([]ProcessNode{node(1, 0, "101", "a.exe")}, approved) {
		t.Fatal("PID reuse accepted")
	}
	if sameTargets(append(approved, node(2, 1, "110", "b.exe")), approved) {
		t.Fatal("new child silently approved")
	}
	if !sameTargets(nil, approved) {
		t.Fatal("already exited processes should be harmless")
	}
}
func TestProcessPlansExpireAndCannotForceInitially(t *testing.T) {
	a := NewApps(t.TempDir())
	a.plans["expired"] = &processPlan{preview: PlanPreview{ExpiresAt: time.Now().Add(-time.Second)}}
	if _, err := a.ExecuteProcessPlan(context.Background(), "expired", false); err == nil {
		t.Fatal("expired token accepted")
	}
	a.plans["initial"] = &processPlan{preview: PlanPreview{ExpiresAt: time.Now().Add(time.Minute)}}
	if _, err := a.ExecuteProcessPlan(context.Background(), "initial", true); err == nil || !strings.Contains(err.Error(), "必须先") {
		t.Fatal("force without second confirmation", err)
	}
	if _, err := a.ExecuteProcessPlan(context.Background(), "initial", false); err == nil {
		t.Fatal("used token accepted")
	}
}
func buildTreeProbe(t *testing.T) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "tree probe.exe")
	cmd := exec.Command("go", "build", "-ldflags=-H=windowsgui", "-o", path, "./testdata/launchprobe")
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true}
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("build fixture: %v %s", err, out)
	}
	return path
}
func cleanupFixtureJob(a *Apps) {
	a.mu.Lock()
	for _, p := range a.running {
		windows.TerminateJobObject(p.job, 1)
	}
	a.mu.Unlock()
	// Only jobs created for our test fixtures are terminated; no name-based process killing.
	time.Sleep(100 * time.Millisecond)
	a.Close()
}
func TestJobTracksDescendantAfterLauncherExits(t *testing.T) {
	path := buildTreeProbe(t)
	a := NewApps(t.TempDir())
	defer cleanupFixtureJob(a)
	out := filepath.Join(t.TempDir(), "proxy.txt")
	id, err := a.Save(ManagedApp{Name: "Tree fixture", Path: path, Mode: "Env", Arguments: syscall.EscapeArg(out) + " tree"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err = a.Start(id, config); err != nil {
		t.Fatal(err)
	}
	tree, err := a.Tree(id)
	if err != nil || !tree.Tracked || len(tree.Nodes) != 1 {
		t.Fatalf("orphan descendant missing: %+v %v", tree, err)
	}
	data, err := os.ReadFile(out + ".child")
	if err != nil || string(data) != "http://127.0.0.1:7897" {
		t.Fatal("child did not inherit proxy", string(data), err)
	}
	preview, err := a.PrepareStop(id)
	if err != nil {
		t.Fatal(err)
	}
	first, err := a.ExecuteProcessPlan(context.Background(), preview.Token, false)
	if err != nil || !first.NeedsForce || first.Next == nil {
		t.Fatal("no second confirmation", first, err)
	}
	if _, err := processIdentity(tree.Nodes[0].PID); err != nil {
		t.Fatal("normal close force-killed windowless fixture", err)
	}
	finished, err := a.ExecuteProcessPlan(context.Background(), first.Next.Token, true)
	if err != nil || finished.NeedsForce {
		t.Fatal(finished, err)
	}
	tree, err = a.Tree(id)
	if err != nil || len(tree.Nodes) != 0 {
		t.Fatal("tree still alive", tree, err)
	}
}
func TestImportOriginalArgumentsAndConfirmedRestart(t *testing.T) {
	path := buildTreeProbe(t)
	out := filepath.Join(t.TempDir(), "original proxy.txt")
	original := exec.Command(path, out, "child")
	if err := original.Start(); err != nil {
		t.Fatal(err)
	}
	defer func() { original.Process.Kill(); original.Wait() }()
	selected, err := processIdentity(uint32(original.Process.Pid))
	if err != nil {
		t.Fatal(err)
	}
	a := NewApps(t.TempDir())
	defer cleanupFixtureJob(a)
	app, err := a.ImportRunning(context.Background(), selected)
	if err != nil {
		t.Fatal(err)
	}
	args, err := windows.DecomposeCommandLine("probe.exe " + app.Arguments)
	if err != nil || len(args) != 3 || args[1] != out || args[2] != "child" {
		t.Fatal("original args lost", args, err)
	}
	again, err := a.ImportRunning(context.Background(), selected)
	if err != nil || again.ID != app.ID {
		t.Fatal("duplicate import not reused", err)
	}
	// Existing saved configuration deliberately overrides imported arguments.
	app.Arguments = syscall.EscapeArg(out) + " stay"
	if _, err = a.Save(app); err != nil {
		t.Fatal(err)
	}
	preview, err := a.PrepareRestart(context.Background(), selected, config)
	if err != nil {
		t.Fatal(err)
	}
	first, err := a.ExecuteProcessPlan(context.Background(), preview.Token, false)
	if err != nil || !first.NeedsForce {
		t.Fatal("graceful phase failed", first, err)
	}
	second, err := a.ExecuteProcessPlan(context.Background(), first.Next.Token, true)
	if err != nil || second.PID == 0 {
		t.Fatal("confirmed restart failed", second, err)
	}
	data, err := os.ReadFile(out)
	if err != nil || string(data) != "http://127.0.0.1:7897" {
		t.Fatal("restart proxy injection failed", string(data), err)
	}
}
