package wrapped

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"gorm.io/driver/postgres"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
	"ssstatistics/internal/domain"
	"ssstatistics/internal/errodb"
	r "ssstatistics/internal/repository"
	"ssstatistics/internal/service/stats"
)

func TestGobSnapshotRoundTripPreservesJSONContract(t *testing.T) {
	t.Run("empty server response normalizes slices to non-nil", func(t *testing.T) {
		empty := serverSnapshotPayload{
			Data:  &ServerWrappedResponse{Year: 2026},
			Dists: &YearDistributions{},
		}
		raw, err := encodeGobGzip(empty)
		if err != nil {
			t.Fatalf("encodeGobGzip(empty) failed: %v", err)
		}
		var decoded serverSnapshotPayload
		if err := decodeGobGzip(raw, &decoded); err != nil {
			t.Fatalf("decodeGobGzip(empty) failed: %v", err)
		}
		normalizeServerWrappedResponse(decoded.Data)
		normalizeYearDistributions(decoded.Dists)

		b, err := json.Marshal(decoded.Data)
		if err != nil {
			t.Fatalf("json.Marshal(decoded.Data) failed: %v", err)
		}
		if bytes.Contains(b, []byte(`"monthly_activity":null`)) ||
			bytes.Contains(b, []byte(`"team_factions":null`)) ||
			bytes.Contains(b, []byte(`"medals":null`)) {
			t.Fatalf("expected [] instead of null in normalized JSON: %s", string(b))
		}
		if decoded.Dists.PlayerCrew == nil || decoded.Dists.PlayerCrew.JobShifts == nil || decoded.Dists.AntagRoleCounts == nil {
			t.Fatalf("expected normalized non-nil maps in YearDistributions: %+v", decoded.Dists)
		}
	})

	t.Run("populated server payload and distributions match byte-for-byte in JSON", func(t *testing.T) {
		origData := &ServerWrappedResponse{
			Year:        2026,
			GeneratedAt: "2026-12-17T00:00:00Z",
			Community: &errodb.CommunityStats{
				Monthly: []errodb.MonthlyOnline{{Month: 1, Unique: 100, Logins: 500, New: 12, Night: 30}},
				Cohorts: []errodb.PlayerCohort{{Joined: 2026, Active: 100, Logins: 500, Active5d: 40, Regular20d: 10}},
				Bans: &errodb.BanStats{
					ByType:   map[string]int{"PERMA": 2},
					ByJob:    map[string]int{"Security Officer": 1},
					RawRows:  3,
					Unbanned: 1,
					Minutes:  120,
				},
				Whitelist:     map[string]*errodb.AccessStats{"Unathi": {Granted: 5, Revoked: 1}},
				Library:       map[string]errodb.BookStats{"Fiction": {Books: 10, Chars: 5000}},
				FeaturedBooks: []errodb.LibraryBook{{ID: 1, Category: "Fiction", Title: "Book", Author: "Auth", Chars: 500}},
				RecentBooks:   []errodb.LibraryBook{},
			},
			Overview: ServerOverview{
				TotalRounds:   1200,
				LongestRound:  RecordRound{RoundID: 68000, Date: "2026-06-01", Value: 180, Label: "3 ч", SubText: "Box Station · Extended"},
				PeakCrewRound: RecordRound{RoundID: 68001, Date: "2026-06-02", Value: 75, Label: "75 чел.", SubText: "Box Station · Secret"},
			},
			MonthlyActivity: []MonthlyStat{{Month: 1, Rounds: 100, AvgCrew: 45, Peak: 70}},
			HourlyActivity:  []HourlyStat{{Hour: 18, AvgCrew: 52, Rounds: 120}},
			Servers:         []NameCount{{Name: "Alpha (2506)", Count: 1200}},
			TopMaps:         []NameCount{{Name: "Box Station", Count: 900}},
			TopModes:        []NameCount{{Name: "Secret", Count: 800}},
			Chronicles:      []ChronicleItem{},
			ChaosEconomy: ServerChaosEconomy{
				BloodiestRound:   RecordRound{RoundID: 68010, Date: "2026-06-03", Value: 40, Label: "40 погибших", SubText: "Box Station"},
				BiggestExplosion: RecordRound{RoundID: 68011, Date: "2026-06-04", Value: 5, Label: "5 / 10 / 20", SubText: "Box Station"},
			},
			Heatmap: ServerHeatmap{
				MapName:         "Box Station (Z=2)",
				DeathPoints:     []HeatPoint{{X: 120, Y: 130, Count: 15, TopRole: "Assistant"}},
				ExplosionPoints: []HeatPoint{},
				EMPPoints:       []HeatPoint{},
				Maps: []MapHeatLayer{
					{
						MapKey:               "box",
						Title:                "Box Station",
						ImageURL:             "/web/static/images/nanomap_exodus_1.png",
						DeathPoints:          []HeatPoint{{X: 120, Y: 130, Count: 15}},
						AntagDeathPoints:     []HeatPoint{},
						SecDeathPoints:       []HeatPoint{},
						ExplosionPoints:      []HeatPoint{},
						HeavyExplosionPoints: []HeatPoint{},
						EMPPoints:            []HeatPoint{},
						DeathHotspots:        []HotspotZone{{Rank: 1, X: 120, Y: 130, AreaName: "Медбей", ZoneCount: 15, PeakCount: 15, SharePct: 100}},
						AntagHotspots:        []HotspotZone{},
						SecHotspots:          []HotspotZone{},
						ExplosionHotspots:    []HotspotZone{},
						HeavyExpHotspots:     []HotspotZone{},
						EMPHotspots:          []HotspotZone{},
						Safety: MapSafetyProfile{
							TotalRounds:     900,
							SafeZones:       []SafeZone{{Rank: 1, X: 80, Y: 80, AreaName: "Сад", SurvivalPct: 99.1}},
							DeathSafeZones:  []SafeZone{},
							HazardSafeZones: []SafeZone{},
							SafestRooms:     []SafeRoomStat{{Name: "Сад", X: 80, Y: 80, SurvivalPct: 99.1}},
						},
					},
				},
				ShiftTimeline: ShiftHazardProfile{
					Available:        true,
					AvgFirstBloodMin: 30,
					Buckets:          []ShiftTimeBucket{{Label: "0–15", Deaths: 10, Explosions: 2, EMPs: 1}},
				},
			},
			Telemetry: ServerTelemetry{
				Available:      true,
				Source:         "csv",
				Radio:          RadioTelemetry{TotalRadioMsgs: 1000, Channels: []NameCount{{Name: "Common", Count: 900}}},
				Chemicals:      ChemicalTelemetry{TotalUnits: 500, TopChemicals: []NameCount{}},
				Robotics:       RoboticsTelemetry{CyborgsBorn: 10, CyborgModules: []NameCount{}, MechsBuilt: []NameCount{}},
				Lobby:          LobbyTelemetry{TopDemand: []NameCount{}, TopBanned: []NameCount{}},
				Culture:        StationCultureTelemetry{TopReligions: []NameCount{}, TopDeities: []NameCount{}, NuclearWars: []NuclearWarEvent{}},
				DeadliestRooms: []NameCount{{Name: "Bar", Count: 25}},
				Arena: ServerArenaStats{
					TotalDeaths: 50,
					TopKillers:  []NameCount{{Name: "ace", Count: 10}},
					TopVictims:  []NameCount{},
					TopKD:       []ArenaKDStat{{Ckey: "ace", Kills: 10, Deaths: 2, KD: 5.0}},
				},
			},
			AntagMeta: ServerAntagMeta{
				TotalAntagRounds: 700,
				TeamFactions:     []AntagStat{{Name: "Syndicate", Count: 200, Wins: 80, Winrate: 40}},
				SoloRoles:        []AntagStat{{Name: "Traitor", Count: 500, Wins: 250, Winrate: 50}},
				TopUplinkItems:   []PurchaseStat{{Name: "Emag", Count: 100, Wins: 60, Winrate: 60, TotalCost: 600}},
				TopLingPowers:    []PurchaseStat{},
				TopWizardSpells:  []PurchaseStat{},
				Cult:             CultSummary{TopRites: []NameCount{}, TopAspects: []NameCount{}},
				TopStealTargets:  []StealTargetStat{},
			},
			Democracy: ServerDemocracyRatings{
				ModeVotes:       []NameCount{{Name: "Secret", Count: 300}},
				CustomPolls:     []CustomPollItem{},
				Ratings:         []RatingStat{{Key: "generic_rating", Name: "Общая оценка", Avg: 4.2, Rounds: 500}},
				BestRatedModes:  []ModeRatingStat{},
				WorstRatedModes: []ModeRatingStat{},
				TopRatedRounds:  []RecordRound{},
			},
			HallOfFame: ServerHallOfFame{
				JobLeaders: []JobLeaderboard{
					{
						Title:      "Капитан",
						Department: "Командование",
						Leaders:    []JobLeader{{Rank: 1, Ckey: "ace", Character: "Ace", Shifts: 40}},
					},
				},
				Nominations: []NominationLeaderboard{
					{
						Group:   "Экипаж и дисциплина",
						Title:   "Работяга года (смены)",
						Icon:    "fa-clock-rotate-left",
						Theme:   "nt",
						Mean:    "25.0",
						Peers:   3,
						Leaders: []NominationLeader{{Rank: 1, Ckey: "ace", Character: "Ace", Value: "50 смен"}},
					},
				},
				TopWorkaholics:  []NameCount{{Name: "Ace", Count: 40}},
				TopVictims:      []NameCount{},
				TopKillers:      []NameCount{},
				BestWinrateCkey: []AntagStat{},
				MostActiveAntag: []AntagStat{},
				Species:         []NameCount{{Name: "Human", Count: 1000}},
				Departments:     []NameCount{},
				Medals:          []MedalShowcaseItem{},
				Achievements:    []MedalShowcaseItem{},
				LastPhrases: []QuoteItem{{
					SourceID: 42,
					RoundID:  68001,
					Date:     "2026-06-02",
					Author:   "Ace",
					Role:     "Assistant",
					Text:     "Спасите!",
					MapKey:   "box",
					MapName:  "Box Station",
					DeathX:   102,
					DeathY:   119,
					AreaName: "Парикмахерская",
				}},
				CentcommVerdicts: []NameCount{},
				TopCaptains:      []NameCount{},
				DeadliestJobs:    []JobDangerStat{},
				SafestJobs:       []JobDangerStat{},
			},
		}

		origDists := &YearDistributions{
			PlayerCrew: &CrewDistSet{
				CrewShifts: &RankedDist{
					ValuesDesc: []int{50, 20, 5},
					Mean:       25,
					LeaderName: "Ace",
					LeaderVal:  50,
					Podium:     []DistPodiumEntry{{Rank: 1, Name: "ace", Val: 50}, {Rank: 2, Name: "bob", Val: 20}, {Rank: 3, Name: "cat", Val: 5}},
				},
				SurvivalRate: &RankedFloatDist{
					ValuesDesc:  []float64{95.5, 80.0},
					TieValsDesc: []int{40, 20},
					Mean:        87.8,
					LeaderName:  "Ace",
					LeaderVal:   95.5,
				},
				JobShifts:  map[string]*RankedDist{"Captain": {ValuesDesc: []int{40, 10}, Mean: 25, LeaderName: "Ace", LeaderVal: 40}},
				DeptShifts: map[string]*RankedDist{"Командование": {ValuesDesc: []int{40}, Mean: 40, LeaderName: "Ace", LeaderVal: 40}},
			},
			CharCrew:             newCrewDistSet(),
			CharBestCash:         &RankedFloatDist{ValuesDesc: []float64{12000, 3000}, Mean: 7500, LeaderName: "Ace Char", LeaderVal: 12000},
			CharMostDamagedCount: &RankedDist{ValuesDesc: []int{4, 2}, Mean: 3, LeaderName: "Ace Char", LeaderVal: 4},
			CharDamageCredits:    map[string]int{"ace char": 4},
			CharAntag:            &YearDistributions{AntagRounds: &RankedDist{ValuesDesc: []int{6, 2}, LeaderVal: 6}},
			CharAwardsTotal:      &RankedDist{ValuesDesc: []int{9, 2}, Mean: 5.5, LeaderName: "Ace Char", LeaderVal: 9},
			AntagRoleCounts:      map[string]*RankedDist{"Traitor": {ValuesDesc: []int{25, 10}, Mean: 17.5, LeaderName: "ace", LeaderVal: 25}},
			ArenaKills:           &RankedDist{ValuesDesc: []int{10, 4}, Mean: 7, LeaderName: "ace", LeaderVal: 10},
		}

		wantJSON, err := json.Marshal(origData)
		if err != nil {
			t.Fatalf("json.Marshal(origData) failed: %v", err)
		}

		raw, err := encodeGobGzip(serverSnapshotPayload{Data: origData, Dists: origDists})
		if err != nil {
			t.Fatalf("encodeGobGzip failed: %v", err)
		}
		var decoded serverSnapshotPayload
		if err := decodeGobGzip(raw, &decoded); err != nil {
			t.Fatalf("decodeGobGzip failed: %v", err)
		}
		normalizeServerWrappedResponse(decoded.Data)
		normalizeYearDistributions(decoded.Dists)

		gotJSON, err := json.Marshal(decoded.Data)
		if err != nil {
			t.Fatalf("json.Marshal(decoded.Data) failed: %v", err)
		}
		if !bytes.Equal(wantJSON, gotJSON) {
			t.Fatalf("JSON mismatch after gob+gzip round-trip:\nwant: %s\ngot:  %s", string(wantJSON), string(gotJSON))
		}
		if rnk, _, _, _ := decoded.Dists.PlayerCrew.SurvivalRate.EvalFloatWithTie(95.5, 40); rnk != 1 {
			t.Fatalf("expected SurvivalRate EvalFloatWithTie rank=1 after gob round-trip, got %d", rnk)
		}
		if decoded.Dists.PlayerCrew.JobShifts["Captain"] == nil || decoded.Dists.PlayerCrew.JobShifts["Captain"].LeaderVal != 40 {
			t.Fatalf("expected JobShifts[Captain] preserved after gob round-trip")
		}
		if decoded.Dists.CharBestCash == nil || decoded.Dists.CharBestCash.LeaderName != "Ace Char" {
			t.Fatalf("expected CharBestCash preserved after gob round-trip")
		}
		if decoded.Dists.CharAntag == nil || decoded.Dists.CharAntag.AntagRounds.LeaderVal != 6 || decoded.Dists.CharDamageCredits["ace char"] != 4 {
			t.Fatal("missing character role or credit data after restore")
		}
		if decoded.Dists.CharMostDamagedCount == nil || decoded.Dists.CharMostDamagedCount.LeaderName != "Ace Char" {
			t.Fatalf("expected CharMostDamagedCount preserved after gob round-trip")
		}
		if decoded.Dists.CharAwardsTotal == nil || decoded.Dists.CharAwardsTotal.LeaderName != "Ace Char" {
			t.Fatalf("expected CharAwardsTotal preserved after gob round-trip")
		}
		if len(decoded.Data.HallOfFame.Nominations) != 1 || decoded.Data.HallOfFame.Nominations[0].Leaders[0].Ckey != "ace" || decoded.Data.HallOfFame.Nominations[0].Leaders[0].Character != "Ace" {
			t.Fatalf("expected Nominations preserved after gob round-trip: %+v", decoded.Data.HallOfFame.Nominations)
		}
		if len(decoded.Dists.PlayerCrew.CrewShifts.Podium) != 3 || decoded.Dists.PlayerCrew.CrewShifts.Podium[0].Name != "ace" {
			t.Fatalf("expected Podium preserved after gob round-trip: %+v", decoded.Dists.PlayerCrew.CrewShifts.Podium)
		}
	})

	t.Run("erro bundle round-trip preserves arena and room maps", func(t *testing.T) {
		bundle := &ErroYearBundle{
			Telemetry: ServerTelemetry{
				Available: true,
				Source:    "csv",
				Arena: ServerArenaStats{
					TotalKills: 10,
					TopKillers: []NameCount{{Name: "ace", Count: 10}},
				},
			},
			CharDeathRooms: map[string]map[string]int{"john sheets": {"Medbay": 3}},
			ArenaPlayers: map[string]*arenaPlayerAgg{
				"ace": {Kills: 10, Deaths: 2, Nemesis: map[string]int{"bob": 2}, Victims: map[string]int{"bob": 10}},
			},
			ArenaKillsDist: &RankedDist{ValuesDesc: []int{10}, Mean: 10, LeaderName: "ace", LeaderVal: 10},
			MapRooms: map[string][]ErroRoomAgg{
				"Box Station": {{RawName: "Medbay", MapName: "Box Station", TotalDeaths: 12, DeathRounds: 10, RoundIDs: []int32{1, 2}}},
			},
			MapRoomCoords: map[string][]ErroCoordLabel{
				"Box Station": {{X: 120, Y: 130, Room: "Medbay"}},
			},
		}
		raw, err := encodeGobGzip(bundle)
		if err != nil {
			t.Fatalf("encodeGobGzip(bundle) failed: %v", err)
		}
		var decoded ErroYearBundle
		if err := decodeGobGzip(raw, &decoded); err != nil {
			t.Fatalf("decodeGobGzip(bundle) failed: %v", err)
		}
		normalizeErroYearBundle(&decoded)

		if decoded.ArenaPlayers["ace"] == nil || decoded.ArenaPlayers["ace"].Kills != 10 || decoded.ArenaPlayers["ace"].Victims["bob"] != 10 {
			t.Fatalf("unexpected decoded ArenaPlayers: %+v", decoded.ArenaPlayers)
		}
		if len(decoded.MapRooms["Box Station"]) != 1 || decoded.MapRoomCoords["Box Station"][0].Room != "Medbay" {
			t.Fatalf("unexpected decoded MapRooms/Coords: %+v / %+v", decoded.MapRooms, decoded.MapRoomCoords)
		}
	})
}

