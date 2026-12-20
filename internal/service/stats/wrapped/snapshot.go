package wrapped

import (
	"bytes"
	"compress/gzip"
	"crypto/sha256"
	"encoding/gob"
	"encoding/hex"
	"fmt"
	"io"
	"log"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"

	"ssstatistics/internal/domain"
	"ssstatistics/internal/errodb"
	r "ssstatistics/internal/repository"
)

const (
	snapshotKindServer = "server"
	snapshotKindErro   = "erro"

	serverSnapshotSchemaVersion = 10
	erroSnapshotSchemaVersion   = 5

	erroMySQLRefreshTTL = 30 * 24 * time.Hour
	closedYearCacheTTL  = 24 * time.Hour
)

func shouldRefreshErroMySQL(tag string, year int, updatedAt, now time.Time) bool {
	return tag == "mysql" && year >= now.Year() && !updatedAt.IsZero() && now.Sub(updatedAt) >= erroMySQLRefreshTTL
}

type flightCall[V any] struct {
	done chan struct{}
	val  V
	err  error
}

type flightGroup[K comparable, V any] struct {
	mu    sync.Mutex
	calls map[K]*flightCall[V]
}

// Do deduplicates concurrent work for the same key, sharing the result across callers.
func (g *flightGroup[K, V]) Do(key K, fn func() (V, error)) (val V, err error, shared bool) {
	g.mu.Lock()
	if g.calls == nil {
		g.calls = make(map[K]*flightCall[V])
	}
	if call, ok := g.calls[key]; ok {
		g.mu.Unlock()
		<-call.done
		return call.val, call.err, true
	}
	call := &flightCall[V]{done: make(chan struct{})}
	g.calls[key] = call
	g.mu.Unlock()

	defer func() {
		g.mu.Lock()
		delete(g.calls, key)
		g.mu.Unlock()
		close(call.done)
	}()

	call.val, call.err = fn()
	return call.val, call.err, false
}

var (
	serverFlight   flightGroup[int, cachedServerWrapped]
	playerFlight   flightGroup[string, *PlayerWrappedResponse]
	erroFlight     flightGroup[int, *ErroYearBundle]
	discoverFlight flightGroup[string, *PlayerCharactersResponse]

	bgRefreshMu     sync.Mutex
	bgRefreshActive = make(map[int]bool)
)

type serverSnapshotPayload struct {
	Data  *ServerWrappedResponse
	Dists *YearDistributions
}

