package snapshotpolicy

import (
	"bufio"
	"encoding/json"
	"math/rand"
	"os"
	"testing"

	orig "proxystudio/internal/snapshotpolicy"
)

func assertCompatibility(t *testing.T, current string, version int, platform, service string, system bool) {
	t.Helper()
	want, wantReason := orig.SnapshotCompatibility(current, version, platform, service, system)
	got, gotReason := SnapshotCompatibility(current, version, platform, service, system)
	if got != want || gotReason != wantReason {
		t.Fatalf("mode=%s platform=%q version=%d source=%q service=%q readable=%v: got %v %q want %v %q", mode, current, version, platform, service, system, got, gotReason, want, wantReason)
	}
}

func assertField(t *testing.T, scope string, allowed, exists bool, count int) {
	t.Helper()
	want := errText(orig.ValidateFieldValue(scope, allowed, exists, count))
	got := errText(ValidateFieldValue(scope, allowed, exists, count))
	if got != want {
		t.Fatalf("mode=%s scope=%q allowed=%v exists=%v count=%d: got %v want %v", mode, scope, allowed, exists, count, got, want)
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
	t.Logf("mode=%s calls=%d mismatches=%d", mode, count, Mismatches.Load())
}

func decodeArguments(t *testing.T, raw []json.RawMessage, destinations ...any) {
	t.Helper()
	if len(raw) != len(destinations) {
		t.Fatal("invalid argument count")
	}
	for i, target := range destinations {
		if err := json.Unmarshal(raw[i], target); err != nil {
			t.Fatal(err)
		}
	}
}

func TestStructuredPoliciesMatchReference(t *testing.T) {
	f, err := os.Open("../../inputs.jsonl")
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	start, count := Calls.Load(), int64(0)
	scanner := bufio.NewScanner(f)
	for scanner.Scan() {
		var input struct {
			Function string            `json:"fn"`
			Args     []json.RawMessage `json:"args"`
		}
		if err := json.Unmarshal(scanner.Bytes(), &input); err != nil {
			t.Fatal(err)
		}
		switch input.Function {
		case "SnapshotCompatibility":
			var current, platform, service string
			var version int
			var readable bool
			decodeArguments(t, input.Args, &current, &version, &platform, &service, &readable)
			assertCompatibility(t, current, version, platform, service, readable)
		case "ValidateFieldValue":
			var scope string
			var allowed, exists bool
			var items int
			decodeArguments(t, input.Args, &scope, &allowed, &exists, &items)
			assertField(t, scope, allowed, exists, items)
		default:
			t.Fatalf("unexpected function %q", input.Function)
		}
		count++
	}
	if err := scanner.Err(); err != nil {
		t.Fatal(err)
	}
	if count == 0 {
		t.Fatal("policy corpus is empty")
	}
	assertCounters(t, start, count)
}

func TestGeneratedPoliciesMatchReference(t *testing.T) {
	rng := rand.New(rand.NewSource(20261208))
	platforms := []string{"windows", "darwin", "", "linux", "Windows", "未知"}
	scopes := []string{"git", "npm", "system", "windows", "environment", "unknown", ""}
	services := []string{"", "wifi-id", " ", "服务-id"}
	start := Calls.Load()
	const iterations = 1200
	for i := 0; i < iterations; i++ {
		assertCompatibility(t, platforms[rng.Intn(len(platforms))], rng.Intn(9)-2, platforms[rng.Intn(len(platforms))], services[rng.Intn(len(services))], rng.Intn(2) == 0)
		assertField(t, scopes[rng.Intn(len(scopes))], rng.Intn(2) == 0, rng.Intn(2) == 0, rng.Intn(6)-1)
	}
	assertCounters(t, start, iterations*2)
}
