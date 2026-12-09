package wrapped

import (
	"fmt"
	"math"
	"sort"
	"strings"
	"sync"
	"time"

	r "ssstatistics/internal/repository"
	"ssstatistics/internal/service/stats"
)

const serverCacheTTL = 30 * time.Minute

// RankedDist holds a descending-sorted integer distribution plus peer summary metrics.
type RankedDist struct {
	ValuesDesc []int
	Mean       float64
	LeaderName string
	LeaderVal  int
}

// EvalInt computes (rank, totalPeers, topPct, beatPct) for val against a descending integer distribution.
func (d *RankedDist) EvalInt(val int) (rank, total, topPct, beatPct int) {
	if d == nil || len(d.ValuesDesc) == 0 || val <= 0 {
		return 0, 0, 100, 0
	}
	n := len(d.ValuesDesc)
	strictlyGreater := sort.Search(n, func(i int) bool { return d.ValuesDesc[i] <= val })
	rank = strictlyGreater + 1
	total = n
	if rank > total {
		total = rank
	}
	topPct = int(math.Ceil(float64(rank) * 100.0 / float64(total)))
	if topPct < 1 {
		topPct = 1
	} else if topPct > 100 {
		topPct = 100
	}

	firstLess := sort.Search(n, func(i int) bool { return d.ValuesDesc[i] < val })
	strictlyLess := n - firstLess
	denom := n - 1
	if denom < 1 {
		denom = 1
	}
	beatPct = (strictlyLess * 100) / denom
	if beatPct < 0 {
		beatPct = 0
	}
	if beatPct >= 100 && !(rank == 1 && firstLess == 1) {
		beatPct = 99
	}
	if beatPct > 100 {
		beatPct = 100
	}
	return rank, total, topPct, beatPct
}

// RankedFloatDist holds a descending-sorted float64 distribution plus peer summary metrics.
type RankedFloatDist struct {
	ValuesDesc []float64
	Mean       float64
	LeaderName string
	LeaderVal  float64
}

// EvalFloat computes (rank, totalPeers, topPct, beatPct) for val against a descending float64 distribution.
func (d *RankedFloatDist) EvalFloat(val float64) (rank, total, topPct, beatPct int) {
	if d == nil || len(d.ValuesDesc) == 0 || val <= 0 {
		return 0, 0, 100, 0
	}
	const eps = 1e-6
	n := len(d.ValuesDesc)
	strictlyGreater := sort.Search(n, func(i int) bool { return d.ValuesDesc[i] <= val+eps })
	rank = strictlyGreater + 1
	total = n
	if rank > total {
		total = rank
	}
	topPct = int(math.Ceil(float64(rank) * 100.0 / float64(total)))
	if topPct < 1 {
		topPct = 1
	} else if topPct > 100 {
		topPct = 100
	}

	firstLess := sort.Search(n, func(i int) bool { return d.ValuesDesc[i] < val-eps })
	strictlyLess := n - firstLess
	denom := n - 1
	if denom < 1 {
		denom = 1
	}
	beatPct = (strictlyLess * 100) / denom
	if beatPct < 0 {
		beatPct = 0
	}
	if beatPct >= 100 && !(rank == 1 && firstLess == 1) {
		beatPct = 99
	}
	if beatPct > 100 {
		beatPct = 100
	}
	return rank, total, topPct, beatPct
}

// YearDistributions holds cached peer distributions used for rankings, percentiles, and benchmarks.
type YearDistributions struct {
	CrewShifts         *RankedDist
	ActiveDays         *RankedDist
	UniqueJobs         *RankedDist
	JobShifts          map[string]*RankedDist
	DeptShifts         map[string]*RankedDist
	CaptainFinishes    *RankedDist
	Kills              *RankedDist
	Deaths             *RankedDist
	SurvivalRate       *RankedFloatDist
	StayedUntilEndRate *RankedFloatDist
	CryoCount          *RankedDist
	TargetedCount      *RankedDist
	CommsTotal         *RankedDist
	FaxesSent          *RankedDist
	BestCash           *RankedFloatDist
	WorstDamage        *RankedDist
	AwardsTotal        *RankedDist

	AntagRounds     *RankedDist
	AntagWinrate    *RankedFloatDist
	AntagRoleCounts map[string]*RankedDist
	TCSpent         *RankedDist
	ObjectivesDone  *RankedDist
	LingVictims     *RankedDist
	YearMMRDelta    *RankedDist
	MMRGlobal       *RankedDist
	ArenaKills      *RankedDist
	ArenaDeaths     *RankedDist
}

type cachedServerWrapped struct {
	data      *ServerWrappedResponse
	dists     *YearDistributions
	expiresAt time.Time
}

var (
	serverCacheMu sync.RWMutex
	serverCache   = make(map[int]cachedServerWrapped)

	yearsCacheMu    sync.RWMutex
	yearsCache      []YearOption
	yearsCacheUntil time.Time
)

// GetAvailableYears returns all calendar years present in roots ordered newest first (cached).
func GetAvailableYears() ([]YearOption, error) {
	yearsCacheMu.RLock()
	if len(yearsCache) > 0 && time.Now().Before(yearsCacheUntil) {
		out := append([]YearOption(nil), yearsCache...)
		yearsCacheMu.RUnlock()
		return out, nil
	}
	yearsCacheMu.RUnlock()

	if r.Database == nil {
		return nil, fmt.Errorf("database not initialized")
	}

	var years []YearOption
	err := r.Database.Raw(`
		SELECT EXTRACT(YEAR FROM date)::int AS year, COUNT(*)::int AS rounds
		FROM roots
		GROUP BY year
		ORDER BY year DESC;
	`).Scan(&years).Error
	if err != nil {
		return nil, err
	}

	yearsCacheMu.Lock()
	yearsCache = years
	yearsCacheUntil = time.Now().Add(serverCacheTTL)
	yearsCacheMu.Unlock()

	return append([]YearOption(nil), years...), nil
}

// DefaultYear returns the newest year available in roots, falling back to the current calendar year.
func DefaultYear() int {
	years, err := GetAvailableYears()
	if err == nil && len(years) > 0 {
		return years[0].Year
	}
	return time.Now().Year()
}

// ComputeTopPercent returns the "Top X%" rank (1..100, lower is better) for val against a sorted ascending slice.
func ComputeTopPercent(val int, sortedAsc []int) int {
	n := len(sortedAsc)
	if n == 0 {
		return 100
	}
	idx := sort.SearchInts(sortedAsc, val)
	// Count items strictly less than val, or count <= val for inclusive rank
	belowOrEq := idx
	for belowOrEq < n && sortedAsc[belowOrEq] <= val {
		belowOrEq++
	}
	rankPct := (belowOrEq * 100) / n
	topPct := 100 - rankPct
	if topPct < 1 {
		topPct = 1
	}
	if topPct > 100 {
		topPct = 100
	}
	return topPct
}

// GetYearDistributions returns cached percentile distributions for the given year.
func GetYearDistributions(year int) *YearDistributions {
	serverCacheMu.RLock()
	if entry, ok := serverCache[year]; ok && time.Now().Before(entry.expiresAt) && entry.dists != nil {
		d := entry.dists
		serverCacheMu.RUnlock()
		return d
	}
	serverCacheMu.RUnlock()

	_, _ = GetServerWrapped(year)

	serverCacheMu.RLock()
	defer serverCacheMu.RUnlock()
	if entry, ok := serverCache[year]; ok {
		return entry.dists
	}
	return nil
}

// GetServerWrapped returns aggregated server-wide statistics for a given calendar year.
func GetServerWrapped(year int) (*ServerWrappedResponse, error) {
	serverCacheMu.RLock()
	if entry, ok := serverCache[year]; ok && time.Now().Before(entry.expiresAt) {
		serverCacheMu.RUnlock()
		return entry.data, nil
	}
	serverCacheMu.RUnlock()

	dateFrom, dateTo, nextYear := YearDateRange(year)
	resp := &ServerWrappedResponse{
		Year:        year,
		GeneratedAt: time.Now().UTC().Format(time.RFC3339),
	}
	dists := &YearDistributions{
		JobShifts:       make(map[string]*RankedDist),
		DeptShifts:      make(map[string]*RankedDist),
		AntagRoleCounts: make(map[string]*RankedDist),
	}

	if err := fillServerOverviewAndChaos(resp, year, dateFrom, dateTo); err != nil {
		return nil, err
	}
	erroBundle := GetErroYearBundle(year)
	fillServerDistributions(resp, dateFrom, dateTo, nextYear)
	fillServerHeatmap(resp, dateFrom, dateTo, erroBundle)
	fillServerAntagMeta(resp, dateFrom, dateTo)
	fillServerDemocracy(resp, dateFrom, dateTo)
	fillServerHallOfFame(resp, year, dateFrom, dateTo)
	fillPercentileDistributions(year, dateFrom, dateTo, dists)
	if erroBundle != nil && erroBundle.Telemetry.Available {
		resp.Telemetry = erroBundle.Telemetry
		dists.ArenaKills = erroBundle.ArenaKillsDist
		dists.ArenaDeaths = erroBundle.ArenaDeathsDist
	}

	serverCacheMu.Lock()
	serverCache[year] = cachedServerWrapped{
		data:      resp,
		dists:     dists,
		expiresAt: time.Now().Add(serverCacheTTL),
	}
	serverCacheMu.Unlock()

	return resp, nil
}

