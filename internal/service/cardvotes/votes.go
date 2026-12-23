// Package cardvotes keeps anonymous votes separate from cached reports.
package cardvotes

import (
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"net/netip"
	"strings"
	"time"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"
	"ssstatistics/internal/domain"
)

var (
	ErrLimited   = errors.New("network limit")
	ErrMissing   = errors.New("unknown card")
	ErrDuplicate = errors.New("already voted")
)

// SQL identifiers and projections are fixed here, never supplied by the client.
var sources = map[string]string{
	"phrase":       `SELECT id,root_id,'' AS subtype,real_name AS title,last_phrase AS body FROM deaths WHERE btrim(last_phrase)<>''`,
	"announcement": `SELECT id,root_id,type AS subtype,concat_ws(' · ',nullif(title,''),author) AS title,content AS body FROM communication_logs WHERE btrim(content)<>''`,
	"flavor":       `SELECT id,root_id,'' AS subtype,name AS title,flavor AS body FROM manifest_entries WHERE char_length(flavor)>5 AND name NOT LIKE 'syndicate drone%'`,
	"achievement":  `SELECT id,root_id,'' AS subtype,concat_ws(' · ',title,name) AS title,"desc" AS body FROM achievements WHERE title<>'' OR "desc"<>''`,
	"medal":        `SELECT id,root_id,parent_name AS subtype,concat_ws(' · ',medal_name,target_name) AS title,reason AS body FROM medals WHERE medal_name<>'' OR reason<>''`,
}

type Card struct {
	Kind     string `json:"kind"`
	SourceID int32  `json:"id"`
}

func (c Card) Valid() bool       { return c.SourceID > 0 && sources[c.Kind] != "" }
func ValidKind(kind string) bool { return sources[kind] != "" }

type Score struct {
	Card    `gorm:"embedded"`
	Score   int  `json:"score"`
	Mine    int  `json:"mine"`
	Revoked bool `json:"revoked"`
}

type Entry struct {
	Card    `gorm:"embedded"`
	RoundID int32  `json:"round"`
	Date    string `json:"date,omitempty"`
	Subtype string `json:"subtype,omitempty"`
	Title   string `json:"title"`
	Body    string `json:"body"`
	Score   int    `json:"score"`
	Count   int    `json:"count"`
}
type Ballot struct {
	Card      `gorm:"embedded"`
	ID        int64     `json:"ballot"`
	Title     string    `json:"title"`
	Body      string    `json:"body"`
	CreatedAt time.Time `json:"created"`
	Value     int       `json:"value"`
	Revoked   bool      `json:"revoked"`
	Cluster   int       `json:"cluster"`
}

// LoadKey is lazy, so a missing migration cannot prevent the archive from opening.
func LoadKey(db *gorm.DB) (string, error) {
	var key domain.CardVoteKey
	err := db.Take(&key, 1).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		key = domain.CardVoteKey{ID: 1, Secret: rand.Text()}
		if err = db.Clauses(clause.OnConflict{DoNothing: true}).Create(&key).Error; err == nil {
			err = db.Take(&key, 1).Error
		}
	}
	return key.Secret, err
}

func Digest(secret, scope, value string) string {
	mac := hmac.New(sha256.New, []byte(secret))
	mac.Write([]byte(scope + "|" + value))
	return hex.EncodeToString(mac.Sum(nil))
}

// IPv6 privacy addresses within the same /64 share the network throttle.
func Network(secret, ip string) string {
	addr, err := netip.ParseAddr(ip)
	if err != nil {
		return ""
	}
	addr = addr.Unmap()
	if addr.Is6() {
		addr = netip.PrefixFrom(addr, 64).Masked().Addr()
	}
	return Digest(secret, "network", addr.String())
}

func Cast(db *gorm.DB, card Card, value int16, voter, network string) error {
	if !card.Valid() || (value != 1 && value != -1) || network == "" || voter == "" {
		return ErrMissing
	}
	return db.Transaction(func(tx *gorm.DB) error {
		// Serialize quota checks across processes for this network only.
		if err := tx.Exec("SELECT pg_advisory_xact_lock(hashtextextended(?, 7213))", network).Error; err != nil {
			return err
		}
		// Keep the lock in a separate statement: after waiting, READ COMMITTED
		// must take a fresh snapshot before checking the rolling quotas.
		var status string
		err := tx.Raw(`WITH quota AS (
          SELECT count(*) FILTER (WHERE created_at > now()-interval '1 minute') >= 40
              OR count(*) FILTER (WHERE created_at > now()-interval '10 minutes') >= 300
              OR count(*) FILTER (WHERE kind=? AND source_id=?) >= 3 AS limited
          FROM card_votes WHERE network=? AND created_at > now()-interval '24 hours'
        ), eligible AS (
          SELECT limited, EXISTS(SELECT 1 FROM (`+sources[card.Kind]+`) src WHERE id=?) AS present FROM quota
        ), inserted AS (
          INSERT INTO card_votes (kind,source_id,voter,network,created_at,value,revoked)
          SELECT ?,?,?,?,statement_timestamp(),?::smallint,false FROM eligible WHERE present AND NOT limited
          ON CONFLICT (kind,source_id,voter) DO NOTHING RETURNING 1
        )
        SELECT CASE WHEN limited THEN 'limited' WHEN NOT present THEN 'missing'
          WHEN EXISTS(SELECT 1 FROM inserted) THEN 'ok' ELSE 'duplicate' END FROM eligible`,
			card.Kind, card.SourceID, network, card.SourceID, card.Kind, card.SourceID, voter, network, value).Scan(&status).Error
		if err != nil {
			return err
		}
		switch status {
		case "limited":
			return ErrLimited
		case "missing":
			return ErrMissing
		case "duplicate":
			return ErrDuplicate
		case "ok":
			return nil
		default:
			return errors.New("unknown vote result")
		}

	})
}

