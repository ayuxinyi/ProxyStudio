package terminal

import (
	"bufio"
	"encoding/json"
	"fmt"
	"math/rand"
	"os"
	"testing"

	orig "proxystudio/internal/terminal"
)

func assertMatchesReference(t *testing.T, shell, http, socks string) {
	t.Helper()
	want, wantErr := orig.TerminalCommand(shell, http, socks)
	got, gotErr := TerminalCommand(shell, http, socks)
	if got != want || errText(gotErr) != errText(wantErr) {
		t.Fatalf("mode=%s shell=%q http=%q socks=%q: command differs=%v error=%v want=%v", mode, shell, http, socks, got != want, gotErr, wantErr)
	}
}

func assertCounters(t *testing.T, start, count int64) {
	t.Helper()
	expected := start
	if mode == "shadow" {
		expected += count
	}
	if Calls.Load() != expected || Mismatches.Load() != 0 {
		t.Fatalf("mode=%s calls=%d want=%d mismatches=%d", mode, Calls.Load(), expected, Mismatches.Load())
	}
	t.Logf("mode=%s cases=%d mismatches=%d", mode, count, Mismatches.Load())
}

func TestStructuredCommandsMatchReference(t *testing.T) {
	f, err := os.Open("../../inputs.jsonl")
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	start, count := Calls.Load(), int64(0)
	scanner := bufio.NewScanner(f)
	for scanner.Scan() {
		var input struct {
			Args []string `json:"args"`
		}
		if err := json.Unmarshal(scanner.Bytes(), &input); err != nil || len(input.Args) != 3 {
			t.Fatalf("invalid command corpus: %v", err)
		}
		assertMatchesReference(t, input.Args[0], input.Args[1], input.Args[2])
		count++
	}
	if err := scanner.Err(); err != nil {
		t.Fatal(err)
	}
	if count == 0 {
		t.Fatal("command corpus is empty")
	}
	assertCounters(t, start, count)
}

func TestGeneratedCommandsMatchReference(t *testing.T) {
	rng := rand.New(rand.NewSource(20261207))
	start := Calls.Load()
	const count = 1200
	for i := 0; i < count; i++ {
		host := fmt.Sprintf("proxy-%d.corp", rng.Intn(100000))
		if i%3 == 0 {
			host = fmt.Sprintf("[%x::%x]", rng.Intn(65536), rng.Intn(65536))
		}
		http := fmt.Sprintf("%s:%d", host, rng.Intn(70000)-1000)
		socks := ""
		if i%2 == 0 {
			socks = fmt.Sprintf("localhost:%d", rng.Intn(70000)-1000)
		}
		shell := []string{"posix", "powershell", "POSIX", ""}[i%4]
		assertMatchesReference(t, shell, http, socks)
	}
	assertCounters(t, start, count)
}
