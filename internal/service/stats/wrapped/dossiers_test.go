package wrapped

import (
	"bytes"
	"encoding/json"
	"slices"
	"strings"
	"testing"
)

func TestDossierCandidates(t *testing.T) {
	shifts := func(n int) map[int32]struct{} {
		rounds := make(map[int32]struct{})
		for i := range n {
			rounds[int32(i)] = struct{}{}
		}
		return rounds
	}
	crew := map[string]map[int32]struct{}{
		"ckey:large": shifts(101), "ckey:edge": shifts(100), "ckey:small": shifts(99),
		"char:unknown": shifts(300), "ckey:tied": shifts(100),
	}
	got := dossierCandidates(crew, []peerIntEntry{{name: "large", val: 60}, {name: "antag", val: 50}, {name: "other", val: 49}})
	if !slices.Equal(got, []string{"large", "edge", "tied", "antag"}) {
		t.Fatalf("unexpected candidates %v", got)
	}
	if len(dossierCandidates(nil, nil)) != 0 {
		t.Fatal("empty year")
	}
}

func TestDossierArchive(t *testing.T) {
	d := &PlayerCharactersResponse{ResolvedCkey: "test", ExactMatch: true, Characters: []DiscoveredCharacter{
		{Name: "A", SelectedByDefault: true, ShiftsInYear: 1},
		{Name: "B", SelectedByDefault: true, ShiftsInYear: 2},
		{Name: "C", SelectedByDefault: false, ShiftsInYear: 100},
		{Name: "D", SelectedByDefault: true, ShiftsInYear: 0},
	}}
	report := &PlayerWrappedResponse{Year: 2026, Ckey: "test", Characters: []string{"A", "B"}, Rankings: []PlayerRankingItem{}}
	record, err := packPair(preparedPair{d, report})
	if err != nil {
		t.Fatal(err)
	}
	raw, err := encodeGobGzip(dossierIndex{Year: 2026, Items: map[string][]byte{"test": record}})
	if err != nil {
		t.Fatal(err)
	}
	var idx dossierIndex
	if err = decodeGobGzip(raw, &idx); err != nil {
		t.Fatal(err)
	}
	chars, p := idx.lookup(2026, "Test", []string{"B", "A"})
	if chars == nil || p == nil {
		t.Fatal("missing prepared dossier")
	}
	before, _ := json.Marshal(report)
	after, _ := json.Marshal(p)
	if !bytes.Equal(before, after) {
		t.Fatal("changed JSON contract")
	}
	for _, names := range [][]string{{"A"}, {"A", "B", "C"}, {"C"}} {
		if _, p := idx.lookup(2026, "test", names); p != nil {
			t.Fatal("custom selection matched default")
		}
	}
	if d, _ := idx.lookup(2025, "test", nil); d != nil {
		t.Fatal("wrong year")
	}
	idx.Items["other"] = record
	if d, _ := idx.lookup(2026, "other", nil); d != nil {
		t.Fatal("wrong owner")
	}
	idx.Items["test"] = record[:len(record)-4]
	if d, _ := idx.lookup(2026, "test", nil); d != nil {
		t.Fatal("truncated checksum")
	}
	idx.Items["test"] = []byte("corrupt")
	if d, _ := idx.lookup(2026, "test", nil); d != nil {
		t.Fatal("invalid archive")
	}
}

func TestLeaderLabelFormatAndDossierLookup(t *testing.T) {
	if got := leaderLabel("7", "33", "alphastrike9", 0); got != "Среднее: 7 · Лидер: 33 (alphastrike9)" {
		t.Fatalf("single leader label mismatch: %q", got)
	}
	longName := "ABCDEFGHIJKLMNOPQRSTUVWXYZ"
	wantTrunc := "Среднее: 7 · Лидер: 33 (" + TruncateRunes(longName, 18) + ")"
	if got := leaderLabel("7", "33", longName, 0); got != wantTrunc {
		t.Fatalf("truncated leader label mismatch: got %q, want %q", got, wantTrunc)
	}
	if got := leaderLabel("7", "33", "   ", 0); got != "Среднее: 7 · Рекорд: 33" {
		t.Fatalf("empty leader label mismatch: %q", got)
	}
	if got := leaderLabel("7", "33", "alphastrike9", 1); got != "Среднее: 7 · Рекорд: 33 (на первом месте 2)" {
		t.Fatalf("tied leader label mismatch: %q", got)
	}

	label := "Среднее: 7 · Лидер: 33 (example)"
	saved, err := packPair(preparedPair{
		&PlayerCharactersResponse{ResolvedCkey: "test"},
		&PlayerWrappedResponse{Year: 2026, Ckey: "test", Rankings: []PlayerRankingItem{{LeaderLabel: label}}},
	})
	if err != nil {
		t.Fatal(err)
	}
	idx := dossierIndex{Year: 2026, Items: map[string][]byte{"test": saved}}
	_, d := idx.lookup(2026, "test", nil)
	if d == nil || d.Rankings[0].LeaderLabel != label {
		t.Fatalf("prepared dossier did not preserve leader label: %+v", d)
	}
}

