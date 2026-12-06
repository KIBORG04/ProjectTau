package wrapped

import (
	"fmt"
	"sort"
	"strings"

	"ssstatistics/internal/domain"
	r "ssstatistics/internal/repository"
	"ssstatistics/internal/service/stats"
)

var offStationAntagRoles = []string{
	"Abductor Scientist",
	"Abductor Agent",
	"Cortical Borer",
	"Replicator",
	"Malf Drone",
	"Emergency Responder",
	"Death Commando",
	"Nuclear Operative",
	"Wizard",
	"Space Ninja",
	"Xenomorph",
	"Spider",
	"Zombie",
}

// SearchCharactersInYear searches manifest_entries in a given year for peaceful character lookup.
func SearchCharactersInYear(year int, query string) ([]CharacterSearchItem, error) {
	q := strings.TrimSpace(query)
	if len(q) < 2 {
		return []CharacterSearchItem{}, nil
	}

	dateFrom, dateTo, _ := YearDateRange(year)
	likePattern := "%" + strings.ToLower(q) + "%"

	var rows []struct {
		Name    string
		Shifts  int
		TopRole string
	}
	err := r.Database.Raw(`
		SELECT m.name,
		       COUNT(DISTINCT m.root_id)::int AS shifts,
		       (ARRAY_AGG(m.assigned_role ORDER BY m.root_id DESC))[1] AS top_role
		FROM manifest_entries m
		JOIN roots r ON r.round_id = m.root_id
		WHERE r.date BETWEEN ? AND ?
		  AND m.name <> ''
		  AND m.name NOT LIKE 'maintenance drone%'
		  AND m.name NOT LIKE 'syndicate drone%'
		  AND (lower(m.name) LIKE ? OR similarity(lower(m.name), lower(?)) > 0.3)
		GROUP BY m.name
		ORDER BY (CASE WHEN lower(m.name) = lower(?) THEN 0 WHEN lower(m.name) LIKE ? THEN 1 ELSE 2 END),
		         shifts DESC
		LIMIT 12;
	`, dateFrom, dateTo, likePattern, q, q, strings.ToLower(q)+"%").Scan(&rows).Error
	if err != nil {
		return nil, err
	}

	out := make([]CharacterSearchItem, 0, len(rows))
	seen := make(map[string]struct{})
	for _, row := range rows {
		clean := CleanText(row.Name)
		key := strings.ToLower(clean)
		if _, ok := seen[key]; ok {
			continue
		}
		seen[key] = struct{}{}
		out = append(out, CharacterSearchItem{
			Name:    clean,
			Shifts:  row.Shifts,
			TopRole: row.TopRole,
		})
	}
	return out, nil
}

