package wrapped

import (
	"math"
	"strings"
	"testing"
	"time"

	"ssstatistics/internal/errodb"
)

func TestEvaluateOutOfDistribution(t *testing.T) {
	// Distribution of 4 players: [100, 50, 20, 10]
	d := &RankedDist{ValuesDesc: []int{100, 50, 20, 10}}

	// Value 80 is between #1 and #2 and NOT in ValuesDesc.
	rank, total, _, beat := d.EvalInt(80)
	if rank != 2 || total != 5 {
		t.Fatalf("expected rank=2 total=5 for OOD value 80, got rank=%d total=%d", rank, total)
	}
	// Strictly lower values: 50, 20, 10 => 3 out of (5-1)=4 others => 75%.
	if beat != 75 {
		t.Fatalf("expected beat=75 for OOD value 80, got %d", beat)
	}

	// Value 150 is strictly above #1 and NOT in ValuesDesc.
	rank, total, _, beat = d.EvalInt(150)
	if rank != 1 || total != 5 || beat != 100 {
		t.Fatalf("expected rank=1 total=5 beat=100 for OOD value 150, got rank=%d total=%d beat=%d", rank, total, beat)
	}

	// In-distribution #1 sole leader beats 3/3 = 100%.
	rank, total, _, beat = d.EvalInt(100)
	if rank != 1 || total != 4 || beat != 100 {
		t.Fatalf("expected rank=1 total=4 beat=100 for sole leader 100, got rank=%d total=%d beat=%d", rank, total, beat)
	}
}

func TestRankedFloatDistQuantizationConsistency(t *testing.T) {
	entries := []peerFloatEntry{
		{name: "alpha", val: 50.00001, tieVal: 10},
		{name: "beta", val: 50.00004, tieVal: 20},
		{name: "gamma", val: 25.0, tieVal: 10},
	}
	d := buildRankedFloatDist(entries, 1)
	if d == nil {
		t.Fatal("expected non-nil RankedFloatDist")
	}
	if d.LeaderName != "beta" || d.FirstTied != 0 || d.Podium[0].FVal != 50 || d.Podium[1].FVal != 50 || d.Podium[1].Rank != 2 {
		t.Fatalf("expected quantized FVal=50 for alpha and beta with beta sole #1 by tieVal, got leader=%q firstTied=%d podium=%+v", d.LeaderName, d.FirstTied, d.Podium)
	}
	if !d.IsSoleLeaderFloat(50.00004, 20) {
		t.Fatalf("expected beta to be sole leader with tieVal=20")
	}
	if d.IsSoleLeaderFloat(50.00001, 10) {
		t.Fatalf("expected alpha not to be sole leader")
	}
	rnk, total, _, _ := d.EvalFloatWithTie(50.00003, 20)
	if rnk != 1 || total != 3 {
		t.Fatalf("expected quantized lookup rank=1 total=3, got rank=%d total=%d", rnk, total)
	}
}

func TestBuildRankedSignedIntDist(t *testing.T) {
	if got := buildRankedSignedIntDist([]peerIntEntry{{name: "a", val: 0}, {name: "b", val: -30}}); got != nil {
		t.Fatalf("expected nil when max <= 0, got %+v", got)
	}
	d := buildRankedSignedIntDist([]peerIntEntry{
		{name: "a", val: 50},
		{name: "b", val: 25},
		{name: "c", val: 0},
		{name: "d", val: -30},
	})
	if d == nil {
		t.Fatal("expected non-nil signed dist")
	}
	if len(d.ValuesDesc) != 4 {
		t.Fatalf("expected all 4 players (including <= 0) retained in ValuesDesc, got %v", d.ValuesDesc)
	}
	wantMean := math.Round((float64(50+25+0-30)/4.0)*10) / 10
	if d.Mean != wantMean {
		t.Fatalf("expected mean=%v, got %v", wantMean, d.Mean)
	}
	if len(d.Podium) != 2 || d.Podium[0].Name != "a" || d.Podium[1].Name != "b" {
		t.Fatalf("expected podium to contain only positive entries, got %+v", d.Podium)
	}
	if rank, total, _, beat := d.EvalInt(50); rank != 1 || total != 4 || beat != 100 {
		t.Fatalf("expected rank=1 total=4 beat=100 for +50, got rank=%d total=%d beat=%d", rank, total, beat)
	}
}

