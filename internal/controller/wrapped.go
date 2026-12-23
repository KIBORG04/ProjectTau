package controller

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/gin-gonic/gin"
	"ssstatistics/internal/service/stats/wrapped"
)

const (
	maxWrappedBodyBytes     = 32 << 10
	maxWrappedChars         = 25
	maxWrappedCkeyChars     = 250
	maxWrappedCkeyRunes     = 64
	maxWrappedQueryRunes    = 128
	maxWrappedCharNameRunes = 128
	wrappedSearchTimeout    = 10 * time.Second
	wrappedSemWaitTimeout   = 2 * time.Second
)

var (
	wrappedPlayerSem     = make(chan struct{}, 4)
	wrappedSearchLimiter = newIPRateLimiter(60, time.Minute)
	wrappedReportLimiter = newIPRateLimiter(30, time.Minute)
)

func wrappedNoIndexMiddleware(c *gin.Context) {
	c.Header("X-Robots-Tag", "noindex, nofollow")
	c.Header("Cache-Control", "private, no-store")
	c.Next()
}

func safeWrappedErrorMessage(scope string, err error) string {
	log.Printf("[wrapped] %s failed: %v", scope, err)
	if errors.Is(err, context.DeadlineExceeded) {
		return "превышено время ожидания"
	}
	return "внутренняя ошибка сервера"
}

func bindWrappedJSON(c *gin.Context, dst any, allowEOF bool) bool {
	c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, maxWrappedBodyBytes)
	err := c.ShouldBindJSON(dst)
	if err == nil || (allowEOF && errors.Is(err, io.EOF)) {
		return true
	}
	var maxErr *http.MaxBytesError
	if errors.As(err, &maxErr) {
		c.JSON(http.StatusRequestEntityTooLarge, gin.H{"error": "слишком большой запрос"})
		return false
	}
	c.JSON(http.StatusBadRequest, gin.H{"error": "некорректный запрос"})
	return false
}

func validateWrappedYear(year int) (int, bool) {
	if year == 0 {
		return wrapped.DefaultYear(), true
	}
	if year < 2010 || year > 2100 {
		return 0, false
	}
	if ok, known := wrapped.IsAvailableYear(year); known && !ok {
		return 0, false
	}
	return year, true
}

type wrappedYearRequest struct {
	Year int `json:"year"`
}

type wrappedPlayerCharsRequest struct {
	Year int    `json:"year"`
	Ckey string `json:"ckey"`
}

type wrappedSearchRequest struct {
	Year  int    `json:"year"`
	Query string `json:"q"`
}

type wrappedPlayerRequest struct {
	Year  int      `json:"year"`
	Ckey  string   `json:"ckey"`
	Chars []string `json:"chars"`
}

type wrappedPlayerAnnouncesRequest struct {
	Year   int      `json:"year"`
	Ckey   string   `json:"ckey"`
	Chars  []string `json:"chars"`
	Kind   string   `json:"kind"`
	Offset int      `json:"offset"`
	Limit  int      `json:"limit"`
}

type wrappedServerPhrasesRequest struct {
	Year   int    `json:"year"`
	Seed   string `json:"seed"`
	Offset int    `json:"offset"`
	Limit  int    `json:"limit"`
}

type wrappedServerAnnouncesRequest struct {
	Year   int    `json:"year"`
	Kind   string `json:"kind"`
	Seed   string `json:"seed"`
	Offset int    `json:"offset"`
	Limit  int    `json:"limit"`
}

func validateWrappedPlayerIdentity(rawCkey string, rawChars []string) (string, []string, string) {
	ckey := strings.TrimSpace(rawCkey)
	if utf8.RuneCountInString(ckey) > maxWrappedCkeyRunes {
		return "", nil, "слишком длинный ckey"
	}

	maxChars := maxWrappedChars
	if ckey != "" {
		maxChars = maxWrappedCkeyChars
	}

	seenChars := make(map[string]struct{}, len(rawChars))
	var explicitChars []string
	for _, item := range rawChars {
		item = strings.TrimSpace(item)
		if item == "" {
			continue
		}
		if utf8.RuneCountInString(item) > maxWrappedCharNameRunes {
			return "", nil, "слишком длинное имя персонажа"
		}
		key := strings.ToLower(item)
		if _, dup := seenChars[key]; dup {
			continue
		}
		seenChars[key] = struct{}{}
		explicitChars = append(explicitChars, item)
		if len(explicitChars) > maxChars {
			return "", nil, "слишком много персонажей в запросе"
		}
	}

	if ckey == "" && len(explicitChars) == 0 {
		return "", nil, "укажите ckey или имя персонажа"
	}
	return ckey, explicitChars, ""
}

