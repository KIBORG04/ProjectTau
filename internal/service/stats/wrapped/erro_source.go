package wrapped

import (
	"log"
	"math"
	"os"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"ssstatistics/internal/domain"
	"ssstatistics/internal/errodb"
)

// An explicit aggregate directory (WRAPPED_ERRO_STATS_DIR) or local config/erro_stats
// preview directory takes precedence over local dev CSVs, while live MySQL remains
// authoritative and is only supplemented for missing views.
func stationCommunity(bundle *ErroYearBundle, year int) *errodb.CommunityStats {
	var data errodb.CommunityStats
	source := ""
	if bundle != nil {
		data = bundle.Community
		source = bundle.Telemetry.Source
	}

	erroCfgMu.RLock()
	csvOverride := erroCSVDirOverride
	erroCfgMu.RUnlock()

	dir := strings.TrimSpace(os.Getenv("WRAPPED_ERRO_STATS_DIR"))
	statsOverride := dir != ""
	if !statsOverride {
		dir = "config/erro_stats"
	}
	if dirExists(dir) {
		fallback := errodb.LoadCommunityCSV(dir, year)
		preferFallback := statsOverride || (source != "mysql" && csvOverride == "")
		if preferFallback {
			data, fallback = fallback, data
		}
		if data.Monthly == nil {
			data.Monthly = fallback.Monthly
		}
		if data.PrevYearNewPlayers == 0 {
			data.PrevYearNewPlayers = fallback.PrevYearNewPlayers
		}
		if data.Cohorts == nil {
			data.Cohorts = fallback.Cohorts
		}
		if data.PrevYearActivePlayers == 0 {
			data.PrevYearActivePlayers = fallback.PrevYearActivePlayers
		}
		if data.Bans == nil {
			data.Bans = fallback.Bans
		} else if fallback.Bans != nil {
			if len(data.Bans.ByType) == 0 && len(fallback.Bans.ByType) > 0 {
				data.Bans.ByType = fallback.Bans.ByType
				data.Bans.RawRows = fallback.Bans.RawRows
				data.Bans.Unbanned = fallback.Bans.Unbanned
				data.Bans.Minutes = fallback.Bans.Minutes
				data.Bans.Rookies = fallback.Bans.Rookies
				data.Bans.Veterans = fallback.Bans.Veterans
			}
			if len(data.Bans.ByJobDetail) == 0 && len(fallback.Bans.ByJobDetail) > 0 {
				data.Bans.ByJobDetail = fallback.Bans.ByJobDetail
				data.Bans.ByJob = make(map[string]int, len(fallback.Bans.ByJobDetail))
				for job, st := range fallback.Bans.ByJobDetail {
					data.Bans.ByJob[job] = st.Total
				}
			} else if len(data.Bans.ByJob) == 0 && len(fallback.Bans.ByJob) > 0 {
				data.Bans.ByJob = fallback.Bans.ByJob
			}
		}
		if data.Whitelist == nil {
			data.Whitelist = fallback.Whitelist
		}
		if data.Library == nil {
			data.Library = fallback.Library
		}
		if len(data.FeaturedBooks) == 0 {
			data.FeaturedBooks = fallback.FeaturedBooks
		}
		if len(data.RecentBooks) == 0 {
			data.RecentBooks = fallback.RecentBooks
		}
	}
	if data.Empty() {
		return nil
	}
	return &data
}

const (
	defaultErroConfigPath  = "config/online_stats.yaml"
	defaultLocalErroCSVDir = "config/erro_csv"
)

type erroSourceKind int

const (
	erroSourceNone erroSourceKind = iota
	erroSourceCSV
	erroSourceMySQL
)

type erroSourceSpec struct {
	kind           erroSourceKind
	dir            string
	cfgPath        string
	cfg            *errodb.DBConfig
	cfgErr         error
	fromDefaultDir bool
}

func resolveErroSource() erroSourceSpec {
	// 1. Programmatic CSV override (tests/debug)
	erroCfgMu.RLock()
	overrideDir := erroCSVDirOverride
	erroCfgMu.RUnlock()
	if overrideDir != "" {
		return erroSourceSpec{kind: erroSourceCSV, dir: overrideDir}
	}

	// 2. Explicit env var CSV dir (never falls through to MySQL, even if missing)
	if envDir := strings.TrimSpace(os.Getenv("WRAPPED_ERRO_CSV_DIR")); envDir != "" {
		return erroSourceSpec{kind: erroSourceCSV, dir: envDir}
	}

	// 3. Production SSH+MySQL config (reusing config/online_stats.yaml)
	cfgPath := strings.TrimSpace(os.Getenv("WRAPPED_ERRO_CONFIG"))
	if cfgPath == "" {
		cfgPath = defaultErroConfigPath
	}
	var cfgErr error
	if fileExists(cfgPath) {
		cfg, err := errodb.LoadDBConfig(cfgPath)
		if err != nil {
			cfgErr = err
		} else if cfg.SSHHost != "" || (cfg.Host != "" && cfg.User != "") {
			return erroSourceSpec{kind: erroSourceMySQL, cfgPath: cfgPath, cfg: cfg}
		}
	}

	// 4. Local repo-relative dev fallback when prod online_stats.yaml is absent/unconfigured
	if dirExists(defaultLocalErroCSVDir) {
		return erroSourceSpec{
			kind:           erroSourceCSV,
			dir:            defaultLocalErroCSVDir,
			cfgPath:        cfgPath,
			cfgErr:         cfgErr,
			fromDefaultDir: true,
		}
	}

	return erroSourceSpec{kind: erroSourceNone, cfgPath: cfgPath, cfgErr: cfgErr}
}