func encodeGobGzip(v any) ([]byte, error) {
	var buf bytes.Buffer
	gz, err := gzip.NewWriterLevel(&buf, gzip.DefaultCompression)
	if err != nil {
		return nil, err
	}
	if err := gob.NewEncoder(gz).Encode(v); err != nil {
		_ = gz.Close()
		return nil, err
	}
	if err := gz.Close(); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

func decodeGobGzip(raw []byte, dst any) error {
	gz, err := gzip.NewReader(bytes.NewReader(raw))
	if err != nil {
		return err
	}
	defer gz.Close()
	return gob.NewDecoder(gz).Decode(dst)
}

func ensureSlice[T any](s *[]T) {
	if *s == nil {
		*s = []T{}
	}
}

func normalizeTelemetry(tel *ServerTelemetry) {
	if tel == nil || !tel.Available {
		return
	}
	ensureSlice(&tel.Radio.Channels)
	ensureSlice(&tel.Chemicals.TopChemicals)
	ensureSlice(&tel.Robotics.CyborgModules)
	ensureSlice(&tel.Robotics.MechsBuilt)
	ensureSlice(&tel.Lobby.TopDemand)
	ensureSlice(&tel.Lobby.TopBanned)
	ensureSlice(&tel.Culture.TopReligions)
	ensureSlice(&tel.Culture.TopDeities)
	ensureSlice(&tel.Culture.NuclearWars)
	ensureSlice(&tel.DeadliestRooms)
	ensureSlice(&tel.Arena.TopKillers)
	ensureSlice(&tel.Arena.TopVictims)
	ensureSlice(&tel.Arena.TopKD)
}

func cleanLibraryBooks(books []errodb.LibraryBook) []errodb.LibraryBook {
	if len(books) == 0 {
		return books
	}
	out := make([]errodb.LibraryBook, 0, len(books))
	for _, b := range books {
		b.Title = errodb.CleanLibraryText(b.Title)
		if b.Title == "" {
			continue
		}
		b.Author = errodb.CleanLibraryText(b.Author)
		out = append(out, b)
	}
	return out
}

func normalizeCommunity(c *errodb.CommunityStats) {
	if c == nil {
		return
	}
	if c.Bans != nil {
		if c.Bans.ByType == nil {
			c.Bans.ByType = make(map[string]int)
		}
		if c.Bans.ByJob == nil {
			c.Bans.ByJob = make(map[string]int)
		}
	}
	c.FeaturedBooks = cleanLibraryBooks(c.FeaturedBooks)
	c.RecentBooks = cleanLibraryBooks(c.RecentBooks)
}

// normalizeServerWrappedResponse restores non-nil empty slices/maps after gob decoding
// so JSON serialization matches freshly computed responses ([] instead of null).
func normalizeServerWrappedResponse(resp *ServerWrappedResponse) {
	if resp == nil {
		return
	}
	normalizeCommunity(resp.Community)

	ensureSlice(&resp.MonthlyActivity)
	ensureSlice(&resp.HourlyActivity)
	ensureSlice(&resp.Servers)
	ensureSlice(&resp.TopMaps)
	ensureSlice(&resp.TopModes)
	ensureSlice(&resp.Chronicles)

	ensureSlice(&resp.Heatmap.Maps)
	for i := range resp.Heatmap.Maps {
		m := &resp.Heatmap.Maps[i]
		ensureSlice(&m.DeathPoints)
		ensureSlice(&m.AntagDeathPoints)
		ensureSlice(&m.SecDeathPoints)
		ensureSlice(&m.ExplosionPoints)
		ensureSlice(&m.HeavyExplosionPoints)
		ensureSlice(&m.EMPPoints)
		ensureSlice(&m.DeathHotspots)
		ensureSlice(&m.AntagHotspots)
		ensureSlice(&m.SecHotspots)
		ensureSlice(&m.ExplosionHotspots)
		ensureSlice(&m.HeavyExpHotspots)
		ensureSlice(&m.EMPHotspots)
		ensureSlice(&m.Safety.SafeZones)
		ensureSlice(&m.Safety.DeathSafeZones)
		ensureSlice(&m.Safety.HazardSafeZones)
		ensureSlice(&m.Safety.SafestRooms)
	}
	ensureSlice(&resp.Heatmap.DeathPoints)
	ensureSlice(&resp.Heatmap.ExplosionPoints)
	ensureSlice(&resp.Heatmap.EMPPoints)
	ensureSlice(&resp.Heatmap.ShiftTimeline.Buckets)

	normalizeTelemetry(&resp.Telemetry)

	ensureSlice(&resp.AntagMeta.TeamFactions)
	ensureSlice(&resp.AntagMeta.SoloRoles)
	ensureSlice(&resp.AntagMeta.TopUplinkItems)
	ensureSlice(&resp.AntagMeta.TopLingPowers)
	ensureSlice(&resp.AntagMeta.TopWizardSpells)
	ensureSlice(&resp.AntagMeta.Cult.TopRites)
	ensureSlice(&resp.AntagMeta.Cult.TopAspects)
	ensureSlice(&resp.AntagMeta.TopStealTargets)

	ensureSlice(&resp.Democracy.ModeVotes)
	ensureSlice(&resp.Democracy.CustomPolls)
	ensureSlice(&resp.Democracy.Ratings)
	ensureSlice(&resp.Democracy.BestRatedModes)
	ensureSlice(&resp.Democracy.WorstRatedModes)
	ensureSlice(&resp.Democracy.TopRatedRounds)

	for i := range resp.HallOfFame.JobLeaders {
		ensureSlice(&resp.HallOfFame.JobLeaders[i].Leaders)
	}
	for i := range resp.HallOfFame.Nominations {
		ensureSlice(&resp.HallOfFame.Nominations[i].Leaders)
	}
	ensureSlice(&resp.HallOfFame.TopWorkaholics)
	ensureSlice(&resp.HallOfFame.TopVictims)
	ensureSlice(&resp.HallOfFame.TopKillers)
	ensureSlice(&resp.HallOfFame.BestWinrateCkey)
	ensureSlice(&resp.HallOfFame.MostActiveAntag)
	ensureSlice(&resp.HallOfFame.Species)
	ensureSlice(&resp.HallOfFame.Departments)
	ensureSlice(&resp.HallOfFame.Medals)
	ensureSlice(&resp.HallOfFame.Achievements)
	ensureSlice(&resp.HallOfFame.LastPhrases)
	ensureSlice(&resp.HallOfFame.CentcommVerdicts)
	ensureSlice(&resp.HallOfFame.TopCaptains)
	ensureSlice(&resp.HallOfFame.DeadliestJobs)
	ensureSlice(&resp.HallOfFame.SafestJobs)
}

func normalizeCrewDistSet(set *CrewDistSet) *CrewDistSet {
	if set == nil {
		return newCrewDistSet()
	}
	if set.JobShifts == nil {
		set.JobShifts = make(map[string]*RankedDist)
	}
	if set.DeptShifts == nil {
		set.DeptShifts = make(map[string]*RankedDist)
	}
	return set
}

func normalizeYearDistributions(d *YearDistributions) {
	if d == nil {
		return
	}
	d.PlayerCrew = normalizeCrewDistSet(d.PlayerCrew)
	d.CharCrew = normalizeCrewDistSet(d.CharCrew)
	if d.AntagRoleCounts == nil {
		d.AntagRoleCounts = make(map[string]*RankedDist)
	}
}

func normalizeErroYearBundle(b *ErroYearBundle) {
	if b == nil {
		return
	}
	normalizeCommunity(&b.Community)
	normalizeTelemetry(&b.Telemetry)
	if b.CharDeathRooms == nil {
		b.CharDeathRooms = make(map[string]map[string]int)
	}
	if b.ArenaPlayers == nil {
		b.ArenaPlayers = make(map[string]*arenaPlayerAgg)
	}
	if b.MapRooms == nil {
		b.MapRooms = make(map[string][]ErroRoomAgg)
	}
	if b.MapRoomCoords == nil {
		b.MapRoomCoords = make(map[string][]ErroCoordLabel)
	}
}

func persistentSnapshotsEnabled() bool {
	if r.Database == nil {
		return false
	}
	erroCfgMu.RLock()
	override := erroCSVDirOverride
	erroCfgMu.RUnlock()
	return override == ""
}

func hashCSVDirFingerprint(dir string) string {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return ""
	}
	var names []string
	for _, e := range entries {
		if e.IsDir() {
			continue
		}
		if strings.HasSuffix(strings.ToLower(e.Name()), ".csv") {
			names = append(names, e.Name())
		}
	}
	if len(names) == 0 {
		return ""
	}
	sort.Strings(names)
	h := sha256.New()
	for _, name := range names {
		f, err := os.Open(filepath.Join(dir, name))
		if err != nil {
			return ""
		}
		digest := sha256.New()
		_, err = io.Copy(digest, f)
		f.Close()
		if err != nil {
			return ""
		}
		fmt.Fprintf(h, "%q:%x;", name, digest.Sum(nil))
	}
	sum := h.Sum(nil)
	return hex.EncodeToString(sum)
}