// DiscoverPlayerCharacters resolves a ckey and discovers all likely station characters linked to it.
func DiscoverPlayerCharacters(year int, rawCkey string) (*PlayerCharactersResponse, error) {
	ckey := NormalizeCkey(rawCkey)
	if ckey == "" {
		return nil, fmt.Errorf("empty ckey")
	}

	resp := &PlayerCharactersResponse{
		QueryCkey:  ckey,
		Characters: []DiscoveredCharacter{},
	}

	// 1. Try exact match in players, roles, achievements, medals
	var exactCount int
	r.Database.Raw(`
		SELECT (
			(SELECT COUNT(*) FROM players WHERE ckey = ?) +
			(SELECT COUNT(*) FROM roles WHERE mind_ckey = ?) +
			(SELECT COUNT(*) FROM achievements WHERE regexp_replace(lower(key), '[^a-z0-9]', '', 'g') = ?) +
			(SELECT COUNT(*) FROM medals WHERE regexp_replace(lower(key), '[^a-z0-9]', '', 'g') = ?)
		)::int;
	`, ckey, ckey, ckey, ckey).Scan(&exactCount)

	if exactCount > 0 {
		resp.ResolvedCkey = ckey
		resp.ExactMatch = true
	} else {
		var fuzzy struct {
			MindCkey string
		}
		r.Database.Raw(`
			SELECT mind_ckey
			FROM roles
			WHERE mind_ckey <> '' AND similarity(mind_ckey, ?) > 0.4
			GROUP BY mind_ckey
			ORDER BY MAX(similarity(mind_ckey, ?)) DESC
			LIMIT 1;
		`, ckey, ckey).Scan(&fuzzy)
		if fuzzy.MindCkey == "" {
			return resp, nil
		}
		resp.ResolvedCkey = fuzzy.MindCkey
		resp.ExactMatch = false
	}

	resolved := resp.ResolvedCkey
	r.Database.Raw(`SELECT COALESCE(MAX(mmr), 0)::int FROM players WHERE ckey = ?;`, resolved).Scan(&resp.MMR)

	type charAcc struct {
		DisplayName    string
		Sources        map[string]struct{}
		AntagRounds    int
		ExclusivityPct int
		TrustedSource  bool
	}
	candidates := make(map[string]*charAcc)
	addCandidate := func(rawName, source string, antagRounds, exclusivity int, trusted bool) {
		clean := CleanText(rawName)
		if isStationMobOrJunk(clean) {
			return
		}
		key := strings.ToLower(clean)
		acc, ok := candidates[key]
		if !ok {
			acc = &charAcc{
				DisplayName:    clean,
				Sources:        make(map[string]struct{}),
				ExclusivityPct: exclusivity,
			}
			candidates[key] = acc
		}
		acc.Sources[source] = struct{}{}
		if antagRounds > acc.AntagRounds {
			acc.AntagRounds = antagRounds
		}
		if exclusivity > acc.ExclusivityPct {
			acc.ExclusivityPct = exclusivity
		}
		if trusted {
			acc.TrustedSource = true
		}
	}

	// From roles (with exclusivity check across all ckeys)
	var roleChars []struct {
		MindName    string
		AntagRounds int
		TotalOwners int
	}
	r.Database.Raw(`
		WITH player_names AS (
			SELECT mind_name, COUNT(*)::int AS my_cnt
			FROM roles
			WHERE mind_ckey = ?
			  AND role_name NOT IN ?
			  AND mind_name <> ''
			GROUP BY mind_name
		),
		all_owners AS (
			SELECT mind_name, COUNT(*)::int AS total_cnt
			FROM roles
			WHERE mind_name IN (SELECT mind_name FROM player_names)
			  AND mind_ckey <> ''
			GROUP BY mind_name
		)
		SELECT p.mind_name, p.my_cnt AS antag_rounds, GREATEST(a.total_cnt, p.my_cnt)::int AS total_owners
		FROM player_names p
		LEFT JOIN all_owners a ON a.mind_name = p.mind_name
		ORDER BY p.my_cnt DESC;
	`, resolved, offStationAntagRoles).Scan(&roleChars)

	for _, rc := range roleChars {
		excl := 100
		if rc.TotalOwners > 0 {
			excl = rc.AntagRounds * 100 / rc.TotalOwners
		}
		if excl < 30 {
			continue
		}
		addCandidate(rc.MindName, "role", rc.AntagRounds, excl, excl >= 60)
	}

	// From achievements
	var achNames []string
	r.Database.Raw(`
		SELECT DISTINCT name
		FROM achievements
		WHERE regexp_replace(lower(key), '[^a-z0-9]', '', 'g') = ? AND name <> '';
	`, resolved).Scan(&achNames)
	for _, n := range achNames {
		addCandidate(n, "achievement", 0, 100, true)
	}

	// From medals
	var medalNames []string
	r.Database.Raw(`
		SELECT DISTINCT target_name
		FROM medals
		WHERE regexp_replace(lower(key), '[^a-z0-9]', '', 'g') = ? AND target_name <> '';
	`, resolved).Scan(&medalNames)
	for _, n := range medalNames {
		addCandidate(n, "medal", 0, 100, true)
	}

	// From scores (richest & most damaged)
	var scoreNames []string
	r.Database.Raw(`
		SELECT DISTINCT name FROM (
			SELECT richestname AS name FROM scores WHERE regexp_replace(lower(richestkey), '[^a-z0-9]', '', 'g') = ? AND richestname <> ''
			UNION
			SELECT dmgestname AS name FROM scores WHERE regexp_replace(lower(dmgestkey), '[^a-z0-9]', '', 'g') = ? AND dmgestname <> ''
		) t;
	`, resolved, resolved).Scan(&scoreNames)
	for _, n := range scoreNames {
		addCandidate(n, "score", 0, 100, true)
	}

	if len(candidates) == 0 {
		return resp, nil
	}

	// Count manifest shifts in selected year and all-time for all candidates in one query
	rawNames := make([]string, 0, len(candidates))
	for _, c := range candidates {
		rawNames = append(rawNames, c.DisplayName)
	}
	variants := BuildNameVariants(rawNames)
	dateFrom, dateTo, _ := YearDateRange(year)

	var shiftRows []struct {
		LowName      string
		ShiftsInYear int
		TotalShifts  int
	}
	r.Database.Raw(`
		SELECT replace(lower(m.name), '&#39;', '''') AS low_name,
		       COUNT(DISTINCT CASE WHEN r.date BETWEEN ? AND ? THEN m.root_id END)::int AS shifts_in_year,
		       COUNT(DISTINCT m.root_id)::int AS total_shifts
		FROM manifest_entries m
		JOIN roots r ON r.round_id = m.root_id
		WHERE lower(m.name) IN ?
		GROUP BY low_name;
	`, dateFrom, dateTo, variants).Scan(&shiftRows)

	shiftMap := make(map[string]struct{ Year, Total int }, len(shiftRows))
	for _, sr := range shiftRows {
		shiftMap[sr.LowName] = struct{ Year, Total int }{sr.ShiftsInYear, sr.TotalShifts}
	}

	for key, c := range candidates {
		sc := shiftMap[key]
		srcList := make([]string, 0, len(c.Sources))
		for s := range c.Sources {
			srcList = append(srcList, s)
		}
		sort.Strings(srcList)

		selected := c.TrustedSource && (sc.Year > 0 || sc.Total > 0 || c.AntagRounds > 0)
		resp.Characters = append(resp.Characters, DiscoveredCharacter{
			Name:              c.DisplayName,
			Source:            strings.Join(srcList, ", "),
			AntagRounds:       c.AntagRounds,
			ShiftsInYear:      sc.Year,
			TotalShifts:       sc.Total,
			ExclusivityPct:    c.ExclusivityPct,
			SelectedByDefault: selected,
		})
	}

	sort.Slice(resp.Characters, func(i, j int) bool {
		a, b := resp.Characters[i], resp.Characters[j]
		if a.SelectedByDefault != b.SelectedByDefault {
			return a.SelectedByDefault
		}
		if a.ShiftsInYear != b.ShiftsInYear {
			return a.ShiftsInYear > b.ShiftsInYear
		}
		if a.TotalShifts != b.TotalShifts {
			return a.TotalShifts > b.TotalShifts
		}
		return a.AntagRounds > b.AntagRounds
	})

	return resp, nil
}

// GetPlayerWrapped compiles personal year-in-review statistics for a ckey and/or explicit character list.
func GetPlayerWrapped(year int, rawCkey string, explicitChars []string) (*PlayerWrappedResponse, error) {
	dateFrom, dateTo, _ := YearDateRange(year)
	resp := &PlayerWrappedResponse{
		Year:       year,
		Characters: []string{},
		Crew: PlayerCrewDossier{
			TopJobs:     []NameCount{},
			Departments: []NameCount{},
			Monthly:     make([]PlayerMonthlyStat, 0, 12),
		},
		Deaths: PlayerDeathDossier{
			TopNemesis:  []NameCount{},
			DeathPoints: []HeatPoint{},
			LastPhrases: []QuoteItem{},
		},
		Targeted: PlayerTargetedDossier{
			ObjectiveTypes: []NameCount{},
			Medals:         []MedalShowcaseItem{},
			Achievements:   []MedalShowcaseItem{},
		},
		Antag: PlayerAntagDossier{
			TopRoles:        []AntagStat{},
			TopUplinkItems:  []PurchaseStat{},
			TopLingPowers:   []PurchaseStat{},
			TopWizardSpells: []PurchaseStat{},
		},
	}

	// Resolve ckey and characters
	cleanExplicit := make([]string, 0, len(explicitChars))
	for _, ch := range explicitChars {
		ch = CleanText(ch)
		if ch != "" {
			cleanExplicit = append(cleanExplicit, ch)
		}
	}

	if strings.TrimSpace(rawCkey) != "" {
		disc, err := DiscoverPlayerCharacters(year, rawCkey)
		if err != nil {
			return nil, err
		}
		resp.Ckey = disc.ResolvedCkey
		if resp.Ckey == "" {
			resp.Ckey = NormalizeCkey(rawCkey)
		}
		resp.MMR = disc.MMR

		if len(cleanExplicit) > 0 {
			resp.Characters = cleanExplicit
		} else {
			for _, ch := range disc.Characters {
				if ch.SelectedByDefault {
					resp.Characters = append(resp.Characters, ch.Name)
				}
			}
			// Fallback if none passed trusted threshold
			if len(resp.Characters) == 0 {
				for i, ch := range disc.Characters {
					if i >= 3 {
						break
					}
					if ch.ShiftsInYear > 0 {
						resp.Characters = append(resp.Characters, ch.Name)
					}
				}
			}
		}
	} else {
		resp.Characters = cleanExplicit
	}

	nameVariants := BuildNameVariants(resp.Characters)

	monthlyCrew := make(map[int]int)
	monthlyAntag := make(map[int]int)
	monthlyDeaths := make(map[int]int)

	if len(nameVariants) > 0 {
		fillPlayerCrew(resp, nameVariants, dateFrom, dateTo, monthlyCrew)
		fillPlayerDeaths(resp, nameVariants, dateFrom, dateTo, monthlyDeaths)
		fillPlayerTargeted(resp, nameVariants, dateFrom, dateTo)
	}
	fillPlayerAwards(resp, nameVariants, dateFrom, dateTo)

	if resp.Ckey != "" {
		fillPlayerAntag(resp, dateFrom, dateTo, monthlyAntag)
	}

	for m := 1; m <= 12; m++ {
		resp.Crew.Monthly = append(resp.Crew.Monthly, PlayerMonthlyStat{
			Month:       m,
			CrewShifts:  monthlyCrew[m],
			AntagRounds: monthlyAntag[m],
			Deaths:      monthlyDeaths[m],
		})
	}

	resp.Archetype = computeArchetype(resp)
	return resp, nil
}

