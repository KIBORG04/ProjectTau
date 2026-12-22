package wrapped

import (
	"cmp"
	"fmt"
	"math"
	"sort"
	"strings"
	"sync"
	"time"

	"ssstatistics/internal/domain"
	r "ssstatistics/internal/repository"
	"ssstatistics/internal/service/stats"

	"github.com/lib/pq"
	"gorm.io/gorm"
)

const serverCacheTTL = 30 * time.Minute

const maxPodiumEntries = 10

// DistPodiumEntry stores a top-3 podium entry with competitive ranking and entity kind.
type DistPodiumEntry struct {
	Rank   int
	Name   string
	IsChar bool
	Val    int
	FVal   float64
	TieVal int
}

func buildPodium(n int, sameValue func(i, j int) bool, makeEntry func(i, rank int) DistPodiumEntry) ([]DistPodiumEntry, int) {
	if n == 0 {
		return nil, 0
	}
	firstCount := 1
	for firstCount < n && sameValue(firstCount, 0) {
		firstCount++
	}
	firstTied := 0
	if firstCount > 1 {
		firstTied = firstCount
	}
	podium := make([]DistPodiumEntry, 0, min(n, maxPodiumEntries))
	rank := 1
	for i := range n {
		if i > 0 && !sameValue(i, i-1) {
			rank = i + 1
		}
		if rank > 3 || len(podium) >= maxPodiumEntries {
			break
		}
		podium = append(podium, makeEntry(i, rank))
	}
	return podium, firstTied
}

// RankedDist holds a descending-sorted integer distribution plus peer summary metrics.
type RankedDist struct {
	ValuesDesc []int
	Mean       float64
	LeaderName string
	LeaderVal  int
	Podium     []DistPodiumEntry
	FirstTied  int
}

// A tie occupies [first, end) in the sorted distribution. Only strictly lower
// values count towards beatPct. SharedWith excludes the subject of the dossier.
type standing struct {
	rank, total, topPct, beatPct, sharedWith int
}

func evaluate(n int, compare func(int) int) standing {
	if n == 0 {
		return standing{topPct: 100}
	}
	first := sort.Search(n, func(i int) bool { return compare(i) <= 0 })
	end := sort.Search(n, func(i int) bool { return compare(i) < 0 })
	rank := first + 1
	inDist := end > first
	total := n
	if !inDist {
		total = n + 1
	}
	others := max(1, total-1)
	beat := (n - end) * 100 / others
	if rank != 1 || end-first > 1 {
		beat = min(beat, 99)
	}
	return standing{
		rank: rank, total: total,
		topPct:     (rank*100 + total - 1) / total,
		beatPct:    beat,
		sharedWith: max(0, end-first-1),
	}
}

func (d *RankedDist) standing(val int) standing {
	if d == nil || val <= 0 {
		return standing{topPct: 100}
	}
	return evaluate(len(d.ValuesDesc), func(i int) int { return cmp.Compare(d.ValuesDesc[i], val) })
}

func (d *RankedDist) EvalInt(val int) (rank, total, topPct, beatPct int) {
	s := d.standing(val)
	return s.rank, s.total, s.topPct, s.beatPct
}

func (d *RankedDist) IsSoleLeaderInt(val int) bool {
	return d != nil && len(d.ValuesDesc) > 0 && val == d.ValuesDesc[0] && (len(d.ValuesDesc) == 1 || d.ValuesDesc[1] < val)
}

// RankedFloatDist holds a descending-sorted float64 distribution plus peer summary metrics.
type RankedFloatDist struct {
	ValuesDesc  []float64
	TieValsDesc []int
	Mean        float64
	LeaderName  string
	LeaderVal   float64
	Podium      []DistPodiumEntry
	FirstTied   int
}

func (d *RankedFloatDist) standing(val float64, tieVal int, breakTies bool) standing {
	if d == nil || val <= 0 {
		return standing{topPct: 100}
	}
	qv := quantizeFloat(val)
	return evaluate(len(d.ValuesDesc), func(i int) int {
		qi := quantizeFloat(d.ValuesDesc[i])
		if qi != qv {
			return cmp.Compare(qi, qv)
		}
		if breakTies && len(d.TieValsDesc) == len(d.ValuesDesc) {
			return cmp.Compare(d.TieValsDesc[i], tieVal)
		}
		return 0
	})
}

func (d *RankedFloatDist) EvalFloat(val float64) (rank, total, topPct, beatPct int) {
	s := d.standing(val, 0, false)
	return s.rank, s.total, s.topPct, s.beatPct
}

func (d *RankedFloatDist) EvalFloatWithTie(val float64, tieVal int) (rank, total, topPct, beatPct int) {
	s := d.standing(val, tieVal, true)
	return s.rank, s.total, s.topPct, s.beatPct
}

func (d *RankedFloatDist) IsSoleLeaderFloat(val float64, tieVal int) bool {
	if d == nil || len(d.ValuesDesc) == 0 || quantizeFloat(val) != quantizeFloat(d.ValuesDesc[0]) {
		return false
	}
	if len(d.TieValsDesc) == len(d.ValuesDesc) && tieVal != d.TieValsDesc[0] {
		return false
	}
	return d.standing(val, tieVal, true).sharedWith == 0
}

func (d *RankedFloatDist) leaderTie() int {
	if len(d.TieValsDesc) > 0 {
		return d.TieValsDesc[0]
	}
	return 0
}

// CrewDistSet holds crew/character-table peer distributions for a single entity scope (player or character).
type CrewDistSet struct {
	CrewShifts         *RankedDist
	ActiveDays         *RankedDist
	UniqueJobs         *RankedDist
	JobShifts          map[string]*RankedDist
	DeptShifts         map[string]*RankedDist
	CaptainFinishes    *RankedDist
	Kills              *RankedDist
	Deaths             *RankedDist
	SurvivalRate       *RankedFloatDist
	StayedUntilEndRate *RankedFloatDist
	CryoCount          *RankedDist
	TargetedCount      *RankedDist
	CommsTotal         *RankedDist
	FaxesSent          *RankedDist
}

func newCrewDistSet() *CrewDistSet {
	return &CrewDistSet{
		JobShifts:  make(map[string]*RankedDist),
		DeptShifts: make(map[string]*RankedDist),
	}
}

// YearDistributions holds cached peer distributions used for rankings, percentiles, and benchmarks.
type YearDistributions struct {
	DamageCredits, CharDamageCredits map[string]int
	CharAntag                        *YearDistributions // Only role metrics. No account MMR or cache candidates.
	DossierCandidates                []string
	PlayerCrew                       *CrewDistSet
	CharCrew                         *CrewDistSet

	BestCash             *RankedFloatDist
	MostDamagedCount     *RankedDist
	AwardsTotal          *RankedDist
	CharBestCash         *RankedFloatDist
	CharMostDamagedCount *RankedDist
	CharAwardsTotal      *RankedDist

	AntagRounds          *RankedDist
	AntagWinrate         *RankedFloatDist
	AntagWinrateMinGames int
	AntagRoleCounts      map[string]*RankedDist
	TCSpent              *RankedDist
	ObjectivesDone       *RankedDist
	LingVictims          *RankedDist
	YearMMRDelta         *RankedDist
	MMRGlobal            *RankedDist
	ArenaKills           *RankedDist
	ArenaDeaths          *RankedDist
}

type cachedServerWrapped struct {
	data       *ServerWrappedResponse
	dists      *YearDistributions
	expiresAt  time.Time
	maxRoundID int32
	roundCount int
	sourceTag  string
}

var (
	serverCacheMu sync.RWMutex
	serverCache   = make(map[int]cachedServerWrapped)

	yearsCacheMu    sync.RWMutex
	yearsCache      []YearOption
	yearsCacheUntil time.Time
)

// GetAvailableYears returns all calendar years present in roots ordered newest first (cached).
func GetAvailableYears() ([]YearOption, error) {
	yearsCacheMu.RLock()
	if len(yearsCache) > 0 && time.Now().Before(yearsCacheUntil) {
		out := append([]YearOption(nil), yearsCache...)
		yearsCacheMu.RUnlock()
		return out, nil
	}
	yearsCacheMu.RUnlock()

	if r.Database == nil {
		return nil, fmt.Errorf("database not initialized")
	}

	var years []YearOption
	err := r.Database.Raw(`
		SELECT EXTRACT(YEAR FROM date)::int AS year, COUNT(*)::int AS rounds
		FROM roots
		GROUP BY year
		ORDER BY year DESC;
	`).Scan(&years).Error
	if err != nil {
		return nil, err
	}

	yearsCacheMu.Lock()
	yearsCache = years
	yearsCacheUntil = time.Now().Add(serverCacheTTL)
	yearsCacheMu.Unlock()

	return append([]YearOption(nil), years...), nil
}

// DefaultYear returns the newest year available in roots, falling back to the current calendar year.
func DefaultYear() int {
	years, err := GetAvailableYears()
	if err == nil && len(years) > 0 {
		return years[0].Year
	}
	return time.Now().Year()
}

// IsAvailableYear reports whether year exists in the cached available years list.
// When known is false (e.g. database unavailable in unit tests), callers may fall back to static bounds.
func IsAvailableYear(year int) (available bool, known bool) {
	years, err := GetAvailableYears()
	if err != nil || len(years) == 0 {
		return false, false
	}
	for _, y := range years {
		if y.Year == year {
			return true, true
		}
	}
	return false, true
}

// ComputeTopPercent returns the "Top X%" rank (1..100, lower is better) for val against a sorted ascending slice.
func ComputeTopPercent(val int, sortedAsc []int) int {
	n := len(sortedAsc)
	if n == 0 {
		return 100
	}
	idx := sort.SearchInts(sortedAsc, val)
	// Count items strictly less than val, or count <= val for inclusive rank
	belowOrEq := idx
	for belowOrEq < n && sortedAsc[belowOrEq] <= val {
		belowOrEq++
	}
	rankPct := (belowOrEq * 100) / n
	topPct := 100 - rankPct
	if topPct < 1 {
		topPct = 1
	}
	if topPct > 100 {
		topPct = 100
	}
	return topPct
}

// GetYearDistributions returns cached percentile distributions for the given year.
func GetYearDistributions(year int) *YearDistributions {
	return yearDistributions(year, nil)
}

func yearDistributions(year int, progress Progress) *YearDistributions {
	serverCacheMu.RLock()
	if entry, ok := serverCache[year]; ok && time.Now().Before(entry.expiresAt) && entry.dists != nil {
		d := entry.dists
		serverCacheMu.RUnlock()
		return d
	}
	serverCacheMu.RUnlock()

	_, _ = ServerWithProgress(year, progress)

	serverCacheMu.RLock()
	defer serverCacheMu.RUnlock()
	if entry, ok := serverCache[year]; ok {
		return entry.dists
	}
	return nil
}

// Progress reports the start of a phase synchronously. Completed counts phases, not elapsed time.
type Progress func(completed, total int, stage string)

func (p Progress) start(done, total int, stage string) {
	if p != nil {
		p(done, total, stage)
	}
}

// Preview carries completed, immutable fields only. It never enters the cache.
type Preview func(string, any)

// parallelReports runs two independent sequences. Each start after the first
// in a sequence completes its previous phase. Only the caller writes to HTTP.
func parallelReports(progress Progress, preview Preview, done, total int, first func(Progress, Preview), second func(Progress)) {
	type event struct {
		section   string
		data      any
		stage     string
		completed int
		failure   any
	}
	events := make(chan event, total+3)
	run := func(work func(Progress)) {
		started := 0
		defer func() { events <- event{completed: started, failure: recover()} }()
		work(func(_, _ int, stage string) {
			events <- event{stage: stage, completed: started}
			started = 1
		})
	}
	go run(func(p Progress) {
		first(p, func(section string, data any) {
			if preview != nil {
				events <- event{section: section, data: data}
			}
		})
	})
	go run(second)
	var failure any
	for remaining := 2; remaining > 0; {
		e := <-events
		if e.section != "" {
			preview(e.section, e.data)
			continue
		}
		done += e.completed
		if e.stage == "" {
			remaining--
			if e.failure != nil {
				failure = e.failure
			}
		} else {
			progress.start(done, total, e.stage)
		}
	}
	if failure != nil {
		panic(failure)
	}
}

const serverPhases = 11

// GetServerWrapped returns aggregated server-wide statistics for a given calendar year.
func GetServerWrapped(year int) (*ServerWrappedResponse, error) {
	return ServerWithProgress(year, nil)
}

type roundBounds struct {
	MinID int32
	MaxID int32
	Count int
}

func getYearRoundBounds(dateFrom, dateTo string) roundBounds {
	return getYearRoundBoundsDB(r.Database, dateFrom, dateTo)
}

func getYearRoundBoundsDB(db *gorm.DB, dateFrom, dateTo string) roundBounds {
	var b roundBounds
	if db == nil {
		return roundBounds{MinID: 0, MaxID: -1}
	}
	db.Raw(`
		SELECT COALESCE(MIN(round_id), 0)::int AS min_id,
		       COALESCE(MAX(round_id), 0)::int AS max_id,
		       COUNT(*)::int AS count
		FROM roots
		WHERE date BETWEEN ? AND ?;
	`, dateFrom, dateTo).Scan(&b)
	if b.Count == 0 {
		return roundBounds{MinID: 0, MaxID: -1}
	}
	return b
}

func ServerWithProgress(year int, progress Progress) (*ServerWrappedResponse, error) {
	return ServerWithPreview(year, progress, nil)
}

func ServerWithPreview(year int, progress Progress, preview Preview) (*ServerWrappedResponse, error) {
	dateFrom, dateTo, _ := YearDateRange(year)
	now := time.Now()

	serverCacheMu.RLock()
	entry, hasCache := serverCache[year]
	serverCacheMu.RUnlock()

	if hasCache {
		if now.Before(entry.expiresAt) {
			return entry.data, nil
		}
		if entry.data != nil && entry.dists != nil {
			bounds := getYearRoundBounds(dateFrom, dateTo)
			tag := currentServerSourceTag(year)
			if tag == "" {
				return entry.data, nil
			}
			if bounds.Count == entry.roundCount && bounds.MaxID == entry.maxRoundID && tag == entry.sourceTag {
				serverCacheMu.Lock()
				if cur, ok := serverCache[year]; ok && cur.roundCount == entry.roundCount && cur.maxRoundID == entry.maxRoundID && cur.sourceTag == entry.sourceTag {
					cur.expiresAt = nextServerCacheExpiry(year)
					serverCache[year] = cur
				}
				serverCacheMu.Unlock()
				return entry.data, nil
			}
			triggerBackgroundServerRefresh(year)
			return entry.data, nil
		}
	}

	if persistentSnapshotsEnabled() {
		bounds, snap := loadServerSnapshotWithBounds(year, dateFrom, dateTo)
		if snap != nil && snap.SchemaVersion == serverSnapshotSchemaVersion {
			var payload serverSnapshotPayload
			if err := decodeGobGzip(snap.Payload, &payload); err == nil && payload.Data != nil && payload.Dists != nil {
				normalizeServerWrappedResponse(payload.Data)
				normalizeYearDistributions(payload.Dists)

				tag := currentServerSourceTag(year)
				isFresh := snap.SourceRoundCount == bounds.Count &&
					snap.SourceMaxRoundID == bounds.MaxID &&
					snap.SourceTag == tag

				cached := cachedServerWrapped{
					data:       payload.Data,
					dists:      payload.Dists,
					expiresAt:  nextServerCacheExpiry(year),
					maxRoundID: snap.SourceMaxRoundID,
					roundCount: snap.SourceRoundCount,
					sourceTag:  snap.SourceTag,
				}
				serverCacheMu.Lock()
				serverCache[year] = cached
				serverCacheMu.Unlock()

				if !isFresh && tag != "" {
					triggerBackgroundServerRefresh(year)
				}
				return payload.Data, nil
			}
		}
	}

	computed, err, _ := serverFlight.Do(year, func() (cachedServerWrapped, error) {
		return computeAndStoreServerWrapped(year, progress, preview)
	})
	if err != nil {
		return nil, err
	}
	return computed.data, nil
}

func triggerBackgroundServerRefresh(year int) {
	bgRefreshMu.Lock()
	if bgRefreshActive[year] {
		bgRefreshMu.Unlock()
		return
	}
	bgRefreshActive[year] = true
	bgRefreshMu.Unlock()

	go func() {
		defer func() {
			bgRefreshMu.Lock()
			delete(bgRefreshActive, year)
			bgRefreshMu.Unlock()
		}()
		if _, err, _ := serverFlight.Do(year, func() (cachedServerWrapped, error) {
			return computeAndStoreServerWrapped(year, nil, nil)
		}); err == nil {
			invalidateYearPlayerCaches(year)
		}
	}()
}

func computeAndStoreServerWrapped(year int, progress Progress, preview Preview) (cachedServerWrapped, error) {
	dateFrom, dateTo, nextYear := YearDateRange(year)
	bounds := getYearRoundBounds(dateFrom, dateTo)
	sourceTag := currentServerSourceTag(year)
	checkErroSource(year)

	resp := &ServerWrappedResponse{
		Year:        year,
		GeneratedAt: time.Now().UTC().Format(time.RFC3339),
	}
	dists := &YearDistributions{
		PlayerCrew:      newCrewDistSet(),
		CharCrew:        newCrewDistSet(),
		AntagRoleCounts: make(map[string]*RankedDist),
	}

	progress.start(0, serverPhases, "overview")
	if err := fillServerOverviewAndChaos(resp, year, dateFrom, dateTo, bounds); err != nil {
		return cachedServerWrapped{}, err
	}
	// Only the summary writes the hall. Merge job leaders after both readers finish.
	var erroBundle *ErroYearBundle
	var jobs ServerHallOfFame
	var rankingErr error
	var nomChars nominationCharLookup
	if preview != nil {
		preview("overview", resp.Overview)
	}
	parallelReports(progress, preview, 1, serverPhases, func(progress Progress, publish Preview) {
		progress.start(1, serverPhases, "community")
		erroBundle = GetErroYearBundle(year)
		resp.Community = stationCommunity(erroBundle, year)
		progress.start(2, serverPhases, "shifts")
		fillServerDistributions(resp, dateFrom, dateTo, nextYear, bounds)
		publish("activity", map[string]any{"monthly_activity": resp.MonthlyActivity, "hourly_activity": resp.HourlyActivity})
		progress.start(3, serverPhases, "map")
		fillServerHeatmap(resp, dateFrom, dateTo, bounds, erroBundle)
		progress.start(4, serverPhases, "antags")
		fillServerAntagMeta(resp, dateFrom, dateTo, bounds)
		progress.start(5, serverPhases, "votes")
		fillServerDemocracy(resp, dateFrom, dateTo, bounds)
		progress.start(6, serverPhases, "hall")
		fillServerHallOfFame(resp, year, dateFrom, dateTo, bounds)
		enrichLastPhraseAreas(resp.HallOfFame.LastPhrases, erroBundle)
	}, func(progress Progress) {
		progress.start(7, serverPhases, "manifest")
		rankingErr = fillPercentileDistributions(year, dateFrom, dateTo, bounds, dists, &jobs, &nomChars, progress)
	})
	if rankingErr != nil {
		return cachedServerWrapped{}, rankingErr
	}
	resp.HallOfFame.JobLeaders = jobs.JobLeaders
	resp.HallOfFame.MostActiveAntag = jobs.MostActiveAntag
	resp.HallOfFame.BestWinrateCkey = jobs.BestWinrateCkey
	if erroBundle != nil && erroBundle.Telemetry.Available {
		resp.Telemetry = erroBundle.Telemetry
		dists.ArenaKills = erroBundle.ArenaKillsDist
		dists.ArenaDeaths = erroBundle.ArenaDeathsDist
	} else if erroBundle == nil && archiveFallbackEnabled() && currentErroSourceTag(year) == "mysql" {
		resp.Telemetry = archivedStationLists(year, loadErroSnapshot(year))
	}
	resp.HallOfFame.Nominations = buildNominationLeaders(year, dists, &nomChars)

	entry := cachedServerWrapped{
		data:       resp,
		dists:      dists,
		expiresAt:  nextServerCacheExpiry(year),
		maxRoundID: bounds.MaxID,
		roundCount: bounds.Count,
		sourceTag:  sourceTag,
	}

	serverCacheMu.Lock()
	serverCache[year] = entry
	serverCacheMu.Unlock()

	if sourceTag != "" && persistentSnapshotsEnabled() && resp.Telemetry.ArchivedAt == "" {
		if encoded, err := encodeGobGzip(serverSnapshotPayload{Data: resp, Dists: dists}); err == nil {
			saveWrappedSnapshot(domain.WrappedSnapshot{
				Kind:             snapshotKindServer,
				Year:             year,
				SchemaVersion:    serverSnapshotSchemaVersion,
				SourceMaxRoundID: bounds.MaxID,
				SourceRoundCount: bounds.Count,
				SourceTag:        sourceTag,
				Payload:          encoded,
				UpdatedAt:        time.Now().UTC(),
			})
		}
	}

	return entry, nil
}

// InventoryRates excludes missing score rows and preserves measured zeroes.
type InventoryRates struct {
	Ore       *float64
	Shipped   *float64
	Harvest   *float64
	Research  *float64
	Meals     *float64
	Food      *float64
	MessRate  *float64
	ClownRate *float64
	Outages   *float64
	Events    *float64
}

func (r InventoryRates) values() map[string]float64 {
	values := map[string]float64{}
	for key, val := range map[string]*float64{
		"ore_mined":         r.Ore,
		"stuff_shipped":     r.Shipped,
		"stuff_harvested":   r.Harvest,
		"research_done":     r.Research,
		"meals_cooked":      r.Meals,
		"food_eaten":        r.Food,
		"mess_uncleaned":    r.MessRate,
		"clown_abuse":       r.ClownRate,
		"power_loss_events": r.Outages, "events_endured": r.Events,
	} {
		if val != nil {
			values[key] = *val
		}
	}
	return values
}