func fillServerOverviewAndChaos(resp *ServerWrappedResponse, year int, dateFrom, dateTo string) error {
	var agg struct {
		TotalRounds        int
		TotalMinutes       int64
		CrewTotal          int64
		AvgCrew            int
		CrewSurvived       int64
		CrewEscaped        int64
		PeakCrew           int
		NukedCount         int
		OreMined           int64
		StuffShipped       int64
		StuffHarvested     int64
		ResearchDone       int64
		FoodEaten          int64
		MealsCooked        int64
		MessUncleaned      int64
		PowerLossEvents    int64
		EventsEndured      int64
		ClownAbuse         int64
		ClownAbuseMax      int64
		AnomaliesDestroyed int64
		OpsKilled          int64
		DeadCommand        int64
		RoundsWithCaptain  int
		UniqueCommits      int
		UniqueTestMerges   int
	}

	err := r.Database.Raw(`
		WITH dedup_scores AS (
			SELECT DISTINCT ON (root_id) *
			FROM scores
			ORDER BY root_id, id DESC
		)
		SELECT
			COUNT(r.round_id)::int AS total_rounds,
			COALESCE(SUM(CASE WHEN r.duration ~ '^\d+:\d+$' THEN split_part(r.duration, ':', 1)::int * 60 + split_part(r.duration, ':', 2)::int ELSE 0 END), 0)::bigint AS total_minutes,
			COALESCE(SUM(s.crew_total), 0)::bigint AS crew_total,
			COALESCE(ROUND(AVG(s.crew_total) FILTER (WHERE s.crew_total > 0)), 0)::int AS avg_crew,
			COALESCE(SUM(s.crew_survived), 0)::bigint AS crew_survived,
			COALESCE(SUM(s.crew_escaped), 0)::bigint AS crew_escaped,
			COALESCE(MAX(s.crew_total), 0)::int AS peak_crew,
			COALESCE(SUM(CASE WHEN s.nuked > 0 THEN 1 ELSE 0 END), 0)::int AS nuked_count,
			COALESCE(SUM(s.oremined), 0)::bigint AS ore_mined,
			COALESCE(SUM(s.stuffshipped), 0)::bigint AS stuff_shipped,
			COALESCE(SUM(s.stuffharvested), 0)::bigint AS stuff_harvested,
			COALESCE(SUM(s.researchdone), 0)::bigint AS research_done,
			COALESCE(SUM(s.foodeaten), 0)::bigint AS food_eaten,
			COALESCE(SUM(s.meals), 0)::bigint AS meals_cooked,
			COALESCE(SUM(s.mess), 0)::bigint AS mess_uncleaned,
			COALESCE(SUM(s.powerloss), 0)::bigint AS power_loss_events,
			COALESCE(SUM(s.eventsendured), 0)::bigint AS events_endured,
			COALESCE(SUM(s.clownabuse), 0)::bigint AS clown_abuse,
			COALESCE(MAX(s.clownabuse), 0)::bigint AS clown_abuse_max,
			COALESCE(SUM(s.destranomaly), 0)::bigint AS anomalies_destroyed,
			COALESCE(SUM(s.opkilled) FILTER (WHERE r.mode ILIKE '%nuke%' OR r.mode ILIKE '%nuclear%' OR EXISTS (SELECT 1 FROM factions f WHERE f.root_id = r.round_id AND f.faction_name = 'Syndicate Operatives')), 0)::bigint AS ops_killed,
			COALESCE(SUM(s.deadcommand), 0)::bigint AS dead_command,
			COUNT(r.round_id) FILTER (WHERE cardinality(s.captain) > 0)::int AS rounds_with_captain,
			COUNT(DISTINCT NULLIF(r.base_commit_sha, ''))::int AS unique_commits,
			COUNT(DISTINCT NULLIF(r.test_merges, ''))::int AS unique_test_merges
		FROM roots r
		LEFT JOIN dedup_scores s ON s.root_id = r.round_id
		WHERE r.date BETWEEN ? AND ?;
	`, dateFrom, dateTo).Scan(&agg).Error
	if err != nil {
		return err
	}

	resp.Overview.TotalRounds = agg.TotalRounds
	resp.Overview.TotalHours = int(agg.TotalMinutes / 60)
	if agg.TotalRounds > 0 {
		resp.Overview.AvgDurationMin = int(agg.TotalMinutes / int64(agg.TotalRounds))
	}
	resp.Overview.AvgCrewPerRound = agg.AvgCrew
	resp.Overview.TotalCrewEntries = int(agg.CrewTotal)
	resp.Overview.PeakCrew = agg.PeakCrew
	resp.Overview.SurvivalRate = roundPct(int(agg.CrewSurvived), int(agg.CrewTotal))
	resp.Overview.EscapeRate = roundPct(int(agg.CrewEscaped), int(agg.CrewTotal))

	resp.ChaosEconomy.NukedCount = agg.NukedCount
	resp.ChaosEconomy.OreMined = agg.OreMined
	resp.ChaosEconomy.StuffShipped = agg.StuffShipped
	resp.ChaosEconomy.StuffHarvested = agg.StuffHarvested
	resp.ChaosEconomy.ResearchDone = agg.ResearchDone
	resp.ChaosEconomy.FoodEaten = agg.FoodEaten
	resp.ChaosEconomy.MealsCooked = agg.MealsCooked
	resp.ChaosEconomy.MessUncleaned = agg.MessUncleaned
	resp.ChaosEconomy.PowerLossEvents = agg.PowerLossEvents
	resp.ChaosEconomy.EventsEndured = agg.EventsEndured
	resp.ChaosEconomy.ClownAbuse = agg.ClownAbuse
	resp.ChaosEconomy.ClownAbuseMax = agg.ClownAbuseMax
	resp.ChaosEconomy.AnomaliesDestroyed = agg.AnomaliesDestroyed
	resp.ChaosEconomy.OpsKilled = agg.OpsKilled
	resp.ChaosEconomy.DeadCommand = agg.DeadCommand
	resp.ChaosEconomy.RoundsWithCaptain = agg.RoundsWithCaptain
	resp.ChaosEconomy.CaptainlessPct = roundPct(agg.TotalRounds-agg.RoundsWithCaptain, agg.TotalRounds)
	resp.ChaosEconomy.UniqueCommits = agg.UniqueCommits
	resp.ChaosEconomy.UniqueTestMerges = agg.UniqueTestMerges

	// Year-over-Year comparison with previous calendar year
	prevFrom, prevTo, _ := YearDateRange(year - 1)
	var prevAgg struct {
		TotalRounds int
		AvgCrew     int
	}
	r.Database.Raw(`
		WITH dedup_scores AS (
			SELECT DISTINCT ON (root_id) root_id, crew_total
			FROM scores
			ORDER BY root_id, id DESC
		)
		SELECT COUNT(r.round_id)::int AS total_rounds,
		       COALESCE(ROUND(AVG(s.crew_total) FILTER (WHERE s.crew_total > 0)), 0)::int AS avg_crew
		FROM roots r
		LEFT JOIN dedup_scores s ON s.root_id = r.round_id
		WHERE r.date BETWEEN ? AND ?;
	`, prevFrom, prevTo).Scan(&prevAgg)
	if prevAgg.TotalRounds > 0 {
		prevAvg := prevAgg.AvgCrew
		resp.Overview.HasPrevYear = true
		resp.Overview.PrevYear = year - 1
		resp.Overview.PrevYearRounds = prevAgg.TotalRounds
		resp.Overview.RoundsDeltaPct = signedDeltaPct(agg.TotalRounds, prevAgg.TotalRounds)
		resp.Overview.PrevYearAvgCrew = prevAvg
		resp.Overview.AvgCrewDeltaPct = signedDeltaPct(resp.Overview.AvgCrewPerRound, prevAvg)
	}

	// Unique crew character names & unique antagonist ckeys
	crewPos := CrewPositions()
	r.Database.Raw(`
		SELECT COUNT(DISTINCT replace(replace(lower(m.name), '&#39;', ''''), '&#34;', '"'))::int
		FROM manifest_entries m
		JOIN roots r ON r.round_id = m.root_id
		WHERE r.date BETWEEN ? AND ?
		  AND m.assigned_role IN ?
		  AND m.name <> ''
		  AND m.name NOT LIKE 'maintenance drone%'
		  AND m.name NOT LIKE 'syndicate drone%';
	`, dateFrom, dateTo, crewPos).Scan(&resp.Overview.UniqueCharacters)

	r.Database.Raw(`
		SELECT COUNT(DISTINCT rl.mind_ckey)::int
		FROM roles rl
		JOIN factions f ON f.id = rl.owner_id
		JOIN roots r ON r.round_id = f.root_id
		WHERE r.date BETWEEN ? AND ?
		  AND rl.mind_ckey <> ''
		  AND f.faction_name NOT IN ?;
	`, dateFrom, dateTo, NonAntagFactions()).Scan(&resp.Overview.UniqueAntagCkeys)

	// Longest round
	var longest struct {
		RoundID  int32
		Date     string
		Duration string
		Map      string
		Mode     string
		Mins     int
	}
	r.Database.Raw(`
		SELECT r.round_id, r.date::text AS date, r.duration, r.map, r.mode,
		       (split_part(r.duration, ':', 1)::int * 60 + split_part(r.duration, ':', 2)::int) AS mins
		FROM roots r
		WHERE r.date BETWEEN ? AND ? AND r.duration ~ '^\d+:\d+$'
		ORDER BY mins DESC
		LIMIT 1;
	`, dateFrom, dateTo).Scan(&longest)
	if longest.RoundID > 0 {
		resp.Overview.LongestRound = RecordRound{
			RoundID: longest.RoundID,
			Date:    trimDate(longest.Date),
			Value:   float64(longest.Mins),
			Label:   FormatDurationHoursMins(longest.Mins),
			SubText: fmt.Sprintf("%s · %s", NormalizeMapName(longest.Map), longest.Mode),
		}
	}

	// Peak crew round
	var peakRow struct {
		RoundID   int32
		Date      string
		Map       string
		Mode      string
		CrewTotal int
	}
	r.Database.Raw(`
		WITH dedup_scores AS (
			SELECT DISTINCT ON (root_id) root_id, crew_total
			FROM scores
			ORDER BY root_id, id DESC
		)
		SELECT r.round_id, r.date::text AS date, r.map, r.mode, s.crew_total
		FROM roots r
		JOIN dedup_scores s ON s.root_id = r.round_id
		WHERE r.date BETWEEN ? AND ?
		ORDER BY s.crew_total DESC
		LIMIT 1;
	`, dateFrom, dateTo).Scan(&peakRow)
	resp.Overview.PeakCrewRound = RecordRound{
		RoundID: peakRow.RoundID,
		Date:    trimDate(peakRow.Date),
		Value:   float64(peakRow.CrewTotal),
		Label:   fmt.Sprintf("%d чел.", peakRow.CrewTotal),
		SubText: fmt.Sprintf("%s · %s", NormalizeMapName(peakRow.Map), peakRow.Mode),
	}

	// Deaths, explosions, EMPs, medals, achievements, faxes & announcements
	var eventCounts struct {
		TotalDeaths        int
		SuicidesCount      int
		ExplosionsCount    int
		BigExplosionsCount int
		EMPsCount          int `gorm:"column:emps_count"`
		MedalsAwarded      int
		AchievementsGot    int
		FaxesSent          int
		FaxesAnswered      int
		StationAnnounces   int
	}
	r.Database.Raw(`
		SELECT
			(SELECT COUNT(*) FROM deaths d JOIN roots r ON r.round_id = d.root_id WHERE r.date BETWEEN ? AND ?)::int AS total_deaths,
			(SELECT COUNT(*) FROM deaths d JOIN roots r ON r.round_id = d.root_id WHERE r.date BETWEEN ? AND ? AND d.from_suicide > 0)::int AS suicides_count,
			(SELECT COUNT(*) FROM explosions e JOIN roots r ON r.round_id = e.root_id WHERE r.date BETWEEN ? AND ?)::int AS explosions_count,
			(SELECT COUNT(*) FROM explosions e JOIN roots r ON r.round_id = e.root_id WHERE r.date BETWEEN ? AND ? AND e.devastation_range >= 3)::int AS big_explosions_count,
			(SELECT COUNT(*) FROM emp_explosions e JOIN roots r ON r.round_id = e.root_id WHERE r.date BETWEEN ? AND ?)::int AS emps_count,
			(SELECT COUNT(*) FROM medals m JOIN roots r ON r.round_id = m.root_id WHERE r.date BETWEEN ? AND ?)::int AS medals_awarded,
			(SELECT COUNT(*) FROM achievements a JOIN roots r ON r.round_id = a.root_id WHERE r.date BETWEEN ? AND ?)::int AS achievements_got,
			(SELECT COUNT(*) FROM communication_logs c JOIN roots r ON r.round_id = c.root_id WHERE r.date BETWEEN ? AND ? AND c.type = 'fax-station')::int AS faxes_sent,
			(SELECT COUNT(*) FROM communication_logs c JOIN roots r ON r.round_id = c.root_id WHERE r.date BETWEEN ? AND ? AND c.type = 'fax-centcomm')::int AS faxes_answered,
			(SELECT COUNT(*) FROM communication_logs c JOIN roots r ON r.round_id = c.root_id WHERE r.date BETWEEN ? AND ? AND c.type = 'station' AND c.author <> '')::int AS station_announces;
	`, dateFrom, dateTo, dateFrom, dateTo, dateFrom, dateTo, dateFrom, dateTo, dateFrom, dateTo, dateFrom, dateTo, dateFrom, dateTo, dateFrom, dateTo, dateFrom, dateTo, dateFrom, dateTo).Scan(&eventCounts)

	resp.ChaosEconomy.TotalDeaths = eventCounts.TotalDeaths
	resp.ChaosEconomy.SuicidesCount = eventCounts.SuicidesCount
	resp.ChaosEconomy.ExplosionsCount = eventCounts.ExplosionsCount
	resp.ChaosEconomy.BigExplosionsCount = eventCounts.BigExplosionsCount
	resp.ChaosEconomy.EMPsCount = eventCounts.EMPsCount
	resp.ChaosEconomy.MedalsAwarded = eventCounts.MedalsAwarded
	resp.ChaosEconomy.AchievementsGot = eventCounts.AchievementsGot
	resp.ChaosEconomy.FaxesSent = eventCounts.FaxesSent
	resp.ChaosEconomy.FaxesAnswered = eventCounts.FaxesAnswered
	resp.ChaosEconomy.StationAnnounces = eventCounts.StationAnnounces

	// Bloodiest round (unique fallen victims, excluding zombie respawns and station drones)
	var bloodRow struct {
		RoundID int32
		Date    string
		Map     string
		Mode    string
		Deaths  int
	}
	r.Database.Raw(`
		SELECT r.round_id, r.date::text AS date, r.map, r.mode,
		       COUNT(DISTINCT replace(replace(lower(d.mind_name), '&#39;', ''''), '&#34;', '"'))::int AS deaths
		FROM deaths d
		JOIN roots r ON r.round_id = d.root_id
		WHERE r.date BETWEEN ? AND ?
		  AND d.mind_name <> ''
		  AND lower(d.mind_name) <> 'unknown'
		  AND d.special_role NOT ILIKE '%zombie%'
		  AND d.mob_type NOT ILIKE '%zombie%'
		  AND d.name NOT ILIKE '%zombie%'
		  AND d.mob_type NOT ILIKE '%/drone/%'
		  AND d.mind_name NOT LIKE 'maintenance drone%'
		  AND d.mind_name NOT LIKE 'syndicate drone%'
		GROUP BY r.round_id, r.date, r.map, r.mode
		ORDER BY deaths DESC, r.round_id DESC
		LIMIT 1;
	`, dateFrom, dateTo).Scan(&bloodRow)
	if bloodRow.RoundID > 0 {
		resp.ChaosEconomy.BloodiestRound = RecordRound{
			RoundID: bloodRow.RoundID,
			Date:    trimDate(bloodRow.Date),
			Value:   float64(bloodRow.Deaths),
			Label:   fmt.Sprintf("%d погибших", bloodRow.Deaths),
			SubText: fmt.Sprintf("уник. жертв (без зомби) · %s · %s", NormalizeMapName(bloodRow.Map), bloodRow.Mode),
		}
	}

	// Biggest explosion
	var expRow struct {
		RoundID    int32
		Date       string
		Map        string
		Mode       string
		DevRange   int
		HeavyRange int
		LightRange int
	}
	r.Database.Raw(`
		SELECT r.round_id, r.date::text AS date, r.map, r.mode,
		       e.devastation_range AS dev_range,
		       e.heavy_impact_range AS heavy_range,
		       e.light_impact_range AS light_range
		FROM explosions e
		JOIN roots r ON r.round_id = e.root_id
		WHERE r.date BETWEEN ? AND ?
		ORDER BY e.devastation_range DESC, e.heavy_impact_range DESC, e.light_impact_range DESC
		LIMIT 1;
	`, dateFrom, dateTo).Scan(&expRow)
	if expRow.RoundID > 0 {
		resp.ChaosEconomy.BiggestExplosion = RecordRound{
			RoundID: expRow.RoundID,
			Date:    trimDate(expRow.Date),
			Value:   float64(expRow.DevRange),
			Label:   fmt.Sprintf("%d / %d / %d", expRow.DevRange, expRow.HeavyRange, expRow.LightRange),
			SubText: fmt.Sprintf("Радиус (dev/heavy/light) · %s · %s", NormalizeMapName(expRow.Map), expRow.Mode),
		}
	}

	return nil
}

func fillServerDistributions(resp *ServerWrappedResponse, dateFrom, dateTo, nextYear string) {
	// Monthly activity (1..12)
	var monthRows []MonthlyStat
	r.Database.Raw(`
		WITH dedup_scores AS (
			SELECT DISTINCT ON (root_id) root_id, crew_total
			FROM scores
			ORDER BY root_id, id DESC
		)
		SELECT
			EXTRACT(MONTH FROM r.date)::int AS month,
			COUNT(r.round_id)::int AS rounds,
			COALESCE(ROUND(AVG(s.crew_total) FILTER (WHERE s.crew_total > 0)), 0)::int AS avg_crew,
			COALESCE(MAX(s.crew_total), 0)::int AS peak
		FROM roots r
		LEFT JOIN dedup_scores s ON s.root_id = r.round_id
		WHERE r.date BETWEEN ? AND ?
		GROUP BY month
		ORDER BY month;
	`, dateFrom, dateTo).Scan(&monthRows)

	monthMap := make(map[int]MonthlyStat, 12)
	for _, m := range monthRows {
		monthMap[m.Month] = m
	}
	resp.MonthlyActivity = make([]MonthlyStat, 0, 12)
	for m := 1; m <= 12; m++ {
		if v, ok := monthMap[m]; ok {
			resp.MonthlyActivity = append(resp.MonthlyActivity, v)
		} else {
			resp.MonthlyActivity = append(resp.MonthlyActivity, MonthlyStat{Month: m})
		}
	}

	// Hourly prime-time (2-hour buckets matching index page)
	var hourRows []HourlyStat
	r.Database.Raw(`
		WITH dedup_scores AS (
			SELECT DISTINCT ON (root_id) root_id, crew_total
			FROM scores
			ORDER BY root_id, id DESC
		)
		SELECT
			(EXTRACT(HOUR FROM r.end_time::time)::int - (EXTRACT(HOUR FROM r.end_time::time)::int % 2))::int AS hour,
			COALESCE(ROUND(AVG(s.crew_total) FILTER (WHERE s.crew_total > 0)), 0)::int AS avg_crew,
			COUNT(r.round_id)::int AS rounds
		FROM roots r
		LEFT JOIN dedup_scores s ON s.root_id = r.round_id
		WHERE r.date BETWEEN ? AND ? AND r.end_time ~ '^\d{2}:\d{2}'
		GROUP BY hour
		ORDER BY hour;
	`, dateFrom, dateTo).Scan(&hourRows)
	hourMap := make(map[int]HourlyStat, 12)
	for _, h := range hourRows {
		hourMap[h.Hour] = h
	}
	resp.HourlyActivity = make([]HourlyStat, 0, 12)
	for h := 0; h < 24; h += 2 {
		if v, ok := hourMap[h]; ok {
			resp.HourlyActivity = append(resp.HourlyActivity, v)
		} else {
			resp.HourlyActivity = append(resp.HourlyActivity, HourlyStat{Hour: h})
		}
	}

	// Servers
	var srvRows []NameCount
	r.Database.Raw(`
		SELECT server_address AS name, COUNT(*)::int AS count
		FROM roots
		WHERE date BETWEEN ? AND ?
		GROUP BY server_address
		ORDER BY count DESC;
	`, dateFrom, dateTo).Scan(&srvRows)
	for i := range srvRows {
		srvRows[i].Name = ServerDisplayName(srvRows[i].Name)
	}
	resp.Servers = srvRows

	// Top Maps (merging Snowy variants)
	var rawMaps []NameCount
	r.Database.Raw(`
		SELECT map AS name, COUNT(*)::int AS count
		FROM roots
		WHERE date BETWEEN ? AND ?
		GROUP BY map;
	`, dateFrom, dateTo).Scan(&rawMaps)
	mapAgg := make(map[string]int)
	for _, rm := range rawMaps {
		mapAgg[NormalizeMapName(rm.Name)] += rm.Count
	}
	mapsList := make([]NameCount, 0, len(mapAgg))
	for name, cnt := range mapAgg {
		mapsList = append(mapsList, NameCount{Name: name, Count: cnt})
	}
	resp.TopMaps = sortNameCountsDesc(mapsList, 10)

	// Top Modes
	r.Database.Raw(`
		SELECT COALESCE(NULLIF(mode, ''), 'Неизвестно') AS name, COUNT(*)::int AS count
		FROM roots
		WHERE date BETWEEN ? AND ?
		GROUP BY name
		ORDER BY count DESC
		LIMIT 10;
	`, dateFrom, dateTo).Scan(&resp.TopModes)

	// Chronicles
	r.Database.Raw(`
		SELECT to_char(date, 'YYYY-MM-DD') AS date, event, priority
		FROM chronicles
		WHERE deleted_at IS NULL AND date >= ? AND date < ?
		ORDER BY date ASC;
	`, dateFrom, nextYear).Scan(&resp.Chronicles)
}

// HeatmapPhraseSample holds a Z=2 last phrase sample at a map tile for hotspot enrichment.
type HeatmapPhraseSample struct {
	X       int
	Y       int
	RoundID int32
	Author  string
	Phrase  string
}

func isInformativeHeatmapRole(role string) bool {
	role = strings.TrimSpace(role)
	if role == "" {
		return false
	}
	low := strings.ToLower(role)
	return low != "mode" && low != "default" && low != "unknown"
}

func isSecOrCommandRole(role string) bool {
	dept := ClassifyDepartment(strings.TrimSpace(role))
	return dept == "СБ" || dept == "Командование"
}