func fillPlayerCrew(resp *PlayerWrappedResponse, variants []string, dateFrom, dateTo string, monthlyCrew map[int]int) {
	var summary struct {
		TotalShifts int
		ActiveDays  int
	}
	stationRolesWithAssistant := append(append([]string{}, stats.StationPositions...), "Assistant")
	r.Database.Raw(`
		SELECT COUNT(DISTINCT m.root_id)::int AS total_shifts,
		       COUNT(DISTINCT r.date)::int AS active_days
		FROM manifest_entries m
		JOIN roots r ON r.round_id = m.root_id
		WHERE r.date BETWEEN ? AND ?
		  AND lower(m.name) IN ?
		  AND m.assigned_role IN ?;
	`, dateFrom, dateTo, variants, stationRolesWithAssistant).Scan(&summary)

	if summary.TotalShifts == 0 {
		r.Database.Raw(`
			SELECT COUNT(DISTINCT m.root_id)::int AS total_shifts,
			       COUNT(DISTINCT r.date)::int AS active_days
			FROM manifest_entries m
			JOIN roots r ON r.round_id = m.root_id
			WHERE r.date BETWEEN ? AND ?
			  AND lower(m.name) IN ?;
		`, dateFrom, dateTo, variants).Scan(&summary)
	}

	resp.Crew.TotalShifts = summary.TotalShifts
	resp.Crew.ActiveDays = summary.ActiveDays
	if summary.TotalShifts > 0 {
		resp.HasCrewData = true
	}

	// Monthly crew shifts
	var mRows []struct {
		Month int
		Count int
	}
	r.Database.Raw(`
		SELECT EXTRACT(MONTH FROM r.date)::int AS month,
		       COUNT(DISTINCT m.root_id)::int AS count
		FROM manifest_entries m
		JOIN roots r ON r.round_id = m.root_id
		WHERE r.date BETWEEN ? AND ?
		  AND lower(m.name) IN ?
		GROUP BY month;
	`, dateFrom, dateTo, variants).Scan(&mRows)
	for _, mr := range mRows {
		monthlyCrew[mr.Month] = mr.Count
	}

	// Top jobs & departments
	var jobRows []NameCount
	r.Database.Raw(`
		SELECT assigned_role AS name, COUNT(*)::int AS count
		FROM (
			SELECT DISTINCT ON (m.root_id, lower(m.name)) m.assigned_role
			FROM manifest_entries m
			JOIN roots r ON r.round_id = m.root_id
			WHERE r.date BETWEEN ? AND ?
			  AND lower(m.name) IN ?
			  AND m.assigned_role <> ''
		) t
		GROUP BY assigned_role
		ORDER BY count DESC;
	`, dateFrom, dateTo, variants).Scan(&jobRows)

	deptAgg := make(map[string]int)
	for _, jr := range jobRows {
		deptAgg[ClassifyDepartment(jr.Name)] += jr.Count
	}
	deptSlice := make([]NameCount, 0, len(deptAgg))
	for k, v := range deptAgg {
		deptSlice = append(deptSlice, NameCount{Name: k, Count: v})
	}
	resp.Crew.Departments = sortNameCountsDesc(deptSlice, 0)
	if len(jobRows) > 6 {
		resp.Crew.TopJobs = jobRows[:6]
	} else {
		resp.Crew.TopJobs = jobRows
	}

	// Favorite map
	var favMap struct {
		Name  string
		Count int
	}
	r.Database.Raw(`
		SELECT r.map AS name, COUNT(DISTINCT m.root_id)::int AS count
		FROM manifest_entries m
		JOIN roots r ON r.round_id = m.root_id
		WHERE r.date BETWEEN ? AND ?
		  AND lower(m.name) IN ?
		GROUP BY r.map
		ORDER BY count DESC
		LIMIT 1;
	`, dateFrom, dateTo, variants).Scan(&favMap)
	resp.Crew.FavoriteMap = NormalizeMapName(favMap.Name)

	// Favorite species
	var favSpecies struct {
		Species string
	}
	r.Database.Raw(`
		SELECT COALESCE(NULLIF(m.species, ''), 'Human') AS species
		FROM manifest_entries m
		JOIN roots r ON r.round_id = m.root_id
		WHERE r.date BETWEEN ? AND ?
		  AND lower(m.name) IN ?
		GROUP BY species
		ORDER BY COUNT(DISTINCT m.root_id) DESC
		LIMIT 1;
	`, dateFrom, dateTo, variants).Scan(&favSpecies)
	resp.Crew.FavoriteSpecies = favSpecies.Species

	// Favorite daytime slot
	var favHour struct {
		Hinterval int
		Cnt       int
	}
	r.Database.Raw(`
		SELECT (EXTRACT(HOUR FROM r.end_time::time)::int - (EXTRACT(HOUR FROM r.end_time::time)::int % 2))::int AS hinterval,
		       COUNT(DISTINCT m.root_id)::int AS cnt
		FROM manifest_entries m
		JOIN roots r ON r.round_id = m.root_id
		WHERE r.date BETWEEN ? AND ?
		  AND lower(m.name) IN ?
		  AND r.end_time ~ '^\d{2}:\d{2}'
		GROUP BY hinterval
		ORDER BY cnt DESC
		LIMIT 1;
	`, dateFrom, dateTo, variants).Scan(&favHour)
	if favHour.Cnt > 0 {
		resp.Crew.FavoriteDaytime = fmt.Sprintf("%02d:00–%02d:00", favHour.Hinterval, (favHour.Hinterval+2)%24)
	}

	// Leave stats profile
	var leaves []domain.LeaveStats
	r.Database.Raw(`
		SELECT DISTINCT ON (l.root_id, lower(l.name)) l.root_id, l.name, l.assigned_role, l.leave_type, l.leave_time
		FROM leave_stats l
		JOIN roots r ON r.round_id = l.root_id
		WHERE r.date BETWEEN ? AND ?
		  AND lower(l.name) IN ?;
	`, dateFrom, dateTo, variants).Scan(&leaves)

	lp := &resp.Crew.LeaveProfile
	lp.TotalLeaves = len(leaves)
	for _, lv := range leaves {
		switch lv.LeaveType {
		case stats.Cryo:
			lp.Cryopod++
		case stats.GhostedInCryo:
			lp.GhostedInCryo++
		case stats.Ghosted:
			lp.Ghosted++
		case stats.Disconnected:
			lp.Disconnected++
		}
		if stats.IsRoundStartLeaver(lv) {
			lp.EarlyLeaverCount++
		}
	}
	if resp.Crew.TotalShifts > lp.TotalLeaves {
		lp.StayedUntilEnd = resp.Crew.TotalShifts - lp.TotalLeaves
	}

	// Announcements authored
	r.Database.Raw(`
		SELECT COUNT(*)::int
		FROM communication_logs c
		JOIN roots r ON r.round_id = c.root_id
		WHERE r.date BETWEEN ? AND ?
		  AND lower(c.author) IN ?;
	`, dateFrom, dateTo, variants).Scan(&resp.Crew.AnnouncesCount)

	// Richest & Most damaged hits in year (match by ckey OR character name)
	var scoreAwards struct {
		RichestCount     int
		BestCash         float64
		MostDamagedCount int
		WorstDamage      int
	}
	if resp.Ckey != "" {
		r.Database.Raw(`
			WITH dedup_scores AS (
				SELECT DISTINCT ON (root_id) *
				FROM scores
				ORDER BY root_id, id DESC
			)
			SELECT
				COUNT(*) FILTER (WHERE regexp_replace(lower(s.richestkey), '[^a-z0-9]', '', 'g') = ? OR lower(s.richestname) IN ?)::int AS richest_count,
				COALESCE(MAX(s.richestcash) FILTER (WHERE regexp_replace(lower(s.richestkey), '[^a-z0-9]', '', 'g') = ? OR lower(s.richestname) IN ?), 0) AS best_cash,
				COUNT(*) FILTER (WHERE (regexp_replace(lower(s.dmgestkey), '[^a-z0-9]', '', 'g') = ? OR lower(s.dmgestname) IN ?) AND s.dmgestdamage > 0)::int AS most_damaged_count,
				COALESCE(MAX(s.dmgestdamage) FILTER (WHERE regexp_replace(lower(s.dmgestkey), '[^a-z0-9]', '', 'g') = ? OR lower(s.dmgestname) IN ?), 0)::int AS worst_damage
			FROM dedup_scores s
			JOIN roots r ON r.round_id = s.root_id
			WHERE r.date BETWEEN ? AND ?;
		`, resp.Ckey, variants, resp.Ckey, variants, resp.Ckey, variants, resp.Ckey, variants, dateFrom, dateTo).Scan(&scoreAwards)
	} else {
		r.Database.Raw(`
			WITH dedup_scores AS (
				SELECT DISTINCT ON (root_id) *
				FROM scores
				ORDER BY root_id, id DESC
			)
			SELECT
				COUNT(*) FILTER (WHERE lower(s.richestname) IN ?)::int AS richest_count,
				COALESCE(MAX(s.richestcash) FILTER (WHERE lower(s.richestname) IN ?), 0) AS best_cash,
				COUNT(*) FILTER (WHERE lower(s.dmgestname) IN ? AND s.dmgestdamage > 0)::int AS most_damaged_count,
				COALESCE(MAX(s.dmgestdamage) FILTER (WHERE lower(s.dmgestname) IN ?), 0)::int AS worst_damage
			FROM dedup_scores s
			JOIN roots r ON r.round_id = s.root_id
			WHERE r.date BETWEEN ? AND ?;
		`, variants, variants, variants, variants, dateFrom, dateTo).Scan(&scoreAwards)
	}
	resp.Crew.RichestCount = scoreAwards.RichestCount
	resp.Crew.BestCash = scoreAwards.BestCash
	resp.Crew.MostDamagedCount = scoreAwards.MostDamagedCount
	resp.Crew.WorstDamage = scoreAwards.WorstDamage
}

