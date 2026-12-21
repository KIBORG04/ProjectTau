package wrapped

import (
	"fmt"
	"slices"
	"testing"
)

func TestBuildRankedPodiumAndTies(t *testing.T) {
	t.Run("int unique top 3", func(t *testing.T) {
		d := buildRankedIntDist([]peerIntEntry{
			{name: "c", val: 10},
			{name: "a", val: 30},
			{name: "b", val: 20},
			{name: "d", val: 5},
		}, 1, 1, 1)
		if d == nil || d.FirstTied != 0 || len(d.Podium) != 3 {
			t.Fatalf("unexpected podium: %+v", d)
		}
		wantRanks := []int{1, 2, 3}
		wantNames := []string{"a", "b", "c"}
		for i := range 3 {
			if d.Podium[i].Rank != wantRanks[i] || d.Podium[i].Name != wantNames[i] {
				t.Fatalf("entry %d mismatch: %+v", i, d.Podium[i])
			}
		}
	})

	t.Run("int tie at 1st skips rank 2", func(t *testing.T) {
		d := buildRankedIntDist([]peerIntEntry{
			{name: "b", val: 20},
			{name: "a", val: 20, isChar: true},
			{name: "c", val: 10},
			{name: "d", val: 5},
		}, 1, 1, 1)
		if d == nil || d.FirstTied != 2 || len(d.Podium) != 3 {
			t.Fatalf("unexpected tied podium: %+v", d)
		}
		if d.Podium[0].Rank != 1 || !d.Podium[0].IsChar || d.Podium[1].Rank != 1 || d.Podium[1].IsChar || d.Podium[2].Rank != 3 {
			t.Fatalf("unexpected ranks/flags: %+v", d.Podium)
		}
	})

	t.Run("int mass tie caps podium at 10 while keeping exact FirstTied", func(t *testing.T) {
		entries := make([]peerIntEntry, 0, 12)
		for i := range 12 {
			entries = append(entries, peerIntEntry{name: fmt.Sprintf("p%02d", i), val: 50})
		}
		d := buildRankedIntDist(entries, 1, 1, 1)
		if d == nil || d.FirstTied != 12 || len(d.Podium) != maxPodiumEntries {
			t.Fatalf("expected FirstTied=12 and len(Podium)=%d, got %+v", maxPodiumEntries, d)
		}
	})

	t.Run("float secondary tie value", func(t *testing.T) {
		d := buildRankedFloatDist([]peerFloatEntry{
			{name: "b", val: 80.0, tieVal: 10},
			{name: "a", val: 80.0, tieVal: 10, isChar: true},
			{name: "top", val: 80.0, tieVal: 20},
			{name: "low", val: 50.0, tieVal: 30},
		}, 1)
		if d == nil || d.FirstTied != 0 || len(d.Podium) != 3 {
			t.Fatalf("unexpected float podium: %+v", d)
		}
		if d.Podium[0].Name != "top" || d.Podium[0].Rank != 1 || d.Podium[0].TieVal != 20 {
			t.Fatalf("unexpected #1 float entry: %+v", d.Podium[0])
		}
		if d.Podium[1].Rank != 2 || !d.Podium[1].IsChar || d.Podium[2].Rank != 2 || d.Podium[2].IsChar {
			t.Fatalf("unexpected tied #2 float entries: %+v", d.Podium)
		}
	})

	t.Run("erro map builder populates podium", func(t *testing.T) {
		d := buildRankedDistFromMap(map[string]int{"x": 10, "y": 10, "z": 5, "w": 1}, 2)
		if d == nil || d.FirstTied != 2 || len(d.Podium) != 3 || d.Podium[2].Rank != 3 {
			t.Fatalf("unexpected erro map podium: %+v", d)
		}
	})
}