// BuildHotspotZones clusters heat points into top spatially separated hotspot zones using 2D NMS.
func BuildHotspotZones(pts []HeatPoint, total int, antagPts []HeatPoint, phrases []HeatmapPhraseSample) []HotspotZone {
	if len(pts) == 0 || total <= 0 {
		return []HotspotZone{}
	}

	const (
		zoneRadius       = 6
		zoneRadiusSq     = zoneRadius * zoneRadius
		peakSearchRadius = 4
		peakRadiusSq     = peakSearchRadius * peakSearchRadius
		minSepSq         = 16 * 16
		maxZones         = 5
	)

	var grid [256][256]int
	var antagGrid [256][256]int
	ptByCoord := make(map[int]HeatPoint, len(pts))
	for _, p := range pts {
		if p.X < 1 || p.X > 255 || p.Y < 1 || p.Y > 255 || p.Count <= 0 {
			continue
		}
		grid[p.X][p.Y] += p.Count
		key := (p.X << 8) | p.Y
		if existing, ok := ptByCoord[key]; ok {
			existing.Count += p.Count
			if p.MaxRange > existing.MaxRange {
				existing.MaxRange = p.MaxRange
			}
			if existing.TopRole == "" && p.TopRole != "" {
				existing.TopRole = p.TopRole
			}
			ptByCoord[key] = existing
		} else {
			ptByCoord[key] = p
		}
	}
	for _, ap := range antagPts {
		if ap.X < 1 || ap.X > 255 || ap.Y < 1 || ap.Y > 255 || ap.Count <= 0 {
			continue
		}
		antagGrid[ap.X][ap.Y] += ap.Count
	}

	type candZone struct {
		x, y    int
		zoneSum int
		peak    int
	}
	cands := make([]candZone, 0, len(ptByCoord))
	for key, p := range ptByCoord {
		cx, cy := key>>8, key&0xff
		sum := 0
		x0, x1 := cx-zoneRadius, cx+zoneRadius
		if x0 < 1 {
			x0 = 1
		}
		if x1 > 255 {
			x1 = 255
		}
		y0, y1 := cy-zoneRadius, cy+zoneRadius
		if y0 < 1 {
			y0 = 1
		}
		if y1 > 255 {
			y1 = 255
		}
		for tx := x0; tx <= x1; tx++ {
			dx := tx - cx
			for ty := y0; ty <= y1; ty++ {
				dy := ty - cy
				if dx*dx+dy*dy <= zoneRadiusSq {
					sum += grid[tx][ty]
				}
			}
		}
		if sum > 0 {
			cands = append(cands, candZone{x: cx, y: cy, zoneSum: sum, peak: p.Count})
		}
	}

	sort.Slice(cands, func(i, j int) bool {
		if cands[i].zoneSum != cands[j].zoneSum {
			return cands[i].zoneSum > cands[j].zoneSum
		}
		if cands[i].peak != cands[j].peak {
			return cands[i].peak > cands[j].peak
		}
		if cands[i].x != cands[j].x {
			return cands[i].x < cands[j].x
		}
		return cands[i].y < cands[j].y
	})

	chosen := make([]HotspotZone, 0, maxZones)
	for _, cand := range cands {
		if len(chosen) >= maxZones {
			break
		}

		// Re-center onto the strongest single tile within peakSearchRadius
		px, py := cand.x, cand.y
		bestPeak := grid[px][py]
		bestDist := 0
		rx0, rx1 := cand.x-peakSearchRadius, cand.x+peakSearchRadius
		if rx0 < 1 {
			rx0 = 1
		}
		if rx1 > 255 {
			rx1 = 255
		}
		ry0, ry1 := cand.y-peakSearchRadius, cand.y+peakSearchRadius
		if ry0 < 1 {
			ry0 = 1
		}
		if ry1 > 255 {
			ry1 = 255
		}
		for tx := rx0; tx <= rx1; tx++ {
			dx := tx - cand.x
			for ty := ry0; ty <= ry1; ty++ {
				dy := ty - cand.y
				d2 := dx*dx + dy*dy
				if d2 > peakRadiusSq {
					continue
				}
				v := grid[tx][ty]
				if v > bestPeak || (v == bestPeak && (d2 < bestDist || (d2 == bestDist && (tx < px || (tx == px && ty < py))))) {
					bestPeak = v
					bestDist = d2
					px, py = tx, ty
				}
			}
		}

		tooClose := false
		for _, prev := range chosen {
			dx := px - prev.X
			dy := py - prev.Y
			if dx*dx+dy*dy < minSepSq {
				tooClose = true
				break
			}
		}
		if tooClose {
			continue
		}

		zoneCount := 0
		antagSum := 0
		maxRange := 0
		roleWeights := make(map[string]int)
		zx0, zx1 := px-zoneRadius, px+zoneRadius
		if zx0 < 1 {
			zx0 = 1
		}
		if zx1 > 255 {
			zx1 = 255
		}
		zy0, zy1 := py-zoneRadius, py+zoneRadius
		if zy0 < 1 {
			zy0 = 1
		}
		if zy1 > 255 {
			zy1 = 255
		}
		for tx := zx0; tx <= zx1; tx++ {
			dx := tx - px
			for ty := zy0; ty <= zy1; ty++ {
				dy := ty - py
				if dx*dx+dy*dy > zoneRadiusSq {
					continue
				}
				cnt := grid[tx][ty]
				if cnt <= 0 {
					continue
				}
				zoneCount += cnt
				antagSum += antagGrid[tx][ty]
				if pt, ok := ptByCoord[(tx<<8)|ty]; ok {
					if pt.TopRole != "" {
						roleWeights[pt.TopRole] += cnt
					}
					if pt.MaxRange > maxRange {
						maxRange = pt.MaxRange
					}
				}
			}
		}
		if zoneCount <= 0 {
			continue
		}

		topRole := ""
		topRoleWeight := 0
		for role, w := range roleWeights {
			if w > topRoleWeight || (w == topRoleWeight && role < topRole) {
				topRole = role
				topRoleWeight = w
			}
		}

		antagPct := 0
		if len(antagPts) > 0 && antagSum > 0 {
			antagPct = int(math.Round(float64(antagSum) * 100.0 / float64(zoneCount)))
			if antagPct > 100 {
				antagPct = 100
			}
		}

		var samplePhrase, sampleAuthor string
		var sampleRound int32
		bestPhraseDist := zoneRadiusSq + 1
		for _, ph := range phrases {
			dx := ph.X - px
			dy := ph.Y - py
			d2 := dx*dx + dy*dy
			if d2 <= zoneRadiusSq && d2 < bestPhraseDist {
				bestPhraseDist = d2
				samplePhrase = TruncateRunes(CleanText(ph.Phrase), 90)
				sampleAuthor = CleanText(ph.Author)
				sampleRound = ph.RoundID
			}
		}

		chosen = append(chosen, HotspotZone{
			Rank:         len(chosen) + 1,
			X:            px,
			Y:            py,
			ZoneCount:    zoneCount,
			PeakCount:    bestPeak,
			SharePct:     roundPct(zoneCount, total),
			TopRole:      topRole,
			AntagPct:     antagPct,
			MaxRange:     maxRange,
			SamplePhrase: samplePhrase,
			SampleAuthor: sampleAuthor,
			SampleRound:  sampleRound,
		})
	}

	return chosen
}

func fillServerHeatmap(resp *ServerWrappedResponse, dateFrom, dateTo string, erroBundle *ErroYearBundle) {
	resp.Heatmap.MapName = "Box Station (Z=2)"

	supportedOrder := []string{"Box Station", "Gamma Station", "Falcon Station", "Prometheus Station"}
	type coordKey struct{ x, y int }
	type roleCountAcc struct {
		total  int
		antag  int
		sec    int
		byRole map[string]int
	}
	type expAcc struct {
		total    int
		heavy    int
		maxRange int
	}
	type mapAcc struct {
		totalRounds int
		nukedRounds int
		validRounds map[int32]struct{}
		deaths      map[coordKey]*roleCountAcc
		exps        map[coordKey]*expAcc
		emps        map[coordKey]int
		deathEvents []RoundTileEvent
		expEvents   []RoundTileEvent
		empEvents   []RoundTileEvent
		phrases     []HeatmapPhraseSample
	}
	accByMap := make(map[string]*mapAcc, len(supportedOrder))
	for _, m := range supportedOrder {
		accByMap[m] = &mapAcc{
			validRounds: make(map[int32]struct{}),
			deaths:      make(map[coordKey]*roleCountAcc),
			exps:        make(map[coordKey]*expAcc),
			emps:        make(map[coordKey]int),
		}
	}

	// Per-map total rounds & nuked rounds for exact shift-level safety probabilities
	var mapRoundRows []struct {
		MapName     string
		Rounds      int
		NukedRounds int
	}
	r.Database.Raw(`
		WITH dedup_scores AS (
			SELECT DISTINCT ON (root_id) root_id, nuked
			FROM scores
			ORDER BY root_id, id DESC
		)
		SELECT r.map AS map_name,
		       COUNT(r.round_id)::int AS rounds,
		       COALESCE(SUM(CASE WHEN s.nuked > 0 THEN 1 ELSE 0 END), 0)::int AS nuked_rounds
		FROM roots r
		LEFT JOIN dedup_scores s ON s.root_id = r.round_id
		WHERE r.date BETWEEN ? AND ?
		  AND (r.map LIKE 'Box Station%' OR r.map LIKE 'Gamma Station%' OR r.map LIKE 'Falcon Station%' OR r.map LIKE 'Prometheus Station%')
		GROUP BY r.map;
	`, dateFrom, dateTo).Scan(&mapRoundRows)
	totalSupportedRounds := 0
	for _, mr := range mapRoundRows {
		if acc, ok := accByMap[NormalizeMapName(mr.MapName)]; ok {
			acc.totalRounds += mr.Rounds
			acc.nukedRounds += mr.NukedRounds
			totalSupportedRounds += mr.Rounds
		}
	}

	var mapRoundIDRows []struct {
		MapName string
		RoundID int32
	}
	r.Database.Raw(`
		SELECT r.map AS map_name, r.round_id
		FROM roots r
		WHERE r.date BETWEEN ? AND ?
		  AND (r.map LIKE 'Box Station%' OR r.map LIKE 'Gamma Station%' OR r.map LIKE 'Falcon Station%' OR r.map LIKE 'Prometheus Station%');
	`, dateFrom, dateTo).Scan(&mapRoundIDRows)
	for _, mr := range mapRoundIDRows {
		if acc, ok := accByMap[NormalizeMapName(mr.MapName)]; ok {
			acc.validRounds[mr.RoundID] = struct{}{}
		}
	}

	deathMinutesByRound := make(map[int32][]int)
	expMinutesByRound := make(map[int32][]int)
	empMinutes := make([]int, 0, 512)

	var deathRows []struct {
		MapName     string
		RootID      int32
		X           int
		Y           int
		Role        string
		IsAntag     int
		TimeOfDeath string
	}
	r.Database.Raw(`
		SELECT r.map AS map_name, d.root_id, d.death_x AS x, d.death_y AS y,
		       COALESCE(d.assigned_role, '') AS role,
		       CASE WHEN d.special_role <> '' OR d.assigned_role = 'MODE' THEN 1 ELSE 0 END AS is_antag,
		       COALESCE(d.time_of_death, '') AS time_of_death
		FROM deaths d
		JOIN roots r ON r.round_id = d.root_id
		WHERE r.date BETWEEN ? AND ?
		  AND (r.map LIKE 'Box Station%' OR r.map LIKE 'Gamma Station%' OR r.map LIKE 'Falcon Station%' OR r.map LIKE 'Prometheus Station%')
		  AND d.death_z = 2
		  AND d.death_x BETWEEN 1 AND 255
		  AND d.death_y BETWEEN 1 AND 255;
	`, dateFrom, dateTo).Scan(&deathRows)
	for _, row := range deathRows {
		acc, ok := accByMap[NormalizeMapName(row.MapName)]
		if !ok {
			continue
		}
		k := coordKey{row.X, row.Y}
		cell := acc.deaths[k]
		if cell == nil {
			cell = &roleCountAcc{byRole: make(map[string]int, 2)}
			acc.deaths[k] = cell
		}
		cell.total++
		cell.antag += row.IsAntag
		role := strings.TrimSpace(row.Role)
		if isSecOrCommandRole(role) {
			cell.sec++
		}
		if isInformativeHeatmapRole(role) {
			cell.byRole[role]++
		}
		acc.deathEvents = append(acc.deathEvents, RoundTileEvent{
			RoundID: row.RootID,
			X:       row.X,
			Y:       row.Y,
			Radius:  0,
		})
		if mins, ok := ParseElapsedShiftMinute(row.TimeOfDeath); ok {
			deathMinutesByRound[row.RootID] = append(deathMinutesByRound[row.RootID], mins)
		}
	}

	var phraseRows []struct {
		MapName string
		X       int
		Y       int
		RoundID int32
		Author  string
		Phrase  string
	}
	r.Database.Raw(`
		SELECT r.map AS map_name, d.death_x AS x, d.death_y AS y,
		       d.root_id AS round_id, d.mind_name AS author, d.last_phrase AS phrase
		FROM deaths d
		JOIN roots r ON r.round_id = d.root_id
		WHERE r.date BETWEEN ? AND ?
		  AND (r.map LIKE 'Box Station%' OR r.map LIKE 'Gamma Station%' OR r.map LIKE 'Falcon Station%' OR r.map LIKE 'Prometheus Station%')
		  AND d.death_z = 2
		  AND d.death_x BETWEEN 1 AND 255
		  AND d.death_y BETWEEN 1 AND 255
		  AND char_length(d.last_phrase) BETWEEN 8 AND 110
		  AND d.mind_name <> ''
		  AND lower(d.mind_name) <> 'unknown'
		ORDER BY md5(d.id::text)
		LIMIT 400;
	`, dateFrom, dateTo).Scan(&phraseRows)
	for _, row := range phraseRows {
		if acc, ok := accByMap[NormalizeMapName(row.MapName)]; ok {
			acc.phrases = append(acc.phrases, HeatmapPhraseSample{
				X:       row.X,
				Y:       row.Y,
				RoundID: row.RoundID,
				Author:  row.Author,
				Phrase:  row.Phrase,
			})
		}
	}

	var expRows []struct {
		MapName      string
		RootID       int32
		X            int
		Y            int
		DevRange     int
		HeavyRange   int
		LightRange   int
		OccurredTime string
	}
	r.Database.Raw(`
		SELECT r.map AS map_name, e.root_id, e.epicenter_x AS x, e.epicenter_y AS y,
		       e.devastation_range AS dev_range,
		       e.heavy_impact_range AS heavy_range,
		       e.light_impact_range AS light_range,
		       COALESCE(e.occurred_time, '') AS occurred_time
		FROM explosions e
		JOIN roots r ON r.round_id = e.root_id
		WHERE r.date BETWEEN ? AND ?
		  AND (r.map LIKE 'Box Station%' OR r.map LIKE 'Gamma Station%' OR r.map LIKE 'Falcon Station%' OR r.map LIKE 'Prometheus Station%')
		  AND e.epicenter_z = 2
		  AND e.epicenter_x BETWEEN 1 AND 255
		  AND e.epicenter_y BETWEEN 1 AND 255;
	`, dateFrom, dateTo).Scan(&expRows)
	for _, row := range expRows {
		acc, ok := accByMap[NormalizeMapName(row.MapName)]
		if !ok {
			continue
		}
		k := coordKey{row.X, row.Y}
		cell := acc.exps[k]
		if cell == nil {
			cell = &expAcc{}
			acc.exps[k] = cell
		}
		cell.total++
		if row.DevRange >= 1 || row.HeavyRange >= 3 {
			cell.heavy++
		}
		maxR := row.LightRange
		if row.HeavyRange > maxR {
			maxR = row.HeavyRange
		}
		if row.DevRange > maxR {
			maxR = row.DevRange
		}
		if maxR > cell.maxRange {
			cell.maxRange = maxR
		}
		acc.expEvents = append(acc.expEvents, RoundTileEvent{
			RoundID: row.RootID,
			X:       row.X,
			Y:       row.Y,
			Radius:  clampEffectiveExplosionRadius(row.DevRange, row.HeavyRange, row.LightRange),
		})
		if mins, ok := ParseElapsedShiftMinute(row.OccurredTime); ok {
			expMinutesByRound[row.RootID] = append(expMinutesByRound[row.RootID], mins)
		}
	}

	var empRows []struct {
		MapName      string
		RootID       int32
		X            int
		Y            int
		HeavyRange   int
		LightRange   int
		OccurredTime string
	}
	r.Database.Raw(`
		SELECT r.map AS map_name, e.root_id, e.epicenter_x AS x, e.epicenter_y AS y,
		       e.heavy_impact_range AS heavy_range,
		       e.light_impact_range AS light_range,
		       COALESCE(e.occurred_time, '') AS occurred_time
		FROM emp_explosions e
		JOIN roots r ON r.round_id = e.root_id
		WHERE r.date BETWEEN ? AND ?
		  AND (r.map LIKE 'Box Station%' OR r.map LIKE 'Gamma Station%' OR r.map LIKE 'Falcon Station%' OR r.map LIKE 'Prometheus Station%')
		  AND e.epicenter_z = 2
		  AND e.epicenter_x BETWEEN 1 AND 255
		  AND e.epicenter_y BETWEEN 1 AND 255;
	`, dateFrom, dateTo).Scan(&empRows)
	for _, row := range empRows {
		if acc, ok := accByMap[NormalizeMapName(row.MapName)]; ok {
			acc.emps[coordKey{row.X, row.Y}]++
			acc.empEvents = append(acc.empEvents, RoundTileEvent{
				RoundID: row.RootID,
				X:       row.X,
				Y:       row.Y,
				Radius:  clampEffectiveEMPRadius(row.HeavyRange, row.LightRange),
			})
			if mins, ok := ParseElapsedShiftMinute(row.OccurredTime); ok {
				empMinutes = append(empMinutes, mins)
			}
		}
	}

	sortHeatPointsDesc := func(pts []HeatPoint) {
		sort.Slice(pts, func(i, j int) bool {
			if pts[i].Count == pts[j].Count {
				if pts[i].X == pts[j].X {
					return pts[i].Y < pts[j].Y
				}
				return pts[i].X < pts[j].X
			}
			return pts[i].Count > pts[j].Count
		})
	}

	dominantRole := func(byRole map[string]int) string {
		best := ""
		bestCnt := 0
		for role, cnt := range byRole {
			if cnt > bestCnt || (cnt == bestCnt && role < best) {
				best = role
				bestCnt = cnt
			}
		}
		return best
	}

	toPoints := func(m map[coordKey]int) ([]HeatPoint, int) {
		pts := make([]HeatPoint, 0, len(m))
		total := 0
		for k, cnt := range m {
			pts = append(pts, HeatPoint{X: k.x, Y: k.y, Count: cnt})
			total += cnt
		}
		sortHeatPointsDesc(pts)
		return pts, total
	}

	labelHotspots := func(zones []HotspotZone, mapKey string, erroCoords []ErroCoordLabel, mask *StationMask) []HotspotZone {
		for i := range zones {
			zones[i].AreaName = ResolveZoneLabel(mapKey, zones[i].X, zones[i].Y, erroCoords, mask)
		}
		return zones
	}

	resp.Heatmap.Maps = make([]MapHeatLayer, 0, len(supportedOrder))
	for _, normMap := range supportedOrder {
		acc := accByMap[normMap]

		dPts := make([]HeatPoint, 0, len(acc.deaths))
		antagPts := make([]HeatPoint, 0, len(acc.deaths)/3+1)
		secPts := make([]HeatPoint, 0, len(acc.deaths)/3+1)
		dTot, antagTot, secTot := 0, 0, 0
		for k, cell := range acc.deaths {
			topRole := dominantRole(cell.byRole)
			if cell.total > 0 {
				dPts = append(dPts, HeatPoint{X: k.x, Y: k.y, Count: cell.total, TopRole: topRole})
				dTot += cell.total
			}
			if cell.antag > 0 {
				antagPts = append(antagPts, HeatPoint{X: k.x, Y: k.y, Count: cell.antag, TopRole: topRole})
				antagTot += cell.antag
			}
			if cell.sec > 0 {
				secPts = append(secPts, HeatPoint{X: k.x, Y: k.y, Count: cell.sec, TopRole: topRole})
				secTot += cell.sec
			}
		}
		sortHeatPointsDesc(dPts)
		sortHeatPointsDesc(antagPts)
		sortHeatPointsDesc(secPts)

		exPts := make([]HeatPoint, 0, len(acc.exps))
		heavyExPts := make([]HeatPoint, 0, len(acc.exps)/2+1)
		exTot, heavyExTot := 0, 0
		for k, cell := range acc.exps {
			if cell.total > 0 {
				exPts = append(exPts, HeatPoint{X: k.x, Y: k.y, Count: cell.total, MaxRange: cell.maxRange})
				exTot += cell.total
			}
			if cell.heavy > 0 {
				heavyExPts = append(heavyExPts, HeatPoint{X: k.x, Y: k.y, Count: cell.heavy, MaxRange: cell.maxRange})
				heavyExTot += cell.heavy
			}
		}
		sortHeatPointsDesc(exPts)
		sortHeatPointsDesc(heavyExPts)

		emPts, emTot := toPoints(acc.emps)

		if normMap != "Box Station" && dTot+exTot+emTot == 0 {
			continue
		}
		key, title, imgURL := StationMapImage(normMap)
		mask := LoadStationMask(key)
		var erroRooms []ErroRoomAgg
		var erroCoords []ErroCoordLabel
		if erroBundle != nil {
			erroRooms = erroBundle.MapRooms[normMap]
			erroCoords = erroBundle.MapRoomCoords[normMap]
		}

		deathHS := labelHotspots(BuildHotspotZones(dPts, dTot, antagPts, acc.phrases), key, erroCoords, mask)
		antagHS := labelHotspots(BuildHotspotZones(antagPts, antagTot, nil, acc.phrases), key, erroCoords, mask)
		secHS := labelHotspots(BuildHotspotZones(secPts, secTot, nil, acc.phrases), key, erroCoords, mask)
		expHS := labelHotspots(BuildHotspotZones(exPts, exTot, nil, nil), key, erroCoords, mask)
		heavyHS := labelHotspots(BuildHotspotZones(heavyExPts, heavyExTot, nil, nil), key, erroCoords, mask)
		empHS := labelHotspots(BuildHotspotZones(emPts, emTot, nil, nil), key, erroCoords, mask)

		var deadliestHS *HotspotZone
		if len(deathHS) > 0 {
			deadliestHS = &deathHS[0]
		}
		safetyProf := BuildMapSafetyProfile(
			key, mask,
			acc.totalRounds, acc.nukedRounds,
			acc.deathEvents, acc.expEvents, acc.empEvents,
			deadliestHS,
			erroRooms, erroCoords,
			acc.validRounds,
		)

		layer := MapHeatLayer{
			MapKey:               key,
			Title:                title,
			ImageURL:             imgURL,
			TotalDeaths:          dTot,
			TotalAntagDeaths:     antagTot,
			TotalSecDeaths:       secTot,
			TotalExplodes:        exTot,
			TotalHeavyExplodes:   heavyExTot,
			TotalEMPs:            emTot,
			DeathPoints:          dPts,
			AntagDeathPoints:     antagPts,
			SecDeathPoints:       secPts,
			ExplosionPoints:      exPts,
			HeavyExplosionPoints: heavyExPts,
			EMPPoints:            emPts,
			DeathHotspots:        deathHS,
			AntagHotspots:        antagHS,
			SecHotspots:          secHS,
			ExplosionHotspots:    expHS,
			HeavyExpHotspots:     heavyHS,
			EMPHotspots:          empHS,
			Safety:               safetyProf,
		}
		if len(dPts) > 0 {
			layer.DeadliestTile = dPts[0]
		}
		resp.Heatmap.Maps = append(resp.Heatmap.Maps, layer)

		if normMap == "Box Station" {
			resp.Heatmap.TotalBoxDeaths = dTot
			resp.Heatmap.TotalBoxExplodes = exTot
			resp.Heatmap.TotalBoxEMPs = emTot
			resp.Heatmap.DeadliestTile = layer.DeadliestTile
			resp.Heatmap.DeathPoints = dPts
			resp.Heatmap.ExplosionPoints = exPts
			resp.Heatmap.EMPPoints = emPts
		}
	}

	timelineRounds := totalSupportedRounds
	if timelineRounds <= 0 {
		timelineRounds = resp.Overview.TotalRounds
	}
	resp.Heatmap.ShiftTimeline = BuildShiftHazardProfile(timelineRounds, deathMinutesByRound, expMinutesByRound, empMinutes)
}