func TestFlightGroupDeduplicatesConcurrentCalls(t *testing.T) {
	var fg flightGroup[string, int]
	var calls atomic.Int32
	gate := make(chan struct{})
	const workers = 10

	var wg sync.WaitGroup
	wg.Add(workers)
	results := make([]int, workers)
	errs := make([]error, workers)

	for i := 0; i < workers; i++ {
		idx := i
		go func() {
			defer wg.Done()
			v, err, _ := fg.Do("2026", func() (int, error) {
				calls.Add(1)
				<-gate
				return 42, nil
			})
			results[idx] = v
			errs[idx] = err
		}()
	}

	// Wait for the first caller to enter fn and give the remaining goroutines
	// time to attach to the in-flight call before unblocking it.
	for calls.Load() == 0 {
		time.Sleep(time.Millisecond)
	}
	time.Sleep(25 * time.Millisecond)
	close(gate)
	wg.Wait()

	if got := calls.Load(); got != 1 {
		t.Fatalf("expected fn to run once for concurrent callers, ran %d times", got)
	}
	for i := 0; i < workers; i++ {
		if errs[i] != nil || results[i] != 42 {
			t.Fatalf("worker %d got (%d, %v), want (42, nil)", i, results[i], errs[i])
		}
	}

	// Verify key is cleared after error and after panic
	wantErr := errors.New("boom")
	_, gotErr, _ := fg.Do("err-key", func() (int, error) {
		return 0, wantErr
	})
	if !errors.Is(gotErr, wantErr) {
		t.Fatalf("expected boom error, got %v", gotErr)
	}
	v, err, _ := fg.Do("err-key", func() (int, error) {
		return 7, nil
	})
	if err != nil || v != 7 {
		t.Fatalf("expected recovery after error, got (%d, %v)", v, err)
	}

	func() {
		defer func() { _ = recover() }()
		_, _, _ = fg.Do("panic-key", func() (int, error) {
			panic("unexpected")
		})
	}()
	v, err, _ = fg.Do("panic-key", func() (int, error) {
		return 9, nil
	})
	if err != nil || v != 9 {
		t.Fatalf("expected recovery after panic, got (%d, %v)", v, err)
	}
}

