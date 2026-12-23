package wrapped_test

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"gopkg.in/yaml.v3"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
	"ssstatistics/internal/controller"
	"ssstatistics/internal/domain"
	r "ssstatistics/internal/repository"
	"ssstatistics/internal/service/stats"
	"ssstatistics/internal/service/stats/wrapped"
)

type testConfig struct {
	DatabaseConfig struct {
		User     string `yaml:"user"`
		Password string `yaml:"password"`
		Host     string `yaml:"host"`
		Port     string `yaml:"port"`
		Dbname   string `yaml:"dbname"`
	} `yaml:"db"`
}

func setupReadOnlyDB(t *testing.T) bool {
	t.Helper()
	var dsn string
	if host, exists := os.LookupEnv("POSTGRES_HOST"); exists && host != "" {
		getEnv := func(k, def string) string {
			if v, ok := os.LookupEnv(k); ok && v != "" {
				return v
			}
			return def
		}
		dsn = fmt.Sprintf(
			"host=%s user=%s password=%s dbname=%s port=%s sslmode=disable connect_timeout=10",
			host,
			getEnv("POSTGRES_USER", "postgres"),
			getEnv("POSTGRES_PASSWORD", "postgres"),
			getEnv("POSTGRES_DB", "ssstatistics"),
			getEnv("POSTGRES_PORT", "5432"),
		)
	} else {
		cfgPath := filepath.Join("..", "..", "..", "..", "config", "config.yaml")
		raw, err := os.ReadFile(cfgPath)
		if err != nil {
			t.Skipf("config.yaml not found (%v), skipping live DB integration tests", err)
			return false
		}

		var cfg testConfig
		if err := yaml.Unmarshal(raw, &cfg); err != nil {
			t.Fatalf("failed to parse config.yaml: %v", err)
		}

		dsn = fmt.Sprintf(
			"host=%s user=%s password=%s dbname=%s port=%s sslmode=disable connect_timeout=10",
			cfg.DatabaseConfig.Host,
			cfg.DatabaseConfig.User,
			cfg.DatabaseConfig.Password,
			cfg.DatabaseConfig.Dbname,
			cfg.DatabaseConfig.Port,
		)
	}

	db, err := gorm.Open(postgres.Open(dsn), &gorm.Config{
		Logger: logger.Default.LogMode(logger.Silent),
	})
	if err != nil {
		t.Skipf("database unreachable (%v), skipping live DB integration tests", err)
		return false
	}

	sqlDB, err := db.DB()
	if err != nil {
		t.Fatalf("failed to get sql.DB: %v", err)
	}
	sqlDB.SetMaxOpenConns(2)

	if err := db.Exec("SET SESSION CHARACTERISTICS AS TRANSACTION READ ONLY").Error; err != nil {
		t.Fatalf("failed to set read-only session: %v", err)
	}

	if len(stats.StationPositions) == 0 {
		stats.PopulatePositions()
	}
	r.Database = db
	return true
}

func TestWrappedHelpers(t *testing.T) {
	if m, ok := wrapped.ParseShiftMinute("12:45:10"); !ok || m != 45 {
		t.Fatalf("expected 45 min for 12:45:10, got (%d, %v)", m, ok)
	}
	if _, ok := wrapped.ParseShiftMinute("08:30"); ok {
		t.Fatalf("expected out-of-range for 08:30")
	}
	if m, ok := wrapped.ParseShiftMinute("14:15"); !ok || m != 135 {
		t.Fatalf("expected 135 min for 14:15, got (%d, %v)", m, ok)
	}
	if got := wrapped.TranslateStealTarget("Steal a piece of Ian's meat."); got != "Кусок мяса корги Яна" {
		t.Fatalf("unexpected steal label: %q", got)
	}
	if got := wrapped.CanonicalKey("Ra&#39;arsh Jar&#39;shir"); got != "ra'arsh jar'shir" {
		t.Fatalf("unexpected canonical key: %q", got)
	}
	if got := wrapped.TranslateRadioChannel("SEC"); got != "Служба Безопасности" {
		t.Fatalf("unexpected radio channel translation: %q", got)
	}
	if got := wrapped.TranslateChemicalName("hot_hell_ramen"); got != "Адский рамен" {
		t.Fatalf("unexpected chemical translation: %q", got)
	}
	if got := wrapped.TranslateAreaName("Central Primary Hallway"); got != "Центральный коридор" {
		t.Fatalf("unexpected area translation: %q", got)
	}
	if got := wrapped.NormalizeFactionDisplayName("Zobmies"); got != "Zombies" {
		t.Fatalf("expected Zombies, got %q", got)
	}
	for _, sr := range wrapped.ScoredSoloRoles() {
		if sr == "Thrall" || sr == "Shadowling" {
			t.Fatalf("unexpected shadowling role %q in ScoredSoloRoles", sr)
		}
	}
	if got := wrapped.PluralRu(1, "смена", "смены", "смен"); got != "1 смена" {
		t.Fatalf("PluralRu(1) = %q", got)
	}
	if got := wrapped.PluralRu(2, "смена", "смены", "смен"); got != "2 смены" {
		t.Fatalf("PluralRu(2) = %q", got)
	}
	if got := wrapped.PluralRu(5, "смена", "смены", "смен"); got != "5 смен" {
		t.Fatalf("PluralRu(5) = %q", got)
	}
	if got := wrapped.PluralRu(11, "смена", "смены", "смен"); got != "11 смен" {
		t.Fatalf("PluralRu(11) = %q", got)
	}
	if got := wrapped.PluralRu(21, "смена", "смены", "смен"); got != "21 смена" {
		t.Fatalf("PluralRu(21) = %q", got)
	}
	if got := wrapped.FormatDurationHoursMins(0); got != "" {
		t.Fatalf("FormatDurationHoursMins(0) = %q", got)
	}
	if got := wrapped.FormatDurationHoursMins(45); got != "45 мин" {
		t.Fatalf("FormatDurationHoursMins(45) = %q", got)
	}
	if got := wrapped.FormatDurationHoursMins(120); got != "2 ч" {
		t.Fatalf("FormatDurationHoursMins(120) = %q", got)
	}
	if got := wrapped.FormatDurationHoursMins(2184); got != "36 ч 24 мин" {
		t.Fatalf("FormatDurationHoursMins(2184) = %q", got)
	}
	if !stats.IsRoundStartLeaver(domain.LeaveStats{LeaveType: stats.Ghosted, LeaveTime: "00:20"}) {
		t.Fatalf("expected 00:20 Ghosted to be early leaver")
	}
	if stats.IsRoundStartLeaver(domain.LeaveStats{LeaveType: stats.Ghosted, LeaveTime: "01:20"}) {
		t.Fatalf("expected 01:20 Ghosted NOT to be early leaver")
	}
	if stats.IsRoundStartLeaver(domain.LeaveStats{LeaveType: stats.Cryo, LeaveTime: "01:35"}) {
		t.Fatalf("expected 01:35 Cryo NOT to be early leaver")
	}
	if !stats.IsRoundStartLeaver(domain.LeaveStats{LeaveType: stats.Cryo, LeaveTime: "00:25"}) {
		t.Fatalf("expected 00:25 Cryo to be early leaver")
	}

	dist := &wrapped.RankedDist{
		ValuesDesc: []int{100, 50, 50, 20, 10},
		Mean:       46,
		LeaderName: "Ace",
		LeaderVal:  100,
	}
	if r, tot, top, beat := dist.EvalInt(100); r != 1 || tot != 5 || top != 20 || beat != 100 {
		t.Fatalf("EvalInt(100) = (%d,%d,%d,%d), want (1,5,20,100)", r, tot, top, beat)
	}
	if r, tot, top, beat := dist.EvalInt(50); r != 2 || tot != 5 || top != 40 || beat != 50 {
		t.Fatalf("EvalInt(50) = (%d,%d,%d,%d), want (2,5,40,50)", r, tot, top, beat)
	}
	if r, tot, top, beat := dist.EvalInt(10); r != 5 || tot != 5 || top != 100 || beat != 0 {
		t.Fatalf("EvalInt(10) = (%d,%d,%d,%d), want (5,5,100,0)", r, tot, top, beat)
	}
	if !dist.IsSoleLeaderInt(100) {
		t.Fatalf("expected IsSoleLeaderInt(100)=true")
	}
	if dist.IsSoleLeaderInt(120) || dist.IsSoleLeaderInt(50) {
		t.Fatalf("expected IsSoleLeaderInt(120/50)=false")
	}
	tiedDist := &wrapped.RankedDist{
		ValuesDesc: []int{100, 100, 50},
		LeaderName: "A",
		LeaderVal:  100,
	}
	if tiedDist.IsSoleLeaderInt(100) {
		t.Fatalf("expected IsSoleLeaderInt=false for tied #1")
	}

	fdist := &wrapped.RankedFloatDist{
		ValuesDesc:  []float64{100.0, 100.0, 100.0, 80.0},
		TieValsDesc: []int{20, 10, 10, 15},
		LeaderName:  "Ace",
		LeaderVal:   100.0,
	}
	if r, tot, _, beat := fdist.EvalFloatWithTie(100.0, 20); r != 1 || tot != 4 || beat != 100 {
		t.Fatalf("EvalFloatWithTie(100, 20) = (%d,%d,_,%d), want (1,4,_,100)", r, tot, beat)
	}
	if r, tot, _, _ := fdist.EvalFloatWithTie(100.0, 10); r != 2 || tot != 4 {
		t.Fatalf("EvalFloatWithTie(100, 10) = (%d,%d), want (2,4)", r, tot)
	}
	if !fdist.IsSoleLeaderFloat(100.0, 20) {
		t.Fatalf("expected IsSoleLeaderFloat(100, 20)=true")
	}
	if fdist.IsSoleLeaderFloat(100.0, 10) || fdist.IsSoleLeaderFloat(100.0, 25) {
		t.Fatalf("expected IsSoleLeaderFloat(100, 10/25)=false")
	}
	tiedFloatDist := &wrapped.RankedFloatDist{
		ValuesDesc:  []float64{100.0, 100.0, 80.0},
		TieValsDesc: []int{10, 10, 15},
		LeaderName:  "A",
		LeaderVal:   100.0,
	}
	if tiedFloatDist.IsSoleLeaderFloat(100.0, 10) {
		t.Fatalf("expected IsSoleLeaderFloat=false for tied #1")
	}

	// Spatial hotspot NMS clustering test
	pts := []wrapped.HeatPoint{
		{X: 144, Y: 104, Count: 25, TopRole: "Security Officer"},
		{X: 146, Y: 105, Count: 10, TopRole: "Medical Doctor"},
		{X: 149, Y: 106, Count: 5, TopRole: "Assistant"},
		{X: 100, Y: 140, Count: 18, TopRole: "Assistant"},
		{X: 101, Y: 141, Count: 12, TopRole: "Assistant"},
	}
	antags := []wrapped.HeatPoint{
		{X: 144, Y: 104, Count: 10},
		{X: 100, Y: 140, Count: 6},
	}
	phrases := []wrapped.HeatmapPhraseSample{
		{X: 145, Y: 104, RoundID: 69000, Author: "Test Crew", Phrase: "Помогите в медбее!"},
	}
	zones := wrapped.BuildHotspotZones(pts, 70, antags, phrases)
	if len(zones) != 2 {
		t.Fatalf("expected 2 separated hotspot zones, got %d: %+v", len(zones), zones)
	}
	if zones[0].X != 144 || zones[0].Y != 104 || zones[0].ZoneCount != 40 || zones[0].PeakCount != 25 {
		t.Fatalf("unexpected zone[0]: %+v", zones[0])
	}
	if zones[0].TopRole != "Security Officer" || zones[0].AntagPct != 25 || zones[0].SampleRound != 69000 {
		t.Fatalf("unexpected zone[0] metadata: %+v", zones[0])
	}
	if zones[1].X != 100 || zones[1].Y != 140 || zones[1].ZoneCount != 30 || zones[1].PeakCount != 18 {
		t.Fatalf("unexpected zone[1]: %+v", zones[1])
	}
	dx := zones[0].X - zones[1].X
	dy := zones[0].Y - zones[1].Y
	if dx*dx+dy*dy < 16*16 {
		t.Fatalf("expected >= 16 tile separation between zones, got dx=%d dy=%d", dx, dy)
	}
}

