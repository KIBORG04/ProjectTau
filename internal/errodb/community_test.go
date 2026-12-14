package errodb

import (
	"os"
	"path/filepath"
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
	if s.Empty() || len(s.Monthly) != 2 || s.Monthly[0] != (MonthlyOnline{1, 31, 90, 7, 10}) || len(s.Cohorts) != 1 || s.Cohorts[0] != (PlayerCohort{2019, 33, 121, 30, 19, 5}) {
		t.Fatalf("unexpected activity %+v", s)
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