func TestBuildMapSafetyProfileExactRadiusAndValidRounds(t *testing.T) {
	mask := &StationMask{MinX: 1, MaxX: 120, MinY: 1, MaxY: 120}
	for x := 10; x <= 100; x++ {
		for y := 10; y <= 100; y++ {
			mask.MainHull[x][y] = true
			mask.InteriorDensity[x][y] = 81
			mask.HullCount++
		}
	}

	// Place a cluster of 3 deaths at distance 6 from (60, 60) -> inside square R=5? No, at (65, 65):
	// dx=5, dy=5 => inside boxSum R=5, but dist^2 = 50 > 25 => outside exact circle R=5!
	deaths := []RoundTileEvent{
		{RoundID: 1, X: 65, Y: 65},
		{RoundID: 2, X: 65, Y: 65},
		{RoundID: 3, X: 65, Y: 65},
		// Hotspot at (20, 20) with 2 incidents at dist=6 (outside R=5) and 2 at (20, 20) (inside R=5)
		{RoundID: 1, X: 20, Y: 20},
		{RoundID: 2, X: 20, Y: 20},
		{RoundID: 3, X: 26, Y: 20},
		{RoundID: 4, X: 26, Y: 20},
	}
	hotspot := &HotspotZone{X: 20, Y: 20}
	validRounds := map[int32]struct{}{1: {}, 2: {}, 3: {}, 4: {}, 5: {}, 6: {}, 7: {}, 8: {}, 9: {}, 10: {}}
	erroRooms := []ErroRoomAgg{
		{
			RawName:          "Garden",
			MapName:          "Box Station",
			TotalDeaths:      9,
			DeathRounds:      3,
			RoundIDs:         []int32{1, 2, 999}, // 999 is not in validRounds
			RoundDeathCounts: map[int32]int{1: 2, 2: 1, 999: 6},
			CentroidX:        80,
			CentroidY:        80,
		},
	}

	prof := BuildMapSafetyProfile("gamma", mask, 10, 0, deaths, nil, nil, hotspot, erroRooms, nil, validRounds)
	// At R=5, hotspot (20,20) sees only rounds 1 & 2 (20.0%), NOT rounds 3 & 4 at dist=6.
	if prof.DeadliestHotspotPct != 20.0 {
		t.Fatalf("expected DeadliestHotspotPct=20.0 at R=5, got %.1f", prof.DeadliestHotspotPct)
	}
	for i := 1; i < len(prof.SafeZones); i++ {
		if prof.SafeZones[i].IncidentRounds < prof.SafeZones[i-1].IncidentRounds {
			t.Fatalf("expected monotonic IncidentRounds in SafeZones: %+v", prof.SafeZones)
		}
		if prof.SafeZones[i].SurvivalPct > prof.SafeZones[i-1].SurvivalPct {
			t.Fatalf("expected non-increasing SurvivalPct in SafeZones: %+v", prof.SafeZones)
		}
	}
	if len(prof.SafestRooms) != 1 || prof.SafestRooms[0].TotalDeaths != 3 || prof.SafestRooms[0].DeathRounds != 2 {
		t.Fatalf("expected Garden TotalDeaths=3 DeathRounds=2 filtered by validRounds, got %+v", prof.SafestRooms)
	}
}