func TestBuildEMPHotspotZonesExcludesSingularityAnomaly(t *testing.T) {
	// 1. Singularity exclusion + fringe suppression + backfill to 5 real hotspots + share recalculation + descending sort
	pts := []wrapped.HeatPoint{
		{X: 120, Y: 74, Count: 75}, // singularity core (75% of 100)
		{X: 127, Y: 74, Count: 5},  // fringe 7 tiles away (< 16 NMS radius, within R=9 excluded area)
		{X: 200, Y: 100, Count: 2},
		{X: 100, Y: 150, Count: 4},
		{X: 50, Y: 50, Count: 6},
		{X: 150, Y: 150, Count: 3},
		{X: 50, Y: 100, Count: 5},
	}
	zones := wrapped.BuildEMPHotspotZones(pts, 100)
	if len(zones) != 5 {
		t.Fatalf("expected 5 non-singularity EMP hotspots, got %d: %+v", len(zones), zones)
	}
	wantCounts := []int{6, 5, 4, 3, 2}
	wantShares := []float64{30.0, 25.0, 20.0, 15.0, 10.0}
	for i, z := range zones {
		if z.Rank != i+1 {
			t.Errorf("zone[%d]: expected Rank=%d, got %d", i, i+1, z.Rank)
		}
		if z.X == 120 && z.Y == 74 {
			t.Errorf("singularity core should be excluded: %+v", z)
		}
		if z.X == 127 && z.Y == 74 {
			t.Errorf("singularity fringe should be suppressed: %+v", z)
		}
		if z.ZoneCount != wantCounts[i] {
			t.Errorf("zone[%d]: expected ZoneCount=%d, got %d", i, wantCounts[i], z.ZoneCount)
		}
		if z.SharePct != wantShares[i] {
			t.Errorf("zone[%d]: expected recalculated SharePct=%.1f relative to effectiveTotal=20, got %.1f", i, wantShares[i], z.SharePct)
		}
	}

	// 2. Exact boundary: 70.0% kept, 71.0% excluded
	kept := wrapped.BuildEMPHotspotZones([]wrapped.HeatPoint{{X: 100, Y: 100, Count: 70}}, 100)
	if len(kept) != 1 || kept[0].SharePct != 70.0 {
		t.Fatalf("expected 70.0%% EMP hotspot to be kept, got %+v", kept)
	}
	dropped := wrapped.BuildEMPHotspotZones([]wrapped.HeatPoint{{X: 100, Y: 100, Count: 71}}, 100)
	if len(dropped) != 0 {
		t.Fatalf("expected 71.0%% EMP hotspot to be excluded, got %+v", dropped)
	}

	// 3. Small sample guard (< 5 EMPs): 100% of 3 EMPs is kept
	small := wrapped.BuildEMPHotspotZones([]wrapped.HeatPoint{{X: 100, Y: 100, Count: 3}}, 3)
	if len(small) != 1 || small[0].ZoneCount != 3 {
		t.Fatalf("expected small EMP sample (<5) to be kept, got %+v", small)
	}

	// 4. All-singularity map returns empty non-nil slice
	allSing := wrapped.BuildEMPHotspotZones([]wrapped.HeatPoint{{X: 120, Y: 74, Count: 50}}, 50)
	if allSing == nil || len(allSing) != 0 {
		t.Fatalf("expected empty non-nil slice for all-singularity map, got nil=%v len=%d", allSing == nil, len(allSing))
	}

	// 5. Empty input returns empty non-nil slice
	empty := wrapped.BuildEMPHotspotZones(nil, 0)
	if empty == nil || len(empty) != 0 {
		t.Fatalf("expected empty non-nil slice for empty input, got nil=%v len=%d", empty == nil, len(empty))
	}
}

