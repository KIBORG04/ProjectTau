package wrapped

import (
	"fmt"
	"sort"
	"strings"
	"sync"
	"time"

	r "ssstatistics/internal/repository"
	"ssstatistics/internal/service/stats"
)

const serverCacheTTL = 30 * time.Minute

// YearDistributions holds sorted ascending distributions used for fast percentile badges.
type YearDistributions struct {
	CharShiftsAsc  []int
	AntagRoundsAsc []int
	PlayerMMRsAsc  []int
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
	dists := &YearDistributions{}

	if err := fillServerOverviewAndChaos(resp, year, dateFrom, dateTo); err != nil {
		return nil, err
	}
	fillServerDistributions(resp, dateFrom, dateTo, nextYear)
	fillServerHeatmap(resp, dateFrom, dateTo)
	fillServerAntagMeta(resp, dateFrom, dateTo)
	fillServerDemocracy(resp, dateFrom, dateTo)
	fillServerHallOfFame(resp, year, dateFrom, dateTo, dists)
	fillPercentileDistributions(dateFrom, dateTo, dists)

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
		MessCleaned        int64
		PowerLossEvents    int64
		EventsEndured      int64
		ClownAbuse         int64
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
			COALESCE(SUM(s.mess), 0)::bigint AS mess_cleaned,
			COALESCE(SUM(s.powerloss), 0)::bigint AS power_loss_events,
			COALESCE(SUM(s.eventsendured), 0)::bigint AS events_endured,
			COALESCE(SUM(s.clownabuse), 0)::bigint AS clown_abuse,
			COALESCE(SUM(s.destranomaly), 0)::bigint AS anomalies_destroyed,
			COALESCE(SUM(s.opkilled), 0)::bigint AS ops_killed,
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
		resp.Overview.AvgCrewPerRound = int(agg.CrewTotal / int64(agg.TotalRounds))
	}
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
	resp.ChaosEconomy.MessCleaned = agg.MessCleaned
	resp.ChaosEconomy.PowerLossEvents = agg.PowerLossEvents
	resp.ChaosEconomy.EventsEndured = agg.EventsEndured
	resp.ChaosEconomy.ClownAbuse = agg.ClownAbuse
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
		CrewTotal   int64
	}
	r.Database.Raw(`
		WITH dedup_scores AS (
			SELECT DISTINCT ON (root_id) root_id, crew_total
			FROM scores
			ORDER BY root_id, id DESC
		)
		SELECT COUNT(r.round_id)::int AS total_rounds,
		       COALESCE(SUM(s.crew_total), 0)::bigint AS crew_total
		FROM roots r
		LEFT JOIN dedup_scores s ON s.root_id = r.round_id
		WHERE r.date BETWEEN ? AND ?;
	`, prevFrom, prevTo).Scan(&prevAgg)
	if prevAgg.TotalRounds > 0 {
		prevAvg := int(prevAgg.CrewTotal / int64(prevAgg.TotalRounds))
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
		  AND rl.mind_ckey <> '';
	`, dateFrom, dateTo).Scan(&resp.Overview.UniqueAntagCkeys)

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
	resp.Overview.LongestRound = RecordRound{
		RoundID: longest.RoundID,
		Date:    trimDate(longest.Date),
		Value:   float64(longest.Mins),
		Label:   longest.Duration,
		SubText: fmt.Sprintf("%s · %s", NormalizeMapName(longest.Map), longest.Mode),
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
		EMPsCount          int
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
			(SELECT COUNT(*) FROM communication_logs c JOIN roots r ON r.round_id = c.root_id WHERE r.date BETWEEN ? AND ? AND c.type = 'station')::int AS station_announces;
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

	// Bloodiest round (most deaths)
	var bloodRow struct {
		RoundID int32
		Date    string
		Map     string
		Mode    string
		Deaths  int
	}
	r.Database.Raw(`
		SELECT r.round_id, r.date::text AS date, r.map, r.mode, COUNT(d.id)::int AS deaths
		FROM deaths d
		JOIN roots r ON r.round_id = d.root_id
		WHERE r.date BETWEEN ? AND ?
		GROUP BY r.round_id, r.date, r.map, r.mode
		ORDER BY deaths DESC
		LIMIT 1;
	`, dateFrom, dateTo).Scan(&bloodRow)
	if bloodRow.RoundID > 0 {
		resp.ChaosEconomy.BloodiestRound = RecordRound{
			RoundID: bloodRow.RoundID,
			Date:    trimDate(bloodRow.Date),
			Value:   float64(bloodRow.Deaths),
			Label:   fmt.Sprintf("%d смертей", bloodRow.Deaths),
			SubText: fmt.Sprintf("%s · %s", NormalizeMapName(bloodRow.Map), bloodRow.Mode),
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
			COALESCE(ROUND(AVG(s.crew_total)), 0)::int AS avg_crew,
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
			COALESCE(ROUND(AVG(s.crew_total)), 0)::int AS avg_crew,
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

func fillServerHeatmap(resp *ServerWrappedResponse, dateFrom, dateTo string) {
	resp.Heatmap.MapName = "Box Station (Z=2)"

	type mapCoordRow struct {
		MapName string
		X       int
		Y       int
		Count   int
	}
	supportedOrder := []string{"Box Station", "Gamma Station", "Falcon Station", "Prometheus Station"}
	type coordKey struct{ x, y int }
	type mapAcc struct {
		deaths map[coordKey]int
		exps   map[coordKey]int
		emps   map[coordKey]int
	}
	accByMap := make(map[string]*mapAcc, len(supportedOrder))
	for _, m := range supportedOrder {
		accByMap[m] = &mapAcc{
			deaths: make(map[coordKey]int),
			exps:   make(map[coordKey]int),
			emps:   make(map[coordKey]int),
		}
	}

	var deathRows []mapCoordRow
	r.Database.Raw(`
		SELECT r.map AS map_name, d.death_x AS x, d.death_y AS y, COUNT(*)::int AS count
		FROM deaths d
		JOIN roots r ON r.round_id = d.root_id
		WHERE r.date BETWEEN ? AND ?
		  AND (r.map LIKE 'Box Station%' OR r.map LIKE 'Gamma Station%' OR r.map LIKE 'Falcon Station%' OR r.map LIKE 'Prometheus Station%')
		  AND d.death_z = 2
		  AND d.death_x BETWEEN 1 AND 255
		  AND d.death_y BETWEEN 1 AND 255
		GROUP BY r.map, d.death_x, d.death_y;
	`, dateFrom, dateTo).Scan(&deathRows)
	for _, row := range deathRows {
		if acc, ok := accByMap[NormalizeMapName(row.MapName)]; ok {
			acc.deaths[coordKey{row.X, row.Y}] += row.Count
		}
	}

	var expRows []mapCoordRow
	r.Database.Raw(`
		SELECT r.map AS map_name, e.epicenter_x AS x, e.epicenter_y AS y, COUNT(*)::int AS count
		FROM explosions e
		JOIN roots r ON r.round_id = e.root_id
		WHERE r.date BETWEEN ? AND ?
		  AND (r.map LIKE 'Box Station%' OR r.map LIKE 'Gamma Station%' OR r.map LIKE 'Falcon Station%' OR r.map LIKE 'Prometheus Station%')
		  AND e.epicenter_z = 2
		  AND e.epicenter_x BETWEEN 1 AND 255
		  AND e.epicenter_y BETWEEN 1 AND 255
		GROUP BY r.map, e.epicenter_x, e.epicenter_y;
	`, dateFrom, dateTo).Scan(&expRows)
	for _, row := range expRows {
		if acc, ok := accByMap[NormalizeMapName(row.MapName)]; ok {
			acc.exps[coordKey{row.X, row.Y}] += row.Count
		}
	}

	var empRows []mapCoordRow
	r.Database.Raw(`
		SELECT r.map AS map_name, e.epicenter_x AS x, e.epicenter_y AS y, COUNT(*)::int AS count
		FROM emp_explosions e
		JOIN roots r ON r.round_id = e.root_id
		WHERE r.date BETWEEN ? AND ?
		  AND (r.map LIKE 'Box Station%' OR r.map LIKE 'Gamma Station%' OR r.map LIKE 'Falcon Station%' OR r.map LIKE 'Prometheus Station%')
		  AND e.epicenter_z = 2
		  AND e.epicenter_x BETWEEN 1 AND 255
		  AND e.epicenter_y BETWEEN 1 AND 255
		GROUP BY r.map, e.epicenter_x, e.epicenter_y;
	`, dateFrom, dateTo).Scan(&empRows)
	for _, row := range empRows {
		if acc, ok := accByMap[NormalizeMapName(row.MapName)]; ok {
			acc.emps[coordKey{row.X, row.Y}] += row.Count
		}
	}

	toPoints := func(m map[coordKey]int) ([]HeatPoint, int) {
		pts := make([]HeatPoint, 0, len(m))
		total := 0
		for k, cnt := range m {
			pts = append(pts, HeatPoint{X: k.x, Y: k.y, Count: cnt})
			total += cnt
		}
		sort.Slice(pts, func(i, j int) bool {
			if pts[i].Count == pts[j].Count {
				if pts[i].X == pts[j].X {
					return pts[i].Y < pts[j].Y
				}
				return pts[i].X < pts[j].X
			}
			return pts[i].Count > pts[j].Count
		})
		return pts, total
	}

	resp.Heatmap.Maps = make([]MapHeatLayer, 0, len(supportedOrder))
	for _, normMap := range supportedOrder {
		acc := accByMap[normMap]
		dPts, dTot := toPoints(acc.deaths)
		exPts, exTot := toPoints(acc.exps)
		emPts, emTot := toPoints(acc.emps)

		if normMap != "Box Station" && dTot+exTot+emTot == 0 {
			continue
		}
		key, title, imgURL := StationMapImage(normMap)
		layer := MapHeatLayer{
			MapKey:          key,
			Title:           title,
			ImageURL:        imgURL,
			TotalDeaths:     dTot,
			TotalExplodes:   exTot,
			TotalEMPs:       emTot,
			DeathPoints:     dPts,
			ExplosionPoints: exPts,
			EMPPoints:       emPts,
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
}

func fillServerAntagMeta(resp *ServerWrappedResponse, dateFrom, dateTo string) {
	// Total rounds that had at least one antagonist faction/role
	r.Database.Raw(`
		SELECT COUNT(DISTINCT f.root_id)::int
		FROM factions f
		JOIN roots r ON r.round_id = f.root_id
		WHERE r.date BETWEEN ? AND ?;
	`, dateFrom, dateTo).Scan(&resp.AntagMeta.TotalAntagRounds)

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
	`, dateFrom, dateTo, stats.TeamlRoles).Scan(&rawFactions)

	for _, rf := range rawFactions {
		resp.AntagMeta.TeamFactions = append(resp.AntagMeta.TeamFactions, AntagStat{
			Name:    rf.Name,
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
		) t
		GROUP BY bundlename
		ORDER BY count DESC
		LIMIT 10;
	`, stats.TeamlRoles, soloRoles, dateFrom, dateTo).Scan(&uplinkRows)
	for _, u := range uplinkRows {
		resp.AntagMeta.TopUplinkItems = append(resp.AntagMeta.TopUplinkItems, PurchaseStat{
			Name:      CleanText(u.Name),
			Count:     u.Count,
			Wins:      u.Wins,
			Winrate:   roundPct(u.Wins, u.Count),
			TotalCost: u.TotalCost,
		})
	}

	// Top Changeling Powers
	var lingRows []struct {
		Name      string
		Count     int
		Wins      int
		TotalCost int
	}
	r.Database.Raw(`
		SELECT cp.power_name AS name,
		       COUNT(*)::int AS count,
		       COALESCE(SUM(rl.victory), 0)::int AS wins,
		       COALESCE(SUM(cp.cost), 0)::int AS total_cost
		FROM changeling_purchases cp
		JOIN changeling_infos ci ON ci.id = cp.changeling_info_id
		JOIN roles rl ON rl.id = ci.role_id
		JOIN factions f ON f.id = rl.owner_id
		JOIN roots r ON r.round_id = f.root_id
		WHERE r.date BETWEEN ? AND ? AND cp.power_name <> ''
		GROUP BY cp.power_name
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

	// Top Wizard Spells
	var wizRows []struct {
		Name      string
		Count     int
		Wins      int
		TotalCost int
	}
	r.Database.Raw(`
		SELECT wp.power_name AS name,
		       COUNT(*)::int AS count,
		       COALESCE(SUM(rl.victory), 0)::int AS wins,
		       COALESCE(SUM(wp.cost), 0)::int AS total_cost
		FROM wizard_purchases wp
		JOIN wizard_infos wi ON wi.id = wp.wizard_info_id
		JOIN roles rl ON rl.id = wi.role_id
		JOIN factions f ON f.id = rl.owner_id
		JOIN roots r ON r.round_id = f.root_id
		WHERE r.date BETWEEN ? AND ? AND wp.power_name <> ''
		GROUP BY wp.power_name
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

	rites := []NameCount{
		{Name: "Обращение", Count: cultAgg.Convert},
		{Name: "Жертвоприношение", Count: cultAgg.Sacrifice + cultAgg.Freesacrifice},
		{Name: "Создание Меча", Count: cultAgg.CreateSword},
		{Name: "Призыв Талисмана", Count: cultAgg.Talisman},
		{Name: "Призыв Камня Душ", Count: cultAgg.Soulstone},
		{Name: "Силовая Аура", Count: cultAgg.GiveForcearmor},
		{Name: "Призыв Оболочки", Count: cultAgg.Constructshell},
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

	// Top rated rounds
	var topRounds []struct {
		RoundID   int32
		Date      string
		Mode      string
		Map       string
		Val       float64
		CrewTotal int
	}
	r.Database.Raw(`
		WITH dedup_scores AS (
			SELECT DISTINCT ON (root_id) root_id, crew_total
			FROM scores
			ORDER BY root_id, id DESC
		)
		SELECT r.round_id, r.date::text AS date, r.mode, r.map, rv.value::float8 AS val, COALESCE(s.crew_total, 0)::int AS crew_total
		FROM ratings ra
		JOIN rating_values rv ON rv.rating_id = ra.id AND rv.key = 'generic_rating'
		JOIN roots r ON r.round_id = ra.root_id
		LEFT JOIN dedup_scores s ON s.root_id = r.round_id
		WHERE r.date BETWEEN ? AND ?
		ORDER BY rv.value DESC, crew_total DESC, r.round_id DESC
		LIMIT 4;
	`, dateFrom, dateTo).Scan(&topRounds)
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

func fillServerHallOfFame(resp *ServerWrappedResponse, year int, dateFrom, dateTo string, dists *YearDistributions) {
	crewPos := CrewPositions()
	soloRoles := ScoredSoloRoles()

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
		) t
		GROUP BY mind_ckey
		ORDER BY count DESC;
	`, stats.TeamlRoles, soloRoles, dateFrom, dateTo, stats.TeamlRoles, soloRoles).Scan(&ckeyRows)

	if dists != nil {
		antagCounts := make([]int, 0, len(ckeyRows))
		for _, row := range ckeyRows {
			antagCounts = append(antagCounts, row.Count)
		}
		sort.Ints(antagCounts)
		dists.AntagRoundsAsc = antagCounts
	}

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

	// Species distribution (merge empty into Human, include Assistant & Blueshield Officer)
	var rawSpecies []NameCount
	r.Database.Raw(`
		SELECT COALESCE(NULLIF(species, ''), 'Human') AS name, COUNT(*)::int AS count
		FROM (
			SELECT DISTINCT ON (m.root_id, replace(replace(lower(m.name), '&#39;', ''''), '&#34;', '"')) m.species
			FROM manifest_entries m
			JOIN roots r ON r.round_id = m.root_id
			WHERE r.date BETWEEN ? AND ?
			  AND m.assigned_role IN ?
			  AND m.name <> ''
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

	// Deadliest jobs (deaths vs manifest shifts)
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
			GROUP BY m.assigned_role
		),
		de AS (
			SELECT d.assigned_role AS job, COUNT(DISTINCT (d.root_id, replace(replace(lower(d.mind_name), '&#39;', ''''), '&#34;', '"')))::int AS deaths
			FROM deaths d
			JOIN roots r ON r.round_id = d.root_id
			WHERE r.date BETWEEN ? AND ?
			  AND d.assigned_role IN ?
			GROUP BY d.assigned_role
		)
		SELECT sh.job, sh.shifts, COALESCE(de.deaths, 0)::int AS deaths
		FROM sh
		LEFT JOIN de USING (job);
	`, dateFrom, dateTo, crewPos, dateFrom, dateTo, crewPos).Scan(&jobDeathRows)

	buildDeadliest := func(minShifts int) []JobDangerStat {
		out := make([]JobDangerStat, 0)
		for _, jr := range jobDeathRows {
			if jr.Shifts < minShifts {
				continue
			}
			out = append(out, JobDangerStat{
				Job:        jr.Job,
				Department: ClassifyDepartment(jr.Job),
				Shifts:     jr.Shifts,
				Deaths:     jr.Deaths,
				DeathRate:  roundPct(jr.Deaths, jr.Shifts),
			})
		}
		sort.Slice(out, func(i, j int) bool {
			if out[i].DeathRate == out[j].DeathRate {
				return out[i].Shifts > out[j].Shifts
			}
			return out[i].DeathRate > out[j].DeathRate
		})
		if len(out) > 8 {
			out = out[:8]
		}
		return out
	}
	deadliest := buildDeadliest(40)
	if len(deadliest) < 5 {
		deadliest = buildDeadliest(15)
	}
	resp.HallOfFame.DeadliestJobs = deadliest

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
		WHERE r.date BETWEEN ? AND ? AND m.reason <> ''
		ORDER BY char_length(m.reason) DESC, m.root_id DESC
		LIMIT 6;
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
		WHERE r.date BETWEEN ? AND ? AND a.title <> ''
		ORDER BY md5(a.root_id::text || a.title || a.key)
		LIMIT 16;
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
	}
	r.Database.Raw(`
		SELECT round_id, date, author, assigned_role, last_phrase
		FROM (
			SELECT DISTINCT ON (d.root_id, lower(d.last_phrase))
				d.root_id AS round_id,
				r.date::text AS date,
				d.mind_name AS author,
				d.assigned_role,
				d.last_phrase
			FROM deaths d
			JOIN roots r ON r.round_id = d.root_id
			WHERE r.date BETWEEN ? AND ?
			  AND char_length(d.last_phrase) BETWEEN 10 AND 140
			  AND d.mind_name <> ''
			  AND lower(d.mind_name) <> 'unknown'
			ORDER BY d.root_id DESC, lower(d.last_phrase)
		) t
		ORDER BY md5(round_id::text || last_phrase)
		LIMIT 24;
	`, dateFrom, dateTo).Scan(&phraseRows)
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
	if resp.Chronicles == nil {
		resp.Chronicles = []ChronicleItem{}
	}
	if resp.AntagMeta.TopStealTargets == nil {
		resp.AntagMeta.TopStealTargets = []StealTargetStat{}
	}
}

func fillPercentileDistributions(dateFrom, dateTo string, dists *YearDistributions) {
	if dists == nil {
		return
	}
	crewPos := CrewPositions()
	r.Database.Raw(`
		SELECT cnt FROM (
			SELECT COUNT(DISTINCT m.root_id)::int AS cnt
			FROM manifest_entries m
			JOIN roots r ON r.round_id = m.root_id
			WHERE r.date BETWEEN ? AND ?
			  AND m.assigned_role IN ?
			  AND m.name <> ''
			  AND m.name NOT LIKE 'maintenance drone%'
			  AND m.name NOT LIKE 'syndicate drone%'
			GROUP BY replace(replace(lower(m.name), '&#39;', ''''), '&#34;', '"')
			HAVING COUNT(DISTINCT m.root_id) >= 2
		) t
		ORDER BY cnt ASC;
	`, dateFrom, dateTo, crewPos).Scan(&dists.CharShiftsAsc)

	r.Database.Raw(`
		SELECT mmr::int
		FROM players
		WHERE mmr > 0
		ORDER BY mmr ASC;
	`).Scan(&dists.PlayerMMRsAsc)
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