func currentErroSourceTag(year int) string {
	_ = year
	erroCfgMu.RLock()
	overrideDir := erroCSVDirOverride
	erroCfgMu.RUnlock()
	if overrideDir != "" && dirExists(overrideDir) {
		return "csv:" + hashCSVDirFingerprint(overrideDir)
	}

	if envDir := strings.TrimSpace(os.Getenv("WRAPPED_ERRO_CSV_DIR")); envDir != "" && dirExists(envDir) {
		return "csv:" + hashCSVDirFingerprint(envDir)
	}

	cfgPath := strings.TrimSpace(os.Getenv("WRAPPED_ERRO_CONFIG"))
	if cfgPath == "" {
		cfgPath = "config/online_stats.yaml"
	}
	if fileExists(cfgPath) {
		cfg, err := errodb.LoadDBConfig(cfgPath)
		if err == nil && (cfg.SSHHost != "" || (cfg.Host != "" && cfg.User != "")) {
			return "mysql"
		}
	}

	if dirExists(localDevErroCSVDir) {
		return "csv:" + hashCSVDirFingerprint(localDevErroCSVDir)
	}

	return "none"
}

func currentServerSourceTag(year int) string {
	erroTag := currentErroSourceTag(year)
	if erroTag == "mysql" && archiveFallbackEnabled() {
		erroTag += ":archive-fallback"
	}
	statsDir := strings.TrimSpace(os.Getenv("WRAPPED_ERRO_STATS_DIR"))
	if statsDir == "" {
		statsDir = "config/erro_stats"
	}
	if r.Database == nil {
		return ""
	}
	revision, err := databaseRevision(year)
	if err != nil {
		log.Printf("[wrapped] failed to check source revision for %d", year)
		return ""
	}
	return reportFingerprint(year, calculationHash(), revision, erroTag, hashCSVDirFingerprint(statsDir))
}