var (
	jobPrefRegex    = regexp.MustCompile(`\|([^|]+)\|HIGH=(\d+)\|MEDIUM=(\d+)\|LOW=(\d+)\|NEVER=(\d+)\|BANNED=(\d+)\|YOUNG=(\d+)\|`)
	nuclearWarRegex = regexp.MustCompile(`(?i)Declared by\s+([^/\s]+)(?:/\(([^)]*)\))?`)
)

type arenaPlayerAgg struct {
	Kills     int
	Deaths    int
	SelfKills int
	Nemesis   map[string]int
	Victims   map[string]int
}

// ErroRoomAgg holds aggregated Z=2 room death counts, distinct rounds, and centroid per station map.
type ErroRoomAgg struct {
	RawName          string
	MapName          string
	TotalDeaths      int
	DeathRounds      int
	RoundIDs         []int32
	RoundDeathCounts map[int32]int
	CentroidX        int
	CentroidY        int
}

// ErroCoordLabel maps an observed Z=2 tile coordinate to its dominant compartment name.
type ErroCoordLabel struct {
	X    int
	Y    int
	Room string
}

// ErroYearBundle holds cached server telemetry and O(1) per-player/per-character lookups
// derived from erro_round, erro_feedback, and erro_death for a single calendar year.
type ErroYearBundle struct {
	Community       errodb.CommunityStats
	Telemetry       ServerTelemetry
	CharDeathRooms  map[string]map[string]int
	ArenaPlayers    map[string]*arenaPlayerAgg
	ArenaKillsDist  *RankedDist
	ArenaDeathsDist *RankedDist
	MapRooms        map[string][]ErroRoomAgg
	MapRoomCoords   map[string][]ErroCoordLabel
}

type cachedErroBundle struct {
	bundle     *ErroYearBundle
	retryAfter time.Time
	sourceTag  string
	updatedAt  time.Time
}

var (
	erroCfgMu          sync.RWMutex
	erroCSVDirOverride string

	erroCacheMu sync.RWMutex
	erroCache   = make(map[int]cachedErroBundle)

	bgErroRefreshMu     sync.Mutex
	bgErroRefreshActive = make(map[int]bool)
)

// SetErroCSVDir sets an explicit CSV directory override (primarily for tests and local debugging)
// and clears the erro telemetry cache + wrapped caches so subsequent calls reload cleanly.
func SetErroCSVDir(dir string) {
	erroCfgMu.Lock()
	erroCSVDirOverride = strings.TrimSpace(dir)
	erroCfgMu.Unlock()
	ClearErroCache()
}

// ClearErroCache clears the cached erro_* bundles and server/player/discover wrapped caches.
func ClearErroCache() {
	prepared.Store(nil)
	erroCacheMu.Lock()
	erroCache = make(map[int]cachedErroBundle)
	erroCacheMu.Unlock()

	serverCacheMu.Lock()
	serverCache = make(map[int]cachedServerWrapped)
	serverCacheMu.Unlock()

	yearsCacheMu.Lock()
	yearsCache = nil
	yearsCacheUntil = time.Time{}
	yearsCacheMu.Unlock()

	playerCacheMu.Lock()
	playerCache = make(map[string]cachedPlayerWrapped)
	playerCacheMu.Unlock()

	discoverCacheMu.Lock()
	discoverCache = make(map[string]cachedDiscoverChars)
	discoverCacheMu.Unlock()

	clearSearchCaches()
}

func dirExists(path string) bool {
	if path == "" {
		return false
	}
	info, err := os.Stat(path)
	return err == nil && info.IsDir()
}

func fileExists(path string) bool {
	if path == "" {
		return false
	}
	info, err := os.Stat(path)
	return err == nil && !info.IsDir()
}

func loadErroYearRaw(year int) (*errodb.YearRawData, error) {
	src := resolveErroSource()
	if src.cfgErr != nil {
		log.Printf("[wrapped] failed to parse %s: %v\n", src.cfgPath, src.cfgErr)
	}
	switch src.kind {
	case erroSourceCSV:
		if src.fromDefaultDir {
			log.Printf("[wrapped] errodb: using local CSV dir %s for year %d\n", src.dir, year)
		}
		return errodb.LoadYearDataFromCSVDir(src.dir, year)
	case erroSourceMySQL:
		return errodb.FetchYearDataFromMySQL(src.cfg, year)
	default:
		return nil, nil
	}
}

// Check files during station refresh, not on every profile lookup.
// An empty CSV directory may be between exports. Retain the last good bundle.
func checkErroSource(year int) {
	tag := currentErroSourceTag(year)
	if tag == "csv:" {
		return
	}
	erroCacheMu.Lock()
	if old, ok := erroCache[year]; ok && old.sourceTag != tag {
		delete(erroCache, year)
	}
	erroCacheMu.Unlock()
}