func WrappedGET(c *gin.Context) (int, string, gin.H) {
	c.Header("X-Robots-Tag", "noindex, nofollow")
	c.Header("Cache-Control", "private, no-store")

	year := wrapped.DefaultYear()
	ogTitle := fmt.Sprintf("Досье Центкома: Итоги %d года — Tau Ceti Station", year)
	ogDescription := fmt.Sprintf("Сводка смен, катастроф, смертей, голосований и спецопераций Синдиката за %d год на Tau Ceti Station.", year)

	return http.StatusOK, "wrapped.html", gin.H{
		"initialYear":   year,
		"noindex":       true,
		"ogTitle":       ogTitle,
		"ogDescription": ogDescription,
		"ogUrlPath":     "/wrapped",
	}
}

func WrappedYearsAPIGET(c *gin.Context) {
	years, err := wrapped.GetAvailableYears()
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": safeWrappedErrorMessage("years", err)})
		return
	}
	c.JSON(http.StatusOK, years)
}

func WrappedServerAPIPOST(c *gin.Context) {
	var req wrappedYearRequest
	if !bindWrappedJSON(c, &req, true) {
		return
	}
	year, ok := validateWrappedYear(req.Year)
	if !ok {
		c.JSON(http.StatusBadRequest, gin.H{"error": "некорректный год"})
		return
	}
	sendReport(c, "server", func(progress wrapped.Progress, preview wrapped.Preview) (any, error) {
		return wrapped.ServerWithPreview(year, progress, preview)
	})
}

func WrappedPlayerCharactersAPIPOST(c *gin.Context) {
	var req wrappedPlayerCharsRequest
	if !bindWrappedJSON(c, &req, false) {
		return
	}
	year, ok := validateWrappedYear(req.Year)
	if !ok {
		c.JSON(http.StatusBadRequest, gin.H{"error": "некорректный год"})
		return
	}
	rawCkey := strings.TrimSpace(req.Ckey)
	if rawCkey == "" {
		c.JSON(http.StatusBadRequest, gin.H{"error": "укажите ckey"})
		return
	}
	if utf8.RuneCountInString(rawCkey) > maxWrappedCkeyRunes {
		c.JSON(http.StatusBadRequest, gin.H{"error": "слишком длинный ckey"})
		return
	}
	if cached, _ := wrapped.PreparedDossier(year, rawCkey, nil); cached != nil {
		c.JSON(http.StatusOK, cached)
		return
	}
	res, err := wrapped.DiscoverPlayerCharacters(year, rawCkey)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": safeWrappedErrorMessage("player/characters", err)})
		return
	}
	if res.ResolvedCkey == "" {
		c.JSON(http.StatusNotFound, gin.H{"error": "игрок с таким ckey не найден в базе"})
		return
	}
	c.JSON(http.StatusOK, res)
}

func WrappedSearchCharacterAPIPOST(c *gin.Context) {
	var req wrappedSearchRequest
	if !bindWrappedJSON(c, &req, false) {
		return
	}
	year, ok := validateWrappedYear(req.Year)
	if !ok {
		c.JSON(http.StatusBadRequest, gin.H{"error": "некорректный год"})
		return
	}
	q := strings.TrimSpace(req.Query)
	qLen := utf8.RuneCountInString(q)
	if qLen > maxWrappedQueryRunes {
		c.JSON(http.StatusBadRequest, gin.H{"error": "слишком длинный запрос"})
		return
	}
	if qLen < 2 {
		c.JSON(http.StatusOK, []wrapped.CharacterSearchItem{})
		return
	}
	ctx, cancel := context.WithTimeout(c.Request.Context(), wrappedSearchTimeout)
	defer cancel()
	items, err := wrapped.SearchCharactersInYearContext(ctx, year, q)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": safeWrappedErrorMessage("search_character", err)})
		return
	}
	c.JSON(http.StatusOK, items)
}