func fillServerOverviewAndChaos(resp *ServerWrappedResponse, year int, dateFrom, dateTo string, bounds roundBounds) error {
	var agg struct {
		InventoryRates     `gorm:"embedded"`
		TotalRounds        int
		DurationRounds     int
		ScoredRounds       int
		TotalMinutes       int64
		CrewTotal          int64
		AvgCrew            int
		CrewSurvived       int64
		CrewEscaped        int64
		PeakCrew           int
		NukedCount         int
		OreMined           int64
		StuffShipped       int64
		StuffHarvested     int64
		ResearchDone       int64
		FoodEaten          int64
		MealsCooked        int64
		MessUncleaned      int64
		PowerLossEvents    int64
		EventsEndured      int64
		ClownAbuse         int64
		ClownAbuseMax      int64
		AnomaliesDestroyed int64
		OpsKilled          int64
		DeadCommand        int64
		RoundsWithCaptain  int
		UniqueCommits      int
		UniqueTestMerges   int
	}

	err := r.Database.Raw(`
		WITH dedup_scores AS (
			SELECT DISTINCT ON (root_id) *
			FROM scores
			WHERE root_id BETWEEN ? AND ?
			ORDER BY root_id, id DESC
		)
		SELECT
			COUNT(r.round_id)::int AS total_rounds,
			AVG(s.oremined) AS ore, AVG(s.stuffshipped) AS shipped,
			AVG(s.stuffharvested) AS harvest, AVG(s.researchdone) AS research,
			AVG(s.meals) AS meals, AVG(s.foodeaten) AS food,
			AVG(s.mess) AS mess_rate, AVG(s.clownabuse) AS clown_rate,
			AVG(s.powerloss) AS outages, AVG(s.eventsendured) AS events,
			COALESCE(SUM(CASE WHEN r.duration ~ '^\d+:\d+$' THEN split_part(r.duration, ':', 1)::int * 60 + split_part(r.duration, ':', 2)::int ELSE 0 END), 0)::bigint AS total_minutes,
			COUNT(r.round_id) FILTER (WHERE r.duration ~ '^\d+:\d+$')::int AS duration_rounds,
			COUNT(s.root_id)::int AS scored_rounds,
			COALESCE(SUM(s.crew_total), 0)::bigint AS crew_total,
			COALESCE(ROUND(AVG(s.crew_total) FILTER (WHERE s.crew_total > 0)), 0)::int AS avg_crew,
			COALESCE(SUM(s.crew_survived), 0)::bigint AS crew_survived,
			COALESCE(SUM(s.crew_escaped), 0)::bigint AS crew_escaped,
			COALESCE(MAX(s.crew_total), 0)::int AS peak_crew,
			COALESCE(SUM(CASE WHEN s.nuked > 0 THEN 1 ELSE 0 END), 0)::int AS nuked_count,
			COALESCE(SUM(s.oremined), 0)::bigint AS ore_mined,
			COALESCE(SUM(s.stuffshipped), 0)::bigint AS stuff_shipped,
			COALESCE(SUM(s.stuffharvested), 0)::bigint AS stuff_harvested,
			COALESCE(SUM(s.researchdone), 0)::bigint AS research_done,
			COALESCE(SUM(s.foodeaten), 0)::bigint AS food_eaten,
			COALESCE(SUM(s.meals), 0)::bigint AS meals_cooked,
			COALESCE(SUM(s.mess), 0)::bigint AS mess_uncleaned,
			COALESCE(SUM(s.powerloss), 0)::bigint AS power_loss_events,
			COALESCE(SUM(s.eventsendured), 0)::bigint AS events_endured,
			COALESCE(SUM(s.clownabuse), 0)::bigint AS clown_abuse,
			COALESCE(MAX(s.clownabuse), 0)::bigint AS clown_abuse_max,
			COALESCE(SUM(s.destranomaly), 0)::bigint AS anomalies_destroyed,
			COALESCE(SUM(s.opkilled) FILTER (WHERE r.mode ILIKE '%nuke%' OR r.mode ILIKE '%nuclear%' OR EXISTS (SELECT 1 FROM factions f WHERE f.root_id = r.round_id AND f.faction_name = 'Syndicate Operatives')), 0)::bigint AS ops_killed,
			COALESCE(SUM(s.deadcommand), 0)::bigint AS dead_command,
			COUNT(s.root_id) FILTER (WHERE EXISTS (SELECT 1 FROM unnest(COALESCE(s.captain, ARRAY[]::text[])) AS cap WHERE btrim(cap) <> ''))::int AS rounds_with_captain,
			COUNT(DISTINCT NULLIF(r.base_commit_sha, ''))::int AS unique_commits,
			COUNT(DISTINCT NULLIF(r.test_merges, ''))::int AS unique_test_merges
		FROM roots r
		LEFT JOIN dedup_scores s ON s.root_id = r.round_id
		WHERE r.date BETWEEN ? AND ?;
	`, bounds.MinID, bounds.MaxID, dateFrom, dateTo).Scan(&agg).Error
	if err != nil {
		return err
	}

	resp.ChaosEconomy.PerShift = agg.InventoryRates.values()
	resp.Overview.TotalRounds = agg.TotalRounds
	resp.Overview.TotalHours = int(math.Round(float64(agg.TotalMinutes) / 60.0))
	if agg.DurationRounds > 0 {
		resp.Overview.AvgDurationMin = int(math.Round(float64(agg.TotalMinutes) / float64(agg.DurationRounds)))
	}
	resp.Overview.AvgCrewPerRound = agg.AvgCrew
	resp.Overview.TotalCrewEntries = int(agg.CrewTotal)
	resp.Overview.PeakCrew = agg.PeakCrew
	resp.Overview.SurvivalRate = roundPct(int(agg.CrewSurvived), int(agg.CrewTotal))
	resp.Overview.EscapeRate = roundPct(int(agg.CrewEscaped), int(agg.CrewTotal))

	resp.ChaosEconomy.NukedCount = agg.NukedCount
	resp.ChaosEconomy.OreMined = agg.OreMined
	resp.ChaosEconomy.StuffShipped = agg.StuffShipped
	resp.ChaosEconomy.StuffHarvested = agg.StuffHarvested
	resp.ChaosEconomy.ResearchDone = agg.ResearchDone
	resp.ChaosEconomy.FoodEaten = agg.FoodEaten
	resp.ChaosEconomy.MealsCooked = agg.MealsCooked
	resp.ChaosEconomy.MessUncleaned = agg.MessUncleaned
	resp.ChaosEconomy.PowerLossEvents = agg.PowerLossEvents
	resp.ChaosEconomy.EventsEndured = agg.EventsEndured
	resp.ChaosEconomy.ClownAbuse = agg.ClownAbuse
	resp.ChaosEconomy.ClownAbuseMax = agg.ClownAbuseMax
	resp.ChaosEconomy.AnomaliesDestroyed = agg.AnomaliesDestroyed
	resp.ChaosEconomy.OpsKilled = agg.OpsKilled
	resp.ChaosEconomy.DeadCommand = agg.DeadCommand
	resp.ChaosEconomy.RoundsWithCaptain = agg.RoundsWithCaptain
	if agg.ScoredRounds > 0 {
		resp.ChaosEconomy.CaptainlessPct = roundPct(agg.ScoredRounds-agg.RoundsWithCaptain, agg.ScoredRounds)
	}
	resp.ChaosEconomy.UniqueCommits = agg.UniqueCommits
	resp.ChaosEconomy.UniqueTestMerges = agg.UniqueTestMerges

	// Year-over-Year comparison with previous calendar year
	prevFrom, prevTo, _ := YearDateRange(year - 1)
	prevBounds := getYearRoundBounds(prevFrom, prevTo)
	var prevAgg struct {
		InventoryRates `gorm:"embedded"`
		TotalRounds    int
		AvgCrew        int
	}
	r.Database.Raw(`
		WITH dedup_scores AS (
			SELECT DISTINCT ON (root_id) root_id, crew_total, oremined, stuffshipped, stuffharvested, researchdone, meals, foodeaten, mess, clownabuse, powerloss, eventsendured
			FROM scores
			WHERE root_id BETWEEN ? AND ?
			ORDER BY root_id, id DESC
		)
		SELECT COUNT(r.round_id)::int AS total_rounds,
			AVG(s.oremined) AS ore, AVG(s.stuffshipped) AS shipped,
			AVG(s.stuffharvested) AS harvest, AVG(s.researchdone) AS research,
			AVG(s.meals) AS meals, AVG(s.foodeaten) AS food,
			AVG(s.mess) AS mess_rate, AVG(s.clownabuse) AS clown_rate,
			AVG(s.powerloss) AS outages, AVG(s.eventsendured) AS events,
		       COALESCE(ROUND(AVG(s.crew_total) FILTER (WHERE s.crew_total > 0)), 0)::int AS avg_crew
		FROM roots r
		LEFT JOIN dedup_scores s ON s.root_id = r.round_id
		WHERE r.date BETWEEN ? AND ?;
	`, prevBounds.MinID, prevBounds.MaxID, prevFrom, prevTo).Scan(&prevAgg)
	if prevAgg.TotalRounds > 0 {
		resp.ChaosEconomy.PreviousPerShift = prevAgg.InventoryRates.values()
		prevAvg := prevAgg.AvgCrew
		resp.Overview.HasPrevYear = true
		resp.Overview.PrevYear = year - 1
		resp.Overview.PrevYearRounds = prevAgg.TotalRounds
		resp.Overview.RoundsDeltaPct = signedDeltaPct(agg.TotalRounds, prevAgg.TotalRounds)
		resp.Overview.PrevYearAvgCrew = prevAvg
		resp.Overview.AvgCrewDeltaPct = signedDeltaPct(resp.Overview.AvgCrewPerRound, prevAvg)
	}

	// Unique crew character names & unique antagonist ckeys
	crewPos := CrewPositions()
	r.Database.Raw(`
		SELECT COUNT(DISTINCT replace(replace(lower(m.name), '&#39;', ''''), '&#34;', '"'))::int
		FROM manifest_entries m
		JOIN roots r ON r.round_id = m.root_id
		WHERE r.date BETWEEN ? AND ?
		  AND m.root_id BETWEEN ? AND ?
		  AND m.assigned_role IN ?
		  AND m.name <> ''
		  AND lower(m.name) NOT LIKE 'maintenance drone%'
		  AND lower(m.name) NOT LIKE 'syndicate drone%';
	`, dateFrom, dateTo, bounds.MinID, bounds.MaxID, crewPos).Scan(&resp.Overview.UniqueCharacters)

	r.Database.Raw(`
		SELECT COUNT(DISTINCT rl.mind_ckey)::int
		FROM roles rl
		JOIN factions f ON f.id = rl.owner_id
		JOIN roots r ON r.round_id = f.root_id
		WHERE r.date BETWEEN ? AND ?
		  AND f.root_id BETWEEN ? AND ?
		  AND rl.mind_ckey <> ''
		  AND f.faction_name NOT IN ?;
	`, dateFrom, dateTo, bounds.MinID, bounds.MaxID, NonAntagFactions()).Scan(&resp.Overview.UniqueAntagCkeys)

	// Longest round
	var longest struct {
		RoundID  int32
		Date     string
		Duration string
		Map      string
		Mode     string
		Mins     int
	}
	if err := r.Database.Raw(`
		WITH crew AS (
			SELECT m.root_id, COUNT(DISTINCT replace(replace(lower(btrim(m.name)), '&#39;', ''''), '&#34;', '"'))::int AS characters
			FROM manifest_entries m
			WHERE m.root_id BETWEEN ? AND ? AND m.assigned_role IN ?
			  AND btrim(m.name) <> '' AND lower(m.name) NOT LIKE 'maintenance drone%' AND lower(m.name) NOT LIKE 'syndicate drone%'
			GROUP BY m.root_id
		)
		SELECT r.round_id, r.date::text AS date, r.duration, r.map, r.mode,
		       (split_part(r.duration, ':', 1)::int * 60 + split_part(r.duration, ':', 2)::int) AS mins
		FROM roots r JOIN crew ON crew.root_id = r.round_id AND crew.characters >= 5
		WHERE r.date BETWEEN ? AND ? AND r.duration ~ '^\d+:\d+$'
		ORDER BY mins DESC, r.round_id DESC
		LIMIT 1;
	`, bounds.MinID, bounds.MaxID, crewPos, dateFrom, dateTo).Scan(&longest).Error; err != nil {
		return err
	}
	if longest.RoundID > 0 {
		resp.Overview.LongestRound = RecordRound{
			RoundID: longest.RoundID,
			Date:    trimDate(longest.Date),
			Value:   float64(longest.Mins),
			Label:   FormatDurationHoursMins(longest.Mins),
			SubText: fmt.Sprintf("%s · %s", NormalizeMapName(longest.Map), longest.Mode),
		}
	}

	// Peak crew round
	var peakRow struct {
		RoundID   int32
		Date      string
		Map       string
		Mode      string
		CrewTotal int
	}
	r.Database.Raw(`
		WITH dedup_scores AS (
			SELECT DISTINCT ON (root_id) root_id, crew_total
			FROM scores
			WHERE root_id BETWEEN ? AND ?
			ORDER BY root_id, id DESC
		)
		SELECT r.round_id, r.date::text AS date, r.map, r.mode, s.crew_total
		FROM roots r
		JOIN dedup_scores s ON s.root_id = r.round_id
		WHERE r.date BETWEEN ? AND ? AND s.crew_total > 0
		ORDER BY s.crew_total DESC, r.round_id DESC
		LIMIT 1;
	`, bounds.MinID, bounds.MaxID, dateFrom, dateTo).Scan(&peakRow)
	resp.Overview.PeakCrewRound = RecordRound{
		RoundID: peakRow.RoundID,
		Date:    trimDate(peakRow.Date),
		Value:   float64(peakRow.CrewTotal),
		Label:   fmt.Sprintf("%d чел.", peakRow.CrewTotal),
		SubText: fmt.Sprintf("%s · %s", NormalizeMapName(peakRow.Map), peakRow.Mode),
	}

	// Deaths, explosions, EMPs, medals, achievements, faxes & announcements
	var eventCounts struct {
		TotalDeaths        int
		SuicidesCount      int
		ExplosionsCount    int
		BigExplosionsCount int
		EMPsCount          int `gorm:"column:emps_count"`
		MedalsAwarded      int
		AchievementsGot    int
		FaxesSent          int
		FaxesAnswered      int
		StationAnnounces   int
	}
	r.Database.Raw(`
		WITH yr AS MATERIALIZED (
			SELECT round_id FROM roots WHERE date BETWEEN ? AND ?
		),
		d_dedup AS (
			SELECT DISTINCT ON (
				d.root_id,
				CASE WHEN btrim(d.mind_name) <> '' AND lower(btrim(d.mind_name)) <> 'unknown'
				     THEN replace(replace(lower(btrim(d.mind_name)), '&#39;', ''''), '&#34;', '"')
				     ELSE '#' || d.id::text END,
				d.time_of_death
			) d.from_suicide
			FROM deaths d
			JOIN yr ON yr.round_id = d.root_id
			WHERE d.root_id BETWEEN ? AND ?
			ORDER BY d.root_id,
			         CASE WHEN btrim(d.mind_name) <> '' AND lower(btrim(d.mind_name)) <> 'unknown'
			              THEN replace(replace(lower(btrim(d.mind_name)), '&#39;', ''''), '&#34;', '"')
			              ELSE '#' || d.id::text END,
			         d.time_of_death, d.id
		),
		d AS (
			SELECT COUNT(*)::int AS total_deaths,
			       COUNT(*) FILTER (WHERE from_suicide > 0)::int AS suicides_count
			FROM d_dedup
		),
		e AS (
			SELECT COUNT(*)::int AS explosions_count,
			       COUNT(*) FILTER (WHERE e.devastation_range >= 3)::int AS big_explosions_count
			FROM explosions e
			JOIN yr ON yr.round_id = e.root_id
			WHERE e.root_id BETWEEN ? AND ?
		),
		emp AS (
			SELECT COUNT(*)::int AS emps_count
			FROM emp_explosions e
			JOIN yr ON yr.round_id = e.root_id
			WHERE e.root_id BETWEEN ? AND ?
		),
		m AS (
			SELECT COUNT(*)::int AS medals_awarded
			FROM medals m
			JOIN yr ON yr.round_id = m.root_id
			WHERE m.root_id BETWEEN ? AND ?
		),
		a AS (
			SELECT COUNT(*)::int AS achievements_got
			FROM achievements a
			JOIN yr ON yr.round_id = a.root_id
			WHERE a.root_id BETWEEN ? AND ?
		),
		c AS (
			SELECT COUNT(*) FILTER (WHERE c.type = 'fax-station')::int AS faxes_sent,
			       COUNT(*) FILTER (WHERE c.type = 'fax-centcomm')::int AS faxes_answered,
			       COUNT(*) FILTER (WHERE c.type = 'station' AND c.author <> '')::int AS station_announces
			FROM communication_logs c
			JOIN yr ON yr.round_id = c.root_id
			WHERE c.root_id BETWEEN ? AND ?
		)
		SELECT d.total_deaths, d.suicides_count,
		       e.explosions_count, e.big_explosions_count,
		       emp.emps_count,
		       m.medals_awarded,
		       a.achievements_got,
		       c.faxes_sent, c.faxes_answered, c.station_announces
		FROM d, e, emp, m, a, c;
	`, dateFrom, dateTo,
		bounds.MinID, bounds.MaxID,
		bounds.MinID, bounds.MaxID,
		bounds.MinID, bounds.MaxID,
		bounds.MinID, bounds.MaxID,
		bounds.MinID, bounds.MaxID,
		bounds.MinID, bounds.MaxID).Scan(&eventCounts)

	resp.ChaosEconomy.TotalDeaths = eventCounts.TotalDeaths
	resp.ChaosEconomy.SuicidesCount = eventCounts.SuicidesCount
	resp.ChaosEconomy.ExplosionsCount = eventCounts.ExplosionsCount
	resp.ChaosEconomy.BigExplosionsCount = eventCounts.BigExplosionsCount
	resp.ChaosEconomy.EMPsCount = eventCounts.EMPsCount
	resp.ChaosEconomy.MedalsAwarded = eventCounts.MedalsAwarded
	resp.ChaosEconomy.AchievementsGot = eventCounts.AchievementsGot
	resp.ChaosEconomy.FaxesSent = eventCounts.FaxesSent
	resp.ChaosEconomy.FaxesAnswered = eventCounts.FaxesAnswered
	resp.ChaosEconomy.StationAnnounces = eventCounts.StationAnnounces

	// Bloodiest round (unique fallen victims, excluding zombie respawns and station drones)
	var bloodRow struct {
		RoundID int32
		Date    string
		Map     string
		Mode    string
		Deaths  int
	}
	r.Database.Raw(`
		SELECT r.round_id, r.date::text AS date, r.map, r.mode,
		       COUNT(DISTINCT replace(replace(lower(d.mind_name), '&#39;', ''''), '&#34;', '"'))::int AS deaths
		FROM deaths d
		JOIN roots r ON r.round_id = d.root_id
		WHERE r.date BETWEEN ? AND ?
		  AND d.root_id BETWEEN ? AND ?
		  AND d.mind_name <> ''
		  AND lower(d.mind_name) <> 'unknown'
		  AND d.special_role NOT ILIKE '%zombie%'
		  AND d.mob_type NOT ILIKE '%zombie%'
		  AND d.name NOT ILIKE '%zombie%'
		  AND d.mob_type NOT ILIKE '%/drone/%'
		  AND lower(d.mind_name) NOT LIKE 'maintenance drone%'
		  AND lower(d.mind_name) NOT LIKE 'syndicate drone%'
		GROUP BY r.round_id, r.date, r.map, r.mode
		ORDER BY deaths DESC, r.round_id DESC
		LIMIT 1;
	`, dateFrom, dateTo, bounds.MinID, bounds.MaxID).Scan(&bloodRow)
	if bloodRow.RoundID > 0 {
		resp.ChaosEconomy.BloodiestRound = RecordRound{
			RoundID: bloodRow.RoundID,
			Date:    trimDate(bloodRow.Date),
			Value:   float64(bloodRow.Deaths),
			Label:   fmt.Sprintf("%d погибших", bloodRow.Deaths),
			SubText: fmt.Sprintf("%s · %s", NormalizeMapName(bloodRow.Map), bloodRow.Mode),
		}
	}

	resp.Overview.BloodiestRound = resp.ChaosEconomy.BloodiestRound
	// Keep the three radii from one event. The reference is an actual blast
	// with the median positive devastation radius, not three separate medians.
	var blasts []struct {
		BlastFootprint `gorm:"embedded"`
		Mode           string
		Example        bool
	}
	if err := r.Database.Raw(`
		WITH events AS (
			SELECT e.id, r.round_id, r.date::text AS date, r.map, r.mode, e.occurred_time AS time,
			       e.epicenter_x AS x, e.epicenter_y AS y, e.epicenter_z AS z,
			       e.devastation_range AS dev, e.heavy_impact_range AS heavy, e.light_impact_range AS light,
			       COUNT(*) OVER (PARTITION BY e.devastation_range, e.heavy_impact_range, e.light_impact_range) AS matches,
			       (e.epicenter_z = 2 AND e.epicenter_x BETWEEN 1 AND 255 AND e.epicenter_y BETWEEN 1 AND 255
			        AND r.map ~ '^(Box|Gamma|Prometheus|Falcon) Station') AS mapped
			FROM explosions e JOIN roots r ON r.round_id = e.root_id
			WHERE r.date BETWEEN ? AND ? AND e.root_id BETWEEN ? AND ?
			  AND GREATEST(e.devastation_range, e.heavy_impact_range, e.light_impact_range) > 0
		), record AS (
			SELECT * FROM events
			WHERE NOT (dev = heavy AND heavy = light)
			ORDER BY dev DESC NULLS LAST, heavy DESC NULLS LAST, light DESC NULLS LAST,
			         mapped DESC NULLS LAST, round_id DESC, id DESC LIMIT 1
		), typical AS (
			SELECT * FROM events
			WHERE dev = (SELECT percentile_disc(0.5) WITHIN GROUP (ORDER BY dev) FROM events WHERE dev > 0)
			  AND dev < (SELECT dev FROM record)
			ORDER BY mapped DESC NULLS LAST, matches DESC, round_id DESC, id DESC LIMIT 1
		)
		SELECT *, false AS example FROM record
		UNION ALL SELECT *, true AS example FROM typical;
	`, dateFrom, dateTo, bounds.MinID, bounds.MaxID).Scan(&blasts).Error; err != nil {
		return err
	}
	for _, row := range blasts {
		b := row.BlastFootprint
		b.Map, b.Date = NormalizeMapName(b.Map), trimDate(b.Date)
		if b.Z == 2 && b.X >= 1 && b.X <= 255 && b.Y >= 1 && b.Y <= 255 {
			_, _, b.ImageURL = StationMapImage(b.Map)
		}
		if row.Example {
			resp.ChaosEconomy.MedianBlast = &b
			continue
		}
		resp.ChaosEconomy.Blast = &b
		resp.ChaosEconomy.BiggestExplosion = RecordRound{
			RoundID: b.RoundID, Date: b.Date, Value: float64(b.Dev),
			Label:   fmt.Sprintf("%d / %d / %d", b.Dev, b.Heavy, b.Light),
			SubText: fmt.Sprintf("Радиус (dev/heavy/light) · %s · %s", b.Map, row.Mode),
		}
	}

	return nil
}

func fillServerDistributions(resp *ServerWrappedResponse, dateFrom, dateTo, nextYear string, bounds roundBounds) {
	// Monthly activity (1..12)
	var monthRows []MonthlyStat
	r.Database.Raw(`
		WITH dedup_scores AS (
			SELECT DISTINCT ON (root_id) root_id, crew_total
			FROM scores
			WHERE root_id BETWEEN ? AND ?
			ORDER BY root_id, id DESC
		)
		SELECT
			EXTRACT(MONTH FROM r.date)::int AS month,
			COUNT(r.round_id)::int AS rounds,
			COALESCE(ROUND(AVG(s.crew_total) FILTER (WHERE s.crew_total > 0)), 0)::int AS avg_crew,
			COALESCE(MAX(s.crew_total), 0)::int AS peak
		FROM roots r
		LEFT JOIN dedup_scores s ON s.root_id = r.round_id
		WHERE r.date BETWEEN ? AND ?
		GROUP BY month
		ORDER BY month;
	`, bounds.MinID, bounds.MaxID, dateFrom, dateTo).Scan(&monthRows)

	monthMap := make(map[int]MonthlyStat, 12)
	for _, m := range monthRows {
		monthMap[m.Month] = m
	}
	resp.MonthlyActivity = make([]MonthlyStat, 0, 12)
	for m := 1; m <= 12; m++ {
		if v, ok := monthMap[m]; ok {
			resp.MonthlyActivity = append(resp.MonthlyActivity, v)
		} else {
			resp.MonthlyActivity = append(resp.MonthlyActivity, MonthlyStat{Month: m})
		}
	}

	// Hourly prime-time (2-hour buckets matching index page)
	var hourRows []HourlyStat
	r.Database.Raw(`
		WITH dedup_scores AS (
			SELECT DISTINCT ON (root_id) root_id, crew_total
			FROM scores
			WHERE root_id BETWEEN ? AND ?
			ORDER BY root_id, id DESC
		)
		SELECT
			(EXTRACT(HOUR FROM r.end_time::time)::int - (EXTRACT(HOUR FROM r.end_time::time)::int % 2))::int AS hour,
			COALESCE(ROUND(AVG(s.crew_total) FILTER (WHERE s.crew_total > 0)), 0)::int AS avg_crew,
			COUNT(r.round_id)::int AS rounds
		FROM roots r
		LEFT JOIN dedup_scores s ON s.root_id = r.round_id
		WHERE r.date BETWEEN ? AND ? AND r.end_time ~ '^\d{2}:\d{2}'
		GROUP BY hour
		ORDER BY hour;
	`, bounds.MinID, bounds.MaxID, dateFrom, dateTo).Scan(&hourRows)
	hourMap := make(map[int]HourlyStat, 12)
	for _, h := range hourRows {
		hourMap[h.Hour] = h
	}
	resp.HourlyActivity = make([]HourlyStat, 0, 12)
	for h := 0; h < 24; h += 2 {
		if v, ok := hourMap[h]; ok {
			resp.HourlyActivity = append(resp.HourlyActivity, v)
		} else {
			resp.HourlyActivity = append(resp.HourlyActivity, HourlyStat{Hour: h})
		}
	}

	// Servers
	var srvRows []NameCount
	r.Database.Raw(`
		SELECT server_address AS name, COUNT(*)::int AS count
		FROM roots
		WHERE date BETWEEN ? AND ?
		GROUP BY server_address
		ORDER BY count DESC;
	`, dateFrom, dateTo).Scan(&srvRows)
	for i := range srvRows {
		srvRows[i].Name = ServerDisplayName(srvRows[i].Name)
	}
	resp.Servers = srvRows

	// Top Maps (merging Snowy variants)
	var rawMaps []NameCount
	r.Database.Raw(`
		SELECT map AS name, COUNT(*)::int AS count
		FROM roots
		WHERE date BETWEEN ? AND ?
		GROUP BY map;
	`, dateFrom, dateTo).Scan(&rawMaps)
	mapAgg := make(map[string]int)
	for _, rm := range rawMaps {
		mapAgg[NormalizeMapName(rm.Name)] += rm.Count
	}
	mapsList := make([]NameCount, 0, len(mapAgg))
	for name, cnt := range mapAgg {
		mapsList = append(mapsList, NameCount{Name: name, Count: cnt})
	}
	resp.TopMaps = sortNameCountsDesc(mapsList, 10)

	// Top Modes
	r.Database.Raw(`
		SELECT COALESCE(NULLIF(mode, ''), 'Неизвестно') AS name, COUNT(*)::int AS count
		FROM roots
		WHERE date BETWEEN ? AND ?
		GROUP BY name
		ORDER BY count DESC
		LIMIT 10;
	`, dateFrom, dateTo).Scan(&resp.TopModes)

	// Chronicles
	r.Database.Raw(`
		SELECT to_char(date, 'YYYY-MM-DD') AS date, event, priority
		FROM chronicles
		WHERE deleted_at IS NULL AND date >= ? AND date < ?
		ORDER BY date ASC;
	`, dateFrom, nextYear).Scan(&resp.Chronicles)
}

