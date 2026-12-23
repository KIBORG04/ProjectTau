package controller

import (
	"context"
	"crypto/hmac"
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/gin-gonic/gin"
	"golang.org/x/sync/singleflight"
	r "ssstatistics/internal/repository"
	votes "ssstatistics/internal/service/cardvotes"
	"ssstatistics/internal/service/stats/wrapped"
)

const (
	ballotCookie        = "tau_ballot"
	cardLeadersCacheTTL = 15 * time.Second
)

var (
	ballotKey          atomic.Pointer[string]
	cardScoresLimiter  = newIPRateLimiter(120, time.Minute)
	cardLeadersLimiter = newIPRateLimiter(120, time.Minute)

	cardLeadersCacheMu sync.RWMutex
	cardLeadersCache   = make(map[string]cachedCardLeaders)
	cardLeadersFlight  singleflight.Group
)

type cachedCardLeaders struct {
	data      []byte
	expiresAt time.Time
}

func invalidateCardLeadersCache() {
	cardLeadersCacheMu.Lock()
	clear(cardLeadersCache)
	cardLeadersCacheMu.Unlock()
}

func ballotSecret(c *gin.Context) string {
	if key := ballotKey.Load(); key != nil {
		return *key
	}
	key, err := votes.LoadKey(r.Database.WithContext(c.Request.Context()))
	if err != nil || len(key) < 20 {
		return ""
	}
	ballotKey.Store(&key)
	return key
}

func ballotIdentity(c *gin.Context, secret string, issue bool) string {
	token, _ := c.Cookie(ballotCookie)
	id, signature, _ := strings.Cut(token, ".")
	if id == "" || !hmac.Equal([]byte(signature), []byte(votes.Digest(secret, "cookie", id))) {
		if !issue {
			return ""
		}
		id = rand.Text()
		c.SetSameSite(http.SameSiteLaxMode)
		c.SetCookie(ballotCookie, id+"."+votes.Digest(secret, "cookie", id), 365*86400, "/", "", isHTTPSRequest(c), true)
	}
	return votes.Digest(secret, "voter", id)
}

// All mutations require a non-simple, same-origin browser request, including Basic Auth.
func ballotJSON(c *gin.Context, body any) bool {
	c.Header("Cache-Control", "private, no-store")
	if site := c.GetHeader("Sec-Fetch-Site"); (site != "" && site != "same-origin") || c.GetHeader("X-Card-Vote") != "1" || c.ContentType() != "application/json" {
		c.AbortWithStatus(403)
		return false
	}
	c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, 8192)
	if c.ShouldBindJSON(body) != nil {
		c.AbortWithStatus(400)
		return false
	}
	return true
}

func cardScores(c *gin.Context) {
	var input struct {
		Cards []votes.Card `json:"cards"`
	}
	if !ballotJSON(c, &input) {
		return
	}
	if len(input.Cards) < 1 || len(input.Cards) > 100 {
		c.Status(400)
		return
	}
	for _, item := range input.Cards {
		if !item.Valid() {
			c.Status(400)
			return
		}
	}
	secret := ballotSecret(c)
	if secret == "" {
		c.Status(503)
		return
	}
	voter := ballotIdentity(c, secret, true)
	scores, err := votes.Scores(r.Database.WithContext(c.Request.Context()), input.Cards, voter)
	if err != nil {
		c.Status(503)
		return
	}
	c.JSON(200, scores)
}