func nextServerCacheExpiry(year int) time.Time {
	if year < time.Now().Year() {
		return time.Now().Add(closedYearCacheTTL)
	}
	return time.Now().Add(serverCacheTTL)
}

func loadServerSnapshotWithBounds(year int, dateFrom, dateTo string) (roundBounds, *domain.WrappedSnapshot) {
	if r.Database == nil {
		return roundBounds{MinID: 0, MaxID: -1}, nil
	}

	var row struct {
		MinID            int32
		MaxID            int32
		Cnt              int
		SchemaVersion    int
		SourceMaxRoundID int32
		SourceRoundCount int
		SourceTag        string
		Payload          []byte
		UpdatedAt        time.Time
	}
	err := r.Database.Raw(`
		WITH cur AS (
			SELECT COALESCE(MIN(round_id), 0)::int AS min_id,
			       COALESCE(MAX(round_id), 0)::int AS max_id,
			       COUNT(*)::int AS cnt
			FROM roots
			WHERE date BETWEEN ? AND ?
		)
		SELECT cur.min_id, cur.max_id, cur.cnt,
		       COALESCE(ws.schema_version, 0)::int AS schema_version,
		       COALESCE(ws.source_max_round_id, 0)::int AS source_max_round_id,
		       COALESCE(ws.source_round_count, 0)::int AS source_round_count,
		       COALESCE(ws.source_tag, '') AS source_tag,
		       ws.payload,
		       ws.updated_at
		FROM cur
		LEFT JOIN wrapped_snapshots ws ON ws.kind = ? AND ws.year = ?;
	`, dateFrom, dateTo, snapshotKindServer, year).Scan(&row).Error
	if err != nil {
		return getYearRoundBounds(dateFrom, dateTo), nil
	}

	bounds := roundBounds{MinID: row.MinID, MaxID: row.MaxID, Count: row.Cnt}
	if bounds.Count == 0 {
		bounds = roundBounds{MinID: 0, MaxID: -1, Count: 0}
	}
	if len(row.Payload) == 0 {
		return bounds, nil
	}

	return bounds, &domain.WrappedSnapshot{
		Kind:             snapshotKindServer,
		Year:             year,
		SchemaVersion:    row.SchemaVersion,
		SourceMaxRoundID: row.SourceMaxRoundID,
		SourceRoundCount: row.SourceRoundCount,
		SourceTag:        row.SourceTag,
		Payload:          row.Payload,
		UpdatedAt:        row.UpdatedAt,
	}
}

func loadErroSnapshot(year int) *domain.WrappedSnapshot {
	if r.Database == nil {
		return nil
	}
	var snap domain.WrappedSnapshot
	err := r.Database.Raw(`
		SELECT kind, year, schema_version, source_max_round_id, source_round_count, source_tag, payload, updated_at
		FROM wrapped_snapshots
		WHERE kind = ? AND year = ?;
	`, snapshotKindErro, year).Scan(&snap).Error
	if err != nil || len(snap.Payload) == 0 {
		return nil
	}
	return &snap
}