// HeatmapPhraseSample holds a Z=2 last phrase sample at a map tile for hotspot enrichment.
type HeatmapPhraseSample struct {
	ID      int32
	X       int
	Y       int
	RoundID int32
	Author  string
	Phrase  string
}

func isInformativeHeatmapRole(role string) bool {
	role = strings.TrimSpace(role)
	if role == "" {
		return false
	}
	low := strings.ToLower(role)
	return low != "mode" && low != "default" && low != "unknown"
}

func isSecOrCommandRole(role string) bool {
	dept := ClassifyDepartment(strings.TrimSpace(role))
	return dept == "СБ" || dept == "Командование"
}

const (
	empAnomalyMaxSharePct  = 70.0
	empAnomalyMinZoneCount = 5
)

// BuildHotspotZones clusters heat points into top spatially separated hotspot zones using 2D NMS.
func BuildHotspotZones(pts []HeatPoint, total int, antagPts []HeatPoint, phrases []HeatmapPhraseSample) []HotspotZone {
	return buildHotspotZones(pts, total, antagPts, phrases, 0, 0)
}

// BuildEMPHotspotZones clusters EMP points while excluding anomalous dominant clusters
// (such as singularity EMP emitters) whose zone share exceeds empAnomalyMaxSharePct.
func BuildEMPHotspotZones(pts []HeatPoint, total int) []HotspotZone {
	return buildHotspotZones(pts, total, nil, nil, empAnomalyMaxSharePct, empAnomalyMinZoneCount)
}

func buildHotspotZones(pts []HeatPoint, total int, antagPts []HeatPoint, phrases []HeatmapPhraseSample, maxSharePct float64, minAnomalyCount int) []HotspotZone {
	if len(pts) == 0 || total <= 0 {
		return []HotspotZone{}
	}

	const (
		zoneRadius       = 6
		zoneRadiusSq     = zoneRadius * zoneRadius
		peakSearchRadius = 4
		peakRadiusSq     = peakSearchRadius * peakSearchRadius
		minSepSq         = 16 * 16
		maxZones         = 5
	)

	var grid [256][256]int
	var antagGrid [256][256]int
	ptByCoord := make(map[int]HeatPoint, len(pts))
	for _, p := range pts {
		if p.X < 1 || p.X > 255 || p.Y < 1 || p.Y > 255 || p.Count <= 0 {
			continue
		}
		grid[p.X][p.Y] += p.Count
		key := (p.X << 8) | p.Y
		if existing, ok := ptByCoord[key]; ok {
			existing.Count += p.Count
			if p.MaxRange > existing.MaxRange {
				existing.MaxRange = p.MaxRange
			}
			if existing.TopRole == "" && p.TopRole != "" {
				existing.TopRole = p.TopRole
			}
			ptByCoord[key] = existing
		} else {
			ptByCoord[key] = p
		}
	}
	for _, ap := range antagPts {
		if ap.X < 1 || ap.X > 255 || ap.Y < 1 || ap.Y > 255 || ap.Count <= 0 {
			continue
		}
		antagGrid[ap.X][ap.Y] += ap.Count
	}

	type candZone struct {
		x, y    int
		zoneSum int
		peak    int
	}
	cands := make([]candZone, 0, len(ptByCoord))
	for key, p := range ptByCoord {
		cx, cy := key>>8, key&0xff
		sum := 0
		x0, x1 := cx-zoneRadius, cx+zoneRadius
		if x0 < 1 {
			x0 = 1
		}
		if x1 > 255 {
			x1 = 255
		}
		y0, y1 := cy-zoneRadius, cy+zoneRadius
		if y0 < 1 {
			y0 = 1
		}
		if y1 > 255 {
			y1 = 255
		}
		for tx := x0; tx <= x1; tx++ {
			dx := tx - cx
			for ty := y0; ty <= y1; ty++ {
				dy := ty - cy
				if dx*dx+dy*dy <= zoneRadiusSq {
					sum += grid[tx][ty]
				}
			}
		}
		if sum > 0 {
			cands = append(cands, candZone{x: cx, y: cy, zoneSum: sum, peak: p.Count})
		}
	}

	sort.Slice(cands, func(i, j int) bool {
		if cands[i].zoneSum != cands[j].zoneSum {
			return cands[i].zoneSum > cands[j].zoneSum
		}
		if cands[i].peak != cands[j].peak {
			return cands[i].peak > cands[j].peak
		}
		if cands[i].x != cands[j].x {
			return cands[i].x < cands[j].x
		}
		return cands[i].y < cands[j].y
	})

	chosen := make([]HotspotZone, 0, maxZones)
	excluded := make([][2]int, 0, 2)
	for _, cand := range cands {
		if len(chosen) >= maxZones {
			break
		}

		// Re-center onto the strongest single tile within peakSearchRadius
		px, py := cand.x, cand.y
		bestPeak := grid[px][py]
		bestDist := 0
		rx0, rx1 := cand.x-peakSearchRadius, cand.x+peakSearchRadius
		if rx0 < 1 {
			rx0 = 1
		}
		if rx1 > 255 {
			rx1 = 255
		}
		ry0, ry1 := cand.y-peakSearchRadius, cand.y+peakSearchRadius
		if ry0 < 1 {
			ry0 = 1
		}
		if ry1 > 255 {
			ry1 = 255
		}
		for tx := rx0; tx <= rx1; tx++ {
			dx := tx - cand.x
			for ty := ry0; ty <= ry1; ty++ {
				dy := ty - cand.y
				d2 := dx*dx + dy*dy
				if d2 > peakRadiusSq {
					continue
				}
				v := grid[tx][ty]
				if v > bestPeak || (v == bestPeak && (d2 < bestDist || (d2 == bestDist && (tx < px || (tx == px && ty < py))))) {
					bestPeak = v
					bestDist = d2
					px, py = tx, ty
				}
			}
		}

		tooClose := false
		for _, prev := range chosen {
			dx := px - prev.X
			dy := py - prev.Y
			if dx*dx+dy*dy < minSepSq {
				tooClose = true
				break
			}
		}
		if !tooClose {
			for _, ex := range excluded {
				dx := px - ex[0]
				dy := py - ex[1]
				if dx*dx+dy*dy < minSepSq {
					tooClose = true
					break
				}
			}
		}
		if tooClose {
			continue
		}

		zoneCount := 0
		antagSum := 0
		maxRange := 0
		roleWeights := make(map[string]int)
		zx0, zx1 := px-zoneRadius, px+zoneRadius
		if zx0 < 1 {
			zx0 = 1
		}
		if zx1 > 255 {
			zx1 = 255
		}
		zy0, zy1 := py-zoneRadius, py+zoneRadius
		if zy0 < 1 {
			zy0 = 1
		}
		if zy1 > 255 {
			zy1 = 255
		}
		for tx := zx0; tx <= zx1; tx++ {
			dx := tx - px
			for ty := zy0; ty <= zy1; ty++ {
				dy := ty - py
				if dx*dx+dy*dy > zoneRadiusSq {
					continue
				}
				cnt := grid[tx][ty]
				if cnt <= 0 {
					continue
				}
				zoneCount += cnt
				antagSum += antagGrid[tx][ty]
				if pt, ok := ptByCoord[(tx<<8)|ty]; ok {
					if pt.TopRole != "" {
						roleWeights[pt.TopRole] += cnt
					}
					if pt.MaxRange > maxRange {
						maxRange = pt.MaxRange
					}
				}
			}
		}
		if zoneCount <= 0 {
			continue
		}

		sharePct := roundPct(zoneCount, total)
		if maxSharePct > 0 && zoneCount >= minAnomalyCount && sharePct > maxSharePct {
			excluded = append(excluded, [2]int{px, py})
			continue
		}

		topRole := ""
		topRoleWeight := 0
		for role, w := range roleWeights {
			if w > topRoleWeight || (w == topRoleWeight && role < topRole) {
				topRole = role
				topRoleWeight = w
			}
		}

		antagPct := 0
		if len(antagPts) > 0 && antagSum > 0 {
			antagPct = int(math.Round(float64(antagSum) * 100.0 / float64(zoneCount)))
			if antagPct > 100 {
				antagPct = 100
			}
		}

		var samplePhrase, sampleAuthor string
		var sampleRound, sampleID int32
		bestPhraseDist := zoneRadiusSq + 1
		for _, ph := range phrases {
			dx := ph.X - px
			dy := ph.Y - py
			d2 := dx*dx + dy*dy
			if d2 <= zoneRadiusSq && d2 < bestPhraseDist {
				bestPhraseDist = d2
				samplePhrase = TruncateRunes(CleanText(ph.Phrase), 90)
				sampleAuthor = CleanText(ph.Author)
				sampleRound, sampleID = ph.RoundID, ph.ID
			}
		}

		chosen = append(chosen, HotspotZone{
			Rank:         len(chosen) + 1,
			X:            px,
			Y:            py,
			ZoneCount:    zoneCount,
			PeakCount:    bestPeak,
			SharePct:     sharePct,
			TopRole:      topRole,
			AntagPct:     antagPct,
			MaxRange:     maxRange,
			SourceID:     sampleID,
			SamplePhrase: samplePhrase,
			SampleAuthor: sampleAuthor,
			SampleRound:  sampleRound,
		})
	}

	// Re-centering onto the strongest tile can change final zone totals, so sort before ranking.
	sort.Slice(chosen, func(i, j int) bool {
		if chosen[i].ZoneCount != chosen[j].ZoneCount {
			return chosen[i].ZoneCount > chosen[j].ZoneCount
		}
		if chosen[i].PeakCount != chosen[j].PeakCount {
			return chosen[i].PeakCount > chosen[j].PeakCount
		}
		if chosen[i].X != chosen[j].X {
			return chosen[i].X < chosen[j].X
		}
		return chosen[i].Y < chosen[j].Y
	})

	effectiveTotal := total
	if len(excluded) > 0 {
		// minSep (16) - zoneRadius (6) = 10 > 9, so R=9 around excluded centers is disjoint from chosen zones.
		const (
			excludedTileRadius   = 9
			excludedTileRadiusSq = excludedTileRadius * excludedTileRadius
		)
		var excludedMask [256][256]bool
		excludedCount := 0
		for _, ex := range excluded {
			ex0, ex1 := ex[0]-excludedTileRadius, ex[0]+excludedTileRadius
			if ex0 < 1 {
				ex0 = 1
			}
			if ex1 > 255 {
				ex1 = 255
			}
			ey0, ey1 := ex[1]-excludedTileRadius, ex[1]+excludedTileRadius
			if ey0 < 1 {
				ey0 = 1
			}
			if ey1 > 255 {
				ey1 = 255
			}
			for tx := ex0; tx <= ex1; tx++ {
				dx := tx - ex[0]
				for ty := ey0; ty <= ey1; ty++ {
					dy := ty - ex[1]
					if dx*dx+dy*dy <= excludedTileRadiusSq && !excludedMask[tx][ty] {
						excludedMask[tx][ty] = true
						excludedCount += grid[tx][ty]
					}
				}
			}
		}
		effectiveTotal = total - excludedCount
	}

	for i := range chosen {
		chosen[i].Rank = i + 1
		if len(excluded) > 0 && effectiveTotal > 0 {
			sp := roundPct(chosen[i].ZoneCount, effectiveTotal)
			if sp > 100.0 {
				sp = 100.0
			}
			chosen[i].SharePct = sp
		}
	}

	return chosen
}

func fillServerHeatmap(resp *ServerWrappedResponse, dateFrom, dateTo string, bounds roundBounds, erroBundle *ErroYearBundle) {
	resp.Heatmap.MapName = "Box Station (Z=2)"

	supportedOrder := supportedStationMaps()
	type coordKey struct{ x, y int }
	type roleCountAcc struct {
		total       int
		antag       int
		sec         int
		byRole      map[string]int
		antagByRole map[string]int
		secByRole   map[string]int
	}
	type expAcc struct {
		total    int
		heavy    int
		maxRange int
	}
	type mapAcc struct {
		totalRounds int
		nukedRounds int
		validRounds map[int32]struct{}
		deaths      map[coordKey]*roleCountAcc
		exps        map[coordKey]*expAcc
		emps        map[coordKey]int
		deathEvents []RoundTileEvent
		expEvents   []RoundTileEvent
		empEvents   []RoundTileEvent
		phrases     []HeatmapPhraseSample
	}
	accByMap := make(map[string]*mapAcc, len(supportedOrder))
	for _, m := range supportedOrder {
		accByMap[m] = &mapAcc{
			validRounds: make(map[int32]struct{}),
			deaths:      make(map[coordKey]*roleCountAcc),
			exps:        make(map[coordKey]*expAcc),
			emps:        make(map[coordKey]int),
		}
	}

	// Per-map total rounds, round IDs, & nuked rounds for exact shift-level safety probabilities
	var mapRoundRows []struct {
		RoundID int32
		MapName string
		Nuked   int
	}
	r.Database.Raw(`
		WITH dedup_scores AS (
			SELECT DISTINCT ON (root_id) root_id, nuked
			FROM scores
			WHERE root_id BETWEEN ? AND ?
			ORDER BY root_id, id DESC
		)
		SELECT r.round_id,
		       r.map AS map_name,
		       COALESCE(s.nuked, 0)::int AS nuked
		FROM roots r
		LEFT JOIN dedup_scores s ON s.root_id = r.round_id
		WHERE r.date BETWEEN ? AND ?
		  AND (r.map LIKE 'Box Station%' OR r.map LIKE 'Gamma Station%' OR r.map LIKE 'Falcon Station%' OR r.map LIKE 'Prometheus Station%');
	`, bounds.MinID, bounds.MaxID, dateFrom, dateTo).Scan(&mapRoundRows)
	totalSupportedRounds := 0
	for _, mr := range mapRoundRows {
		if acc, ok := accByMap[NormalizeMapName(mr.MapName)]; ok {
			acc.validRounds[mr.RoundID] = struct{}{}
			acc.totalRounds++
			if mr.Nuked > 0 {
				acc.nukedRounds++
			}
			totalSupportedRounds++
		}
	}

	deathMinutesByRound := make(map[int32][]int)
	type deathTimeKey struct {
		rootID int32
		vicKey string
		tod    string
	}
	seenDeathTime := make(map[deathTimeKey]struct{})
	roundsWithUnparsedDeaths := make(map[int32]struct{})
	expMinutesByRound := make(map[int32][]int)
	empMinutes := make([]int, 0, 512)

	var deathRows []struct {
		MapName     string
		RootID      int32
		X           int
		Y           int
		Role        string
		IsAntag     int
		TimeOfDeath string
		MindName    string
		SpecialRole string
		MobType     string
		RawName     string
	}
	r.Database.Raw(`
		SELECT r.map AS map_name, d.root_id, d.death_x AS x, d.death_y AS y,
		       COALESCE(d.assigned_role, '') AS role,
		       CASE WHEN d.special_role <> '' OR d.assigned_role = 'MODE' THEN 1 ELSE 0 END AS is_antag,
		       COALESCE(d.time_of_death, '') AS time_of_death,
		       COALESCE(d.mind_name, '') AS mind_name,
		       COALESCE(d.special_role, '') AS special_role,
		       COALESCE(d.mob_type, '') AS mob_type,
		       COALESCE(d.name, '') AS raw_name
		FROM deaths d
		JOIN roots r ON r.round_id = d.root_id
		WHERE r.date BETWEEN ? AND ?
		  AND d.root_id BETWEEN ? AND ?
		  AND (r.map LIKE 'Box Station%' OR r.map LIKE 'Gamma Station%' OR r.map LIKE 'Falcon Station%' OR r.map LIKE 'Prometheus Station%')
		  AND d.death_z = 2
		  AND d.death_x BETWEEN 1 AND 255
		  AND d.death_y BETWEEN 1 AND 255;
	`, dateFrom, dateTo, bounds.MinID, bounds.MaxID).Scan(&deathRows)
	for _, row := range deathRows {
		acc, ok := accByMap[NormalizeMapName(row.MapName)]
		if !ok {
			continue
		}
		k := coordKey{row.X, row.Y}
		cell := acc.deaths[k]
		if cell == nil {
			cell = &roleCountAcc{
				byRole:      make(map[string]int, 2),
				antagByRole: make(map[string]int, 1),
				secByRole:   make(map[string]int, 1),
			}
			acc.deaths[k] = cell
		}
		cell.total++
		cell.antag += row.IsAntag
		role := strings.TrimSpace(row.Role)
		if isSecOrCommandRole(role) {
			cell.sec++
			if isInformativeHeatmapRole(role) {
				cell.secByRole[role]++
			}
		}
		if row.IsAntag == 1 && isInformativeHeatmapRole(role) {
			cell.antagByRole[role]++
		}
		if isInformativeHeatmapRole(role) {
			cell.byRole[role]++
		}
		acc.deathEvents = append(acc.deathEvents, RoundTileEvent{
			RoundID: row.RootID,
			X:       row.X,
			Y:       row.Y,
			Radius:  0,
		})
		lowMind := CanonicalKey(row.MindName)
		lowSpec := strings.ToLower(row.SpecialRole)
		lowMob := strings.ToLower(row.MobType)
		lowRaw := strings.ToLower(row.RawName)
		isZombieOrDrone := strings.Contains(lowSpec, "zombie") ||
			strings.Contains(lowMob, "zombie") ||
			strings.Contains(lowRaw, "zombie") ||
			strings.Contains(lowMob, "/drone/") ||
			strings.HasPrefix(lowMind, "maintenance drone") ||
			strings.HasPrefix(lowMind, "syndicate drone")
		if isZombieOrDrone {
			continue
		}
		if lowMind != "" && lowMind != "unknown" {
			dk := deathTimeKey{row.RootID, lowMind, strings.TrimSpace(row.TimeOfDeath)}
			if _, dup := seenDeathTime[dk]; dup {
				continue
			}
			seenDeathTime[dk] = struct{}{}
		}
		if mins, ok := ParseElapsedShiftMinute(row.TimeOfDeath); ok && mins >= 1 {
			deathMinutesByRound[row.RootID] = append(deathMinutesByRound[row.RootID], mins)
		} else {
			roundsWithUnparsedDeaths[row.RootID] = struct{}{}
		}
	}

	var phraseRows []struct {
		ID      int32
		MapName string
		X       int
		Y       int
		RoundID int32
		Author  string
		Phrase  string
	}
	r.Database.Raw(`
		SELECT d.id, r.map AS map_name, d.death_x AS x, d.death_y AS y,
		       d.root_id AS round_id, d.mind_name AS author, d.last_phrase AS phrase
		FROM deaths d
		JOIN roots r ON r.round_id = d.root_id
		WHERE r.date BETWEEN ? AND ?
		  AND d.root_id BETWEEN ? AND ?
		  AND (r.map LIKE 'Box Station%' OR r.map LIKE 'Gamma Station%' OR r.map LIKE 'Falcon Station%' OR r.map LIKE 'Prometheus Station%')
		  AND d.death_z = 2
		  AND d.death_x BETWEEN 1 AND 255
		  AND d.death_y BETWEEN 1 AND 255
		  AND char_length(d.last_phrase) BETWEEN 8 AND 110
		  AND d.mind_name <> ''
		  AND lower(d.mind_name) <> 'unknown'
		ORDER BY md5(d.id::text)
		LIMIT 400;
	`, dateFrom, dateTo, bounds.MinID, bounds.MaxID).Scan(&phraseRows)
	for _, row := range phraseRows {
		if acc, ok := accByMap[NormalizeMapName(row.MapName)]; ok {
			acc.phrases = append(acc.phrases, HeatmapPhraseSample{
				ID:      row.ID,
				X:       row.X,
				Y:       row.Y,
				RoundID: row.RoundID,
				Author:  row.Author,
				Phrase:  row.Phrase,
			})
		}
	}

	var expRows []struct {
		MapName      string
		RootID       int32
		X            int
		Y            int
		DevRange     int
		HeavyRange   int
		LightRange   int
		OccurredTime string
	}
	r.Database.Raw(`
		SELECT r.map AS map_name, e.root_id, e.epicenter_x AS x, e.epicenter_y AS y,
		       e.devastation_range AS dev_range,
		       e.heavy_impact_range AS heavy_range,
		       e.light_impact_range AS light_range,
		       COALESCE(e.occurred_time, '') AS occurred_time
		FROM explosions e
		JOIN roots r ON r.round_id = e.root_id
		WHERE r.date BETWEEN ? AND ?
		  AND e.root_id BETWEEN ? AND ?
		  AND (r.map LIKE 'Box Station%' OR r.map LIKE 'Gamma Station%' OR r.map LIKE 'Falcon Station%' OR r.map LIKE 'Prometheus Station%')
		  AND e.epicenter_z = 2
		  AND e.epicenter_x BETWEEN 1 AND 255
		  AND e.epicenter_y BETWEEN 1 AND 255;
	`, dateFrom, dateTo, bounds.MinID, bounds.MaxID).Scan(&expRows)
	for _, row := range expRows {
		acc, ok := accByMap[NormalizeMapName(row.MapName)]
		if !ok {
			continue
		}
		k := coordKey{row.X, row.Y}
		cell := acc.exps[k]
		if cell == nil {
			cell = &expAcc{}
			acc.exps[k] = cell
		}
		cell.total++
		if row.DevRange >= 1 || row.HeavyRange >= 3 {
			cell.heavy++
		}
		maxR := row.LightRange
		if row.HeavyRange > maxR {
			maxR = row.HeavyRange
		}
		if row.DevRange > maxR {
			maxR = row.DevRange
		}
		if maxR > cell.maxRange {
			cell.maxRange = maxR
		}
		acc.expEvents = append(acc.expEvents, RoundTileEvent{
			RoundID: row.RootID,
			X:       row.X,
			Y:       row.Y,
			Radius:  clampEffectiveExplosionRadius(row.DevRange, row.HeavyRange, row.LightRange),
		})
		if mins, ok := ParseElapsedShiftMinute(row.OccurredTime); ok {
			expMinutesByRound[row.RootID] = append(expMinutesByRound[row.RootID], mins)
		}
	}

	var empRows []struct {
		MapName      string
		RootID       int32
		X            int
		Y            int
		HeavyRange   int
		LightRange   int
		OccurredTime string
	}
	r.Database.Raw(`
		SELECT r.map AS map_name, e.root_id, e.epicenter_x AS x, e.epicenter_y AS y,
		       e.heavy_impact_range AS heavy_range,
		       e.light_impact_range AS light_range,
		       COALESCE(e.occurred_time, '') AS occurred_time
		FROM emp_explosions e
		JOIN roots r ON r.round_id = e.root_id
		WHERE r.date BETWEEN ? AND ?
		  AND e.root_id BETWEEN ? AND ?
		  AND (r.map LIKE 'Box Station%' OR r.map LIKE 'Gamma Station%' OR r.map LIKE 'Falcon Station%' OR r.map LIKE 'Prometheus Station%')
		  AND e.epicenter_z = 2
		  AND e.epicenter_x BETWEEN 1 AND 255
		  AND e.epicenter_y BETWEEN 1 AND 255;
	`, dateFrom, dateTo, bounds.MinID, bounds.MaxID).Scan(&empRows)
	for _, row := range empRows {
		if acc, ok := accByMap[NormalizeMapName(row.MapName)]; ok {
			acc.emps[coordKey{row.X, row.Y}]++
			acc.empEvents = append(acc.empEvents, RoundTileEvent{
				RoundID: row.RootID,
				X:       row.X,
				Y:       row.Y,
				Radius:  clampEffectiveEMPRadius(row.HeavyRange, row.LightRange),
			})
			if mins, ok := ParseElapsedShiftMinute(row.OccurredTime); ok {
				empMinutes = append(empMinutes, mins)
			}
		}
	}

	sortHeatPointsDesc := func(pts []HeatPoint) {
		sort.Slice(pts, func(i, j int) bool {
			if pts[i].Count == pts[j].Count {
				if pts[i].X == pts[j].X {
					return pts[i].Y < pts[j].Y
				}
				return pts[i].X < pts[j].X
			}
			return pts[i].Count > pts[j].Count
		})
	}

	dominantRole := func(byRole map[string]int) string {
		best := ""
		bestCnt := 0
		for role, cnt := range byRole {
			if cnt > bestCnt || (cnt == bestCnt && role < best) {
				best = role
				bestCnt = cnt
			}
		}
		return best
	}

	toPoints := func(m map[coordKey]int) ([]HeatPoint, int) {
		pts := make([]HeatPoint, 0, len(m))
		total := 0
		for k, cnt := range m {
			pts = append(pts, HeatPoint{X: k.x, Y: k.y, Count: cnt})
			total += cnt
		}
		sortHeatPointsDesc(pts)
		return pts, total
	}

	labelHotspots := func(zones []HotspotZone, mapKey string, erroCoords []ErroCoordLabel, mask *StationMask) []HotspotZone {
		for i := range zones {
			zones[i].AreaName = ResolveZoneLabel(mapKey, zones[i].X, zones[i].Y, erroCoords, mask)
		}
		return zones
	}

	resp.Heatmap.Maps = make([]MapHeatLayer, 0, len(supportedOrder))
	for _, normMap := range supportedOrder {
		acc := accByMap[normMap]

		dPts := make([]HeatPoint, 0, len(acc.deaths))
		antagPts := make([]HeatPoint, 0, len(acc.deaths)/3+1)
		secPts := make([]HeatPoint, 0, len(acc.deaths)/3+1)
		dTot, antagTot, secTot := 0, 0, 0
		for k, cell := range acc.deaths {
			topRole := dominantRole(cell.byRole)
			if cell.total > 0 {
				dPts = append(dPts, HeatPoint{X: k.x, Y: k.y, Count: cell.total, TopRole: topRole})
				dTot += cell.total
			}
			if cell.antag > 0 {
				antagPts = append(antagPts, HeatPoint{X: k.x, Y: k.y, Count: cell.antag, TopRole: dominantRole(cell.antagByRole)})
				antagTot += cell.antag
			}
			if cell.sec > 0 {
				secPts = append(secPts, HeatPoint{X: k.x, Y: k.y, Count: cell.sec, TopRole: dominantRole(cell.secByRole)})
				secTot += cell.sec
			}
		}
		sortHeatPointsDesc(dPts)
		sortHeatPointsDesc(antagPts)
		sortHeatPointsDesc(secPts)

		exPts := make([]HeatPoint, 0, len(acc.exps))
		heavyExPts := make([]HeatPoint, 0, len(acc.exps)/2+1)
		exTot, heavyExTot := 0, 0
		for k, cell := range acc.exps {
			if cell.total > 0 {
				exPts = append(exPts, HeatPoint{X: k.x, Y: k.y, Count: cell.total, MaxRange: cell.maxRange})
				exTot += cell.total
			}
			if cell.heavy > 0 {
				heavyExPts = append(heavyExPts, HeatPoint{X: k.x, Y: k.y, Count: cell.heavy, MaxRange: cell.maxRange})
				heavyExTot += cell.heavy
			}
		}
		sortHeatPointsDesc(exPts)
		sortHeatPointsDesc(heavyExPts)

		emPts, emTot := toPoints(acc.emps)

		if normMap != "Box Station" && dTot+exTot+emTot == 0 {
			continue
		}
		key, title, imgURL := StationMapImage(normMap)
		mask := LoadStationMask(key)
		var erroRooms []ErroRoomAgg
		var erroCoords []ErroCoordLabel
		if erroBundle != nil {
			erroRooms = erroBundle.MapRooms[normMap]
			erroCoords = erroBundle.MapRoomCoords[normMap]
		}

		deathHS := labelHotspots(BuildHotspotZones(dPts, dTot, antagPts, acc.phrases), key, erroCoords, mask)
		antagHS := labelHotspots(BuildHotspotZones(antagPts, antagTot, nil, acc.phrases), key, erroCoords, mask)
		secHS := labelHotspots(BuildHotspotZones(secPts, secTot, nil, acc.phrases), key, erroCoords, mask)
		expHS := labelHotspots(BuildHotspotZones(exPts, exTot, nil, nil), key, erroCoords, mask)
		heavyHS := labelHotspots(BuildHotspotZones(heavyExPts, heavyExTot, nil, nil), key, erroCoords, mask)
		empHS := labelHotspots(BuildEMPHotspotZones(emPts, emTot), key, erroCoords, mask)

		var deadliestHS *HotspotZone
		if len(deathHS) > 0 {
			deadliestHS = &deathHS[0]
		}
		safetyProf := BuildMapSafetyProfile(
			key, mask,
			acc.totalRounds, acc.nukedRounds,
			acc.deathEvents, acc.expEvents, acc.empEvents,
			deadliestHS,
			erroRooms, erroCoords,
			acc.validRounds,
		)

		layer := MapHeatLayer{
			MapKey:               key,
			Title:                title,
			ImageURL:             imgURL,
			TotalDeaths:          dTot,
			TotalAntagDeaths:     antagTot,
			TotalSecDeaths:       secTot,
			TotalExplodes:        exTot,
			TotalHeavyExplodes:   heavyExTot,
			TotalEMPs:            emTot,
			DeathPoints:          dPts,
			AntagDeathPoints:     antagPts,
			SecDeathPoints:       secPts,
			ExplosionPoints:      exPts,
			HeavyExplosionPoints: heavyExPts,
			EMPPoints:            emPts,
			DeathHotspots:        deathHS,
			AntagHotspots:        antagHS,
			SecHotspots:          secHS,
			ExplosionHotspots:    expHS,
			HeavyExpHotspots:     heavyHS,
			EMPHotspots:          empHS,
			Safety:               safetyProf,
		}
		if len(dPts) > 0 {
			layer.DeadliestTile = dPts[0]
		}
		resp.Heatmap.Maps = append(resp.Heatmap.Maps, layer)

		if normMap == "Box Station" {
			resp.Heatmap.TotalBoxDeaths = dTot
			resp.Heatmap.TotalBoxExplodes = exTot
			resp.Heatmap.TotalBoxEMPs = emTot
			resp.Heatmap.DeadliestTile = layer.DeadliestTile
			resp.Heatmap.DeathPoints = dPts
			resp.Heatmap.ExplosionPoints = exPts
			resp.Heatmap.EMPPoints = emPts
		}
	}

	timelineRounds := totalSupportedRounds
	if timelineRounds <= 0 {
		timelineRounds = resp.Overview.TotalRounds
	}
	unparsedOnly := 0
	for rid := range roundsWithUnparsedDeaths {
		if len(deathMinutesByRound[rid]) == 0 {
			unparsedOnly++
		}
	}
	if unparsedOnly > 0 && timelineRounds > unparsedOnly {
		timelineRounds -= unparsedOnly
	}
	resp.Heatmap.ShiftTimeline = BuildShiftHazardProfile(timelineRounds, deathMinutesByRound, expMinutesByRound, empMinutes)
}