func TestStationMaskAndSafetyAnalysis(t *testing.T) {
	// 1. Station hull masks for all 4 nanomaps
	for _, mk := range []string{"box", "gamma", "falcon", "prometheus"} {
		mask := wrapped.LoadStationMask(mk)
		if mask == nil {
			t.Fatalf("LoadStationMask(%q) returned nil", mk)
		}
		if mask.HullCount < 5000 || mask.HullCount > 40000 {
			t.Fatalf("LoadStationMask(%q) unexpected HullCount=%d (want 5000..40000)", mk, mask.HullCount)
		}
		t.Logf("mask[%s]: hullTiles=%d bbox=(%d..%d, %d..%d)", mk, mask.HullCount, mask.MinX, mask.MaxX, mask.MinY, mask.MaxY)
	}

	// 2. Room normalization & habitability filters
	if got := wrapped.NormalizeStationRoomKey("Holodeck - Wildlife Simulation"); got != "Holodeck" {
		t.Fatalf("expected Holodeck, got %q", got)
	}
	if got := wrapped.NormalizeStationRoomKey("Second Dorm Room"); got != "Dormitories" {
		t.Fatalf("expected Dormitories, got %q", got)
	}
	if wrapped.IsHabitableStationRoom("Engineering Maintenance") {
		t.Fatalf("Maintenance should not be habitable")
	}
	if wrapped.IsHabitableStationRoom("Space") || wrapped.IsHabitableStationRoom("Deathmatch Arena") {
		t.Fatalf("Space/Arena should not be habitable")
	}
	if !wrapped.IsHabitableStationRoom("Psych Room") || !wrapped.IsHabitableStationRoom("Barbershop") {
		t.Fatalf("Psych Room and Barbershop should be habitable")
	}

	// 3. Zone label resolution (curated Box fallback + telemetry override)
	boxMask := wrapped.LoadStationMask("box")
	if lbl := wrapped.ResolveZoneLabel("box", 102, 119, nil, boxMask); lbl != "Парикмахерская" {
		t.Fatalf("expected Парикмахерская near (102,119), got %q", lbl)
	}
	customCoords := []wrapped.ErroCoordLabel{{X: 161, Y: 96, Room: "Psych Room"}}
	if lbl := wrapped.ResolveZoneLabel("box", 161, 96, customCoords, boxMask); lbl != "Кабинет психиатра" {
		t.Fatalf("expected Кабинет психиатра from erro coords, got %q", lbl)
	}

	// 4. MapSafetyProfile on Box Station with synthetic concentrated hazards
	deaths := make([]wrapped.RoundTileEvent, 0, 200)
	for rid := int32(1); rid <= 100; rid++ {
		// Heavy bloodbath around Central Hallway (119, 129)
		deaths = append(deaths, wrapped.RoundTileEvent{RoundID: rid, X: 119, Y: 129, Radius: 0})
		deaths = append(deaths, wrapped.RoundTileEvent{RoundID: rid, X: 120, Y: 129, Radius: 0})
	}
	exps := []wrapped.RoundTileEvent{
		{RoundID: 1, X: 150, Y: 110, Radius: 4},
		{RoundID: 2, X: 150, Y: 110, Radius: 4},
	}
	emps := []wrapped.RoundTileEvent{
		{RoundID: 3, X: 154, Y: 135, Radius: 3},
	}
	deadliest := &wrapped.HotspotZone{Rank: 1, X: 119, Y: 129, ZoneCount: 200}
	prof := wrapped.BuildMapSafetyProfile("box", boxMask, 1000, 12, deaths, exps, emps, deadliest, nil, nil, nil)
	if prof.TotalRounds != 1000 || prof.NukedRounds != 12 {
		t.Fatalf("unexpected rounds/nuked: %+v", prof)
	}
	if len(prof.SafeZones) != 5 {
		t.Fatalf("expected 5 safe zones, got %d", len(prof.SafeZones))
	}
	for i := 0; i < len(prof.SafeZones); i++ {
		if prof.SafeZones[i].SurvivalPct < 99.0 {
			t.Errorf("expected calm safe zone[%d] >= 99%%, got %+v", i, prof.SafeZones[i])
		}
		if prof.SafeZones[i].HazardFreePct < 99.0 {
			t.Errorf("expected calm safe zone[%d] HazardFreePct >= 99%%, got %+v", i, prof.SafeZones[i])
		}
		if prof.SafeZones[i].AreaName == "" {
			t.Errorf("expected non-empty AreaName on safe zone[%d]", i)
		}
		for j := i + 1; j < len(prof.SafeZones); j++ {
			dx := prof.SafeZones[i].X - prof.SafeZones[j].X
			dy := prof.SafeZones[i].Y - prof.SafeZones[j].Y
			if dx*dx+dy*dy < 18*18 {
				t.Errorf("safe zones %d and %d too close: (%d,%d) vs (%d,%d)", i, j, prof.SafeZones[i].X, prof.SafeZones[i].Y, prof.SafeZones[j].X, prof.SafeZones[j].Y)
			}
		}
	}
	if len(prof.SafestRooms) < 5 {
		t.Fatalf("expected >= 5 spatial fallback SafestRooms on box, got %d", len(prof.SafestRooms))
	}
	// Verify 0-death Box landmarks are merged even when erroRooms only reports rooms with deaths
	erroRoomsOnlyDeaths := []wrapped.ErroRoomAgg{
		{RawName: "Central Primary Hallway", MapName: "Box Station", TotalDeaths: 150, DeathRounds: 100, RoundIDs: []int32{1, 2, 3}, CentroidX: 119, CentroidY: 129},
	}
	profWithErro := wrapped.BuildMapSafetyProfile("box", boxMask, 1000, 12, deaths, exps, emps, deadliest, erroRoomsOnlyDeaths, nil, nil)
	hasZeroDeathRoom := false
	for _, rm := range profWithErro.SafestRooms {
		if rm.TotalDeaths == 0 {
			hasZeroDeathRoom = true
			break
		}
	}
	if !hasZeroDeathRoom {
		t.Fatalf("expected 0-death Box landmarks to be merged into SafestRooms alongside erroRooms, got %+v", profWithErro.SafestRooms)
	}
	if prof.DeadliestRoom == nil || prof.DeadliestRoom.DeathRounds != 100 {
		t.Fatalf("expected DeadliestRoom with 100 death rounds, got %+v", prof.DeadliestRoom)
	}

	// 5. Elapsed shift minute parsing & ShiftHazardProfile
	if m, ok := wrapped.ParseElapsedShiftMinute("00:20"); !ok || m != 20 {
		t.Fatalf("expected 20 for '00:20', got (%d, %v)", m, ok)
	}
	if m, ok := wrapped.ParseElapsedShiftMinute("01:44"); !ok || m != 104 {
		t.Fatalf("expected 104 for '01:44', got (%d, %v)", m, ok)
	}
	if _, ok := wrapped.ParseElapsedShiftMinute("32:41"); ok {
		t.Fatalf("expected out-of-range for '32:41'")
	}

	dMins := map[int32][]int{
		1: {10, 48, 52},
		2: {20, 50},
		3: {30, 55},
		4: {46, 58},
	}
	eMins := map[int32][]int{
		1: {32},
		2: {48},
	}
	tl := wrapped.BuildShiftHazardProfile(10, dMins, eMins, []int{40, 50})
	if !tl.Available {
		t.Fatalf("expected ShiftHazardProfile.Available=true")
	}
	if tl.AvgFirstBloodMin != 25 { // median of [10,20,30,46] = 25
		t.Fatalf("expected AvgFirstBloodMin=25, got %d", tl.AvgFirstBloodMin)
	}
	if tl.AvgFirstExplosionMin != 40 { // median of [32,48] = 40
		t.Fatalf("expected AvgFirstExplosionMin=40, got %d", tl.AvgFirstExplosionMin)
	}
	if tl.QuietOpeningPct != 90.0 { // 1 out of 10 rounds had death < 15m -> 90%
		t.Fatalf("expected QuietOpeningPct=90.0, got %.1f", tl.QuietOpeningPct)
	}
	if tl.PeakWindowLabel != "45–60 мин." {
		t.Fatalf("expected PeakWindowLabel='45–60 мин.', got %q", tl.PeakWindowLabel)
	}
}

func TestErroYearBundleRetriesEmptySourceAndKeepsLoadedData(t *testing.T) {
	const year = 2026
	dir := t.TempDir()
	wrapped.SetErroCSVDir(dir)
	t.Cleanup(func() { wrapped.SetErroCSVDir("") })

	if bundle := wrapped.GetErroYearBundle(year); bundle != nil {
		t.Fatal("empty source should not produce a cached bundle")
	}

	path := filepath.Join(dir, "erro_round.csv")
	data := []byte("id;start_datetime;server_port\n1;2026-01-01 00:00:00;2506\n")
	if err := os.WriteFile(path, data, 0600); err != nil {
		t.Fatal(err)
	}
	bundle := wrapped.GetErroYearBundle(year)
	if bundle == nil {
		t.Fatal("expected the next request to load the new data")
	}
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	if got := wrapped.GetErroYearBundle(year); got != bundle {
		t.Fatal("expected the request to reuse the cached bundle")
	}

	wrapped.ClearErroCache()
	if got := wrapped.GetErroYearBundle(year); got != nil {
		t.Fatal("expected an empty source after clearing the cache")
	}
}

