package controller

import (
	"net/http"
	"strconv"
	"strings"

	"github.com/gin-gonic/gin"
	"ssstatistics/internal/service/stats/wrapped"
)

func parseWrappedYear(c *gin.Context) (int, bool) {
	raw := c.Param("year")
	if raw == "" {
		raw = c.Query("year")
	}
	if raw == "" {
		return 2026, true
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
		year = 2026
	}
	ckey := c.Param("ckey")
	if ckey == "" {
		ckey = c.Query("ckey")
	}
	chars := c.Query("chars")
	return http.StatusOK, "wrapped.html", gin.H{
		"initialYear":  year,
		"initialCkey":  strings.TrimSpace(ckey),
		"initialChars": strings.TrimSpace(chars),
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
	if len([]rune(q)) < 2 {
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