func fillServerAntagMeta(resp *ServerWrappedResponse, dateFrom, dateTo string, bounds roundBounds) {
	teamFactions := TeamAntagFactions()

	// Total rounds that had at least one antagonist faction/role
	r.Database.Raw(`
		SELECT COUNT(DISTINCT f.root_id)::int
		FROM factions f
		JOIN roots r ON r.round_id = f.root_id
		WHERE r.date BETWEEN ? AND ?
		  AND f.root_id BETWEEN ? AND ?
		  AND f.faction_name NOT IN ?;
	`, dateFrom, dateTo, bounds.MinID, bounds.MaxID, NonAntagFactions()).Scan(&resp.AntagMeta.TotalAntagRounds)

	// Team Factions winrates
	var rawFactions []struct {
		Name  string
		Count int
		Wins  int
	}
	r.Database.Raw(`
		SELECT f.faction_name AS name, COUNT(*)::int AS count, COALESCE(SUM(CASE WHEN f.victory = 1 THEN 1 ELSE 0 END), 0)::int AS wins
		FROM factions f
		JOIN roots r ON r.round_id = f.root_id
		WHERE r.date BETWEEN ? AND ?
		  AND f.root_id BETWEEN ? AND ?
		  AND f.faction_name IN ?
		GROUP BY f.faction_name
		ORDER BY count DESC;
	`, dateFrom, dateTo, bounds.MinID, bounds.MaxID, teamFactions).Scan(&rawFactions)

	for _, rf := range rawFactions {
		resp.AntagMeta.TeamFactions = append(resp.AntagMeta.TeamFactions, AntagStat{
			Name:    NormalizeFactionDisplayName(rf.Name),
			Count:   rf.Count,
			Wins:    rf.Wins,
			Winrate: roundPct(rf.Wins, rf.Count),
		})
	}

	soloRoles := ScoredSoloRoles()
	// Solo Roles winrates (accounting for Shadowlings faction victory rule)
	var rawSolo []struct {
		Name  string
		Count int
		Wins  int
	}
	r.Database.Raw(`
		SELECT rl.role_name AS name,
		       COUNT(*)::int AS count,
		       COALESCE(SUM(CASE WHEN (CASE WHEN f.faction_name = 'Shadowlings' THEN f.victory ELSE rl.victory END) = 1 THEN 1 ELSE 0 END), 0)::int AS wins
		FROM roles rl
		JOIN factions f ON f.id = rl.owner_id
		JOIN roots r ON r.round_id = f.root_id
		WHERE r.date BETWEEN ? AND ?
		  AND f.root_id BETWEEN ? AND ?
		  AND rl.role_name IN ?
		GROUP BY rl.role_name
		ORDER BY count DESC;
	`, dateFrom, dateTo, bounds.MinID, bounds.MaxID, soloRoles).Scan(&rawSolo)

	for _, rs := range rawSolo {
		resp.AntagMeta.SoloRoles = append(resp.AntagMeta.SoloRoles, AntagStat{
			Name:    rs.Name,
			Count:   rs.Count,
			Wins:    rs.Wins,
			Winrate: roundPct(rs.Wins, rs.Count),
		})
	}

	// Top Uplink Purchases (per-role-round winrate)
	var uplinkRows []struct {
		Name      string
		Count     int
		Wins      int
		TotalCost int
	}
	r.Database.Raw(`
		SELECT bundlename AS name,
		       COUNT(*)::int AS count,
		       COALESCE(SUM(win), 0)::int AS wins,
		       COALESCE(SUM(total_cost), 0)::int AS total_cost
		FROM (
			SELECT DISTINCT ON (f.root_id, rl.id, up.bundlename)
				up.bundlename,
				(CASE WHEN f.faction_name IN ? THEN (CASE WHEN f.victory = 1 THEN 1 ELSE 0 END)
				      ELSE (CASE WHEN rl.victory = 1 THEN 1 ELSE 0 END) END) AS win,
				SUM(up.cost) OVER (PARTITION BY f.root_id, rl.id, up.bundlename) AS total_cost
			FROM uplink_purchases up
			JOIN uplink_infos ui ON ui.id = up.uplink_info_id
			JOIN roles rl ON rl.id = ui.role_id
			JOIN factions f ON f.id = rl.owner_id
			JOIN roots r ON r.round_id = f.root_id
			WHERE r.date BETWEEN ? AND ?
			  AND f.root_id BETWEEN ? AND ?
			  AND f.faction_name NOT IN ?
			  AND up.bundlename <> ''
			ORDER BY f.root_id, rl.id, up.bundlename, up.id
		) t
		GROUP BY bundlename
		ORDER BY count DESC
		LIMIT 10;
	`, teamFactions, dateFrom, dateTo, bounds.MinID, bounds.MaxID, NonAntagFactions()).Scan(&uplinkRows)
	for _, u := range uplinkRows {
		resp.AntagMeta.TopUplinkItems = append(resp.AntagMeta.TopUplinkItems, PurchaseStat{
			Name:      CleanText(u.Name),
			Count:     u.Count,
			Wins:      u.Wins,
			Winrate:   roundPct(u.Wins, u.Count),
			TotalCost: u.TotalCost,
		})
	}

	// Top Changeling Powers (deduplicated per role-round)
	var lingRows []struct {
		Name      string
		Count     int
		Wins      int
		TotalCost int
	}
	r.Database.Raw(`
		SELECT power_name AS name,
		       COUNT(*)::int AS count,
		       COALESCE(SUM(win), 0)::int AS wins,
		       COALESCE(SUM(total_cost), 0)::int AS total_cost
		FROM (
			SELECT DISTINCT ON (f.root_id, rl.id, cp.power_name)
				cp.power_name,
				CASE WHEN rl.victory = 1 THEN 1 ELSE 0 END AS win,
				SUM(cp.cost) OVER (PARTITION BY f.root_id, rl.id, cp.power_name) AS total_cost
			FROM changeling_purchases cp
			JOIN changeling_infos ci ON ci.id = cp.changeling_info_id
			JOIN roles rl ON rl.id = ci.role_id
			JOIN factions f ON f.id = rl.owner_id
			JOIN roots r ON r.round_id = f.root_id
			WHERE r.date BETWEEN ? AND ? AND f.root_id BETWEEN ? AND ? AND f.faction_name NOT IN ? AND cp.power_name <> ''
			ORDER BY f.root_id, rl.id, cp.power_name, cp.id
		) t
		GROUP BY power_name
		ORDER BY count DESC
		LIMIT 6;
	`, dateFrom, dateTo, bounds.MinID, bounds.MaxID, NonAntagFactions()).Scan(&lingRows)
	for _, l := range lingRows {
		resp.AntagMeta.TopLingPowers = append(resp.AntagMeta.TopLingPowers, PurchaseStat{
			Name:      CleanText(l.Name),
			Count:     l.Count,
			Wins:      l.Wins,
			Winrate:   roundPct(l.Wins, l.Count),
			TotalCost: l.TotalCost,
		})
	}

	// Top Wizard Spells (deduplicated per role-round)
	var wizRows []struct {
		Name      string
		Count     int
		Wins      int
		TotalCost int
	}
	r.Database.Raw(`
		SELECT power_name AS name,
		       COUNT(*)::int AS count,
		       COALESCE(SUM(win), 0)::int AS wins,
		       COALESCE(SUM(total_cost), 0)::int AS total_cost
		FROM (
			SELECT DISTINCT ON (f.root_id, rl.id, wp.power_name)
				wp.power_name,
				CASE WHEN rl.victory = 1 THEN 1 ELSE 0 END AS win,
				SUM(wp.cost) OVER (PARTITION BY f.root_id, rl.id, wp.power_name) AS total_cost
			FROM wizard_purchases wp
			JOIN wizard_infos wi ON wi.id = wp.wizard_info_id
			JOIN roles rl ON rl.id = wi.role_id
			JOIN factions f ON f.id = rl.owner_id
			JOIN roots r ON r.round_id = f.root_id
			WHERE r.date BETWEEN ? AND ? AND f.root_id BETWEEN ? AND ? AND f.faction_name NOT IN ? AND wp.power_name <> ''
			ORDER BY f.root_id, rl.id, wp.power_name, wp.id
		) t
		GROUP BY power_name
		ORDER BY count DESC
		LIMIT 6;
	`, dateFrom, dateTo, bounds.MinID, bounds.MaxID, NonAntagFactions()).Scan(&wizRows)
	for _, w := range wizRows {
		resp.AntagMeta.TopWizardSpells = append(resp.AntagMeta.TopWizardSpells, PurchaseStat{
			Name:      CleanText(w.Name),
			Count:     w.Count,
			Wins:      w.Wins,
			Winrate:   roundPct(w.Wins, w.Count),
			TotalCost: w.TotalCost,
		})
	}

	// Cult summary (note exact table name: ritename_by_counts)
	var cultAgg struct {
		Rounds             int
		RunesDrawn         int
		AnomaliesDestroyed int
		Convert            int
		Sacrifice          int
		Freesacrifice      int
		Narsie             int
		Banana             int
		BananaOre          int
		Emp                int
		Talisman           int
		Soulstone          int
		Constructshell     int
		CultPortal         int
		CreateSword        int
		RaiseTorture       int
		GiveForcearmor     int
		Clownconversion    int
		Mortem             int
		Cruciatu           int
		Progressus         int
		Fames              int
		Telum              int
		Metallum           int
		Partum             int
		Salutis            int
		Spiritus           int
		Arsus              int
		Chaos              int
		Rabidus            int
		Obscurum           int
		Lux                int
		Lucrum             int
		Turbam             int
	}
	r.Database.Raw(`
		WITH dedup_ci AS (
			SELECT DISTINCT ON (ci.factions_id) ci.id, ci.runes_on_station, ci.anomalies_destroyed
			FROM cult_infos ci
			JOIN factions f ON f.id = ci.factions_id
			JOIN roots r ON r.round_id = f.root_id
			WHERE r.date BETWEEN ? AND ?
			  AND f.root_id BETWEEN ? AND ?
			ORDER BY ci.factions_id, ci.id DESC
		),
		dedup_rbc AS (
			SELECT DISTINCT ON (cult_info_id) *
			FROM ritename_by_counts
			ORDER BY cult_info_id, id DESC
		),
		dedup_asp AS (
			SELECT DISTINCT ON (cult_info_id) *
			FROM aspects
			ORDER BY cult_info_id, id DESC
		)
		SELECT
			COUNT(ci.id)::int AS rounds,
			COALESCE(SUM(ci.runes_on_station), 0)::int AS runes_drawn,
			COALESCE(SUM(ci.anomalies_destroyed), 0)::int AS anomalies_destroyed,
			COALESCE(SUM(rbc.convert), 0)::int AS convert,
			COALESCE(SUM(rbc.sacrifice), 0)::int AS sacrifice,
			COALESCE(SUM(rbc.freesacrifice), 0)::int AS freesacrifice,
			COALESCE(SUM(rbc.narsie), 0)::int AS narsie,
			COALESCE(SUM(rbc.banana), 0)::int AS banana,
			COALESCE(SUM(rbc.banana_ore), 0)::int AS banana_ore,
			COALESCE(SUM(rbc.emp), 0)::int AS emp,
			COALESCE(SUM(rbc.talisman), 0)::int AS talisman,
			COALESCE(SUM(rbc.soulstone), 0)::int AS soulstone,
			COALESCE(SUM(rbc.constructshell), 0)::int AS constructshell,
			COALESCE(SUM(rbc.cult_portal), 0)::int AS cult_portal,
			COALESCE(SUM(rbc.create_sword), 0)::int AS create_sword,
			COALESCE(SUM(rbc.raise_torture), 0)::int AS raise_torture,
			COALESCE(SUM(rbc.give_forcearmor), 0)::int AS give_forcearmor,
			COALESCE(SUM(rbc.clownconversion), 0)::int AS clownconversion,
			COALESCE(SUM(asp.mortem), 0)::int AS mortem,
			COALESCE(SUM(asp.cruciatu), 0)::int AS cruciatu,
			COALESCE(SUM(asp.progressus), 0)::int AS progressus,
			COALESCE(SUM(asp.fames), 0)::int AS fames,
			COALESCE(SUM(asp.telum), 0)::int AS telum,
			COALESCE(SUM(asp.metallum), 0)::int AS metallum,
			COALESCE(SUM(asp.partum), 0)::int AS partum,
			COALESCE(SUM(asp.salutis), 0)::int AS salutis,
			COALESCE(SUM(asp.spiritus), 0)::int AS spiritus,
			COALESCE(SUM(asp.arsus), 0)::int AS arsus,
			COALESCE(SUM(asp.chaos), 0)::int AS chaos,
			COALESCE(SUM(asp.rabidus), 0)::int AS rabidus,
			COALESCE(SUM(asp.obscurum), 0)::int AS obscurum,
			COALESCE(SUM(asp.lux), 0)::int AS lux,
			COALESCE(SUM(asp.lucrum), 0)::int AS lucrum,
			COALESCE(SUM(asp.turbam), 0)::int AS turbam
		FROM dedup_ci ci
		LEFT JOIN dedup_rbc rbc ON rbc.cult_info_id = ci.id
		LEFT JOIN dedup_asp asp ON asp.cult_info_id = ci.id;
	`, dateFrom, dateTo, bounds.MinID, bounds.MaxID).Scan(&cultAgg)

	resp.ChaosEconomy.NarsieCount = cultAgg.Narsie
	resp.AntagMeta.Cult.Rounds = cultAgg.Rounds
	resp.AntagMeta.Cult.RunesDrawn = cultAgg.RunesDrawn
	resp.AntagMeta.Cult.Converted = cultAgg.Convert
	resp.AntagMeta.Cult.Sacrificed = cultAgg.Sacrifice + cultAgg.Freesacrifice
	resp.AntagMeta.Cult.NarsieSummons = cultAgg.Narsie
	resp.AntagMeta.Cult.BananaRituals = cultAgg.Banana + cultAgg.BananaOre
	resp.AntagMeta.Cult.AnomaliesDestroyed = cultAgg.AnomaliesDestroyed

	rites := []NameCount{
		{Name: "Обращение", Count: cultAgg.Convert},
		{Name: "Жертвоприношение", Count: cultAgg.Sacrifice + cultAgg.Freesacrifice},
		{Name: "Создание Меча", Count: cultAgg.CreateSword},
		{Name: "Призыв Талисмана", Count: cultAgg.Talisman},
		{Name: "Призыв Камня Душ", Count: cultAgg.Soulstone},
		{Name: "Силовая Аура", Count: cultAgg.GiveForcearmor},
		{Name: "Призыв Оболочки", Count: cultAgg.Constructshell},
		{Name: "Призыв Портала", Count: cultAgg.CultPortal},
		{Name: "Воскрешение", Count: cultAgg.RaiseTorture},
		{Name: "Призыв Нар-Си", Count: cultAgg.Narsie},
		{Name: "ЭМИ", Count: cultAgg.Emp},
		{Name: "Клоунконверсия", Count: cultAgg.Clownconversion},
		{Name: "Банановые ритуалы", Count: cultAgg.Banana + cultAgg.BananaOre},
	}
	resp.AntagMeta.Cult.TopRites = sortNameCountsDesc(filterPositiveCounts(rites), 6)

	aspects := []NameCount{
		{Name: "Mortem", Count: cultAgg.Mortem},
		{Name: "Cruciatu", Count: cultAgg.Cruciatu},
		{Name: "Progressus", Count: cultAgg.Progressus},
		{Name: "Fames", Count: cultAgg.Fames},
		{Name: "Telum", Count: cultAgg.Telum},
		{Name: "Metallum", Count: cultAgg.Metallum},
		{Name: "Partum", Count: cultAgg.Partum},
		{Name: "Salutis", Count: cultAgg.Salutis},
		{Name: "Spiritus", Count: cultAgg.Spiritus},
		{Name: "Arsus", Count: cultAgg.Arsus},
		{Name: "Chaos", Count: cultAgg.Chaos},
		{Name: "Rabidus", Count: cultAgg.Rabidus},
		{Name: "Obscurum", Count: cultAgg.Obscurum},
		{Name: "Lux", Count: cultAgg.Lux},
		{Name: "Lucrum", Count: cultAgg.Lucrum},
		{Name: "Turbam", Count: cultAgg.Turbam},
	}
	resp.AntagMeta.Cult.TopAspects = sortNameCountsDesc(filterPositiveCounts(aspects), 5)

	// Steal targets popularity & success rate + Ian's meat count
	var stealRows []struct {
		ExplanationText string
		Completed       string
	}
	r.Database.Raw(`
		WITH yr_roles AS MATERIALIZED (
			SELECT rl.id
			FROM roles rl
			JOIN factions f ON f.id = rl.owner_id
			JOIN roots r ON r.round_id = f.root_id
			WHERE r.date BETWEEN ? AND ?
			  AND f.root_id BETWEEN ? AND ?
			  AND f.faction_name NOT IN ?
		)
		SELECT ro.explanation_text, ro.completed
		FROM role_objectives ro
		JOIN yr_roles rl ON rl.id = ro.owner_id
		WHERE ro.type ILIKE '%steal%'
		  AND ro.explanation_text <> '';
	`, dateFrom, dateTo, bounds.MinID, bounds.MaxID, NonAntagFactions()).Scan(&stealRows)

	stealMap := make(map[string]*StealTargetStat)
	for _, sr := range stealRows {
		label := TranslateStealTarget(sr.ExplanationText)
		if label == "" {
			continue
		}
		st, ok := stealMap[label]
		if !ok {
			st = &StealTargetStat{Name: label}
			stealMap[label] = st
		}
		st.Attempts++
		okWin := isObjectiveSuccess(sr.Completed)
		if okWin {
			st.Successes++
			if label == "Кусок мяса корги Яна" {
				resp.AntagMeta.IanMeatCount++
			}
		}
	}
	stealList := make([]StealTargetStat, 0, len(stealMap))
	for _, st := range stealMap {
		st.SuccessRate = roundPct(st.Successes, st.Attempts)
		stealList = append(stealList, *st)
	}
	sort.Slice(stealList, func(i, j int) bool {
		if stealList[i].Attempts == stealList[j].Attempts {
			return stealList[i].SuccessRate > stealList[j].SuccessRate
		}
		return stealList[i].Attempts > stealList[j].Attempts
	})
	if len(stealList) > 8 {
		stealList = stealList[:8]
	}
	resp.AntagMeta.TopStealTargets = stealList
}