func resolveIntegrationErroCSVDir() string {
	if envDir := strings.TrimSpace(os.Getenv("WRAPPED_ERRO_CSV_DIR")); envDir != "" {
		if info, err := os.Stat(envDir); err == nil && info.IsDir() {
			return envDir
		}
		return ""
	}
	candidate := filepath.Join("..", "..", "..", "..", "config", "erro_csv")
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

func TestWrappedReadOnlyIntegration(t *testing.T) {
	if !setupReadOnlyDB(t) {
		return
	}

	hasSampleCSV := false
	if sampleDir := resolveIntegrationErroCSVDir(); sampleDir != "" {
		wrapped.SetErroCSVDir(sampleDir)
		t.Cleanup(func() { wrapped.SetErroCSVDir("") })
		hasSampleCSV = true
	}

	years, err := wrapped.GetAvailableYears()
	if err != nil {
		t.Fatalf("GetAvailableYears failed: %v", err)
	}
	if len(years) < 3 {
		t.Fatalf("expected >= 3 years, got %d", len(years))
	}
	defYear := wrapped.DefaultYear()
	if defYear != years[0].Year {
		t.Fatalf("expected DefaultYear=%d, got %d", years[0].Year, defYear)
	}
	t.Logf("Available years: %d..%d (default %d)", years[len(years)-1].Year, years[0].Year, defYear)

	// Server Wrapped 2026
	t0 := time.Now()
	srv, err := wrapped.GetServerWrapped(2026)
	if err != nil {
		t.Fatalf("GetServerWrapped(2026) failed: %v", err)
	}
	t.Logf("GetServerWrapped(2026) computed in %v", time.Since(t0))
	if len(srv.HallOfFame.JobLeaders) == 0 {
		t.Fatal("expected linked character / ckey job leaders")
	}
	t.Logf("Job leaderboards: %d", len(srv.HallOfFame.JobLeaders))
	for _, board := range srv.HallOfFame.JobLeaders {
		if len(board.Leaders) == 0 || board.Leaders[0].Rank != 1 {
			t.Errorf("missing first place for %q", board.Title)
		}
		seen := map[string]bool{}
		for _, leader := range board.Leaders {
			if leader.Ckey == "" || leader.Character == "" || leader.Rank < 1 || leader.Rank > 3 || leader.Shifts < 1 || seen[leader.Ckey] {
				t.Errorf("invalid podium for %q: %+v", board.Title, leader)
			}
			seen[leader.Ckey] = true
		}
	}

	if srv.Overview.TotalRounds <= 1000 {
		t.Errorf("expected TotalRounds > 1000, got %d", srv.Overview.TotalRounds)
	}
	if !srv.Overview.HasPrevYear || srv.Overview.PrevYear != 2025 {
		t.Errorf("expected HasPrevYear=true PrevYear=2025, got (%v, %d)", srv.Overview.HasPrevYear, srv.Overview.PrevYear)
	}
	if srv.Overview.UniqueCharacters <= 1000 {
		t.Errorf("expected UniqueCharacters > 1000, got %d", srv.Overview.UniqueCharacters)
	}
	if srv.ChaosEconomy.FaxesSent <= 0 || srv.ChaosEconomy.BloodiestRound.RoundID <= 0 {
		t.Errorf("expected FaxesSent > 0 and BloodiestRound > 0, got (%d, %d)", srv.ChaosEconomy.FaxesSent, srv.ChaosEconomy.BloodiestRound.RoundID)
	}
	if srv.ChaosEconomy.EMPsCount <= 0 {
		t.Errorf("expected EMPsCount > 0, got %d", srv.ChaosEconomy.EMPsCount)
	}
	if srv.ChaosEconomy.ClownAbuseMax <= 0 {
		t.Errorf("expected ClownAbuseMax > 0, got %d", srv.ChaosEconomy.ClownAbuseMax)
	}
	if strings.Contains(srv.Overview.LongestRound.SubText, "персонаж") || strings.Contains(srv.Overview.BloodiestRound.SubText, "уник.") {
		t.Fatal("redundant record subtitles")
	}
	var distinctCrew int
	if err := r.Database.Raw(`SELECT COUNT(DISTINCT lower(btrim(name))) FROM manifest_entries WHERE root_id=? AND assigned_role IN ? AND btrim(name)<>''`, srv.Overview.LongestRound.RoundID, wrapped.CrewPositions()).Scan(&distinctCrew).Error; err != nil || distinctCrew < 5 {
		t.Fatalf("longest shift crew=%d err=%v", distinctCrew, err)
	}
	if srv.Overview.BloodiestRound.RoundID != srv.ChaosEconomy.BloodiestRound.RoundID {
		t.Fatal("inconsistent preview record")
	}
	if b := srv.ChaosEconomy.Blast; b == nil || (b.Dev == b.Heavy && b.Heavy == b.Light) || float64(b.Dev) != srv.ChaosEconomy.BiggestExplosion.Value || b.Z != 2 && b.ImageURL != "" {
		t.Fatalf("invalid blast: %+v", b)
	}
	if b := srv.ChaosEconomy.MedianBlast; b != nil {
		var n int
		if err := r.Database.Raw(`SELECT COUNT(*) FROM explosions WHERE root_id=? AND devastation_range=? AND heavy_impact_range=? AND light_impact_range=? AND epicenter_x=? AND epicenter_y=? AND epicenter_z=?`, b.RoundID, b.Dev, b.Heavy, b.Light, b.X, b.Y, b.Z).Scan(&n).Error; err != nil || n < 1 || b.Dev <= 0 || b.Dev >= srv.ChaosEconomy.Blast.Dev {
			t.Fatalf("invalid reference explosion: %+v", b)
		}
	}
	if srv.ChaosEconomy.PerShift["ore_mined"] <= 0 || srv.ChaosEconomy.PreviousPerShift["ore_mined"] <= 0 {
		t.Fatal("missing per-shift inventory")
	}
	if !strings.Contains(srv.Overview.LongestRound.Label, "ч") && !strings.Contains(srv.Overview.LongestRound.Label, "мин") {
		t.Errorf("expected LongestRound.Label to contain units (ч/мин), got %q", srv.Overview.LongestRound.Label)
	}
	if srv.ChaosEconomy.BloodiestRound.Value >= 120 {
		t.Errorf("expected BloodiestRound to exclude zombie respawns (<120), got %.0f (round #%d)", srv.ChaosEconomy.BloodiestRound.Value, srv.ChaosEconomy.BloodiestRound.RoundID)
	}
	if len(srv.HallOfFame.Medals) != srv.ChaosEconomy.MedalsAwarded {
		t.Errorf("expected all year medals returned (%d), got %d", srv.ChaosEconomy.MedalsAwarded, len(srv.HallOfFame.Medals))
	}
	if len(srv.HallOfFame.Achievements) != srv.ChaosEconomy.AchievementsGot {
		t.Errorf("expected all year achievements returned (%d), got %d", srv.ChaosEconomy.AchievementsGot, len(srv.HallOfFame.Achievements))
	}
	if len(srv.AntagMeta.TopStealTargets) == 0 || srv.AntagMeta.IanMeatCount <= 0 {
		t.Errorf("expected TopStealTargets non-empty and IanMeatCount > 0, got (%d, %d)", len(srv.AntagMeta.TopStealTargets), srv.AntagMeta.IanMeatCount)
	}
	if srv.Democracy.TransferTotal <= 0 || len(srv.Democracy.Ratings) == 0 || len(srv.Democracy.CustomPolls) == 0 {
		t.Errorf("expected Democracy data populated, got transfer=%d ratings=%d polls=%d", srv.Democracy.TransferTotal, len(srv.Democracy.Ratings), len(srv.Democracy.CustomPolls))
	}
	if len(srv.HallOfFame.CentcommVerdicts) == 0 || len(srv.HallOfFame.TopCaptains) == 0 || len(srv.HallOfFame.DeadliestJobs) == 0 {
		t.Errorf("expected verdicts=%d captains=%d deadliest=%d", len(srv.HallOfFame.CentcommVerdicts), len(srv.HallOfFame.TopCaptains), len(srv.HallOfFame.DeadliestJobs))
	}
	if hasSampleCSV {
		if !srv.Telemetry.Available {
			t.Errorf("expected srv.Telemetry.Available=true with sample CSV dir")
		}
		if srv.Telemetry.Radio.TotalRadioMsgs <= 100000 || srv.Telemetry.Radio.PDAMessages <= 10000 {
			t.Errorf("unexpected radio totals: %+v", srv.Telemetry.Radio)
		}
		if srv.Telemetry.Chemicals.TeaUnits <= 100000 || len(srv.Telemetry.Chemicals.TopChemicals) < 5 {
			t.Errorf("unexpected chemical totals: %+v", srv.Telemetry.Chemicals)
		}
		if len(srv.Telemetry.DeadliestRooms) < 5 {
			t.Errorf("expected >= 5 DeadliestRooms, got %d", len(srv.Telemetry.DeadliestRooms))
		}
		for _, rm := range srv.Telemetry.DeadliestRooms {
			if rm.Name == "Deathmatch Arena" {
				t.Errorf("Deathmatch Arena leaked into station DeadliestRooms")
			}
		}
		if srv.Telemetry.Arena.TotalDeaths <= 1000 || len(srv.Telemetry.Arena.TopKillers) == 0 {
			t.Errorf("unexpected Arena stats: %+v", srv.Telemetry.Arena)
		} else if srv.Telemetry.Arena.TopKillers[0].Name == "" || srv.Telemetry.Arena.TopKillers[0].Count <= 0 {
			t.Errorf("expected non-empty TopKillers[0] with positive count, got %+v", srv.Telemetry.Arena.TopKillers[0])
		}
	}
	hasHuman := false
	for _, sp := range srv.HallOfFame.Species {
		if sp.Name == "Human (не указано)" {
			t.Errorf("unexpected unmerged species label: %q", sp.Name)
		}
		if sp.Name == "Human" {
			hasHuman = true
		}
	}
	if !hasHuman {
		t.Errorf("expected Human in Species")
	}
	if len(srv.Heatmap.Maps) == 0 || srv.Heatmap.Maps[0].Title != "Box Station" {
		t.Errorf("expected Heatmap.Maps non-empty with Box Station first, got %+v", srv.Heatmap.Maps)
	} else {
		box := srv.Heatmap.Maps[0]
		if len(box.DeathHotspots) < 2 {
			t.Errorf("expected >= 2 Box Station DeathHotspots, got %d", len(box.DeathHotspots))
		} else {
			for i := 0; i < len(box.DeathHotspots); i++ {
				for j := i + 1; j < len(box.DeathHotspots); j++ {
					dx := box.DeathHotspots[i].X - box.DeathHotspots[j].X
					dy := box.DeathHotspots[i].Y - box.DeathHotspots[j].Y
					if dx*dx+dy*dy < 16*16 {
						t.Errorf("hotspots %d and %d too close: (%d,%d) vs (%d,%d)", i, j, box.DeathHotspots[i].X, box.DeathHotspots[i].Y, box.DeathHotspots[j].X, box.DeathHotspots[j].Y)
					}
				}
			}
		}
		if box.TotalAntagDeaths <= 0 || len(box.AntagDeathPoints) == 0 {
			t.Errorf("expected TotalAntagDeaths > 0 and AntagDeathPoints non-empty, got (%d, %d)", box.TotalAntagDeaths, len(box.AntagDeathPoints))
		}
		if box.TotalHeavyExplodes <= 0 || len(box.HeavyExplosionPoints) == 0 {
			t.Errorf("expected TotalHeavyExplodes > 0 and HeavyExplosionPoints non-empty, got (%d, %d)", box.TotalHeavyExplodes, len(box.HeavyExplosionPoints))
		}
		if box.Safety.TotalRounds <= 500 {
			t.Errorf("expected Box Safety.TotalRounds > 500, got %d", box.Safety.TotalRounds)
		}
		if len(box.Safety.SafeZones) < 3 {
			t.Errorf("expected >= 3 Box SafeZones, got %d", len(box.Safety.SafeZones))
		} else {
			for i := 0; i < len(box.Safety.SafeZones); i++ {
				if box.Safety.SafeZones[i].SurvivalPct < 90.0 {
					t.Errorf("unexpected low SurvivalPct on Box SafeZone[%d]: %+v", i, box.Safety.SafeZones[i])
				}
				for j := i + 1; j < len(box.Safety.SafeZones); j++ {
					dx := box.Safety.SafeZones[i].X - box.Safety.SafeZones[j].X
					dy := box.Safety.SafeZones[i].Y - box.Safety.SafeZones[j].Y
					if dx*dx+dy*dy < 18*18 {
						t.Errorf("safe zones %d and %d too close: (%d,%d) vs (%d,%d)", i, j, box.Safety.SafeZones[i].X, box.Safety.SafeZones[i].Y, box.Safety.SafeZones[j].X, box.Safety.SafeZones[j].Y)
					}
				}
			}
			t.Logf("Box #1 SafeZone: %s (%d,%d) — %.1f%% calm (%d deaths, %d exps, %d emps over %d rounds)",
				box.Safety.SafeZones[0].AreaName, box.Safety.SafeZones[0].X, box.Safety.SafeZones[0].Y,
				box.Safety.SafeZones[0].SurvivalPct, box.Safety.SafeZones[0].Deaths,
				box.Safety.SafeZones[0].Explosions, box.Safety.SafeZones[0].EMPs, box.Safety.TotalRounds)
		}
		if len(box.Safety.SafestRooms) < 5 {
			t.Errorf("expected >= 5 Box SafestRooms, got %d", len(box.Safety.SafestRooms))
		} else {
			t.Logf("Box #1 SafestRoom (%s): %s — %.1f%% calm (%d deaths, %d exps, %d emps)",
				box.Safety.SafestRooms[0].Source, box.Safety.SafestRooms[0].Name,
				box.Safety.SafestRooms[0].SurvivalPct, box.Safety.SafestRooms[0].TotalDeaths,
				box.Safety.SafestRooms[0].NearbyExplosions, box.Safety.SafestRooms[0].NearbyEMPs)
		}
		if !srv.Heatmap.ShiftTimeline.Available {
			t.Errorf("expected Heatmap.ShiftTimeline.Available=true on 2026 data")
		} else {
			tl := srv.Heatmap.ShiftTimeline
			t.Logf("ShiftTimeline: firstBlood=%dm firstExp=%dm quietOpening=%.1f%% peak=%s (%.1f%%)",
				tl.AvgFirstBloodMin, tl.AvgFirstExplosionMin,
				tl.QuietOpeningPct, tl.PeakWindowLabel, tl.PeakWindowSharePct)
			if tl.AvgFirstBloodMin < 10 || tl.AvgFirstBloodMin > 90 {
				t.Errorf("unexpected AvgFirstBloodMin=%d (want 10..90)", tl.AvgFirstBloodMin)
			}
			if tl.AvgFirstExplosionMin < 5 || tl.AvgFirstExplosionMin > 90 {
				t.Errorf("unexpected AvgFirstExplosionMin=%d (want 5..90)", tl.AvgFirstExplosionMin)
			}
			if tl.QuietOpeningPct < 50 || tl.QuietOpeningPct > 98 {
				t.Errorf("unexpected QuietOpeningPct=%.1f (want 50..98)", tl.QuietOpeningPct)
			}
			if tl.PeakWindowLabel == "" {
				t.Errorf("expected non-empty PeakWindowLabel")
			}
		}
		if len(srv.HallOfFame.SafestJobs) < 3 {
			t.Errorf("expected >= 3 SafestJobs, got %d", len(srv.HallOfFame.SafestJobs))
		}
		for _, sj := range srv.HallOfFame.SafestJobs {
			if sj.Job == "AI" || sj.Job == "pAI" {
				t.Errorf("AI/pAI should be excluded from SafestJobs, got %+v", sj)
			}
		}
		for _, dj := range srv.HallOfFame.DeadliestJobs {
			if dj.Job == "Cyborg" && dj.DeathRate >= 50.0 {
				t.Errorf("expected Cyborg death rate < 50%% after excluding maintenance drones, got %.1f%%", dj.DeathRate)
			}
		}
		for _, tf := range srv.AntagMeta.TeamFactions {
			if tf.Name == "Zobmies" {
				t.Errorf("expected Zobmies normalized to Zombies in TeamFactions")
			}
		}
		for _, sr := range srv.AntagMeta.SoloRoles {
			if sr.Name == "Thrall" || sr.Name == "Shadowling" {
				t.Errorf("unexpected %q in SoloRoles", sr.Name)
			}
		}
	}

	// Omnibox
	omni, err := wrapped.SearchOmnibox(2026, "carl")
	if err != nil {
		t.Fatalf("SearchOmnibox failed: %v", err)
	}
	if len(omni.Characters) == 0 && len(omni.Ckeys) == 0 {
		t.Errorf("expected SearchOmnibox('carl') to return matches")
	}

	// A character-only dossier must reproduce the character podium without
	// leaking the account's other roles, arena or global rating.
	dist := wrapped.GetYearDistributions(2026)
	if dist == nil || dist.CharAntag == nil || dist.CharAntag.AntagRounds == nil {
		t.Fatal("missing character role distribution")
	}
	board := dist.CharAntag.AntagRounds
	roleReport, roleErr := wrapped.GetPlayerWrapped(2026, "", []string{board.LeaderName})
	if roleErr != nil {
		t.Fatal(roleErr)
	}
	if !roleReport.HasAntagData || roleReport.Antag.AntagRounds != board.LeaderVal || roleReport.Ckey != "" || roleReport.HasArenaData || roleReport.MMR != 0 {
		t.Fatalf("character role mismatch: rounds=%d, expected=%d, disputed=%v", roleReport.Antag.AntagRounds, board.LeaderVal, roleReport.DisputedName)
	}
	var months int
	for _, m := range roleReport.Crew.Monthly {
		months += m.AntagRounds
	}
	if months != board.LeaderVal || len(roleReport.Antag.TopRoles) == 0 {
		t.Fatalf("invalid monthly or role breakdown: %d", months)
	}
	if dist.CharMostDamagedCount == nil {
		t.Fatal("missing character credit distribution")
	}
	damageReport, damageErr := wrapped.GetPlayerWrapped(2026, "", []string{dist.CharMostDamagedCount.LeaderName})
	if damageErr != nil || damageReport.Crew.MostDamagedCount != dist.CharMostDamagedCount.LeaderVal {
		t.Fatalf("damage credit mismatch: %v", damageErr)
	}

	// Character-based Player Wrapped: Carl Reid
	plr, err := wrapped.GetPlayerWrapped(2026, "", []string{"Carl Reid"})
	if err != nil {
		t.Fatalf("GetPlayerWrapped(Carl Reid) failed: %v", err)
	}
	if plr.Crew.TotalShifts <= 0 || len(plr.Crew.CombatBuddies) == 0 {
		t.Errorf("expected TotalShifts > 0 and CombatBuddies non-empty, got (%d, %d)", plr.Crew.TotalShifts, len(plr.Crew.CombatBuddies))
	}
	for _, j := range plr.Crew.TopJobs {
		if j.Name == "MODE" {
			t.Errorf("synthetic MODE role leaked into TopJobs")
		}
	}
	for _, nem := range plr.Deaths.TopNemesis {
		if wrapped.CanonicalKey(nem.Name) == "carl reid" {
			t.Errorf("self-kill leaked into TopNemesis: %+v", nem)
		}
	}
	if plr.Deaths.KillsTotal <= 0 {
		t.Errorf("expected KillsTotal > 0 for Carl Reid, got %d", plr.Deaths.KillsTotal)
	}
	if plr.Deaths.AvgDeathMin <= 0 || plr.Deaths.FastestDeath.RoundID <= 0 {
		t.Errorf("expected AvgDeathMin > 0 and FastestDeath.RoundID > 0 for Carl Reid, got avg=%d fastest=%+v", plr.Deaths.AvgDeathMin, plr.Deaths.FastestDeath)
	}
	if len(plr.Deaths.DeathMaps) == 0 || len(plr.Deaths.DeathMaps[0].Points) == 0 {
		t.Errorf("expected DeathMaps populated for Carl Reid, got %+v", plr.Deaths.DeathMaps)
	} else {
		hasMeta := false
		for _, pt := range plr.Deaths.DeathMaps[0].Points {
			if pt.RoundID > 0 {
				hasMeta = true
				break
			}
		}
		if !hasMeta {
			t.Errorf("expected RoundID > 0 on Carl Reid death points")
		}
	}
	if len(plr.Percentiles) == 0 {
		t.Errorf("expected Percentiles non-empty for Carl Reid")
	}
	if len(plr.Rankings) < 4 || len(plr.Benchmarks) < 4 {
		t.Errorf("expected >=4 Rankings and >=4 Benchmarks for Carl Reid, got (%d, %d)", len(plr.Rankings), len(plr.Benchmarks))
	}
	foundKillRank1 := false
	for _, rnk := range plr.Rankings {
		if rnk.Title == "Боевой счёт (фраги)" && rnk.Rank == 1 {
			foundKillRank1 = true
		}
	}
	if !foundKillRank1 {
		t.Errorf("expected Carl Reid to hold Rank #1 on Боевой счёт (фраги), got rankings: %+v", plr.Rankings)
	}
	if hasSampleCSV && len(plr.Deaths.TopDeathRooms) == 0 {
		t.Errorf("expected Carl Reid to have non-empty TopDeathRooms from erro_death")
	}
	if hasSampleCSV {
		topGladiator := srv.Telemetry.Arena.TopKillers[0]
		arenaPlr, err := wrapped.GetPlayerWrapped(2026, topGladiator.Name, nil)
		if err != nil {
			t.Fatalf("GetPlayerWrapped(%s) failed: %v", topGladiator.Name, err)
		}
		if !arenaPlr.HasArenaData || arenaPlr.Arena.Kills != topGladiator.Count || arenaPlr.Arena.KillsRank != 1 {
			t.Errorf("expected %s Arena kills=%d rank=1, got %+v (has=%v)", topGladiator.Name, topGladiator.Count, arenaPlr.Arena, arenaPlr.HasArenaData)
		}
		foundArenaRank1 := false
		for _, rnk := range arenaPlr.Rankings {
			if rnk.Title == "Гладиатор Арены (EORG)" && rnk.Rank == 1 {
				foundArenaRank1 = true
			}
		}
		if !foundArenaRank1 {
			t.Errorf("expected %s to hold Rank #1 on Гладиатор Арены (EORG), got rankings: %+v", topGladiator.Name, arenaPlr.Rankings)
		}
	}

	// Top Captain from Hall of Fame should hold Rank #1 on Captain or Captain Finishes
	if len(srv.HallOfFame.TopCaptains) > 0 {
		topCap := srv.HallOfFame.TopCaptains[0].Name
		capPlr, err := wrapped.GetPlayerWrapped(2026, "", []string{topCap})
		if err != nil {
			t.Fatalf("GetPlayerWrapped(%s) failed: %v", topCap, err)
		}
		foundCapRank1 := false
		for _, rnk := range capPlr.Rankings {
			if (rnk.Title == "Финишей на Капитане" || rnk.Title == "Должность: Капитан") && rnk.Rank == 1 {
				foundCapRank1 = true
			}
		}
		if !foundCapRank1 {
			t.Errorf("expected top captain %q to hold Rank #1 on Captain/CaptainFinishes, got rankings: %+v", topCap, capPlr.Rankings)
		}
	}

	// Antagonist ckey lookup & cache timing
	if len(srv.HallOfFame.MostActiveAntag) == 0 {
		t.Fatalf("expected MostActiveAntag non-empty")
	}
	topAntag := srv.HallOfFame.MostActiveAntag[0].Name
	disc, err := wrapped.DiscoverPlayerCharacters(2026, topAntag)
	if err != nil {
		t.Fatalf("DiscoverPlayerCharacters(%s) failed: %v", topAntag, err)
	}
	if disc.ResolvedCkey == "" {
		t.Errorf("expected resolved ckey for %s", topAntag)
	}

	antagPlr, err := wrapped.GetPlayerWrapped(2026, topAntag, nil)
	if err != nil {
		t.Fatalf("GetPlayerWrapped(%s) failed: %v", topAntag, err)
	}
	if !antagPlr.HasAntagData {
		t.Errorf("expected HasAntagData=true for %s", topAntag)
	}
	if len(antagPlr.Antag.TopRoles) == 0 || antagPlr.Antag.TopRoles[0].Rank <= 0 {
		t.Errorf("expected inline Rank > 0 on TopRoles[0] for %s, got %+v", topAntag, antagPlr.Antag.TopRoles)
	}
	foundAntagRank1 := false
	for _, rnk := range antagPlr.Rankings {
		if rnk.Title == "Активность на рольках" && rnk.Rank == 1 {
			foundAntagRank1 = true
		}
	}
	if !foundAntagRank1 {
		t.Errorf("expected MostActiveAntag[0] %q to hold Rank #1 on Активность на рольках, got rankings: %+v", topAntag, antagPlr.Rankings)
	}

	cachedStart := time.Now()
	_, err = wrapped.GetPlayerWrapped(2026, topAntag, nil)
	cachedElapsed := time.Since(cachedStart)
	if err != nil {
		t.Fatalf("cached GetPlayerWrapped failed: %v", err)
	}
	if cachedElapsed >= 5*time.Millisecond {
		t.Errorf("expected cached GetPlayerWrapped < 5ms, took %v", cachedElapsed)
	}

	// HTTP routes via httptest
	gin.SetMode(gin.TestMode)
	router := gin.New()
	api := router.Group("/api/wrapped")
	api.GET("/years", controller.WrappedYearsAPIGET)
	api.POST("/server", controller.WrappedServerAPIPOST)
	api.POST("/omnibox", controller.WrappedOmniboxAPIPOST)
	api.POST("/player", controller.WrappedPlayerAPIPOST)

	for _, tc := range []struct {
		method string
		path   string
		body   string
	}{
		{http.MethodGet, "/api/wrapped/years", ""},
		{http.MethodPost, "/api/wrapped/server", `{"year": 2026}`},
		{http.MethodPost, "/api/wrapped/omnibox", `{"year": 2026, "q": "carl"}`},
		{http.MethodPost, "/api/wrapped/player", `{"year": 2026, "chars": ["Carl Reid"]}`},
	} {
		var req *http.Request
		if tc.method == http.MethodPost {
			req = httptest.NewRequest(tc.method, tc.path, bytes.NewBufferString(tc.body))
			req.Header.Set("Content-Type", "application/json")
		} else {
			req = httptest.NewRequest(tc.method, tc.path, nil)
		}
		rec := httptest.NewRecorder()
		router.ServeHTTP(rec, req)
		if rec.Code != http.StatusOK {
			t.Errorf("%s %s returned status %d: %s", tc.method, tc.path, rec.Code, rec.Body.String())
			continue
		}
		if !json.Valid(rec.Body.Bytes()) {
			t.Errorf("%s %s returned invalid JSON", tc.method, tc.path)
		}
	}

	// Verify WrappedGET neutral noindex context
	ctxRec := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(ctxRec)
	c.Request = httptest.NewRequest(http.MethodGet, "/wrapped?ckey=thelone", nil)
	code, tpl, data := controller.WrappedGET(c)
	if code != http.StatusOK || tpl != "wrapped.html" {
		t.Errorf("WrappedGET returned (%d, %s)", code, tpl)
	}
	if data["ogTitle"] == nil || data["ogDescription"] == nil || data["noindex"] != true || data["initialCkey"] != nil {
		t.Errorf("unexpected WrappedGET context: %+v", data)
	}

	// Regression checks for ckey-to-character matching (stolen IDs, shared names, account migration)
	hasChar := func(chars []wrapped.DiscoveredCharacter, target string) (wrapped.DiscoveredCharacter, bool) {
		for _, ch := range chars {
			if strings.EqualFold(ch.Name, target) {
				return ch, true
			}
		}
		return wrapped.DiscoveredCharacter{}, false
	}

	kDisc, err := wrapped.DiscoverPlayerCharacters(2026, "kristalniiork")
	if err != nil {
		t.Fatalf("DiscoverPlayerCharacters(2026, kristalniiork) failed: %v", err)
	}
	for _, forbidden := range []string{"Basia Belova", "Mime", "Honker", "Harry David", "Ai Shizuka", "Security Officer"} {
		if ch, found := hasChar(kDisc.Characters, forbidden); found {
			t.Errorf("kristalniiork should not own %q, got %+v", forbidden, ch)
		}
	}
	for _, expected := range []string{"John Sheets", "Lim Al-Kuds"} {
		if ch, found := hasChar(kDisc.Characters, expected); !found || !ch.SelectedByDefault {
			t.Errorf("expected kristalniiork to own & select %q in 2026, got found=%v ch=%+v", expected, found, ch)
		}
	}
	kPlr, err := wrapped.GetPlayerWrapped(2026, "kristalniiork", nil)
	if err != nil {
		t.Fatalf("GetPlayerWrapped(2026, kristalniiork) failed: %v", err)
	}
	for _, ch := range kPlr.Characters {
		if strings.EqualFold(ch, "Basia Belova") {
			t.Errorf("GetPlayerWrapped(kristalniiork) leaked Basia Belova into Characters: %+v", kPlr.Characters)
		}
	}

	bDisc, err := wrapped.DiscoverPlayerCharacters(2026, "basiandia")
	if err != nil {
		t.Fatalf("DiscoverPlayerCharacters(2026, basiandia) failed: %v", err)
	}
	if ch, found := hasChar(bDisc.Characters, "Basia Belova"); !found || !ch.SelectedByDefault {
		t.Errorf("expected basiandia to own & select Basia Belova in 2026, got found=%v ch=%+v", found, ch)
	}
	if ch, found := hasChar(bDisc.Characters, "Binah"); found {
		t.Errorf("basiandia should not own stolen-ID character Binah, got %+v", ch)
	}

	s2026, err := wrapped.DiscoverPlayerCharacters(2026, "steklianniiork")
	if err != nil {
		t.Fatalf("DiscoverPlayerCharacters(2026, steklianniiork) failed: %v", err)
	}
	if ch, found := hasChar(s2026.Characters, "Lim Al-Kuds"); found && ch.SelectedByDefault {
		t.Errorf("steklianniiork should not claim Lim Al-Kuds in 2026, got %+v", ch)
	}
	s2023, err := wrapped.DiscoverPlayerCharacters(2023, "steklianniiork")
	if err != nil {
		t.Fatalf("DiscoverPlayerCharacters(2023, steklianniiork) failed: %v", err)
	}
	if ch, found := hasChar(s2023.Characters, "Lim Al-Kuds"); !found || !ch.SelectedByDefault {
		t.Errorf("expected steklianniiork to own & select Lim Al-Kuds in 2023, got found=%v ch=%+v", found, ch)
	}

	// Regression checks for unique top-1 archetypes & player-level crew distributions (2026)
	alphaPlr, err := wrapped.GetPlayerWrapped(2026, "alphastrike9", nil)
	if err != nil {
		t.Fatalf("GetPlayerWrapped(2026, alphastrike9) failed: %v", err)
	}
	pendPlr, err := wrapped.GetPlayerWrapped(2026, "pendalf1", nil)
	if err != nil {
		t.Fatalf("GetPlayerWrapped(2026, pendalf1) failed: %v", err)
	}
	simbPlr, err := wrapped.GetPlayerWrapped(2026, "simbaka", nil)
	if err != nil {
		t.Fatalf("GetPlayerWrapped(2026, simbaka) failed: %v", err)
	}
	for _, report := range []*wrapped.PlayerWrappedResponse{alphaPlr, pendPlr, simbPlr} {
		monthly := 0
		for _, m := range report.Crew.Monthly {
			monthly += m.CrewShifts
		}
		if monthly != report.Crew.TotalShifts {
			t.Errorf("monthly shifts %d differ from yearly count %d", monthly, report.Crew.TotalShifts)
		}
	}
	if alphaPlr.Crew.TotalShifts <= pendPlr.Crew.TotalShifts {
		t.Errorf("expected alphastrike9 shifts (%d) > pendalf1 shifts (%d)", alphaPlr.Crew.TotalShifts, pendPlr.Crew.TotalShifts)
	}
	findRanking := func(rankings []wrapped.PlayerRankingItem, title string) *wrapped.PlayerRankingItem {
		for i := range rankings {
			if rankings[i].Title == title {
				return &rankings[i]
			}
		}
		return nil
	}
	alphaWork := findRanking(alphaPlr.Rankings, "Работяга года (смены)")
	if alphaWork == nil || alphaWork.Rank != 1 || !strings.Contains(alphaWork.LeaderLabel, "alphastrike9") {
		t.Errorf("expected alphastrike9 Rank #1 on Работяга года (смены) with alphastrike9 as leader, got %+v", alphaWork)
	}
	if alphaPlr.Archetype.Title != "Главный Трудоголик Сектора (#1)" {
		t.Errorf("expected alphastrike9 to hold Главный Трудоголик Сектора (#1), got %+v", alphaPlr.Archetype)
	}
	for _, other := range []struct {
		name string
		plr  *wrapped.PlayerWrappedResponse
	}{
		{"pendalf1", pendPlr},
		{"simbaka", simbPlr},
	} {
		work := findRanking(other.plr.Rankings, "Работяга года (смены)")
		if work == nil || work.Rank <= 1 {
			t.Errorf("expected %s Rank > 1 on Работяга года (смены), got %+v", other.name, work)
		} else if !strings.Contains(work.LeaderLabel, "alphastrike9") || strings.Contains(work.LeaderLabel, "Wally Tudor") {
			t.Errorf("expected %s LeaderLabel to show alphastrike9 (not Wally Tudor), got %q", other.name, work.LeaderLabel)
		}
		if other.plr.Archetype.Title == "Главный Трудоголик Сектора (#1)" {
			t.Errorf("%s should NOT hold Главный Трудоголик Сектора (#1), got %+v", other.name, other.plr.Archetype)
		}
	}

	// Custom multi-character selection without ckey must not claim #1 crown archetype
	customPlr, err := wrapped.GetPlayerWrapped(2026, "", []string{"Wally Tudor", "Carl Reid"})
	if err != nil {
		t.Fatalf("GetPlayerWrapped(2026, custom multi-char) failed: %v", err)
	}
	if customPlr.Archetype.Title == "Главный Трудоголик Сектора (#1)" {
		t.Errorf("custom multi-char selection should NOT receive Главный Трудоголик Сектора (#1), got %+v", customPlr.Archetype)
	}

	// Antag winrate leader & non-duplicate #1 archetype
	if len(srv.HallOfFame.BestWinrateCkey) >= 2 {
		wr1Name := srv.HallOfFame.BestWinrateCkey[0].Name
		wr2Name := srv.HallOfFame.BestWinrateCkey[1].Name
		wr1Plr, err := wrapped.GetPlayerWrapped(2026, wr1Name, nil)
		if err != nil {
			t.Fatalf("GetPlayerWrapped(2026, %s) failed: %v", wr1Name, err)
		}
		wr2Plr, err := wrapped.GetPlayerWrapped(2026, wr2Name, nil)
		if err != nil {
			t.Fatalf("GetPlayerWrapped(2026, %s) failed: %v", wr2Name, err)
		}
		wr1 := findRanking(wr1Plr.Rankings, "Винрейт антагониста")
		wr2 := findRanking(wr2Plr.Rankings, "Винрейт антагониста")
		if wr1 == nil || wr1.Rank != 1 {
			t.Errorf("expected BestWinrateCkey[0] %q Rank #1 on Винрейт антагониста, got %+v", wr1Name, wr1)
		}
		if wr2 == nil || wr2.Rank <= 1 {
			t.Errorf("expected BestWinrateCkey[1] %q Rank > 1 on Винрейт антагониста, got %+v", wr2Name, wr2)
		}
		if wr2Plr.Archetype.Title == "Непобедимый Агент Синдиката (#1 по винрейту)" {
			t.Errorf("BestWinrateCkey[1] %q should NOT hold #1 winrate archetype, got %+v", wr2Name, wr2Plr.Archetype)
		}
	}
}

func TestSanitizeMarkupText(t *testing.T) {
	cases := []struct {
		name string
		in   string
		want string
	}{
		{
			name: "byond font tag and nested spans",
			in:   `<font face="Verdana" color="black"><b>Приказ</b> <i>Центкома</i> №1</font>`,
			want: "Приказ Центкома №1",
		},
		{
			name: "escaped html tags and entities",
			in:   `&lt;font face=&quot;Verdana&quot;&gt;Отчёт&amp;nbsp;готов&#39;&lt;/font&gt;`,
			want: "Отчёт готов'",
		},
		{
			name: "line breaks and paragraphs",
			in:   "<p>Первая   строка</p><p>Вторая<br>Третья<br/>Четвёртая</p>",
			want: "Первая строка\nВторая\nТретья\nЧетвёртая",
		},
		{
			name: "style and script blocks removed",
			in:   `<style>body { color: red; }</style><div>Текст документа</div><script>alert(1)</script>`,
			want: "Текст документа",
		},
		{
			name: "tag-only input becomes empty",
			in:   `<font face="Verdana" color="black"><br>&nbsp;</font>`,
			want: "",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := wrapped.SanitizeMarkupText(tc.in)
			if got != tc.want {
				t.Fatalf("SanitizeMarkupText(%q) = %q, want %q", tc.in, got, tc.want)
			}
		})
	}
}