func TestPersistentSnapshotIntegration(t *testing.T) {
	host := os.Getenv("POSTGRES_HOST")
	if host == "" {
		t.Skip("POSTGRES_HOST not set, skipping persistent snapshot integration test")
	}
	getEnv := func(k, def string) string {
		if v, ok := os.LookupEnv(k); ok && v != "" {
			return v
		}
		return def
	}
	dsn := fmt.Sprintf(
		"host=%s user=%s password=%s dbname=%s port=%s sslmode=disable connect_timeout=10",
		host,
		getEnv("POSTGRES_USER", "postgres"),
		getEnv("POSTGRES_PASSWORD", "postgres"),
		getEnv("POSTGRES_DB", "ssstatistics"),
		getEnv("POSTGRES_PORT", "5432"),
	)
	db, err := gorm.Open(postgres.Open(dsn), &gorm.Config{
		Logger: logger.Default.LogMode(logger.Silent),
	})
	if err != nil {
		t.Skipf("database unreachable (%v), skipping", err)
	}
	sqlDB, err := db.DB()
	if err != nil {
		t.Fatalf("db.DB() failed: %v", err)
	}
	defer sqlDB.Close()

	var isReadOnly string
	if err := db.Raw("SHOW transaction_read_only").Scan(&isReadOnly).Error; err == nil && isReadOnly == "on" {
		t.Skip("database is read-only, skipping persistent snapshot round-trip")
	}

	if len(stats.StationPositions) == 0 {
		stats.PopulatePositions()
	}

	tx := db.Begin()
	if tx.Error != nil {
		t.Fatalf("db.Begin() failed: %v", tx.Error)
	}
	origDB := r.Database
	r.Database = tx
	defer func() {
		ClearErroCache()
		r.Database = origDB
		tx.Rollback()
	}()

	const year = 2026
	if err := tx.Exec("DELETE FROM wrapped_snapshots WHERE year = ?", year).Error; err != nil {
		t.Skipf("wrapped_snapshots unavailable (%v), skipping", err)
	}
	ClearErroCache()

	tCold := time.Now()
	coldResp, err := GetServerWrapped(year)
	coldDur := time.Since(tCold)
	if err != nil {
		t.Fatalf("cold GetServerWrapped(%d) failed: %v", year, err)
	}
	coldJSON, err := json.Marshal(coldResp)
	if err != nil {
		t.Fatalf("json.Marshal(coldResp) failed: %v", err)
	}

	var srvPayloadLen int
	if err := tx.Raw("SELECT octet_length(payload) FROM wrapped_snapshots WHERE kind = ? AND year = ?", snapshotKindServer, year).Scan(&srvPayloadLen).Error; err != nil || srvPayloadLen <= 0 {
		t.Fatalf("expected non-empty persisted server snapshot in wrapped_snapshots, len=%d err=%v", srvPayloadLen, err)
	}

	// Simulate process restart by clearing all RAM caches while keeping wrapped_snapshots in DB.
	ClearErroCache()

	tSnap := time.Now()
	snapResp, err := GetServerWrapped(year)
	snapDur := time.Since(tSnap)
	if err != nil {
		t.Fatalf("snapshot GetServerWrapped(%d) failed: %v", year, err)
	}
	snapJSON, err := json.Marshal(snapResp)
	if err != nil {
		t.Fatalf("json.Marshal(snapResp) failed: %v", err)
	}
	if !bytes.Equal(coldJSON, snapJSON) {
		t.Fatalf("snapshot JSON response differs from freshly computed response (len cold=%d snap=%d)", len(coldJSON), len(snapJSON))
	}

	if dists := GetYearDistributions(year); dists == nil || dists.PlayerCrew == nil || dists.PlayerCrew.CrewShifts == nil {
		t.Fatalf("expected YearDistributions loaded from snapshot")
	}

	t.Logf("cold=%v, snapshot_reload=%v, server_gob_gzip_bytes=%d", coldDur.Round(time.Millisecond), snapDur.Round(time.Millisecond), srvPayloadLen)
}