func fillServerDemocracy(resp *ServerWrappedResponse, dateFrom, dateTo string, bounds roundBounds) {
	// Transfer votes ("Конец смены")
	var tr struct {
		Total    int
		EndVote  int
		Continue int
	}
	r.Database.Raw(`
		SELECT COUNT(*)::int AS total,
		       COUNT(*) FILTER (WHERE v.winner = 'Конец смены')::int AS end_vote,
		       COUNT(*) FILTER (WHERE v.winner = 'Продолжить играть')::int AS continue
		FROM votes v
		JOIN roots r ON r.round_id = v.root_id
		WHERE r.date BETWEEN ? AND ?
		  AND v.root_id BETWEEN ? AND ?
		  AND v.name = 'Конец смены';
	`, dateFrom, dateTo, bounds.MinID, bounds.MaxID).Scan(&tr)
	resp.Democracy.TransferTotal = tr.Total
	resp.Democracy.TransferEnd = tr.EndVote
	resp.Democracy.TransferContinue = tr.Continue
	resp.Democracy.TransferContinuePct = roundPct(tr.Continue, tr.EndVote+tr.Continue)

	// Mode votes
	r.Database.Raw(`
		SELECT v.winner AS name, COUNT(*)::int AS count
		FROM votes v
		JOIN roots r ON r.round_id = v.root_id
		WHERE r.date BETWEEN ? AND ?
		  AND v.root_id BETWEEN ? AND ?
		  AND lower(v.name) IN ('режим игры', 'режим')
		  AND v.winner <> ''
		GROUP BY v.winner
		ORDER BY count DESC
		LIMIT 8;
	`, dateFrom, dateTo, bounds.MinID, bounds.MaxID).Scan(&resp.Democracy.ModeVotes)

	// Custom polls
	var pollRows []struct {
		RoundID     int32
		Date        string
		Name        string
		Winner      string
		TotalVoters int
	}
	r.Database.Raw(`
		SELECT v.root_id AS round_id, r.date::text AS date, v.name, v.winner, v.total_voters
		FROM votes v
		JOIN roots r ON r.round_id = v.root_id
		WHERE r.date BETWEEN ? AND ?
		  AND v.root_id BETWEEN ? AND ?
		  AND v.name NOT IN ('Конец смены', 'Режим Игры', 'режим', 'Рестарт')
		  AND v.winner <> ''
		ORDER BY v.total_voters DESC, v.root_id DESC
		LIMIT 8;
	`, dateFrom, dateTo, bounds.MinID, bounds.MaxID).Scan(&pollRows)
	for _, pr := range pollRows {
		q := CleanText(pr.Name)
		if q == "Заголовок пользовательского голосования" {
			q = "Кастомный опрос админа"
		}
		resp.Democracy.CustomPolls = append(resp.Democracy.CustomPolls, CustomPollItem{
			RoundID:     pr.RoundID,
			Date:        trimDate(pr.Date),
			Question:    q,
			Winner:      CleanText(pr.Winner),
			TotalVoters: pr.TotalVoters,
		})
	}

	// Player ratings across 5 categories
	ratingLabels := map[string]string{
		"roleplay_rating": "Ролеплей",
		"generic_rating":  "Общая оценка",
		"mode_rating":     "Режим",
		"map_rating":      "Карта",
		"admin_rating":    "Администрация",
	}
	ratingOrder := []string{"roleplay_rating", "generic_rating", "mode_rating", "map_rating", "admin_rating"}
	var rawRatings []struct {
		Key    string
		Avg    float64
		Rounds int
	}
	r.Database.Raw(`
		WITH dedup_ratings AS (
			SELECT DISTINCT ON (ra.root_id) ra.id, ra.root_id
			FROM ratings ra
			JOIN roots r ON r.round_id = ra.root_id
			WHERE r.date BETWEEN ? AND ?
			  AND ra.root_id BETWEEN ? AND ?
			ORDER BY ra.root_id, ra.id DESC
		)
		SELECT rv.key,
		       ROUND(AVG(rv.value)::numeric, 2)::float8 AS avg,
		       COUNT(DISTINCT ra.root_id)::int AS rounds
		FROM rating_values rv
		JOIN dedup_ratings ra ON ra.id = rv.rating_id
		WHERE rv.key IN ('roleplay_rating', 'generic_rating', 'mode_rating', 'map_rating', 'admin_rating')
		GROUP BY rv.key;
	`, dateFrom, dateTo, bounds.MinID, bounds.MaxID).Scan(&rawRatings)
	rMap := make(map[string]RatingStat, len(rawRatings))
	for _, rr := range rawRatings {
		rMap[rr.Key] = RatingStat{
			Key:    rr.Key,
			Name:   ratingLabels[rr.Key],
			Avg:    rr.Avg,
			Rounds: rr.Rounds,
		}
	}
	for _, k := range ratingOrder {
		if st, ok := rMap[k]; ok {
			resp.Democracy.Ratings = append(resp.Democracy.Ratings, st)
		}
	}

	// Best & worst rated modes (min 5 rated rounds)
	var modeRatings []ModeRatingStat
	r.Database.Raw(`
		WITH dedup_ratings AS (
			SELECT DISTINCT ON (ra.root_id) ra.id, ra.root_id
			FROM ratings ra
			JOIN roots r ON r.round_id = ra.root_id
			WHERE r.date BETWEEN ? AND ?
			  AND ra.root_id BETWEEN ? AND ?
			ORDER BY ra.root_id, ra.id DESC
		)
		SELECT r.mode,
		       ROUND(AVG(rv.value)::numeric, 2)::float8 AS avg,
		       COUNT(DISTINCT ra.root_id)::int AS rounds
		FROM dedup_ratings ra
		JOIN rating_values rv ON rv.rating_id = ra.id AND rv.key = 'generic_rating'
		JOIN roots r ON r.round_id = ra.root_id
		WHERE r.mode <> ''
		GROUP BY r.mode
		HAVING COUNT(DISTINCT ra.root_id) >= 5
		ORDER BY avg DESC, rounds DESC;
	`, dateFrom, dateTo, bounds.MinID, bounds.MaxID).Scan(&modeRatings)

	if len(modeRatings) > 0 {
		bestLimit := 4
		if len(modeRatings) < bestLimit {
			bestLimit = len(modeRatings)
		}
		resp.Democracy.BestRatedModes = append(resp.Democracy.BestRatedModes, modeRatings[:bestLimit]...)

		rem := len(modeRatings) - bestLimit
		if rem > 0 {
			worstCount := min(3, rem)
			for i := 0; i < worstCount; i++ {
				resp.Democracy.WorstRatedModes = append(resp.Democracy.WorstRatedModes, modeRatings[len(modeRatings)-1-i])
			}
		}
	}

	// Top rated rounds (averaged across rating categories, requiring >=3 categories & >=20 crew with fallback)
	var topRounds []struct {
		RoundID   int32
		Date      string
		Mode      string
		Map       string
		Val       float64
		Cats      int
		CrewTotal int
	}
	r.Database.Raw(`
		WITH dedup_scores AS (
			SELECT DISTINCT ON (root_id) root_id, crew_total
			FROM scores
			WHERE root_id BETWEEN ? AND ?
			ORDER BY root_id, id DESC
		),
		dedup_ratings AS (
			SELECT DISTINCT ON (ra.root_id) ra.id, ra.root_id
			FROM ratings ra
			JOIN roots r ON r.round_id = ra.root_id
			WHERE r.date BETWEEN ? AND ?
			  AND ra.root_id BETWEEN ? AND ?
			ORDER BY ra.root_id, ra.id DESC
		)
		SELECT r.round_id, r.date::text AS date, r.mode, r.map,
		       ROUND(AVG(rv.value)::numeric, 2)::float8 AS val,
		       COUNT(DISTINCT rv.key)::int AS cats,
		       COALESCE(s.crew_total, 0)::int AS crew_total
		FROM dedup_ratings ra
		JOIN rating_values rv ON rv.rating_id = ra.id
		  AND rv.key IN ('roleplay_rating', 'generic_rating', 'mode_rating', 'map_rating', 'admin_rating')
		JOIN roots r ON r.round_id = ra.root_id
		LEFT JOIN dedup_scores s ON s.root_id = r.round_id
		GROUP BY r.round_id, r.date, r.mode, r.map, s.crew_total
		HAVING COUNT(DISTINCT rv.key) >= 3 AND COALESCE(s.crew_total, 0) >= 20
		ORDER BY val DESC, cats DESC, crew_total DESC, r.round_id DESC
		LIMIT 4;
	`, bounds.MinID, bounds.MaxID, dateFrom, dateTo, bounds.MinID, bounds.MaxID).Scan(&topRounds)
	if len(topRounds) == 0 {
		r.Database.Raw(`
			WITH dedup_scores AS (
				SELECT DISTINCT ON (root_id) root_id, crew_total
				FROM scores
				WHERE root_id BETWEEN ? AND ?
				ORDER BY root_id, id DESC
			),
			dedup_ratings AS (
				SELECT DISTINCT ON (ra.root_id) ra.id, ra.root_id
				FROM ratings ra
				JOIN roots r ON r.round_id = ra.root_id
				WHERE r.date BETWEEN ? AND ?
				  AND ra.root_id BETWEEN ? AND ?
				ORDER BY ra.root_id, ra.id DESC
			)
			SELECT r.round_id, r.date::text AS date, r.mode, r.map,
			       ROUND(AVG(rv.value)::numeric, 2)::float8 AS val,
			       COUNT(DISTINCT rv.key)::int AS cats,
			       COALESCE(s.crew_total, 0)::int AS crew_total
			FROM dedup_ratings ra
			JOIN rating_values rv ON rv.rating_id = ra.id
			  AND rv.key IN ('roleplay_rating', 'generic_rating', 'mode_rating', 'map_rating', 'admin_rating')
			JOIN roots r ON r.round_id = ra.root_id
			LEFT JOIN dedup_scores s ON s.root_id = r.round_id
			GROUP BY r.round_id, r.date, r.mode, r.map, s.crew_total
			ORDER BY val DESC, cats DESC, crew_total DESC, r.round_id DESC
			LIMIT 4;
		`, bounds.MinID, bounds.MaxID, dateFrom, dateTo, bounds.MinID, bounds.MaxID).Scan(&topRounds)
	}
	for _, tr := range topRounds {
		resp.Democracy.TopRatedRounds = append(resp.Democracy.TopRatedRounds, RecordRound{
			RoundID: tr.RoundID,
			Date:    trimDate(tr.Date),
			Value:   tr.Val,
			Label:   fmt.Sprintf("%.2f / 5", tr.Val),
			SubText: fmt.Sprintf("%s · %s (%d чел.)", NormalizeMapName(tr.Map), tr.Mode, tr.CrewTotal),
		})
	}

	if resp.Democracy.ModeVotes == nil {
		resp.Democracy.ModeVotes = []NameCount{}
	}
	if resp.Democracy.CustomPolls == nil {
		resp.Democracy.CustomPolls = []CustomPollItem{}
	}
	if resp.Democracy.Ratings == nil {
		resp.Democracy.Ratings = []RatingStat{}
	}
	if resp.Democracy.BestRatedModes == nil {
		resp.Democracy.BestRatedModes = []ModeRatingStat{}
	}
	if resp.Democracy.WorstRatedModes == nil {
		resp.Democracy.WorstRatedModes = []ModeRatingStat{}
	}
	if resp.Democracy.TopRatedRounds == nil {
		resp.Democracy.TopRatedRounds = []RecordRound{}
	}
}

func mergeCanonicalNameCounts(rows []NameCount, filterMobs bool, limit int) []NameCount {
	type acc struct {
		display string
		count   int
	}
	byKey := make(map[string]*acc, len(rows))
	for _, row := range rows {
		clean := CleanText(row.Name)
		if clean == "" {
			continue
		}
		if filterMobs && isStationMobOrJunk(clean) {
			continue
		}
		key := CanonicalKey(clean)
		if a, ok := byKey[key]; ok {
			a.count += row.Count
		} else {
			byKey[key] = &acc{display: clean, count: row.Count}
		}
	}
	out := make([]NameCount, 0, len(byKey))
	for _, a := range byKey {
		out = append(out, NameCount{Name: a.display, Count: a.count})
	}
	return sortNameCountsDesc(out, limit)
}

func fillServerHallOfFame(resp *ServerWrappedResponse, year int, dateFrom, dateTo string, bounds roundBounds) {
	crewPos := CrewPositions()

	// Top 5 active crew characters (deduplicated per round, canonicalized)
	var workRows []NameCount
	r.Database.Raw(`
		SELECT MAX(name) AS name, COUNT(*)::int AS count
		FROM (
			SELECT DISTINCT ON (m.root_id, replace(replace(lower(btrim(m.name)), '&#39;', ''''), '&#34;', '"'))
				replace(replace(lower(btrim(m.name)), '&#39;', ''''), '&#34;', '"') AS ckey,
				btrim(m.name) AS name
			FROM manifest_entries m
			JOIN roots r ON r.round_id = m.root_id
			WHERE r.date BETWEEN ? AND ?
			  AND m.root_id BETWEEN ? AND ?
			  AND m.assigned_role IN ?
			  AND btrim(m.name) <> ''
			  AND lower(m.name) NOT LIKE 'maintenance drone%'
			  AND lower(m.name) NOT LIKE 'syndicate drone%'
			ORDER BY m.root_id, replace(replace(lower(btrim(m.name)), '&#39;', ''''), '&#34;', '"'), m.id
		) t
		GROUP BY ckey
		ORDER BY count DESC, name
		LIMIT 200;
	`, dateFrom, dateTo, bounds.MinID, bounds.MaxID, crewPos).Scan(&workRows)
	resp.HallOfFame.TopWorkaholics = mergeCanonicalNameCounts(workRows, true, 5)

	// Top 5 most killed characters (exclude mobs)
	var victimRows []NameCount
	r.Database.Raw(`
		SELECT MAX(mind_name) AS name, COUNT(*)::int AS count
		FROM (
			SELECT DISTINCT ON (d.root_id, replace(replace(lower(btrim(d.mind_name)), '&#39;', ''''), '&#34;', '"'), d.time_of_death)
				replace(replace(lower(btrim(d.mind_name)), '&#39;', ''''), '&#34;', '"') AS ckey,
				btrim(d.mind_name) AS mind_name
			FROM deaths d
			JOIN roots r ON r.round_id = d.root_id
			WHERE r.date BETWEEN ? AND ?
			  AND d.root_id BETWEEN ? AND ?
			  AND btrim(d.mind_name) <> ''
			  AND lower(btrim(d.mind_name)) <> 'unknown'
			ORDER BY d.root_id, replace(replace(lower(btrim(d.mind_name)), '&#39;', ''''), '&#34;', '"'), d.time_of_death, d.id
		) t
		GROUP BY ckey
		ORDER BY count DESC, name
		LIMIT 200;
	`, dateFrom, dateTo, bounds.MinID, bounds.MaxID).Scan(&victimRows)
	resp.HallOfFame.TopVictims = mergeCanonicalNameCounts(victimRows, true, 5)

	// Top 5 deadliest killers (exclude self-kills and station mobs)
	var killerRows []NameCount
	r.Database.Raw(`
		SELECT MAX(last_attacker_name) AS name, COUNT(*)::int AS count
		FROM (
			SELECT DISTINCT ON (d.root_id, replace(replace(lower(btrim(d.mind_name)), '&#39;', ''''), '&#34;', '"'), d.time_of_death)
				replace(replace(lower(btrim(d.last_attacker_name)), '&#39;', ''''), '&#34;', '"') AS ckey,
				btrim(d.last_attacker_name) AS last_attacker_name
			FROM deaths d
			JOIN roots r ON r.round_id = d.root_id
			WHERE r.date BETWEEN ? AND ?
			  AND d.root_id BETWEEN ? AND ?
			  AND btrim(d.mind_name) <> ''
			  AND lower(btrim(d.mind_name)) <> 'unknown'
			  AND btrim(d.last_attacker_name) <> ''
			  AND lower(btrim(d.last_attacker_name)) <> 'unknown'
			  AND replace(replace(lower(btrim(d.last_attacker_name)), '&#39;', ''''), '&#34;', '"') <> replace(replace(lower(btrim(d.mind_name)), '&#39;', ''''), '&#34;', '"')
			ORDER BY d.root_id, replace(replace(lower(btrim(d.mind_name)), '&#39;', ''''), '&#34;', '"'), d.time_of_death, d.id
		) t
		GROUP BY ckey
		ORDER BY count DESC, name
		LIMIT 200;
	`, dateFrom, dateTo, bounds.MinID, bounds.MaxID).Scan(&killerRows)
	resp.HallOfFame.TopKillers = mergeCanonicalNameCounts(killerRows, true, 5)

	// Richest shift record (respect 2023-07-01 reset for <= 2023)
	richMinDate := richestMinDate(year, dateFrom)
	var richRow struct {
		RoundID     int32
		Date        string
		Richestname string
		Richestjob  string
		Richestkey  string
		Richestcash float64
	}
	r.Database.Raw(`
		WITH dedup_scores AS (
			SELECT DISTINCT ON (root_id) root_id, richestname, richestjob, richestkey, richestcash
			FROM scores
			WHERE root_id BETWEEN ? AND ?
			ORDER BY root_id, id DESC
		)
		SELECT r.round_id, r.date::text AS date, s.richestname, s.richestjob, s.richestkey, s.richestcash
		FROM roots r
		JOIN dedup_scores s ON s.root_id = r.round_id
		WHERE r.date BETWEEN ? AND ? AND s.richestcash > 0 AND (s.richestkey <> '' OR s.richestname <> '')
		ORDER BY s.richestcash DESC, r.round_id DESC
		LIMIT 1;
	`, bounds.MinID, bounds.MaxID, richMinDate, dateTo).Scan(&richRow)
	if richRow.RoundID > 0 {
		keyPart := ""
		if norm := NormalizeCkey(richRow.Richestkey); norm != "" {
			keyPart = " · " + norm
		}
		resp.HallOfFame.RichestShift = RecordRound{
			RoundID: richRow.RoundID,
			Date:    trimDate(richRow.Date),
			Value:   richRow.Richestcash,
			Label:   fmt.Sprintf("%.0f$", richRow.Richestcash),
			SubText: fmt.Sprintf("%s (%s)%s", CleanText(richRow.Richestname), richRow.Richestjob, keyPart),
		}
	}

	// Most damaged shift record
	var dmgRow struct {
		RoundID      int32
		Date         string
		Dmgestname   string
		Dmgestjob    string
		Dmgestkey    string
		Dmgestdamage int32
	}
	r.Database.Raw(`
		WITH dedup_scores AS (
			SELECT DISTINCT ON (root_id) root_id, dmgestname, dmgestjob, dmgestkey, dmgestdamage
			FROM scores
			WHERE root_id BETWEEN ? AND ?
			ORDER BY root_id, id DESC
		)
		SELECT r.round_id, r.date::text AS date, s.dmgestname, s.dmgestjob, s.dmgestkey, s.dmgestdamage
		FROM roots r
		JOIN dedup_scores s ON s.root_id = r.round_id
		WHERE r.date BETWEEN ? AND ? AND s.dmgestdamage > 0
		ORDER BY s.dmgestdamage DESC, r.round_id DESC
		LIMIT 1;
	`, bounds.MinID, bounds.MaxID, dateFrom, dateTo).Scan(&dmgRow)
	if dmgRow.RoundID > 0 {
		keyPart := ""
		if dmgRow.Dmgestkey != "" {
			keyPart = " · " + NormalizeCkey(dmgRow.Dmgestkey)
		}
		resp.HallOfFame.MostDamaged = RecordRound{
			RoundID: dmgRow.RoundID,
			Date:    trimDate(dmgRow.Date),
			Value:   float64(dmgRow.Dmgestdamage),
			Label:   fmt.Sprintf("%d урона", dmgRow.Dmgestdamage),
			SubText: fmt.Sprintf("%s (%s)%s", CleanText(dmgRow.Dmgestname), dmgRow.Dmgestjob, keyPart),
		}
	}

	// Species distribution (exclude empty species: silicons & cryo'd characters lack recorded species)
	var rawSpecies []NameCount
	r.Database.Raw(`
		SELECT species AS name, COUNT(*)::int AS count
		FROM (
			SELECT DISTINCT ON (m.root_id, replace(replace(lower(btrim(m.name)), '&#39;', ''''), '&#34;', '"')) m.species
			FROM manifest_entries m
			JOIN roots r ON r.round_id = m.root_id
			WHERE r.date BETWEEN ? AND ?
			  AND m.root_id BETWEEN ? AND ?
			  AND m.assigned_role IN ?
			  AND btrim(m.name) <> ''
			  AND lower(m.name) NOT LIKE 'maintenance drone%'
			  AND lower(m.name) NOT LIKE 'syndicate drone%'
			  AND m.species <> ''
			ORDER BY m.root_id, replace(replace(lower(btrim(m.name)), '&#39;', ''''), '&#34;', '"'), m.id
		) t
		GROUP BY name
		ORDER BY count DESC, name;
	`, dateFrom, dateTo, bounds.MinID, bounds.MaxID, crewPos).Scan(&rawSpecies)
	resp.HallOfFame.Species = rawSpecies

	// Departments distribution
	var roleCounts []NameCount
	r.Database.Raw(`
		SELECT assigned_role AS name, COUNT(*)::int AS count
		FROM (
			SELECT DISTINCT ON (m.root_id, replace(replace(lower(btrim(m.name)), '&#39;', ''''), '&#34;', '"')) m.assigned_role
			FROM manifest_entries m
			JOIN roots r ON r.round_id = m.root_id
			WHERE r.date BETWEEN ? AND ?
			  AND m.root_id BETWEEN ? AND ?
			  AND m.assigned_role IN ?
			  AND btrim(m.name) <> ''
			  AND lower(m.name) NOT LIKE 'maintenance drone%'
			  AND lower(m.name) NOT LIKE 'syndicate drone%'
			ORDER BY m.root_id, replace(replace(lower(btrim(m.name)), '&#39;', ''''), '&#34;', '"'), m.id
		) t
		GROUP BY assigned_role;
	`, dateFrom, dateTo, bounds.MinID, bounds.MaxID, crewPos).Scan(&roleCounts)
	deptMap := make(map[string]int)
	for _, rc := range roleCounts {
		deptMap[ClassifyDepartment(rc.Name)] += rc.Count
	}
	deptSlice := make([]NameCount, 0, len(deptMap))
	for k, v := range deptMap {
		deptSlice = append(deptSlice, NameCount{Name: k, Count: v})
	}
	resp.HallOfFame.Departments = sortNameCountsDesc(deptSlice, 0)

	// CentComm verdicts (scores.rating)
	r.Database.Raw(`
		WITH dedup_scores AS (
			SELECT DISTINCT ON (root_id) root_id, rating
			FROM scores
			WHERE root_id BETWEEN ? AND ?
			ORDER BY root_id, id DESC
		)
		SELECT s.rating AS name, COUNT(*)::int AS count
		FROM dedup_scores s
		JOIN roots r ON r.round_id = s.root_id
		WHERE r.date BETWEEN ? AND ?
		  AND s.rating <> ''
		GROUP BY s.rating
		ORDER BY count DESC
		LIMIT 8;
	`, bounds.MinID, bounds.MaxID, dateFrom, dateTo).Scan(&resp.HallOfFame.CentcommVerdicts)

	// Top Captains (scores.captain, deduplicated per round & canonical name)
	var capRows []NameCount
	r.Database.Raw(`
		WITH dedup_scores AS (
			SELECT DISTINCT ON (root_id) root_id, captain
			FROM scores
			WHERE root_id BETWEEN ? AND ?
			ORDER BY root_id, id DESC
		)
		SELECT MAX(cap) AS name, COUNT(*)::int AS count
		FROM (
			SELECT DISTINCT
				s.root_id,
				replace(replace(lower(btrim(cap)), '&#39;', ''''), '&#34;', '"') AS ckey,
				btrim(cap) AS cap
			FROM dedup_scores s
			JOIN roots r ON r.round_id = s.root_id,
			     unnest(s.captain) AS cap
			WHERE r.date BETWEEN ? AND ?
			  AND cardinality(s.captain) > 0
			  AND btrim(cap) <> ''
		) t
		GROUP BY ckey
		ORDER BY count DESC, name
		LIMIT 200;
	`, bounds.MinID, bounds.MaxID, dateFrom, dateTo).Scan(&capRows)
	resp.HallOfFame.TopCaptains = mergeCanonicalNameCounts(capRows, true, 5)

	// Deadliest jobs (intersected per (root_id, char_key) so death rate never exceeds 100%)
	var jobDeathRows []struct {
		Job    string
		Shifts int
		Deaths int
	}
	r.Database.Raw(`
		WITH sh AS (
			SELECT DISTINCT
				m.root_id,
				replace(replace(lower(btrim(m.name)), '&#39;', ''''), '&#34;', '"') AS char_key,
				m.assigned_role AS job
			FROM manifest_entries m
			JOIN roots r ON r.round_id = m.root_id
			WHERE r.date BETWEEN ? AND ?
			  AND m.root_id BETWEEN ? AND ?
			  AND m.assigned_role IN ?
			  AND m.assigned_role NOT IN ('AI', 'pAI')
			  AND btrim(m.name) <> ''
			  AND lower(m.name) NOT LIKE 'maintenance drone%'
			  AND lower(m.name) NOT LIKE 'syndicate drone%'
		),
		de AS (
			SELECT DISTINCT
				d.root_id,
				replace(replace(lower(btrim(d.mind_name)), '&#39;', ''''), '&#34;', '"') AS char_key
			FROM deaths d
			JOIN roots r ON r.round_id = d.root_id
			WHERE r.date BETWEEN ? AND ?
			  AND d.root_id BETWEEN ? AND ?
			  AND d.assigned_role IN ?
			  AND d.assigned_role NOT IN ('AI', 'pAI')
			  AND btrim(d.mind_name) <> ''
			  AND lower(btrim(d.mind_name)) <> 'unknown'
			  AND d.mob_type NOT ILIKE '%/drone/%'
			  AND lower(d.mind_name) NOT LIKE 'maintenance drone%'
			  AND lower(d.mind_name) NOT LIKE 'syndicate drone%'
		)
		SELECT sh.job,
		       COUNT(*)::int AS shifts,
		       COUNT(de.root_id)::int AS deaths
		FROM sh
		LEFT JOIN de ON de.root_id = sh.root_id AND de.char_key = sh.char_key
		GROUP BY sh.job;
	`, dateFrom, dateTo, bounds.MinID, bounds.MaxID, crewPos, dateFrom, dateTo, bounds.MinID, bounds.MaxID, crewPos).Scan(&jobDeathRows)

	buildJobStats := func(minShifts int, safestFirst bool, limit int) []JobDangerStat {
		out := make([]JobDangerStat, 0)
		for _, jr := range jobDeathRows {
			if jr.Shifts < minShifts {
				continue
			}
			dr := roundPct(jr.Deaths, jr.Shifts)
			sr := math.Round((100.0-dr)*10.0) / 10.0
			if sr < 0 {
				sr = 0
			}
			out = append(out, JobDangerStat{
				Job:          jr.Job,
				Department:   ClassifyDepartment(jr.Job),
				Shifts:       jr.Shifts,
				Deaths:       jr.Deaths,
				DeathRate:    dr,
				SurvivalRate: sr,
			})
		}
		sort.Slice(out, func(i, j int) bool {
			if out[i].DeathRate == out[j].DeathRate {
				return out[i].Shifts > out[j].Shifts
			}
			if safestFirst {
				return out[i].DeathRate < out[j].DeathRate
			}
			return out[i].DeathRate > out[j].DeathRate
		})
		if len(out) > limit {
			out = out[:limit]
		}
		return out
	}
	deadliest := buildJobStats(40, false, 8)
	if len(deadliest) < 5 {
		deadliest = buildJobStats(15, false, 8)
	}
	resp.HallOfFame.DeadliestJobs = deadliest

	safest := buildJobStats(40, true, 6)
	if len(safest) < 5 {
		safest = buildJobStats(15, true, 6)
	}
	resp.HallOfFame.SafestJobs = safest

	// Medals showcase
	var medalRows []struct {
		ID         int32
		RoundID    int32
		Date       string
		Title      string
		Recipient  string
		TargetName string
		ParentName string
		Reason     string
	}
	r.Database.Raw(`
		SELECT m.id, m.root_id AS round_id, r.date::text AS date, m.medal_name AS title,
		       m.key AS recipient, m.target_name, m.parent_name, m.reason
		FROM medals m
		JOIN roots r ON r.round_id = m.root_id
		WHERE r.date BETWEEN ? AND ?
		  AND m.root_id BETWEEN ? AND ?
		ORDER BY m.root_id DESC, m.id DESC;
	`, dateFrom, dateTo, bounds.MinID, bounds.MaxID).Scan(&medalRows)
	for _, md := range medalRows {
		resp.HallOfFame.Medals = append(resp.HallOfFame.Medals, MedalShowcaseItem{
			SourceID:   md.ID,
			RoundID:    md.RoundID,
			Date:       trimDate(md.Date),
			Title:      CleanText(md.Title),
			Recipient:  NormalizeCkey(md.Recipient),
			TargetName: CleanText(md.TargetName),
			ParentName: CleanText(md.ParentName),
			Reason:     CleanText(md.Reason),
		})
	}

	// Achievements showcase (spread deterministically across the whole year)
	var achRows []struct {
		ID        int32
		RoundID   int32
		Date      string
		Title     string
		Recipient string
		Name      string
		Desc      string
	}
	r.Database.Raw(`
		SELECT a.id, a.root_id AS round_id, r.date::text AS date, a.title, a.key AS recipient, a.name, a.desc
		FROM achievements a
		JOIN roots r ON r.round_id = a.root_id
		WHERE r.date BETWEEN ? AND ?
		  AND a.root_id BETWEEN ? AND ?
		ORDER BY a.root_id DESC, a.id DESC;
	`, dateFrom, dateTo, bounds.MinID, bounds.MaxID).Scan(&achRows)
	for _, ac := range achRows {
		resp.HallOfFame.Achievements = append(resp.HallOfFame.Achievements, MedalShowcaseItem{
			SourceID:   ac.ID,
			RoundID:    ac.RoundID,
			Date:       trimDate(ac.Date),
			Title:      CleanText(ac.Title),
			Recipient:  NormalizeCkey(ac.Recipient),
			TargetName: CleanText(ac.Name),
			Reason:     CleanText(ac.Desc),
		})
	}

	// Memorable last phrases (spread deterministically across the whole year)
	resp.HallOfFame.LastPhrases, resp.HallOfFame.TotalLastPhrases = lastWords(dateFrom, dateTo, bounds, nil)

	// Keep slices non-nil in JSON
	if resp.HallOfFame.Medals == nil {
		resp.HallOfFame.Medals = []MedalShowcaseItem{}
	}
	if resp.HallOfFame.Achievements == nil {
		resp.HallOfFame.Achievements = []MedalShowcaseItem{}
	}
	if resp.HallOfFame.LastPhrases == nil {
		resp.HallOfFame.LastPhrases = []QuoteItem{}
	}
	if resp.HallOfFame.CentcommVerdicts == nil {
		resp.HallOfFame.CentcommVerdicts = []NameCount{}
	}
	if resp.HallOfFame.TopCaptains == nil {
		resp.HallOfFame.TopCaptains = []NameCount{}
	}
	if resp.HallOfFame.DeadliestJobs == nil {
		resp.HallOfFame.DeadliestJobs = []JobDangerStat{}
	}
	if resp.HallOfFame.SafestJobs == nil {
		resp.HallOfFame.SafestJobs = []JobDangerStat{}
	}
	if resp.Chronicles == nil {
		resp.Chronicles = []ChronicleItem{}
	}
	if resp.AntagMeta.TopStealTargets == nil {
		resp.AntagMeta.TopStealTargets = []StealTargetStat{}
	}
}