func TestCharacterDiscoveryResolution(t *testing.T) {
	// 1. ExtractCharacterName disguise & non-character filtering
	extractCases := []struct {
		raw  string
		want string
	}{
		{"Russell Young (as Cool Nigger)", "Russell Young"},
		{"Caleb Neely (as Fridge McDonald)", "Caleb Neely"},
		{"Unknown (as Kyle Mayers)", "Kyle Mayers"},
		{"Ra&#39;arsh Jar&#39;shir", "Ra'arsh Jar'shir"},
		{"Mime", ""},
		{"Security Officer", ""},
		{"Syndicate Operative", ""},
		{"Pi Scientist", ""},
		{"Eta Agent", ""},
		{"Shade", ""},
		{"Harvester (197)", ""},
	}
	for _, tc := range extractCases {
		if got := wrapped.ExtractCharacterName(tc.raw); got != tc.want {
			t.Errorf("ExtractCharacterName(%q) = %q, want %q", tc.raw, got, tc.want)
		}
	}

	makeSet := func(ids ...int32) map[int32]struct{} {
		m := make(map[int32]struct{}, len(ids))
		for _, id := range ids {
			m[id] = struct{}{}
		}
		return m
	}
	makeSrcs := func(src string, ids ...int32) map[int32]map[string]struct{} {
		m := make(map[int32]map[string]struct{}, len(ids))
		for _, id := range ids {
			m[id] = map[string]struct{}{src: {}}
		}
		return m
	}

	// 2. Stolen ID card (1 score round vs real owner's 5 rounds) -> excluded
	t.Run("stolen ID rejected by cross-table exclusivity", func(t *testing.T) {
		roundYear := map[int32]int{1: 2026, 2: 2026, 3: 2026, 4: 2026, 5: 2026, 6: 2026}
		got := wrapped.ResolveDiscoveredCharacters(
			2026, "kristalniiork",
			map[string]string{"basia belova": "Basia Belova", "john sheets": "John Sheets"},
			map[string]map[int32]struct{}{
				"basia belova": makeSet(1, 2, 3, 4, 5, 6),
				"john sheets":  makeSet(1, 2, 3),
			},
			roundYear,
			map[string]map[string]map[int32]struct{}{
				"basia belova": {
					"basiandia":     makeSet(1, 2, 3, 4, 5),
					"kristalniiork": makeSet(6),
				},
				"john sheets": {
					"kristalniiork": makeSet(1, 2, 3),
				},
			},
			map[string]map[int32]map[string]struct{}{
				"basia belova": makeSrcs("score", 6),
				"john sheets":  makeSrcs("role", 1, 2, 3),
			},
		)
		if len(got) != 1 || got[0].Name != "John Sheets" {
			t.Fatalf("expected only John Sheets, got %+v", got)
		}
	})

	// 3. Same-round self-conflict on 0-antag peaceful victim (Basia Belova + Binah in round 10) -> Binah excluded
	t.Run("same-round self-conflict drops stolen peaceful ID", func(t *testing.T) {
		roundYear := map[int32]int{1: 2026, 2: 2026, 3: 2026, 10: 2026, 11: 2026}
		got := wrapped.ResolveDiscoveredCharacters(
			2026, "basiandia",
			map[string]string{"basia belova": "Basia Belova", "binah": "Binah"},
			map[string]map[int32]struct{}{
				"basia belova": makeSet(1, 2, 3, 10),
				"binah":        makeSet(10, 11),
			},
			roundYear,
			map[string]map[string]map[int32]struct{}{
				"basia belova": {"basiandia": makeSet(1, 2, 3)},
				"binah":        {"basiandia": makeSet(10)},
			},
			map[string]map[int32]map[string]struct{}{
				"basia belova": makeSrcs("role", 1, 2, 3),
				"binah":        makeSrcs("score", 10),
			},
		)
		if len(got) != 1 || got[0].Name != "Basia Belova" {
			t.Fatalf("expected only Basia Belova after same-round conflict removal, got %+v", got)
		}
	})

	// 4. Cross-round coworker co-occurrence (3 of 10 shifts) -> excluded, while 0-cooccur peaceful alt is kept
	t.Run("cross-round co-occurrence filters coworker while keeping peaceful alt", func(t *testing.T) {
		roundYear := make(map[int32]int)
		for i := int32(1); i <= 30; i++ {
			roundYear[i] = 2026
		}
		got := wrapped.ResolveDiscoveredCharacters(
			2026, "westnow",
			map[string]string{
				"linton simmons": "Linton Simmons",
				"chaarakitaak":   "Chaarakitaak",
				"peaceful alt":   "Peaceful Alt",
			},
			map[string]map[int32]struct{}{
				"linton simmons": makeSet(1, 2, 3, 4, 5, 6),
				"chaarakitaak":   makeSet(1, 2, 3, 10, 11, 12, 13, 14, 15, 16), // 3/10 = 30% co-occur with Linton Simmons
				"peaceful alt":   makeSet(20, 21, 22, 23, 24, 25),              // 0 co-occur
			},
			roundYear,
			map[string]map[string]map[int32]struct{}{
				"linton simmons": {"westnow": makeSet(1, 2, 3, 4)},
				"chaarakitaak":   {"westnow": makeSet(10)},
				"peaceful alt":   {"westnow": makeSet(20)},
			},
			map[string]map[int32]map[string]struct{}{
				"linton simmons": makeSrcs("role", 1, 2, 3, 4),
				"chaarakitaak":   makeSrcs("score", 10),
				"peaceful alt":   makeSrcs("score", 20),
			},
		)
		if len(got) != 2 {
			t.Fatalf("expected 2 characters (Linton Simmons + Peaceful Alt), got %+v", got)
		}
		for _, ch := range got {
			if ch.Name == "Chaarakitaak" {
				t.Fatalf("Chaarakitaak should have been excluded by co-occurrence, got %+v", got)
			}
		}
	})

	// 5. Account migration across years (steklianniiork 2023 -> kristalniiork 2026)
	t.Run("account migration scoped by year", func(t *testing.T) {
		roundYear := map[int32]int{
			1: 2023, 2: 2023, 3: 2023, 4: 2023,
			10: 2026, 11: 2026, 12: 2026,
		}
		manifest := map[string]map[int32]struct{}{
			"lim al-kuds": makeSet(1, 2, 3, 4, 10, 11, 12),
		}
		owners := map[string]map[string]map[int32]struct{}{
			"lim al-kuds": {
				"steklianniiork": makeSet(1, 2, 3, 4),
				"kristalniiork":  makeSet(10, 11, 12),
			},
		}
		display := map[string]string{"lim al-kuds": "Lim Al-Kuds"}

		k2026 := wrapped.ResolveDiscoveredCharacters(2026, "kristalniiork", display, manifest, roundYear, owners,
			map[string]map[int32]map[string]struct{}{"lim al-kuds": makeSrcs("role", 10, 11, 12)})
		if len(k2026) != 1 || !k2026[0].SelectedByDefault || k2026[0].ShiftsInYear != 3 {
			t.Fatalf("expected kristalniiork to own Lim Al-Kuds in 2026, got %+v", k2026)
		}

		s2026 := wrapped.ResolveDiscoveredCharacters(2026, "steklianniiork", display, manifest, roundYear, owners,
			map[string]map[int32]map[string]struct{}{"lim al-kuds": makeSrcs("role", 1, 2, 3, 4)})
		if len(s2026) != 0 {
			t.Fatalf("expected steklianniiork NOT to own Lim Al-Kuds in 2026, got %+v", s2026)
		}

		s2023 := wrapped.ResolveDiscoveredCharacters(2023, "steklianniiork", display, manifest, roundYear, owners,
			map[string]map[int32]map[string]struct{}{"lim al-kuds": makeSrcs("role", 1, 2, 3, 4)})
		if len(s2023) != 1 || !s2023[0].SelectedByDefault || s2023[0].ShiftsInYear != 4 {
			t.Fatalf("expected steklianniiork to own Lim Al-Kuds in 2023, got %+v", s2023)
		}
	})
}

