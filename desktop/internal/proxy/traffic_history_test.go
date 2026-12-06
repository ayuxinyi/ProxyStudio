//go:build windows

package proxy

import (
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestTrafficDailyMidnightAndRestart(t *testing.T) {
	root := t.TempDir()
	l := newTrafficLedger(root)
	now := time.Date(2026, 10, 30, 23, 59, 59, 0, time.FixedZone("test", 8*3600))
	l.now = func() time.Time { return now }
	l.add("a", "App", 100, true)
	now = now.Add(2 * time.Second)
	l.add("a", "App", 250, false)
	l.close()
	next := newTrafficLedger(root)
	defer next.close()
	r, err := next.history("2026-10-30", "2026-10-31")
	if err != nil || len(r.Rows) != 2 || r.Rows[0].Upload != 100 || r.Rows[1].Download != 250 {
		t.Fatal(r, err)
	}
	r, err = next.history("2026-10-31", "2026-10-31")
	if err != nil || len(r.Rows) != 1 || r.Rows[0].Upload != 0 {
		t.Fatal(r, err)
	}
}
func TestTrafficInstancesDoNotOverwriteOrDoubleCount(t *testing.T) {
	root := t.TempDir()
	a, b := newTrafficLedger(root), newTrafficLedger(root)
	defer a.close()
	defer b.close()
	a.add("a", "A", 10, true)
	b.add("a", "A", 20, true)
	a.flush()
	b.flush()
	today := time.Now().Format("2006-01-02")
	for i := 0; i < 3; i++ {
		r, e := a.history(today, today)
		if e != nil || len(r.Rows) != 1 || r.Rows[0].Upload != 30 {
			t.Fatal(r, e)
		}
	}
}
func TestTrafficPersistenceFailureAndCorruptFile(t *testing.T) {
	root := t.TempDir()
	l := newTrafficLedger(root)
	defer l.close()
	if err := os.WriteFile(l.root, []byte("blocked"), 0600); err != nil {
		t.Fatal(err)
	}
	l.add("a", "A", 7, false)
	l.flush()
	today := time.Now().Format("2006-01-02")
	r, e := l.history(today, today)
	if e != nil || r.Warning == "" || len(r.Rows) != 1 || r.Rows[0].Download != 7 {
		t.Fatal(r, e)
	}
	if err := os.Remove(l.root); err != nil {
		t.Fatal(err)
	}
	l.flush()
	if err := os.WriteFile(filepath.Join(l.root, "broken.json"), []byte("{bad"), 0600); err != nil {
		t.Fatal(err)
	}
	r, e = l.history(today, today)
	if e != nil || r.Warning == "" || r.Rows[0].Download != 7 {
		t.Fatal(r, e)
	}
	if _, e = l.history("wrong", today); e == nil {
		t.Fatal("bad date accepted")
	}
}
func TestTrafficRenameAndDeleteKeepHistory(t *testing.T) {
	a := NewApps(t.TempDir())
	defer a.Close()
	path, _ := os.Executable()
	id, err := a.Save(ManagedApp{Name: "Before", Path: path, Mode: "Env"})
	if err != nil {
		t.Fatal(err)
	}
	a.ledger.add(id, "Before", 9, true)
	if _, err = a.Save(ManagedApp{ID: id, Name: "After", Path: path, Mode: "Env"}); err != nil {
		t.Fatal(err)
	}
	today := time.Now().Format("2006-01-02")
	r, err := a.TrafficHistory(today, today)
	if err != nil || r.Rows[0].Name != "After" || r.Rows[0].Upload != 9 {
		t.Fatal(r, err)
	}
	if err = a.Delete(id); err != nil {
		t.Fatal(err)
	}
	r, err = a.TrafficHistory(today, today)
	if err != nil || len(r.Rows) != 1 || r.Rows[0].Upload != 9 {
		t.Fatal(r, err)
	}
}

type shortTrafficWriter struct{}

func (shortTrafficWriter) Write(p []byte) (int, error) { return 2, errors.New("short write") }
func TestTrafficCountsSuccessfulWriteBytes(t *testing.T) {
	r := &relay{}
	n, err := (measuredWriter{shortTrafficWriter{}, r, 1, true}).Write([]byte("long payload"))
	if n != 2 || err == nil || r.snapshot().Upload != 2 {
		t.Fatal("attempted bytes counted as written")
	}
}
