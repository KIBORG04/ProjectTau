package controller

import (
	"crypto/hmac"
	"crypto/rand"
	"net/http"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
	c "ssstatistics/internal/config"
	"ssstatistics/internal/service/stats/api"
	"ssstatistics/internal/service/stats/general"
	"ssstatistics/internal/service/stats/wrapped"
)

const defaultCSP = "default-src 'self'; script-src 'self' 'unsafe-inline' https://mc.yandex.ru https://mc.yandex.com; style-src 'self' 'unsafe-inline'; img-src 'self' data: blob: https://mc.yandex.ru https://mc.yandex.com; connect-src 'self' https://mc.yandex.ru https://mc.yandex.com; font-src 'self' data:; frame-src 'self'; object-src 'none'; base-uri 'self'; frame-ancestors 'none'"

const adminCSP = "default-src 'self'; script-src 'self' 'unsafe-inline'; style-src 'self' 'unsafe-inline'; img-src 'self' data: blob:; connect-src 'self'; font-src 'self' data:; frame-src 'self'; object-src 'none'; base-uri 'self'; frame-ancestors 'none'"

const adminCSRFCookie = "tau_admin_csrf"

func isHTTPSRequest(ctx *gin.Context) bool {
	if ctx.Request.TLS != nil {
		return true
	}
	return strings.TrimSpace(c.Config.Proxy) != "" && strings.EqualFold(ctx.GetHeader("X-Forwarded-Proto"), "https")
}

func ensureAdminCSRF(ctx *gin.Context) string {
	if token, err := ctx.Cookie(adminCSRFCookie); err == nil && len(token) >= 16 {
		return token
	}
	token := rand.Text()
	ctx.SetSameSite(http.SameSiteStrictMode)
	ctx.SetCookie(adminCSRFCookie, token, 0, "/admin", "", isHTTPSRequest(ctx), true)
	return token
}

func adminCSRFMiddleware(ctx *gin.Context) {
	ctx.Header("Content-Security-Policy", adminCSP)
	ctx.Header("Cache-Control", "private, no-store")
	token := ensureAdminCSRF(ctx)
	ctx.Set("adminCSRFToken", token)

	if ctx.Request.Method == http.MethodPost && (ctx.Request.URL.Path == "/admin/secrets" || ctx.Request.URL.Path == "/admin/add_chronicle") {
		if site := ctx.GetHeader("Sec-Fetch-Site"); site != "" && site != "same-origin" {
			ctx.AbortWithStatus(http.StatusForbidden)
			return
		}
		cookieToken, err := ctx.Cookie(adminCSRFCookie)
		formToken := ctx.PostForm("csrf_token")
		if err != nil || cookieToken == "" || formToken == "" || !hmac.Equal([]byte(formToken), []byte(cookieToken)) {
			ctx.AbortWithStatus(http.StatusForbidden)
			return
		}
	}
	ctx.Next()
}

func securityHeadersMiddleware(ctx *gin.Context) {
	ctx.Header("X-Content-Type-Options", "nosniff")
	ctx.Header("X-Frame-Options", "DENY")
	ctx.Header("Referrer-Policy", "same-origin")
	ctx.Header("Content-Security-Policy", defaultCSP)
	ctx.Next()
}

func staticFileGuardMiddleware(ctx *gin.Context) {
	p := strings.ToLower(ctx.Request.URL.Path)
	if p == "/web/static/data/state.json" ||
		(strings.HasPrefix(p, "/web/static/") && (strings.HasSuffix(p, ".yaml") || strings.HasSuffix(p, ".yml"))) {
		ctx.AbortWithStatus(http.StatusNotFound)
		return
	}
	ctx.Next()
}

func parseTrustedProxies(raw string) []string {
	var out []string
	for _, part := range strings.Split(raw, ",") {
		p := strings.TrimSpace(part)
		if p != "" {
			out = append(out, p)
		}
	}
	return out
}

var router *gin.Engine

func runUpdateDB(c *gin.Context) {
	logs := StartUpdaters()

	user := c.MustGet(gin.AuthUserKey).(string)
	c.HTML(200, "secrets.html", gin.H{
		"user":             user,
		"logs":             logs,
		"csrfToken":        c.GetString("adminCSRFToken"),
		"disableAnalytics": true,
	})
}