func TestShouldRefreshErroMySQLMonthlyPolicy(t *testing.T) {
	if erroMySQLRefreshTTL != 30*24*time.Hour {
		t.Fatalf("expected erroMySQLRefreshTTL = 30 days, got %v", erroMySQLRefreshTTL)
	}

	now := time.Date(2026, 12, 17, 12, 0, 0, 0, time.UTC)
	curYear := now.Year()

	cases := []struct {
		name      string
		tag       string
		year      int
		updatedAt time.Time
		want      bool
	}{
		{
			name:      "mysql current year within 10 days does not refresh",
			tag:       "mysql",
			year:      curYear,
			updatedAt: now.Add(-10 * 24 * time.Hour),
			want:      false,
		},
		{
			name:      "mysql current year at 29 days does not refresh",
			tag:       "mysql",
			year:      curYear,
			updatedAt: now.Add(-29 * 24 * time.Hour),
			want:      false,
		},
		{
			name:      "mysql current year at 30 days refreshes",
			tag:       "mysql",
			year:      curYear,
			updatedAt: now.Add(-30 * 24 * time.Hour),
			want:      true,
		},
		{
			name:      "mysql closed past year never refreshes after 60 days",
			tag:       "mysql",
			year:      curYear - 1,
			updatedAt: now.Add(-60 * 24 * time.Hour),
			want:      false,
		},
		{
			name:      "csv source never triggers mysql TTL refresh",
			tag:       "csv:deadbeef",
			year:      curYear,
			updatedAt: now.Add(-60 * 24 * time.Hour),
			want:      false,
		},
		{
			name:      "zero updatedAt does not trigger refresh",
			tag:       "mysql",
			year:      curYear,
			updatedAt: time.Time{},
			want:      false,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := shouldRefreshErroMySQL(tc.tag, tc.year, tc.updatedAt, now); got != tc.want {
				t.Fatalf("shouldRefreshErroMySQL(%q, %d, %v, %v) = %v, want %v", tc.tag, tc.year, tc.updatedAt, now, got, tc.want)
			}
		})
	}
}