func Scores(db *gorm.DB, cards []Card, voter string) ([]Score, error) {
	out := make([]Score, 0)
	if len(cards) == 0 {
		return out, nil
	}
	pairs := make([][]any, 0, len(cards))
	for _, c := range cards {
		pairs = append(pairs, []any{c.Kind, c.SourceID})
	}
	err := db.Raw(`SELECT kind,source_id,coalesce(sum(value) FILTER(WHERE NOT revoked),0) AS score,
 coalesce(max(value) FILTER(WHERE voter=? AND NOT revoked),0) AS mine,
 bool_or(voter=? AND revoked) AS revoked
 FROM card_votes WHERE (kind,source_id) IN ? GROUP BY kind,source_id`, voter, voter, pairs).Scan(&out).Error
	return out, err
}

// PhraseDeck returns a repeatable selection for a given seed. The daily seed
// changes at midnight Moscow time. Random seeds are used for continuous browsing.
func PhraseDeck(db *gorm.DB, seed string, daily bool) ([]Entry, error) {
	limit := 40
	if daily {
		limit = 10
	}
	var rows []Entry
	err := db.Raw(`SELECT 'phrase' AS kind,id AS source_id,root_id AS round_id,
        real_name AS title,last_phrase AS body
        FROM deaths WHERE btrim(last_phrase)<>''
        ORDER BY md5(id::text || ?),id LIMIT ?`, seed, limit).Scan(&rows).Error
	return rows, err
}

func Leaders(db *gorm.DB, kind string, lowest bool) ([]Entry, error) {
	return LeadersForYear(db, kind, 0, lowest)
}

func LeadersForYear(db *gorm.DB, kind string, year int, lowest bool) ([]Entry, error) {
	rows := make([]Entry, 0)
	if !ValidKind(kind) {
		return nil, ErrMissing
	}
	order := "v.score DESC, v.count DESC, v.source_id ASC"
	if lowest {
		order = "v.score ASC, v.count ASC, v.source_id DESC"
	}
	// Rank voted cards only. Break ties by participation, then stable source ID.
	if year > 0 {
		dateFrom := fmt.Sprintf("%04d-01-01", year)
		dateTo := fmt.Sprintf("%04d-01-01", year+1)
		err := db.Raw(`SELECT ?::text AS kind, v.source_id,s.root_id AS round_id,r.date::text AS date,s.subtype,s.title,left(s.body,4000) AS body,v.score,v.count
 FROM (SELECT source_id,sum(value) AS score,count(*) AS count FROM card_votes
 WHERE kind=? AND NOT revoked GROUP BY source_id) v
 JOIN (`+sources[kind]+`) s ON s.id=v.source_id
 JOIN roots r ON r.round_id=s.root_id
 WHERE r.date >= ? AND r.date < ?
 ORDER BY `+order+` LIMIT 10`, kind, kind, dateFrom, dateTo).Scan(&rows).Error
		return rows, err
	}
	err := db.Raw(`SELECT ?::text AS kind, v.source_id,s.root_id AS round_id,s.subtype,s.title,left(s.body,4000) AS body,v.score,v.count
 FROM (SELECT source_id,sum(value) AS score,count(*) AS count FROM card_votes
 WHERE kind=? AND NOT revoked GROUP BY source_id) v JOIN (`+sources[kind]+`) s ON s.id=v.source_id
 ORDER BY `+order+` LIMIT 10`, kind, kind).Scan(&rows).Error
	return rows, err
}