func WrappedOmniboxAPIPOST(c *gin.Context) {
	var req wrappedSearchRequest
	if !bindWrappedJSON(c, &req, false) {
		return
	}
	year, ok := validateWrappedYear(req.Year)
	if !ok {
		c.JSON(http.StatusBadRequest, gin.H{"error": "некорректный год"})
		return
	}
	q := strings.TrimSpace(req.Query)
	qLen := utf8.RuneCountInString(q)
	if qLen > maxWrappedQueryRunes {
		c.JSON(http.StatusBadRequest, gin.H{"error": "слишком длинный запрос"})
		return
	}
	if qLen < 2 {
		c.JSON(http.StatusOK, wrapped.OmniboxResponse{
			Ckeys:      []wrapped.OmniboxCkeyItem{},
			Characters: []wrapped.CharacterSearchItem{},
		})
		return
	}
	ctx, cancel := context.WithTimeout(c.Request.Context(), wrappedSearchTimeout)
	defer cancel()
	res, err := wrapped.SearchOmniboxContext(ctx, year, q)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": safeWrappedErrorMessage("omnibox", err)})
		return
	}
	c.JSON(http.StatusOK, res)
}

func WrappedPlayerAPIPOST(c *gin.Context) {
	var req wrappedPlayerRequest
	if !bindWrappedJSON(c, &req, false) {
		return
	}
	year, ok := validateWrappedYear(req.Year)
	if !ok {
		c.JSON(http.StatusBadRequest, gin.H{"error": "некорректный год"})
		return
	}
	rawCkey, explicitChars, errMsg := validateWrappedPlayerIdentity(req.Ckey, req.Chars)
	if errMsg != "" {
		c.JSON(http.StatusBadRequest, gin.H{"error": errMsg})
		return
	}

	if _, cached := wrapped.PreparedDossier(year, rawCkey, explicitChars); cached != nil {
		sendReport(c, "player", func(wrapped.Progress, wrapped.Preview) (any, error) {
			return cached, nil
		})
		return
	}

	timer := time.NewTimer(wrappedSemWaitTimeout)
	select {
	case wrappedPlayerSem <- struct{}{}:
		timer.Stop()
		defer func() { <-wrappedPlayerSem }()
	case <-timer.C:
		c.JSON(http.StatusServiceUnavailable, gin.H{"error": "сервер занят, повторите запрос чуть позже"})
		return
	case <-c.Request.Context().Done():
		timer.Stop()
		return
	}

	sendReport(c, "player", func(progress wrapped.Progress, preview wrapped.Preview) (any, error) {
		if _, cached := wrapped.PreparedDossier(year, rawCkey, explicitChars); cached != nil {
			return cached, nil
		}
		return wrapped.PlayerWithPreview(year, rawCkey, explicitChars, progress, preview)
	})
}

func WrappedPlayerAnnouncesAPIPOST(c *gin.Context) {
	var req wrappedPlayerAnnouncesRequest
	if !bindWrappedJSON(c, &req, false) {
		return
	}
	year, ok := validateWrappedYear(req.Year)
	if !ok {
		c.JSON(http.StatusBadRequest, gin.H{"error": "некорректный год"})
		return
	}
	rawCkey, explicitChars, errMsg := validateWrappedPlayerIdentity(req.Ckey, req.Chars)
	if errMsg != "" {
		c.JSON(http.StatusBadRequest, gin.H{"error": errMsg})
		return
	}
	kind, ok := wrapped.NormalizeAnnounceKind(req.Kind)
	if !ok {
		c.JSON(http.StatusBadRequest, gin.H{"error": "некорректный тип сообщений"})
		return
	}
	if req.Offset < 0 || req.Limit < 0 {
		c.JSON(http.StatusBadRequest, gin.H{"error": "некорректная пагинация"})
		return
	}
	ctx, cancel := context.WithTimeout(c.Request.Context(), wrappedSearchTimeout)
	defer cancel()
	res, err := wrapped.PlayerAnnouncesContext(ctx, year, rawCkey, explicitChars, kind, req.Offset, req.Limit)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": safeWrappedErrorMessage("player/announces", err)})
		return
	}
	c.JSON(http.StatusOK, res)
}