func TestNormalizeCommunityCleansLibraryText(t *testing.T) {
	dirtyBooks := func() []errodb.LibraryBook {
		return []errodb.LibraryBook{
			{ID: 1, Category: "Non-Fiction", Title: "Рубаи Часть 1", Author: "Омар Хай&#1103;м", Chars: 500},
			{ID: 2, Category: "Fiction", Title: "Си&#255;ние", Author: "Си&amp;#xFF;й<br>Автор", Chars: 400},
			{ID: 3, Category: "Fiction", Title: "  <br>  ", Author: "Пустой", Chars: 100},
		}
	}

	srv := &ServerWrappedResponse{
		Community: &errodb.CommunityStats{
			Bans:          nil,
			FeaturedBooks: dirtyBooks(),
			RecentBooks:   dirtyBooks(),
		},
	}
	normalizeServerWrappedResponse(srv)

	bundle := &ErroYearBundle{
		Community: errodb.CommunityStats{
			Bans:          nil,
			FeaturedBooks: dirtyBooks(),
			RecentBooks:   dirtyBooks(),
		},
	}
	normalizeErroYearBundle(bundle)

	for name, comm := range map[string]*errodb.CommunityStats{
		"server": srv.Community,
		"erro":   &bundle.Community,
	} {
		for field, books := range map[string][]errodb.LibraryBook{
			"featured": comm.FeaturedBooks,
			"recent":   comm.RecentBooks,
		} {
			if len(books) != 2 {
				t.Fatalf("%s %s: expected 2 books after dropping blank title, got %+v", name, field, books)
			}
			if books[0].Title != "Рубаи Часть 1" || books[0].Author != "Омар Хайям" {
				t.Fatalf("%s %s book 0 mismatch: %+v", name, field, books[0])
			}
			if books[1].Title != "Сияние" || books[1].Author != "Сияй Автор" {
				t.Fatalf("%s %s book 1 mismatch: %+v", name, field, books[1])
			}
		}
	}
}

