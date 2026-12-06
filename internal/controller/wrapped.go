package controller

import (
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/gin-gonic/gin"
	"ssstatistics/internal/service/stats/wrapped"
)

func parseWrappedYear(c *gin.Context) (int, bool) {
	raw := c.Param("year")
	if raw == "" {
		raw = c.Query("year")
	}
	if raw == "" {
		return wrapped.DefaultYear(), true
	}
	yr, err := strconv.Atoi(raw)
	if err != nil || yr < 2010 || yr > 2100 {
		return 0, false
	}
	return yr, true
}

func WrappedGET(c *gin.Context) (int, string, gin.H) {
	year, ok := parseWrappedYear(c)
	if !ok {
		year = wrapped.DefaultYear()
	}
	ckey := strings.TrimSpace(c.Param("ckey"))
	if ckey == "" {
		ckey = strings.TrimSpace(c.Query("ckey"))
	}
	chars := strings.TrimSpace(c.Query("chars"))

	ogTitle := fmt.Sprintf("Досье Центкома: Итоги %d года — Tau Ceti Station", year)
	ogDescription := fmt.Sprintf("Сводка смен, катастроф, смертей, голосований и спецопераций Синдиката за %d год на Tau Ceti Station.", year)
	if ckey != "" {
		ogTitle = fmt.Sprintf("Личное досье %s — Итоги %d | Tau Ceti", ckey, year)
		ogDescription = fmt.Sprintf("Персональный отчёт Центкома для %s за %d год: архетип, смены, боевые товарищи, Немезис и статистика антагониста.", ckey, year)
	} else if chars != "" {
		firstChar := strings.Split(chars, "|")[0]
		ogTitle = fmt.Sprintf("Личное досье %s — Итоги %d | Tau Ceti", firstChar, year)
		ogDescription = fmt.Sprintf("Персональная статистика персонажа %s за %d год на Tau Ceti Station.", firstChar, year)
	}

	return http.StatusOK, "wrapped.html", gin.H{
		"initialYear":   year,
		"initialCkey":   ckey,
		"initialChars":  chars,
		"ogTitle":       ogTitle,
		"ogDescription": ogDescription,
		"ogUrlPath":     c.Request.URL.RequestURI(),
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

func WrappedServerAPIGET(c *gin.Context) {
	year, ok := parseWrappedYear(c)
	if !ok {
		c.JSON(http.StatusBadRequest, gin.H{"error": "некорректный год"})
		return
	}
	data, err := wrapped.GetServerWrapped(year)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
		return
	}
	c.JSON(http.StatusOK, data)
}

func WrappedPlayerCharactersAPIGET(c *gin.Context) {
	year, ok := parseWrappedYear(c)
	if !ok {
		c.JSON(http.StatusBadRequest, gin.H{"error": "некорректный год"})
		return
	}
	rawCkey := strings.TrimSpace(c.Query("ckey"))
	if rawCkey == "" {
		c.JSON(http.StatusBadRequest, gin.H{"error": "укажите ckey"})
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

func WrappedSearchCharacterAPIGET(c *gin.Context) {
	year, ok := parseWrappedYear(c)
	if !ok {
		c.JSON(http.StatusBadRequest, gin.H{"error": "некорректный год"})
		return
	}
	q := strings.TrimSpace(c.Query("q"))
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

func WrappedOmniboxAPIGET(c *gin.Context) {
	year, ok := parseWrappedYear(c)
	if !ok {
		c.JSON(http.StatusBadRequest, gin.H{"error": "некорректный год"})
		return
	}
	q := strings.TrimSpace(c.Query("q"))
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

func WrappedPlayerAPIGET(c *gin.Context) {
	year, ok := parseWrappedYear(c)
	if !ok {
		c.JSON(http.StatusBadRequest, gin.H{"error": "некорректный год"})
		return
	}
	rawCkey := strings.TrimSpace(c.Query("ckey"))

	var explicitChars []string
	if charsParam := strings.TrimSpace(c.Query("chars")); charsParam != "" {
		for _, part := range strings.Split(charsParam, "|") {
			part = strings.TrimSpace(part)
			if part != "" {
				explicitChars = append(explicitChars, part)
			}
		}
	}
	for _, item := range c.QueryArray("char") {
		item = strings.TrimSpace(item)
		if item != "" {
			explicitChars = append(explicitChars, item)
		}
	}

	if rawCkey == "" && len(explicitChars) == 0 {
		c.JSON(http.StatusBadRequest, gin.H{"error": "укажите ckey или имя персонажа"})
		return
	}

	res, err := wrapped.GetPlayerWrapped(year, rawCkey, explicitChars)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
		return
	}
	c.JSON(http.StatusOK, res)
}