// LeadersPage returns a paginated slice of voted cards across one or more valid kinds.
func LeadersPage(db *gorm.DB, kinds []string, year int, lowest bool, offset, limit int) ([]Entry, int, error) {
	if len(kinds) == 0 || offset < 0 || limit < 1 || limit > 50 {
		return nil, 0, ErrMissing
	}
	seen := make(map[string]struct{}, len(kinds))
	unique := make([]string, 0, len(kinds))
	for _, k := range kinds {
		if !ValidKind(k) {
			return nil, 0, ErrMissing
		}
		if _, ok := seen[k]; !ok {
			seen[k] = struct{}{}
			unique = append(unique, k)
		}
	}

	var args []any
	var votedSQL, srcSQL string
	if len(unique) == 1 {
		k := unique[0]
		votedSQL = `SELECT ?::text AS kind, source_id, sum(value)::int AS score, count(*)::int AS count
 FROM card_votes WHERE kind=? AND NOT revoked GROUP BY source_id`
		args = append(args, k, k)
		srcSQL = fmt.Sprintf(`SELECT '%s'::text AS kind, id, root_id, subtype::text AS subtype, title::text AS title, body::text AS body FROM (%s) s0`, k, sources[k])
	} else {
		votedSQL = `SELECT kind, source_id, sum(value)::int AS score, count(*)::int AS count
 FROM card_votes WHERE kind IN ? AND NOT revoked GROUP BY kind, source_id`
		args = append(args, unique)
		parts := make([]string, 0, len(unique))
		for i, k := range unique {
			parts = append(parts, fmt.Sprintf(`SELECT '%s'::text AS kind, id, root_id, subtype::text AS subtype, title::text AS title, body::text AS body FROM (%s) s%d`, k, sources[k], i))
		}
		srcSQL = strings.Join(parts, " UNION ALL ")
	}

	dateSelect := `''::text AS date`
	rootJoin := ""
	if year > 0 {
		dateSelect = `r.date::text AS date`
		rootJoin = ` JOIN roots r ON r.round_id=s.root_id WHERE r.date >= ? AND r.date < ?`
		args = append(args, fmt.Sprintf("%04d-01-01", year), fmt.Sprintf("%04d-01-01", year+1))
	}

	order := "score DESC, count DESC, source_id ASC, kind ASC"
	if lowest {
		order = "score ASC, count ASC, source_id DESC, kind DESC"
	}

	cte := `WITH voted AS (` + votedSQL + `), src AS (` + srcSQL + `), ranked AS (
 SELECT v.kind, v.source_id, s.root_id AS round_id, ` + dateSelect + `, s.subtype, s.title, left(s.body,4000) AS body, v.score, v.count
 FROM voted v JOIN src s ON s.kind=v.kind AND s.id=v.source_id` + rootJoin + `
)`

	type pagedEntry struct {
		Entry      `gorm:"embedded"`
		TotalCount int `gorm:"column:total_count"`
	}
	pageArgs := append(append([]any(nil), args...), limit, offset)
	var paged []pagedEntry
	if err := db.Raw(cte+` SELECT kind, source_id, round_id, date, subtype, title, body, score, count, COUNT(*) OVER()::int AS total_count FROM ranked ORDER BY `+order+` LIMIT ? OFFSET ?`, pageArgs...).Scan(&paged).Error; err != nil {
		return nil, 0, err
	}

	rows := make([]Entry, 0, len(paged))
	total := 0
	if len(paged) > 0 {
		total = paged[0].TotalCount
		for _, p := range paged {
			rows = append(rows, p.Entry)
		}
	} else if offset > 0 {
		if err := db.Raw(cte+` SELECT COUNT(*)::int FROM ranked`, args...).Scan(&total).Error; err != nil {
			return nil, 0, err
		}
	}
	return rows, total, nil
}

// History returns only the count of nearby votes from this network, never the network key.
func History(db *gorm.DB, before int64, card Card) ([]Ballot, error) {
	query := db.Model(&domain.CardVote{}).Order("id DESC").Limit(50)
	if before > 0 {
		query = query.Where("id < ?", before)
	}
	if card.Valid() {
		query = query.Where("kind=? AND source_id=?", card.Kind, card.SourceID)
	}
	var sourcesSQL []string
	for _, kind := range []string{"phrase", "announcement", "flavor", "achievement", "medal"} {
		sourcesSQL = append(sourcesSQL, fmt.Sprintf("SELECT '%s' AS kind, id, title, body FROM (%s) src", kind, sources[kind]))
	}
	rows := make([]Ballot, 0)
	err := db.Raw(`SELECT v.id,v.kind,v.source_id,v.created_at,v.value,v.revoked,s.title,left(s.body,280) AS body,
 (SELECT count(*) FROM card_votes n WHERE n.network=v.network AND n.kind=v.kind AND n.source_id=v.source_id
 AND n.created_at BETWEEN v.created_at-interval '24 hours' AND v.created_at+interval '24 hours') AS cluster
 FROM (?) v LEFT JOIN (`+strings.Join(sourcesSQL, " UNION ALL ")+`) s ON s.kind=v.kind AND s.id=v.source_id ORDER BY v.id DESC`, query).Scan(&rows).Error
	return rows, err
}

func Moderate(db *gorm.DB, ids []int64, revoke bool) (int64, error) {
	result := db.Model(&domain.CardVote{}).Where("id IN ? AND revoked <> ?", ids, revoke).Update("revoked", revoke)
	return result.RowsAffected, result.Error
}
