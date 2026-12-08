package endpoint

import (
	"bufio"
	"encoding/json"
	"fmt"
	"math/rand"
	"os"
	"strings"
	"testing"

	orig "proxystudio/internal/endpoint"
)

func assertMatchesReference(t *testing.T, value string, optional bool) {
	t.Helper()
	want := errText(orig.ValidateEndpoint(value, optional))
	got := errText(ValidateEndpoint(value, optional))
	if got != want {
		t.Fatalf("mode=%s input=%q optional=%v: got %v, want %v", mode, value, optional, got, want)
	}
}

func assertShadowCounters(t *testing.T, start, count int64) {
	t.Helper()
	expected := start
	if mode == "shadow" {
		expected += count
	}
	if Calls.Load() != expected || Mismatches.Load() != 0 {
		t.Fatalf("mode=%s: calls=%d want=%d mismatches=%d", mode, Calls.Load(), expected, Mismatches.Load())
	}
	t.Logf("mode=%s cases=%d mismatches=%d", mode, count, Mismatches.Load())
}

func TestStructuredInputsMatchReference(t *testing.T) {
	f, err := os.Open("../../inputs.jsonl")
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	start, count := Calls.Load(), int64(0)
	scanner := bufio.NewScanner(f)
	for scanner.Scan() {
		var input struct {
			Args []json.RawMessage `json:"args"`
		}
		if err := json.Unmarshal(scanner.Bytes(), &input); err != nil || len(input.Args) != 2 {
			t.Fatalf("invalid input: %v", err)
		}
		var value string
		var optional bool
		if err := json.Unmarshal(input.Args[0], &value); err != nil {
			t.Fatal(err)
		}
		if err := json.Unmarshal(input.Args[1], &optional); err != nil {
			t.Fatal(err)
		}
		assertMatchesReference(t, value, optional)
		count++
	}
	if err := scanner.Err(); err != nil {
		t.Fatal(err)
	}
	if count == 0 {
		t.Fatal("structured input corpus is empty")
	}
	assertShadowCounters(t, start, count)
}

func TestGeneratedInputsMatchReference(t *testing.T) {
	// This separate deterministic corpus supplements gate's recording: the
	// migration tool does not generate held-out inputs for Go ports.
	rng := rand.New(rand.NewSource(20261206))
	start := Calls.Load()
	const count = 2000
	alphabet := []rune("azAZ09-_.主机İ😀 ")
	for i := 0; i < count; i++ {
		var host string
		switch i % 4 {
		case 0:
			host = fmt.Sprintf("proxy-%d.example", rng.Intn(100000))
		case 1:
			host = fmt.Sprintf("[%x:%x::%x]", rng.Intn(65536), rng.Intn(65536), rng.Intn(65536))
		case 2:
			host = fmt.Sprintf("%d.%d.%d.%d", rng.Intn(300), rng.Intn(300), rng.Intn(300), rng.Intn(300))
		case 3:
			var b strings.Builder
			for n := rng.Intn(270); n > 0; n-- {
				b.WriteRune(alphabet[rng.Intn(len(alphabet))])
			}
			host = b.String()
		}
		port := fmt.Sprint(rng.Intn(70000) - 1000)
		if i%7 == 0 {
			port = "+" + port
		}
		assertMatchesReference(t, host+":"+port, i%2 == 0)
	}
	assertShadowCounters(t, start, count)
}