func fillServerAntagMeta(resp *ServerWrappedResponse, dateFrom, dateTo string) {
	teamFactions := TeamAntagFactions()

	// Total rounds that had at least one antagonist faction/role
	r.Database.Raw(`
		SELECT COUNT(DISTINCT f.root_id)::int
		FROM factions f
		JOIN roots r ON r.round_id = f.root_id
		WHERE r.date BETWEEN ? AND ?
		  AND f.faction_name NOT IN ?;
	`, dateFrom, dateTo, NonAntagFactions()).Scan(&resp.AntagMeta.TotalAntagRounds)

	// Team Factions winrates
	var rawFactions []struct {
		Name  string
		Count int
		Wins  int
	}
	r.Database.Raw(`
		SELECT f.faction_name AS name, COUNT(*)::int AS count, COALESCE(SUM(f.victory), 0)::int AS wins
		FROM factions f
		JOIN roots r ON r.round_id = f.root_id
		WHERE r.date BETWEEN ? AND ?
		  AND f.faction_name IN ?
		GROUP BY f.faction_name
		ORDER BY count DESC;
	`, dateFrom, dateTo, teamFactions).Scan(&rawFactions)

	for _, rf := range rawFactions {
		resp.AntagMeta.TeamFactions = append(resp.AntagMeta.TeamFactions, AntagStat{
			Name:    NormalizeFactionDisplayName(rf.Name),
			Count:   rf.Count,
			Wins:    rf.Wins,
			Winrate: roundPct(rf.Wins, rf.Count),
		})
	}

	soloRoles := ScoredSoloRoles()
	// Solo Roles winrates (accounting for Shadowlings faction victory rule)
	var rawSolo []struct {
		Name  string
		Count int
		Wins  int
	}
	r.Database.Raw(`
		SELECT rl.role_name AS name,
		       COUNT(*)::int AS count,
		       COALESCE(SUM(CASE WHEN f.faction_name = 'Shadowlings' THEN f.victory ELSE rl.victory END), 0)::int AS wins
		FROM roles rl
		JOIN factions f ON f.id = rl.owner_id
		JOIN roots r ON r.round_id = f.root_id
		WHERE r.date BETWEEN ? AND ?
		  AND rl.role_name IN ?
		GROUP BY rl.role_name
		ORDER BY count DESC;
	`, dateFrom, dateTo, soloRoles).Scan(&rawSolo)

	for _, rs := range rawSolo {
		resp.AntagMeta.SoloRoles = append(resp.AntagMeta.SoloRoles, AntagStat{
			Name:    rs.Name,
			Count:   rs.Count,
			Wins:    rs.Wins,
			Winrate: roundPct(rs.Wins, rs.Count),
		})
	}

	// Top Uplink Purchases (per-role-round winrate)
	var uplinkRows []struct {
		Name      string
		Count     int
		Wins      int
		TotalCost int
	}
	r.Database.Raw(`
		SELECT bundlename AS name,
		       COUNT(*)::int AS count,
		       COALESCE(SUM(win), 0)::int AS wins,
		       COALESCE(SUM(total_cost), 0)::int AS total_cost
		FROM (
			SELECT DISTINCT ON (f.root_id, rl.id, up.bundlename)
				up.bundlename,
				(CASE WHEN f.faction_name IN ? THEN f.victory
				      WHEN rl.role_name IN ? THEN rl.victory
				      ELSE rl.victory END) AS win,
				SUM(up.cost) OVER (PARTITION BY f.root_id, rl.id, up.bundlename) AS total_cost
			FROM uplink_purchases up
			JOIN uplink_infos ui ON ui.id = up.uplink_info_id
			JOIN roles rl ON rl.id = ui.role_id
			JOIN factions f ON f.id = rl.owner_id
			JOIN roots r ON r.round_id = f.root_id
			WHERE r.date BETWEEN ? AND ?
			  AND up.bundlename <> ''
			ORDER BY f.root_id, rl.id, up.bundlename, up.id
		) t
		GROUP BY bundlename
		ORDER BY count DESC
		LIMIT 10;
	`, teamFactions, soloRoles, dateFrom, dateTo).Scan(&uplinkRows)
	for _, u := range uplinkRows {
		resp.AntagMeta.TopUplinkItems = append(resp.AntagMeta.TopUplinkItems, PurchaseStat{
			Name:      CleanText(u.Name),
			Count:     u.Count,
			Wins:      u.Wins,
			Winrate:   roundPct(u.Wins, u.Count),
			TotalCost: u.TotalCost,
		})
	}

	// Top Changeling Powers (deduplicated per role-round)
	var lingRows []struct {
		Name      string
		Count     int
		Wins      int
		TotalCost int
	}
	r.Database.Raw(`
		SELECT power_name AS name,
		       COUNT(*)::int AS count,
		       COALESCE(SUM(win), 0)::int AS wins,
		       COALESCE(SUM(total_cost), 0)::int AS total_cost
		FROM (
			SELECT DISTINCT ON (f.root_id, rl.id, cp.power_name)
				cp.power_name,
				rl.victory AS win,
				SUM(cp.cost) OVER (PARTITION BY f.root_id, rl.id, cp.power_name) AS total_cost
			FROM changeling_purchases cp
			JOIN changeling_infos ci ON ci.id = cp.changeling_info_id
			JOIN roles rl ON rl.id = ci.role_id
			JOIN factions f ON f.id = rl.owner_id
			JOIN roots r ON r.round_id = f.root_id
			WHERE r.date BETWEEN ? AND ? AND cp.power_name <> ''
			ORDER BY f.root_id, rl.id, cp.power_name, cp.id
		) t
		GROUP BY power_name
		ORDER BY count DESC
		LIMIT 6;
	`, dateFrom, dateTo).Scan(&lingRows)
	for _, l := range lingRows {
		resp.AntagMeta.TopLingPowers = append(resp.AntagMeta.TopLingPowers, PurchaseStat{
			Name:      CleanText(l.Name),
			Count:     l.Count,
			Wins:      l.Wins,
			Winrate:   roundPct(l.Wins, l.Count),
			TotalCost: l.TotalCost,
		})
	}

	// Top Wizard Spells (deduplicated per role-round)
	var wizRows []struct {
		Name      string
		Count     int
		Wins      int
		TotalCost int
	}
	r.Database.Raw(`
		SELECT power_name AS name,
		       COUNT(*)::int AS count,
		       COALESCE(SUM(win), 0)::int AS wins,
		       COALESCE(SUM(total_cost), 0)::int AS total_cost
		FROM (
			SELECT DISTINCT ON (f.root_id, rl.id, wp.power_name)
				wp.power_name,
				rl.victory AS win,
				SUM(wp.cost) OVER (PARTITION BY f.root_id, rl.id, wp.power_name) AS total_cost
			FROM wizard_purchases wp
			JOIN wizard_infos wi ON wi.id = wp.wizard_info_id
			JOIN roles rl ON rl.id = wi.role_id
			JOIN factions f ON f.id = rl.owner_id
			JOIN roots r ON r.round_id = f.root_id
			WHERE r.date BETWEEN ? AND ? AND wp.power_name <> ''
			ORDER BY f.root_id, rl.id, wp.power_name, wp.id
		) t
		GROUP BY power_name
		ORDER BY count DESC
		LIMIT 6;
	`, dateFrom, dateTo).Scan(&wizRows)
	for _, w := range wizRows {
		resp.AntagMeta.TopWizardSpells = append(resp.AntagMeta.TopWizardSpells, PurchaseStat{
			Name:      CleanText(w.Name),
			Count:     w.Count,
			Wins:      w.Wins,
			Winrate:   roundPct(w.Wins, w.Count),
			TotalCost: w.TotalCost,
		})
	}

	// Cult summary (note exact table name: ritename_by_counts)
	var cultAgg struct {
		Rounds          int
		RunesDrawn      int
		Convert         int
		Sacrifice       int
		Freesacrifice   int
		Narsie          int
		Banana          int
		BananaOre       int
		Emp             int
		Talisman        int
		Soulstone       int
		Constructshell  int
		CultPortal      int
		CreateSword     int
		RaiseTorture    int
		GiveForcearmor  int
		Clownconversion int
		Mortem          int
		Cruciatu        int
		Progressus      int
		Fames           int
		Telum           int
		Metallum        int
		Partum          int
		Salutis         int
		Spiritus        int
		Arsus           int
		Chaos           int
		Rabidus         int
		Obscurum        int
		Lux             int
		Lucrum          int
		Turbam          int
	}
	r.Database.Raw(`
		SELECT
			COUNT(ci.id)::int AS rounds,
			COALESCE(SUM(ci.runes_on_station), 0)::int AS runes_drawn,
			COALESCE(SUM(rbc.convert), 0)::int AS convert,
			COALESCE(SUM(rbc.sacrifice), 0)::int AS sacrifice,
			COALESCE(SUM(rbc.freesacrifice), 0)::int AS freesacrifice,
			COALESCE(SUM(rbc.narsie), 0)::int AS narsie,
			COALESCE(SUM(rbc.banana), 0)::int AS banana,
			COALESCE(SUM(rbc.banana_ore), 0)::int AS banana_ore,
			COALESCE(SUM(rbc.emp), 0)::int AS emp,
			COALESCE(SUM(rbc.talisman), 0)::int AS talisman,
			COALESCE(SUM(rbc.soulstone), 0)::int AS soulstone,
			COALESCE(SUM(rbc.constructshell), 0)::int AS constructshell,
			COALESCE(SUM(rbc.cult_portal), 0)::int AS cult_portal,
			COALESCE(SUM(rbc.create_sword), 0)::int AS create_sword,
			COALESCE(SUM(rbc.raise_torture), 0)::int AS raise_torture,
			COALESCE(SUM(rbc.give_forcearmor), 0)::int AS give_forcearmor,
			COALESCE(SUM(rbc.clownconversion), 0)::int AS clownconversion,
			COALESCE(SUM(asp.mortem), 0)::int AS mortem,
			COALESCE(SUM(asp.cruciatu), 0)::int AS cruciatu,
			COALESCE(SUM(asp.progressus), 0)::int AS progressus,
			COALESCE(SUM(asp.fames), 0)::int AS fames,
			COALESCE(SUM(asp.telum), 0)::int AS telum,
			COALESCE(SUM(asp.metallum), 0)::int AS metallum,
			COALESCE(SUM(asp.partum), 0)::int AS partum,
			COALESCE(SUM(asp.salutis), 0)::int AS salutis,
			COALESCE(SUM(asp.spiritus), 0)::int AS spiritus,
			COALESCE(SUM(asp.arsus), 0)::int AS arsus,
			COALESCE(SUM(asp.chaos), 0)::int AS chaos,
			COALESCE(SUM(asp.rabidus), 0)::int AS rabidus,
			COALESCE(SUM(asp.obscurum), 0)::int AS obscurum,
			COALESCE(SUM(asp.lux), 0)::int AS lux,
			COALESCE(SUM(asp.lucrum), 0)::int AS lucrum,
			COALESCE(SUM(asp.turbam), 0)::int AS turbam
		FROM cult_infos ci
		JOIN factions f ON f.id = ci.factions_id
		JOIN roots r ON r.round_id = f.root_id
		LEFT JOIN ritename_by_counts rbc ON rbc.cult_info_id = ci.id
		LEFT JOIN aspects asp ON asp.cult_info_id = ci.id
		WHERE r.date BETWEEN ? AND ?;
	`, dateFrom, dateTo).Scan(&cultAgg)

	resp.ChaosEconomy.NarsieCount = cultAgg.Narsie
	resp.AntagMeta.Cult.Rounds = cultAgg.Rounds
	resp.AntagMeta.Cult.RunesDrawn = cultAgg.RunesDrawn
	resp.AntagMeta.Cult.Converted = cultAgg.Convert
	resp.AntagMeta.Cult.Sacrificed = cultAgg.Sacrifice + cultAgg.Freesacrifice
	resp.AntagMeta.Cult.NarsieSummons = cultAgg.Narsie
	resp.AntagMeta.Cult.BananaRituals = cultAgg.Banana + cultAgg.BananaOre
	resp.AntagMeta.Cult.AnomaliesDestroyed = int(resp.ChaosEconomy.AnomaliesDestroyed)

	rites := []NameCount{
		{Name: "Обращение", Count: cultAgg.Convert},
		{Name: "Жертвоприношение", Count: cultAgg.Sacrifice + cultAgg.Freesacrifice},
		{Name: "Создание Меча", Count: cultAgg.CreateSword},
		{Name: "Призыв Талисмана", Count: cultAgg.Talisman},
		{Name: "Призыв Камня Душ", Count: cultAgg.Soulstone},
		{Name: "Силовая Аура", Count: cultAgg.GiveForcearmor},
		{Name: "Призыв Оболочки", Count: cultAgg.Constructshell},
		{Name: "Призыв Портала", Count: cultAgg.CultPortal},
		{Name: "Воскрешение", Count: cultAgg.RaiseTorture},
		{Name: "Призыв Нар-Си", Count: cultAgg.Narsie},
		{Name: "ЭМИ", Count: cultAgg.Emp},
		{Name: "Клоунконверсия", Count: cultAgg.Clownconversion},
		{Name: "Банановые ритуалы", Count: cultAgg.Banana + cultAgg.BananaOre},
	}
	resp.AntagMeta.Cult.TopRites = sortNameCountsDesc(filterPositiveCounts(rites), 6)

	aspects := []NameCount{
		{Name: "Mortem", Count: cultAgg.Mortem},
		{Name: "Cruciatu", Count: cultAgg.Cruciatu},
		{Name: "Progressus", Count: cultAgg.Progressus},
		{Name: "Fames", Count: cultAgg.Fames},
		{Name: "Telum", Count: cultAgg.Telum},
		{Name: "Metallum", Count: cultAgg.Metallum},
		{Name: "Partum", Count: cultAgg.Partum},
		{Name: "Salutis", Count: cultAgg.Salutis},
		{Name: "Spiritus", Count: cultAgg.Spiritus},
		{Name: "Arsus", Count: cultAgg.Arsus},
		{Name: "Chaos", Count: cultAgg.Chaos},
		{Name: "Rabidus", Count: cultAgg.Rabidus},
		{Name: "Obscurum", Count: cultAgg.Obscurum},
		{Name: "Lux", Count: cultAgg.Lux},
		{Name: "Lucrum", Count: cultAgg.Lucrum},
		{Name: "Turbam", Count: cultAgg.Turbam},
	}
	resp.AntagMeta.Cult.TopAspects = sortNameCountsDesc(filterPositiveCounts(aspects), 5)

	// Steal targets popularity & success rate + Ian's meat count
	var stealRows []struct {
		ExplanationText string
		Completed       string
	}
	r.Database.Raw(`
		SELECT ro.explanation_text, ro.completed
		FROM role_objectives ro
		JOIN roles rl ON rl.id = ro.owner_id
		JOIN factions f ON f.id = rl.owner_id
		JOIN roots r ON r.round_id = f.root_id
		WHERE r.date BETWEEN ? AND ?
		  AND ro.type ILIKE '%steal%'
		  AND ro.explanation_text <> '';
	`, dateFrom, dateTo).Scan(&stealRows)

	stealMap := make(map[string]*StealTargetStat)
	for _, sr := range stealRows {
		label := TranslateStealTarget(sr.ExplanationText)
		if label == "" {
			continue
		}
		st, ok := stealMap[label]
		if !ok {
			st = &StealTargetStat{Name: label}
			stealMap[label] = st
		}
		st.Attempts++
		okWin := isObjectiveSuccess(sr.Completed)
		if okWin {
			st.Successes++
			if strings.Contains(strings.ToLower(sr.ExplanationText), "ian's meat") {
				resp.AntagMeta.IanMeatCount++
			}
		}
	}
	stealList := make([]StealTargetStat, 0, len(stealMap))
	for _, st := range stealMap {
		st.SuccessRate = roundPct(st.Successes, st.Attempts)
		stealList = append(stealList, *st)
	}
	sort.Slice(stealList, func(i, j int) bool {
		if stealList[i].Attempts == stealList[j].Attempts {
			return stealList[i].SuccessRate > stealList[j].SuccessRate
		}
		return stealList[i].Attempts > stealList[j].Attempts
	})
	if len(stealList) > 8 {
		stealList = stealList[:8]
	}
	resp.AntagMeta.TopStealTargets = stealList
}

