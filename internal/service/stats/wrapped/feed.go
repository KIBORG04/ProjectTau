package wrapped

import (
	"context"
	"strings"
	"unicode/utf8"

	r "ssstatistics/internal/repository"
)

const (
	defaultServerFeedLimit = 24
	maxServerFeedLimit     = 40
	maxFeedSeedRunes       = 64
)

// NormalizeServerAnnounceKind validates and normalizes the station teletype filter kind.
func NormalizeServerAnnounceKind(raw string) (string, bool) {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "", "all":
		return "all", true
	case "fax":
		return "fax", true
	case "centcomm":
		return "centcomm", true
	case "station":
		return "station", true
	default:
		return "", false
	}
}

func clampServerFeedPage(offset, limit int) (int, int) {
	if offset < 0 {
		offset = 0
	}
	if limit <= 0 {
		limit = defaultServerFeedLimit
	} else if limit > maxServerFeedLimit {
		limit = maxServerFeedLimit
	}
	return offset, limit
}

func normalizeFeedSeed(raw string) string {
	s := strings.TrimSpace(raw)
	if s == "" {
		return "0"
	}
	if utf8.RuneCountInString(s) > maxFeedSeedRunes {
		runes := []rune(s)
		return string(runes[:maxFeedSeedRunes])
	}
	return s
}

// ServerPhrasesFeedContext returns a deterministic seeded page of all unique last words for a year.
func ServerPhrasesFeedContext(ctx context.Context, year int, seed string, offset, limit int) (*ServerPhrasesFeedResponse, error) {
	offset, limit = clampServerFeedPage(offset, limit)
	normSeed := normalizeFeedSeed(seed)
	resp := &ServerPhrasesFeedResponse{
		Year:       year,
		Seed:       normSeed,
		Offset:     offset,
		NextOffset: offset,
		Limit:      limit,
		Items:      []QuoteItem{},
	}

	db := r.Database.WithContext(ctx)
	dateFrom, dateTo, _ := YearDateRange(year)
	bounds := getYearRoundBoundsDB(db, dateFrom, dateTo)
	if bounds.Count == 0 {
		return resp, nil
	}

	var rows []lastWordRow
	query := `
		WITH dedup AS (
			SELECT DISTINCT ON (d.root_id, lower(btrim(d.last_phrase)))
			       d.id, d.root_id AS round_id, r.date::text AS date,
			       r.map AS map_name, d.death_x AS x, d.death_y AS y, d.death_z AS z,
			       d.mind_name AS author, d.assigned_role, d.last_phrase, d.last_attacker_name AS attacker
			FROM deaths d JOIN roots r ON r.round_id = d.root_id
			WHERE r.date BETWEEN ? AND ? AND d.root_id BETWEEN ? AND ?
			  AND btrim(d.last_phrase) <> ''
			  AND d.mind_name <> '' AND lower(d.mind_name) <> 'unknown'
			ORDER BY d.root_id, lower(btrim(d.last_phrase)), d.id
		), sample AS (
			SELECT *, COUNT(*) OVER ()::int AS total_phrases
			FROM dedup
			ORDER BY md5(id::text || ?), id
			LIMIT ? OFFSET ?
		)
		` + lastWordContextSQL + `
		ORDER BY md5(q.id::text || ?), q.id`
	if err := db.Raw(query, dateFrom, dateTo, bounds.MinID, bounds.MaxID, normSeed, limit, offset, normSeed).Scan(&rows).Error; err != nil {
		return nil, err
	}

	if len(rows) > 0 {
		resp.Total = rows[0].TotalPhrases
		resp.NextOffset = offset + len(rows)
		for _, row := range rows {
			quote := row.quote()
			if quote.Text != "" {
				attachQuoteLocation(&quote, row)
				resp.Items = append(resp.Items, quote)
			}
		}
		resp.HasMore = resp.NextOffset < resp.Total
		return resp, nil
	}

	if offset > 0 {
		var total int
		countQuery := `
			SELECT COUNT(*)::int FROM (
				SELECT DISTINCT ON (d.root_id, lower(btrim(d.last_phrase))) d.id
				FROM deaths d JOIN roots r ON r.round_id = d.root_id
				WHERE r.date BETWEEN ? AND ? AND d.root_id BETWEEN ? AND ?
				  AND btrim(d.last_phrase) <> ''
				  AND d.mind_name <> '' AND lower(d.mind_name) <> 'unknown'
				ORDER BY d.root_id, lower(btrim(d.last_phrase)), d.id
			) dedup`
		if err := db.Raw(countQuery, dateFrom, dateTo, bounds.MinID, bounds.MaxID).Scan(&total).Error; err != nil {
			return nil, err
		}
		resp.Total = total
	}
	return resp, nil
}