func fillPlayerDeaths(resp *PlayerWrappedResponse, variants []string, dateFrom, dateTo string, monthlyDeaths map[int]int) {
	var dAgg struct {
		TotalDeaths int
		RoundsDied  int
		Suicides    int
		Brute       float64
		Fire        float64
		Toxin       float64
		Oxy         float64
		Clone       float64
		Brain       float64
	}

	r.Database.Raw(`
		WITH dedup_deaths AS (
			SELECT DISTINCT ON (d.root_id, lower(d.mind_name), d.time_of_death)
				d.id, d.root_id, d.from_suicide
			FROM deaths d
			JOIN roots r ON r.round_id = d.root_id
			WHERE r.date BETWEEN ? AND ?
			  AND lower(d.mind_name) IN ?
			ORDER BY d.root_id, lower(d.mind_name), d.time_of_death, d.id
		)
		SELECT
			COUNT(dd.id)::int AS total_deaths,
			COUNT(DISTINCT dd.root_id)::int AS rounds_died,
			COALESCE(SUM(CASE WHEN dd.from_suicide > 0 THEN 1 ELSE 0 END), 0)::int AS suicides,
			COALESCE(SUM(dm.brute), 0) AS brute,
			COALESCE(SUM(dm.fire), 0) AS fire,
			COALESCE(SUM(dm.toxin), 0) AS toxin,
			COALESCE(SUM(dm.oxy), 0) AS oxy,
			COALESCE(SUM(dm.clone), 0) AS clone,
			COALESCE(SUM(dm.brain), 0) AS brain
		FROM dedup_deaths dd
		LEFT JOIN damages dm ON dm.deaths_id = dd.id;
	`, dateFrom, dateTo, variants).Scan(&dAgg)

	resp.Deaths.TotalDeaths = dAgg.TotalDeaths
	resp.Deaths.RoundsDied = dAgg.RoundsDied
	resp.Deaths.Suicides = dAgg.Suicides
	resp.Deaths.Damage = DamageBreakdown{
		Brute: float64(int(dAgg.Brute)),
		Fire:  float64(int(dAgg.Fire)),
		Toxin: float64(int(dAgg.Toxin)),
		Oxy:   float64(int(dAgg.Oxy)),
		Clone: float64(int(dAgg.Clone)),
		Brain: float64(int(dAgg.Brain)),
	}
	resp.Deaths.MainCause = dominantDamageLabel(resp.Deaths.Damage)

	// Survival rate across manifest shifts
	if resp.Crew.TotalShifts > 0 {
		var diedInManifestRounds int
		r.Database.Raw(`
			SELECT COUNT(DISTINCT m.root_id)::int
			FROM manifest_entries m
			JOIN roots r ON r.round_id = m.root_id
			JOIN deaths d ON d.root_id = m.root_id AND lower(d.mind_name) IN ?
			WHERE r.date BETWEEN ? AND ?
			  AND lower(m.name) IN ?;
		`, variants, dateFrom, dateTo, variants).Scan(&diedInManifestRounds)
		survived := resp.Crew.TotalShifts - diedInManifestRounds
		if survived < 0 {
			survived = 0
		}
		resp.Crew.SurvivalRate = roundPct(survived, resp.Crew.TotalShifts)
	}

	// Monthly deaths
	var mRows []struct {
		Month int
		Count int
	}
	r.Database.Raw(`
		WITH dedup_deaths AS (
			SELECT DISTINCT ON (d.root_id, lower(d.mind_name), d.time_of_death)
				d.root_id, r.date
			FROM deaths d
			JOIN roots r ON r.round_id = d.root_id
			WHERE r.date BETWEEN ? AND ?
			  AND lower(d.mind_name) IN ?
		)
		SELECT EXTRACT(MONTH FROM date)::int AS month, COUNT(*)::int AS count
		FROM dedup_deaths
		GROUP BY month;
	`, dateFrom, dateTo, variants).Scan(&mRows)
	for _, mr := range mRows {
		monthlyDeaths[mr.Month] = mr.Count
	}

	// Top Nemesis (who killed this player most often)
	r.Database.Raw(`
		WITH dedup_deaths AS (
			SELECT DISTINCT ON (d.root_id, lower(d.mind_name), d.time_of_death)
				d.last_attacker_name
			FROM deaths d
			JOIN roots r ON r.round_id = d.root_id
			WHERE r.date BETWEEN ? AND ?
			  AND lower(d.mind_name) IN ?
			  AND d.last_attacker_name <> ''
			  AND lower(d.last_attacker_name) <> 'unknown'
		)
		SELECT last_attacker_name AS name, COUNT(*)::int AS count
		FROM dedup_deaths
		GROUP BY last_attacker_name
		ORDER BY count DESC
		LIMIT 5;
	`, dateFrom, dateTo, variants).Scan(&resp.Deaths.TopNemesis)
	for i := range resp.Deaths.TopNemesis {
		resp.Deaths.TopNemesis[i].Name = CleanText(resp.Deaths.TopNemesis[i].Name)
	}

	// Box Station Z=2 death points
	r.Database.Raw(`
		WITH dedup_deaths AS (
			SELECT DISTINCT ON (d.root_id, lower(d.mind_name), d.time_of_death)
				d.death_x, d.death_y
			FROM deaths d
			JOIN roots r ON r.round_id = d.root_id
			WHERE r.date BETWEEN ? AND ?
			  AND lower(d.mind_name) IN ?
			  AND r.map LIKE 'Box Station%'
			  AND d.death_z = 2
			  AND d.death_x BETWEEN 1 AND 255
			  AND d.death_y BETWEEN 1 AND 255
		)
		SELECT death_x AS x, death_y AS y, COUNT(*)::int AS count
		FROM dedup_deaths
		GROUP BY death_x, death_y
		ORDER BY count DESC;
	`, dateFrom, dateTo, variants).Scan(&resp.Deaths.DeathPoints)

	// Player's own last phrases
	var pRows []struct {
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
			  AND lower(d.mind_name) IN ?
			  AND char_length(d.last_phrase) >= 4
			ORDER BY d.root_id DESC, lower(d.last_phrase)
		) t
		ORDER BY round_id DESC
		LIMIT 8;
	`, dateFrom, dateTo, variants).Scan(&pRows)
	for _, pr := range pRows {
		resp.Deaths.LastPhrases = append(resp.Deaths.LastPhrases, QuoteItem{
			RoundID: pr.RoundID,
			Date:    trimDate(pr.Date),
			Author:  CleanText(pr.Author),
			Role:    pr.AssignedRole,
			Text:    CleanText(pr.LastPhrase),
		})
	}
}

func fillPlayerTargeted(resp *PlayerWrappedResponse, variants []string, dateFrom, dateTo string) {
	var objRows []struct {
		Type      string
		Completed string
	}
	r.Database.Raw(`
		SELECT ro.type, ro.completed
		FROM role_objectives ro
		JOIN roles rl ON rl.id = ro.owner_id
		JOIN factions f ON f.id = rl.owner_id
		JOIN roots r ON r.round_id = f.root_id
		WHERE r.date BETWEEN ? AND ?
		  AND lower(ro.target_name) IN ?;
	`, dateFrom, dateTo, variants).Scan(&objRows)

	resp.Targeted.TimesTargeted = len(objRows)
	typeCounts := make(map[string]int)
	for _, row := range objRows {
		if !isObjectiveSuccess(row.Completed) {
			resp.Targeted.SurvivedTarget++
		}
		typeCounts[TranslateObjectiveType(row.Type)]++
	}
	resp.Targeted.SurvivalPct = roundPct(resp.Targeted.SurvivedTarget, resp.Targeted.TimesTargeted)

	typesSlice := make([]NameCount, 0, len(typeCounts))
	for k, v := range typeCounts {
		typesSlice = append(typesSlice, NameCount{Name: k, Count: v})
	}
	resp.Targeted.ObjectiveTypes = sortNameCountsDesc(typesSlice, 5)
}

func fillPlayerAwards(resp *PlayerWrappedResponse, variants []string, dateFrom, dateTo string) {
	// Medals
	var medalRows []struct {
		RoundID    int32
		Date       string
		Title      string
		Recipient  string
		TargetName string
		ParentName string
		Reason     string
	}
	if resp.Ckey != "" && len(variants) > 0 {
		r.Database.Raw(`
			SELECT m.root_id AS round_id, r.date::text AS date, m.medal_name AS title,
			       m.key AS recipient, m.target_name, m.parent_name, m.reason
			FROM medals m
			JOIN roots r ON r.round_id = m.root_id
			WHERE r.date BETWEEN ? AND ?
			  AND (regexp_replace(lower(m.key), '[^a-z0-9]', '', 'g') = ? OR lower(m.target_name) IN ?)
			ORDER BY m.root_id DESC;
		`, dateFrom, dateTo, resp.Ckey, variants).Scan(&medalRows)
	} else if resp.Ckey != "" {
		r.Database.Raw(`
			SELECT m.root_id AS round_id, r.date::text AS date, m.medal_name AS title,
			       m.key AS recipient, m.target_name, m.parent_name, m.reason
			FROM medals m
			JOIN roots r ON r.round_id = m.root_id
			WHERE r.date BETWEEN ? AND ?
			  AND regexp_replace(lower(m.key), '[^a-z0-9]', '', 'g') = ?
			ORDER BY m.root_id DESC;
		`, dateFrom, dateTo, resp.Ckey).Scan(&medalRows)
	} else if len(variants) > 0 {
		r.Database.Raw(`
			SELECT m.root_id AS round_id, r.date::text AS date, m.medal_name AS title,
			       m.key AS recipient, m.target_name, m.parent_name, m.reason
			FROM medals m
			JOIN roots r ON r.round_id = m.root_id
			WHERE r.date BETWEEN ? AND ?
			  AND lower(m.target_name) IN ?
			ORDER BY m.root_id DESC;
		`, dateFrom, dateTo, variants).Scan(&medalRows)
	}
	for _, md := range medalRows {
		resp.Targeted.Medals = append(resp.Targeted.Medals, MedalShowcaseItem{
			RoundID:    md.RoundID,
			Date:       trimDate(md.Date),
			Title:      CleanText(md.Title),
			Recipient:  NormalizeCkey(md.Recipient),
			TargetName: CleanText(md.TargetName),
			ParentName: CleanText(md.ParentName),
			Reason:     CleanText(md.Reason),
		})
	}

	// Achievements
	var achRows []struct {
		RoundID   int32
		Date      string
		Title     string
		Recipient string
		Name      string
		Desc      string
	}
	if resp.Ckey != "" && len(variants) > 0 {
		r.Database.Raw(`
			SELECT a.root_id AS round_id, r.date::text AS date, a.title, a.key AS recipient, a.name, a.desc
			FROM achievements a
			JOIN roots r ON r.round_id = a.root_id
			WHERE r.date BETWEEN ? AND ?
			  AND (regexp_replace(lower(a.key), '[^a-z0-9]', '', 'g') = ? OR lower(a.name) IN ?)
			ORDER BY a.root_id DESC;
		`, dateFrom, dateTo, resp.Ckey, variants).Scan(&achRows)
	} else if resp.Ckey != "" {
		r.Database.Raw(`
			SELECT a.root_id AS round_id, r.date::text AS date, a.title, a.key AS recipient, a.name, a.desc
			FROM achievements a
			JOIN roots r ON r.round_id = a.root_id
			WHERE r.date BETWEEN ? AND ?
			  AND regexp_replace(lower(a.key), '[^a-z0-9]', '', 'g') = ?
			ORDER BY a.root_id DESC;
		`, dateFrom, dateTo, resp.Ckey).Scan(&achRows)
	} else if len(variants) > 0 {
		r.Database.Raw(`
			SELECT a.root_id AS round_id, r.date::text AS date, a.title, a.key AS recipient, a.name, a.desc
			FROM achievements a
			JOIN roots r ON r.round_id = a.root_id
			WHERE r.date BETWEEN ? AND ?
			  AND lower(a.name) IN ?
			ORDER BY a.root_id DESC;
		`, dateFrom, dateTo, variants).Scan(&achRows)
	}
	for _, ac := range achRows {
		resp.Targeted.Achievements = append(resp.Targeted.Achievements, MedalShowcaseItem{
			RoundID:    ac.RoundID,
			Date:       trimDate(ac.Date),
			Title:      CleanText(ac.Title),
			Recipient:  NormalizeCkey(ac.Recipient),
			TargetName: CleanText(ac.Name),
			Reason:     CleanText(ac.Desc),
		})
	}
}

func fillPlayerAntag(resp *PlayerWrappedResponse, dateFrom, dateTo string, monthlyAntag map[int]int) {
	var roundRoles []struct {
		RoundID     int32
		Month       int
		FactionName string
		RoleName    string
		Win         int
		IsScored    int
	}

	r.Database.Raw(`
		SELECT DISTINCT ON (f.root_id, rl.role_name, f.faction_name)
			f.root_id AS round_id,
			EXTRACT(MONTH FROM r.date)::int AS month,
			f.faction_name,
			rl.role_name,
			(CASE WHEN f.faction_name IN ? THEN f.victory
			      WHEN rl.role_name IN ? THEN rl.victory
			      ELSE 1 END) AS win,
			(CASE WHEN f.faction_name IN ? OR rl.role_name IN ? THEN 1 ELSE 0 END) AS is_scored
		FROM roles rl
		JOIN factions f ON f.id = rl.owner_id
		JOIN roots r ON r.round_id = f.root_id
		WHERE r.date BETWEEN ? AND ?
		  AND rl.mind_ckey = ?
		ORDER BY f.root_id, rl.role_name, f.faction_name;
	`, stats.TeamlRoles, stats.SoloRoles, stats.TeamlRoles, stats.SoloRoles, dateFrom, dateTo, resp.Ckey).Scan(&roundRoles)

	if len(roundRoles) == 0 {
		return
	}
	resp.HasAntagData = true

	uniqueRounds := make(map[int32]struct{})
	roleStats := make(map[string]*AntagStat)
	scoredRounds := make(map[int32]int) // round_id -> win (1 or 0)

	for _, rr := range roundRoles {
		if _, seen := uniqueRounds[rr.RoundID]; !seen {
			uniqueRounds[rr.RoundID] = struct{}{}
			monthlyAntag[rr.Month]++
		}
		st, ok := roleStats[rr.RoleName]
		if !ok {
			st = &AntagStat{Name: rr.RoleName}
			roleStats[rr.RoleName] = st
		}
		st.Count++
		st.Wins += rr.Win

		if rr.IsScored == 1 {
			prev, exists := scoredRounds[rr.RoundID]
			if !exists || rr.Win > prev {
				scoredRounds[rr.RoundID] = rr.Win
			}
		}
	}

	resp.Antag.AntagRounds = len(uniqueRounds)
	for _, w := range scoredRounds {
		if w == 1 {
			resp.Antag.Wins++
			resp.Antag.YearMMRDelta += 25
		} else {
			resp.Antag.YearMMRDelta -= 30
		}
	}
	if len(scoredRounds) > 0 {
		resp.Antag.Winrate = roundPct(resp.Antag.Wins, len(scoredRounds))
	} else {
		// Fallback if only special non-scored roles
		wins := 0
		for _, st := range roleStats {
			wins += st.Wins
		}
		resp.Antag.Wins = wins
		resp.Antag.Winrate = roundPct(wins, len(roundRoles))
	}

	rolesSlice := make([]AntagStat, 0, len(roleStats))
	for _, st := range roleStats {
		st.Winrate = roundPct(st.Wins, st.Count)
		rolesSlice = append(rolesSlice, *st)
	}
	sort.Slice(rolesSlice, func(i, j int) bool {
		if rolesSlice[i].Count == rolesSlice[j].Count {
			return rolesSlice[i].Wins > rolesSlice[j].Wins
		}
		return rolesSlice[i].Count > rolesSlice[j].Count
	})
	resp.Antag.TopRoles = rolesSlice

	// Objectives completed
	var objCounts struct {
		Total     int
		Completed int
	}
	r.Database.Raw(`
		SELECT COUNT(*)::int AS total,
		       COUNT(*) FILTER (WHERE ro.completed IN ?)::int AS completed
		FROM role_objectives ro
		JOIN roles rl ON rl.id = ro.owner_id
		JOIN factions f ON f.id = rl.owner_id
		JOIN roots r ON r.round_id = f.root_id
		WHERE r.date BETWEEN ? AND ?
		  AND rl.mind_ckey = ?;
	`, stats.ObjectiveWIN, dateFrom, dateTo, resp.Ckey).Scan(&objCounts)
	resp.Antag.TotalObjectives = objCounts.Total
	resp.Antag.CompletedObjs = objCounts.Completed
	resp.Antag.ObjectiveRate = roundPct(objCounts.Completed, objCounts.Total)

	// Total TC spent & Ling victims
	r.Database.Raw(`
		SELECT COALESCE(SUM(ui.spent_tc), 0)::int
		FROM uplink_infos ui
		JOIN roles rl ON rl.id = ui.role_id
		JOIN factions f ON f.id = rl.owner_id
		JOIN roots r ON r.round_id = f.root_id
		WHERE r.date BETWEEN ? AND ? AND rl.mind_ckey = ?;
	`, dateFrom, dateTo, resp.Ckey).Scan(&resp.Antag.TotalTCSpent)

	r.Database.Raw(`
		SELECT COALESCE(SUM(ci.victims_number), 0)::int
		FROM changeling_infos ci
		JOIN roles rl ON rl.id = ci.role_id
		JOIN factions f ON f.id = rl.owner_id
		JOIN roots r ON r.round_id = f.root_id
		WHERE r.date BETWEEN ? AND ? AND rl.mind_ckey = ?;
	`, dateFrom, dateTo, resp.Ckey).Scan(&resp.Antag.LingVictims)

	// Top Uplink items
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
		       COALESCE(SUM(cost_sum), 0)::int AS total_cost
		FROM (
			SELECT DISTINCT ON (f.root_id, rl.id, up.bundlename)
				up.bundlename,
				(CASE WHEN f.faction_name IN ? THEN f.victory
				      WHEN rl.role_name IN ? THEN rl.victory
				      ELSE 1 END) AS win,
				SUM(up.cost) OVER (PARTITION BY f.root_id, rl.id, up.bundlename) AS cost_sum
			FROM uplink_purchases up
			JOIN uplink_infos ui ON ui.id = up.uplink_info_id
			JOIN roles rl ON rl.id = ui.role_id
			JOIN factions f ON f.id = rl.owner_id
			JOIN roots r ON r.round_id = f.root_id
			WHERE r.date BETWEEN ? AND ?
			  AND rl.mind_ckey = ?
			  AND up.bundlename <> ''
		) t
		GROUP BY bundlename
		ORDER BY count DESC
		LIMIT 6;
	`, stats.TeamlRoles, stats.SoloRoles, dateFrom, dateTo, resp.Ckey).Scan(&uplinkRows)
	for _, u := range uplinkRows {
		resp.Antag.TopUplinkItems = append(resp.Antag.TopUplinkItems, PurchaseStat{
			Name:      CleanText(u.Name),
			Count:     u.Count,
			Wins:      u.Wins,
			Winrate:   roundPct(u.Wins, u.Count),
			TotalCost: u.TotalCost,
		})
	}

	// Top Changeling powers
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
		WHERE r.date BETWEEN ? AND ? AND rl.mind_ckey = ? AND cp.power_name <> ''
		GROUP BY cp.power_name
		ORDER BY count DESC
		LIMIT 5;
	`, dateFrom, dateTo, resp.Ckey).Scan(&lingRows)
	for _, l := range lingRows {
		resp.Antag.TopLingPowers = append(resp.Antag.TopLingPowers, PurchaseStat{
			Name:      CleanText(l.Name),
			Count:     l.Count,
			Wins:      l.Wins,
			Winrate:   roundPct(l.Wins, l.Count),
			TotalCost: l.TotalCost,
		})
	}

	// Top Wizard spells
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
		WHERE r.date BETWEEN ? AND ? AND rl.mind_ckey = ? AND wp.power_name <> ''
		GROUP BY wp.power_name
		ORDER BY count DESC
		LIMIT 5;
	`, dateFrom, dateTo, resp.Ckey).Scan(&wizRows)
	for _, w := range wizRows {
		resp.Antag.TopWizardSpells = append(resp.Antag.TopWizardSpells, PurchaseStat{
			Name:      CleanText(w.Name),
			Count:     w.Count,
			Wins:      w.Wins,
			Winrate:   roundPct(w.Wins, w.Count),
			TotalCost: w.TotalCost,
		})
	}
}

