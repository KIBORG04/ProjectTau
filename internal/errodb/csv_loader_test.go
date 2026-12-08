package errodb_test

import (
	"os"
	"testing"

	"ssstatistics/internal/errodb"
)

func TestLoadYearDataFromCSVDir(t *testing.T) {
	dir := `C:\Users\Alexey\Downloads\results`
	if info, err := os.Stat(dir); err != nil || !info.IsDir() {
		t.Skipf("sample erro CSV dir %s not present, skipping", dir)
	}

	raw, err := errodb.LoadYearDataFromCSVDir(dir, 2026)
	if err != nil {
		t.Fatalf("LoadYearDataFromCSVDir(2026) failed: %v", err)
	}
	if raw.Source != "csv" || raw.Year != 2026 {
		t.Fatalf("unexpected metadata: source=%q year=%d", raw.Source, raw.Year)
	}
	if len(raw.Rounds) < 1000 {
		t.Errorf("expected > 1000 rounds in 2026, got %d", len(raw.Rounds))
	}
	if len(raw.Feedback) < 10000 {
		t.Errorf("expected > 10000 feedback rows in 2026, got %d", len(raw.Feedback))
	}
	if len(raw.Deaths) < 5000 {
		t.Errorf("expected > 5000 deaths in 2026, got %d", len(raw.Deaths))
	}

	for _, r := range raw.Rounds {
		ref := r.StartAt
		if !r.HasStart {
			ref = r.InitAt
		}
		if ref.Year() != 2026 {
			t.Fatalf("round %d leaked from year %d into 2026", r.ID, ref.Year())
		}
	}
	for _, f := range raw.Feedback {
		if f.Time.Year() != 2026 {
			t.Fatalf("feedback var %s leaked from year %d into 2026", f.VarName, f.Time.Year())
		}
	}
	for _, d := range raw.Deaths {
		if d.Tod.Year() != 2026 {
			t.Fatalf("death in %s leaked from year %d into 2026", d.Pod, d.Tod.Year())
		}
	}

	t.Logf("Loaded 2026 CSV: %d rounds, %d feedback, %d deaths", len(raw.Rounds), len(raw.Feedback), len(raw.Deaths))
}