func fillServerDemocracy(resp *ServerWrappedResponse, dateFrom, dateTo string) {
	// Transfer votes ("Конец смены")
	var tr struct {
		Total    int
		EndVote  int
		Continue int
	}
	r.Database.Raw(`
		SELECT COUNT(*)::int AS total,
		       COUNT(*) FILTER (WHERE v.winner = 'Конец смены')::int AS end_vote,
		       COUNT(*) FILTER (WHERE v.winner = 'Продолжить играть')::int AS continue
		FROM votes v
		JOIN roots r ON r.round_id = v.root_id
		WHERE r.date BETWEEN ? AND ?
		  AND v.name = 'Конец смены';
	`, dateFrom, dateTo).Scan(&tr)
	resp.Democracy.TransferTotal = tr.Total
	resp.Democracy.TransferEnd = tr.EndVote
	resp.Democracy.TransferContinue = tr.Continue
	resp.Democracy.TransferContinuePct = roundPct(tr.Continue, tr.Total)

	// Mode votes
	r.Database.Raw(`
		SELECT v.winner AS name, COUNT(*)::int AS count
		FROM votes v
		JOIN roots r ON r.round_id = v.root_id
		WHERE r.date BETWEEN ? AND ?
		  AND lower(v.name) IN ('режим игры', 'режим')
		  AND v.winner <> ''
		GROUP BY v.winner
		ORDER BY count DESC
		LIMIT 8;
	`, dateFrom, dateTo).Scan(&resp.Democracy.ModeVotes)

	// Custom polls
	var pollRows []struct {
		RoundID     int32
		Date        string
		Name        string
		Winner      string
		TotalVoters int
	}
	r.Database.Raw(`
		SELECT v.root_id AS round_id, r.date::text AS date, v.name, v.winner, v.total_voters
		FROM votes v
		JOIN roots r ON r.round_id = v.root_id
		WHERE r.date BETWEEN ? AND ?
		  AND v.name NOT IN ('Конец смены', 'Режим Игры', 'режим', 'Рестарт')
		  AND v.winner <> ''
		ORDER BY v.total_voters DESC, v.root_id DESC
		LIMIT 8;
	`, dateFrom, dateTo).Scan(&pollRows)
	for _, pr := range pollRows {
		q := CleanText(pr.Name)
		if q == "Заголовок пользовательского голосования" {
			q = "Кастомный опрос админа"
		}
		resp.Democracy.CustomPolls = append(resp.Democracy.CustomPolls, CustomPollItem{
			RoundID:     pr.RoundID,
			Date:        trimDate(pr.Date),
			Question:    q,
			Winner:      CleanText(pr.Winner),
			TotalVoters: pr.TotalVoters,
		})
	}

	// Player ratings across 5 categories
	ratingLabels := map[string]string{
		"roleplay_rating": "Ролеплей",
		"generic_rating":  "Общая оценка",
		"mode_rating":     "Режим",
		"map_rating":      "Карта",
		"admin_rating":    "Администрация",
	}
	ratingOrder := []string{"roleplay_rating", "generic_rating", "mode_rating", "map_rating", "admin_rating"}
	var rawRatings []struct {
		Key    string
		Avg    float64
		Rounds int
	}
	r.Database.Raw(`
		SELECT rv.key,
		       ROUND(AVG(rv.value)::numeric, 2)::float8 AS avg,
		       COUNT(DISTINCT ra.root_id)::int AS rounds
		FROM rating_values rv
		JOIN ratings ra ON ra.id = rv.rating_id
		JOIN roots r ON r.round_id = ra.root_id
		WHERE r.date BETWEEN ? AND ?
		  AND rv.key IN ('roleplay_rating', 'generic_rating', 'mode_rating', 'map_rating', 'admin_rating')
		GROUP BY rv.key;
	`, dateFrom, dateTo).Scan(&rawRatings)
	rMap := make(map[string]RatingStat, len(rawRatings))
	for _, rr := range rawRatings {
		rMap[rr.Key] = RatingStat{
			Key:    rr.Key,
			Name:   ratingLabels[rr.Key],
			Avg:    rr.Avg,
			Rounds: rr.Rounds,
		}
	}
	for _, k := range ratingOrder {
		if st, ok := rMap[k]; ok {
			resp.Democracy.Ratings = append(resp.Democracy.Ratings, st)
		}
	}

	// Best & worst rated modes (min 5 rated rounds)
	var modeRatings []ModeRatingStat
	r.Database.Raw(`
		SELECT r.mode,
		       ROUND(AVG(rv.value)::numeric, 2)::float8 AS avg,
		       COUNT(*)::int AS rounds
		FROM ratings ra
		JOIN rating_values rv ON rv.rating_id = ra.id AND rv.key = 'generic_rating'
		JOIN roots r ON r.round_id = ra.root_id
		WHERE r.date BETWEEN ? AND ?
		  AND r.mode <> ''
		GROUP BY r.mode
		HAVING COUNT(*) >= 5
		ORDER BY avg DESC, rounds DESC;
	`, dateFrom, dateTo).Scan(&modeRatings)

	if len(modeRatings) > 0 {
		bestLimit := 4
		if len(modeRatings) < bestLimit {
			bestLimit = len(modeRatings)
		}
		resp.Democracy.BestRatedModes = append(resp.Democracy.BestRatedModes, modeRatings[:bestLimit]...)

		if len(modeRatings) >= 4 {
			worstCount := 3
			if len(modeRatings)-bestLimit < worstCount {
				worstCount = len(modeRatings) - bestLimit
			}
			for i := 0; i < worstCount; i++ {
				resp.Democracy.WorstRatedModes = append(resp.Democracy.WorstRatedModes, modeRatings[len(modeRatings)-1-i])
			}
		} else {
			for i := len(modeRatings) - 1; i >= 0 && len(resp.Democracy.WorstRatedModes) < 2; i-- {
				resp.Democracy.WorstRatedModes = append(resp.Democracy.WorstRatedModes, modeRatings[i])
			}
		}
	}

	// Top rated rounds (averaged across rating categories, requiring >=3 categories & >=20 crew with fallback)
	var topRounds []struct {
		RoundID   int32
		Date      string
		Mode      string
		Map       string
		Val       float64
		Cats      int
		CrewTotal int
	}
	r.Database.Raw(`
		WITH dedup_scores AS (
			SELECT DISTINCT ON (root_id) root_id, crew_total
			FROM scores
			ORDER BY root_id, id DESC
		)
		SELECT r.round_id, r.date::text AS date, r.mode, r.map,
		       ROUND(AVG(rv.value)::numeric, 2)::float8 AS val,
		       COUNT(rv.id)::int AS cats,
		       COALESCE(s.crew_total, 0)::int AS crew_total
		FROM ratings ra
		JOIN rating_values rv ON rv.rating_id = ra.id
		  AND rv.key IN ('roleplay_rating', 'generic_rating', 'mode_rating', 'map_rating', 'admin_rating')
		JOIN roots r ON r.round_id = ra.root_id
		LEFT JOIN dedup_scores s ON s.root_id = r.round_id
		WHERE r.date BETWEEN ? AND ?
		GROUP BY r.round_id, r.date, r.mode, r.map, s.crew_total
		HAVING COUNT(rv.id) >= 3 AND COALESCE(s.crew_total, 0) >= 20
		ORDER BY val DESC, cats DESC, crew_total DESC, r.round_id DESC
		LIMIT 4;
	`, dateFrom, dateTo).Scan(&topRounds)
	if len(topRounds) == 0 {
		r.Database.Raw(`
			WITH dedup_scores AS (
				SELECT DISTINCT ON (root_id) root_id, crew_total
				FROM scores
				ORDER BY root_id, id DESC
			)
			SELECT r.round_id, r.date::text AS date, r.mode, r.map,
			       ROUND(AVG(rv.value)::numeric, 2)::float8 AS val,
			       COUNT(rv.id)::int AS cats,
			       COALESCE(s.crew_total, 0)::int AS crew_total
			FROM ratings ra
			JOIN rating_values rv ON rv.rating_id = ra.id
			  AND rv.key IN ('roleplay_rating', 'generic_rating', 'mode_rating', 'map_rating', 'admin_rating')
			JOIN roots r ON r.round_id = ra.root_id
			LEFT JOIN dedup_scores s ON s.root_id = r.round_id
			WHERE r.date BETWEEN ? AND ?
			GROUP BY r.round_id, r.date, r.mode, r.map, s.crew_total
			ORDER BY val DESC, cats DESC, crew_total DESC, r.round_id DESC
			LIMIT 4;
		`, dateFrom, dateTo).Scan(&topRounds)
	}
	for _, tr := range topRounds {
		resp.Democracy.TopRatedRounds = append(resp.Democracy.TopRatedRounds, RecordRound{
			RoundID: tr.RoundID,
			Date:    trimDate(tr.Date),
			Value:   tr.Val,
			Label:   fmt.Sprintf("%.2f / 5", tr.Val),
			SubText: fmt.Sprintf("%s · %s (%d чел.)", NormalizeMapName(tr.Map), tr.Mode, tr.CrewTotal),
		})
	}

	if resp.Democracy.ModeVotes == nil {
		resp.Democracy.ModeVotes = []NameCount{}
	}
	if resp.Democracy.CustomPolls == nil {
		resp.Democracy.CustomPolls = []CustomPollItem{}
	}
	if resp.Democracy.Ratings == nil {
		resp.Democracy.Ratings = []RatingStat{}
	}
	if resp.Democracy.BestRatedModes == nil {
		resp.Democracy.BestRatedModes = []ModeRatingStat{}
	}
	if resp.Democracy.WorstRatedModes == nil {
		resp.Democracy.WorstRatedModes = []ModeRatingStat{}
	}
	if resp.Democracy.TopRatedRounds == nil {
		resp.Democracy.TopRatedRounds = []RecordRound{}
	}
}

func mergeCanonicalNameCounts(rows []NameCount, filterMobs bool, limit int) []NameCount {
	type acc struct {
		display string
		count   int
	}
	byKey := make(map[string]*acc, len(rows))
	for _, row := range rows {
		clean := CleanText(row.Name)
		if clean == "" {
			continue
		}
		if filterMobs && isStationMobOrJunk(clean) {
			continue
		}
		key := CanonicalKey(clean)
		if a, ok := byKey[key]; ok {
			a.count += row.Count
		} else {
			byKey[key] = &acc{display: clean, count: row.Count}
		}
	}
	out := make([]NameCount, 0, len(byKey))
	for _, a := range byKey {
		out = append(out, NameCount{Name: a.display, Count: a.count})
	}
	return sortNameCountsDesc(out, limit)
}