func TestArchivedStationLists(t *testing.T) {
	raw, err := encodeGobGzip(ErroYearBundle{Telemetry: ServerTelemetry{
		Available: true, Chemicals: ChemicalTelemetry{TopChemicals: []NameCount{{Name: "Tea", Count: 10}}},
		Lobby: LobbyTelemetry{TopDemand: []NameCount{{Name: "Mime", Count: 2}}, TopBanned: []NameCount{{Name: "Mime", Count: 1}}},
	}})
	if err != nil {
		t.Fatal(err)
	}
	snap := domain.WrappedSnapshot{Kind: snapshotKindErro, Year: 2026, SchemaVersion: 3, SourceTag: "csv:example", UpdatedAt: time.Date(2026, 12, 19, 0, 0, 0, 0, time.UTC), Payload: raw}
	got := archivedStationLists(2026, &snap)
	if got.ArchivedAt != "2026-12-19" || got.Available || len(got.Chemicals.TopChemicals) != 1 || len(got.Lobby.TopDemand) != 1 || len(got.Lobby.TopBanned) != 0 {
		t.Fatal("expected only dated public lists")
	}
	if archivedStationLists(2025, &snap).ArchivedAt != "" {
		t.Fatal("wrong year")
	}
	snap.SchemaVersion = 99
	if archivedStationLists(2026, &snap).ArchivedAt != "" {
		t.Fatal("unknown schema")
	}
	snap.SchemaVersion = 3
	snap.SourceTag = "mysql"
	if archivedStationLists(2026, &snap).ArchivedAt != "" {
		t.Fatal("not a CSV archive")
	}
}

