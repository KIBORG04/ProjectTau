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
		BestCash:             &RankedFloatDist{ValuesDesc: []float64{9000, 1000}, Mean: 5000, LeaderName: "richckey", LeaderVal: 9000},
		CharBestCash:         &RankedFloatDist{ValuesDesc: []float64{9000, 1000}, Mean: 5000, LeaderName: "Richie Rich", LeaderVal: 9000},
		MostDamagedCount:     &RankedDist{ValuesDesc: []int{5, 2}, Mean: 3.5, LeaderName: "tankckey", LeaderVal: 5},
		CharMostDamagedCount: &RankedDist{ValuesDesc: []int{5, 2}, Mean: 3.5, LeaderName: "Damage Sponge", LeaderVal: 5},
		AwardsTotal:          &RankedDist{ValuesDesc: []int{12, 3}, Mean: 7.5, LeaderName: "medalckey", LeaderVal: 12},
		CharAwardsTotal:      &RankedDist{ValuesDesc: []int{12, 3}, Mean: 7.5, LeaderName: "Hero Name", LeaderVal: 12},
		AntagRounds:          &RankedDist{ValuesDesc: []int{30, 10}, Mean: 20, LeaderName: "traitorckey", LeaderVal: 30},
		ArenaKills:           &RankedDist{ValuesDesc: []int{25, 25, 5}, Mean: 18.3, LeaderName: "arenackey", LeaderVal: 25},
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
		Crew:         PlayerCrewDossier{TotalShifts: 20, BestCash: 1000, MostDamagedCount: 2, WorstDamage: 150},
		Targeted:     PlayerTargetedDossier{Medals: []MedalShowcaseItem{{}, {}, {}}},
		Antag:        PlayerAntagDossier{AntagRounds: 10},
		Arena:        PlayerArenaDossier{Kills: 25},
	}
	fillPlayerRankingsAndBenchmarks(2026, ckeyResp, false, dists)
	for title, want := range map[string]string{
		"Работяга года (смены)":  "(alphastrike9)",
		"Богатейший чек смены":   "(richckey)",
		"Губка для урона":        "(tankckey)",
		"Медали и ачивки года":   "(medalckey)",
		"Активность на рольках":  "(traitorckey)",
		"Гладиатор Арены (EORG)": "(на первом месте 2)",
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
		Crew:        PlayerCrewDossier{TotalShifts: 15, BestCash: 1000, MostDamagedCount: 2, WorstDamage: 150},
		Targeted:    PlayerTargetedDossier{Medals: []MedalShowcaseItem{{}, {}, {}}},
	}
	fillPlayerRankingsAndBenchmarks(2026, charResp, false, dists)
	for title, want := range map[string]string{
		"Работяга года (смены)": "(Wally Tudor)",
		"Богатейший чек смены":  "(Richie Rich)",
		"Губка для урона":       "(Damage Sponge)",
		"Медали и ачивки года":  "(Hero Name)",
	} {
		item := find(charResp.Rankings, title)
		if item == nil || !strings.Contains(item.LeaderLabel, want) {
			t.Errorf("character mode %q: got %+v, want substring %q", title, item, want)
		}
	}
}