func TestBuildCkeyAndDeptMainChars(t *testing.T) {
	rounds := func(n int) map[int32]struct{} {
		m := make(map[int32]struct{}, n)
		for i := range n {
			m[int32(i)] = struct{}{}
		}
		return m
	}
	owners := map[string]string{
		"a1": "alpha", "a2": "alpha", "a3": "alpha",
		"b1": "beta", "b2": "beta",
		"c1": "gamma",
		"u1": "",
	}
	names := map[string]string{
		"a1": "Alice", "a2": "Aaron", "a3": "Alt",
		"b1": "Bob", "b2": "Boris",
		"c1": "Carol",
		"u1": "Unlinked",
	}
	crewRounds := map[string]map[int32]struct{}{
		"a1": rounds(5), "a2": rounds(5), "a3": rounds(2),
		"u1": rounds(100),
	}
	jobCounts := map[string]map[string]int{
		"b1": {"Observer": 4},
		"b2": {"Observer": 7},
		"c1": {"Captain": 0},
	}
	main := buildCkeyMainChars(owners, names, crewRounds, jobCounts)
	if main["alpha"] != "Aaron" {
		t.Fatalf("expected alphabetical tie-break Aaron for alpha, got %q", main["alpha"])
	}
	if main["beta"] != "Boris" {
		t.Fatalf("expected jobCounts fallback Boris for beta, got %q", main["beta"])
	}
	if _, ok := main["gamma"]; ok {
		t.Fatalf("expected zero-activity gamma to be omitted, got %+v", main)
	}
	if _, ok := main[""]; ok {
		t.Fatalf("expected unlinked character to be ignored, got %+v", main)
	}

	deptCounts := map[string]map[string]int{
		"a1": {"Медбей": 3, "СБ": 10},
		"a2": {"Медбей": 6, "СБ": 10},
		"u1": {"Медбей": 50},
	}
	byDept := buildDeptMainChars(owners, names, deptCounts)
	if byDept["Медбей"]["alpha"] != "Aaron" {
		t.Fatalf("expected Aaron for alpha in Медбей, got %q", byDept["Медбей"]["alpha"])
	}
	if byDept["СБ"]["alpha"] != "Aaron" {
		t.Fatalf("expected tie-break Aaron for alpha in СБ, got %q", byDept["СБ"]["alpha"])
	}
}

func TestBuildNominationLeaders(t *testing.T) {
	if got := buildNominationLeaders(2026, nil, nil); len(got) != 0 {
		t.Fatalf("expected empty nominations for nil dists, got %+v", got)
	}

	curYear := DefaultYear()
	mkInt := func(name string, val int, isChar bool) *RankedDist {
		return buildRankedIntDist([]peerIntEntry{
			{name: name, val: val, isChar: isChar},
			{name: "runner", val: max(1, val-1)},
		}, 1, 1, 1)
	}
	mkFloat := func(name string, val float64, tie int) *RankedFloatDist {
		return buildRankedFloatDist([]peerFloatEntry{
			{name: name, val: val, tieVal: tie},
			{name: "runner", val: val - 5, tieVal: tie},
		}, 1)
	}

	dists := &YearDistributions{
		PlayerCrew: &CrewDistSet{
			CrewShifts:         mkInt("alpha", 50, false),
			ActiveDays:         mkInt("alpha", 40, false),
			UniqueJobs:         mkInt("alpha", 12, false),
			StayedUntilEndRate: mkFloat("stayer", 95.0, 20),
			CryoCount:          mkInt("sleeper", 15, false),
			SurvivalRate:       mkFloat("survivor", 92.5, 30),
			Kills:              mkInt("killer", 18, false),
			Deaths:             mkInt("victim", 25, false),
			TargetedCount:      mkInt("target", 9, false),
			CommsTotal:         mkInt("radio", 33, false),
			FaxesSent:          mkInt("faxer", 11, false),
			DeptShifts: map[string]*RankedDist{
				"Медбей": mkInt("doc", 20, false),
				"СБ":     mkInt("sec", 25, false),
				"Прочее": mkInt("misc", 30, false),
				"Карго":  mkInt("raredept", 3, false), // < 4: filtered by qualifiesForRoleRank
			},
		},
		ArenaKills:       mkInt("gladiator", 42, false),
		BestCash:         mkFloat("richchar", 9000, 0),
		MostDamagedCount: mkInt("sponge", 800, true),
		AwardsTotal:      mkInt("hero", 14, false),
		AntagRounds:      mkInt("agent", 30, false),
		AntagWinrate:     mkFloat("winner", 75.0, 12),
		TCSpent:          mkInt("shopper", 200, false),
		ObjectivesDone:   mkInt("doer", 45, false),
		LingVictims:      mkInt("ling", 16, false),
		YearMMRDelta:     mkInt("climber", 180, false),
		MMRGlobal:        mkInt("topmmr", 1500, false),
		AntagRoleCounts: map[string]*RankedDist{
			"Traitor":     mkInt("tr1", 20, false),
			"TraitorChan": mkInt("tr2", 12, false),
			"RareRole":    mkInt("rr", 3, false), // < 4: filtered
		},
	}
	// Single-peer distribution must be excluded.
	dists.BestCash.ValuesDesc = []float64{9000}

	chars := &nominationCharLookup{
		mainByCkey: map[string]string{
			"alpha": "Alpha Main",
			"sec":   "Sec Main",
		},
		deptByCkey: map[string]map[string]string{
			"СБ": {"sec": "Officer Sec"},
		},
	}

	boards := buildNominationLeaders(curYear, dists, chars)
	var groups []string
	byTitle := make(map[string]NominationLeaderboard, len(boards))
	for _, b := range boards {
		if !slices.Contains(groups, b.Group) {
			groups = append(groups, b.Group)
		}
		byTitle[b.Title] = b
	}
	wantGroups := []string{
		"Экипаж и дисциплина",
		"Бой, выживание и связь",
		"Лидеры отделов",
		"Синдикат и рейтинг",
		"Лидеры ролей антагонистов",
	}
	if !slices.Equal(groups, wantGroups) {
		t.Fatalf("unexpected groups order: got %v, want %v", groups, wantGroups)
	}

	if _, exists := byTitle["Богатейший чек смены"]; exists {
		t.Fatalf("expected single-peer BestCash to be excluded")
	}
	if _, exists := byTitle["Прочее"]; exists {
		t.Fatalf("expected Прочее department to be excluded")
	}
	if _, exists := byTitle["Карго"]; exists {
		t.Fatalf("expected rare department Карго (<4) to be excluded")
	}
	if _, exists := byTitle["RareRole"]; exists {
		t.Fatalf("expected rare antag role (<4) to be excluded")
	}
	if b, ok := byTitle["Губка для урона"]; !ok || b.Leaders[0].Character != "sponge" || b.Leaders[0].Ckey != "" {
		t.Fatalf("expected Character field for IsChar leader, got %+v", b)
	}
	if b, ok := byTitle["Работяга года (смены)"]; !ok || b.Leaders[0].Ckey != "alpha" || b.Leaders[0].Character != "Alpha Main" {
		t.Fatalf("expected Ckey and main Character for ckey leader, got %+v", b)
	}
	if b, ok := byTitle["СБ"]; !ok || b.Leaders[0].Ckey != "sec" || b.Leaders[0].Character != "Officer Sec" {
		t.Fatalf("expected dept-specific Character for department leader, got %+v", b)
	}
	if b, ok := byTitle["Медбей"]; !ok || b.Leaders[0].Ckey != "doc" || b.Leaders[0].Character != "" {
		t.Fatalf("expected empty Character for ckey without confirmed chars, got %+v", b)
	}
	if b, ok := byTitle["Индекс выживаемости"]; !ok || b.Leaders[0].Detail != "30 смен" {
		t.Fatalf("expected shift detail on survival rate, got %+v", b)
	}
	if b, ok := byTitle["Винрейт антагониста"]; !ok || b.Leaders[0].Detail != "12 игр" {
		t.Fatalf("expected game detail on antag winrate, got %+v", b)
	}
	if _, exists := byTitle["Агент Синдиката (Traitor)"]; !exists {
		t.Fatalf("expected collision disambiguation for Traitor role, got titles: %v", byTitle)
	}
	if _, exists := byTitle["Агент Синдиката (TraitorChan)"]; !exists {
		t.Fatalf("expected collision disambiguation for TraitorChan role, got titles: %v", byTitle)
	}
	if _, exists := byTitle["Глобальный рейтинг MMR"]; !exists {
		t.Fatalf("expected MMRGlobal for current year")
	}

	pastBoards := buildNominationLeaders(curYear-1, dists, chars)
	for _, b := range pastBoards {
		if b.Title == "Глобальный рейтинг MMR" {
			t.Fatalf("MMRGlobal must be hidden for past year %d", curYear-1)
		}
	}
}