func TestBuildErroYearBundleMetrics(t *testing.T) {
	t0 := time.Date(2026, 5, 1, 12, 0, 0, 0, time.UTC)
	raw := &errodb.YearRawData{
		Year:   2026,
		Source: "csv",
		Rounds: []errodb.RoundRow{
			{ID: 1, ServerPort: 2506, MapName: "Box Station", HasInit: true, InitAt: t0, HasStart: true, StartAt: t0.Add(2 * time.Minute), HasEnd: true, EndAt: t0.Add(62 * time.Minute), EndState: "proper completion"},
			{ID: 2, ServerPort: 2506, MapName: "Box Station", HasInit: true, InitAt: t0.Add(2 * time.Hour), HasStart: false, EndState: ""},
			{ID: 3, ServerPort: 2506, MapName: "Box Station", HasInit: true, InitAt: t0.Add(3 * time.Hour), HasStart: true, StartAt: t0.Add(3*time.Hour + time.Minute), HasEnd: true, EndAt: t0.Add(4 * time.Hour), EndState: "proper completion"},
		},
		Feedback: []errodb.FeedbackRow{
			// Duplicate round 1 row: later timestamp (20) must win over earlier (99).
			{RoundID: 1, Time: t0.Add(50 * time.Minute), VarName: "round_end_clients", VarValue: 99},
			{RoundID: 1, Time: t0.Add(60 * time.Minute), VarName: "round_end_clients", VarValue: 20},
			{RoundID: 1, Time: t0.Add(60 * time.Minute), VarName: "round_end_ghosts", VarValue: 5},
			// Round 3 has clients=20 and NO ghost row (treated as 0 ghosts in paired average).
			{RoundID: 3, Time: t0.Add(4 * time.Hour), VarName: "round_end_clients", VarValue: 20},
		},
		Deaths: []errodb.DeathRow{
			// Regular station death inside round 1 (normalized Dorms).
			{Tod: t0.Add(30 * time.Minute), Pod: "First Dorm Room", Coord: "100,100,2", Name: "Alice Smith"},
			{Tod: t0.Add(40 * time.Minute), Pod: "Third Dorm Room", Coord: "101,100,2", Name: "Alice Smith"},
			// Unmatched death far outside any round must NOT pollute Box Station MapRooms.
			{Tod: t0.Add(72 * time.Hour), Pod: "Bar", Coord: "120,120,2", Name: "Bob Jones"},
			// Arena deaths: alpha 10/0 vs beta 10/1 -> both KD=10.0, alpha must precede beta.
			{Tod: t0.Add(65 * time.Minute), Pod: "Deathmatch Arena", Name: "corgi (123)", Laname: "alpha"},
			{Tod: t0.Add(65 * time.Minute), Pod: "Deathmatch Arena", Name: "v1", Laname: "alpha"},
			{Tod: t0.Add(65 * time.Minute), Pod: "Deathmatch Arena", Name: "v2", Laname: "alpha"},
			{Tod: t0.Add(65 * time.Minute), Pod: "Deathmatch Arena", Name: "v3", Laname: "alpha"},
			{Tod: t0.Add(65 * time.Minute), Pod: "Deathmatch Arena", Name: "v4", Laname: "alpha"},
			{Tod: t0.Add(65 * time.Minute), Pod: "Deathmatch Arena", Name: "v5", Laname: "alpha"},
			{Tod: t0.Add(65 * time.Minute), Pod: "Deathmatch Arena", Name: "v6", Laname: "alpha"},
			{Tod: t0.Add(65 * time.Minute), Pod: "Deathmatch Arena", Name: "v7", Laname: "alpha"},
			{Tod: t0.Add(65 * time.Minute), Pod: "Deathmatch Arena", Name: "v8", Laname: "alpha"},
			{Tod: t0.Add(65 * time.Minute), Pod: "Deathmatch Arena", Name: "v9", Laname: "alpha"},
			{Tod: t0.Add(65 * time.Minute), Pod: "Deathmatch Arena", Name: "v10", Laname: "alpha"},
			{Tod: t0.Add(65 * time.Minute), Pod: "Deathmatch Arena", Name: "w1", Laname: "beta"},
			{Tod: t0.Add(65 * time.Minute), Pod: "Deathmatch Arena", Name: "w2", Laname: "beta"},
			{Tod: t0.Add(65 * time.Minute), Pod: "Deathmatch Arena", Name: "w3", Laname: "beta"},
			{Tod: t0.Add(65 * time.Minute), Pod: "Deathmatch Arena", Name: "w4", Laname: "beta"},
			{Tod: t0.Add(65 * time.Minute), Pod: "Deathmatch Arena", Name: "w5", Laname: "beta"},
			{Tod: t0.Add(65 * time.Minute), Pod: "Deathmatch Arena", Name: "w6", Laname: "beta"},
			{Tod: t0.Add(65 * time.Minute), Pod: "Deathmatch Arena", Name: "w7", Laname: "beta"},
			{Tod: t0.Add(65 * time.Minute), Pod: "Deathmatch Arena", Name: "w8", Laname: "beta"},
			{Tod: t0.Add(65 * time.Minute), Pod: "Deathmatch Arena", Name: "w9", Laname: "beta"},
			{Tod: t0.Add(65 * time.Minute), Pod: "Deathmatch Arena", Name: "w10", Laname: "beta"},
			{Tod: t0.Add(65 * time.Minute), Pod: "Deathmatch Arena", Name: "beta", Laname: "gamma"},
		},
	}

	b := buildErroYearBundle(raw)
	if b.Telemetry.Reliability.TotalStarted != 2 {
		t.Fatalf("expected TotalStarted=2 (skipping never-started empty-state row), got %d", b.Telemetry.Reliability.TotalStarted)
	}
	if b.Telemetry.Reliability.AvgEndClients != 20.0 || b.Telemetry.Reliability.AvgEndGhosts != 2.5 || b.Telemetry.Reliability.GhostSharePct != 12.5 {
		t.Fatalf("unexpected paired end stats: %+v", b.Telemetry.Reliability)
	}
	for _, rm := range b.MapRooms["Box Station"] {
		if rm.RawName == "Bar" {
			t.Fatalf("unmatched death polluted Box Station MapRooms: %+v", b.MapRooms["Box Station"])
		}
	}
	aliceRooms := b.CharDeathRooms["alice smith"]
	if len(aliceRooms) != 1 || aliceRooms["Dormitories"] != 2 {
		t.Fatalf("expected normalized Dormitories count=2 for alice smith, got %+v", aliceRooms)
	}
	if b.ArenaPlayers["alpha"].Kills != 10 {
		t.Fatalf("expected arena mob victim skipped so alpha kills=10, got %d", b.ArenaPlayers["alpha"].Kills)
	}
	if len(b.Telemetry.Arena.TopKD) < 2 || b.Telemetry.Arena.TopKD[0].Ckey != "alpha" || b.Telemetry.Arena.TopKD[1].Ckey != "beta" {
		t.Fatalf("expected alpha (10/0) ahead of beta (10/1) in TopKD, got %+v", b.Telemetry.Arena.TopKD)
	}
}

