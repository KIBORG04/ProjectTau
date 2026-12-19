package wrapped

import (
	"fmt"
	"sort"
)

// NominationLeaderboard holds the server-wide podium for one personal-wrapped nomination.
type NominationLeaderboard struct {
	Group     string             `json:"group"`
	Title     string             `json:"title"`
	Icon      string             `json:"icon"`
	Theme     string             `json:"theme,omitempty"`
	Mean      string             `json:"mean,omitempty"`
	Peers     int                `json:"peers,omitempty"`
	FirstTied int                `json:"first_tied,omitempty"`
	Leaders   []NominationLeader `json:"leaders"`
}

// NominationLeader represents a single podium entry in a station nomination leaderboard.
type NominationLeader struct {
	Rank      int    `json:"rank"`
	Ckey      string `json:"ckey,omitempty"`
	Character string `json:"character,omitempty"`
	Value     string `json:"value"`
	Detail    string `json:"detail,omitempty"`
}

var nominationDepartmentOrder = []string{
	"Командование",
	"СБ",
	"Инженерия",
	"Медбей",
	"Наука",
	"Карго",
	"Синтетики",
	"Сервис и Гражданские",
}

type nominationCharLookup struct {
	mainByCkey map[string]string
	deptByCkey map[string]map[string]string
}

func (c *nominationCharLookup) mainChar(ckey string) string {
	if c == nil || ckey == "" {
		return ""
	}
	return c.mainByCkey[ckey]
}

func (c *nominationCharLookup) deptChar(dept, ckey string) string {
	if c == nil || ckey == "" {
		return ""
	}
	if name := c.deptByCkey[dept][ckey]; name != "" {
		return name
	}
	return c.mainByCkey[ckey]
}

func buildCkeyMainChars(owners, names map[string]string, crewRounds map[string]map[int32]struct{}, jobCounts map[string]map[string]int) map[string]string {
	type choice struct {
		name    string
		hasCrew bool
		shifts  int
	}
	best := make(map[string]choice)
	for key, ck := range owners {
		name := names[key]
		if ck == "" || name == "" {
			continue
		}
		shifts := len(crewRounds[key])
		hasCrew := shifts > 0
		if !hasCrew {
			for _, cnt := range jobCounts[key] {
				shifts += cnt
			}
		}
		if shifts == 0 {
			continue
		}
		cur, exists := best[ck]
		better := !exists ||
			(hasCrew && !cur.hasCrew) ||
			(hasCrew == cur.hasCrew && (shifts > cur.shifts || (shifts == cur.shifts && name < cur.name)))
		if better {
			best[ck] = choice{name: name, hasCrew: hasCrew, shifts: shifts}
		}
	}
	out := make(map[string]string, len(best))
	for ck, ch := range best {
		out[ck] = ch.name
	}
	return out
}

func buildDeptMainChars(owners, names map[string]string, deptCounts map[string]map[string]int) map[string]map[string]string {
	type choice struct {
		name   string
		shifts int
	}
	best := make(map[string]map[string]choice)
	for key, ck := range owners {
		name := names[key]
		if ck == "" || name == "" {
			continue
		}
		for dept, shifts := range deptCounts[key] {
			if shifts <= 0 {
				continue
			}
			if best[dept] == nil {
				best[dept] = make(map[string]choice)
			}
			cur, exists := best[dept][ck]
			if !exists || shifts > cur.shifts || (shifts == cur.shifts && name < cur.name) {
				best[dept][ck] = choice{name: name, shifts: shifts}
			}
		}
	}
	out := make(map[string]map[string]string, len(best))
	for dept, byCkey := range best {
		m := make(map[string]string, len(byCkey))
		for ck, ch := range byCkey {
			m[ck] = ch.name
		}
		out[dept] = m
	}
	return out
}

func nominationLeaderFromEntry(e DistPodiumEntry, value, detail string, charFor func(string) string) NominationLeader {
	leader := NominationLeader{
		Rank:   e.Rank,
		Value:  value,
		Detail: detail,
	}
	if e.IsChar {
		leader.Character = e.Name
	} else {
		leader.Ckey = e.Name
		if charFor != nil {
			leader.Character = charFor(e.Name)
		}
	}
	return leader
}

func buildIntNomination(group, title, icon, theme string, d *RankedDist, fmtVal func(int) string, charFor func(string) string, requireRoleQual bool) (NominationLeaderboard, bool) {
	if d == nil || len(d.Podium) == 0 {
		return NominationLeaderboard{}, false
	}
	if requireRoleQual {
		if !qualifiesForRoleRank(d) {
			return NominationLeaderboard{}, false
		}
	} else if len(d.ValuesDesc) < 2 {
		return NominationLeaderboard{}, false
	}
	leaders := make([]NominationLeader, 0, len(d.Podium))
	for _, e := range d.Podium {
		leaders = append(leaders, nominationLeaderFromEntry(e, fmtVal(e.Val), "", charFor))
	}
	return NominationLeaderboard{
		Group:     group,
		Title:     title,
		Icon:      icon,
		Theme:     theme,
		Mean:      fmt.Sprintf("%.1f", d.Mean),
		Peers:     len(d.ValuesDesc),
		FirstTied: d.FirstTied,
		Leaders:   leaders,
	}, true
}

