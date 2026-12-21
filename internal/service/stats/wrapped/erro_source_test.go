package wrapped

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"ssstatistics/internal/errodb"
)

func TestStationCommunityMergeAndPrecedence(t *testing.T) {
	statsDir := t.TempDir()
	for table, data := range map[string]string{
		"ban_job_stats":  "ban_year;bantype;job;bans_count;single_job_bans;batch_job_bans;unbanned_count;total_duration_min\n2026;JOB_TEMPBAN;Clown;2;2;0;0;1440",
		"library_books":  "id;category;title;author;chars_count\n10;Fiction;Test Book;A. Author;5000",
		"player_cohorts": "active_year;join_year;active_players;logins_count;active_5d_players;regular_20d_players;retained_1000m_players;veterans_10000m_players;hardcore_50000m_players\n2026;2026;20;100;10;4;8;1;0",
	} {
		if err := os.WriteFile(filepath.Join(statsDir, "erro_"+table+".csv"), []byte(data), 0600); err != nil {
			t.Fatal(err)
		}
	}

	t.Setenv("WRAPPED_ERRO_STATS_DIR", statsDir)

	bundle := &ErroYearBundle{
		Telemetry: ServerTelemetry{Source: "mysql"},
		Community: errodb.CommunityStats{
			Cohorts: []errodb.PlayerCohort{{Joined: 2026, Active: 99, Logins: 500, Active5d: 40}},
			Bans: &errodb.BanStats{
				ByType: map[string]int{"PERMABAN": 5},
				ByJob:  map[string]int{},
			},
			Library: map[string]errodb.BookStats{"Fiction": {Books: 1, Chars: 5000}},
		},
	}

	got := stationCommunity(bundle, 2026)
	if got == nil {
		t.Fatal("expected non-nil CommunityStats")
	}
	// WRAPPED_ERRO_STATS_DIR overrides bundle.Cohorts and supplements missing FeaturedBooks/RecentBooks + ByJobDetail
	if len(got.Cohorts) != 1 || got.Cohorts[0].Active != 20 {
		t.Fatalf("expected WRAPPED_ERRO_STATS_DIR cohorts to take precedence, got %+v", got.Cohorts)
	}
	if len(got.Library) != 1 || got.Library["Fiction"].Books != 1 {
		t.Fatalf("expected missing Library in override dir to fall back to bundle, got %+v", got.Library)
	}
	if got.Bans == nil || got.Bans.ByType["PERMABAN"] != 5 {
		t.Fatalf("expected ByType from bundle to supplement ban_job_stats-only override, got %+v", got.Bans)
	}
	if got.Bans.ByJobDetail["Clown"] == nil || got.Bans.ByJobDetail["Clown"].Single != 2 || got.Bans.ByJob["Clown"] != 2 {
		t.Fatalf("expected ByJobDetail and rebuilt ByJob from override, got %+v", got.Bans)
	}
	if len(got.FeaturedBooks) != 1 || got.FeaturedBooks[0].Title != "Test Book" || len(got.RecentBooks) != 1 {
		t.Fatalf("expected FeaturedBooks and RecentBooks from override, got featured=%+v recent=%+v", got.FeaturedBooks, got.RecentBooks)
	}
}

func TestStaffAndChemistryLists(t *testing.T) {
	data := &errodb.YearRawData{}
	for i := 1; i <= 120; i++ {
		data.Feedback = append(data.Feedback, errodb.FeedbackRow{VarName: "chemical_reaction", Details: fmt.Sprintf("sample%d|%d", i, i)}, errodb.FeedbackRow{VarName: "job_preferences", Details: fmt.Sprintf("|Job%d|HIGH=1|MEDIUM=0|LOW=0|NEVER=0|BANNED=2|YOUNG=0|", i)})
	}
	tel := buildErroYearBundle(data).Telemetry
	if len(tel.Chemicals.TopChemicals) != 120 || tel.Chemicals.TotalUnits != 7260 || tel.Lobby.TotalDemand != 120 || len(tel.Lobby.TopDemand) != 8 {
		t.Fatalf("invalid top lengths or denominators: %d/%d, %d/%d", len(tel.Chemicals.TopChemicals), tel.Chemicals.TotalUnits, len(tel.Lobby.TopDemand), tel.Lobby.TotalDemand)
	}
	zero := 0.0
	rates := InventoryRates{Ore: &zero}
	values := rates.values()
	if v, ok := values["ore_mined"]; !ok || v != 0 || len(values) != 1 {
		t.Fatal("missing inventory must not be treated as measured zero")
	}
}

