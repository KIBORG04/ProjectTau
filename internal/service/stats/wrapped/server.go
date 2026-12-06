package wrapped

import (
	"fmt"
	"sort"
	"strings"
	"sync"
	"time"

	"golang.org/x/exp/slices"
	r "ssstatistics/internal/repository"
	"ssstatistics/internal/service/stats"
)

const serverCacheTTL = 30 * time.Minute

type cachedServerWrapped struct {
	data      *ServerWrappedResponse
	expiresAt time.Time
}

var (
	serverCacheMu sync.RWMutex
	serverCache   = make(map[int]cachedServerWrapped)
)

// GetAvailableYears returns all calendar years present in roots ordered newest first.
func GetAvailableYears() ([]YearOption, error) {
	var years []YearOption
	err := r.Database.Raw(`
		SELECT EXTRACT(YEAR FROM date)::int AS year, COUNT(*)::int AS rounds
		FROM roots
		GROUP BY year
		ORDER BY year DESC;
	`).Scan(&years).Error
	return years, err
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

	if err := fillServerOverviewAndChaos(resp, dateFrom, dateTo); err != nil {
		return nil, err
	}
	fillServerDistributions(resp, dateFrom, dateTo, nextYear)
	fillServerHeatmap(resp, dateFrom, dateTo)
	fillServerAntagMeta(resp, dateFrom, dateTo)
	fillServerHallOfFame(resp, year, dateFrom, dateTo)

	serverCacheMu.Lock()
	serverCache[year] = cachedServerWrapped{
		data:      resp,
		expiresAt: time.Now().Add(serverCacheTTL),
	}
	serverCacheMu.Unlock()

	return resp, nil
}