func cardVote(c *gin.Context) {
	var input struct {
		votes.Card
		Value int16 `json:"value"`
	}
	if !ballotJSON(c, &input) {
		return
	}
	if !input.Valid() || (input.Value != 1 && input.Value != -1) {
		c.Status(400)
		return
	}
	secret := ballotSecret(c)
	if secret == "" {
		c.Status(503)
		return
	}
	voter := ballotIdentity(c, secret, false)
	if voter == "" {
		c.Status(403)
		return
	}
	db := r.Database.WithContext(c.Request.Context())
	err := votes.Cast(db, input.Card, input.Value, voter, votes.Network(secret, c.ClientIP()))
	switch {
	case errors.Is(err, votes.ErrLimited):
		c.Status(429)
		return
	case errors.Is(err, votes.ErrMissing):
		c.Status(404)
		return
	case errors.Is(err, votes.ErrDuplicate):
		c.Status(409)
		return
	case err != nil:
		c.Status(503)
		return
	}
	invalidateCardLeadersCache()
	c.Status(204)
}

func parseCardLeadersYear(raw string) (int, bool) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return 0, true
	}
	year, err := strconv.Atoi(trimmed)
	if err != nil || year < 2010 || year > 2100 {
		return 0, false
	}
	if ok, known := wrapped.IsAvailableYear(year); known && !ok {
		return 0, false
	}
	return year, true
}

func cardLeadersCacheKey(kind string, year int) string {
	return fmt.Sprintf("%s:%d", kind, year)
}

func cardLeadersPageCacheKey(kind string, year int, order string, offset, limit int) string {
	return fmt.Sprintf("%s:%d:%s:%d:%d", kind, year, order, offset, limit)
}

func parseCardLeadersPageParams(c *gin.Context) (paged bool, order string, offset int, limit int, ok bool) {
	rawOrder := strings.TrimSpace(c.Query("order"))
	rawOffset := strings.TrimSpace(c.Query("offset"))
	rawLimit := strings.TrimSpace(c.Query("limit"))
	if rawOrder == "" && rawOffset == "" && rawLimit == "" {
		return false, "", 0, 0, true
	}
	paged = true
	if rawOrder == "" {
		order = "top"
	} else if rawOrder == "top" || rawOrder == "bottom" {
		order = rawOrder
	} else {
		return true, "", 0, 0, false
	}
	if rawOffset == "" {
		offset = 0
	} else {
		n, err := strconv.Atoi(rawOffset)
		if err != nil || n < 0 || n > 100000 {
			return true, "", 0, 0, false
		}
		offset = n
	}
	if rawLimit == "" {
		limit = 10
	} else {
		n, err := strconv.Atoi(rawLimit)
		if err != nil || n < 1 || n > 50 {
			return true, "", 0, 0, false
		}
		limit = n
	}
	return true, order, offset, limit, true
}