// GetErroYearBundle keeps nonempty telemetry and lookup maps in memory until cleared.
// Returns nil on graceful degradation (no CSV/MySQL configured or transient error).
func GetErroYearBundle(year int) *ErroYearBundle {
	now := time.Now()
	erroCacheMu.RLock()
	entry := erroCache[year]
	erroCacheMu.RUnlock()
	if entry.bundle != nil || now.Before(entry.retryAfter) {
		if entry.bundle != nil && shouldRefreshErroMySQL(entry.sourceTag, year, entry.updatedAt, now) {
			triggerBackgroundErroRefresh(year)
		}
		return entry.bundle
	}

	if persistentSnapshotsEnabled() {
		tag := currentErroSourceTag(year)
		if snap := loadErroSnapshot(year); snap != nil && snap.SchemaVersion == erroSnapshotSchemaVersion && snap.SourceTag == tag {
			var bundle ErroYearBundle
			if err := decodeGobGzip(snap.Payload, &bundle); err == nil {
				normalizeErroYearBundle(&bundle)
				erroCacheMu.Lock()
				erroCache[year] = cachedErroBundle{
					bundle:    &bundle,
					sourceTag: tag,
					updatedAt: snap.UpdatedAt,
				}
				erroCacheMu.Unlock()

				if shouldRefreshErroMySQL(tag, year, snap.UpdatedAt, now) {
					triggerBackgroundErroRefresh(year)
				}
				return &bundle
			}
		}
	}

	bundle, _, _ := erroFlight.Do(year, func() (*ErroYearBundle, error) {
		return computeAndStoreErroBundle(year)
	})
	return bundle
}

func triggerBackgroundErroRefresh(year int) {
	bgErroRefreshMu.Lock()
	if bgErroRefreshActive[year] {
		bgErroRefreshMu.Unlock()
		return
	}
	bgErroRefreshActive[year] = true
	bgErroRefreshMu.Unlock()

	go func() {
		defer func() {
			bgErroRefreshMu.Lock()
			delete(bgErroRefreshActive, year)
			bgErroRefreshMu.Unlock()
		}()
		_, _, _ = erroFlight.Do(year, func() (*ErroYearBundle, error) {
			return computeAndStoreErroBundle(year)
		})
	}()
}

func computeAndStoreErroBundle(year int) (*ErroYearBundle, error) {
	tag := currentErroSourceTag(year)
	raw, err := loadErroYearRaw(year)
	if err != nil {
		log.Printf("[wrapped] errodb load failed for year %d (degrading gracefully): %v\n", year, err)
		erroCacheMu.Lock()
		erroCache[year] = cachedErroBundle{
			sourceTag: tag, retryAfter: time.Now().Add(5 * time.Minute),
		}
		erroCacheMu.Unlock()
		return nil, err
	}

	if raw == nil || (raw.Community.Empty() && len(raw.Rounds) == 0 && len(raw.Feedback) == 0 && len(raw.Deaths) == 0) {
		if tag == "mysql" {
			erroCacheMu.Lock()
			erroCache[year] = cachedErroBundle{
				sourceTag:  tag,
				retryAfter: time.Now().Add(30 * time.Minute),
			}
			erroCacheMu.Unlock()
		}
		return nil, nil
	}

	bundle := buildErroYearBundle(raw)
	now := time.Now().UTC()
	erroCacheMu.Lock()
	erroCache[year] = cachedErroBundle{
		bundle:    bundle,
		sourceTag: tag,
		updatedAt: now,
	}
	erroCacheMu.Unlock()

	if persistentSnapshotsEnabled() {
		if encoded, err := encodeGobGzip(bundle); err == nil {
			saveWrappedSnapshot(domain.WrappedSnapshot{
				Kind:          snapshotKindErro,
				Year:          year,
				SchemaVersion: erroSnapshotSchemaVersion,
				SourceTag:     tag,
				Payload:       encoded,
				UpdatedAt:     now,
			})
		}
	}

	return bundle, nil
}

func topMapCounts(m map[string]int, limit int) []NameCount {
	if len(m) == 0 {
		return []NameCount{}
	}
	out := make([]NameCount, 0, len(m))
	for k, v := range m {
		if v <= 0 || strings.TrimSpace(k) == "" {
			continue
		}
		out = append(out, NameCount{Name: k, Count: v})
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Count == out[j].Count {
			return out[i].Name < out[j].Name
		}
		return out[i].Count > out[j].Count
	})
	if limit > 0 && len(out) > limit {
		out = out[:limit]
	}
	return out
}

func buildRankedDistFromMap(m map[string]int, minVal int) *RankedDist {
	type pair struct {
		name string
		val  int
	}
	pairs := make([]pair, 0, len(m))
	sum := 0
	for k, v := range m {
		if v < minVal || k == "" {
			continue
		}
		pairs = append(pairs, pair{name: k, val: v})
		sum += v
	}
	if len(pairs) == 0 {
		return nil
	}
	sort.Slice(pairs, func(i, j int) bool {
		if pairs[i].val == pairs[j].val {
			return pairs[i].name < pairs[j].name
		}
		return pairs[i].val > pairs[j].val
	})
	vals := make([]int, len(pairs))
	for i, p := range pairs {
		vals[i] = p.val
	}
	podium, firstTied := buildPodium(
		len(pairs),
		func(i, j int) bool { return pairs[i].val == pairs[j].val },
		func(i, rank int) DistPodiumEntry {
			return DistPodiumEntry{Rank: rank, Name: pairs[i].name, Val: pairs[i].val}
		},
	)
	return &RankedDist{
		ValuesDesc: vals,
		Mean:       float64(sum) / float64(len(pairs)),
		LeaderName: pairs[0].name,
		LeaderVal:  pairs[0].val,
		Podium:     podium,
		FirstTied:  firstTied,
	}
}

