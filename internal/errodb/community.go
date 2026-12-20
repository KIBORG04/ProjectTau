package errodb

import (
	"context"
	"database/sql"
	"html"
	"log"
	"regexp"
	"sort"
	"strings"
)

var (
	libraryBreakTagRe = regexp.MustCompile(`(?i)<\s*br\s*/?\s*>`)
	libraryCP1251YaRe = regexp.MustCompile(`(?i)&#(?:0*255|x0*ff);`)
)

// CleanLibraryText decodes HTML entities stored in BYOND library metadata
// (including CP1251 'я' encoded as &#255;/&#xFF; and double-escaped entities),
// replaces <br> tags with spaces, and collapses whitespace.
func CleanLibraryText(raw string) string {
	s := raw
	for range 2 {
		// BYOND CP1251 encodes Cyrillic 'я' (0xFF) as &#255;, which html.UnescapeString turns into 'ÿ'.
		next := libraryCP1251YaRe.ReplaceAllString(s, "я")
		next = html.UnescapeString(next)
		if next == s {
			break
		}
		s = next
	}
	s = libraryBreakTagRe.ReplaceAllString(s, " ")
	return strings.Join(strings.Fields(s), " ")
}

// CommunityStats contains only aggregates and public library metadata. Library holdings have no year column.
type CommunityStats struct {
	Monthly               []MonthlyOnline         `json:"monthly,omitempty"`
	Cohorts               []PlayerCohort          `json:"cohorts,omitempty"`
	Bans                  *BanStats               `json:"bans,omitempty"`
	Whitelist             map[string]*AccessStats `json:"whitelist,omitempty"`
	Library               map[string]BookStats    `json:"library,omitempty"`
	PrevYearNewPlayers    int                     `json:"prev_year_new_players,omitempty"`
	PrevYearActivePlayers int                     `json:"prev_year_active_players,omitempty"`
	FeaturedBooks         []LibraryBook           `json:"featured_books,omitempty"`
	RecentBooks           []LibraryBook           `json:"recent_books,omitempty"`

	prevYearCohortNew int
	allBooks          []LibraryBook
}

func (s CommunityStats) Empty() bool {
	return len(s.Monthly)+len(s.Cohorts)+len(s.Whitelist)+len(s.Library)+len(s.FeaturedBooks)+len(s.RecentBooks) == 0 && s.Bans == nil
}

type MonthlyOnline struct {
	Month  int `json:"month"`
	Unique int `json:"unique"`
	Logins int `json:"logins"`
	New    int `json:"new"`
	Night  int `json:"night"`
}

type PlayerCohort struct {
	Joined     int `json:"joined"`
	Active     int `json:"active"`
	Logins     int `json:"logins"`
	Retained   int `json:"retained"`
	Veterans   int `json:"veterans"`
	Hardcore   int `json:"hardcore"`
	Active5d   int `json:"active_5d,omitempty"`
	Regular20d int `json:"regular_20d,omitempty"`
}

type BanJobStat struct {
	Total    int `json:"total"`
	Single   int `json:"single"`
	Batch    int `json:"batch"`
	Unbanned int `json:"unbanned,omitempty"`
	Minutes  int `json:"minutes,omitempty"`
}

type BanStats struct {
	ByType      map[string]int         `json:"by_type"`
	ByJob       map[string]int         `json:"by_job"`
	ByJobDetail map[string]*BanJobStat `json:"by_job_detail,omitempty"`
	RawRows     int                    `json:"raw_rows,omitempty"`
	Unbanned    int                    `json:"unbanned"`
	Minutes     int                    `json:"minutes"`
	Rookies     int                    `json:"rookies"`
	Veterans    int                    `json:"veterans"`
}

type AccessStats struct {
	Granted int `json:"granted"`
	Revoked int `json:"revoked"`
}

type BookStats struct {
	Books int `json:"books"`
	Chars int `json:"chars"`
}

type LibraryBook struct {
	ID       int    `json:"id"`
	Category string `json:"category"`
	Title    string `json:"title"`
	Author   string `json:"author"`
	Chars    int    `json:"chars"`
}