func fillServerHallOfFame(resp *ServerWrappedResponse, year int, dateFrom, dateTo string) {
	crewPos := CrewPositions()
	soloRoles := ScoredSoloRoles()
	teamFactions := TeamAntagFactions()

	// Top 5 active crew characters (deduplicated per round, canonicalized)
	var workRows []NameCount
	r.Database.Raw(`
		SELECT name, COUNT(*)::int AS count
		FROM (
			SELECT DISTINCT ON (m.root_id, replace(replace(lower(m.name), '&#39;', ''''), '&#34;', '"')) m.name
			FROM manifest_entries m
			JOIN roots r ON r.round_id = m.root_id
			WHERE r.date BETWEEN ? AND ?
			  AND m.assigned_role IN ?
			  AND m.name <> ''
			  AND m.name NOT LIKE 'maintenance drone%'
			  AND m.name NOT LIKE 'syndicate drone%'
			ORDER BY m.root_id, replace(replace(lower(m.name), '&#39;', ''''), '&#34;', '"'), m.id
		) t
		GROUP BY name
		ORDER BY count DESC
		LIMIT 25;
	`, dateFrom, dateTo, crewPos).Scan(&workRows)
	resp.HallOfFame.TopWorkaholics = mergeCanonicalNameCounts(workRows, true, 5)

	// Top 5 most killed characters (exclude mobs)
	var victimRows []NameCount
	r.Database.Raw(`
		SELECT mind_name AS name, COUNT(*)::int AS count
		FROM (
			SELECT DISTINCT ON (d.root_id, replace(replace(lower(d.mind_name), '&#39;', ''''), '&#34;', '"'), d.time_of_death) d.mind_name
			FROM deaths d
			JOIN roots r ON r.round_id = d.root_id
			WHERE r.date BETWEEN ? AND ?
			  AND d.mind_name <> ''
			  AND lower(d.mind_name) <> 'unknown'
			ORDER BY d.root_id, replace(replace(lower(d.mind_name), '&#39;', ''''), '&#34;', '"'), d.time_of_death, d.id
		) t
		GROUP BY mind_name
		ORDER BY count DESC
		LIMIT 25;
	`, dateFrom, dateTo).Scan(&victimRows)
	resp.HallOfFame.TopVictims = mergeCanonicalNameCounts(victimRows, true, 5)

	// Top 5 deadliest killers (exclude self-kills and station mobs)
	var killerRows []NameCount
	r.Database.Raw(`
		SELECT last_attacker_name AS name, COUNT(*)::int AS count
		FROM (
			SELECT DISTINCT ON (d.root_id, replace(replace(lower(d.mind_name), '&#39;', ''''), '&#34;', '"'), d.time_of_death) d.last_attacker_name
			FROM deaths d
			JOIN roots r ON r.round_id = d.root_id
			WHERE r.date BETWEEN ? AND ?
			  AND d.last_attacker_name <> ''
			  AND lower(d.last_attacker_name) <> 'unknown'
			  AND replace(replace(lower(d.last_attacker_name), '&#39;', ''''), '&#34;', '"') <> replace(replace(lower(d.mind_name), '&#39;', ''''), '&#34;', '"')
			ORDER BY d.root_id, replace(replace(lower(d.mind_name), '&#39;', ''''), '&#34;', '"'), d.time_of_death, d.id
		) t
		GROUP BY last_attacker_name
		ORDER BY count DESC
		LIMIT 25;
	`, dateFrom, dateTo).Scan(&killerRows)
	resp.HallOfFame.TopKillers = mergeCanonicalNameCounts(killerRows, true, 5)

	// Antag ckey leaderboards (most active & highest winrate with min 10 games, or 5 fallback)
	var ckeyRows []struct {
		Name  string
		Count int
		Wins  int
	}
	r.Database.Raw(`
		SELECT mind_ckey AS name,
		       COUNT(*)::int AS count,
		       COALESCE(SUM(win), 0)::int AS wins
		FROM (
			SELECT DISTINCT ON (f.root_id, rl.mind_ckey, rl.role_name)
				rl.mind_ckey,
				(CASE WHEN f.faction_name IN ? THEN f.victory
				      WHEN rl.role_name IN ? THEN rl.victory
				      ELSE rl.victory END) AS win
			FROM roles rl
			JOIN factions f ON f.id = rl.owner_id
			JOIN roots r ON r.round_id = f.root_id
			WHERE r.date BETWEEN ? AND ?
			  AND rl.mind_ckey <> ''
			  AND (f.faction_name IN ? OR rl.role_name IN ?)
			ORDER BY f.root_id, rl.mind_ckey, rl.role_name, rl.id
		) t
		GROUP BY mind_ckey
		ORDER BY count DESC;
	`, teamFactions, soloRoles, dateFrom, dateTo, teamFactions, soloRoles).Scan(&ckeyRows)

	for i, row := range ckeyRows {
		if i >= 5 {
			break
		}
		resp.HallOfFame.MostActiveAntag = append(resp.HallOfFame.MostActiveAntag, AntagStat{
			Name:    row.Name,
			Count:   row.Count,
			Wins:    row.Wins,
			Winrate: roundPct(row.Wins, row.Count),
		})
	}

	qualified := make([]AntagStat, 0)
	for _, minGames := range []int{10, 5, 1} {
		for _, row := range ckeyRows {
			if row.Count >= minGames {
				qualified = append(qualified, AntagStat{
					Name:    row.Name,
					Count:   row.Count,
					Wins:    row.Wins,
					Winrate: roundPct(row.Wins, row.Count),
				})
			}
		}
		if len(qualified) > 0 {
			break
		}
	}
	sort.Slice(qualified, func(i, j int) bool {
		if qualified[i].Winrate == qualified[j].Winrate {
			return qualified[i].Count > qualified[j].Count
		}
		return qualified[i].Winrate > qualified[j].Winrate
	})
	if len(qualified) > 5 {
		qualified = qualified[:5]
	}
	resp.HallOfFame.BestWinrateCkey = qualified

	// Richest shift record (respect 2023-07-01 reset for <= 2023)
	richMinDate := dateFrom
	if year == 2023 && richMinDate < stats.TopRichStareDate {
		richMinDate = stats.TopRichStareDate
	}
	var richRow struct {
		RoundID     int32
		Date        string
		Richestname string
		Richestjob  string
		Richestkey  string
		Richestcash float64
	}
	r.Database.Raw(`
		WITH dedup_scores AS (
			SELECT DISTINCT ON (root_id) root_id, richestname, richestjob, richestkey, richestcash
			FROM scores
			ORDER BY root_id, id DESC
		)
		SELECT r.round_id, r.date::text AS date, s.richestname, s.richestjob, s.richestkey, s.richestcash
		FROM roots r
		JOIN dedup_scores s ON s.root_id = r.round_id
		WHERE r.date BETWEEN ? AND ? AND s.richestcash > 0 AND s.richestkey <> ''
		ORDER BY s.richestcash DESC
		LIMIT 1;
	`, richMinDate, dateTo).Scan(&richRow)
	if richRow.RoundID > 0 {
		resp.HallOfFame.RichestShift = RecordRound{
			RoundID: richRow.RoundID,
			Date:    trimDate(richRow.Date),
			Value:   richRow.Richestcash,
			Label:   fmt.Sprintf("%.0f$", richRow.Richestcash),
			SubText: fmt.Sprintf("%s (%s) · %s", CleanText(richRow.Richestname), richRow.Richestjob, NormalizeCkey(richRow.Richestkey)),
		}
	}

	// Most damaged shift record
	var dmgRow struct {
		RoundID      int32
		Date         string
		Dmgestname   string
		Dmgestjob    string
		Dmgestkey    string
		Dmgestdamage int32
	}
	r.Database.Raw(`
		WITH dedup_scores AS (
			SELECT DISTINCT ON (root_id) root_id, dmgestname, dmgestjob, dmgestkey, dmgestdamage
			FROM scores
			ORDER BY root_id, id DESC
		)
		SELECT r.round_id, r.date::text AS date, s.dmgestname, s.dmgestjob, s.dmgestkey, s.dmgestdamage
		FROM roots r
		JOIN dedup_scores s ON s.root_id = r.round_id
		WHERE r.date BETWEEN ? AND ? AND s.dmgestdamage > 0
		ORDER BY s.dmgestdamage DESC
		LIMIT 1;
	`, dateFrom, dateTo).Scan(&dmgRow)
	if dmgRow.RoundID > 0 {
		keyPart := ""
		if dmgRow.Dmgestkey != "" {
			keyPart = " · " + NormalizeCkey(dmgRow.Dmgestkey)
		}
		resp.HallOfFame.MostDamaged = RecordRound{
			RoundID: dmgRow.RoundID,
			Date:    trimDate(dmgRow.Date),
			Value:   float64(dmgRow.Dmgestdamage),
			Label:   fmt.Sprintf("%d урона", dmgRow.Dmgestdamage),
			SubText: fmt.Sprintf("%s (%s)%s", CleanText(dmgRow.Dmgestname), dmgRow.Dmgestjob, keyPart),
		}
	}

	// Species distribution (exclude empty species: silicons & cryo'd characters lack recorded species)
	var rawSpecies []NameCount
	r.Database.Raw(`
		SELECT species AS name, COUNT(*)::int AS count
		FROM (
			SELECT DISTINCT ON (m.root_id, replace(replace(lower(m.name), '&#39;', ''''), '&#34;', '"')) m.species
			FROM manifest_entries m
			JOIN roots r ON r.round_id = m.root_id
			WHERE r.date BETWEEN ? AND ?
			  AND m.assigned_role IN ?
			  AND m.name <> ''
			  AND m.species <> ''
			ORDER BY m.root_id, replace(replace(lower(m.name), '&#39;', ''''), '&#34;', '"'), m.id
		) t
		GROUP BY name
		ORDER BY count DESC
		LIMIT 8;
	`, dateFrom, dateTo, crewPos).Scan(&rawSpecies)
	resp.HallOfFame.Species = rawSpecies

	// Departments distribution
	var roleCounts []NameCount
	r.Database.Raw(`
		SELECT assigned_role AS name, COUNT(*)::int AS count
		FROM (
			SELECT DISTINCT ON (m.root_id, replace(replace(lower(m.name), '&#39;', ''''), '&#34;', '"')) m.assigned_role
			FROM manifest_entries m
			JOIN roots r ON r.round_id = m.root_id
			WHERE r.date BETWEEN ? AND ?
			  AND m.assigned_role IN ?
			ORDER BY m.root_id, replace(replace(lower(m.name), '&#39;', ''''), '&#34;', '"'), m.id
		) t
		GROUP BY assigned_role;
	`, dateFrom, dateTo, crewPos).Scan(&roleCounts)
	deptMap := make(map[string]int)
	for _, rc := range roleCounts {
		deptMap[ClassifyDepartment(rc.Name)] += rc.Count
	}
	deptSlice := make([]NameCount, 0, len(deptMap))
	for k, v := range deptMap {
		deptSlice = append(deptSlice, NameCount{Name: k, Count: v})
	}
	resp.HallOfFame.Departments = sortNameCountsDesc(deptSlice, 0)

	// CentComm verdicts (scores.rating)
	r.Database.Raw(`
		WITH dedup_scores AS (
			SELECT DISTINCT ON (root_id) root_id, rating
			FROM scores
			ORDER BY root_id, id DESC
		)
		SELECT s.rating AS name, COUNT(*)::int AS count
		FROM dedup_scores s
		JOIN roots r ON r.round_id = s.root_id
		WHERE r.date BETWEEN ? AND ?
		  AND s.rating <> ''
		GROUP BY s.rating
		ORDER BY count DESC
		LIMIT 8;
	`, dateFrom, dateTo).Scan(&resp.HallOfFame.CentcommVerdicts)

	// Top Captains (scores.captain)
	var capRows []NameCount
	r.Database.Raw(`
		WITH dedup_scores AS (
			SELECT DISTINCT ON (root_id) root_id, captain
			FROM scores
			ORDER BY root_id, id DESC
		)
		SELECT cap AS name, COUNT(*)::int AS count
		FROM (
			SELECT unnest(s.captain) AS cap
			FROM dedup_scores s
			JOIN roots r ON r.round_id = s.root_id
			WHERE r.date BETWEEN ? AND ?
			  AND cardinality(s.captain) > 0
		) t
		WHERE cap <> ''
		GROUP BY cap
		ORDER BY count DESC
		LIMIT 20;
	`, dateFrom, dateTo).Scan(&capRows)
	resp.HallOfFame.TopCaptains = mergeCanonicalNameCounts(capRows, true, 5)

	// Deadliest jobs (deaths vs manifest shifts; exclude AI/pAI which never log deaths and maintenance drones counted as Cyborg)
	var jobDeathRows []struct {
		Job    string
		Shifts int
		Deaths int
	}
	r.Database.Raw(`
		WITH sh AS (
			SELECT m.assigned_role AS job, COUNT(DISTINCT (m.root_id, replace(replace(lower(m.name), '&#39;', ''''), '&#34;', '"')))::int AS shifts
			FROM manifest_entries m
			JOIN roots r ON r.round_id = m.root_id
			WHERE r.date BETWEEN ? AND ?
			  AND m.assigned_role IN ?
			  AND m.assigned_role NOT IN ('AI', 'pAI')
			GROUP BY m.assigned_role
		),
		de AS (
			SELECT d.assigned_role AS job, COUNT(DISTINCT (d.root_id, replace(replace(lower(d.mind_name), '&#39;', ''''), '&#34;', '"')))::int AS deaths
			FROM deaths d
			JOIN roots r ON r.round_id = d.root_id
			WHERE r.date BETWEEN ? AND ?
			  AND d.assigned_role IN ?
			  AND d.assigned_role NOT IN ('AI', 'pAI')
			  AND d.mob_type NOT ILIKE '%/drone/%'
			  AND d.mind_name NOT LIKE 'maintenance drone%'
			  AND d.mind_name NOT LIKE 'syndicate drone%'
			GROUP BY d.assigned_role
		)
		SELECT sh.job, sh.shifts, COALESCE(de.deaths, 0)::int AS deaths
		FROM sh
		LEFT JOIN de USING (job);
	`, dateFrom, dateTo, crewPos, dateFrom, dateTo, crewPos).Scan(&jobDeathRows)

	buildJobStats := func(minShifts int, safestFirst bool, limit int) []JobDangerStat {
		out := make([]JobDangerStat, 0)
		for _, jr := range jobDeathRows {
			if jr.Shifts < minShifts {
				continue
			}
			dr := roundPct(jr.Deaths, jr.Shifts)
			sr := math.Round((100.0-dr)*10.0) / 10.0
			if sr < 0 {
				sr = 0
			}
			out = append(out, JobDangerStat{
				Job:          jr.Job,
				Department:   ClassifyDepartment(jr.Job),
				Shifts:       jr.Shifts,
				Deaths:       jr.Deaths,
				DeathRate:    dr,
				SurvivalRate: sr,
			})
		}
		sort.Slice(out, func(i, j int) bool {
			if out[i].DeathRate == out[j].DeathRate {
				return out[i].Shifts > out[j].Shifts
			}
			if safestFirst {
				return out[i].DeathRate < out[j].DeathRate
			}
			return out[i].DeathRate > out[j].DeathRate
		})
		if len(out) > limit {
			out = out[:limit]
		}
		return out
	}
	deadliest := buildJobStats(40, false, 8)
	if len(deadliest) < 5 {
		deadliest = buildJobStats(15, false, 8)
	}
	resp.HallOfFame.DeadliestJobs = deadliest

	safest := buildJobStats(40, true, 6)
	if len(safest) < 5 {
		safest = buildJobStats(15, true, 6)
	}
	resp.HallOfFame.SafestJobs = safest

	// Medals showcase
	var medalRows []struct {
		RoundID    int32
		Date       string
		Title      string
		Recipient  string
		TargetName string
		ParentName string
		Reason     string
	}
	r.Database.Raw(`
		SELECT m.root_id AS round_id, r.date::text AS date, m.medal_name AS title,
		       m.key AS recipient, m.target_name, m.parent_name, m.reason
		FROM medals m
		JOIN roots r ON r.round_id = m.root_id
		WHERE r.date BETWEEN ? AND ?
		ORDER BY m.root_id DESC, m.id DESC;
	`, dateFrom, dateTo).Scan(&medalRows)
	for _, md := range medalRows {
		resp.HallOfFame.Medals = append(resp.HallOfFame.Medals, MedalShowcaseItem{
			RoundID:    md.RoundID,
			Date:       trimDate(md.Date),
			Title:      CleanText(md.Title),
			Recipient:  NormalizeCkey(md.Recipient),
			TargetName: CleanText(md.TargetName),
			ParentName: CleanText(md.ParentName),
			Reason:     CleanText(md.Reason),
		})
	}

	// Achievements showcase (spread deterministically across the whole year)
	var achRows []struct {
		RoundID   int32
		Date      string
		Title     string
		Recipient string
		Name      string
		Desc      string
	}
	r.Database.Raw(`
		SELECT a.root_id AS round_id, r.date::text AS date, a.title, a.key AS recipient, a.name, a.desc
		FROM achievements a
		JOIN roots r ON r.round_id = a.root_id
		WHERE r.date BETWEEN ? AND ?
		ORDER BY a.root_id DESC, a.id DESC;
	`, dateFrom, dateTo).Scan(&achRows)
	for _, ac := range achRows {
		resp.HallOfFame.Achievements = append(resp.HallOfFame.Achievements, MedalShowcaseItem{
			RoundID:    ac.RoundID,
			Date:       trimDate(ac.Date),
			Title:      CleanText(ac.Title),
			Recipient:  NormalizeCkey(ac.Recipient),
			TargetName: CleanText(ac.Name),
			Reason:     CleanText(ac.Desc),
		})
	}

	// Memorable last phrases (spread deterministically across the whole year)
	var phraseRows []struct {
		RoundID      int32
		Date         string
		Author       string
		AssignedRole string
		LastPhrase   string
		TotalPhrases int
	}
	r.Database.Raw(`
		SELECT round_id, date, author, assigned_role, last_phrase, COUNT(*) OVER () AS total_phrases
		FROM (
			SELECT DISTINCT ON (d.root_id, lower(btrim(d.last_phrase)))
				d.root_id AS round_id,
				r.date::text AS date,
				d.mind_name AS author,
				d.assigned_role,
				d.last_phrase
			FROM deaths d
			JOIN roots r ON r.round_id = d.root_id
			WHERE r.date BETWEEN ? AND ?
			  AND btrim(d.last_phrase) <> ''
			  AND d.mind_name <> ''
			  AND lower(d.mind_name) <> 'unknown'
			ORDER BY d.root_id DESC, lower(btrim(d.last_phrase)), d.id
		) t
		ORDER BY md5(round_id::text || last_phrase), round_id, last_phrase
		LIMIT 160;
	`, dateFrom, dateTo).Scan(&phraseRows)
	if len(phraseRows) > 0 {
		resp.HallOfFame.TotalLastPhrases = phraseRows[0].TotalPhrases
	}
	for _, p := range phraseRows {
		resp.HallOfFame.LastPhrases = append(resp.HallOfFame.LastPhrases, QuoteItem{
			RoundID: p.RoundID,
			Date:    trimDate(p.Date),
			Author:  CleanText(p.Author),
			Role:    p.AssignedRole,
			Text:    CleanText(p.LastPhrase),
		})
	}

	// Keep slices non-nil in JSON
	if resp.HallOfFame.Medals == nil {
		resp.HallOfFame.Medals = []MedalShowcaseItem{}
	}
	if resp.HallOfFame.Achievements == nil {
		resp.HallOfFame.Achievements = []MedalShowcaseItem{}
	}
	if resp.HallOfFame.LastPhrases == nil {
		resp.HallOfFame.LastPhrases = []QuoteItem{}
	}
	if resp.HallOfFame.CentcommVerdicts == nil {
		resp.HallOfFame.CentcommVerdicts = []NameCount{}
	}
	if resp.HallOfFame.TopCaptains == nil {
		resp.HallOfFame.TopCaptains = []NameCount{}
	}
	if resp.HallOfFame.DeadliestJobs == nil {
		resp.HallOfFame.DeadliestJobs = []JobDangerStat{}
	}
	if resp.HallOfFame.SafestJobs == nil {
		resp.HallOfFame.SafestJobs = []JobDangerStat{}
	}
	if resp.Chronicles == nil {
		resp.Chronicles = []ChronicleItem{}
	}
	if resp.AntagMeta.TopStealTargets == nil {
		resp.AntagMeta.TopStealTargets = []StealTargetStat{}
	}
}