func TestAttachQuoteLocationAndEnrichAreas(t *testing.T) {
	t.Run("valid Z=2 inside main hull including snowy alias", func(t *testing.T) {
		q := QuoteItem{Text: "Ай!"}
		attachQuoteLocation(&q, lastWordRow{MapName: "Box Station (Snowy)", X: 102, Y: 119, Z: 2})
		if q.MapKey != "box" || q.MapName != "Box Station" {
			t.Fatalf("unexpected map metadata: %+v", q)
		}
		if q.DeathX != 102 || q.DeathY != 119 {
			t.Fatalf("unexpected death coords: %+v", q)
		}
		if q.AreaName != "Парикмахерская" {
			t.Fatalf("expected Парикмахерская, got %q", q.AreaName)
		}
	})

	t.Run("skips non-Z2, out-of-hull, out-of-bounds, and unsupported maps", func(t *testing.T) {
		cases := []struct {
			name string
			row  lastWordRow
		}{
			{"wrong z", lastWordRow{MapName: "Box Station", X: 102, Y: 119, Z: 1}},
			{"z=3", lastWordRow{MapName: "Box Station", X: 102, Y: 119, Z: 3}},
			{"deep space outside hull", lastWordRow{MapName: "Box Station", X: 1, Y: 1, Z: 2}},
			{"out of bounds", lastWordRow{MapName: "Box Station", X: 0, Y: 119, Z: 2}},
			{"unsupported map", lastWordRow{MapName: "Delta Station", X: 102, Y: 119, Z: 2}},
		}
		for _, tc := range cases {
			t.Run(tc.name, func(t *testing.T) {
				q := QuoteItem{Text: "Хм"}
				attachQuoteLocation(&q, tc.row)
				if q.MapKey != "" || q.MapName != "" || q.DeathX != 0 || q.DeathY != 0 || q.AreaName != "" {
					t.Fatalf("expected no map metadata for %s, got %+v", tc.name, q)
				}
			})
		}
	})

	t.Run("enrichLastPhraseAreas overrides from ERRO coords only for mapped quotes", func(t *testing.T) {
		phrases := []QuoteItem{
			{Text: "Mapped", MapKey: "box", MapName: "Box Station", DeathX: 161, DeathY: 96, AreaName: "Fallback"},
			{Text: "Unmapped"},
		}
		eb := &ErroYearBundle{
			MapRoomCoords: map[string][]ErroCoordLabel{
				"Box Station": {{X: 161, Y: 96, Room: "Psych Room"}},
			},
		}
		enrichLastPhraseAreas(phrases, eb)
		if phrases[0].AreaName != "Кабинет психиатра" {
			t.Fatalf("expected ERRO override Кабинет психиатра, got %q", phrases[0].AreaName)
		}
		if phrases[1].AreaName != "" || phrases[1].MapKey != "" {
			t.Fatalf("unmapped quote should stay untouched: %+v", phrases[1])
		}
	})
}