func TestDamageCreditsByIdentity(t *testing.T) {
	d := &YearDistributions{}
	resolve := func(key, display string) (string, string) { return "char:" + key, display }
	for _, rows := range [][]damageCreditRow{nil, {{"none", "Nobody", 0}}} {
		setDamageCredits(d, rows, nil, resolve)
		if d.MostDamagedCount != nil || d.CharMostDamagedCount != nil {
			t.Fatal("empty damage credits produced a rank")
		}
	}
	setDamageCredits(d, []damageCreditRow{
		{"alpha", "Alice Green", 2}, {"alpha", "Bea White", 3}, {"beta", "Chris Black", 4},
		{"gamma", "Dean Snow", 2}, {"delta", "Erin Grey", 2}, {"", "Shared Name", 9},
	}, map[string]bool{"shared name": true}, resolve)
	if d.DamageCredits["ckey:alpha"] != 5 || d.CharDamageCredits["alice green"] != 2 || d.CharMostDamagedCount.LeaderVal != 4 {
		t.Fatal("character and player credits must aggregate separately")
	}
	for _, b := range buildNominationLeaders(2026, d, &nominationCharLookup{}) {
		if b.Title != "Губка для урона" {
			continue
		}
		if len(b.Leaders) != 4 || b.Leaders[0].Value != "5 раз" || b.Leaders[3].Rank != 3 || b.Leaders[3].Value != "2 раза" {
			t.Fatalf("credit podium: %+v", b.Leaders)
		}
		return
	}
	t.Fatal("missing credit podium")
}