func saveWrappedSnapshot(snap domain.WrappedSnapshot) {
	if !persistentSnapshotsEnabled() || len(snap.Payload) == 0 {
		return
	}
	if snap.UpdatedAt.IsZero() {
		snap.UpdatedAt = time.Now().UTC()
	}
	err := r.Database.Exec(`
		INSERT INTO wrapped_snapshots (kind, year, schema_version, source_max_round_id, source_round_count, source_tag, payload, updated_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?)
		ON CONFLICT (kind, year) DO UPDATE SET
			schema_version = EXCLUDED.schema_version,
			source_max_round_id = EXCLUDED.source_max_round_id,
			source_round_count = EXCLUDED.source_round_count,
			source_tag = EXCLUDED.source_tag,
			payload = EXCLUDED.payload,
			updated_at = EXCLUDED.updated_at;
	`, snap.Kind, snap.Year, snap.SchemaVersion, snap.SourceMaxRoundID, snap.SourceRoundCount, snap.SourceTag, snap.Payload, snap.UpdatedAt).Error
	if err != nil && !strings.Contains(strings.ToLower(err.Error()), "read-only") {
		log.Printf("[wrapped] failed to persist snapshot kind=%s year=%d: %v\n", snap.Kind, snap.Year, err)
	}
}

func invalidateYearPlayerCaches(year int) {
	prefix := fmt.Sprintf("%d|", year)

	playerCacheMu.Lock()
	for k := range playerCache {
		if strings.HasPrefix(k, prefix) {
			delete(playerCache, k)
		}
	}
	playerCacheMu.Unlock()

	discoverCacheMu.Lock()
	for k := range discoverCache {
		if strings.HasPrefix(k, prefix) {
			delete(discoverCache, k)
		}
	}
	discoverCacheMu.Unlock()
}

// RefreshCurrentYearSnapshots checks whether the newest year's server/ERRO snapshots
// are stale and recomputes them in the background updater pipeline.
func RefreshCurrentYearSnapshots() []string {
	if r.Database == nil {
		return nil
	}
	year := DefaultYear()
	dateFrom, dateTo, _ := YearDateRange(year)
	bounds, snap := loadServerSnapshotWithBounds(year, dateFrom, dateTo)
	tag := currentServerSourceTag(year)
	if tag == "" {
		return []string{"[wrapped] source revision unavailable"}
	}

	if snap != nil &&
		snap.SchemaVersion == serverSnapshotSchemaVersion &&
		snap.SourceRoundCount == bounds.Count &&
		snap.SourceMaxRoundID == bounds.MaxID &&
		snap.SourceTag == tag {
		return []string{fmt.Sprintf("[wrapped] Snapshots for year %d are up to date", year)}
	}

	entry, err, _ := serverFlight.Do(year, func() (cachedServerWrapped, error) {
		return computeAndStoreServerWrapped(year, nil, nil)
	})
	if err != nil {
		return []string{fmt.Sprintf("[wrapped] Failed to refresh snapshots for year %d: %v", year, err)}
	}
	invalidateYearPlayerCaches(year)
	return []string{fmt.Sprintf("[wrapped] Refreshed snapshots for year %d (rounds=%d)", year, entry.roundCount)}
}

func archiveFallbackEnabled() bool {
	return os.Getenv("WRAPPED_ERRO_ARCHIVE_FALLBACK") == "1" && persistentSnapshotsEnabled()
}

// A partial CSV archive is only suitable for the two public lists. Never supply
// archived accounts, rankings or a complete telemetry bundle to live reports.
func archivedStationLists(year int, snap *domain.WrappedSnapshot) ServerTelemetry {
	if snap == nil || snap.Kind != snapshotKindErro || snap.Year != year || snap.UpdatedAt.IsZero() ||
		!strings.HasPrefix(snap.SourceTag, "csv:") || (snap.SchemaVersion < 3 || snap.SchemaVersion > erroSnapshotSchemaVersion) {
		return ServerTelemetry{}
	}
	var saved struct {
		Telemetry struct {
			Available bool
			Chemicals ChemicalTelemetry
			Lobby     LobbyTelemetry
		}
	}
	if decodeGobGzip(snap.Payload, &saved) != nil || !saved.Telemetry.Available {
		return ServerTelemetry{}
	}
	t := saved.Telemetry
	if len(t.Chemicals.TopChemicals) == 0 && len(t.Lobby.TopDemand) == 0 {
		return ServerTelemetry{}
	}
	return ServerTelemetry{
		ArchivedAt: snap.UpdatedAt.UTC().Format("2006-01-02"),
		Chemicals:  t.Chemicals,
		Lobby:      LobbyTelemetry{TopDemand: t.Lobby.TopDemand, TotalDemand: t.Lobby.TotalDemand},
	}
}