func TestCharacterAntagScope(t *testing.T) {
	for _, names := range [][]string{nil, {""}, {"One", "Two"}} {
		if predicate, _ := antagIdentity(&PlayerWrappedResponse{Characters: names}); predicate != "" {
			t.Fatal("missing or multiple characters matched roles")
		}
	}
	conflicts := conflictingClaims([]characterClaim{{"O&#39;Neil", "One"}, {"O'Neil", "Other"}, {"Bob", "a.b"}, {"BOB", "ab"}, {"Bob", ""}})
	if !conflicts["o'neil"] || len(conflicts) != 1 {
		t.Fatalf("ownership %v", conflicts)
	}
	p := &PlayerWrappedResponse{Characters: []string{"O'Neil"}, DisputedName: true}
	if predicate, _ := antagIdentity(p); predicate != "" {
		t.Fatal("disputed name included in roles")
	}
	p.DisputedName = false
	if predicate, identity := antagIdentity(p); predicate != "lower(rl.mind_name) IN ?" || len(identity.([]string)) != 2 {
		t.Fatal("expected name variants")
	}
	months := map[int]int{}
	applyAntagRounds(p, nil, months)
	if p.HasAntagData {
		t.Fatal("empty roles created antag dossier")
	}
	applyAntagRounds(p, []antagRound{
		{RoundID: 1, Month: 1, RoleName: "Traitor", IsScored: 1, Win: 1},
		{RoundID: 1, Month: 1, RoleName: "Wizard"},
		{RoundID: 2, Month: 2, RoleName: "Traitor", IsScored: 1},
		{RoundID: 3, Month: 2, RoleName: "Traitor", IsScored: 1},
	}, months)
	if !p.HasAntagData || p.Ckey != "" || p.Antag.AntagRounds != 3 || p.Antag.Wins != 1 || months[1] != 1 || months[2] != 2 || p.Antag.TopRoles[0].Count != 3 {
		t.Fatalf("unexpected character dossier %+v", p.Antag)
	}
	d := &YearDistributions{AntagRounds: &RankedDist{ValuesDesc: []int{10, 5, 3}}, CharAntag: &YearDistributions{AntagRounds: &RankedDist{ValuesDesc: []int{3, 2}, LeaderVal: 3}}}
	fillPlayerRankingsAndBenchmarks(2026, p, false, d)
	for _, rank := range p.Rankings {
		if rank.Title == "Активность на рольках" && rank.Rank == 1 && rank.TotalPeers == 2 {
			return
		}
	}
	t.Fatalf("missing character-only rank %+v", p.Rankings)
}

func TestLastWordContext(t *testing.T) {
	q := (lastWordRow{Author: "Witness", Attacker: "O&#39;Neill", AttackerRole: "Detective", AssignedRole: "Clown", DamageBreakdown: DamageBreakdown{Brute: 12, Fire: 73}}).quote()
	if q.DamageType != "Ожоги" || q.DamageValue != 73 || q.Attacker != "O'Neill" || q.AttackerRole != "Detective" || q.Role != "Clown" {
		t.Fatalf("quote: %+v", q)
	}
	if q := (lastWordRow{Attacker: "unknown", AssignedRole: "MODE"}).quote(); q.DamageType != "" || q.Attacker != "" || q.Role != "" {
		t.Fatalf("missing context: %+v", q)
	}
}

