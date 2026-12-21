package errodb

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestCommunityCSV(t *testing.T) {
	dir := t.TempDir()
	for table, data := range map[string]string{
		"monthly_online":  "active_year;active_month;unique_players;new_players;logins_count;night_logins\n2025;4;99;2;100;3\n2026;2;40;20;110;5\n2026;1;31;7;90;10",
		"player_cohorts":  "active_year;join_year;active_players;logins_count;retained_1000m_players;veterans_10000m_players;hardcore_50000m_players\n2026;2019;33;121;30;19;5\n2024;2024;5;6;0;0;0",
		"ban_stats":       "ban_year;bantype;job;bans_count;unbanned_count;total_duration_min;rookie_lt_1000m_bans;veteran_gt_10000m_bans\n2026;JOB_TEMPBAN;AI;3;1;1440;1;2\n2026;JOB_PERMABAN;AI;2;0;0;2;0\n2026;CHAT_TEMPBAN;OOC;1;0;120;0;0\n2024;JOB_TEMPBAN;AI;99;0;0;0;0",
		"whitelist_stats": "event_year;event_month;role;ban;records_count\n2026;2;machine;0;5\n2026;3;machine;1;2\n2025;6;machine;1;99",
		"library_stats":   "category;books_count;total_chars\nFiction;100;150000",
	} {
		if err := os.WriteFile(filepath.Join(dir, "erro_"+table+"_20261213.csv"), []byte(data), 0600); err != nil {
			t.Fatal(err)
		}
	}
	raw, err := LoadYearDataFromCSVDir(dir, 2026)
	if err != nil {
		t.Fatal(err)
	}
	s := raw.Community
	if s.Empty() || len(s.Monthly) != 2 || s.Monthly[0] != (MonthlyOnline{1, 31, 90, 7, 10}) || len(s.Cohorts) != 1 || s.Cohorts[0] != (PlayerCohort{Joined: 2019, Active: 33, Logins: 121, Retained: 30, Veterans: 19, Hardcore: 5}) {
		t.Fatalf("unexpected activity %+v", s)
	}
	if s.PrevYearNewPlayers != 2 {
		t.Fatalf("expected PrevYearNewPlayers=2, got %d", s.PrevYearNewPlayers)
	}
	if b := s.Bans; b == nil || b.ByJob["AI"] != 5 || len(b.ByJob) != 1 || b.ByType["CHAT_TEMPBAN"] != 1 || b.Unbanned != 1 || b.Minutes != 1560 || b.Rookies != 3 || b.Veterans != 2 {
		t.Fatalf("incorrect bans %+v", b)
	}
	if a := s.Whitelist["machine"]; a == nil || a.Granted != 5 || a.Revoked != 2 {
		t.Fatalf("incorrect access %+v", a)
	}
	older := LoadCommunityCSV(dir, 2020)
	if older.Library["Fiction"] != (BookStats{100, 150000}) || older.Bans != nil || len(older.Monthly)+len(older.Cohorts)+len(older.Whitelist) != 0 {
		t.Fatalf("incorrect year filtering %+v", older)
	}
}

func TestCommunityNewFormatCSV(t *testing.T) {
	dir := t.TempDir()
	for table, data := range map[string]string{
		"monthly_online": "active_year;active_month;unique_players;logins_count;new_players;night_logins\n2025;12;50;300;11;20\n2026;1;60;400;4;30",
		"player_cohorts": "active_year;join_year;active_players;logins_count;active_5d_players;regular_20d_players\n2025;2021;100;500;60;25\n2025;2025;11;40;5;1\n2026;2026;4;30;2;1",
		"ban_stats":      "ban_year;bantype;bans_count;raw_rows_count;unbanned_count;total_duration_min;rookie_lt_1000m_bans;veteran_gt_10000m_bans\n2026;JOB_TEMPBAN;5;24;1;5000;0;4\n2026;PERMABAN;3;3;0;0;3;0",
		"ban_job_stats":  "ban_year;bantype;job;bans_count;single_job_bans;batch_job_bans;unbanned_count;total_duration_min\n2026;JOB_TEMPBAN;Clown;2;2;0;0;1440\n2026;JOB_PERMABAN;Clown;1;1;0;1;0\n2026;JOB_TEMPBAN;Captain;4;1;3;1;2880",
		"library_books":  "id;category;title;author;chars_count\n1;Fiction;Short;A;100\n2;Fiction;B2;B;2000\n3;Reference;B3;C;5000\n4;Religion;B4;D;3000\n5;Non-Fiction;B5;E;4000\n6;Fiction;B6;F;6000\n7;Reference;B7;G;1500",
	} {
		if err := os.WriteFile(filepath.Join(dir, "erro_"+table+"_20261215.csv"), []byte(data), 0600); err != nil {
			t.Fatal(err)
		}
	}

	s := LoadCommunityCSV(dir, 2026)
	if s.PrevYearNewPlayers != 11 || s.PrevYearActivePlayers != 111 {
		t.Fatalf("unexpected prev year totals: new=%d active=%d", s.PrevYearNewPlayers, s.PrevYearActivePlayers)
	}
	if len(s.Cohorts) != 1 || s.Cohorts[0].Active5d != 2 || s.Cohorts[0].Regular20d != 1 {
		t.Fatalf("unexpected 2026 cohort: %+v", s.Cohorts)
	}
	if s.Bans == nil || s.Bans.RawRows != 27 || s.Bans.ByType["JOB_TEMPBAN"] != 5 {
		t.Fatalf("unexpected ban totals: %+v", s.Bans)
	}
	clown := s.Bans.ByJobDetail["Clown"]
	if clown == nil || clown.Total != 3 || clown.Single != 3 || clown.Batch != 0 || clown.Unbanned != 1 || clown.Minutes != 1440 || s.Bans.ByJob["Clown"] != 3 {
		t.Fatalf("unexpected Clown detail: %+v, ByJob=%+v", clown, s.Bans.ByJob)
	}
	if len(s.FeaturedBooks) != 7 || s.FeaturedBooks[0].ID != 6 || s.FeaturedBooks[4].ID != 2 {
		t.Fatalf("unexpected FeaturedBooks: %+v", s.FeaturedBooks)
	}
	if len(s.RecentBooks) != 7 || s.RecentBooks[0].ID != 7 || s.RecentBooks[4].ID != 3 {
		t.Fatalf("unexpected RecentBooks: %+v", s.RecentBooks)
	}
}