// Both sources use the same named columns. Only these fixed identifiers are
// included in queries. A missing view must not disable the other reports.
type communityView struct {
	table, yearColumn, columns, fallbackColumns string
	includePrevYear                             bool
}

var communityViews = []communityView{
	{
		table:           "erro_monthly_online",
		yearColumn:      "active_year",
		columns:         "active_year, active_month, unique_players, logins_count, new_players, night_logins",
		includePrevYear: true,
	},
	{
		table:           "erro_player_cohorts",
		yearColumn:      "active_year",
		columns:         "active_year, join_year, active_players, logins_count, active_5d_players, regular_20d_players",
		fallbackColumns: "active_year, join_year, active_players, logins_count, retained_1000m_players, veterans_10000m_players, hardcore_50000m_players",
		includePrevYear: true,
	},
	{
		table:           "erro_ban_stats",
		yearColumn:      "ban_year",
		columns:         "bantype, bans_count, raw_rows_count, unbanned_count, total_duration_min, rookie_lt_1000m_bans, veteran_gt_10000m_bans",
		fallbackColumns: "bantype, job, bans_count, unbanned_count, total_duration_min, rookie_lt_1000m_bans, veteran_gt_10000m_bans",
	},
	{
		table:      "erro_ban_job_stats",
		yearColumn: "ban_year",
		columns:    "bantype, job, bans_count, single_job_bans, batch_job_bans, unbanned_count, total_duration_min",
	},
	{
		table:      "erro_whitelist_stats",
		yearColumn: "event_year",
		columns:    "`role`, ban, records_count",
	},
	{
		table:   "erro_library_stats",
		columns: "category, books_count, total_chars",
	},
	{
		table:   "erro_library_books",
		columns: "id, category, title, author, chars_count",
	},
}

func (s *CommunityStats) ensureBans() *BanStats {
	if s.Bans == nil {
		s.Bans = &BanStats{ByType: map[string]int{}, ByJob: map[string]int{}}
	}
	return s.Bans
}

func (s *CommunityStats) addPrevYear(table string, cols map[string]int, row []string, prevYear int) {
	num := func(key string) int { return csvInt(cols, row, key) }
	switch table {
	case "erro_monthly_online":
		s.PrevYearNewPlayers += num("new_players")
	case "erro_player_cohorts":
		act := num("active_players")
		s.PrevYearActivePlayers += act
		if num("join_year") == prevYear {
			s.prevYearCohortNew += act
		}
	}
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
			s.Cohorts = append(s.Cohorts, PlayerCohort{
				Joined:     y,
				Active:     num("active_players"),
				Logins:     num("logins_count"),
				Retained:   num("retained_1000m_players"),
				Veterans:   num("veterans_10000m_players"),
				Hardcore:   num("hardcore_50000m_players"),
				Active5d:   num("active_5d_players"),
				Regular20d: num("regular_20d_players"),
			})
		}
	case "erro_ban_stats":
		b := s.ensureBans()
		kind := str("bantype")
		b.ByType[kind] += num("bans_count")
		if strings.HasPrefix(kind, "JOB_") && str("job") != "" {
			b.ByJob[str("job")] += num("bans_count")
		}
		b.RawRows += num("raw_rows_count")
		b.Unbanned += num("unbanned_count")
		b.Minutes += num("total_duration_min")
		b.Rookies += num("rookie_lt_1000m_bans")
		b.Veterans += num("veteran_gt_10000m_bans")
	case "erro_ban_job_stats":
		job := str("job")
		if job == "" {
			return
		}
		b := s.ensureBans()
		if b.ByJobDetail == nil {
			b.ByJobDetail = map[string]*BanJobStat{}
		}
		st := b.ByJobDetail[job]
		if st == nil {
			st = &BanJobStat{}
			b.ByJobDetail[job] = st
		}
		st.Total += num("bans_count")
		st.Single += num("single_job_bans")
		st.Batch += num("batch_job_bans")
		st.Unbanned += num("unbanned_count")
		st.Minutes += num("total_duration_min")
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
	case "erro_library_books":
		title := CleanLibraryText(str("title"))
		if title == "" {
			return
		}
		s.allBooks = append(s.allBooks, LibraryBook{
			ID:       num("id"),
			Category: str("category"),
			Title:    title,
			Author:   CleanLibraryText(str("author")),
			Chars:    num("chars_count"),
		})
	}
}