// ServerAnnouncesFeedContext returns a deterministic seeded page of station faxes and announcements for a year.
func ServerAnnouncesFeedContext(ctx context.Context, year int, kind, seed string, offset, limit int) (*ServerAnnouncesFeedResponse, error) {
	normKind, ok := NormalizeServerAnnounceKind(kind)
	if !ok {
		normKind = "all"
	}
	offset, limit = clampServerFeedPage(offset, limit)
	normSeed := normalizeFeedSeed(seed)
	resp := &ServerAnnouncesFeedResponse{
		Year:       year,
		Kind:       normKind,
		Seed:       normSeed,
		Offset:     offset,
		NextOffset: offset,
		Limit:      limit,
		Items:      []QuoteItem{},
	}

	db := r.Database.WithContext(ctx)
	dateFrom, dateTo, _ := YearDateRange(year)
	bounds := getYearRoundBoundsDB(db, dateFrom, dateTo)
	if bounds.Count == 0 {
		return resp, nil
	}

	var counts struct {
		AllCount  int
		Announces int
		Faxes     int
		Centcomm  int
	}
	if err := db.Raw(`
		SELECT COUNT(*)::int AS all_count,
		       COUNT(*) FILTER (WHERE c.type = 'station')::int AS announces,
		       COUNT(*) FILTER (WHERE c.type = 'fax-station')::int AS faxes,
		       COUNT(*) FILTER (WHERE c.type = 'fax-centcomm')::int AS centcomm
		FROM communication_logs c
		JOIN roots r ON r.round_id = c.root_id
		WHERE r.date BETWEEN ? AND ?
		  AND c.root_id BETWEEN ? AND ?
		  AND btrim(c.content) <> '';
	`, dateFrom, dateTo, bounds.MinID, bounds.MaxID).Scan(&counts).Error; err != nil {
		return nil, err
	}
	resp.AllCount = counts.AllCount
	resp.AnnouncesCount = counts.Announces
	resp.FaxesCount = counts.Faxes
	resp.CentcommCount = counts.Centcomm
	switch normKind {
	case "fax":
		resp.Total = counts.Faxes
	case "centcomm":
		resp.Total = counts.Centcomm
	case "station":
		resp.Total = counts.Announces
	default:
		resp.Total = counts.AllCount
	}

	var rows []commLogRow
	query := `
		SELECT c.id, c.root_id AS round_id, r.date::text AS date, c.author, c.title, c.content, c.type
		FROM communication_logs c
		JOIN roots r ON r.round_id = c.root_id
		WHERE r.date BETWEEN ? AND ?
		  AND c.root_id BETWEEN ? AND ?
		  AND btrim(c.content) <> ''`
	args := []any{dateFrom, dateTo, bounds.MinID, bounds.MaxID}
	switch normKind {
	case "fax":
		query += ` AND c.type = 'fax-station'`
	case "centcomm":
		query += ` AND c.type = 'fax-centcomm'`
	case "station":
		query += ` AND c.type = 'station'`
	}
	query += ` ORDER BY md5(c.id::text || ?), c.id LIMIT ? OFFSET ?;`
	args = append(args, normSeed, limit+1, offset)

	if err := db.Raw(query, args...).Scan(&rows).Error; err != nil {
		return nil, err
	}
	if len(rows) > limit {
		resp.HasMore = true
		rows = rows[:limit]
	}
	resp.NextOffset = offset + len(rows)
	for _, row := range rows {
		if item, ok := formatCommunicationQuote(row); ok {
			resp.Items = append(resp.Items, item)
		}
	}
	return resp, nil
}