type peerIntEntry struct {
	name   string
	val    int
	isChar bool
}

type peerFloatEntry struct {
	name   string
	val    float64
	tieVal int
	isChar bool
}

func buildRankedIntDist(entries []peerIntEntry, minVal, fallbackMinVal, minPeersForPrimary int) *RankedDist {
	filter := func(thresh int) []peerIntEntry {
		out := make([]peerIntEntry, 0, len(entries))
		for _, e := range entries {
			if e.val >= thresh {
				out = append(out, e)
			}
		}
		return out
	}
	filtered := filter(minVal)
	if len(filtered) < minPeersForPrimary && fallbackMinVal < minVal {
		filtered = filter(fallbackMinVal)
	}
	if len(filtered) == 0 {
		return nil
	}
	sort.Slice(filtered, func(i, j int) bool {
		if filtered[i].val == filtered[j].val {
			return filtered[i].name < filtered[j].name
		}
		return filtered[i].val > filtered[j].val
	})
	vals := make([]int, len(filtered))
	var sum int64
	for i, e := range filtered {
		vals[i] = e.val
		sum += int64(e.val)
	}
	podium, firstTied := buildPodium(
		len(filtered),
		func(i, j int) bool { return filtered[i].val == filtered[j].val },
		func(i, rank int) DistPodiumEntry {
			return DistPodiumEntry{Rank: rank, Name: filtered[i].name, IsChar: filtered[i].isChar, Val: filtered[i].val}
		},
	)
	return &RankedDist{
		ValuesDesc: vals,
		Mean:       math.Round((float64(sum)/float64(len(filtered)))*10) / 10,
		LeaderName: filtered[0].name,
		LeaderVal:  filtered[0].val,
		Podium:     podium,
		FirstTied:  firstTied,
	}
}

func buildRankedSignedIntDist(entries []peerIntEntry) *RankedDist {
	if len(entries) == 0 {
		return nil
	}
	sorted := append([]peerIntEntry(nil), entries...)
	sort.Slice(sorted, func(i, j int) bool {
		if sorted[i].val == sorted[j].val {
			return sorted[i].name < sorted[j].name
		}
		return sorted[i].val > sorted[j].val
	})
	if sorted[0].val <= 0 {
		return nil
	}
	vals := make([]int, len(sorted))
	var sum int64
	posCount := 0
	for i, e := range sorted {
		vals[i] = e.val
		sum += int64(e.val)
		if e.val > 0 {
			posCount++
		}
	}
	podium, firstTied := buildPodium(
		posCount,
		func(i, j int) bool { return sorted[i].val == sorted[j].val },
		func(i, rank int) DistPodiumEntry {
			return DistPodiumEntry{Rank: rank, Name: sorted[i].name, IsChar: sorted[i].isChar, Val: sorted[i].val}
		},
	)
	return &RankedDist{
		ValuesDesc: vals,
		Mean:       math.Round((float64(sum)/float64(len(sorted)))*10) / 10,
		LeaderName: sorted[0].name,
		LeaderVal:  sorted[0].val,
		Podium:     podium,
		FirstTied:  firstTied,
	}
}

func buildRankedFloatDist(entries []peerFloatEntry, minPeers int) *RankedFloatDist {
	if len(entries) < minPeers || len(entries) == 0 {
		return nil
	}
	qEntries := make([]peerFloatEntry, len(entries))
	for i, e := range entries {
		e.val = quantizeFloat(e.val)
		qEntries[i] = e
	}
	sort.Slice(qEntries, func(i, j int) bool {
		if qEntries[i].val == qEntries[j].val {
			if qEntries[i].tieVal == qEntries[j].tieVal {
				return qEntries[i].name < qEntries[j].name
			}
			return qEntries[i].tieVal > qEntries[j].tieVal
		}
		return qEntries[i].val > qEntries[j].val
	})
	vals := make([]float64, len(qEntries))
	tieVals := make([]int, len(qEntries))
	hasTie := false
	var sum float64
	for i, e := range qEntries {
		vals[i] = e.val
		tieVals[i] = e.tieVal
		if e.tieVal != 0 {
			hasTie = true
		}
		sum += e.val
	}
	podium, firstTied := buildPodium(
		len(qEntries),
		func(i, j int) bool {
			return qEntries[i].val == qEntries[j].val && qEntries[i].tieVal == qEntries[j].tieVal
		},
		func(i, rank int) DistPodiumEntry {
			return DistPodiumEntry{Rank: rank, Name: qEntries[i].name, IsChar: qEntries[i].isChar, FVal: qEntries[i].val, TieVal: qEntries[i].tieVal}
		},
	)
	dist := &RankedFloatDist{
		ValuesDesc: vals,
		Mean:       math.Round((sum/float64(len(qEntries)))*10) / 10,
		LeaderName: qEntries[0].name,
		LeaderVal:  qEntries[0].val,
		Podium:     podium,
		FirstTied:  firstTied,
	}
	if hasTie {
		dist.TieValsDesc = tieVals
	}
	return dist
}

// buildYearCharOwnerMap resolves canonical character keys active in the given year to their owning ckey
// using the exact same cross-table evidence and ResolveDiscoveredCharacters rules as DiscoverPlayerCharacters.
func buildYearCharOwnerMap(year int, crewPos []string, yearCrewChars map[string]struct{}) map[string]string {
	if len(yearCrewChars) == 0 {
		return nil
	}

	var obsRows []struct {
		RootID    int32
		RawName   string
		OwnerCkey string
		Src       string
	}
	r.Database.Raw(`
		SELECT f.root_id, rl.mind_name AS raw_name, regexp_replace(lower(rl.mind_ckey), '[^a-z0-9]', '', 'g') AS owner_ckey, 'role' AS src
		FROM roles rl
		JOIN factions f ON f.id = rl.owner_id
		WHERE rl.mind_ckey <> ''
		  AND rl.mind_name <> ''
		  AND rl.role_name NOT IN ?
		UNION ALL
		SELECT root_id, name AS raw_name, regexp_replace(lower(key), '[^a-z0-9]', '', 'g') AS owner_ckey, 'achievement' AS src
		FROM achievements
		WHERE key <> '' AND name <> ''
		UNION ALL
		SELECT root_id, target_name AS raw_name, regexp_replace(lower(key), '[^a-z0-9]', '', 'g') AS owner_ckey, 'medal' AS src
		FROM medals
		WHERE key <> '' AND target_name <> ''
		UNION ALL
		SELECT root_id, richestname AS raw_name, regexp_replace(lower(richestkey), '[^a-z0-9]', '', 'g') AS owner_ckey, 'score' AS src
		FROM scores
		WHERE richestkey <> '' AND richestname <> ''
		UNION ALL
		SELECT root_id, dmgestname AS raw_name, regexp_replace(lower(dmgestkey), '[^a-z0-9]', '', 'g') AS owner_ckey, 'score' AS src
		FROM scores
		WHERE dmgestkey <> '' AND dmgestname <> '';
	`, offStationAntagRoles).Scan(&obsRows)

	type parsedObs struct {
		rootID    int32
		charKey   string
		ownerCkey string
		src       string
	}
	parsed := make([]parsedObs, 0, len(obsRows))
	activeCkeys := make(map[string]struct{})
	for _, row := range obsRows {
		if row.OwnerCkey == "" {
			continue
		}
		clean := ExtractCharacterName(row.RawName)
		if clean == "" {
			continue
		}
		k := strings.ToLower(clean)
		parsed = append(parsed, parsedObs{
			rootID:    row.RootID,
			charKey:   k,
			ownerCkey: row.OwnerCkey,
			src:       row.Src,
		})
		if _, inYear := yearCrewChars[k]; inYear {
			activeCkeys[row.OwnerCkey] = struct{}{}
		}
	}
	if len(activeCkeys) == 0 {
		return nil
	}

	neededKeySet := make(map[string]struct{}, len(yearCrewChars))
	for _, obs := range parsed {
		if _, ok := activeCkeys[obs.ownerCkey]; ok {
			neededKeySet[obs.charKey] = struct{}{}
		}
	}
	neededKeys := make([]string, 0, len(neededKeySet))
	for k := range neededKeySet {
		neededKeys = append(neededKeys, k)
	}

	var manifestRows []struct {
		RootID  int32
		Yr      int
		CharKey string
		RawName string
	}
	neededVariants := BuildNameVariants(neededKeys)
	r.Database.Raw(`
		SELECT DISTINCT m.root_id,
		       EXTRACT(YEAR FROM r.date)::int AS yr,
		       replace(replace(lower(btrim(m.name)), '&#39;', ''''), '&#34;', '"') AS char_key,
		       m.name AS raw_name
		FROM manifest_entries m
		JOIN roots r ON r.round_id = m.root_id
		WHERE lower(m.name) = ANY(?)
		  AND m.assigned_role IN ?;
	`, pq.Array(neededVariants), crewPos).Scan(&manifestRows)

	manifestRounds := make(map[string]map[int32]struct{}, len(neededKeys))
	roundYear := make(map[int32]int, len(manifestRows))
	displayByKey := make(map[string]string, len(neededKeys))
	for _, mr := range manifestRows {
		roundYear[mr.RootID] = mr.Yr
		if _, ok := displayByKey[mr.CharKey]; !ok {
			displayByKey[mr.CharKey] = CleanText(mr.RawName)
		}
		rset := manifestRounds[mr.CharKey]
		if rset == nil {
			rset = make(map[int32]struct{})
			manifestRounds[mr.CharKey] = rset
		}
		rset[mr.RootID] = struct{}{}
	}

	ownersByKey := make(map[string]map[string]map[int32]struct{}, len(neededKeys))
	sourcesByCkeyKey := make(map[string]map[string]map[int32]map[string]struct{}, len(activeCkeys))
	ckeyCandKeys := make(map[string]map[string]struct{}, len(activeCkeys))
	for _, obs := range parsed {
		if _, inCrew := manifestRounds[obs.charKey][obs.rootID]; !inCrew {
			continue
		}
		if ownersByKey[obs.charKey] == nil {
			ownersByKey[obs.charKey] = make(map[string]map[int32]struct{})
		}
		if ownersByKey[obs.charKey][obs.ownerCkey] == nil {
			ownersByKey[obs.charKey][obs.ownerCkey] = make(map[int32]struct{})
		}
		ownersByKey[obs.charKey][obs.ownerCkey][obs.rootID] = struct{}{}

		if _, isActive := activeCkeys[obs.ownerCkey]; !isActive {
			continue
		}
		if ckeyCandKeys[obs.ownerCkey] == nil {
			ckeyCandKeys[obs.ownerCkey] = make(map[string]struct{})
		}
		ckeyCandKeys[obs.ownerCkey][obs.charKey] = struct{}{}

		if sourcesByCkeyKey[obs.ownerCkey] == nil {
			sourcesByCkeyKey[obs.ownerCkey] = make(map[string]map[int32]map[string]struct{})
		}
		if sourcesByCkeyKey[obs.ownerCkey][obs.charKey] == nil {
			sourcesByCkeyKey[obs.ownerCkey][obs.charKey] = make(map[int32]map[string]struct{})
		}
		if sourcesByCkeyKey[obs.ownerCkey][obs.charKey][obs.rootID] == nil {
			sourcesByCkeyKey[obs.ownerCkey][obs.charKey][obs.rootID] = make(map[string]struct{})
		}
		sourcesByCkeyKey[obs.ownerCkey][obs.charKey][obs.rootID][obs.src] = struct{}{}
	}

	sortedCkeys := make([]string, 0, len(ckeyCandKeys))
	for ck := range ckeyCandKeys {
		sortedCkeys = append(sortedCkeys, ck)
	}
	sort.Strings(sortedCkeys)

	type ownerClaim struct {
		ckey        string
		yrObs       int
		exclusivity int
		antagRounds int
	}
	bestClaim := make(map[string]ownerClaim, len(yearCrewChars))

	for _, ck := range sortedCkeys {
		candSet := ckeyCandKeys[ck]
		subDisplay := make(map[string]string, len(candSet))
		subManifest := make(map[string]map[int32]struct{}, len(candSet))
		subOwners := make(map[string]map[string]map[int32]struct{}, len(candSet))
		for k := range candSet {
			subDisplay[k] = displayByKey[k]
			subManifest[k] = manifestRounds[k]
			subOwners[k] = ownersByKey[k]
		}
		resolvedChars := ResolveDiscoveredCharacters(year, ck, subDisplay, subManifest, roundYear, subOwners, sourcesByCkeyKey[ck])
		for _, dc := range resolvedChars {
			if !dc.SelectedByDefault {
				continue
			}
			k := CanonicalKey(dc.Name)
			yrObs := 0
			for rid := range ownersByKey[k][ck] {
				if roundYear[rid] == year {
					yrObs++
				}
			}
			cand := ownerClaim{
				ckey:        ck,
				yrObs:       yrObs,
				exclusivity: dc.ExclusivityPct,
				antagRounds: dc.AntagRounds,
			}
			prev, exists := bestClaim[k]
			if !exists ||
				cand.yrObs > prev.yrObs ||
				(cand.yrObs == prev.yrObs && cand.exclusivity > prev.exclusivity) ||
				(cand.yrObs == prev.yrObs && cand.exclusivity == prev.exclusivity && cand.antagRounds > prev.antagRounds) ||
				(cand.yrObs == prev.yrObs && cand.exclusivity == prev.exclusivity && cand.antagRounds == prev.antagRounds && cand.ckey < prev.ckey) {
				bestClaim[k] = cand
			}
		}
	}

	charOwner := make(map[string]string, len(bestClaim))
	for k, claim := range bestClaim {
		charOwner[k] = claim.ckey
	}
	return charOwner
}