func (s *CommunityStats) finalize() {
	sort.Slice(s.Monthly, func(i, j int) bool { return s.Monthly[i].Month < s.Monthly[j].Month })
	sort.Slice(s.Cohorts, func(i, j int) bool { return s.Cohorts[i].Joined < s.Cohorts[j].Joined })
	if s.PrevYearNewPlayers == 0 && s.prevYearCohortNew > 0 {
		s.PrevYearNewPlayers = s.prevYearCohortNew
	}
	if s.Bans != nil && len(s.Bans.ByJobDetail) > 0 {
		s.Bans.ByJob = make(map[string]int, len(s.Bans.ByJobDetail))
		for job, st := range s.Bans.ByJobDetail {
			s.Bans.ByJob[job] = st.Total
		}
	}
	if len(s.allBooks) > 0 {
		const maxShowcase = 100
		byChars := append([]LibraryBook(nil), s.allBooks...)
		sort.Slice(byChars, func(i, j int) bool {
			if byChars[i].Chars == byChars[j].Chars {
				return byChars[i].ID > byChars[j].ID
			}
			return byChars[i].Chars > byChars[j].Chars
		})
		if len(byChars) > maxShowcase {
			byChars = byChars[:maxShowcase]
		}
		s.FeaturedBooks = byChars

		byID := append([]LibraryBook(nil), s.allBooks...)
		sort.Slice(byID, func(i, j int) bool { return byID[i].ID > byID[j].ID })
		if len(byID) > maxShowcase {
			byID = byID[:maxShowcase]
		}
		s.RecentBooks = byID
		s.allBooks = nil
	}
}

func LoadCommunityCSV(dir string, year int) CommunityStats {
	var stats CommunityStats
	for _, view := range communityViews {
		path := findNewestCSV(dir, view.table)
		if path == "" {
			continue
		}
		err := readSemicolonCSV(path, func(cols map[string]int, row []string) {
			if view.yearColumn == "" {
				stats.add(view.table, cols, row)
				return
			}
			rowYear := csvInt(cols, row, view.yearColumn)
			if rowYear == year {
				stats.add(view.table, cols, row)
			} else if view.includePrevYear && rowYear == year-1 {
				stats.addPrevYear(view.table, cols, row, year-1)
			}
		})
		if err != nil {
			log.Printf("[errodb] %s CSV unavailable: %v", view.table, err)
		}
	}
	stats.finalize()
	return stats
}

func fetchCommunity(ctx context.Context, db *sql.DB, year int) CommunityStats {
	var stats CommunityStats
	for _, v := range communityViews {
		if err := stats.readView(ctx, db, v, year); err != nil {
			log.Printf("[errodb] optional view %s unavailable: %v", v.table, err)
		}
	}
	stats.finalize()
	return stats
}

func (s *CommunityStats) queryView(ctx context.Context, db *sql.DB, v communityView, columns string, year int) error {
	query := "SELECT " + columns + " FROM " + v.table
	var args []any
	if v.yearColumn != "" && v.includePrevYear {
		query += " WHERE " + v.yearColumn + " IN (?, ?)"
		args = append(args, year, year-1)
	} else if v.yearColumn != "" {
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
		if v.yearColumn != "" && v.includePrevYear {
			rowYear := csvInt(cols, record, strings.ToLower(v.yearColumn))
			if rowYear == year-1 {
				s.addPrevYear(v.table, cols, record, year-1)
				continue
			}
			if rowYear != year {
				continue
			}
		}
		s.add(v.table, cols, record)
	}
	return nil
}

func (s *CommunityStats) readView(ctx context.Context, db *sql.DB, v communityView, year int) error {
	err := s.queryView(ctx, db, v, v.columns, year)
	if err != nil && v.fallbackColumns != "" {
		return s.queryView(ctx, db, v, v.fallbackColumns, year)
	}
	return err
}