func dominantDamageLabel(d DamageBreakdown) string {
	type dmgPair struct {
		label string
		val   float64
	}
	pairs := []dmgPair{
		{"Травмы (Brute)", d.Brute},
		{"Ожоги (Fire)", d.Fire},
		{"Токсины (Toxin)", d.Toxin},
		{"Удушье (Oxy)", d.Oxy},
		{"Повреждение мозга (Brain)", d.Brain},
		{"Клон-урон (Clone)", d.Clone},
	}
	best := dmgPair{label: "Без данных", val: 0}
	for _, p := range pairs {
		if p.val > best.val {
			best = p
		}
	}
	return best.label
}

func computeArchetype(resp *PlayerWrappedResponse) PlayerArchetype {
	if !resp.HasCrewData && !resp.HasAntagData {
		return PlayerArchetype{
			Title:       "Призрак Станции",
			Subtitle:    "Данных за этот год не обнаружено",
			Description: "Либо смены прошли в тени, либо попробуйте добавить имя вашего мирного персонажа вручную.",
			Theme:       "nt",
			Icon:        "fa-ghost",
		}
	}
	if resp.Antag.AntagRounds >= 15 && resp.Antag.Winrate >= 55 {
		return PlayerArchetype{
			Title:       "Элитный Оперативник Синдиката",
			Subtitle:    fmt.Sprintf("%.1f%% винрейт за %d раундов на рольке", resp.Antag.Winrate, resp.Antag.AntagRounds),
			Description: "Центком до сих пор ищет ваши отпечатки в отсеке аплинков. Настоящий кошмар Службы Безопасности.",
			Theme:       "syndicate",
			Icon:        "fa-user-secret",
		}
	}
	if resp.Targeted.TimesTargeted >= 10 && resp.Targeted.SurvivalPct >= 65 {
		return PlayerArchetype{
			Title:       "Неуязвимая Мишень",
			Subtitle:    fmt.Sprintf("Пережил %.0f%% из %d покушений", resp.Targeted.SurvivalPct, resp.Targeted.TimesTargeted),
			Description: "Агенты Синдиката получали контракт на вашу голову снова и снова — и уходили в крио с провалом.",
			Theme:       "gold",
			Icon:        "fa-shield-halved",
		}
	}
	if resp.Crew.TotalShifts >= 5 && float64(resp.Deaths.TotalDeaths)/float64(resp.Crew.TotalShifts) >= 1.1 {
		return PlayerArchetype{
			Title:       "Постоянный Клиент Клонирования",
			Subtitle:    fmt.Sprintf("%d смертей за %d смен", resp.Deaths.TotalDeaths, resp.Crew.TotalShifts),
			Description: "Медбей знает вашу группу крови наизусть. Каждая смена — билет в одну сторону (и обратно).",
			Theme:       "medbay",
			Icon:        "fa-heart-pulse",
		}
	}
	if resp.Crew.TotalShifts >= 8 && float64(resp.Crew.LeaveProfile.Cryopod+resp.Crew.LeaveProfile.GhostedInCryo)/float64(resp.Crew.TotalShifts) >= 0.45 {
		return PlayerArchetype{
			Title:       "Хранитель Криопода",
			Subtitle:    fmt.Sprintf("%d смен завершено в криосне", resp.Crew.LeaveProfile.Cryopod+resp.Crew.LeaveProfile.GhostedInCryo),
			Description: "Заступил на вахту, осмотрел станцию, понял всё без слов — и спокойно уснул до конца смены.",
			Theme:       "nt",
			Icon:        "fa-snowflake",
		}
	}
	if len(resp.Crew.Departments) > 0 && resp.Crew.TotalShifts >= 5 {
		topDept := resp.Crew.Departments[0].Name
		switch topDept {
		case "СБ":
			return PlayerArchetype{
				Title:       "Щит Брига",
				Subtitle:    fmt.Sprintf("%d выходов в Службе Безопасности", resp.Crew.Departments[0].Count),
				Description: "Щит, станбатон и вечная бдительность в красном коде.",
				Theme:       "nt",
				Icon:        "fa-handcuffs",
			}
		case "Медбей":
			return PlayerArchetype{
				Title:       "Спаситель Экипажа",
				Subtitle:    fmt.Sprintf("%d смен в Медбее", resp.Crew.Departments[0].Count),
				Description: "Пока станция горела, вы держали всех на ногах (или хотя бы в крио).",
				Theme:       "medbay",
				Icon:        "fa-kit-medical",
			}
		case "Инженерия":
			return PlayerArchetype{
				Title:       "Укротитель Теслы и Разгермы",
				Subtitle:    fmt.Sprintf("%d смен в Инженерии", resp.Crew.Departments[0].Count),
				Description: "Свет есть, воздух на месте — значит, ваша смена прошла не зря.",
				Theme:       "gold",
				Icon:        "fa-wrench",
			}
		case "Наука":
			return PlayerArchetype{
				Title:       "Архитектор Хаоса РнД",
				Subtitle:    fmt.Sprintf("%d смен в Научном отделе", resp.Crew.Departments[0].Count),
				Description: "Ксенобиология, артефакты и бомбы «на всякий случай».",
				Theme:       "nt",
				Icon:        "fa-flask",
			}
		case "Командование":
			return PlayerArchetype{
				Title:       "Голос Капитанского Мостика",
				Subtitle:    fmt.Sprintf("%d смен в Командовании", resp.Crew.Departments[0].Count),
				Description: "Печати, директивы, красный код и ответственность за весь экипаж.",
				Theme:       "gold",
				Icon:        "fa-crown",
			}
		case "Карго":
			return PlayerArchetype{
				Title:       "Барон Каргонии",
				Subtitle:    fmt.Sprintf("%d смен в Карго и Шахтах", resp.Crew.Departments[0].Count),
				Description: "Руда течёт рекой, шаттл грузится, независимость Каргонии обеспечена.",
				Theme:       "gold",
				Icon:        "fa-boxes-stacked",
			}
		}
	}
	if resp.Antag.AntagRounds > resp.Crew.TotalShifts {
		return PlayerArchetype{
			Title:       "Агент Под Прикрытием",
			Subtitle:    fmt.Sprintf("%d раундов на рольках в этом году", resp.Antag.AntagRounds),
			Description: "Мирная форма на вас сидит хуже, чем красный скафандр.",
			Theme:       "syndicate",
			Icon:        "fa-mask",
		}
	}
	return PlayerArchetype{
		Title:       "Закалённый Космонавт Tau Ceti",
		Subtitle:    fmt.Sprintf("%d смен и %d раундов антагонистом", resp.Crew.TotalShifts, resp.Antag.AntagRounds),
		Description: "Вы прошли этот год на станции с честью, перекурами в баре и боевыми шрамами.",
		Theme:       "nt",
		Icon:        "fa-rocket",
	}
}
