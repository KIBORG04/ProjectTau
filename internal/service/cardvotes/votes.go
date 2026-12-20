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
	"phrase":       `SELECT id,root_id,real_name AS title,last_phrase AS body FROM deaths WHERE btrim(last_phrase)<>''`,
	"announcement": `SELECT id,root_id,concat_ws(' · ',nullif(title,''),author) AS title,content AS body FROM communication_logs WHERE btrim(content)<>''`,
	"flavor":       `SELECT id,root_id,name AS title,flavor AS body FROM manifest_entries WHERE char_length(flavor)>5 AND name NOT LIKE 'syndicate drone%'`,
	"achievement":  `SELECT id,root_id,concat_ws(' · ',title,name) AS title,"desc" AS body FROM achievements WHERE title<>'' OR "desc"<>''`,
	"medal":        `SELECT id,root_id,concat_ws(' · ',medal_name,target_name) AS title,reason AS body FROM medals WHERE medal_name<>'' OR reason<>''`,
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
		var usage struct{ OneMinute, TenMinutes, Same int }
		if err := tx.Raw(`SELECT count(*) FILTER (WHERE created_at > now()-interval '1 minute') AS one_minute,
 count(*) FILTER (WHERE created_at > now()-interval '10 minutes') AS ten_minutes,
 count(*) FILTER (WHERE kind=? AND source_id=?) AS same
 FROM card_votes WHERE network=? AND created_at > now()-interval '24 hours'`, card.Kind, card.SourceID, network).Scan(&usage).Error; err != nil {
			return err
		}
		if usage.OneMinute >= 40 || usage.TenMinutes >= 300 || usage.Same >= 3 {
			return ErrLimited
		}
		var exists bool
		if err := tx.Raw("SELECT EXISTS (SELECT 1 FROM ("+sources[card.Kind]+") src WHERE id=?)", card.SourceID).Scan(&exists).Error; err != nil {
			return err
		}
		if !exists {
			return ErrMissing
		}
		vote := domain.CardVote{Kind: card.Kind, SourceID: card.SourceID, Value: value, Voter: voter, Network: network}
		result := tx.Clauses(clause.OnConflict{DoNothing: true}).Create(&vote)
		if result.Error != nil {
			return result.Error
		}
		if result.RowsAffected == 0 {
			return ErrDuplicate
		}
		return nil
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

func Leaders(db *gorm.DB, kind string, lowest bool) ([]Entry, error) {
	rows := make([]Entry, 0)
	if !ValidKind(kind) {
		return nil, ErrMissing
	}
	order := "v.score DESC, v.count DESC, v.source_id ASC"
	if lowest {
		order = "v.score ASC, v.count ASC, v.source_id DESC"
	}
	// Rank voted cards only. Break ties by participation, then stable source ID.
	err := db.Raw(`SELECT ?::text AS kind, v.source_id,s.root_id AS round_id,s.title,left(s.body,4000) AS body,v.score,v.count
 FROM (SELECT source_id,sum(value) AS score,count(*) AS count FROM card_votes
 WHERE kind=? AND NOT revoked GROUP BY source_id) v JOIN (`+sources[kind]+`) s ON s.id=v.source_id
 ORDER BY `+order+` LIMIT 10`, kind, kind).Scan(&rows).Error
	return rows, err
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
