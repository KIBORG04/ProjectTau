package controller

import (
	"context"
	"crypto/hmac"
	"crypto/rand"
	"encoding/json"
	"errors"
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
	cardLeadersLimiter = newIPRateLimiter(60, time.Minute)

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

func cardLeaders(c *gin.Context) {
	kind := c.Param("kind")
	if !votes.ValidKind(kind) {
		c.Status(404)
		return
	}

	now := time.Now()
	cardLeadersCacheMu.RLock()
	cached, ok := cardLeadersCache[kind]
	cardLeadersCacheMu.RUnlock()
	if ok && now.Before(cached.expiresAt) {
		c.Header("Cache-Control", "no-store")
		c.Data(200, "application/json; charset=utf-8", cached.data)
		return
	}

	raw, err, _ := cardLeadersFlight.Do(kind, func() (any, error) {
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		db := r.Database.WithContext(ctx)
		load := func(low bool) ([]votes.Entry, error) {
			list, err := votes.Leaders(db, kind, low)
			for i := range list {
				list[i].Title = wrapped.CleanText(list[i].Title)
				list[i].Body = wrapped.SanitizeMarkupText(list[i].Body)
			}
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
		response := gin.H{"top": top, "bottom": bottom}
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
		payload, err := json.Marshal(response)
		if err != nil {
			return nil, err
		}
		cardLeadersCacheMu.Lock()
		cardLeadersCache[kind] = cachedCardLeaders{
			data:      payload,
			expiresAt: time.Now().Add(cardLeadersCacheTTL),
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