func TestCharacterBioFullFlavor(t *testing.T) {
	raw := "  " + strings.Repeat("Длинное описание персонажа с кавычками &#34;ЦК&#34; &amp; переносами.\n", 8) + "  "
	cleaned := wrapped.CleanText(raw)
	if len([]rune(cleaned)) <= 220 {
		t.Fatalf("expected test fixture to exceed 220 runes, got %d", len([]rune(cleaned)))
	}
	if strings.Contains(cleaned, "&#34;") || strings.Contains(cleaned, "&amp;") {
		t.Fatalf("expected HTML entities to be unescaped, got %q", cleaned)
	}
	if !strings.Contains(cleaned, "\n") {
		t.Fatalf("expected line breaks to be preserved, got %q", cleaned)
	}

	bio := wrapped.CharacterBio{
		SourceID:      42,
		Name:          "Test Crew",
		Species:       "Human",
		Gender:        "male",
		Age:           30,
		FlavorPreview: cleaned,
	}
	data, err := json.Marshal(bio)
	if err != nil {
		t.Fatalf("json.Marshal failed: %v", err)
	}
	var payload map[string]any
	if err := json.Unmarshal(data, &payload); err != nil {
		t.Fatalf("json.Unmarshal failed: %v", err)
	}
	got, ok := payload["flavor_preview"].(string)
	if !ok || got != cleaned {
		t.Fatalf("expected full flavor_preview in JSON (%d runes), got ok=%v len=%d", len([]rune(cleaned)), ok, len([]rune(got)))
	}
}

