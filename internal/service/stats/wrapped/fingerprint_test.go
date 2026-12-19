package wrapped

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
)

func TestReportFingerprint(t *testing.T) {
	code := calculationHash()
	if code == "" || code != calculationHash() {
		t.Fatal("unstable calculation revision")
	}
	old := reportFingerprint(2026, code, "rev1", "mysql", "csv1")
	if !strings.HasPrefix(old, "mysql:") || len(old) > 128 || old != reportFingerprint(2026, code, "rev1", "mysql", "csv1") {
		t.Fatal("unstable or oversized tag")
	}
	for _, got := range []string{
		reportFingerprint(2025, code, "rev1", "mysql", "csv1"),
		reportFingerprint(2026, code+"x", "rev1", "mysql", "csv1"),
		reportFingerprint(2026, code, "rev2", "mysql", "csv1"),
		reportFingerprint(2026, code, "rev1", "csv:sample", "csv1"),
		reportFingerprint(2026, code, "rev1", "mysql", "csv2"),
	} {
		if got == old {
			t.Fatal("source change ignored")
		}
	}
	if slices.Contains(reportTables, "wrapped_snapshots") || slices.Contains(reportTables, "players") {
		t.Fatal("cache writes and crawler updates must not invalidate reports")
	}
}

func TestCSVContentFingerprint(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "year.csv")
	put := func(data string, stamp time.Time) string {
		t.Helper()
		if err := os.WriteFile(path, []byte(data), 0600); err != nil {
			t.Fatal(err)
		}
		if err := os.Chtimes(path, stamp, stamp); err != nil {
			t.Fatal(err)
		}
		return hashCSVDirFingerprint(dir)
	}
	at := time.Unix(1700000000, 0)
	first := put("a;1", at)
	if first == "" || first == put("a;2", at) {
		t.Fatal("same-length edit missed")
	}
	if first != put("a;1", at.Add(time.Minute)) {
		t.Fatal("timestamp alone invalidated cache")
	}
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	if hashCSVDirFingerprint(dir) != "" {
		t.Fatal("empty directory")
	}
}

func TestCSVRefreshInvalidatesLoadedBundle(t *testing.T) {
	dir := t.TempDir()
	SetErroCSVDir(dir)
	t.Cleanup(func() { SetErroCSVDir("") })
	path := filepath.Join(dir, "erro_round.csv")
	write := func(id string) {
		if err := os.WriteFile(path, []byte("id;start_datetime;server_port\n"+id+";2026-01-01 00:00:00;2506\n"), 0600); err != nil {
			t.Fatal(err)
		}
	}
	write("1")
	old := GetErroYearBundle(2026)
	checkErroSource(2026)
	if old == nil || GetErroYearBundle(2026) != old {
		t.Fatal("unchanged bundle not reused")
	}
	write("2")
	checkErroSource(2026)
	if next := GetErroYearBundle(2026); next == nil || next == old {
		t.Fatal("stale bundle reused")
	}
}