type peerIntEntry struct {
	name string
	val  int
}

type peerFloatEntry struct {
	name string
	val  float64
}

func buildRankedIntDist(entries []peerIntEntry, minVal, fallbackMinVal, minPeersForPrimary int) *RankedDist {
	filter := func(thresh int) []peerIntEntry {
		out := make([]peerIntEntry, 0, len(entries))
		for _, e := range entries {
			if e.val >= thresh {
				out = append(out, e)
			}
		}
		return out
	}
	filtered := filter(minVal)
	if len(filtered) < minPeersForPrimary && fallbackMinVal < minVal {
		filtered = filter(fallbackMinVal)
	}
	if len(filtered) == 0 {
		return nil
	}
	sort.Slice(filtered, func(i, j int) bool {
		if filtered[i].val == filtered[j].val {
			return filtered[i].name < filtered[j].name
		}
		return filtered[i].val > filtered[j].val
	})
	vals := make([]int, len(filtered))
	var sum int64
	for i, e := range filtered {
		vals[i] = e.val
		sum += int64(e.val)
	}
	return &RankedDist{
		ValuesDesc: vals,
		Mean:       math.Round((float64(sum)/float64(len(filtered)))*10) / 10,
		LeaderName: filtered[0].name,
		LeaderVal:  filtered[0].val,
	}
}

func buildRankedFloatDist(entries []peerFloatEntry, minPeers int) *RankedFloatDist {
	if len(entries) < minPeers || len(entries) == 0 {
		return nil
	}
	sort.Slice(entries, func(i, j int) bool {
		if entries[i].val == entries[j].val {
			return entries[i].name < entries[j].name
		}
		return entries[i].val > entries[j].val
	})
	vals := make([]float64, len(entries))
	var sum float64
	for i, e := range entries {
		vals[i] = e.val
		sum += e.val
	}
	return &RankedFloatDist{
		ValuesDesc: vals,
		Mean:       math.Round((sum/float64(len(entries)))*10) / 10,
		LeaderName: entries[0].name,
		LeaderVal:  entries[0].val,
	}
}