func TestCommunityLibraryTextCleaning(t *testing.T) {
	dir := t.TempDir()
	data := strings.Join([]string{
		`id;category;title;author;chars_count`,
		`1;Non-Fiction;Рубаи Часть 1;"Омар Хай&#1103;м";500`,
		`2;Fiction;"Си&#255;ние извне";"Destra Shakit&#39;ta";400`,
		`3;Reference;Строка 1<br>Строка 2;Библиотекарь<br/>;300`,
		`4;Fiction;"&#34;A &amp; B&#34;";Автор;200`,
		`5;Fiction;  <br>  ;Пустой заголовок;100`,
	}, "\n")
	if err := os.WriteFile(filepath.Join(dir, "erro_library_books_20261219.csv"), []byte(data), 0600); err != nil {
		t.Fatal(err)
	}

	s := LoadCommunityCSV(dir, 2026)
	if len(s.FeaturedBooks) != 4 {
		t.Fatalf("expected 4 books after dropping blank title, got %d: %+v", len(s.FeaturedBooks), s.FeaturedBooks)
	}
	want := []struct {
		id     int
		title  string
		author string
	}{
		{1, "Рубаи Часть 1", "Омар Хайям"},
		{2, "Сияние извне", "Destra Shakit'ta"},
		{3, "Строка 1 Строка 2", "Библиотекарь"},
		{4, `"A & B"`, "Автор"},
	}
	for i, w := range want {
		got := s.FeaturedBooks[i]
		if got.ID != w.id || got.Title != w.title || got.Author != w.author {
			t.Fatalf("book %d mismatch: got %+v, want id=%d title=%q author=%q", i, got, w.id, w.title, w.author)
		}
	}

	directCases := []struct {
		raw  string
		want string
	}{
		{"Омар Хай&amp;#1103;м", "Омар Хайям"},
		{"Си&amp;#255;ние", "Сияние"},
		{"Си&#xFF;ние", "Сияние"},
		{"Си&#xff;ние", "Сияние"},
		{"Си&#0255;ние", "Сияние"},
		{`&#34;A &amp; B&#34;`, `"A & B"`},
		{"Омар Хай&#1103;м<br>Часть 1", "Омар Хайям Часть 1"},
	}
	for _, tc := range directCases {
		if got := CleanLibraryText(tc.raw); got != tc.want {
			t.Fatalf("CleanLibraryText(%q) = %q, want %q", tc.raw, got, tc.want)
		}
	}
}

func TestCommunityPrefersCohortNewOverMonthlyNew(t *testing.T) {
	dir := t.TempDir()
	for table, data := range map[string]string{
		"monthly_online": "active_year;active_month;unique_players;logins_count;new_players;night_logins\n2025;12;50;300;99;20\n2026;1;60;400;4;30",
		"player_cohorts": "active_year;join_year;active_players;logins_count;active_5d_players;regular_20d_players\n2025;2021;100;500;60;25\n2025;2025;42;120;10;2\n2026;2026;4;30;2;1",
	} {
		if err := os.WriteFile(filepath.Join(dir, "erro_"+table+"_20261222.csv"), []byte(data), 0600); err != nil {
			t.Fatal(err)
		}
	}

	s := LoadCommunityCSV(dir, 2026)
	if s.PrevYearNewPlayers != 42 {
		t.Fatalf("expected PrevYearNewPlayers=42 from erro_player_cohorts, got %d", s.PrevYearNewPlayers)
	}
}
