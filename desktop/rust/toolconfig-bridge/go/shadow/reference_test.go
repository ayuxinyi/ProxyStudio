package toolconfig

import (
	"bufio"
	"encoding/json"
	"math/rand"
	"os"
	"testing"

	orig "proxystudio/internal/toolconfig"
)

func assertJSON(t *testing.T, got, want any) {
	t.Helper()
	a, err := json.Marshal(got)
	if err != nil {
		t.Fatal(err)
	}
	b, err := json.Marshal(want)
	if err != nil {
		t.Fatal(err)
	}
	if string(a) != string(b) {
		t.Fatalf("mode=%s: got %s want %s", mode, a, b)
	}
}

func checkParser(t *testing.T, fn, output string) {
	t.Helper()
	switch fn {
	case "ParseGitOutput":
		assertJSON(t, ParseGitOutput(output), orig.ParseGitOutput(output))
	case "ParseNpmOutput":
		got, gotErr := ParseNpmOutput(output)
		want, wantErr := orig.ParseNpmOutput(output)
		assertJSON(t, got, want)
		assertJSON(t, errText(gotErr), errText(wantErr))
	default:
		t.Fatal("unknown parser", fn)
	}
}

func checkCounters(t *testing.T, start, count int64) {
	t.Helper()
	want := start
	if mode == "shadow" {
		want += count
	}
	if Calls.Load() != want || Mismatches.Load() != 0 {
		t.Fatalf("mode=%s calls=%d want=%d mismatches=%d", mode, Calls.Load(), want, Mismatches.Load())
	}
	t.Logf("mode=%s calls=%d mismatches=%d", mode, count, Mismatches.Load())
}

func TestStructuredParsersMatchReference(t *testing.T) {
	f, err := os.Open("../../inputs.jsonl")
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	scanner := bufio.NewScanner(f)
	start, count := Calls.Load(), int64(0)
	for scanner.Scan() {
		var input struct {
			Fn   string   `json:"fn"`
			Args []string `json:"args"`
		}
		if err := json.Unmarshal(scanner.Bytes(), &input); err != nil {
			t.Fatal(err)
		}
		if len(input.Args) != 1 {
			t.Fatal("invalid parser corpus")
		}
		checkParser(t, input.Fn, input.Args[0])
		count++
	}
	if err := scanner.Err(); err != nil {
		t.Fatal(err)
	}
	if count == 0 {
		t.Fatal("empty parser corpus")
	}
	checkCounters(t, start, count)
}

func TestGeneratedParsersMatchReference(t *testing.T) {
	rng := rand.New(rand.NewSource(20261206))
	alphabet := []rune("ab中文\x00\n\r\t\\\"${;}")
	start := Calls.Load()
	const iterations = 600
	for i := 0; i < iterations; i++ {
		text := make([]rune, rng.Intn(120))
		for j := range text {
			text[j] = alphabet[rng.Intn(len(alphabet))]
		}
		checkParser(t, "ParseGitOutput", string(text))
		encoded, err := json.Marshal(map[string]any{"proxy": string(text), "https-proxy": nil})
		if err != nil {
			t.Fatal(err)
		}
		checkParser(t, "ParseNpmOutput", string(encoded))
	}
	checkCounters(t, start, iterations*2)
}