func WrappedServerPhrasesAPIPOST(c *gin.Context) {
	var req wrappedServerPhrasesRequest
	if !bindWrappedJSON(c, &req, false) {
		return
	}
	year, ok := validateWrappedYear(req.Year)
	if !ok {
		c.JSON(http.StatusBadRequest, gin.H{"error": "некорректный год"})
		return
	}
	if utf8.RuneCountInString(strings.TrimSpace(req.Seed)) > maxWrappedCkeyRunes {
		c.JSON(http.StatusBadRequest, gin.H{"error": "слишком длинный seed"})
		return
	}
	if req.Offset < 0 || req.Offset > 500000 || req.Limit < 0 || req.Limit > 40 {
		c.JSON(http.StatusBadRequest, gin.H{"error": "некорректная пагинация"})
		return
	}
	ctx, cancel := context.WithTimeout(c.Request.Context(), wrappedSearchTimeout)
	defer cancel()
	res, err := wrapped.ServerPhrasesFeedContext(ctx, year, req.Seed, req.Offset, req.Limit)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": safeWrappedErrorMessage("server/phrases", err)})
		return
	}
	c.JSON(http.StatusOK, res)
}

func WrappedServerAnnouncesAPIPOST(c *gin.Context) {
	var req wrappedServerAnnouncesRequest
	if !bindWrappedJSON(c, &req, false) {
		return
	}
	year, ok := validateWrappedYear(req.Year)
	if !ok {
		c.JSON(http.StatusBadRequest, gin.H{"error": "некорректный год"})
		return
	}
	kind, ok := wrapped.NormalizeServerAnnounceKind(req.Kind)
	if !ok {
		c.JSON(http.StatusBadRequest, gin.H{"error": "некорректный тип сообщений"})
		return
	}
	if utf8.RuneCountInString(strings.TrimSpace(req.Seed)) > maxWrappedCkeyRunes {
		c.JSON(http.StatusBadRequest, gin.H{"error": "слишком длинный seed"})
		return
	}
	if req.Offset < 0 || req.Offset > 500000 || req.Limit < 0 || req.Limit > 40 {
		c.JSON(http.StatusBadRequest, gin.H{"error": "некорректная пагинация"})
		return
	}
	ctx, cancel := context.WithTimeout(c.Request.Context(), wrappedSearchTimeout)
	defer cancel()
	res, err := wrapped.ServerAnnouncesFeedContext(ctx, year, kind, req.Seed, req.Offset, req.Limit)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": safeWrappedErrorMessage("server/announces", err)})
		return
	}
	c.JSON(http.StatusOK, res)
}

// Streaming is opt-in. Validation happens before the first flush, so malformed
// requests still get a regular HTTP 400. A final frame carries data or an error.
func sendReport(c *gin.Context, scope string, build func(wrapped.Progress, wrapped.Preview) (any, error)) {
	if c.GetHeader("Accept") != "application/x-ndjson" {
		data, err := build(nil, nil)
		if err != nil {
			c.JSON(http.StatusInternalServerError, gin.H{"error": safeWrappedErrorMessage(scope, err)})
			return
		}
		c.JSON(http.StatusOK, data)
		return
	}
	c.Header("Content-Type", "application/x-ndjson")
	c.Header("X-Accel-Buffering", "no")
	encoder := json.NewEncoder(c.Writer)
	var preview wrapped.Preview
	if c.GetHeader("X-Wrapped-Preview") == "1" {
		preview = func(section string, data any) {
			if c.Request.Context().Err() == nil && encoder.Encode(gin.H{"section": section, "partial": data}) == nil {
				c.Writer.Flush()
			}
		}
	}
	data, err := build(func(done, total int, stage string) {
		if c.Request.Context().Err() != nil {
			return
		}
		if encoder.Encode(gin.H{"done": done, "total": total, "stage": stage}) == nil {
			c.Writer.Flush()
		}
	}, preview)
	if err != nil {
		_ = encoder.Encode(gin.H{"error": safeWrappedErrorMessage(scope, err)})
		return
	}
	_ = encoder.Encode(gin.H{"data": data})
}