func fillServerOverviewAndChaos(resp *ServerWrappedResponse, dateFrom, dateTo string) error {
	var agg struct {
		TotalRounds     int
		TotalMinutes    int64
		CrewTotal       int64
		CrewSurvived    int64
		CrewEscaped     int64
		PeakCrew        int
		NukedCount      int
		OreMined        int64
		StuffShipped    int64
		StuffHarvested  int64
		ResearchDone    int64
		FoodEaten       int64
		MealsCooked     int64
		MessCleaned     int64
		PowerLossEvents int64
		EventsEndured   int64
		ClownAbuse      int64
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
			COALESCE(SUM(s.clownabuse), 0)::bigint AS clown_abuse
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

	// Deaths, explosions, EMPs, medals, achievements
	var eventCounts struct {
		TotalDeaths     int
		SuicidesCount   int
		ExplosionsCount int
		EMPsCount       int
		MedalsAwarded   int
		AchievementsGot int
	}
	r.Database.Raw(`
		SELECT
			(SELECT COUNT(*) FROM deaths d JOIN roots r ON r.round_id = d.root_id WHERE r.date BETWEEN ? AND ?)::int AS total_deaths,
			(SELECT COUNT(*) FROM deaths d JOIN roots r ON r.round_id = d.root_id WHERE r.date BETWEEN ? AND ? AND d.from_suicide > 0)::int AS suicides_count,
			(SELECT COUNT(*) FROM explosions e JOIN roots r ON r.round_id = e.root_id WHERE r.date BETWEEN ? AND ?)::int AS explosions_count,
			(SELECT COUNT(*) FROM emp_explosions e JOIN roots r ON r.round_id = e.root_id WHERE r.date BETWEEN ? AND ?)::int AS emps_count,
			(SELECT COUNT(*) FROM medals m JOIN roots r ON r.round_id = m.root_id WHERE r.date BETWEEN ? AND ?)::int AS medals_awarded,
			(SELECT COUNT(*) FROM achievements a JOIN roots r ON r.round_id = a.root_id WHERE r.date BETWEEN ? AND ?)::int AS achievements_got;
	`, dateFrom, dateTo, dateFrom, dateTo, dateFrom, dateTo, dateFrom, dateTo, dateFrom, dateTo, dateFrom, dateTo).Scan(&eventCounts)

	resp.ChaosEconomy.TotalDeaths = eventCounts.TotalDeaths
	resp.ChaosEconomy.SuicidesCount = eventCounts.SuicidesCount
	resp.ChaosEconomy.ExplosionsCount = eventCounts.ExplosionsCount
	resp.ChaosEconomy.EMPsCount = eventCounts.EMPsCount
	resp.ChaosEconomy.MedalsAwarded = eventCounts.MedalsAwarded
	resp.ChaosEconomy.AchievementsGot = eventCounts.AchievementsGot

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

	var deathPts []HeatPoint
	r.Database.Raw(`
		SELECT d.death_x AS x, d.death_y AS y, COUNT(*)::int AS count
		FROM deaths d
		JOIN roots r ON r.round_id = d.root_id
		WHERE r.date BETWEEN ? AND ?
		  AND r.map LIKE 'Box Station%'
		  AND d.death_z = 2
		  AND d.death_x BETWEEN 1 AND 255
		  AND d.death_y BETWEEN 1 AND 255
		GROUP BY d.death_x, d.death_y
		ORDER BY count DESC;
	`, dateFrom, dateTo).Scan(&deathPts)

	totalDeaths := 0
	for _, pt := range deathPts {
		totalDeaths += pt.Count
	}
	resp.Heatmap.TotalBoxDeaths = totalDeaths
	if len(deathPts) > 0 {
		resp.Heatmap.DeadliestTile = deathPts[0]
	}
	resp.Heatmap.DeathPoints = deathPts

	var expPts []HeatPoint
	r.Database.Raw(`
		SELECT e.epicenter_x AS x, e.epicenter_y AS y, COUNT(*)::int AS count
		FROM explosions e
		JOIN roots r ON r.round_id = e.root_id
		WHERE r.date BETWEEN ? AND ?
		  AND r.map LIKE 'Box Station%'
		  AND e.epicenter_z = 2
		  AND e.epicenter_x BETWEEN 1 AND 255
		  AND e.epicenter_y BETWEEN 1 AND 255
		GROUP BY e.epicenter_x, e.epicenter_y
		ORDER BY count DESC;
	`, dateFrom, dateTo).Scan(&expPts)

	totalExp := 0
	for _, pt := range expPts {
		totalExp += pt.Count
	}
	resp.Heatmap.TotalBoxExplodes = totalExp
	resp.Heatmap.ExplosionPoints = expPts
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
	`, dateFrom, dateTo, stats.SoloRoles).Scan(&rawSolo)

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
				      ELSE 0 END) AS win,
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
	`, stats.TeamlRoles, stats.SoloRoles, dateFrom, dateTo).Scan(&uplinkRows)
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
}

