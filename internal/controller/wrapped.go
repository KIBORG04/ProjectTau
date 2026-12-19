package controller

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"unicode/utf8"

	"github.com/gin-gonic/gin"
	"ssstatistics/internal/service/stats/wrapped"
)

func wrappedNoIndexMiddleware(c *gin.Context) {
	c.Header("X-Robots-Tag", "noindex, nofollow")
	c.Header("Cache-Control", "private, no-store")
	c.Next()
}

func validateWrappedYear(year int) (int, bool) {
	if year == 0 {
		return wrapped.DefaultYear(), true
	}
	if year < 2010 || year > 2100 {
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
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
		return
	}
	c.JSON(http.StatusOK, years)
}

func WrappedServerAPIPOST(c *gin.Context) {
	var req wrappedYearRequest
	if err := c.ShouldBindJSON(&req); err != nil && !errors.Is(err, io.EOF) {
		c.JSON(http.StatusBadRequest, gin.H{"error": "некорректный запрос"})
		return
	}
	year, ok := validateWrappedYear(req.Year)
	if !ok {
		c.JSON(http.StatusBadRequest, gin.H{"error": "некорректный год"})
		return
	}
	sendReport(c, func(progress wrapped.Progress, preview wrapped.Preview) (any, error) {
		return wrapped.ServerWithPreview(year, progress, preview)
	})
}

func WrappedPlayerCharactersAPIPOST(c *gin.Context) {
	var req wrappedPlayerCharsRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "некорректный запрос"})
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
	if cached, _ := wrapped.PreparedDossier(year, rawCkey, nil); cached != nil {
		c.JSON(http.StatusOK, cached)
		return
	}
	res, err := wrapped.DiscoverPlayerCharacters(year, rawCkey)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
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
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "некорректный запрос"})
		return
	}
	year, ok := validateWrappedYear(req.Year)
	if !ok {
		c.JSON(http.StatusBadRequest, gin.H{"error": "некорректный год"})
		return
	}
	q := strings.TrimSpace(req.Query)
	if utf8.RuneCountInString(q) < 2 {
		c.JSON(http.StatusOK, []wrapped.CharacterSearchItem{})
		return
	}
	items, err := wrapped.SearchCharactersInYear(year, q)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
		return
	}
	c.JSON(http.StatusOK, items)
}

func WrappedOmniboxAPIPOST(c *gin.Context) {
	var req wrappedSearchRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "некорректный запрос"})
		return
	}
	year, ok := validateWrappedYear(req.Year)
	if !ok {
		c.JSON(http.StatusBadRequest, gin.H{"error": "некорректный год"})
		return
	}
	q := strings.TrimSpace(req.Query)
	if utf8.RuneCountInString(q) < 2 {
		c.JSON(http.StatusOK, wrapped.OmniboxResponse{
			Ckeys:      []wrapped.OmniboxCkeyItem{},
			Characters: []wrapped.CharacterSearchItem{},
		})
		return
	}
	res, err := wrapped.SearchOmnibox(year, q)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
		return
	}
	c.JSON(http.StatusOK, res)
}

func WrappedPlayerAPIPOST(c *gin.Context) {
	var req wrappedPlayerRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "некорректный запрос"})
		return
	}
	year, ok := validateWrappedYear(req.Year)
	if !ok {
		c.JSON(http.StatusBadRequest, gin.H{"error": "некорректный год"})
		return
	}
	rawCkey := strings.TrimSpace(req.Ckey)

	var explicitChars []string
	for _, item := range req.Chars {
		item = strings.TrimSpace(item)
		if item != "" {
			explicitChars = append(explicitChars, item)
		}
	}

	if rawCkey == "" && len(explicitChars) == 0 {
		c.JSON(http.StatusBadRequest, gin.H{"error": "укажите ckey или имя персонажа"})
		return
	}

	sendReport(c, func(progress wrapped.Progress, preview wrapped.Preview) (any, error) {
		if _, cached := wrapped.PreparedDossier(year, rawCkey, explicitChars); cached != nil {
			return cached, nil
		}
		return wrapped.PlayerWithPreview(year, rawCkey, explicitChars, progress, preview)
	})
}

// Streaming is opt-in. Validation happens before the first flush, so malformed
// requests still get a regular HTTP 400. A final frame carries data or an error.
func sendReport(c *gin.Context, build func(wrapped.Progress, wrapped.Preview) (any, error)) {
	if c.GetHeader("Accept") != "application/x-ndjson" {
		data, err := build(nil, nil)
		if err != nil {
			c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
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
		_ = encoder.Encode(gin.H{"error": err.Error()})
		return
	}
	_ = encoder.Encode(gin.H{"data": data})
}
