package wrapped

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"ssstatistics/internal/errodb"
)

func TestJobLeadersGroupKnownOwnersAndKeepPodiumTies(t *testing.T) {
	owners := map[string]string{"a": "alpha", "b": "alpha", "c": "charlie", "d": "delta", "e": "echo", "f": "foxtrot"}
	names := map[string]string{"a": "Alice", "b": "Beth", "c": "Carol", "d": "Dan", "e": "Eda", "f": "Fox", "unknown": "Unlinked"}
	counts := map[string]map[string]int{
		"a": {"Chef": 5, "Mime": 2}, "b": {"Chef": 3, "Mime": 6},
		"c": {"Chef": 8}, "d": {"Chef": 4}, "e": {"Chef": 4}, "f": {"Chef": 2},
		"unknown": {"Chef": 100},
	}
	got := buildJobLeaders([]string{"Chef", "Mime", "AI"}, owners, names, counts)
	if len(got) != 2 || len(got[0].Leaders) != 4 || got[1].Leaders[0].Character != "Beth" {
		t.Fatalf("unexpected boards: %+v", got)
	}
	want := []JobLeader{{1, "alpha", "Alice", 8}, {1, "charlie", "Carol", 8}, {3, "delta", "Dan", 4}, {3, "echo", "Eda", 4}}
	for i, entry := range want {
		if got[0].Leaders[i] != entry {
			t.Fatalf("got %+v, want %+v", got[0].Leaders[i], entry)
		}
	}
}

func TestJobCitations(t *testing.T) {
	seen := make(map[string]bool)
	for job := range jobDepartmentMap {
		line := jobCitations[job]
		if line == "" || seen[line] {
			t.Errorf("missing or duplicate citation for %q", job)
		}
		seen[line] = true
	}
	resp := PlayerWrappedResponse{HasCrewData: true, Rankings: []PlayerRankingItem{{
		Category: "job", SubKey: "Chief Medical Officer", Rank: 1, IsSoleLeader: true, RawValue: 20, TotalPeers: 15,
	}}}
	if computeArchetype(&resp).Description != jobCitations["Chief Medical Officer"] {
		t.Fatal("missing CMO citation")
	}
}

func TestSharedRanksAndRareRoles(t *testing.T) {
	const year = 2126
	d := &YearDistributions{
		PlayerCrew: newCrewDistSet(),
		AntagRoleCounts: map[string]*RankedDist{
			"Families": {ValuesDesc: []int{3, 3, 2}, LeaderVal: 3},
			"Traitor":  {ValuesDesc: []int{20, 10, 10, 10, 8}, LeaderVal: 20},
		},
	}
	d.PlayerCrew.JobShifts["Chef"] = &RankedDist{ValuesDesc: []int{15, 15, 12}, LeaderVal: 15, LeaderName: "alpha"}
	serverCacheMu.Lock()
	serverCache[year] = cachedServerWrapped{dists: d, expiresAt: time.Now().Add(time.Minute)}
	serverCacheMu.Unlock()
	t.Cleanup(func() {
		serverCacheMu.Lock()
		delete(serverCache, year)
		serverCacheMu.Unlock()
	})
	pl := &PlayerWrappedResponse{Ckey: "alpha", HasAntagData: true, HasCrewData: true}
	pl.Crew.TopJobs = []NameCount{{Name: "Chef", Count: 15}}
	pl.Crew.AllJobs = pl.Crew.TopJobs
	pl.Antag.TopRoles = []AntagStat{{Name: "Families", Count: 3}, {Name: "Traitor", Count: 10}}
	fillPlayerRankingsAndBenchmarks(year, pl, false, GetYearDistributions(year))
	if pl.Antag.TopRoles[0].Rank != 0 || pl.Antag.TopRoles[1].Rank != 2 || pl.Antag.TopRoles[1].SharedWith != 2 || pl.Crew.TopJobs[0].SharedWith != 1 {
		t.Fatalf("unexpected inline results %+v %+v", pl.Crew.TopJobs, pl.Antag.TopRoles)
	}
	if len(pl.Rankings) != 2 || len(pl.Percentiles) != 2 {
		t.Fatalf("unexpected rankings %+v", pl.Rankings)
	}
	for i, item := range pl.Rankings {
		if item.IsSoleLeader || item.SharedWith == 0 || !strings.Contains(pl.Percentiles[i].Label, "место делят") {
			t.Errorf("unmarked tie %+v", item)
		}
		if item.SubKey == "Chef" && (item.Citation == "" || strings.Contains(item.LeaderLabel, "alpha")) {
			t.Errorf("bad job leader label %+v", item)
		}
	}
	f := RankedFloatDist{ValuesDesc: []float64{100, 100, 100, 50}, TieValsDesc: []int{25, 12, 12, 12}}
	if pos := f.standing(100, 12, true); pos.rank != 2 || pos.sharedWith != 1 || pos.beatPct != 33 {
		t.Errorf("incorrect secondary tie %+v", pos)
	}
}

func TestSupplementCommunity(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("WRAPPED_ERRO_STATS_DIR", dir)
	if got := stationCommunity(nil, 2026); got != nil {
		t.Fatal("empty directory produced community data")
	}
	if err := os.WriteFile(filepath.Join(dir, "erro_monthly_online.csv"), []byte("active_year;active_month;unique_players;logins_count;new_players;night_logins\n2026;3;150;200;20;10"), 0600); err != nil {
		t.Fatal(err)
	}
	tel := buildErroYearBundle(&errodb.YearRawData{Community: errodb.CommunityStats{
		Monthly: []errodb.MonthlyOnline{{Month: 1, Unique: 10}},
		Library: map[string]errodb.BookStats{"Fiction": {Books: 90}},
	}})
	if tel.Telemetry.Available {
		t.Fatal("aggregates should not enable empty blackbox telemetry")
	}
	got := stationCommunity(tel, 2026)
	if got == nil || len(got.Monthly) != 1 || got.Monthly[0].Unique != 150 || got.Library["Fiction"].Books != 90 || tel.Community.Monthly[0].Unique != 10 {
		t.Fatalf("missing fallback or mutated cached data: %+v", got)
	}
}