func cardLeaders(c *gin.Context) {
	kind := c.Param("kind")
	paged, order, offset, limit, pageOK := parseCardLeadersPageParams(c)
	if !pageOK {
		c.Status(400)
		return
	}
	var kinds []string
	if paged && kind == "awards" {
		kinds = []string{"medal", "achievement"}
	} else if votes.ValidKind(kind) {
		kinds = []string{kind}
	} else {
		c.Status(404)
		return
	}
	year, ok := parseCardLeadersYear(c.Query("year"))
	if !ok {
		c.Status(400)
		return
	}
	cacheKey := cardLeadersCacheKey(kind, year)
	if paged {
		cacheKey = cardLeadersPageCacheKey(kind, year, order, offset, limit)
	}

	now := time.Now()
	cardLeadersCacheMu.RLock()
	cached, ok := cardLeadersCache[cacheKey]
	cardLeadersCacheMu.RUnlock()
	if ok && now.Before(cached.expiresAt) {
		c.Header("Cache-Control", "no-store")
		c.Data(200, "application/json; charset=utf-8", cached.data)
		return
	}

	raw, err, _ := cardLeadersFlight.Do(cacheKey, func() (any, error) {
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		db := r.Database.WithContext(ctx)
		cleanEntries := func(list []votes.Entry) {
			for i := range list {
				list[i].Subtype = wrapped.CleanText(list[i].Subtype)
				list[i].Title = wrapped.CleanText(list[i].Title)
				list[i].Body = wrapped.SanitizeMarkupText(list[i].Body)
			}
		}

		var response gin.H
		if paged {
			items, total, err := votes.LeadersPage(db, kinds, year, order == "bottom", offset, limit)
			if err != nil {
				return nil, err
			}
			cleanEntries(items)
			response = gin.H{
				"items":    items,
				"total":    total,
				"offset":   offset,
				"limit":    limit,
				"has_more": offset+len(items) < total,
			}
			if kind == "phrase" {
				if len(items) == 0 {
					response["phrases"] = map[int32]wrapped.RankedPhraseContext{}
				} else {
					ids := make([]int32, 0, len(items))
					for _, item := range items {
						ids = append(ids, item.SourceID)
					}
					details, err := wrapped.RankedPhraseContexts(db, ids)
					if err != nil {
						return nil, err
					}
					response["phrases"] = details
				}
			}
		} else {
			load := func(low bool) ([]votes.Entry, error) {
				list, err := votes.LeadersForYear(db, kind, year, low)
				cleanEntries(list)
				return list, err
			}
			top, err := load(false)
			if err != nil {
				return nil, err
			}
			bottom, err := load(true)
			if err != nil {
				return nil, err
			}
			response = gin.H{"top": top, "bottom": bottom}
			if kind == "phrase" {
				ids := make([]int32, 0, len(top)+len(bottom))
				for _, list := range [][]votes.Entry{top, bottom} {
					for _, item := range list {
						ids = append(ids, item.SourceID)
					}
				}
				details, err := wrapped.RankedPhraseContexts(db, ids)
				if err != nil {
					return nil, err
				}
				response["phrases"] = details
			}
		}
		payload, err := json.Marshal(response)
		if err != nil {
			return nil, err
		}
		expiry := time.Now()
		cardLeadersCacheMu.Lock()
		if len(cardLeadersCache) >= 256 {
			for k, v := range cardLeadersCache {
				if !expiry.Before(v.expiresAt) {
					delete(cardLeadersCache, k)
				}
			}
		}
		cardLeadersCache[cacheKey] = cachedCardLeaders{
			data:      payload,
			expiresAt: expiry.Add(cardLeadersCacheTTL),
		}
		cardLeadersCacheMu.Unlock()
		return payload, nil
	})
	if err != nil {
		c.Status(503)
		return
	}
	c.Header("Cache-Control", "no-store")
	c.Data(200, "application/json; charset=utf-8", raw.([]byte))
}

func ballotHistory(c *gin.Context) {
	c.Header("Cache-Control", "private, no-store")
	before, err := strconv.ParseInt(c.DefaultQuery("before", "0"), 10, 64)
	id, e := strconv.ParseInt(c.DefaultQuery("id", "0"), 10, 32)
	card := votes.Card{Kind: c.Query("kind"), SourceID: int32(id)}
	if err != nil || e != nil || before < 0 || ((id != 0 || card.Kind != "") && !card.Valid()) {
		c.Status(400)
		return
	}
	rows, err := votes.History(r.Database.WithContext(c.Request.Context()), before, card)
	if err != nil {
		c.Status(503)
		return
	}
	c.JSON(200, rows)
}

func moderateBallots(c *gin.Context) {
	var input struct {
		IDs    []int64 `json:"ids"`
		Revoke *bool   `json:"revoke"`
	}
	if !ballotJSON(c, &input) {
		return
	}
	if input.Revoke == nil || len(input.IDs) == 0 || len(input.IDs) > 50 {
		c.Status(400)
		return
	}
	for _, id := range input.IDs {
		if id <= 0 {
			c.Status(400)
			return
		}
	}
	n, err := votes.Moderate(r.Database.WithContext(c.Request.Context()), input.IDs, *input.Revoke)
	if err != nil {
		c.Status(503)
		return
	}
	invalidateCardLeadersCache()
	c.JSON(200, gin.H{"changed": n})
}
