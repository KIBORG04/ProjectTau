package wrapped

import (
	"fmt"
	"os"
	"path/filepath"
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