func TestAntagMMRDeltaAndArchetypeScoredRounds(t *testing.T) {
	p := &PlayerWrappedResponse{HasAntagData: true}
	months := map[int]int{}
	applyAntagRounds(p, []antagRound{
		// Earlier RoleID wins in (round 1, faction 10); later RoleID should be ignored for MMR.
		{RoleID: 2, RoundID: 1, FactionID: 10, Month: 1, FactionName: "Syndicate", RoleName: "Nuclear Operative", Win: 0, IsScored: 1, MMRWin: 0, IsMMRScored: 1},
		{RoleID: 1, RoundID: 1, FactionID: 10, Month: 1, FactionName: "Syndicate", RoleName: "Nuclear Operative Leader", Win: 1, IsScored: 1, MMRWin: 1, IsMMRScored: 1},
		// Malf Drones is excluded from MMR even if IsScored=1.
		{RoleID: 3, RoundID: 2, FactionID: 20, Month: 1, FactionName: "Malf Drones", RoleName: "Malf Drone", Win: 1, IsScored: 1, MMRWin: -1, IsMMRScored: 0},
	}, months)

	if p.Antag.YearMMRDelta != 25 {
		t.Fatalf("expected YearMMRDelta=+25 (earliest RoleID wins, Malf Drones excluded), got %d", p.Antag.YearMMRDelta)
	}

	// Unscored rounds must NOT satisfy ScoredRounds >= 15 for Elite Syndicate Operative.
	lowScored := &PlayerWrappedResponse{
		HasAntagData: true,
		Antag:        PlayerAntagDossier{AntagRounds: 20, ScoredRounds: 10, Winrate: 70},
	}
	if arch := computeArchetype(lowScored); arch.Title == "Элитный Оперативник Синдиката" {
		t.Fatalf("did not expect Elite Syndicate Operative when ScoredRounds=10 < 15, got %+v", arch)
	}
	highScored := &PlayerWrappedResponse{
		HasAntagData: true,
		Antag:        PlayerAntagDossier{AntagRounds: 20, ScoredRounds: 15, Winrate: 60},
	}
	arch := computeArchetype(highScored)
	if arch.Title != "Элитный Оперативник Синдиката" || !strings.Contains(arch.Subtitle, "рейтинговых раундов") {
		t.Fatalf("expected Elite Syndicate Operative with 'рейтинговых раундов' subtitle, got %+v", arch)
	}
}

func TestHelpersFixes(t *testing.T) {
	if got := richestMinDate(2023, "2023-01-01"); got != "2023-07-01" {
		t.Fatalf("expected 2023 richestMinDate=2023-07-01, got %q", got)
	}
	if got := richestMinDate(2024, "2024-01-01"); got != "2024-01-01" {
		t.Fatalf("expected 2024 richestMinDate=2024-01-01, got %q", got)
	}
	posSet := make(map[string]bool)
	for _, pos := range CrewPositions() {
		posSet[pos] = true
	}
	for _, want := range []string{"Waiter", "Prisoner", "Tourist"} {
		if !posSet[want] {
			t.Fatalf("expected %q in CrewPositions()", want)
		}
	}
	if got := TranslateStealTarget("Steal Ian&#39;s meat."); got != "Кусок мяса корги Яна" {
		t.Fatalf("expected translated Ian's meat, got %q", got)
	}
}