func fillPercentileDistributions(year int, dateFrom, dateTo string, bounds roundBounds, dists *YearDistributions, hall *ServerHallOfFame, nomChars *nominationCharLookup, progress Progress) error {
	if dists == nil {
		return nil
	}
	if dists.PlayerCrew == nil {
		dists.PlayerCrew = newCrewDistSet()
	}
	if dists.CharCrew == nil {
		dists.CharCrew = newCrewDistSet()
	}
	crewPos := CrewPositions()
	crewPosSet := make(map[string]struct{}, len(crewPos))
	for _, pos := range crewPos {
		crewPosSet[pos] = struct{}{}
	}
	conflicts, err := disputedCharacters(bounds, dateFrom, dateTo, nil)
	if err != nil {
		return err
	}

	// 1. Fetch all non-MODE year manifest entries once and build global char -> ckey owner map.
	var manRows []struct {
		RootID       int32
		Date         string
		RawName      string
		AssignedRole string
	}
	r.Database.Raw(`
		SELECT m.root_id,
		       r.date::text AS date,
		       m.name AS raw_name,
		       m.assigned_role
		FROM manifest_entries m
		JOIN roots r ON r.round_id = m.root_id
		WHERE r.date BETWEEN ? AND ?
		  AND m.root_id BETWEEN ? AND ?
		  AND m.assigned_role <> ''
		  AND m.assigned_role <> 'MODE'
		  AND m.name <> ''
		  AND lower(m.name) NOT LIKE 'maintenance drone%'
		  AND lower(m.name) NOT LIKE 'syndicate drone%'
		ORDER BY m.root_id, m.id;
	`, dateFrom, dateTo, bounds.MinID, bounds.MaxID).Scan(&manRows)

	type cleanManRow struct {
		rootID       int32
		date         string
		charKey      string
		cleanName    string
		assignedRole string
		isCrew       bool
	}
	cleanMan := make([]cleanManRow, 0, len(manRows))
	yearCrewChars := make(map[string]struct{})
	for _, row := range manRows {
		clean := CleanText(row.RawName)
		if isStationMobOrJunk(clean) {
			continue
		}
		k := strings.ToLower(clean)
		_, isCrew := crewPosSet[row.AssignedRole]
		if isCrew {
			yearCrewChars[k] = struct{}{}
		}
		cleanMan = append(cleanMan, cleanManRow{
			rootID:       row.RootID,
			date:         trimDate(row.Date),
			charKey:      k,
			cleanName:    clean,
			assignedRole: row.AssignedRole,
			isCrew:       isCrew,
		})
	}

	progress.start(8, serverPhases, "owners")
	charOwner := buildYearCharOwnerMap(year, crewPos, yearCrewChars)
	entityFor := func(charKey, cleanName string) (string, string) {
		if ck, ok := charOwner[charKey]; ok {
			return "ckey:" + ck, ck
		}
		return "char:" + charKey, cleanName
	}

	type crewScopeAcc struct {
		display       map[string]string
		crewRounds    map[string]map[int32]struct{}
		crewDays      map[string]map[string]struct{}
		jobCounts     map[string]map[string]int
		deptCounts    map[string]map[string]int
		capRounds     map[string]map[int32]struct{}
		deathRounds   map[string]map[int32]struct{}
		totalDeaths   map[string]int
		kills         map[string]int
		leaveRounds   map[string]map[int32]struct{}
		lastLeaveType map[string]map[int32]string
		lastLeaveID   map[string]map[int32]int32
		targeted      map[string]int
		commsTotal    map[string]int
		faxesSent     map[string]int
	}
	newScopeAcc := func() *crewScopeAcc {
		return &crewScopeAcc{
			display:       make(map[string]string),
			crewRounds:    make(map[string]map[int32]struct{}),
			crewDays:      make(map[string]map[string]struct{}),
			jobCounts:     make(map[string]map[string]int),
			deptCounts:    make(map[string]map[string]int),
			capRounds:     make(map[string]map[int32]struct{}),
			deathRounds:   make(map[string]map[int32]struct{}),
			totalDeaths:   make(map[string]int),
			kills:         make(map[string]int),
			leaveRounds:   make(map[string]map[int32]struct{}),
			lastLeaveType: make(map[string]map[int32]string),
			lastLeaveID:   make(map[string]map[int32]int32),
			targeted:      make(map[string]int),
			commsTotal:    make(map[string]int),
			faxesSent:     make(map[string]int),
		}
	}
	setDisp := func(a *crewScopeAcc, key, disp string) {
		if a.display[key] == "" && disp != "" {
			a.display[key] = disp
		}
	}

	charAcc := newScopeAcc()
	playerAcc := newScopeAcc()

	// 2. Manifest-derived CrewShifts, ActiveDays, JobShifts, DeptShifts, UniqueJobs
	type roundCharKey struct {
		rootID  int32
		charKey string
	}
	seenJobRoundChar := make(map[roundCharKey]struct{}, len(cleanMan))
	for _, mr := range cleanMan {
		pKey, pDisp := entityFor(mr.charKey, mr.cleanName)
		setDisp(charAcc, mr.charKey, mr.cleanName)
		setDisp(playerAcc, pKey, pDisp)

		if mr.isCrew {
			if charAcc.crewRounds[mr.charKey] == nil {
				charAcc.crewRounds[mr.charKey] = make(map[int32]struct{})
				charAcc.crewDays[mr.charKey] = make(map[string]struct{})
			}
			charAcc.crewRounds[mr.charKey][mr.rootID] = struct{}{}
			charAcc.crewDays[mr.charKey][mr.date] = struct{}{}

			if playerAcc.crewRounds[pKey] == nil {
				playerAcc.crewRounds[pKey] = make(map[int32]struct{})
				playerAcc.crewDays[pKey] = make(map[string]struct{})
			}
			playerAcc.crewRounds[pKey][mr.rootID] = struct{}{}
			playerAcc.crewDays[pKey][mr.date] = struct{}{}
		}

		// Deduplicate job per (root_id, charKey) keeping first crew row (ordered by m.id ASC), matching fillPlayerCrew.
		if mr.isCrew {
			rck := roundCharKey{mr.rootID, mr.charKey}
			if _, dup := seenJobRoundChar[rck]; !dup {
				seenJobRoundChar[rck] = struct{}{}
				dept := ClassifyDepartment(mr.assignedRole)

				if charAcc.jobCounts[mr.charKey] == nil {
					charAcc.jobCounts[mr.charKey] = make(map[string]int)
					charAcc.deptCounts[mr.charKey] = make(map[string]int)
				}
				charAcc.jobCounts[mr.charKey][mr.assignedRole]++
				charAcc.deptCounts[mr.charKey][dept]++

				if playerAcc.jobCounts[pKey] == nil {
					playerAcc.jobCounts[pKey] = make(map[string]int)
					playerAcc.deptCounts[pKey] = make(map[string]int)
				}
				playerAcc.jobCounts[pKey][mr.assignedRole]++
				playerAcc.deptCounts[pKey][dept]++
			}
		}
	}

	// 3. Captain round finishes (scores.captain)
	var capRows []struct {
		RootID int32
		Cap    string
	}
	r.Database.Raw(`
		WITH dedup_scores AS (
			SELECT DISTINCT ON (root_id) root_id, captain
			FROM scores
			WHERE root_id BETWEEN ? AND ?
			ORDER BY root_id, id DESC
		)
		SELECT s.root_id, cap
		FROM dedup_scores s
		JOIN roots r ON r.round_id = s.root_id,
		     unnest(s.captain) AS cap
		WHERE r.date BETWEEN ? AND ?
		  AND cardinality(s.captain) > 0
		  AND cap <> '';
	`, bounds.MinID, bounds.MaxID, dateFrom, dateTo).Scan(&capRows)
	for _, cr := range capRows {
		clean := CleanText(cr.Cap)
		if isStationMobOrJunk(clean) {
			continue
		}
		k := strings.ToLower(clean)
		pKey, pDisp := entityFor(k, clean)
		setDisp(charAcc, k, clean)
		setDisp(playerAcc, pKey, pDisp)
		if charAcc.capRounds[k] == nil {
			charAcc.capRounds[k] = make(map[int32]struct{})
		}
		charAcc.capRounds[k][cr.RootID] = struct{}{}
		if playerAcc.capRounds[pKey] == nil {
			playerAcc.capRounds[pKey] = make(map[int32]struct{})
		}
		playerAcc.capRounds[pKey][cr.RootID] = struct{}{}
	}

	// 4. Deaths, Survival Rate, & Kills (single deduplicated deaths query)
	var deathRows []struct {
		RootID           int32
		MindName         string
		LastAttackerName string
	}
	r.Database.Raw(`
		SELECT DISTINCT ON (d.root_id, replace(replace(lower(d.mind_name), '&#39;', ''''), '&#34;', '"'), d.time_of_death)
			d.root_id,
			d.mind_name,
			COALESCE(d.last_attacker_name, '') AS last_attacker_name
		FROM deaths d
		JOIN roots r ON r.round_id = d.root_id
		WHERE r.date BETWEEN ? AND ?
		  AND d.root_id BETWEEN ? AND ?
		  AND d.mind_name <> ''
		  AND lower(d.mind_name) <> 'unknown'
		ORDER BY d.root_id, replace(replace(lower(d.mind_name), '&#39;', ''''), '&#34;', '"'), d.time_of_death, d.id;
	`, dateFrom, dateTo, bounds.MinID, bounds.MaxID).Scan(&deathRows)

	for _, dr := range deathRows {
		cleanVic := CleanText(dr.MindName)
		vicKey := strings.ToLower(cleanVic)
		vicPKey, vicPDisp := entityFor(vicKey, cleanVic)

		if charAcc.deathRounds[vicKey] == nil {
			charAcc.deathRounds[vicKey] = make(map[int32]struct{})
		}
		charAcc.deathRounds[vicKey][dr.RootID] = struct{}{}
		if playerAcc.deathRounds[vicPKey] == nil {
			playerAcc.deathRounds[vicPKey] = make(map[int32]struct{})
		}
		playerAcc.deathRounds[vicPKey][dr.RootID] = struct{}{}

		if !isStationMobOrJunk(cleanVic) {
			setDisp(charAcc, vicKey, cleanVic)
			setDisp(playerAcc, vicPKey, vicPDisp)
			charAcc.totalDeaths[vicKey]++
			playerAcc.totalDeaths[vicPKey]++
		}

		cleanAtt := CleanText(dr.LastAttackerName)
		attKey := strings.ToLower(cleanAtt)
		if attKey == "" || attKey == "unknown" || isStationMobOrJunk(cleanAtt) {
			continue
		}
		attPKey, attPDisp := entityFor(attKey, cleanAtt)
		if attKey != vicKey {
			setDisp(charAcc, attKey, cleanAtt)
			charAcc.kills[attKey]++
		}
		if attPKey != vicPKey {
			setDisp(playerAcc, attPKey, attPDisp)
			playerAcc.kills[attPKey]++
		}
	}

	// 5. Leave stats (StayedUntilEndRate & CryoCount, deduplicated per round using latest leave row)
	var leaveRows []struct {
		ID        int32
		RootID    int32
		RawName   string
		LeaveType string
	}
	r.Database.Raw(`
		SELECT DISTINCT ON (l.root_id, replace(replace(lower(btrim(l.name)), '&#39;', ''''), '&#34;', '"'))
			l.id,
			l.root_id,
			l.name AS raw_name,
			l.leave_type
		FROM leave_stats l
		JOIN roots r ON r.round_id = l.root_id
		WHERE r.date BETWEEN ? AND ?
		  AND l.root_id BETWEEN ? AND ?
		  AND btrim(l.name) <> ''
		ORDER BY l.root_id, replace(replace(lower(btrim(l.name)), '&#39;', ''''), '&#34;', '"'), l.id DESC;
	`, dateFrom, dateTo, bounds.MinID, bounds.MaxID).Scan(&leaveRows)

	recordLeave := func(acc *crewScopeAcc, key, disp string, leaveID, rootID int32, leaveType string, allowCryo bool) {
		if acc.leaveRounds[key] == nil {
			acc.leaveRounds[key] = make(map[int32]struct{})
			acc.lastLeaveType[key] = make(map[int32]string)
			acc.lastLeaveID[key] = make(map[int32]int32)
		}
		acc.leaveRounds[key][rootID] = struct{}{}
		if prevID, exists := acc.lastLeaveID[key][rootID]; !exists || leaveID > prevID {
			acc.lastLeaveID[key][rootID] = leaveID
			if allowCryo {
				acc.lastLeaveType[key][rootID] = leaveType
				if leaveType == stats.Cryo || leaveType == stats.GhostedInCryo {
					setDisp(acc, key, disp)
				}
			} else {
				acc.lastLeaveType[key][rootID] = ""
			}
		}
	}
	for _, lr := range leaveRows {
		clean := CleanText(lr.RawName)
		k := strings.ToLower(clean)
		pKey, pDisp := entityFor(k, clean)
		allowCryo := !isStationMobOrJunk(clean)

		if _, inCrew := charAcc.crewRounds[k][lr.RootID]; inCrew {
			recordLeave(charAcc, k, clean, lr.ID, lr.RootID, lr.LeaveType, allowCryo)
		}
		if _, inCrew := playerAcc.crewRounds[pKey][lr.RootID]; inCrew {
			recordLeave(playerAcc, pKey, pDisp, lr.ID, lr.RootID, lr.LeaveType, allowCryo)
		}
	}

	// 6. Targeted count
	var targetRows []struct {
		RawName string
		Cnt     int
	}
	r.Database.Raw(`
		WITH yr_roles AS MATERIALIZED (
			SELECT rl.id
			FROM roles rl
			JOIN factions f ON f.id = rl.owner_id
			JOIN roots r ON r.round_id = f.root_id
			WHERE r.date BETWEEN ? AND ?
			  AND f.root_id BETWEEN ? AND ?
		)
		SELECT ro.target_name AS raw_name, COUNT(*)::int AS cnt
		FROM role_objectives ro
		JOIN yr_roles rl ON rl.id = ro.owner_id
		WHERE ro.target_name <> ''
		  AND ro.type NOT ILIKE '%protect%'
		GROUP BY ro.target_name;
	`, dateFrom, dateTo, bounds.MinID, bounds.MaxID).Scan(&targetRows)
	for _, tr := range targetRows {
		clean := CleanText(tr.RawName)
		if isStationMobOrJunk(clean) {
			continue
		}
		k := strings.ToLower(clean)
		pKey, pDisp := entityFor(k, clean)
		setDisp(charAcc, k, clean)
		setDisp(playerAcc, pKey, pDisp)
		charAcc.targeted[k] += tr.Cnt
		playerAcc.targeted[pKey] += tr.Cnt
	}

	// 7. Communication logs (announces + faxes)
	var commRows []struct {
		RawName string
		Total   int
		Faxes   int
	}
	r.Database.Raw(`
		SELECT c.author AS raw_name,
		       COUNT(*)::int AS total,
		       COUNT(*) FILTER (WHERE c.type = 'fax-station')::int AS faxes
		FROM communication_logs c
		JOIN roots r ON r.round_id = c.root_id
		WHERE r.date BETWEEN ? AND ?
		  AND c.root_id BETWEEN ? AND ?
		  AND c.author <> ''
		  AND c.type IN ('station', 'fax-station')
		GROUP BY c.author;
	`, dateFrom, dateTo, bounds.MinID, bounds.MaxID).Scan(&commRows)
	for _, cr := range commRows {
		clean := CleanText(cr.RawName)
		if isStationMobOrJunk(clean) {
			continue
		}
		k := strings.ToLower(clean)
		pKey, pDisp := entityFor(k, clean)
		setDisp(charAcc, k, clean)
		setDisp(playerAcc, pKey, pDisp)
		charAcc.commsTotal[k] += cr.Total
		playerAcc.commsTotal[pKey] += cr.Total
		if cr.Faxes > 0 {
			charAcc.faxesSent[k] += cr.Faxes
			playerAcc.faxesSent[pKey] += cr.Faxes
		}
	}

	finalizeCrewScope := func(acc *crewScopeAcc, target *CrewDistSet) {
		isCharEntity := func(key string) bool { return acc == charAcc || !strings.HasPrefix(key, "ckey:") }
		shiftEntries := make([]peerIntEntry, 0, len(acc.crewRounds))
		dayEntries := make([]peerIntEntry, 0, len(acc.crewDays))
		survEntries := make([]peerFloatEntry, 0)
		stayedEntries := make([]peerFloatEntry, 0)
		for key, rset := range acc.crewRounds {
			shifts := len(rset)
			if shifts == 0 {
				continue
			}
			disp := acc.display[key]
			isChar := isCharEntity(key)
			shiftEntries = append(shiftEntries, peerIntEntry{name: disp, val: shifts, isChar: isChar})
			dayEntries = append(dayEntries, peerIntEntry{name: disp, val: len(acc.crewDays[key]), isChar: isChar})
			if shifts > 10 {
				died := 0
				if dset := acc.deathRounds[key]; len(dset) > 0 {
					for rid := range rset {
						if _, ok := dset[rid]; ok {
							died++
						}
					}
				}
				if died > shifts {
					died = shifts
				}
				survEntries = append(survEntries, peerFloatEntry{
					name:   disp,
					val:    roundPct(shifts-died, shifts),
					tieVal: shifts,
					isChar: isChar,
				})
			}
			if shifts >= 10 {
				stayed := shifts - len(acc.leaveRounds[key])
				if stayed < 0 {
					stayed = 0
				}
				stayedEntries = append(stayedEntries, peerFloatEntry{
					name:   disp,
					val:    roundPct(stayed, shifts),
					tieVal: shifts,
					isChar: isChar,
				})
			}
		}
		target.CrewShifts = buildRankedIntDist(shiftEntries, 3, 1, 25)
		target.ActiveDays = buildRankedIntDist(dayEntries, 3, 1, 25)
		target.SurvivalRate = buildRankedFloatDist(survEntries, 5)
		target.StayedUntilEndRate = buildRankedFloatDist(stayedEntries, 5)

		byJob := make(map[string][]peerIntEntry)
		uniqEntries := make([]peerIntEntry, 0, len(acc.jobCounts))
		for key, jmap := range acc.jobCounts {
			disp := acc.display[key]
			isChar := isCharEntity(key)
			// Use the same confirmed owners as the station job podium. Unlinked
			// characters still participate in character-only comparisons.
			if acc == charAcc || strings.HasPrefix(key, "ckey:") {
				for job, cnt := range jmap {
					byJob[job] = append(byJob[job], peerIntEntry{name: disp, val: cnt, isChar: isChar})
				}
			}
			if len(acc.crewRounds[key]) >= 5 {
				uniqEntries = append(uniqEntries, peerIntEntry{name: disp, val: len(jmap), isChar: isChar})
			}
		}
		for job, entries := range byJob {
			if d := buildRankedIntDist(entries, 2, 1, 15); d != nil {
				target.JobShifts[job] = d
			}
		}
		target.UniqueJobs = buildRankedIntDist(uniqEntries, 1, 1, 1)

		byDept := make(map[string][]peerIntEntry)
		for key, dmap := range acc.deptCounts {
			disp := acc.display[key]
			isChar := isCharEntity(key)
			for dept, cnt := range dmap {
				byDept[dept] = append(byDept[dept], peerIntEntry{name: disp, val: cnt, isChar: isChar})
			}
		}
		for dept, entries := range byDept {
			if d := buildRankedIntDist(entries, 3, 1, 15); d != nil {
				target.DeptShifts[dept] = d
			}
		}

		capEntries := make([]peerIntEntry, 0, len(acc.capRounds))
		for key, rset := range acc.capRounds {
			capEntries = append(capEntries, peerIntEntry{name: acc.display[key], val: len(rset), isChar: isCharEntity(key)})
		}
		target.CaptainFinishes = buildRankedIntDist(capEntries, 1, 1, 1)

		deathEntries := make([]peerIntEntry, 0, len(acc.totalDeaths))
		for key, cnt := range acc.totalDeaths {
			deathEntries = append(deathEntries, peerIntEntry{name: acc.display[key], val: cnt, isChar: isCharEntity(key)})
		}
		target.Deaths = buildRankedIntDist(deathEntries, 3, 1, 25)

		killEntries := make([]peerIntEntry, 0, len(acc.kills))
		for key, cnt := range acc.kills {
			killEntries = append(killEntries, peerIntEntry{name: acc.display[key], val: cnt, isChar: isCharEntity(key)})
		}
		target.Kills = buildRankedIntDist(killEntries, 2, 1, 20)

		cryoEntries := make([]peerIntEntry, 0, len(acc.lastLeaveType))
		for key, lmap := range acc.lastLeaveType {
			cnt := 0
			for _, lt := range lmap {
				if lt == stats.Cryo || lt == stats.GhostedInCryo {
					cnt++
				}
			}
			if cnt > 0 {
				cryoEntries = append(cryoEntries, peerIntEntry{name: acc.display[key], val: cnt, isChar: isCharEntity(key)})
			}
		}
		target.CryoCount = buildRankedIntDist(cryoEntries, 3, 1, 20)

		targetEntries := make([]peerIntEntry, 0, len(acc.targeted))
		for key, cnt := range acc.targeted {
			targetEntries = append(targetEntries, peerIntEntry{name: acc.display[key], val: cnt, isChar: isCharEntity(key)})
		}
		target.TargetedCount = buildRankedIntDist(targetEntries, 2, 1, 20)

		commsEntries := make([]peerIntEntry, 0, len(acc.commsTotal))
		for key, cnt := range acc.commsTotal {
			commsEntries = append(commsEntries, peerIntEntry{name: acc.display[key], val: cnt, isChar: isCharEntity(key)})
		}
		target.CommsTotal = buildRankedIntDist(commsEntries, 2, 1, 20)

		faxesEntries := make([]peerIntEntry, 0, len(acc.faxesSent))
		for key, cnt := range acc.faxesSent {
			faxesEntries = append(faxesEntries, peerIntEntry{name: acc.display[key], val: cnt, isChar: isCharEntity(key)})
		}
		target.FaxesSent = buildRankedIntDist(faxesEntries, 1, 1, 1)
	}

	finalizeCrewScope(charAcc, dists.CharCrew)
	finalizeCrewScope(playerAcc, dists.PlayerCrew)
	if nomChars != nil {
		nomChars.mainByCkey = buildCkeyMainChars(charOwner, charAcc.display, charAcc.crewRounds, charAcc.jobCounts)
		nomChars.deptByCkey = buildDeptMainChars(charOwner, charAcc.display, charAcc.deptCounts)
	}
	progress.start(9, serverPhases, "jobs")
	hall.JobLeaders = buildJobLeaders(crewPos, charOwner, charAcc.display, charAcc.jobCounts)

	// 8. Best cash & Worst damage per character/ckey
	richMinDate := dateFrom
	if year == 2023 && richMinDate < stats.TopRichStareDate {
		richMinDate = stats.TopRichStareDate
	}
	var richPeerRows []struct {
		Ckey     string
		CharName string
		Cash     float64
	}
	r.Database.Raw(`
		WITH dedup_scores AS (
			SELECT DISTINCT ON (root_id) root_id, richestkey, richestname, richestcash
			FROM scores
			WHERE root_id BETWEEN ? AND ?
			ORDER BY root_id, id DESC
		)
		SELECT COALESCE(NULLIF(regexp_replace(lower(s.richestkey), '[^a-z0-9]', '', 'g'), ''), '') AS ckey,
		       COALESCE(s.richestname, '') AS char_name,
		       MAX(s.richestcash)::float8 AS cash
		FROM dedup_scores s
		JOIN roots r ON r.round_id = s.root_id
		WHERE r.date BETWEEN ? AND ?
		  AND s.richestcash > 0
		  AND (s.richestkey <> '' OR s.richestname <> '')
		GROUP BY 1, 2
		ORDER BY 1, 2;
	`, bounds.MinID, bounds.MaxID, richMinDate, dateTo).Scan(&richPeerRows)
	richPlayerMax := make(map[string]float64, len(richPeerRows))
	richPlayerDisp := make(map[string]string, len(richPeerRows))
	richCharMax := make(map[string]float64, len(richPeerRows))
	richCharDisp := make(map[string]string, len(richPeerRows))
	for _, rr := range richPeerRows {
		cleanName := CleanText(rr.CharName)
		charKey := strings.ToLower(cleanName)
		pKey, pDisp := "", ""
		if rr.Ckey != "" {
			pKey, pDisp = "ckey:"+rr.Ckey, rr.Ckey
		} else if charKey != "" {
			pKey, pDisp = entityFor(charKey, cleanName)
		}
		if pKey != "" {
			if richPlayerDisp[pKey] == "" {
				richPlayerDisp[pKey] = pDisp
			}
			if rr.Cash > richPlayerMax[pKey] {
				richPlayerMax[pKey] = rr.Cash
			}
		}
		if charKey != "" && !isStationMobOrJunk(cleanName) {
			if richCharDisp[charKey] == "" {
				richCharDisp[charKey] = cleanName
			}
			if rr.Cash > richCharMax[charKey] {
				richCharMax[charKey] = rr.Cash
			}
		}
	}
	richEntries := make([]peerFloatEntry, 0, len(richPlayerMax))
	for k, cash := range richPlayerMax {
		richEntries = append(richEntries, peerFloatEntry{name: richPlayerDisp[k], val: cash, isChar: !strings.HasPrefix(k, "ckey:")})
	}
	dists.BestCash = buildRankedFloatDist(richEntries, 1)
	richCharEntries := make([]peerFloatEntry, 0, len(richCharMax))
	for k, cash := range richCharMax {
		richCharEntries = append(richCharEntries, peerFloatEntry{name: richCharDisp[k], val: cash, isChar: true})
	}
	dists.CharBestCash = buildRankedFloatDist(richCharEntries, 1)

	var dmgPeerRows []damageCreditRow
	r.Database.Raw(`
		WITH dedup_scores AS (
			SELECT DISTINCT ON (root_id) root_id, dmgestkey, dmgestname, dmgestdamage
			FROM scores
			WHERE root_id BETWEEN ? AND ?
			ORDER BY root_id, id DESC
		)
		SELECT COALESCE(NULLIF(regexp_replace(lower(s.dmgestkey), '[^a-z0-9]', '', 'g'), ''), '') AS ckey,
		       COALESCE(s.dmgestname, '') AS char_name,
		       COUNT(*)::int AS credits
		FROM dedup_scores s
		JOIN roots r ON r.round_id = s.root_id
		WHERE r.date BETWEEN ? AND ?
		  AND s.dmgestdamage > 0
		  AND (s.dmgestkey <> '' OR s.dmgestname <> '')
		GROUP BY 1, 2
		ORDER BY 1, 2;
	`, bounds.MinID, bounds.MaxID, dateFrom, dateTo).Scan(&dmgPeerRows)
	setDamageCredits(dists, dmgPeerRows, conflicts, entityFor)

	// 9. Medals + Achievements per recipient key/name
	var awardRows []struct {
		Ckey     string
		CharName string
		Cnt      int
	}
	r.Database.Raw(`
		SELECT ckey, char_name, SUM(cnt)::int AS cnt FROM (
			SELECT COALESCE(NULLIF(regexp_replace(lower(m.key), '[^a-z0-9]', '', 'g'), ''), '') AS ckey,
			       COALESCE(m.target_name, '') AS char_name,
			       COUNT(*)::int AS cnt
			FROM medals m
			JOIN roots r ON r.round_id = m.root_id
			WHERE r.date BETWEEN ? AND ?
			  AND m.root_id BETWEEN ? AND ?
			  AND (m.key <> '' OR m.target_name <> '')
			GROUP BY 1, 2
			UNION ALL
			SELECT COALESCE(NULLIF(regexp_replace(lower(a.key), '[^a-z0-9]', '', 'g'), ''), '') AS ckey,
			       COALESCE(a.name, '') AS char_name,
			       COUNT(*)::int AS cnt
			FROM achievements a
			JOIN roots r ON r.round_id = a.root_id
			WHERE r.date BETWEEN ? AND ?
			  AND a.root_id BETWEEN ? AND ?
			  AND (a.key <> '' OR a.name <> '')
			GROUP BY 1, 2
		) u
		WHERE ckey <> '' OR char_name <> ''
		GROUP BY ckey, char_name
		ORDER BY 1, 2;
	`, dateFrom, dateTo, bounds.MinID, bounds.MaxID, dateFrom, dateTo, bounds.MinID, bounds.MaxID).Scan(&awardRows)
	awardPlayerSum := make(map[string]int, len(awardRows))
	awardPlayerDisp := make(map[string]string, len(awardRows))
	awardCharSum := make(map[string]int, len(awardRows))
	awardCharDisp := make(map[string]string, len(awardRows))
	for _, ar := range awardRows {
		cleanName := CleanText(ar.CharName)
		charKey := strings.ToLower(cleanName)
		pKey, pDisp := "", ""
		if ar.Ckey != "" {
			pKey, pDisp = "ckey:"+ar.Ckey, ar.Ckey
		} else if charKey != "" {
			pKey, pDisp = entityFor(charKey, cleanName)
		}
		if pKey != "" {
			if awardPlayerDisp[pKey] == "" {
				awardPlayerDisp[pKey] = pDisp
			}
			awardPlayerSum[pKey] += ar.Cnt
		}
		if charKey != "" && !isStationMobOrJunk(cleanName) {
			if awardCharDisp[charKey] == "" {
				awardCharDisp[charKey] = cleanName
			}
			awardCharSum[charKey] += ar.Cnt
		}
	}
	awardEntries := make([]peerIntEntry, 0, len(awardPlayerSum))
	for k, cnt := range awardPlayerSum {
		awardEntries = append(awardEntries, peerIntEntry{name: awardPlayerDisp[k], val: cnt, isChar: !strings.HasPrefix(k, "ckey:")})
	}
	dists.AwardsTotal = buildRankedIntDist(awardEntries, 1, 1, 1)
	awardCharEntries := make([]peerIntEntry, 0, len(awardCharSum))
	for k, cnt := range awardCharSum {
		awardCharEntries = append(awardCharEntries, peerIntEntry{name: awardCharDisp[k], val: cnt, isChar: true})
	}
	dists.CharAwardsTotal = buildRankedIntDist(awardCharEntries, 1, 1, 1)

	progress.start(10, serverPhases, "ranks")
	accountRounds := fillAntagDistributions(dists, dateFrom, dateTo, bounds, false, nil, hall)
	dists.DossierCandidates = dossierCandidates(playerAcc.crewRounds, accountRounds)
	dists.CharAntag = &YearDistributions{}
	fillAntagDistributions(dists.CharAntag, dateFrom, dateTo, bounds, true, conflicts, nil)

	var activeCkeys []string
	r.Database.Raw(`
		SELECT DISTINCT ckey FROM (
			SELECT rl.mind_ckey AS ckey
			FROM roles rl
			JOIN factions f ON f.id = rl.owner_id
			JOIN roots r ON r.round_id = f.root_id
			WHERE r.date BETWEEN ? AND ? AND f.root_id BETWEEN ? AND ? AND rl.mind_ckey <> ''
			UNION
			SELECT regexp_replace(lower(a.key), '[^a-z0-9]', '', 'g') AS ckey
			FROM achievements a
			JOIN roots r ON r.round_id = a.root_id
			WHERE r.date BETWEEN ? AND ? AND a.root_id BETWEEN ? AND ? AND a.key <> ''
			UNION
			SELECT regexp_replace(lower(m.key), '[^a-z0-9]', '', 'g') AS ckey
			FROM medals m
			JOIN roots r ON r.round_id = m.root_id
			WHERE r.date BETWEEN ? AND ? AND m.root_id BETWEEN ? AND ? AND m.key <> ''
			UNION
			SELECT regexp_replace(lower(s.richestkey), '[^a-z0-9]', '', 'g') AS ckey
			FROM scores s
			JOIN roots r ON r.round_id = s.root_id
			WHERE r.date BETWEEN ? AND ? AND s.root_id BETWEEN ? AND ? AND s.richestkey <> ''
			UNION
			SELECT regexp_replace(lower(s.dmgestkey), '[^a-z0-9]', '', 'g') AS ckey
			FROM scores s
			JOIN roots r ON r.round_id = s.root_id
			WHERE r.date BETWEEN ? AND ? AND s.root_id BETWEEN ? AND ? AND s.dmgestkey <> ''
		) t
		WHERE ckey <> '';
	`, dateFrom, dateTo, bounds.MinID, bounds.MaxID,
		dateFrom, dateTo, bounds.MinID, bounds.MaxID,
		dateFrom, dateTo, bounds.MinID, bounds.MaxID,
		dateFrom, dateTo, bounds.MinID, bounds.MaxID,
		dateFrom, dateTo, bounds.MinID, bounds.MaxID).Scan(&activeCkeys)
	activeSet := make(map[string]struct{}, len(activeCkeys))
	for _, ck := range activeCkeys {
		if norm := NormalizeCkey(ck); norm != "" {
			activeSet[norm] = struct{}{}
		}
	}
	if eb := GetErroYearBundle(year); eb != nil {
		for ck := range eb.ArenaPlayers {
			if norm := NormalizeCkey(ck); norm != "" {
				activeSet[norm] = struct{}{}
			}
		}
	}

	var mmrRows []struct {
		Ckey string
		MMR  int
	}
	r.Database.Raw(`
		SELECT ckey, mmr::int AS mmr
		FROM players
		WHERE mmr > 0;
	`).Scan(&mmrRows)
	mmrEntries := make([]peerIntEntry, 0, len(mmrRows))
	for _, mr := range mmrRows {
		if _, ok := activeSet[NormalizeCkey(mr.Ckey)]; !ok {
			continue
		}
		mmrEntries = append(mmrEntries, peerIntEntry{name: mr.Ckey, val: mr.MMR})
	}
	dists.MMRGlobal = buildRankedIntDist(mmrEntries, 1, 1, 1)
	return nil
}