func TestServerFeedsReadOnlyIntegration(t *testing.T) {
	if !setupReadOnlyDB(t) {
		return
	}
	years, err := wrapped.GetAvailableYears()
	if err != nil {
		t.Fatalf("GetAvailableYears failed: %v", err)
	}
	if len(years) == 0 {
		t.Skip("no available years in DB")
	}
	year := years[0].Year
	ctx := context.Background()

	p1, err := wrapped.ServerPhrasesFeedContext(ctx, year, "audit-seed", 0, 24)
	if err != nil {
		t.Fatalf("ServerPhrasesFeedContext page 1 failed: %v", err)
	}
	if p1.NextOffset < len(p1.Items) {
		t.Fatalf("phrases NextOffset=%d < len(Items)=%d", p1.NextOffset, len(p1.Items))
	}
	if p1.HasMore {
		p2, err := wrapped.ServerPhrasesFeedContext(ctx, year, "audit-seed", p1.NextOffset, 24)
		if err != nil {
			t.Fatalf("ServerPhrasesFeedContext page 2 failed: %v", err)
		}
		seen := make(map[int32]struct{}, len(p1.Items))
		for _, it := range p1.Items {
			seen[it.SourceID] = struct{}{}
		}
		for _, it := range p2.Items {
			if _, dup := seen[it.SourceID]; dup {
				t.Fatalf("duplicate phrase SourceID %d across seeded pages", it.SourceID)
			}
		}
	}

	a1, err := wrapped.ServerAnnouncesFeedContext(ctx, year, "all", "audit-seed", 0, 24)
	if err != nil {
		t.Fatalf("ServerAnnouncesFeedContext page 1 failed: %v", err)
	}
	if a1.Total != a1.AllCount {
		t.Fatalf("announces Total=%d != AllCount=%d", a1.Total, a1.AllCount)
	}
	if a1.AllCount < a1.AnnouncesCount+a1.FaxesCount+a1.CentcommCount {
		t.Fatalf("announces AllCount=%d < sum(station=%d, fax=%d, centcomm=%d)",
			a1.AllCount, a1.AnnouncesCount, a1.FaxesCount, a1.CentcommCount)
	}
	if a1.HasMore {
		a2, err := wrapped.ServerAnnouncesFeedContext(ctx, year, "all", "audit-seed", a1.NextOffset, 24)
		if err != nil {
			t.Fatalf("ServerAnnouncesFeedContext page 2 failed: %v", err)
		}
		seen := make(map[int32]struct{}, len(a1.Items))
		for _, it := range a1.Items {
			seen[it.SourceID] = struct{}{}
		}
		for _, it := range a2.Items {
			if _, dup := seen[it.SourceID]; dup {
				t.Fatalf("duplicate announce SourceID %d across seeded pages", it.SourceID)
			}
		}
	}
	t.Logf("year=%d phrases=%d (p1=%d next=%d hasMore=%v) announces=%d (station=%d fax=%d centcomm=%d p1=%d next=%d)",
		year, p1.Total, len(p1.Items), p1.NextOffset, p1.HasMore,
		a1.AllCount, a1.AnnouncesCount, a1.FaxesCount, a1.CentcommCount, len(a1.Items), a1.NextOffset)
}