func fillPercentileDistributions(year int, dateFrom, dateTo string, dists *YearDistributions) {
	if dists == nil {
		return
	}
	crewPos := CrewPositions()
	soloRoles := ScoredSoloRoles()
	teamFactions := TeamAntagFactions()

	// 1. Crew shifts & active days per canonical character name
	var crewRows []struct {
		NormName string
		RawName  string
		Shifts   int
		Days     int
	}
	r.Database.Raw(`
		SELECT replace(replace(lower(m.name), '&#39;', ''''), '&#34;', '"') AS norm_name,
		       MIN(m.name) AS raw_name,
		       COUNT(DISTINCT m.root_id)::int AS shifts,
		       COUNT(DISTINCT r.date)::int AS days
		FROM manifest_entries m
		JOIN roots r ON r.round_id = m.root_id
		WHERE r.date BETWEEN ? AND ?
		  AND m.assigned_role IN ?
		  AND m.name <> ''
		  AND m.name NOT LIKE 'maintenance drone%'
		  AND m.name NOT LIKE 'syndicate drone%'
		GROUP BY norm_name;
	`, dateFrom, dateTo, crewPos).Scan(&crewRows)

	shiftsByChar := make(map[string]int, len(crewRows))
	displayByChar := make(map[string]string, len(crewRows))
	shiftEntries := make([]peerIntEntry, 0, len(crewRows))
	dayEntries := make([]peerIntEntry, 0, len(crewRows))
	for _, row := range crewRows {
		clean := CleanText(row.RawName)
		if isStationMobOrJunk(clean) {
			continue
		}
		shiftsByChar[row.NormName] = row.Shifts
		displayByChar[row.NormName] = clean
		shiftEntries = append(shiftEntries, peerIntEntry{name: clean, val: row.Shifts})
		dayEntries = append(dayEntries, peerIntEntry{name: clean, val: row.Days})
	}
	dists.CrewShifts = buildRankedIntDist(shiftEntries, 3, 1, 25)
	dists.ActiveDays = buildRankedIntDist(dayEntries, 3, 1, 25)

	// 2. Job shifts, Department shifts, and Unique jobs count per character
	var jobCharRows []struct {
		Job      string
		NormName string
		RawName  string
		Shifts   int
	}
	r.Database.Raw(`
		SELECT m.assigned_role AS job,
		       replace(replace(lower(m.name), '&#39;', ''''), '&#34;', '"') AS norm_name,
		       MIN(m.name) AS raw_name,
		       COUNT(DISTINCT m.root_id)::int AS shifts
		FROM manifest_entries m
		JOIN roots r ON r.round_id = m.root_id
		WHERE r.date BETWEEN ? AND ?
		  AND m.assigned_role <> ''
		  AND m.assigned_role <> 'MODE'
		  AND m.name <> ''
		  AND m.name NOT LIKE 'maintenance drone%'
		  AND m.name NOT LIKE 'syndicate drone%'
		GROUP BY m.assigned_role, norm_name;
	`, dateFrom, dateTo).Scan(&jobCharRows)

	byJob := make(map[string][]peerIntEntry)
	byDeptChar := make(map[string]map[string]int)
	uniqueJobsByChar := make(map[string]int)
	for _, jr := range jobCharRows {
		clean := CleanText(jr.RawName)
		if isStationMobOrJunk(clean) {
			continue
		}
		if displayByChar[jr.NormName] == "" {
			displayByChar[jr.NormName] = clean
		}
		byJob[jr.Job] = append(byJob[jr.Job], peerIntEntry{name: clean, val: jr.Shifts})

		dept := ClassifyDepartment(jr.Job)
		if byDeptChar[dept] == nil {
			byDeptChar[dept] = make(map[string]int)
		}
		byDeptChar[dept][jr.NormName] += jr.Shifts
		uniqueJobsByChar[jr.NormName]++
	}
	for job, entries := range byJob {
		if d := buildRankedIntDist(entries, 2, 1, 15); d != nil {
			dists.JobShifts[job] = d
		}
	}
	for dept, charMap := range byDeptChar {
		entries := make([]peerIntEntry, 0, len(charMap))
		for norm, cnt := range charMap {
			entries = append(entries, peerIntEntry{name: displayByChar[norm], val: cnt})
		}
		if d := buildRankedIntDist(entries, 3, 1, 15); d != nil {
			dists.DeptShifts[dept] = d
		}
	}
	uniqEntries := make([]peerIntEntry, 0, len(uniqueJobsByChar))
	for norm, cnt := range uniqueJobsByChar {
		if shiftsByChar[norm] >= 5 {
			uniqEntries = append(uniqEntries, peerIntEntry{name: displayByChar[norm], val: cnt})
		}
	}
	dists.UniqueJobs = buildRankedIntDist(uniqEntries, 1, 1, 1)

	// 3. Captain round finishes (scores.captain)
	var capRows []struct {
		Cap string
		Cnt int
	}
	r.Database.Raw(`
		WITH dedup_scores AS (
			SELECT DISTINCT ON (root_id) root_id, captain
			FROM scores
			ORDER BY root_id, id DESC
		)
		SELECT cap, COUNT(*)::int AS cnt
		FROM (
			SELECT unnest(s.captain) AS cap
			FROM dedup_scores s
			JOIN roots r ON r.round_id = s.root_id
			WHERE r.date BETWEEN ? AND ?
			  AND cardinality(s.captain) > 0
		) t
		WHERE cap <> ''
		GROUP BY cap;
	`, dateFrom, dateTo).Scan(&capRows)
	capMerged := make(map[string]*peerIntEntry)
	for _, cr := range capRows {
		clean := CleanText(cr.Cap)
		if isStationMobOrJunk(clean) {
			continue
		}
		k := CanonicalKey(clean)
		if e, ok := capMerged[k]; ok {
			e.val += cr.Cnt
		} else {
			capMerged[k] = &peerIntEntry{name: clean, val: cr.Cnt}
		}
	}
	capEntries := make([]peerIntEntry, 0, len(capMerged))
	for _, e := range capMerged {
		capEntries = append(capEntries, *e)
	}
	dists.CaptainFinishes = buildRankedIntDist(capEntries, 1, 1, 1)

	// 4. Deaths, Survival Rate, & Kills
	var deathPeerRows []struct {
		NormName    string
		RawName     string
		TotalDeaths int
		DiedRounds  int
	}
	r.Database.Raw(`
		WITH dedup_deaths AS (
			SELECT DISTINCT ON (d.root_id, replace(replace(lower(d.mind_name), '&#39;', ''''), '&#34;', '"'), d.time_of_death)
				d.root_id,
				replace(replace(lower(d.mind_name), '&#39;', ''''), '&#34;', '"') AS norm_name,
				d.mind_name AS raw_name
			FROM deaths d
			JOIN roots r ON r.round_id = d.root_id
			WHERE r.date BETWEEN ? AND ?
			  AND d.mind_name <> ''
			  AND lower(d.mind_name) <> 'unknown'
			ORDER BY d.root_id, replace(replace(lower(d.mind_name), '&#39;', ''''), '&#34;', '"'), d.time_of_death, d.id
		)
		SELECT norm_name,
		       MIN(raw_name) AS raw_name,
		       COUNT(*)::int AS total_deaths,
		       COUNT(DISTINCT root_id)::int AS died_rounds
		FROM dedup_deaths
		GROUP BY norm_name;
	`, dateFrom, dateTo).Scan(&deathPeerRows)

	diedByChar := make(map[string]int, len(deathPeerRows))
	deathEntries := make([]peerIntEntry, 0, len(deathPeerRows))
	for _, dr := range deathPeerRows {
		clean := CleanText(dr.RawName)
		if isStationMobOrJunk(clean) {
			continue
		}
		diedByChar[dr.NormName] = dr.DiedRounds
		deathEntries = append(deathEntries, peerIntEntry{name: clean, val: dr.TotalDeaths})
	}
	dists.Deaths = buildRankedIntDist(deathEntries, 3, 1, 25)

	// Exact survival rate against manifest rounds (matching fillPlayerDeaths)
	var manifestDiedRows []struct {
		NormName   string
		DiedRounds int
	}
	r.Database.Raw(`
		SELECT replace(replace(lower(m.name), '&#39;', ''''), '&#34;', '"') AS norm_name,
		       COUNT(DISTINCT m.root_id)::int AS died_rounds
		FROM manifest_entries m
		JOIN roots r ON r.round_id = m.root_id
		JOIN deaths d ON d.root_id = m.root_id
		 AND replace(replace(lower(d.mind_name), '&#39;', ''''), '&#34;', '"') = replace(replace(lower(m.name), '&#39;', ''''), '&#34;', '"')
		WHERE r.date BETWEEN ? AND ?
		  AND m.assigned_role IN ?
		  AND m.name <> ''
		GROUP BY norm_name;
	`, dateFrom, dateTo, crewPos).Scan(&manifestDiedRows)
	manifestDiedMap := make(map[string]int, len(manifestDiedRows))
	for _, mr := range manifestDiedRows {
		manifestDiedMap[mr.NormName] = mr.DiedRounds
	}
	survEntries := make([]peerFloatEntry, 0)
	for norm, shifts := range shiftsByChar {
		if shifts <= 10 {
			continue
		}
		died := manifestDiedMap[norm]
		if died > shifts {
			died = shifts
		}
		survEntries = append(survEntries, peerFloatEntry{
			name: displayByChar[norm],
			val:  roundPct(shifts-died, shifts),
		})
	}
	dists.SurvivalRate = buildRankedFloatDist(survEntries, 5)

	var killRows []struct {
		RawName string
		Kills   int
	}
	r.Database.Raw(`
		WITH dedup_deaths AS (
			SELECT DISTINCT ON (d.root_id, replace(replace(lower(d.mind_name), '&#39;', ''''), '&#34;', '"'), d.time_of_death)
				d.last_attacker_name
			FROM deaths d
			JOIN roots r ON r.round_id = d.root_id
			WHERE r.date BETWEEN ? AND ?
			  AND d.last_attacker_name <> ''
			  AND lower(d.last_attacker_name) <> 'unknown'
			  AND replace(replace(lower(d.last_attacker_name), '&#39;', ''''), '&#34;', '"') <> replace(replace(lower(d.mind_name), '&#39;', ''''), '&#34;', '"')
			ORDER BY d.root_id, replace(replace(lower(d.mind_name), '&#39;', ''''), '&#34;', '"'), d.time_of_death, d.id
		)
		SELECT last_attacker_name AS raw_name, COUNT(*)::int AS kills
		FROM dedup_deaths
		GROUP BY last_attacker_name;
	`, dateFrom, dateTo).Scan(&killRows)
	killMerged := make(map[string]*peerIntEntry)
	for _, kr := range killRows {
		clean := CleanText(kr.RawName)
		if isStationMobOrJunk(clean) {
			continue
		}
		k := CanonicalKey(clean)
		if e, ok := killMerged[k]; ok {
			e.val += kr.Kills
		} else {
			killMerged[k] = &peerIntEntry{name: clean, val: kr.Kills}
		}
	}
	killEntries := make([]peerIntEntry, 0, len(killMerged))
	for _, e := range killMerged {
		killEntries = append(killEntries, *e)
	}
	dists.Kills = buildRankedIntDist(killEntries, 2, 1, 20)

	// 5. Leave stats (StayedUntilEndRate & CryoCount)
	var leaveRows []struct {
		NormName    string
		RawName     string
		TotalLeaves int
		CryoLeaves  int
	}
	r.Database.Raw(`
		SELECT replace(replace(lower(l.name), '&#39;', ''''), '&#34;', '"') AS norm_name,
		       MIN(l.name) AS raw_name,
		       COUNT(DISTINCT l.root_id)::int AS total_leaves,
		       COUNT(DISTINCT l.root_id) FILTER (WHERE l.leave_type IN ('Cryopod', 'Ghosted in Cryopod'))::int AS cryo_leaves
		FROM leave_stats l
		JOIN roots r ON r.round_id = l.root_id
		WHERE r.date BETWEEN ? AND ?
		  AND l.name <> ''
		  AND EXISTS (
		      SELECT 1 FROM manifest_entries m
		      WHERE m.root_id = l.root_id
		        AND replace(replace(lower(m.name), '&#39;', ''''), '&#34;', '"') = replace(replace(lower(l.name), '&#39;', ''''), '&#34;', '"')
		        AND m.assigned_role IN ?
		  )
		GROUP BY norm_name;
	`, dateFrom, dateTo, crewPos).Scan(&leaveRows)
	leavesMap := make(map[string]int, len(leaveRows))
	cryoEntries := make([]peerIntEntry, 0, len(leaveRows))
	for _, lr := range leaveRows {
		leavesMap[lr.NormName] = lr.TotalLeaves
		clean := CleanText(lr.RawName)
		if lr.CryoLeaves > 0 && !isStationMobOrJunk(clean) {
			cryoEntries = append(cryoEntries, peerIntEntry{name: clean, val: lr.CryoLeaves})
		}
	}
	dists.CryoCount = buildRankedIntDist(cryoEntries, 3, 1, 20)

	stayedEntries := make([]peerFloatEntry, 0)
	for norm, shifts := range shiftsByChar {
		if shifts < 10 {
			continue
		}
		stayed := shifts - leavesMap[norm]
		if stayed < 0 {
			stayed = 0
		}
		stayedEntries = append(stayedEntries, peerFloatEntry{
			name: displayByChar[norm],
			val:  roundPct(stayed, shifts),
		})
	}
	dists.StayedUntilEndRate = buildRankedFloatDist(stayedEntries, 5)

	// 6. Targeted count
	var targetRows []struct {
		RawName string
		Cnt     int
	}
	r.Database.Raw(`
		SELECT ro.target_name AS raw_name, COUNT(*)::int AS cnt
		FROM role_objectives ro
		JOIN roles rl ON rl.id = ro.owner_id
		JOIN factions f ON f.id = rl.owner_id
		JOIN roots r ON r.round_id = f.root_id
		WHERE r.date BETWEEN ? AND ?
		  AND ro.target_name <> ''
		  AND ro.type NOT ILIKE '%protect%'
		GROUP BY ro.target_name;
	`, dateFrom, dateTo).Scan(&targetRows)
	targetMerged := make(map[string]*peerIntEntry)
	for _, tr := range targetRows {
		clean := CleanText(tr.RawName)
		if isStationMobOrJunk(clean) {
			continue
		}
		k := CanonicalKey(clean)
		if e, ok := targetMerged[k]; ok {
			e.val += tr.Cnt
		} else {
			targetMerged[k] = &peerIntEntry{name: clean, val: tr.Cnt}
		}
	}
	targetEntries := make([]peerIntEntry, 0, len(targetMerged))
	for _, e := range targetMerged {
		targetEntries = append(targetEntries, *e)
	}
	dists.TargetedCount = buildRankedIntDist(targetEntries, 2, 1, 20)

	// 7. Communication logs (announces + faxes)
	var commRows []struct {
		RawName string
		Total   int
		Faxes   int
	}
	r.Database.Raw(`
		SELECT c.author AS raw_name,
		       COUNT(*)::int AS total,
		       COUNT(*) FILTER (WHERE c.type = 'fax-station')::int AS faxes
		FROM communication_logs c
		JOIN roots r ON r.round_id = c.root_id
		WHERE r.date BETWEEN ? AND ?
		  AND c.author <> ''
		  AND c.type IN ('station', 'fax-station')
		GROUP BY c.author;
	`, dateFrom, dateTo).Scan(&commRows)
	commsMerged := make(map[string]*peerIntEntry)
	faxesMerged := make(map[string]*peerIntEntry)
	for _, cr := range commRows {
		clean := CleanText(cr.RawName)
		if isStationMobOrJunk(clean) {
			continue
		}
		k := CanonicalKey(clean)
		if e, ok := commsMerged[k]; ok {
			e.val += cr.Total
		} else {
			commsMerged[k] = &peerIntEntry{name: clean, val: cr.Total}
		}
		if cr.Faxes > 0 {
			if e, ok := faxesMerged[k]; ok {
				e.val += cr.Faxes
			} else {
				faxesMerged[k] = &peerIntEntry{name: clean, val: cr.Faxes}
			}
		}
	}
	commsEntries := make([]peerIntEntry, 0, len(commsMerged))
	for _, e := range commsMerged {
		commsEntries = append(commsEntries, *e)
	}
	faxesEntries := make([]peerIntEntry, 0, len(faxesMerged))
	for _, e := range faxesMerged {
		faxesEntries = append(faxesEntries, *e)
	}
	dists.CommsTotal = buildRankedIntDist(commsEntries, 2, 1, 20)
	dists.FaxesSent = buildRankedIntDist(faxesEntries, 1, 1, 1)

	// 8. Best cash & Worst damage per character/ckey
	richMinDate := dateFrom
	if year == 2023 && richMinDate < stats.TopRichStareDate {
		richMinDate = stats.TopRichStareDate
	}
	var richPeerRows []struct {
		Name string
		Cash float64
	}
	r.Database.Raw(`
		WITH dedup_scores AS (
			SELECT DISTINCT ON (root_id) root_id, richestkey, richestname, richestcash
			FROM scores
			ORDER BY root_id, id DESC
		)
		SELECT COALESCE(NULLIF(regexp_replace(lower(s.richestkey), '[^a-z0-9]', '', 'g'), ''), lower(s.richestname)) AS name,
		       MAX(s.richestcash)::float8 AS cash
		FROM dedup_scores s
		JOIN roots r ON r.round_id = s.root_id
		WHERE r.date BETWEEN ? AND ?
		  AND s.richestcash > 0
		  AND (s.richestkey <> '' OR s.richestname <> '')
		GROUP BY 1;
	`, richMinDate, dateTo).Scan(&richPeerRows)
	richEntries := make([]peerFloatEntry, 0, len(richPeerRows))
	for _, rr := range richPeerRows {
		richEntries = append(richEntries, peerFloatEntry{name: CleanText(rr.Name), val: rr.Cash})
	}
	dists.BestCash = buildRankedFloatDist(richEntries, 1)

	var dmgPeerRows []struct {
		Name string
		Dmg  int
	}
	r.Database.Raw(`
		WITH dedup_scores AS (
			SELECT DISTINCT ON (root_id) root_id, dmgestkey, dmgestname, dmgestdamage
			FROM scores
			ORDER BY root_id, id DESC
		)
		SELECT COALESCE(NULLIF(regexp_replace(lower(s.dmgestkey), '[^a-z0-9]', '', 'g'), ''), lower(s.dmgestname)) AS name,
		       MAX(s.dmgestdamage)::int AS dmg
		FROM dedup_scores s
		JOIN roots r ON r.round_id = s.root_id
		WHERE r.date BETWEEN ? AND ?
		  AND s.dmgestdamage > 0
		  AND (s.dmgestkey <> '' OR s.dmgestname <> '')
		GROUP BY 1;
	`, dateFrom, dateTo).Scan(&dmgPeerRows)
	dmgEntries := make([]peerIntEntry, 0, len(dmgPeerRows))
	for _, dr := range dmgPeerRows {
		dmgEntries = append(dmgEntries, peerIntEntry{name: CleanText(dr.Name), val: dr.Dmg})
	}
	dists.WorstDamage = buildRankedIntDist(dmgEntries, 1, 1, 1)

	// 9. Medals + Achievements per recipient key/name
	var awardRows []struct {
		Owner string
		Cnt   int
	}
	r.Database.Raw(`
		SELECT owner, SUM(cnt)::int AS cnt FROM (
			SELECT COALESCE(NULLIF(regexp_replace(lower(m.key), '[^a-z0-9]', '', 'g'), ''), lower(m.target_name)) AS owner,
			       COUNT(*)::int AS cnt
			FROM medals m
			JOIN roots r ON r.round_id = m.root_id
			WHERE r.date BETWEEN ? AND ?
			  AND (m.key <> '' OR m.target_name <> '')
			GROUP BY 1
			UNION ALL
			SELECT COALESCE(NULLIF(regexp_replace(lower(a.key), '[^a-z0-9]', '', 'g'), ''), lower(a.name)) AS owner,
			       COUNT(*)::int AS cnt
			FROM achievements a
			JOIN roots r ON r.round_id = a.root_id
			WHERE r.date BETWEEN ? AND ?
			  AND (a.key <> '' OR a.name <> '')
			GROUP BY 1
		) u
		WHERE owner <> ''
		GROUP BY owner;
	`, dateFrom, dateTo, dateFrom, dateTo).Scan(&awardRows)
	awardEntries := make([]peerIntEntry, 0, len(awardRows))
	for _, ar := range awardRows {
		awardEntries = append(awardEntries, peerIntEntry{name: ar.Owner, val: ar.Cnt})
	}
	dists.AwardsTotal = buildRankedIntDist(awardEntries, 1, 1, 1)

	// 10. Antagonist distributions (matching fillPlayerAntag logic exactly)
	var antagRaw []struct {
		MindCkey    string
		RoundID     int32
		FactionID   int32
		FactionName string
		RoleName    string
		Win         int
		IsScored    int
	}
	r.Database.Raw(`
		SELECT DISTINCT ON (rl.mind_ckey, f.root_id, rl.role_name, f.faction_name)
			rl.mind_ckey,
			f.root_id AS round_id,
			f.id AS faction_id,
			f.faction_name,
			rl.role_name,
			(CASE WHEN f.faction_name = 'Shadowlings' THEN f.victory
			      WHEN f.faction_name IN ? THEN f.victory
			      WHEN rl.role_name IN ? THEN rl.victory
			      ELSE rl.victory END) AS win,
			(CASE WHEN f.faction_name IN ? OR rl.role_name IN ? THEN 1 ELSE 0 END) AS is_scored
		FROM roles rl
		JOIN factions f ON f.id = rl.owner_id
		JOIN roots r ON r.round_id = f.root_id
		WHERE r.date BETWEEN ? AND ?
		  AND rl.mind_ckey <> ''
		  AND f.faction_name NOT IN ?
		ORDER BY rl.mind_ckey, f.root_id, rl.role_name, f.faction_name, rl.id;
	`, teamFactions, soloRoles, teamFactions, soloRoles, dateFrom, dateTo, NonAntagFactions()).Scan(&antagRaw)

	type rfKey struct{ roundID, factionID int32 }
	type antagAcc struct {
		rounds         map[int32]struct{}
		scoredRounds   map[int32]int
		scoredFactions map[rfKey]int
		roleRounds     map[string]map[int32]struct{}
	}
	byCkey := make(map[string]*antagAcc)
	for _, ar := range antagRaw {
		acc, ok := byCkey[ar.MindCkey]
		if !ok {
			acc = &antagAcc{
				rounds:         make(map[int32]struct{}),
				scoredRounds:   make(map[int32]int),
				scoredFactions: make(map[rfKey]int),
				roleRounds:     make(map[string]map[int32]struct{}),
			}
			byCkey[ar.MindCkey] = acc
		}
		acc.rounds[ar.RoundID] = struct{}{}
		if acc.roleRounds[ar.RoleName] == nil {
			acc.roleRounds[ar.RoleName] = make(map[int32]struct{})
		}
		acc.roleRounds[ar.RoleName][ar.RoundID] = struct{}{}

		if ar.IsScored == 1 {
			prev, exists := acc.scoredRounds[ar.RoundID]
			if !exists || ar.Win > prev {
				acc.scoredRounds[ar.RoundID] = ar.Win
			}
			fk := rfKey{ar.RoundID, ar.FactionID}
			if _, exists := acc.scoredFactions[fk]; !exists {
				acc.scoredFactions[fk] = ar.Win
			}
		}
	}

	antagRoundEntries := make([]peerIntEntry, 0, len(byCkey))
	wrEntries8 := make([]peerFloatEntry, 0)
	wrEntries5 := make([]peerFloatEntry, 0)
	deltaEntries := make([]peerIntEntry, 0)
	byAntagRole := make(map[string][]peerIntEntry)

	for ckey, acc := range byCkey {
		antagRoundEntries = append(antagRoundEntries, peerIntEntry{name: ckey, val: len(acc.rounds)})
		for roleName, rset := range acc.roleRounds {
			byAntagRole[roleName] = append(byAntagRole[roleName], peerIntEntry{name: ckey, val: len(rset)})
		}
		if len(acc.scoredRounds) >= 5 {
			wins := 0
			for _, w := range acc.scoredRounds {
				if w == 1 {
					wins++
				}
			}
			wr := roundPct(wins, len(acc.scoredRounds))
			wrEntries5 = append(wrEntries5, peerFloatEntry{name: ckey, val: wr})
			if len(acc.scoredRounds) >= 8 {
				wrEntries8 = append(wrEntries8, peerFloatEntry{name: ckey, val: wr})
			}
		}
		delta := 0
		for _, w := range acc.scoredFactions {
			if w == 1 {
				delta += 25
			} else {
				delta -= 30
			}
		}
		if delta > 0 {
			deltaEntries = append(deltaEntries, peerIntEntry{name: ckey, val: delta})
		}
	}
	dists.AntagRounds = buildRankedIntDist(antagRoundEntries, 1, 1, 1)
	if len(wrEntries8) >= 10 {
		dists.AntagWinrate = buildRankedFloatDist(wrEntries8, 5)
	} else {
		dists.AntagWinrate = buildRankedFloatDist(wrEntries5, 3)
	}
	dists.YearMMRDelta = buildRankedIntDist(deltaEntries, 1, 1, 1)
	for roleName, entries := range byAntagRole {
		if d := buildRankedIntDist(entries, 2, 1, 15); d != nil {
			dists.AntagRoleCounts[roleName] = d
		}
	}

	// TC spent, Completed objectives, Ling victims
	var tcRows []struct {
		Ckey string
		Val  int
	}
	r.Database.Raw(`
		SELECT rl.mind_ckey AS ckey, COALESCE(SUM(ui.spent_tc), 0)::int AS val
		FROM uplink_infos ui
		JOIN roles rl ON rl.id = ui.role_id
		JOIN factions f ON f.id = rl.owner_id
		JOIN roots r ON r.round_id = f.root_id
		WHERE r.date BETWEEN ? AND ? AND rl.mind_ckey <> ''
		GROUP BY rl.mind_ckey
		HAVING COALESCE(SUM(ui.spent_tc), 0) > 0;
	`, dateFrom, dateTo).Scan(&tcRows)
	tcEntries := make([]peerIntEntry, 0, len(tcRows))
	for _, tr := range tcRows {
		tcEntries = append(tcEntries, peerIntEntry{name: tr.Ckey, val: tr.Val})
	}
	dists.TCSpent = buildRankedIntDist(tcEntries, 1, 1, 1)

	var objRows []struct {
		Ckey string
		Val  int
	}
	r.Database.Raw(`
		SELECT rl.mind_ckey AS ckey, COUNT(*)::int AS val
		FROM role_objectives ro
		JOIN roles rl ON rl.id = ro.owner_id
		JOIN factions f ON f.id = rl.owner_id
		JOIN roots r ON r.round_id = f.root_id
		WHERE r.date BETWEEN ? AND ?
		  AND rl.mind_ckey <> ''
		  AND ro.completed IN ?
		GROUP BY rl.mind_ckey;
	`, dateFrom, dateTo, stats.ObjectiveWIN).Scan(&objRows)
	objEntries := make([]peerIntEntry, 0, len(objRows))
	for _, or := range objRows {
		objEntries = append(objEntries, peerIntEntry{name: or.Ckey, val: or.Val})
	}
	dists.ObjectivesDone = buildRankedIntDist(objEntries, 2, 1, 15)

	var lingRows []struct {
		Ckey string
		Val  int
	}
	r.Database.Raw(`
		SELECT rl.mind_ckey AS ckey, COALESCE(SUM(ci.victims_number), 0)::int AS val
		FROM changeling_infos ci
		JOIN roles rl ON rl.id = ci.role_id
		JOIN factions f ON f.id = rl.owner_id
		JOIN roots r ON r.round_id = f.root_id
		WHERE r.date BETWEEN ? AND ? AND rl.mind_ckey <> ''
		GROUP BY rl.mind_ckey
		HAVING COALESCE(SUM(ci.victims_number), 0) > 0;
	`, dateFrom, dateTo).Scan(&lingRows)
	lingEntries := make([]peerIntEntry, 0, len(lingRows))
	for _, lr := range lingRows {
		lingEntries = append(lingEntries, peerIntEntry{name: lr.Ckey, val: lr.Val})
	}
	dists.LingVictims = buildRankedIntDist(lingEntries, 1, 1, 1)

	var activeCkeys []string
	r.Database.Raw(`
		SELECT DISTINCT ckey FROM (
			SELECT rl.mind_ckey AS ckey
			FROM roles rl
			JOIN factions f ON f.id = rl.owner_id
			JOIN roots r ON r.round_id = f.root_id
			WHERE r.date BETWEEN ? AND ? AND rl.mind_ckey <> ''
			UNION
			SELECT regexp_replace(lower(a.key), '[^a-z0-9]', '', 'g') AS ckey
			FROM achievements a
			JOIN roots r ON r.round_id = a.root_id
			WHERE r.date BETWEEN ? AND ? AND a.key <> ''
			UNION
			SELECT regexp_replace(lower(m.key), '[^a-z0-9]', '', 'g') AS ckey
			FROM medals m
			JOIN roots r ON r.round_id = m.root_id
			WHERE r.date BETWEEN ? AND ? AND m.key <> ''
			UNION
			SELECT regexp_replace(lower(s.richestkey), '[^a-z0-9]', '', 'g') AS ckey
			FROM scores s
			JOIN roots r ON r.round_id = s.root_id
			WHERE r.date BETWEEN ? AND ? AND s.richestkey <> ''
			UNION
			SELECT regexp_replace(lower(s.dmgestkey), '[^a-z0-9]', '', 'g') AS ckey
			FROM scores s
			JOIN roots r ON r.round_id = s.root_id
			WHERE r.date BETWEEN ? AND ? AND s.dmgestkey <> ''
		) t
		WHERE ckey <> '';
	`, dateFrom, dateTo, dateFrom, dateTo, dateFrom, dateTo, dateFrom, dateTo, dateFrom, dateTo).Scan(&activeCkeys)
	activeSet := make(map[string]struct{}, len(activeCkeys))
	for _, ck := range activeCkeys {
		if norm := NormalizeCkey(ck); norm != "" {
			activeSet[norm] = struct{}{}
		}
	}
	if eb := GetErroYearBundle(year); eb != nil {
		for ck := range eb.ArenaPlayers {
			if norm := NormalizeCkey(ck); norm != "" {
				activeSet[norm] = struct{}{}
			}
		}
	}

	var mmrRows []struct {
		Ckey string
		MMR  int
	}
	r.Database.Raw(`
		SELECT ckey, mmr::int AS mmr
		FROM players
		WHERE mmr > 0;
	`).Scan(&mmrRows)
	mmrEntries := make([]peerIntEntry, 0, len(mmrRows))
	for _, mr := range mmrRows {
		if _, ok := activeSet[NormalizeCkey(mr.Ckey)]; !ok {
			continue
		}
		mmrEntries = append(mmrEntries, peerIntEntry{name: mr.Ckey, val: mr.MMR})
	}
	dists.MMRGlobal = buildRankedIntDist(mmrEntries, 1, 1, 1)
}

func filterPositiveCounts(items []NameCount) []NameCount {
	out := make([]NameCount, 0, len(items))
	for _, it := range items {
		if it.Count > 0 {
			out = append(out, it)
		}
	}
	return out
}