func TestFillPlayerRankingsLeaderScope(t *testing.T) {
	dists := &YearDistributions{
		PlayerCrew: &CrewDistSet{
			CrewShifts: &RankedDist{ValuesDesc: []int{50, 20}, Mean: 35, LeaderName: "alphastrike9", LeaderVal: 50},
		},
		CharCrew: &CrewDistSet{
			CrewShifts: &RankedDist{ValuesDesc: []int{40, 15}, Mean: 27.5, LeaderName: "Wally Tudor", LeaderVal: 40},
		},
		BestCash:        &RankedFloatDist{ValuesDesc: []float64{9000, 1000}, Mean: 5000, LeaderName: "richckey", LeaderVal: 9000},
		CharBestCash:    &RankedFloatDist{ValuesDesc: []float64{9000, 1000}, Mean: 5000, LeaderName: "Richie Rich", LeaderVal: 9000},
		WorstDamage:     &RankedDist{ValuesDesc: []int{500, 150}, Mean: 325, LeaderName: "tankckey", LeaderVal: 500},
		CharWorstDamage: &RankedDist{ValuesDesc: []int{500, 150}, Mean: 325, LeaderName: "Damage Sponge", LeaderVal: 500},
		AwardsTotal:     &RankedDist{ValuesDesc: []int{12, 3}, Mean: 7.5, LeaderName: "medalckey", LeaderVal: 12},
		CharAwardsTotal: &RankedDist{ValuesDesc: []int{12, 3}, Mean: 7.5, LeaderName: "Hero Name", LeaderVal: 12},
		AntagRounds:     &RankedDist{ValuesDesc: []int{30, 10}, Mean: 20, LeaderName: "traitorckey", LeaderVal: 30},
		ArenaKills:      &RankedDist{ValuesDesc: []int{25, 25, 5}, Mean: 18.3, LeaderName: "arenackey", LeaderVal: 25},
	}

	find := func(items []PlayerRankingItem, title string) *PlayerRankingItem {
		for i := range items {
			if items[i].Title == title {
				return &items[i]
			}
		}
		return nil
	}

	ckeyResp := &PlayerWrappedResponse{
		Year:         2026,
		Ckey:         "viewer",
		Characters:   []string{"Viewer Char"},
		HasCrewData:  true,
		HasAntagData: true,
		HasArenaData: true,
		Crew:         PlayerCrewDossier{TotalShifts: 20, BestCash: 1000, WorstDamage: 150},
		Targeted:     PlayerTargetedDossier{Medals: []MedalShowcaseItem{{}, {}, {}}},
		Antag:        PlayerAntagDossier{AntagRounds: 10},
		Arena:        PlayerArenaDossier{Kills: 25},
	}
	fillPlayerRankingsAndBenchmarks(2026, ckeyResp, false, dists)
	for title, want := range map[string]string{
		"Работяга года (смены)":    "(alphastrike9)",
		"Богатейший чек смены":     "(richckey)",
		"Губка для урона (рекорд)": "(tankckey)",
		"Награды и ачивки года":    "(medalckey)",
		"Активность на рольках":    "(traitorckey)",
		"Гладиатор Арены (EORG)":   "(на первом месте 2)",
	} {
		item := find(ckeyResp.Rankings, title)
		if item == nil || !strings.Contains(item.LeaderLabel, want) {
			t.Errorf("ckey mode %q: got %+v, want substring %q", title, item, want)
		}
	}

	charResp := &PlayerWrappedResponse{
		Year:        2026,
		Characters:  []string{"Viewer Char"},
		HasCrewData: true,
		Crew:        PlayerCrewDossier{TotalShifts: 15, BestCash: 1000, WorstDamage: 150},
		Targeted:    PlayerTargetedDossier{Medals: []MedalShowcaseItem{{}, {}, {}}},
	}
	fillPlayerRankingsAndBenchmarks(2026, charResp, false, dists)
	for title, want := range map[string]string{
		"Работяга года (смены)":    "(Wally Tudor)",
		"Богатейший чек смены":     "(Richie Rich)",
		"Губка для урона (рекорд)": "(Damage Sponge)",
		"Награды и ачивки года":    "(Hero Name)",
	} {
		item := find(charResp.Rankings, title)
		if item == nil || !strings.Contains(item.LeaderLabel, want) {
			t.Errorf("character mode %q: got %+v, want substring %q", title, item, want)
		}
	}
}