func filterPositiveCounts(items []NameCount) []NameCount {
	out := make([]NameCount, 0, len(items))
	for _, it := range items {
		if it.Count > 0 {
			out = append(out, it)
		}
	}
	return out
}

// Unknown ckeys do not establish a second owner. Check all keyed sources
// for the selected year, grouping spelling variants before counting owners.
func disputedCharacters(bounds roundBounds, from, to string, variants []string) (map[string]bool, error) {
	return disputedCharactersDB(r.Database, bounds, from, to, variants)
}

func disputedCharactersDB(db *gorm.DB, bounds roundBounds, from, to string, variants []string) (map[string]bool, error) {
	query := db.Raw(`
 SELECT DISTINCT evidence.raw_name, evidence.ck FROM (
 SELECT f.root_id,rl.mind_name AS raw_name,rl.mind_ckey AS ck FROM roles rl JOIN factions f ON f.id=rl.owner_id
 UNION ALL SELECT root_id,name,key FROM achievements
 UNION ALL SELECT root_id,target_name,key FROM medals
 UNION ALL SELECT root_id,richestname,richestkey FROM scores
 UNION ALL SELECT root_id,dmgestname,dmgestkey FROM scores
 ) evidence JOIN roots r ON r.round_id=evidence.root_id
 WHERE evidence.root_id BETWEEN ? AND ? AND r.date BETWEEN ? AND ?
 AND evidence.ck <> '' AND evidence.raw_name <> ''`, bounds.MinID, bounds.MaxID, from, to)
	scoped := db.Table("(?) AS claims", query)
	if len(variants) > 0 {
		scoped = scoped.Where("lower(raw_name) IN ?", variants)
	}
	var rows []characterClaim
	if err := scoped.Scan(&rows).Error; err != nil {
		return nil, err
	}
	return conflictingClaims(rows), nil
}

type characterClaim struct{ RawName, Ck string }

func conflictingClaims(rows []characterClaim) map[string]bool {
	owners := map[string]string{}
	conflicts := map[string]bool{}
	for _, row := range rows {
		name, ck := CanonicalKey(row.RawName), NormalizeCkey(row.Ck)
		if name == "" || ck == "" {
			continue
		}
		if prev := owners[name]; prev != "" && prev != ck {
			conflicts[name] = true
		}
		owners[name] = ck
	}
	return conflicts
}

func fillAntagDistributions(dists *YearDistributions, dateFrom, dateTo string, bounds roundBounds, characters bool, conflicts map[string]bool, hall *ServerHallOfFame) []peerIntEntry {
	soloRoles := ScoredSoloRoles()
	teamFactions := TeamAntagFactions()
	mmrTeam := mmrTeamFactions()
	mmrSolo := mmrSoloRoles()
	dists.AntagRoleCounts = make(map[string]*RankedDist)
	source := r.Database.Table("roles").Select("id, owner_id, role_name, victory, mind_ckey")
	if characters {
		const canonicalName = `replace(replace(lower(btrim(mind_name)), '&#39;', ''''), '&#34;', '"')`
		source = r.Database.Table("roles").Select("id, owner_id, role_name, victory, " + canonicalName + " AS mind_ckey")
		if len(conflicts) > 0 {
			names := make([]string, 0, len(conflicts))
			for name := range conflicts {
				names = append(names, name)
			}
			source = source.Where(canonicalName+" NOT IN ?", names)
		}
	}
	// 10. Antagonist distributions (matching fillPlayerAntag logic exactly)
	var antagRaw []struct {
		RoleID      int32
		MindCkey    string
		RoundID     int32
		FactionID   int32
		FactionName string
		RoleName    string
		Win         int
		IsScored    int
		MMRWin      int
		IsMMRScored int
	}
	r.Database.Raw(`
		SELECT DISTINCT ON (rl.mind_ckey, f.root_id, f.id, rl.role_name)
			rl.id AS role_id,
			rl.mind_ckey,
			f.root_id AS round_id,
			f.id AS faction_id,
			f.faction_name,
			rl.role_name,
			(CASE WHEN f.faction_name = 'Shadowlings' THEN (CASE WHEN f.victory = 1 THEN 1 ELSE 0 END)
			      WHEN f.faction_name IN ? THEN (CASE WHEN f.victory = 1 THEN 1 ELSE 0 END)
			      ELSE (CASE WHEN rl.victory = 1 THEN 1 ELSE 0 END) END) AS win,
			(CASE WHEN f.faction_name IN ? OR rl.role_name IN ? THEN 1 ELSE 0 END) AS is_scored,
			(CASE WHEN f.faction_name IN ? THEN f.victory::int
			      WHEN rl.role_name IN ? THEN rl.victory::int
			      ELSE -1 END) AS mmr_win,
			(CASE WHEN f.faction_name IN ? OR rl.role_name IN ? THEN 1 ELSE 0 END) AS is_mmr_scored
		FROM (?) rl
		JOIN factions f ON f.id = rl.owner_id
		JOIN roots r ON r.round_id = f.root_id
		WHERE r.date BETWEEN ? AND ?
		  AND f.root_id BETWEEN ? AND ?
		  AND rl.mind_ckey <> ''
		  AND f.faction_name NOT IN ?
		ORDER BY rl.mind_ckey, f.root_id, f.id, rl.role_name, rl.id;
	`, teamFactions, teamFactions, soloRoles, mmrTeam, mmrSolo, mmrTeam, mmrSolo, source, dateFrom, dateTo, bounds.MinID, bounds.MaxID, NonAntagFactions()).Scan(&antagRaw)

	// Sort by RoleID so earliest rl.id per (roundID, factionID) wins, matching mmr.ParseMMR.
	sort.Slice(antagRaw, func(i, j int) bool {
		return antagRaw[i].RoleID < antagRaw[j].RoleID
	})

	type rfKey struct{ roundID, factionID int32 }
	type antagAcc struct {
		rounds       map[int32]struct{}
		scoredRounds map[int32]int
		mmrFactions  map[rfKey]int
		roleRounds   map[string]map[int32]struct{}
	}
	byCkey := make(map[string]*antagAcc)
	for _, ar := range antagRaw {
		acc, ok := byCkey[ar.MindCkey]
		if !ok {
			acc = &antagAcc{
				rounds:       make(map[int32]struct{}),
				scoredRounds: make(map[int32]int),
				mmrFactions:  make(map[rfKey]int),
				roleRounds:   make(map[string]map[int32]struct{}),
			}
			byCkey[ar.MindCkey] = acc
		}
		acc.rounds[ar.RoundID] = struct{}{}
		if acc.roleRounds[ar.RoleName] == nil {
			acc.roleRounds[ar.RoleName] = make(map[int32]struct{})
		}
		acc.roleRounds[ar.RoleName][ar.RoundID] = struct{}{}

		if ar.IsScored == 1 {
			prev, exists := acc.scoredRounds[ar.RoundID]
			if !exists || ar.Win > prev {
				acc.scoredRounds[ar.RoundID] = ar.Win
			}
		}
		if ar.IsMMRScored == 1 {
			fk := rfKey{ar.RoundID, ar.FactionID}
			if _, exists := acc.mmrFactions[fk]; !exists {
				acc.mmrFactions[fk] = ar.MMRWin
			}
		}
	}

	antagRoundEntries := make([]peerIntEntry, 0, len(byCkey))
	wrEntries8 := make([]peerFloatEntry, 0)
	wrEntries5 := make([]peerFloatEntry, 0)
	deltaEntries := make([]peerIntEntry, 0)
	byAntagRole := make(map[string][]peerIntEntry)
	hallStats := make([]AntagStat, 0, len(byCkey))

	for ckey, acc := range byCkey {
		antagRoundEntries = append(antagRoundEntries, peerIntEntry{name: ckey, isChar: characters, val: len(acc.rounds)})
		for roleName, rset := range acc.roleRounds {
			byAntagRole[roleName] = append(byAntagRole[roleName], peerIntEntry{name: ckey, isChar: characters, val: len(rset)})
		}
		wins := 0
		for _, w := range acc.scoredRounds {
			if w == 1 {
				wins++
			}
		}
		if len(acc.scoredRounds) >= 5 {
			wr := roundPct(wins, len(acc.scoredRounds))
			wrEntries5 = append(wrEntries5, peerFloatEntry{name: ckey, isChar: characters, val: wr, tieVal: len(acc.scoredRounds)})
			if len(acc.scoredRounds) >= 8 {
				wrEntries8 = append(wrEntries8, peerFloatEntry{name: ckey, isChar: characters, val: wr, tieVal: len(acc.scoredRounds)})
			}
		}
		if !characters && hall != nil {
			hallStats = append(hallStats, AntagStat{
				Name:    ckey,
				Count:   len(acc.scoredRounds),
				Wins:    wins,
				Winrate: roundPct(wins, len(acc.scoredRounds)),
			})
		}
		if len(acc.mmrFactions) > 0 {
			delta := 0
			for _, w := range acc.mmrFactions {
				if w == 1 {
					delta += 25
				} else if w == 0 {
					delta -= 30
				}
			}
			deltaEntries = append(deltaEntries, peerIntEntry{name: ckey, isChar: characters, val: delta})
		}
	}

	dists.AntagRounds = buildRankedIntDist(antagRoundEntries, 1, 1, 1)
	if len(wrEntries8) >= 10 {
		dists.AntagWinrate = buildRankedFloatDist(wrEntries8, 5)
		dists.AntagWinrateMinGames = 8
	} else {
		dists.AntagWinrate = buildRankedFloatDist(wrEntries5, 3)
		dists.AntagWinrateMinGames = 5
	}
	dists.YearMMRDelta = buildRankedSignedIntDist(deltaEntries)
	for roleName, entries := range byAntagRole {
		if d := buildRankedIntDist(entries, 2, 1, 15); d != nil {
			dists.AntagRoleCounts[roleName] = d
		}
	}
	if !characters && hall != nil {
		active := make([]AntagStat, 0, len(hallStats))
		for _, hs := range hallStats {
			acc := byCkey[hs.Name]
			active = append(active, AntagStat{
				Name:    hs.Name,
				Count:   len(acc.rounds),
				Wins:    hs.Wins,
				Winrate: hs.Winrate,
			})
		}
		sort.Slice(active, func(i, j int) bool {
			if active[i].Count != active[j].Count {
				return active[i].Count > active[j].Count
			}
			return active[i].Name < active[j].Name
		})
		if len(active) > 5 {
			active = active[:5]
		}
		hall.MostActiveAntag = active

		qualified := make([]AntagStat, 0)
		minGames := dists.AntagWinrateMinGames
		if minGames <= 0 {
			minGames = 5
		}
		for _, thresh := range []int{minGames, 1} {
			for _, hs := range hallStats {
				if hs.Count >= thresh {
					qualified = append(qualified, hs)
				}
			}
			if len(qualified) > 0 {
				break
			}
		}
		sort.Slice(qualified, func(i, j int) bool {
			if qualified[i].Winrate != qualified[j].Winrate {
				return qualified[i].Winrate > qualified[j].Winrate
			}
			if qualified[i].Count != qualified[j].Count {
				return qualified[i].Count > qualified[j].Count
			}
			return qualified[i].Name < qualified[j].Name
		})
		if len(qualified) > 5 {
			qualified = qualified[:5]
		}
		hall.BestWinrateCkey = qualified
	}

	// TC spent, Completed objectives, Ling victims
	var tcRows []struct {
		Ckey string
		Val  int
	}
	r.Database.Raw(`
		WITH yr_roles AS MATERIALIZED (
			SELECT rl.id, rl.mind_ckey
			FROM (?) rl
			JOIN factions f ON f.id = rl.owner_id
			JOIN roots r ON r.round_id = f.root_id
			WHERE r.date BETWEEN ? AND ?
			  AND f.root_id BETWEEN ? AND ?
			  AND rl.mind_ckey <> ''
			  AND f.faction_name NOT IN ?
		)
		SELECT rl.mind_ckey AS ckey, COALESCE(SUM(ui.spent_tc), 0)::int AS val
		FROM uplink_infos ui
		JOIN yr_roles rl ON rl.id = ui.role_id
		GROUP BY rl.mind_ckey
		HAVING COALESCE(SUM(ui.spent_tc), 0) > 0;
	`, source, dateFrom, dateTo, bounds.MinID, bounds.MaxID, NonAntagFactions()).Scan(&tcRows)
	tcEntries := make([]peerIntEntry, 0, len(tcRows))
	for _, tr := range tcRows {
		tcEntries = append(tcEntries, peerIntEntry{name: tr.Ckey, isChar: characters, val: tr.Val})
	}
	dists.TCSpent = buildRankedIntDist(tcEntries, 1, 1, 1)

	var objRows []struct {
		Ckey string
		Val  int
	}
	r.Database.Raw(`
		WITH yr_roles AS MATERIALIZED (
			SELECT rl.id, rl.mind_ckey
			FROM (?) rl
			JOIN factions f ON f.id = rl.owner_id
			JOIN roots r ON r.round_id = f.root_id
			WHERE r.date BETWEEN ? AND ?
			  AND f.root_id BETWEEN ? AND ?
			  AND rl.mind_ckey <> ''
			  AND f.faction_name NOT IN ?
		)
		SELECT rl.mind_ckey AS ckey, COUNT(*)::int AS val
		FROM role_objectives ro
		JOIN yr_roles rl ON rl.id = ro.owner_id
		WHERE ro.completed IN ?
		GROUP BY rl.mind_ckey;
	`, source, dateFrom, dateTo, bounds.MinID, bounds.MaxID, NonAntagFactions(), stats.ObjectiveWIN).Scan(&objRows)
	objEntries := make([]peerIntEntry, 0, len(objRows))
	for _, or := range objRows {
		objEntries = append(objEntries, peerIntEntry{name: or.Ckey, isChar: characters, val: or.Val})
	}
	dists.ObjectivesDone = buildRankedIntDist(objEntries, 2, 1, 15)

	var lingRows []struct {
		Ckey string
		Val  int
	}
	r.Database.Raw(`
		WITH yr_roles AS MATERIALIZED (
			SELECT rl.id, rl.mind_ckey
			FROM (?) rl
			JOIN factions f ON f.id = rl.owner_id
			JOIN roots r ON r.round_id = f.root_id
			WHERE r.date BETWEEN ? AND ?
			  AND f.root_id BETWEEN ? AND ?
			  AND rl.mind_ckey <> ''
			  AND f.faction_name NOT IN ?
		)
		SELECT rl.mind_ckey AS ckey, COALESCE(SUM(ci.victims_number), 0)::int AS val
		FROM changeling_infos ci
		JOIN yr_roles rl ON rl.id = ci.role_id
		GROUP BY rl.mind_ckey
		HAVING COALESCE(SUM(ci.victims_number), 0) > 0;
	`, source, dateFrom, dateTo, bounds.MinID, bounds.MaxID, NonAntagFactions()).Scan(&lingRows)
	lingEntries := make([]peerIntEntry, 0, len(lingRows))
	for _, lr := range lingRows {
		lingEntries = append(lingEntries, peerIntEntry{name: lr.Ckey, isChar: characters, val: lr.Val})
	}
	dists.LingVictims = buildRankedIntDist(lingEntries, 1, 1, 1)

	return antagRoundEntries
}

type damageCreditRow struct {
	Ckey, CharName string
	Credits        int
}

func setDamageCredits(dists *YearDistributions, dmgPeerRows []damageCreditRow, conflicts map[string]bool, entityFor func(string, string) (string, string)) {
	dmgPlayerSum := make(map[string]int, len(dmgPeerRows))
	dmgPlayerDisp := make(map[string]string, len(dmgPeerRows))
	dmgCharSum := make(map[string]int, len(dmgPeerRows))
	dmgCharDisp := make(map[string]string, len(dmgPeerRows))
	for _, dr := range dmgPeerRows {
		if dr.Credits <= 0 {
			continue
		}
		cleanName := CleanText(dr.CharName)
		charKey := strings.ToLower(cleanName)
		pKey, pDisp := "", ""
		if dr.Ckey != "" {
			pKey, pDisp = "ckey:"+dr.Ckey, dr.Ckey
		} else if charKey != "" && !conflicts[charKey] {
			pKey, pDisp = entityFor(charKey, cleanName)
		}
		if pKey != "" {
			if dmgPlayerDisp[pKey] == "" {
				dmgPlayerDisp[pKey] = pDisp
			}
			dmgPlayerSum[pKey] += dr.Credits
		}
		if charKey != "" && !conflicts[charKey] && !isStationMobOrJunk(cleanName) {
			if dmgCharDisp[charKey] == "" {
				dmgCharDisp[charKey] = cleanName
			}
			dmgCharSum[charKey] += dr.Credits
		}
	}
	dmgEntries := make([]peerIntEntry, 0, len(dmgPlayerSum))
	for k, dmg := range dmgPlayerSum {
		dmgEntries = append(dmgEntries, peerIntEntry{name: dmgPlayerDisp[k], val: dmg, isChar: !strings.HasPrefix(k, "ckey:")})
	}
	dists.MostDamagedCount = buildRankedIntDist(dmgEntries, 1, 1, 1)
	dmgCharEntries := make([]peerIntEntry, 0, len(dmgCharSum))
	for k, dmg := range dmgCharSum {
		dmgCharEntries = append(dmgCharEntries, peerIntEntry{name: dmgCharDisp[k], val: dmg, isChar: true})
	}
	dists.CharMostDamagedCount = buildRankedIntDist(dmgCharEntries, 1, 1, 1)

	dists.DamageCredits = dmgPlayerSum
	dists.CharDamageCredits = dmgCharSum
}
