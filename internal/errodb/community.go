package errodb

import (
	"context"
	"database/sql"
	"log"
	"sort"
	"strings"
)

// CommunityStats contains only aggregates. Library holdings have no year column.
type CommunityStats struct {
	Monthly   []MonthlyOnline         `json:"monthly,omitempty"`
	Cohorts   []PlayerCohort          `json:"cohorts,omitempty"`
	Bans      *BanStats               `json:"bans,omitempty"`
	Whitelist map[string]*AccessStats `json:"whitelist,omitempty"`
	Library   map[string]BookStats    `json:"library,omitempty"`
}

func (s CommunityStats) Empty() bool {
	return len(s.Monthly)+len(s.Cohorts)+len(s.Whitelist)+len(s.Library) == 0 && s.Bans == nil
}

type MonthlyOnline struct {
	Month  int `json:"month"`
	Unique int `json:"unique"`
	Logins int `json:"logins"`
	New    int `json:"new"`
	Night  int `json:"night"`
}

type PlayerCohort struct {
	Joined   int `json:"joined"`
	Active   int `json:"active"`
	Logins   int `json:"logins"`
	Retained int `json:"retained"`
	Veterans int `json:"veterans"`
	Hardcore int `json:"hardcore"`
}

type BanStats struct {
	ByType   map[string]int `json:"by_type"`
	ByJob    map[string]int `json:"by_job"`
	Unbanned int            `json:"unbanned"`
	Minutes  int            `json:"minutes"`
	Rookies  int            `json:"rookies"`
	Veterans int            `json:"veterans"`
}

type AccessStats struct {
	Granted int `json:"granted"`
	Revoked int `json:"revoked"`
}

type BookStats struct {
	Books int `json:"books"`
	Chars int `json:"chars"`
}

// Both sources use the same named columns. Only these fixed identifiers are
// included in queries. A missing view must not disable the other reports.
type communityView struct {
	table, yearColumn, columns string
}

var communityViews = []communityView{
	{"erro_monthly_online", "active_year", "active_month, unique_players, logins_count, new_players, night_logins"},
	{"erro_player_cohorts", "active_year", "join_year, active_players, logins_count, retained_1000m_players, veterans_10000m_players, hardcore_50000m_players"},
	{"erro_ban_stats", "ban_year", "bantype, job, bans_count, unbanned_count, total_duration_min, rookie_lt_1000m_bans, veteran_gt_10000m_bans"},
	{"erro_whitelist_stats", "event_year", "`role`, ban, records_count"},
	{"erro_library_stats", "", "category, books_count, total_chars"},
}

func (s *CommunityStats) add(table string, cols map[string]int, row []string) {
	str := func(key string) string { return csvField(cols, row, key) }
	num := func(key string) int { return csvInt(cols, row, key) }
	switch table {
	case "erro_monthly_online":
		if m := num("active_month"); m >= 1 && m <= 12 {
			s.Monthly = append(s.Monthly, MonthlyOnline{m, num("unique_players"), num("logins_count"), num("new_players"), num("night_logins")})
		}
	case "erro_player_cohorts":
		if y := num("join_year"); y > 0 {
			s.Cohorts = append(s.Cohorts, PlayerCohort{y, num("active_players"), num("logins_count"), num("retained_1000m_players"), num("veterans_10000m_players"), num("hardcore_50000m_players")})
		}
	case "erro_ban_stats":
		if s.Bans == nil {
			s.Bans = &BanStats{ByType: map[string]int{}, ByJob: map[string]int{}}
		}
		b := s.Bans
		kind := str("bantype")
		b.ByType[kind] += num("bans_count")
		if strings.HasPrefix(kind, "JOB_") && str("job") != "" {
			b.ByJob[str("job")] += num("bans_count")
		}
		b.Unbanned += num("unbanned_count")
		b.Minutes += num("total_duration_min")
		b.Rookies += num("rookie_lt_1000m_bans")
		b.Veterans += num("veteran_gt_10000m_bans")
	case "erro_whitelist_stats":
		role := str("role")
		if role == "" || (str("ban") != "0" && str("ban") != "1") {
			return
		}
		if s.Whitelist == nil {
			s.Whitelist = map[string]*AccessStats{}
		}
		if s.Whitelist[role] == nil {
			s.Whitelist[role] = &AccessStats{}
		}
		if num("ban") == 1 {
			s.Whitelist[role].Revoked += num("records_count")
		} else {
			s.Whitelist[role].Granted += num("records_count")
		}
	case "erro_library_stats":
		if s.Library == nil {
			s.Library = map[string]BookStats{}
		}
		s.Library[str("category")] = BookStats{num("books_count"), num("total_chars")}
	}
}

func (s *CommunityStats) sortRows() {
	sort.Slice(s.Monthly, func(i, j int) bool { return s.Monthly[i].Month < s.Monthly[j].Month })
	sort.Slice(s.Cohorts, func(i, j int) bool { return s.Cohorts[i].Joined < s.Cohorts[j].Joined })
}

func LoadCommunityCSV(dir string, year int) CommunityStats {
	var stats CommunityStats
	for _, view := range communityViews {
		path := findNewestCSV(dir, view.table)
		if path == "" {
			continue
		}
		err := readSemicolonCSV(path, func(cols map[string]int, row []string) {
			if view.yearColumn == "" || csvInt(cols, row, view.yearColumn) == year {
				stats.add(view.table, cols, row)
			}
		})
		if err != nil {
			log.Printf("[errodb] %s CSV unavailable: %v", view.table, err)
		}
	}
	stats.sortRows()
	return stats
}

func fetchCommunity(ctx context.Context, db *sql.DB, year int) CommunityStats {
	var stats CommunityStats
	for _, v := range communityViews {
		if err := stats.readView(ctx, db, v, year); err != nil {
			log.Printf("[errodb] optional view %s unavailable: %v", v.table, err)
		}
	}
	stats.sortRows()
	return stats
}

func (s *CommunityStats) readView(ctx context.Context, db *sql.DB, v communityView, year int) error {
	query := "SELECT " + v.columns + " FROM " + v.table
	var args []any
	if v.yearColumn != "" {
		query += " WHERE " + v.yearColumn + " = ?"
		args = append(args, year)
	}
	rows, err := db.QueryContext(ctx, query, args...)
	if err != nil {
		return err
	}
	defer rows.Close()
	names, err := rows.Columns()
	if err != nil {
		return err
	}
	cols := make(map[string]int, len(names))
	fields := make([]sql.NullString, len(names))
	dest := make([]any, len(names))
	for i, name := range names {
		cols[strings.ToLower(name)] = i
		dest[i] = &fields[i]
	}
	var records [][]string
	for rows.Next() {
		if err := rows.Scan(dest...); err != nil {
			return err
		}
		row := make([]string, len(fields))
		for i, field := range fields {
			row[i] = field.String
		}
		records = append(records, row)
	}
	if err := rows.Err(); err != nil {
		return err
	}
	for _, record := range records {
		s.add(v.table, cols, record)
	}
	return nil
}
