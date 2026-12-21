package errodb_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"ssstatistics/internal/errodb"
)

func TestLoadYearDataFromCSVDir(t *testing.T) {
	dir := t.TempDir()

	writeFile := func(name, content string) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(dir, name), []byte(content), 0600); err != nil {
			t.Fatalf("failed writing %s: %v", name, err)
		}
	}

	// Older erro_round dump that must be shadowed by the newer timestamped file.
	writeFile("erro_round_20260101.csv",
		"id;start_datetime;server_port\n"+
			"999;2026-01-01 00:00:00;2506\n",
	)
	// Newer erro_round dump with UTF-8 BOM, quoted headers, init_datetime fallback, and non-target years.
	writeFile("erro_round_20261201.csv",
		"\ufeff\"id\";\"initialize_datetime\";\"start_datetime\";\"end_datetime\";\"shutdown_datetime\";\"server_port\";\"game_mode\";\"game_mode_result\";\"end_state\";\"map_name\"\n"+
			"10;2026-02-01 10:00:00;2026-02-01 10:05:00;2026-02-01 11:00:00;2026-02-01 11:05:00;2506;secret;win;proper completion;Box Station\n"+
			"11;2026-03-01 09:00:00;;0000-00-00 00:00:00;;2507;extended;;;;Gamma\n"+
			"12;2025-12-31 23:00:00;2025-12-31 23:05:00;;;2506;secret;;;Box Station\n"+
			"13;2027-01-01 00:00:00;2027-01-01 00:05:00;;;2506;secret;;;Box Station\n",
	)
	// erro_feedback with skipped vars and non-target year.
	writeFile("erro_feedback_20261201.csv",
		"round_id;time;var_name;var_value;details\n"+
			"10;2026-02-01 10:30:00;round_end_clients;42;\n"+
			"10;2026-02-01 10:30:00;server_ip;0;127.0.0.1\n"+
			"10;2026-02-01 10:30:00;round_start;1;\n"+
			"10;2026-02-01 10:30:00;traitor_objective;1;steal\n"+
			"10;2026-02-01 10:30:00;traitor_success;1;yes\n"+
			"10;2025-12-31 23:59:59;round_end_clients;99;\n"+
			"10;2026-04-05 12:00:00;radio_usage;0;COM-12\n",
	)
	// erro_death with target and non-target year.
	writeFile("erro_death_20261201.csv",
		"tod;pod;coord;job;special;name;laname;bruteloss;brainloss;fireloss;oxyloss\n"+
			"2026-02-01 10:45:00;Medbay;100,110,2;Assistant;;John Doe;Bad Guy;50;0;10;20\n"+
			"2025-12-31 23:00:00;Bar;10,20,2;Clown;;Old Guy;;10;0;0;0\n",
	)
	// Community CSV to verify raw.Community is loaded alongside raw tables.
	writeFile("erro_monthly_online_20261201.csv",
		"active_year;active_month;unique_players;logins_count;new_players;night_logins\n"+
			"2026;2;120;450;15;30\n"+
			"2025;2;100;380;10;25\n",
	)

	raw, err := errodb.LoadYearDataFromCSVDir(dir, 2026)
	if err != nil {
		t.Fatalf("LoadYearDataFromCSVDir(2026) failed: %v", err)
	}
	if raw.Source != "csv" || raw.Year != 2026 {
		t.Fatalf("unexpected metadata: source=%q year=%d", raw.Source, raw.Year)
	}

	if len(raw.Rounds) != 2 {
		t.Fatalf("expected 2 rounds from newest file for 2026, got %d: %+v", len(raw.Rounds), raw.Rounds)
	}
	if raw.Rounds[0].ID != 10 || raw.Rounds[0].MapName != "Box Station" || !raw.Rounds[0].HasStart || !raw.Rounds[0].HasEnd {
		t.Fatalf("unexpected first round: %+v", raw.Rounds[0])
	}
	if raw.Rounds[1].ID != 11 || raw.Rounds[1].HasStart || !raw.Rounds[1].HasInit || raw.Rounds[1].HasEnd {
		t.Fatalf("expected round 11 to fall back to initialize_datetime without start/end: %+v", raw.Rounds[1])
	}

	if len(raw.Feedback) != 2 {
		t.Fatalf("expected 2 filtered feedback rows for 2026, got %d: %+v", len(raw.Feedback), raw.Feedback)
	}
	if raw.Feedback[0].VarName != "round_end_clients" || raw.Feedback[0].VarValue != 42 {
		t.Fatalf("unexpected feedback[0]: %+v", raw.Feedback[0])
	}
	if raw.Feedback[1].VarName != "radio_usage" || raw.Feedback[1].Details != "COM-12" {
		t.Fatalf("unexpected feedback[1]: %+v", raw.Feedback[1])
	}

	if len(raw.Deaths) != 1 {
		t.Fatalf("expected 1 death row for 2026, got %d: %+v", len(raw.Deaths), raw.Deaths)
	}
	d := raw.Deaths[0]
	if d.Pod != "Medbay" || d.Coord != "100,110,2" || d.Name != "John Doe" || d.Laname != "Bad Guy" || d.Brute != 50 || d.Fire != 10 || d.Oxy != 20 {
		t.Fatalf("unexpected death row: %+v", d)
	}

	if len(raw.Community.Monthly) != 1 || raw.Community.Monthly[0].Month != 2 || raw.Community.Monthly[0].New != 15 {
		t.Fatalf("unexpected community monthly stats: %+v", raw.Community.Monthly)
	}
	if raw.Community.PrevYearNewPlayers != 10 {
		t.Fatalf("expected PrevYearNewPlayers=10, got %d", raw.Community.PrevYearNewPlayers)
	}

	if _, err := errodb.LoadYearDataFromCSVDir(filepath.Join(dir, "missing"), 2026); err == nil {
		t.Fatal("expected error for missing CSV directory")
	}
}

func resolveLocalErroCSVDir() string {
	if envDir := strings.TrimSpace(os.Getenv("WRAPPED_ERRO_CSV_DIR")); envDir != "" {
		return envDir
	}
	candidate := filepath.Join("..", "..", "config", "erro_csv")
	entries, err := os.ReadDir(candidate)
	if err != nil {
		return ""
	}
	for _, e := range entries {
		if !e.IsDir() && strings.HasSuffix(strings.ToLower(e.Name()), ".csv") {
			return candidate
		}
	}
	return ""
}

func TestLoadYearDataFromCSVDirIntegration(t *testing.T) {
	dir := resolveLocalErroCSVDir()
	if dir == "" {
		t.Skip("set WRAPPED_ERRO_CSV_DIR or place dumps in config/erro_csv/ to run local CSV integration test")
	}

	raw, err := errodb.LoadYearDataFromCSVDir(dir, 2026)
	if err != nil {
		t.Fatalf("LoadYearDataFromCSVDir(2026) failed: %v", err)
	}
	if raw.Source != "csv" || raw.Year != 2026 {
		t.Fatalf("unexpected metadata: source=%q year=%d", raw.Source, raw.Year)
	}
	if len(raw.Rounds) == 0 && len(raw.Feedback) == 0 && len(raw.Deaths) == 0 {
		t.Fatalf("expected non-empty records loaded from %s for year 2026", dir)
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

	t.Logf("Loaded 2026 CSV from %s: %d rounds, %d feedback, %d deaths", dir, len(raw.Rounds), len(raw.Feedback), len(raw.Deaths))
}