func fillServerHallOfFame(resp *ServerWrappedResponse, year int, dateFrom, dateTo string) {
	// Top 5 active crew characters (deduplicated per round)
	r.Database.Raw(`
		SELECT name, COUNT(*)::int AS count
		FROM (
			SELECT DISTINCT ON (m.root_id, lower(m.name)) m.name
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
		LIMIT 5;
	`, dateFrom, dateTo, stats.StationPositions).Scan(&resp.HallOfFame.TopWorkaholics)
	for i := range resp.HallOfFame.TopWorkaholics {
		resp.HallOfFame.TopWorkaholics[i].Name = CleanText(resp.HallOfFame.TopWorkaholics[i].Name)
	}

	// Top 5 most killed characters
	r.Database.Raw(`
		SELECT mind_name AS name, COUNT(*)::int AS count
		FROM (
			SELECT DISTINCT ON (d.root_id, lower(d.mind_name), d.time_of_death) d.mind_name
			FROM deaths d
			JOIN roots r ON r.round_id = d.root_id
			WHERE r.date BETWEEN ? AND ?
			  AND d.mind_name <> ''
			  AND lower(d.mind_name) <> 'unknown'
		) t
		GROUP BY mind_name
		ORDER BY count DESC
		LIMIT 5;
	`, dateFrom, dateTo).Scan(&resp.HallOfFame.TopVictims)
	for i := range resp.HallOfFame.TopVictims {
		resp.HallOfFame.TopVictims[i].Name = CleanText(resp.HallOfFame.TopVictims[i].Name)
	}

	// Top 5 deadliest killers
	r.Database.Raw(`
		SELECT last_attacker_name AS name, COUNT(*)::int AS count
		FROM (
			SELECT DISTINCT ON (d.root_id, lower(d.mind_name), d.time_of_death) d.last_attacker_name
			FROM deaths d
			JOIN roots r ON r.round_id = d.root_id
			WHERE r.date BETWEEN ? AND ?
			  AND d.last_attacker_name <> ''
			  AND lower(d.last_attacker_name) <> 'unknown'
		) t
		GROUP BY last_attacker_name
		ORDER BY count DESC
		LIMIT 5;
	`, dateFrom, dateTo).Scan(&resp.HallOfFame.TopKillers)
	for i := range resp.HallOfFame.TopKillers {
		resp.HallOfFame.TopKillers[i].Name = CleanText(resp.HallOfFame.TopKillers[i].Name)
	}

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
				      ELSE 1 END) AS win
			FROM roles rl
			JOIN factions f ON f.id = rl.owner_id
			JOIN roots r ON r.round_id = f.root_id
			WHERE r.date BETWEEN ? AND ?
			  AND rl.mind_ckey <> ''
			  AND (f.faction_name IN ? OR rl.role_name IN ?)
		) t
		GROUP BY mind_ckey
		ORDER BY count DESC;
	`, stats.TeamlRoles, stats.SoloRoles, dateFrom, dateTo, stats.TeamlRoles, stats.SoloRoles).Scan(&ckeyRows)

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

	// Species distribution
	var rawSpecies []NameCount
	r.Database.Raw(`
		SELECT COALESCE(NULLIF(species, ''), 'Human (не указано)') AS name, COUNT(*)::int AS count
		FROM (
			SELECT DISTINCT ON (m.root_id, lower(m.name)) m.species
			FROM manifest_entries m
			JOIN roots r ON r.round_id = m.root_id
			WHERE r.date BETWEEN ? AND ?
			  AND m.assigned_role IN ?
			  AND m.name <> ''
		) t
		GROUP BY name
		ORDER BY count DESC
		LIMIT 8;
	`, dateFrom, dateTo, stats.StationPositions).Scan(&rawSpecies)
	resp.HallOfFame.Species = rawSpecies

	// Departments distribution
	var roleCounts []NameCount
	r.Database.Raw(`
		SELECT assigned_role AS name, COUNT(*)::int AS count
		FROM (
			SELECT DISTINCT ON (m.root_id, lower(m.name)) m.assigned_role
			FROM manifest_entries m
			JOIN roots r ON r.round_id = m.root_id
			WHERE r.date BETWEEN ? AND ?
			  AND m.assigned_role IN ?
		) t
		GROUP BY assigned_role;
	`, dateFrom, dateTo, stats.StationPositions).Scan(&roleCounts)
	deptMap := make(map[string]int)
	for _, rc := range roleCounts {
		deptMap[ClassifyDepartment(rc.Name)] += rc.Count
	}
	deptSlice := make([]NameCount, 0, len(deptMap))
	for k, v := range deptMap {
		deptSlice = append(deptSlice, NameCount{Name: k, Count: v})
	}
	resp.HallOfFame.Departments = sortNameCountsDesc(deptSlice, 0)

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

	// Achievements showcase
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
		ORDER BY a.root_id DESC
		LIMIT 6;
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

	// Memorable last phrases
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
		ORDER BY round_id DESC
		LIMIT 8;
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
	if resp.Chronicles == nil {
		resp.Chronicles = []ChronicleItem{}
	}
	_ = slices.Contains([]string{}, "")
	_ = strings.Builder{}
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