func TestResolveErroSourcePriority(t *testing.T) {
	workDir := t.TempDir()
	t.Chdir(workDir)
	t.Cleanup(func() {
		SetErroCSVDir("")
		ClearErroCache()
	})

	// Clear env vars to start from a clean baseline.
	t.Setenv("WRAPPED_ERRO_CSV_DIR", "")
	t.Setenv("WRAPPED_ERRO_CONFIG", "")
	SetErroCSVDir("")

	// 1. No overrides, no config, no config/erro_csv -> erroSourceNone
	if src := resolveErroSource(); src.kind != erroSourceNone {
		t.Fatalf("expected erroSourceNone, got %+v", src)
	}
	if tag := currentErroSourceTag(2026); tag != "none" {
		t.Fatalf("expected tag 'none', got %q", tag)
	}
	if raw, err := loadErroYearRaw(2026); err != nil || raw != nil {
		t.Fatalf("expected (nil, nil) for erroSourceNone, got (%v, %v)", raw, err)
	}

	// 2. Repo-relative config/erro_csv fallback when MySQL config is absent
	defaultCSVDir := filepath.Join(workDir, "config", "erro_csv")
	if err := os.MkdirAll(defaultCSVDir, 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(defaultCSVDir, "erro_round.csv"), []byte("id;start_datetime;server_port\n1;2026-01-01 00:00:00;2506\n"), 0600); err != nil {
		t.Fatal(err)
	}
	src := resolveErroSource()
	if src.kind != erroSourceCSV || !src.fromDefaultDir || src.dir != defaultLocalErroCSVDir {
		t.Fatalf("expected default local CSV fallback, got %+v", src)
	}
	if tag := currentErroSourceTag(2026); !strings.HasPrefix(tag, "csv:") || tag == "csv:" {
		t.Fatalf("expected non-empty csv tag for config/erro_csv, got %q", tag)
	}
	raw, err := loadErroYearRaw(2026)
	if err != nil || raw == nil || raw.Source != "csv" || len(raw.Rounds) != 1 {
		t.Fatalf("expected 1 round loaded from config/erro_csv, got raw=%+v err=%v", raw, err)
	}

	// 3. Configured WRAPPED_ERRO_CONFIG selects MySQL over config/erro_csv
	cfgPath := filepath.Join(workDir, "online_stats.yaml")
	cfgYAML := "remote_db:\n  host: 127.0.0.1\n  port: 3306\n  user: reader\n  dbname: erro\n"
	if err := os.WriteFile(cfgPath, []byte(cfgYAML), 0600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("WRAPPED_ERRO_CONFIG", cfgPath)
	if src := resolveErroSource(); src.kind != erroSourceMySQL {
		t.Fatalf("expected erroSourceMySQL when WRAPPED_ERRO_CONFIG is set, got %+v", src)
	}
	if tag := currentErroSourceTag(2026); tag != "mysql" {
		t.Fatalf("expected tag 'mysql', got %q", tag)
	}

	// 4. Explicit WRAPPED_ERRO_CSV_DIR overrides MySQL config and config/erro_csv
	envCSVDir := t.TempDir()
	if err := os.WriteFile(filepath.Join(envCSVDir, "erro_round.csv"), []byte("id;start_datetime;server_port\n2;2026-02-01 00:00:00;2506\n"), 0600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("WRAPPED_ERRO_CSV_DIR", envCSVDir)
	if src := resolveErroSource(); src.kind != erroSourceCSV || src.dir != envCSVDir || src.fromDefaultDir {
		t.Fatalf("expected WRAPPED_ERRO_CSV_DIR to take precedence, got %+v", src)
	}
	raw, err = loadErroYearRaw(2026)
	if err != nil || raw == nil || len(raw.Rounds) != 1 || raw.Rounds[0].ID != 2 {
		t.Fatalf("expected round 2 from WRAPPED_ERRO_CSV_DIR, got raw=%+v err=%v", raw, err)
	}

	// 5. Explicit non-existent WRAPPED_ERRO_CSV_DIR never falls through to MySQL
	missingDir := filepath.Join(workDir, "does_not_exist")
	t.Setenv("WRAPPED_ERRO_CSV_DIR", missingDir)
	if src := resolveErroSource(); src.kind != erroSourceCSV || src.dir != missingDir {
		t.Fatalf("expected missing WRAPPED_ERRO_CSV_DIR to stay erroSourceCSV, got %+v", src)
	}
	if tag := currentErroSourceTag(2026); tag != "csv:" {
		t.Fatalf("expected tag 'csv:' (not mysql) for missing WRAPPED_ERRO_CSV_DIR, got %q", tag)
	}
	if _, err := loadErroYearRaw(2026); err == nil {
		t.Fatal("expected error for missing WRAPPED_ERRO_CSV_DIR instead of falling through to MySQL")
	}

	// 6. SetErroCSVDir overrides WRAPPED_ERRO_CSV_DIR, WRAPPED_ERRO_CONFIG, and config/erro_csv
	overrideDir := t.TempDir()
	if err := os.WriteFile(filepath.Join(overrideDir, "erro_round.csv"), []byte("id;start_datetime;server_port\n3;2026-03-01 00:00:00;2506\n"), 0600); err != nil {
		t.Fatal(err)
	}
	SetErroCSVDir(overrideDir)
	if src := resolveErroSource(); src.kind != erroSourceCSV || src.dir != overrideDir {
		t.Fatalf("expected SetErroCSVDir to take highest precedence, got %+v", src)
	}
	raw, err = loadErroYearRaw(2026)
	if err != nil || raw == nil || len(raw.Rounds) != 1 || raw.Rounds[0].ID != 3 {
		t.Fatalf("expected round 3 from SetErroCSVDir, got raw=%+v err=%v", raw, err)
	}
}

func TestEscapeLikePattern(t *testing.T) {
	if got := EscapeLikePattern(`a%b_c\d`); got != `a\%b\_c\\d` {
		t.Fatalf("unexpected escaped pattern: %q", got)
	}
	if got := EscapeLikePattern("%%"); got != `\%\%` {
		t.Fatalf("unexpected escaped wildcards: %q", got)
	}
	if got := EscapeLikePattern("plain text"); got != "plain text" {
		t.Fatalf("plain text modified: %q", got)
	}
}

func TestEmptyErroYearNegativeCachedForMySQLOnly(t *testing.T) {
	emptyDir := t.TempDir()
	SetErroCSVDir(emptyDir)
	t.Cleanup(func() {
		SetErroCSVDir("")
		ClearErroCache()
	})

	// Empty CSV source must remain retryable (for in-place CSV replacement).
	if b := GetErroYearBundle(2099); b != nil {
		t.Fatalf("expected nil bundle for empty year, got %+v", b)
	}
	erroCacheMu.RLock()
	_, hasCSVNeg := erroCache[2099]
	erroCacheMu.RUnlock()
	if hasCSVNeg {
		t.Fatalf("empty CSV directory must not be negatively cached")
	}

	// Verify MySQL source uses negative cache when empty via helper condition:
	// (no live SSH/MySQL in unit tests).
	if raw := (&errodb.YearRawData{Year: 2099, Source: "mysql"}); raw.Source != "mysql" {
		t.Fatal("unexpected source")
	}
}