func cleanReligionText(s string) string {
	s = CleanText(s)
	s = strings.ReplaceAll(s, `\'`, `'`)
	s = strings.ReplaceAll(s, `\"`, `"`)
	s = strings.TrimSpace(s)
	if utf8.RuneCountInString(s) < 2 {
		return ""
	}
	return s
}

func parseErroCoord(coord string) (x, y, z int, ok bool) {
	parts := strings.Split(coord, ",")
	if len(parts) < 3 {
		return 0, 0, 0, false
	}
	xv, err1 := strconv.Atoi(strings.TrimSpace(parts[0]))
	yv, err2 := strconv.Atoi(strings.TrimSpace(parts[1]))
	zv, err3 := strconv.Atoi(strings.TrimSpace(parts[2]))
	if err1 != nil || err2 != nil || err3 != nil {
		return 0, 0, 0, false
	}
	if xv < 1 || xv > 255 || yv < 1 || yv > 255 {
		return 0, 0, 0, false
	}
	return xv, yv, zv, true
}

func buildErroYearBundle(raw *errodb.YearRawData) *ErroYearBundle {
	b := &ErroYearBundle{
		Community:      raw.Community,
		CharDeathRooms: make(map[string]map[string]int),
		ArenaPlayers:   make(map[string]*arenaPlayerAgg),
		MapRooms:       make(map[string][]ErroRoomAgg),
		MapRoomCoords:  make(map[string][]ErroCoordLabel),
	}

	tel := ServerTelemetry{
		Source: raw.Source,
		Radio: RadioTelemetry{
			Channels: []NameCount{},
		},
		Chemicals: ChemicalTelemetry{
			TopChemicals: []NameCount{},
		},
		Robotics: RoboticsTelemetry{
			CyborgModules: []NameCount{},
			MechsBuilt:    []NameCount{},
		},
		Lobby: LobbyTelemetry{
			TopDemand: []NameCount{},
			TopBanned: []NameCount{},
		},
		Culture: StationCultureTelemetry{
			TopReligions: []NameCount{},
			TopDeities:   []NameCount{},
			NuclearWars:  []NuclearWarEvent{},
		},
		DeadliestRooms: []NameCount{},
		Arena: ServerArenaStats{
			TopKillers: []NameCount{},
			TopVictims: []NameCount{},
			TopKD:      []ArenaKDStat{},
		},
	}

	if len(raw.Rounds) == 0 && len(raw.Feedback) == 0 && len(raw.Deaths) == 0 {
		b.Telemetry = tel
		return b
	}
	tel.Available = true

	// 1. Aggregate erro_round
	var maxRoundTime time.Time
	for _, r := range raw.Rounds {
		if r.HasStart && r.StartAt.After(maxRoundTime) {
			maxRoundTime = r.StartAt
		} else if r.HasInit && r.InitAt.After(maxRoundTime) {
			maxRoundTime = r.InitAt
		}
	}
	crashCutoff := maxRoundTime.Add(-6 * time.Hour)

	var lobbySumMin float64
	var lobbyCount int
	for _, r := range raw.Rounds {
		es := strings.TrimSpace(r.EndState)
		if !r.HasStart && es == "" && !r.HasEnd && !r.HasShutdown {
			continue
		}
		tel.Reliability.TotalStarted++
		if r.HasInit && r.HasStart && !r.StartAt.Before(r.InitAt) {
			diffMin := r.StartAt.Sub(r.InitAt).Minutes()
			if diffMin >= 0 && diffMin <= 60 {
				lobbySumMin += diffMin
				lobbyCount++
			}
		}

		esLow := strings.ToLower(es)
		switch {
		case esLow == "proper completion":
			tel.Reliability.ProperCompletions++
		case esLow == "nuke":
			tel.Reliability.NukeCompletions++
		case esLow == "restart vote":
			tel.Reliability.RestartVotes++
		case strings.Contains(esLow, "admin reboot"):
			tel.Reliability.AdminReboots++
		case esLow == "graceful shutdown":
			tel.Reliability.GracefulShutdowns++
		case es == "" && r.HasStart && !r.HasEnd && !r.HasShutdown:
			if maxRoundTime.IsZero() || r.StartAt.Before(crashCutoff) {
				tel.Reliability.ServerCrashes++
			}
		}
	}
	if tel.Reliability.TotalStarted > 0 {
		up := 100.0 * float64(tel.Reliability.TotalStarted-tel.Reliability.ServerCrashes) / float64(tel.Reliability.TotalStarted)
		tel.Reliability.UptimePct = math.Round(up*10) / 10
	}
	if lobbyCount > 0 {
		tel.Reliability.AvgLobbyMin = math.Round((lobbySumMin/float64(lobbyCount))*10) / 10
	}

	// 2. Aggregate erro_feedback
	radioMap := make(map[string]int)
	chemMap := make(map[string]float64)
	lobbyDemandMap := make(map[string]int)
	lobbyBannedMap := make(map[string]int)
	cyborgModMap := make(map[string]int)
	mechMap := make(map[string]int)
	religionMap := make(map[string]int)
	deityMap := make(map[string]int)

	cyborgModuleLabels := map[string]string{
		"cyborg_miner":       "Шахтёрский",
		"cyborg_science":     "Научный",
		"cyborg_engineering": "Инженерный",
		"cyborg_security":    "СБ",
		"cyborg_medical":     "Медицинский",
		"cyborg_janitor":     "Уборщик",
		"cyborg_service":     "Сервисный",
		"cyborg_standard":    "Стандартный",
		"cyborg_peacekeeper": "Миротворец",
	}
	mechLabels := map[string]string{
		"mecha_odysseus_created":    "Odysseus",
		"mecha_ripley_created":      "Ripley",
		"mecha_ultra_created":       "Ultra",
		"mecha_firefighter_created": "Firefighter",
		"mecha_durand_created":      "Durand",
		"mecha_vindicator_created":  "Vindicator",
		"mecha_gygax_created":       "Gygax",
		"mecha_honker_created":      "H.O.N.K.",
	}

	type roundMetric struct {
		val int
		t   time.Time
	}
	endClientsByRound := make(map[int]roundMetric)
	endGhostsByRound := make(map[int]roundMetric)
	var endClientsFallbackSum, endClientsFallbackCnt int
	var endGhostsFallbackSum, endGhostsFallbackCnt int

	for _, f := range raw.Feedback {
		switch f.VarName {
		case "round_end_clients":
			if f.VarValue > 0 {
				if f.RoundID > 0 {
					prev, exists := endClientsByRound[f.RoundID]
					if !exists || !f.Time.Before(prev.t) {
						endClientsByRound[f.RoundID] = roundMetric{val: f.VarValue, t: f.Time}
					}
				} else {
					endClientsFallbackSum += f.VarValue
					endClientsFallbackCnt++
				}
			}
		case "round_end_ghosts":
			if f.VarValue >= 0 {
				if f.RoundID > 0 {
					prev, exists := endGhostsByRound[f.RoundID]
					if !exists || !f.Time.Before(prev.t) {
						endGhostsByRound[f.RoundID] = roundMetric{val: f.VarValue, t: f.Time}
					}
				} else {
					endGhostsFallbackSum += f.VarValue
					endGhostsFallbackCnt++
				}
			}
		case "radio_usage":
			for _, tok := range strings.Fields(f.Details) {
				idx := strings.LastIndex(tok, "-")
				if idx <= 0 {
					continue
				}
				code := strings.ToUpper(tok[:idx])
				val, err := strconv.Atoi(tok[idx+1:])
				if err != nil || val <= 0 {
					continue
				}
				switch code {
				case "PDA":
					tel.Radio.PDAMessages += val
				case "RC":
					tel.Radio.RequestConsoleMsgs += val
				default:
					radioMap[TranslateRadioChannel(code)] += val
					tel.Radio.TotalRadioMsgs += val
				}
			}
		case "chemical_reaction":
			for _, tok := range strings.Fields(f.Details) {
				idx := strings.LastIndex(tok, "|")
				if idx <= 0 {
					continue
				}
				chemID := strings.ToLower(strings.TrimSpace(tok[:idx]))
				amt, err := strconv.ParseFloat(tok[idx+1:], 64)
				if err != nil || amt <= 0 {
					continue
				}
				chemMap[chemID] += amt
			}
		case "job_preferences":
			for _, m := range jobPrefRegex.FindAllStringSubmatch(f.Details, -1) {
				if len(m) < 8 {
					continue
				}
				jobName := strings.TrimSpace(m[1])
				hi, _ := strconv.Atoi(m[2])
				ban, _ := strconv.Atoi(m[6])
				ruJob, _, _ := TranslateJobMeta(jobName)
				if hi > 0 {
					lobbyDemandMap[ruJob] += hi
					tel.Lobby.TotalDemand += hi
				}
				if ban > 0 {
					lobbyBannedMap[ruJob] += ban
				}
			}
		case "cyborg_frames_built":
			tel.Robotics.FramesBuilt += f.VarValue
		case "cyborg_birth":
			tel.Robotics.CyborgsBorn += f.VarValue
		case "cyborg_mmis_filled":
			tel.Robotics.MMIsFilled += f.VarValue
		case "cyborg_ais_created":
			tel.Robotics.AIsCreated += f.VarValue
		case "alert_comms_blue":
			tel.Culture.BlueAlerts += f.VarValue
		case "alert_comms_green":
			tel.Culture.GreenAlerts += f.VarValue
		case "alert_keycard_auth_red":
			tel.Culture.RedAlerts += f.VarValue
		case "ERT":
			tel.Culture.ERTDispatches++
		case "ahelp_handling":
			tel.Culture.AhelpsHandled += f.VarValue
		case "handcuffs":
			tel.Culture.LegcuffEvents += len(strings.Fields(f.Details))
		case "disposal_auto_flush":
			tel.Culture.DisposalFlushes += f.VarValue
		case "newscaster_channels":
			tel.Culture.NewscasterChannels += f.VarValue
		case "newscaster_stories":
			tel.Culture.NewscasterStories += f.VarValue
		case "newscaster_newspapers_printed":
			tel.Culture.NewspapersPrinted += f.VarValue
		case "arcade_win_normal":
			tel.Culture.ArcadeWinsNormal += f.VarValue
		case "arcade_win_emagged":
			tel.Culture.ArcadeWinsEmagged += f.VarValue
		case "arcade_loss_hp_normal", "arcade_loss_mana_normal", "arcade_loss_hp_emagged", "arcade_loss_mana_emagged":
			tel.Culture.ArcadeLossesTotal += f.VarValue
		case "religion_name":
			if clean := cleanReligionText(f.Details); clean != "" {
				religionMap[clean]++
			}
		case "religion_deity":
			if clean := cleanReligionText(f.Details); clean != "" {
				deityMap[clean]++
			}
		case "export_sold_amount":
			for _, tok := range strings.Fields(f.Details) {
				if idx := strings.LastIndex(tok, "|"); idx > 0 {
					if v, err := strconv.Atoi(tok[idx+1:]); err == nil && v > 0 {
						tel.Culture.CargoExportItems += v
					}
				}
			}
		case "export_sold_cost":
			for _, tok := range strings.Fields(f.Details) {
				if idx := strings.LastIndex(tok, "|"); idx > 0 {
					if v, err := strconv.Atoi(tok[idx+1:]); err == nil && v > 0 {
						tel.Culture.CargoExportCredits += v
					}
				}
			}
		case "NUCLEAR_WAR":
			rawDet := strings.TrimSpace(f.Details)
			ev := NuclearWarEvent{
				RoundID: int32(f.RoundID),
				Label:   rawDet,
			}
			if m := nuclearWarRegex.FindStringSubmatch(rawDet); len(m) >= 2 {
				ev.Ckey = NormalizeCkey(m[1])
				if len(m) >= 3 && strings.TrimSpace(m[2]) != "" {
					ev.Label = strings.TrimSpace(m[1]) + " (" + strings.TrimSpace(m[2]) + ")"
				} else {
					ev.Label = strings.TrimSpace(m[1])
				}
			}
			if ev.Label != "" {
				tel.Culture.NuclearWars = append(tel.Culture.NuclearWars, ev)
			}
		default:
			if lbl, ok := cyborgModuleLabels[f.VarName]; ok && f.VarValue > 0 {
				cyborgModMap[lbl] += f.VarValue
			} else if lbl, ok := mechLabels[f.VarName]; ok && f.VarValue > 0 {
				mechMap[lbl] += f.VarValue
				tel.Robotics.TotalMechs += f.VarValue
			}
		}
	}

	endClientsSum, endClientsCnt := endClientsFallbackSum, endClientsFallbackCnt
	endGhostsSum, endGhostsCnt := endGhostsFallbackSum, endGhostsFallbackCnt
	if len(endClientsByRound) > 0 {
		endClientsSum = 0
		endClientsCnt = 0
		endGhostsSum = 0
		endGhostsCnt = 0
		for rid, cm := range endClientsByRound {
			endClientsSum += cm.val
			endClientsCnt++
			if gm, ok := endGhostsByRound[rid]; ok {
				endGhostsSum += gm.val
			}
			endGhostsCnt++
		}
	} else if len(endGhostsByRound) > 0 {
		endGhostsSum = 0
		endGhostsCnt = 0
		for _, gm := range endGhostsByRound {
			endGhostsSum += gm.val
			endGhostsCnt++
		}
	}

	if endClientsCnt > 0 {
		tel.Reliability.AvgEndClients = math.Round((float64(endClientsSum)/float64(endClientsCnt))*10) / 10
	}
	if endGhostsCnt > 0 {
		tel.Reliability.AvgEndGhosts = math.Round((float64(endGhostsSum)/float64(endGhostsCnt))*10) / 10
	}
	if endClientsSum > 0 && endGhostsSum > 0 {
		tel.Reliability.GhostSharePct = math.Round((float64(endGhostsSum)*100.0/float64(endClientsSum))*10) / 10
	}

	tel.Radio.Channels = topMapCounts(radioMap, 10)

	chemIntMap := make(map[string]int, len(chemMap))
	for id, amt := range chemMap {
		rounded := int(math.Round(amt))
		if rounded <= 0 {
			continue
		}
		tel.Chemicals.TotalUnits += rounded
		switch id {
		case "tea":
			tel.Chemicals.TeaUnits += rounded
		case "hot_ramen", "hot_hell_ramen":
			tel.Chemicals.RamenUnits += rounded
		case "bicaridine":
			tel.Chemicals.BicaridineUnits += rounded
		}
		chemIntMap[TranslateChemicalName(id)] += rounded
	}
	tel.Chemicals.TopChemicals = topMapCounts(chemIntMap, 0)

	tel.Robotics.CyborgModules = topMapCounts(cyborgModMap, 9)
	tel.Robotics.MechsBuilt = topMapCounts(mechMap, 8)
	tel.Lobby.TopDemand = topMapCounts(lobbyDemandMap, 8)
	tel.Lobby.TopBanned = topMapCounts(lobbyBannedMap, 6)
	tel.Culture.TopReligions = topMapCounts(religionMap, 6)
	tel.Culture.TopDeities = topMapCounts(deityMap, 6)

	// 3. Aggregate erro_death (separating Station Rooms vs EORG Deathmatch Arena)
	type roundInterval struct {
		id         int
		serverPort int
		normMap    string
		startAt    time.Time
		endAt      time.Time
	}
	roundIntervals := make([]roundInterval, 0, len(raw.Rounds))
	for _, rr := range raw.Rounds {
		start := rr.StartAt
		if !rr.HasStart {
			if !rr.HasInit {
				continue
			}
			start = rr.InitAt
		}
		end := start.Add(3 * time.Hour)
		if rr.HasShutdown && !rr.ShutdownAt.Before(start) {
			end = rr.ShutdownAt
		} else if rr.HasEnd && !rr.EndAt.Before(start) {
			end = rr.EndAt.Add(15 * time.Minute)
		}
		roundIntervals = append(roundIntervals, roundInterval{
			id:         rr.ID,
			serverPort: rr.ServerPort,
			normMap:    NormalizeMapName(rr.MapName),
			startAt:    start,
			endAt:      end,
		})
	}
	sort.Slice(roundIntervals, func(i, j int) bool {
		if roundIntervals[i].startAt.Equal(roundIntervals[j].startAt) {
			return roundIntervals[i].id < roundIntervals[j].id
		}
		return roundIntervals[i].startAt.Before(roundIntervals[j].startAt)
	})

	matchDeathRound := func(tod time.Time) (int, string) {
		if len(roundIntervals) == 0 || tod.IsZero() {
			return 0, ""
		}
		idx := sort.Search(len(roundIntervals), func(i int) bool {
			return roundIntervals[i].startAt.After(tod)
		})
		// Walk backward across recently started rounds to find enclosing interval.
		// Prefer primary server (2506) when multiple servers overlap, otherwise most recent enclosing.
		bestID := 0
		bestMap := ""
		bestIsPrimary := false
		for i := idx - 1; i >= 0 && i >= idx-12; i-- {
			ri := roundIntervals[i]
			if tod.Sub(ri.startAt) > 6*time.Hour {
				break
			}
			if !tod.After(ri.endAt) {
				isPrimary := ri.serverPort == 2506
				if bestID == 0 || (isPrimary && !bestIsPrimary) {
					bestID = ri.id
					bestMap = ri.normMap
					bestIsPrimary = isPrimary
				}
				if bestIsPrimary {
					return bestID, bestMap
				}
			}
		}
		if bestID != 0 {
			return bestID, bestMap
		}
		// Fallback to nearest prior round within 4 hours
		if idx > 0 {
			ri := roundIntervals[idx-1]
			if tod.Sub(ri.startAt) <= 4*time.Hour {
				return ri.id, ri.normMap
			}
		}
		return 0, ""
	}

	type roomStatAcc struct {
		deaths      int
		rounds      map[int]struct{}
		roundDeaths map[int32]int
		sumX        int
		sumY        int
	}
	mapRoomAcc := make(map[string]map[string]*roomStatAcc)
	mapCoordVotes := make(map[string]map[int]map[string]int)

	roomMap := make(map[string]int)
	getArenaPlr := func(ck string) *arenaPlayerAgg {
		p, ok := b.ArenaPlayers[ck]
		if !ok {
			p = &arenaPlayerAgg{
				Nemesis: make(map[string]int),
				Victims: make(map[string]int),
			}
			b.ArenaPlayers[ck] = p
		}
		return p
	}

	isStationDeadliestRoom := func(pod string) bool {
		norm := NormalizeStationRoomKey(pod)
		if norm == "" {
			return false
		}
		low := strings.ToLower(norm)
		switch low {
		case "space", "deathmatch arena", "mine", "mining outpost", "snow field",
			"derelict", "syndicate base", "emergency shuttle transit", "escape shuttle", "arrival shuttle":
			return false
		}
		for _, sub := range []string{"centcom", "abandoned", "satellite", "syndicate", "nss "} {
			if strings.Contains(low, sub) {
				return false
			}
		}
		return true
	}

	for _, d := range raw.Deaths {
		pod := strings.TrimSpace(d.Pod)
		if pod == "" {
			continue
		}
		if strings.EqualFold(pod, "Deathmatch Arena") {
			vKey := NormalizeCkey(d.Name)
			if vKey == "" || vKey == "unknown" || isStationMobOrJunk(d.Name) {
				continue
			}
			tel.Arena.TotalDeaths++
			vp := getArenaPlr(vKey)
			vp.Deaths++

			kKey := NormalizeCkey(d.Laname)
			if kKey == "" || kKey == "unknown" || isStationMobOrJunk(d.Laname) {
				continue
			}
			if kKey == vKey {
				vp.SelfKills++
				continue
			}
			tel.Arena.TotalKills++
			kp := getArenaPlr(kKey)
			kp.Kills++
			kp.Victims[vKey]++
			vp.Nemesis[kKey]++
			continue
		}

		// Regular station death (normalize room variants & filter out Space/Centcom/Mine/etc.)
		normPod := NormalizeStationRoomKey(pod)
		if isStationDeadliestRoom(normPod) {
			roomMap[TranslateAreaName(normPod)]++
		}

		// Per-map Z=2 room coordinate & round tracking for safety analysis
		normRoom := NormalizeStationRoomKey(pod)
		if x, y, z, ok := parseErroCoord(d.Coord); ok && z == 2 && normRoom != "" {
			rndID, normMap := matchDeathRound(d.Tod)
			if normMap != "" {
				if mapRoomAcc[normMap] == nil {
					mapRoomAcc[normMap] = make(map[string]*roomStatAcc)
				}
				ra := mapRoomAcc[normMap][normRoom]
				if ra == nil {
					ra = &roomStatAcc{
						rounds:      make(map[int]struct{}),
						roundDeaths: make(map[int32]int),
					}
					mapRoomAcc[normMap][normRoom] = ra
				}
				ra.deaths++
				ra.sumX += x
				ra.sumY += y
				if rndID > 0 {
					ra.rounds[rndID] = struct{}{}
					ra.roundDeaths[int32(rndID)]++
				} else {
					// Synthetic 2-hour bucket key when round match is unavailable
					bucket := -int(d.Tod.Unix()/7200) - 1
					ra.rounds[bucket] = struct{}{}
					ra.roundDeaths[int32(bucket)]++
				}

				if mapCoordVotes[normMap] == nil {
					mapCoordVotes[normMap] = make(map[int]map[string]int)
				}
				ckey := (x << 8) | y
				if mapCoordVotes[normMap][ckey] == nil {
					mapCoordVotes[normMap][ckey] = make(map[string]int, 1)
				}
				mapCoordVotes[normMap][ckey][normRoom]++
			}
		}

		cleanName := CleanText(d.Name)
		if cleanName != "" && !isStationMobOrJunk(cleanName) && normRoom != "" {
			ck := CanonicalKey(cleanName)
			if b.CharDeathRooms[ck] == nil {
				b.CharDeathRooms[ck] = make(map[string]int)
			}
			b.CharDeathRooms[ck][normRoom]++
		}
	}

	for normMap, rooms := range mapRoomAcc {
		aggList := make([]ErroRoomAgg, 0, len(rooms))
		for rawName, ra := range rooms {
			if ra.deaths <= 0 {
				continue
			}
			rids := make([]int32, 0, len(ra.rounds))
			for rid := range ra.rounds {
				rids = append(rids, int32(rid))
			}
			aggList = append(aggList, ErroRoomAgg{
				RawName:          rawName,
				MapName:          normMap,
				TotalDeaths:      ra.deaths,
				DeathRounds:      len(ra.rounds),
				RoundIDs:         rids,
				RoundDeathCounts: ra.roundDeaths,
				CentroidX:        int(math.Round(float64(ra.sumX) / float64(ra.deaths))),
				CentroidY:        int(math.Round(float64(ra.sumY) / float64(ra.deaths))),
			})
		}
		sort.Slice(aggList, func(i, j int) bool {
			if aggList[i].DeathRounds == aggList[j].DeathRounds {
				return aggList[i].RawName < aggList[j].RawName
			}
			return aggList[i].DeathRounds < aggList[j].DeathRounds
		})
		b.MapRooms[normMap] = aggList
	}

	for normMap, byCoord := range mapCoordVotes {
		coords := make([]ErroCoordLabel, 0, len(byCoord))
		for ckey, votes := range byCoord {
			bestRoom := ""
			bestCnt := 0
			for rm, cnt := range votes {
				if cnt > bestCnt || (cnt == bestCnt && rm < bestRoom) {
					bestRoom = rm
					bestCnt = cnt
				}
			}
			if bestRoom != "" {
				coords = append(coords, ErroCoordLabel{
					X:    ckey >> 8,
					Y:    ckey & 0xff,
					Room: bestRoom,
				})
			}
		}
		b.MapRoomCoords[normMap] = coords
	}

	tel.DeadliestRooms = topMapCounts(roomMap, 12)

	// Build Arena leaderboards & peer distributions
	tel.Arena.UniqueGladiators = len(b.ArenaPlayers)
	arenaKillsMap := make(map[string]int, len(b.ArenaPlayers))
	arenaDeathsMap := make(map[string]int, len(b.ArenaPlayers))
	kdList := make([]ArenaKDStat, 0)

	for ck, p := range b.ArenaPlayers {
		if p.Kills > 0 {
			arenaKillsMap[ck] = p.Kills
		}
		if p.Deaths > 0 {
			arenaDeathsMap[ck] = p.Deaths
		}
		if p.Kills+p.Deaths >= 10 && p.Kills >= 5 {
			denom := p.Deaths
			if denom < 1 {
				denom = 1
			}
			kd := math.Round((float64(p.Kills)/float64(denom))*100) / 100
			kdList = append(kdList, ArenaKDStat{
				Ckey:   ck,
				Kills:  p.Kills,
				Deaths: p.Deaths,
				KD:     kd,
			})
		}
	}

	sort.Slice(kdList, func(i, j int) bool {
		if kdList[i].KD != kdList[j].KD {
			return kdList[i].KD > kdList[j].KD
		}
		if kdList[i].Kills != kdList[j].Kills {
			return kdList[i].Kills > kdList[j].Kills
		}
		if kdList[i].Deaths != kdList[j].Deaths {
			return kdList[i].Deaths < kdList[j].Deaths
		}
		return kdList[i].Ckey < kdList[j].Ckey
	})
	if len(kdList) > 6 {
		kdList = kdList[:6]
	}

	tel.Arena.TopKillers = topMapCounts(arenaKillsMap, 8)
	tel.Arena.TopVictims = topMapCounts(arenaDeathsMap, 8)
	tel.Arena.TopKD = kdList

	b.ArenaKillsDist = buildRankedDistFromMap(arenaKillsMap, 2)
	b.ArenaDeathsDist = buildRankedDistFromMap(arenaDeathsMap, 2)
	b.Telemetry = tel
	return b
}