func initializeRoutes() {
	router.Use(securityHeadersMiddleware, staticFileGuardMiddleware)

	GET := func(f func(*gin.Context) (int, string, gin.H)) func(*gin.Context) {
		return func(c *gin.Context) {
			general.BasicGET(c, f)
		}
	}

	POST := func(f func(*gin.Context) (int, string, gin.H)) func(*gin.Context) {
		return func(c *gin.Context) {
			general.BasicPOST(c, f)
		}
	}

	base := router.Group("")
	{
		base.GET("/", GET(general.RootGET))
		base.POST("/", POST(general.RootGET))

		base.GET("/gamemodes", GET(general.GamemodesGET))
		base.POST("/gamemodes", POST(general.GamemodesGET))

		base.GET("/uplink", GET(general.UplinkGET))
		base.POST("/uplink", POST(general.UplinkGET))

		base.GET("/objectives", GET(general.ObjectivesGET))
		base.POST("/objectives", POST(general.ObjectivesGET))

		base.GET("/rounds", GET(general.RoundsGET))
		base.POST("/rounds", POST(general.RoundsGET))

		base.GET("/round/:id", GET(general.RoundGET))
		base.GET("/round", GET(general.RoundsGET))

		base.GET("/tops", GET(general.TopsGET))
		base.GET("/card-ratings", func(ctx *gin.Context) { ctx.HTML(200, "card-ratings.html", gin.H{"baseUrl": c.Config.BaseUrl}) })
		base.POST("/tops", POST(general.TopsGET))

		base.GET("/mmr", GET(general.MmrGET))
		base.POST("/mmr", POST(general.MmrGET))

		base.GET("/maps", GET(general.MapsGET))
		base.POST("/maps", POST(general.MapsGET))

		base.GET("/cult", GET(general.Cult))

		base.GET("/feedback", GET(general.FeedbackGET))

		base.GET("/heatmaps", GET(general.HeatmapsGET))

		base.GET("/changeling", GET(general.ChangelingGET))
		base.POST("/changeling", POST(general.ChangelingGET))

		base.GET("/finder", GET(FinderGET))

		base.GET("/player", GET(NotAPlayerGET))

		base.GET("/player/:name", GET(PlayerStatisticGET))

		base.GET("/wrapped", GET(WrappedGET))

		base.GET("/map-tiles/*filepath", serveMapTile)
	}

	apiRoute := base.Group("/api")
	{
		// support query with 'ckey' parameter
		apiRoute.GET("/mmr", api.MmrGET)

		apiRoute.GET("/maps", api.MapsGET)
		apiRoute.POST("/maps", api.MapsGET)

		apiRoute.POST("/send_feedback", api.SendFeedback)

		apiRoute.GET("/heatmaps", api.HeatmapsGET)

		apiRoute.GET("/changeling", api.ChangelingGET)
		apiRoute.POST("/changeling", api.ChangelingGET)

		apiRoute.GET("/uplink", api.UplinkGET)
		apiRoute.POST("/uplink", api.UplinkGET)

		apiRoute.POST("/cards/scores", cardScoresLimiter.Middleware("слишком много запросов, повторите позже"), cardScores)
		apiRoute.POST("/cards/vote", cardVote)
		apiRoute.GET("/cards/ratings/:kind", cardLeadersLimiter.Middleware("слишком много запросов, повторите позже"), cardLeaders)
		apiRoute.GET("/random_announce", api.RandomAnnounceGET)

		apiRoute.GET("/random_achievement", api.RandomAchievementGET)

		apiRoute.GET("/random_last_phrase", api.RandomLastPhraseGET)

		apiRoute.GET("/random_flavor", api.RandomFlavorGET)

		apiRoute.GET("/mode_winrates_by_month", api.ModeWinratesByMonthGET)

		apiRoute.GET("/online_stat", api.OnlineStatAvgPerDayGET)

		apiRoute.GET("/online_stat_max", api.OnlineStatMaxPerDayGET)

		apiRoute.GET("/online_stat_weeks", api.OnlineStatWeeksGET)

		apiRoute.GET("/online_stat_weeks_max", api.OnlineStatWeeksMaxGET)

		apiRoute.GET("/online_stat_daytime", api.OnlineStatByDaytimeGET)

		apiRoute.GET("/chronicles_daytime", api.ChronicleByDatetimeGET)

		apiRoute.GET("/completion_html_by", api.CompletionHTMLByIdGET)
	}

	playerRoute := apiRoute.Group("/player")
	{
		playerRoute.GET("/uplink_buys", CkeyUplinkBuysGET)

		playerRoute.GET("/changeling_buys", CkeyChangelingBuysGET)

		playerRoute.GET("/wizard_buys", CkeyWizardBuysGET)

		playerRoute.GET("/try_find", TryFindCkeyGET)

		playerRoute.GET("/try_find_character", TryFindCharacterGET)

		playerRoute.GET("/characters", CkeyCharactersGET)

		playerRoute.GET("/ckeys_by_char", CharacterCkeysGET)

		playerRoute.GET("/roles", CkeyRolesGET)

		playerRoute.GET("/achievements", AchievementsCkeysGET)

		playerRoute.GET("/roles_rounds", AllRolesRoundsGET)

		playerRoute.GET("/mmr", CkeyMMRGET)

		playerRoute.GET("/crawler", CrawlerGET)
	}

	ss14 := apiRoute.Group("/ss14")
	{
		ss14.GET("/sponsors/:userid", SponsorsGET)
	}

	wrappedRoute := apiRoute.Group("/wrapped", wrappedNoIndexMiddleware)
	{
		searchLimit := wrappedSearchLimiter.Middleware("слишком много запросов поиска, повторите позже")
		reportLimit := wrappedReportLimiter.Middleware("слишком много запросов отчёта, повторите позже")

		wrappedRoute.GET("/years", WrappedYearsAPIGET)
		wrappedRoute.POST("/server", reportLimit, WrappedServerAPIPOST)
		wrappedRoute.POST("/server/phrases", searchLimit, WrappedServerPhrasesAPIPOST)
		wrappedRoute.POST("/server/announces", searchLimit, WrappedServerAnnouncesAPIPOST)
		wrappedRoute.POST("/player/characters", reportLimit, WrappedPlayerCharactersAPIPOST)
		wrappedRoute.POST("/player/announces", reportLimit, WrappedPlayerAnnouncesAPIPOST)
		wrappedRoute.POST("/search_character", searchLimit, WrappedSearchCharacterAPIPOST)
		wrappedRoute.POST("/omnibox", searchLimit, WrappedOmniboxAPIPOST)
		wrappedRoute.POST("/player", reportLimit, WrappedPlayerAPIPOST)
	}

	// Group using gin.BasicAuth() middleware
	// gin.Accounts is a shortcut for map[string]string
	authorized := base.Group("/admin", gin.BasicAuth(gin.Accounts{
		c.Config.AdminConfig.Login: c.Config.AdminConfig.Password,
	}), adminCSRFMiddleware)
	{
		// hit "localhost:8080/admin/secrets
		authorized.GET("/secrets", func(c *gin.Context) {
			user := c.MustGet(gin.AuthUserKey).(string)
			c.HTML(200, "secrets.html", gin.H{
				"user":             user,
				"csrfToken":        c.GetString("adminCSRFToken"),
				"disableAnalytics": true,
			})
		})

		authorized.GET("/card-votes", ballotHistory)
		authorized.POST("/card-votes", moderateBallots)
		authorized.POST("/secrets", runUpdateDB)
		authorized.POST("/add_chronicle", api.AddChronicle)
	}

}

func Run() {
	router = gin.Default()
	proxies := parseTrustedProxies(c.Config.Proxy)
	if len(proxies) == 0 {
		if err := router.SetTrustedProxies(nil); err != nil {
			panic(err)
		}
	} else {
		if err := router.SetTrustedProxies(proxies); err != nil {
			panic(err)
		}
	}
	router.LoadHTMLGlob("web/templates/*")
	router.Use(staticFileGuardMiddleware)
	router.Static("/web/static/", "./web/static")

	initializeRoutes()

	go wrapped.RunDossierCache()
	srv := &http.Server{
		Addr:              ":8080",
		Handler:           router,
		ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout:       15 * time.Second,
		IdleTimeout:       60 * time.Second,
		MaxHeaderBytes:    64 << 10,
	}
	if err := srv.ListenAndServe(); err != nil && err != http.ErrServerClosed {
		panic(err)
	}
}