func TestPlayerDeathHotspotsAndErroRelabeling(t *testing.T) {
	// Empty slice stays non-nil and marshals as []
	emptyZones := buildPlayerDeathHotspots("box", nil, 0, nil)
	if emptyZones == nil || len(emptyZones) != 0 {
		t.Fatalf("expected non-nil empty hotspots, got %#v", emptyZones)
	}
	rawEmpty, err := json.Marshal(PlayerDeathMapLayer{MapKey: "box", Hotspots: emptyZones})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(rawEmpty), `"hotspots":[]`) {
		t.Fatalf("expected empty hotspots JSON array, got %s", rawEmpty)
	}

	// Adjacent tiles cluster within R=6 and separate across R>=16
	pts := []HeatPoint{
		{X: 121, Y: 74, Count: 5, TopRole: "Chief Engineer", LastKiller: "Bad Guy", RoundID: 68001, LastPhrase: "oops"},
		{X: 123, Y: 75, Count: 2, TopRole: "Chief Engineer"},
		{X: 154, Y: 146, Count: 3, TopRole: "Research Director"},
		{X: 155, Y: 146, Count: 1, TopRole: "Scientist"},
	}
	zones := buildPlayerDeathHotspots("box", pts, 11, nil)
	if len(zones) != 2 {
		t.Fatalf("expected 2 separated hotspots, got %d: %+v", len(zones), zones)
	}
	z0, z1 := zones[0], zones[1]
	if z0.Rank != 1 || z0.X != 121 || z0.Y != 74 || z0.ZoneCount != 7 || z0.PeakCount != 5 || z0.TopRole != "Chief Engineer" {
		t.Fatalf("unexpected hotspot[0]: %+v", z0)
	}
	if z0.SharePct != roundPct(7, 11) {
		t.Fatalf("unexpected hotspot[0] share_pct: got %v, want %v", z0.SharePct, roundPct(7, 11))
	}
	if z0.AreaName == "" || z0.SamplePhrase != "" || z0.SampleRound != 0 {
		t.Fatalf("unexpected hotspot[0] label/noise fields: %+v", z0)
	}
	if z1.Rank != 2 || z1.X != 154 || z1.Y != 146 || z1.ZoneCount != 4 || z1.PeakCount != 3 || z1.TopRole != "Research Director" {
		t.Fatalf("unexpected hotspot[1]: %+v", z1)
	}
	if z1.AreaName == "" || z1.SamplePhrase != "" || z1.SampleRound != 0 {
		t.Fatalf("unexpected hotspot[1] label/noise fields: %+v", z1)
	}
	dx, dy := z0.X-z1.X, z0.Y-z1.Y
	if dx*dx+dy*dy < 16*16 {
		t.Fatalf("expected >= 16 tile separation, got dx=%d dy=%d", dx, dy)
	}

	// fillPlayerErroStats upgrades labels on both Box and non-Box maps and safely no-ops otherwise
	gammaZones := buildPlayerDeathHotspots("gamma", []HeatPoint{{X: 110, Y: 120, Count: 4, TopRole: "Medical Doctor"}}, 4, nil)
	resp := &PlayerWrappedResponse{
		Year: 2026,
		Ckey: "tester",
		Deaths: PlayerDeathDossier{
			DeathMaps: []PlayerDeathMapLayer{
				{MapKey: "box", Title: "Box Station", TotalDeaths: 11, Points: pts, Hotspots: zones},
				{MapKey: "gamma", Title: "Gamma Station", TotalDeaths: 4, Points: []HeatPoint{{X: 110, Y: 120, Count: 4}}, Hotspots: gammaZones},
			},
		},
	}
	fillPlayerErroStats(nil, resp)
	fillPlayerErroStats(&ErroYearBundle{}, &PlayerWrappedResponse{})

	eb := &ErroYearBundle{
		MapRoomCoords: map[string][]ErroCoordLabel{
			"Box Station":   {{Room: "Bridge", X: 121, Y: 74}},
			"Gamma Station": {{Room: "Medbay", X: 110, Y: 120}},
		},
	}
	fillPlayerErroStats(eb, resp)
	if resp.Deaths.DeathMaps[0].Hotspots[0].AreaName != TranslateAreaName("Bridge") {
		t.Fatalf("expected Box hotspot relabeled to %q, got %q", TranslateAreaName("Bridge"), resp.Deaths.DeathMaps[0].Hotspots[0].AreaName)
	}
	if resp.Deaths.DeathMaps[1].Hotspots[0].AreaName != TranslateAreaName("Medbay") {
		t.Fatalf("expected Gamma hotspot relabeled to %q, got %q", TranslateAreaName("Medbay"), resp.Deaths.DeathMaps[1].Hotspots[0].AreaName)
	}

	// Dossier archive round-trips Hotspots cleanly
	saved, err := packPair(preparedPair{
		&PlayerCharactersResponse{ResolvedCkey: "tester"},
		resp,
	})
	if err != nil {
		t.Fatal(err)
	}
	idx := dossierIndex{Year: 2026, Items: map[string][]byte{"tester": saved}}
	_, got := idx.lookup(2026, "tester", nil)
	if got == nil || len(got.Deaths.DeathMaps) != 2 || len(got.Deaths.DeathMaps[0].Hotspots) != 2 {
		t.Fatalf("prepared dossier did not preserve personal hotspots: %+v", got)
	}
	if got.Deaths.DeathMaps[0].Hotspots[0].AreaName != TranslateAreaName("Bridge") {
		t.Fatalf("prepared dossier hotspot label mismatch: %+v", got.Deaths.DeathMaps[0].Hotspots[0])
	}
}