func buildFloatNomination(group, title, icon, theme string, d *RankedFloatDist, fmtVal func(float64) string, fmtMean func(float64) string, fmtDetail func(int) string, charFor func(string) string) (NominationLeaderboard, bool) {
	if d == nil || len(d.ValuesDesc) < 2 || len(d.Podium) == 0 {
		return NominationLeaderboard{}, false
	}
	leaders := make([]NominationLeader, 0, len(d.Podium))
	for _, e := range d.Podium {
		detail := ""
		if fmtDetail != nil && e.TieVal > 0 {
			detail = fmtDetail(e.TieVal)
		}
		leaders = append(leaders, nominationLeaderFromEntry(e, fmtVal(e.FVal), detail, charFor))
	}
	return NominationLeaderboard{
		Group:     group,
		Title:     title,
		Icon:      icon,
		Theme:     theme,
		Mean:      fmtMean(d.Mean),
		Peers:     len(d.ValuesDesc),
		FirstTied: d.FirstTied,
		Leaders:   leaders,
	}, true
}

func buildNominationLeaders(year int, dists *YearDistributions, chars *nominationCharLookup) []NominationLeaderboard {
	if dists == nil {
		return nil
	}
	var boards []NominationLeaderboard
	add := func(b NominationLeaderboard, ok bool) {
		if ok {
			boards = append(boards, b)
		}
	}
	mainChar := chars.mainChar

	fmtShifts := func(v int) string { return PluralRu(v, "смена", "смены", "смен") }
	fmtDays := func(v int) string { return PluralRu(v, "день", "дня", "дней") }
	fmtJobs := func(v int) string { return PluralRu(v, "профа", "профы", "проф") }
	fmtTimes := func(v int) string { return fmt.Sprintf("%d раз", v) }
	fmtFrags := func(v int) string { return PluralRu(v, "фраг", "фрага", "фрагов") }
	fmtDeaths := func(v int) string { return PluralRu(v, "смерть", "смерти", "смертей") }
	fmtComms := func(v int) string { return fmt.Sprintf("%d сообщ.", v) }
	fmtFaxes := func(v int) string { return PluralRu(v, "факс", "факса", "факсов") }
	fmtAwards := func(v int) string { return PluralRu(v, "награда", "награды", "наград") }
	fmtRounds := func(v int) string { return PluralRu(v, "раунд", "раунда", "раундов") }
	fmtGames := func(v int) string { return PluralRu(v, "игра", "игры", "игр") }
	fmtObjs := func(v int) string { return PluralRu(v, "цель", "цели", "целей") }
	fmtVictims := func(v int) string { return PluralRu(v, "жертва", "жертвы", "жертв") }
	fmtPct := func(v float64) string { return fmt.Sprintf("%.1f%%", v) }
	fmtCash := func(v float64) string { return fmt.Sprintf("%.0f$", v) }

	crew := dists.PlayerCrew

	// 1. Экипаж и дисциплина
	const gCrew = "Экипаж и дисциплина"
	if crew != nil {
		add(buildIntNomination(gCrew, "Работяга года (смены)", "fa-clock-rotate-left", "nt", crew.CrewShifts, fmtShifts, mainChar, false))
		add(buildIntNomination(gCrew, "Посещаемость (дни)", "fa-calendar-check", "nt", crew.ActiveDays, fmtDays, mainChar, false))
		add(buildIntNomination(gCrew, "Универсал профессий", "fa-compass", "gold", crew.UniqueJobs, fmtJobs, mainChar, false))
		add(buildFloatNomination(gCrew, "До конца смены (без ливов)", "fa-door-open", "nt", crew.StayedUntilEndRate, fmtPct, fmtPct, fmtShifts, mainChar))
		add(buildIntNomination(gCrew, "Мастер криосна", "fa-snowflake", "nt", crew.CryoCount, fmtTimes, mainChar, false))
	}

	// 2. Бой, выживание и связь
	const gCombat = "Бой, выживание и связь"
	if crew != nil {
		add(buildFloatNomination(gCombat, "Индекс выживаемости", "fa-heart-pulse", "medbay", crew.SurvivalRate, fmtPct, fmtPct, fmtShifts, mainChar))
		add(buildIntNomination(gCombat, "Боевой счёт (фраги)", "fa-crosshairs", "syndicate", crew.Kills, fmtFrags, mainChar, false))
		add(buildIntNomination(gCombat, "Постоянный клиент Морга", "fa-skull", "medbay", crew.Deaths, fmtDeaths, mainChar, false))
		add(buildIntNomination(gCombat, "Контракты Синдиката (цель)", "fa-bullseye", "gold", crew.TargetedCount, fmtTimes, mainChar, false))
	}
	add(buildIntNomination(gCombat, "Гладиатор Арены (EORG)", "fa-burst", "syndicate", dists.ArenaKills, fmtFrags, mainChar, false))
	if crew != nil {
		add(buildIntNomination(gCombat, "Голос интеркома и факсов", "fa-bullhorn", "gold", crew.CommsTotal, fmtComms, mainChar, false))
		add(buildIntNomination(gCombat, "Корреспондент Центкома", "fa-fax", "nt", crew.FaxesSent, fmtFaxes, mainChar, false))
	}
	add(buildFloatNomination(gCombat, "Богатейший чек смены", "fa-sack-dollar", "gold", dists.BestCash, fmtCash, fmtCash, nil, mainChar))
	add(buildIntNomination(gCombat, "Губка для урона (рекорд)", "fa-burst", "medbay", dists.WorstDamage, func(v int) string { return fmt.Sprintf("%d урона", v) }, mainChar, false))
	add(buildIntNomination(gCombat, "Награды и ачивки года", "fa-medal", "gold", dists.AwardsTotal, fmtAwards, mainChar, false))

	// 3. Лидеры отделов
	const gDept = "Лидеры отделов"
	if crew != nil && len(crew.DeptShifts) > 0 {
		for _, dept := range nominationDepartmentOrder {
			icon, theme := TranslateDepartmentMeta(dept)
			deptChar := func(ck string) string { return chars.deptChar(dept, ck) }
			add(buildIntNomination(gDept, dept, icon, theme, crew.DeptShifts[dept], fmtShifts, deptChar, true))
		}
	}

	// 4. Синдикат и рейтинг
	const gAntag = "Синдикат и рейтинг"
	add(buildIntNomination(gAntag, "Активность на рольках", "fa-user-secret", "syndicate", dists.AntagRounds, fmtRounds, mainChar, false))
	add(buildFloatNomination(gAntag, "Винрейт антагониста", "fa-trophy", "syndicate", dists.AntagWinrate, fmtPct, fmtPct, fmtGames, mainChar))
	add(buildIntNomination(gAntag, "Закупы в Аплинке (TC)", "fa-gem", "syndicate", dists.TCSpent, func(v int) string { return fmt.Sprintf("%d TC", v) }, mainChar, false))
	add(buildIntNomination(gAntag, "Выполнено целей Синдиката", "fa-check-double", "syndicate", dists.ObjectivesDone, fmtObjs, mainChar, false))
	add(buildIntNomination(gAntag, "Жертв за Генокрада", "fa-dna", "syndicate", dists.LingVictims, fmtVictims, mainChar, false))
	add(buildIntNomination(gAntag, "Прирост MMR за год", "fa-arrow-trend-up", "gold", dists.YearMMRDelta, func(v int) string { return fmt.Sprintf("+%d MMR", v) }, mainChar, false))
	if year == DefaultYear() {
		add(buildIntNomination(gAntag, "Глобальный рейтинг MMR", "fa-ranking-star", "syndicate", dists.MMRGlobal, func(v int) string { return fmt.Sprintf("%d MMR", v) }, mainChar, false))
	}

	// 5. Лидеры ролей антагонистов
	const gAntagRoles = "Лидеры ролей антагонистов"
	if len(dists.AntagRoleCounts) > 0 {
		type roleEntry struct {
			raw     string
			ruTitle string
			icon    string
			dist    *RankedDist
		}
		roles := make([]roleEntry, 0, len(dists.AntagRoleCounts))
		titleCounts := make(map[string]int, len(dists.AntagRoleCounts))
		for raw, d := range dists.AntagRoleCounts {
			if !qualifiesForRoleRank(d) || len(d.Podium) == 0 {
				continue
			}
			ruTitle, icon := TranslateAntagRoleMeta(raw)
			roles = append(roles, roleEntry{raw: raw, ruTitle: ruTitle, icon: icon, dist: d})
			titleCounts[ruTitle]++
		}
		sort.Slice(roles, func(i, j int) bool {
			if roles[i].dist.LeaderVal != roles[j].dist.LeaderVal {
				return roles[i].dist.LeaderVal > roles[j].dist.LeaderVal
			}
			if roles[i].ruTitle != roles[j].ruTitle {
				return roles[i].ruTitle < roles[j].ruTitle
			}
			return roles[i].raw < roles[j].raw
		})
		for _, re := range roles {
			title := re.ruTitle
			if titleCounts[re.ruTitle] > 1 {
				title = fmt.Sprintf("%s (%s)", re.ruTitle, re.raw)
			}
			add(buildIntNomination(gAntagRoles, title, re.icon, "syndicate", re.dist, fmtGames, mainChar, true))
		}
	}

	return boards
}
