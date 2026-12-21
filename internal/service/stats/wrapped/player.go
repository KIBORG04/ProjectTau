package wrapped

import (
	"context"
	"fmt"
	"math"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/lib/pq"
	"gorm.io/gorm"
	"ssstatistics/internal/domain"
	r "ssstatistics/internal/repository"
	"ssstatistics/internal/service/stats"
)

const (
	playerCacheTTL       = 10 * time.Minute
	playerCacheMax       = 500
	searchCacheTTL       = 2 * time.Minute
	searchCacheMax       = 500
	negativeDiscoverTTL  = 2 * time.Minute
	discoverQueryTimeout = 20 * time.Second
	playerQueryTimeout   = 30 * time.Second
)

type cachedPlayerWrapped struct {
	missingRemote bool
	data          *PlayerWrappedResponse
	expiresAt     time.Time
}

// An incomplete dossier is reusable only while the same remote data is
// unavailable. Never hide a successful background load behind the player TTL.
func (entry cachedPlayerWrapped) valid(year int, now time.Time) bool {
	if !now.Before(entry.expiresAt) {
		return false
	}
	if !entry.missingRemote {
		return true
	}
	erroCacheMu.RLock()
	remote := erroCache[year]
	erroCacheMu.RUnlock()
	return remote.bundle == nil && (remote.retryAfter.IsZero() || now.Before(remote.retryAfter))
}

type cachedDiscoverChars struct {
	data      *PlayerCharactersResponse
	expiresAt time.Time
}

type cachedCharSearch struct {
	data      []CharacterSearchItem
	expiresAt time.Time
}

type cachedOmnibox struct {
	data      *OmniboxResponse
	expiresAt time.Time
}

var (
	playerCacheMu sync.RWMutex
	playerCache   = make(map[string]cachedPlayerWrapped)

	discoverCacheMu sync.RWMutex
	discoverCache   = make(map[string]cachedDiscoverChars)

	charSearchCacheMu sync.RWMutex
	charSearchCache   = make(map[string]cachedCharSearch)
	charSearchFlight  flightGroup[string, []CharacterSearchItem]

	omniboxCacheMu sync.RWMutex
	omniboxCache   = make(map[string]cachedOmnibox)
	omniboxFlight  flightGroup[string, *OmniboxResponse]
)

func clearSearchCaches() {
	charSearchCacheMu.Lock()
	charSearchCache = make(map[string]cachedCharSearch)
	charSearchCacheMu.Unlock()

	omniboxCacheMu.Lock()
	omniboxCache = make(map[string]cachedOmnibox)
	omniboxCacheMu.Unlock()
}

func invalidateYearSearchCaches(year int) {
	prefix := fmt.Sprintf("%d|", year)

	charSearchCacheMu.Lock()
	for k := range charSearchCache {
		if strings.HasPrefix(k, prefix) {
			delete(charSearchCache, k)
		}
	}
	charSearchCacheMu.Unlock()

	omniboxCacheMu.Lock()
	for k := range omniboxCache {
		if strings.HasPrefix(k, prefix) {
			delete(omniboxCache, k)
		}
	}
	omniboxCacheMu.Unlock()
}

func buildPlayerCacheKey(year int, rawCkey string, explicitChars []string) string {
	normChars := make([]string, 0, len(explicitChars))
	for _, ch := range explicitChars {
		k := CanonicalKey(ch)
		if k != "" {
			normChars = append(normChars, k)
		}
	}
	sort.Strings(normChars)
	return fmt.Sprintf("%d|%s|%s", year, NormalizeCkey(rawCkey), strings.Join(normChars, "|"))
}

var offStationAntagRoles = []string{
	"Abductor Scientist",
	"Abductor Agent",
	"Abductor Assistant",
	"Cortical Borer",
	"Replicator",
	"Malf Drone",
	"Emergency Responder",
	"Death Commando",
	"Syndicate Commando",
	"Nuclear Operative",
	"Nuclear Operative Leader",
	"Solo Nuclear Operative",
	"Vox Raider",
	"Wizard",
	"Space Ninja",
	"Xenomorph",
	"Spider",
	"Zombie",
	"Slave",
	"Blob Overmind",
	"Blobbernaut",
	"Blob Cerebrate",
	"Marine",
	"USSP Soldier",
	"Pirate",
	"Space Trader",
	"Clown That Emags Things",
	"Prop",
	"Cyberpsycho",
	"Sith",
	"Sith Leader",
	"Jedi",
	"Jedi Leader",
	"Gangster Dealer",
}

// SearchCharactersInYear searches manifest_entries in a given year for peaceful character lookup.
func SearchCharactersInYear(year int, query string) ([]CharacterSearchItem, error) {
	return SearchCharactersInYearContext(context.Background(), year, query)
}

// SearchCharactersInYearContext searches manifest_entries in a given year with context cancellation,
// LIKE wildcard escaping, short TTL caching, and singleflight deduplication.
func SearchCharactersInYearContext(ctx context.Context, year int, query string) ([]CharacterSearchItem, error) {
	q := strings.TrimSpace(query)
	if utf8.RuneCountInString(q) < 2 {
		return []CharacterSearchItem{}, nil
	}
	if r.Database == nil {
		return nil, fmt.Errorf("database not initialized")
	}

	cacheKey := fmt.Sprintf("%d|%s", year, strings.ToLower(q))
	now := time.Now()
	charSearchCacheMu.RLock()
	if entry, ok := charSearchCache[cacheKey]; ok && now.Before(entry.expiresAt) {
		out := append([]CharacterSearchItem(nil), entry.data...)
		charSearchCacheMu.RUnlock()
		return out, nil
	}
	charSearchCacheMu.RUnlock()

	items, err, _ := charSearchFlight.Do(cacheKey, func() ([]CharacterSearchItem, error) {
		now := time.Now()
		charSearchCacheMu.RLock()
		if entry, ok := charSearchCache[cacheKey]; ok && now.Before(entry.expiresAt) {
			out := append([]CharacterSearchItem(nil), entry.data...)
			charSearchCacheMu.RUnlock()
			return out, nil
		}
		charSearchCacheMu.RUnlock()

		db := r.Database.WithContext(ctx)
		dateFrom, dateTo, _ := YearDateRange(year)
		bounds := getYearRoundBoundsDB(db, dateFrom, dateTo)
		lowerQ := strings.ToLower(q)
		escapedQ := EscapeLikePattern(lowerQ)
		likePattern := "%" + escapedQ + "%"
		prefixPattern := escapedQ + "%"

		var rows []struct {
			Name    string
			Shifts  int
			TopRole string
		}
		err := db.Raw(`
		SELECT m.name,
		       COUNT(DISTINCT m.root_id)::int AS shifts,
		       (ARRAY_AGG(m.assigned_role ORDER BY m.root_id DESC))[1] AS top_role
		FROM manifest_entries m
		JOIN roots r ON r.round_id = m.root_id
		WHERE r.date BETWEEN ? AND ?
		  AND m.root_id BETWEEN ? AND ?
		  AND m.name <> ''
		  AND m.assigned_role <> 'MODE'
		  AND lower(m.name) NOT LIKE 'maintenance drone%'
		  AND lower(m.name) NOT LIKE 'syndicate drone%'
		  AND (lower(m.name) LIKE ? ESCAPE '\' OR (lower(m.name) % lower(?) AND similarity(lower(m.name), lower(?)) > 0.3))
		GROUP BY m.name
		ORDER BY (CASE WHEN lower(m.name) = lower(?) THEN 0 WHEN lower(m.name) LIKE ? ESCAPE '\' THEN 1 ELSE 2 END),
		         shifts DESC
		LIMIT 16;
	`, dateFrom, dateTo, bounds.MinID, bounds.MaxID, likePattern, q, q, q, prefixPattern).Scan(&rows).Error
		if err != nil {
			return nil, err
		}

		out := make([]CharacterSearchItem, 0, 8)
		byKey := make(map[string]int)
		for _, row := range rows {
			clean := CleanText(row.Name)
			if isStationMobOrJunk(clean) {
				continue
			}
			key := CanonicalKey(clean)
			if idx, ok := byKey[key]; ok {
				out[idx].Shifts += row.Shifts
				continue
			}
			byKey[key] = len(out)
			out = append(out, CharacterSearchItem{
				Name:    clean,
				Shifts:  row.Shifts,
				TopRole: row.TopRole,
			})
			if len(out) >= 8 {
				break
			}
		}

		storeNow := time.Now()
		charSearchCacheMu.Lock()
		if len(charSearchCache) >= searchCacheMax {
			for k, v := range charSearchCache {
				if storeNow.After(v.expiresAt) {
					delete(charSearchCache, k)
				}
			}
			if len(charSearchCache) >= searchCacheMax {
				charSearchCache = make(map[string]cachedCharSearch)
			}
		}
		charSearchCache[cacheKey] = cachedCharSearch{
			data:      append([]CharacterSearchItem(nil), out...),
			expiresAt: storeNow.Add(searchCacheTTL),
		}
		charSearchCacheMu.Unlock()

		return out, nil
	})
	if err != nil {
		return nil, err
	}
	return append([]CharacterSearchItem(nil), items...), nil
}

// SearchOmnibox searches both ckeys and crew characters for unified search autocomplete.
func SearchOmnibox(year int, query string) (*OmniboxResponse, error) {
	return SearchOmniboxContext(context.Background(), year, query)
}

// SearchOmniboxContext searches both ckeys and crew characters with context cancellation,
// LIKE wildcard escaping, short TTL caching, and singleflight deduplication.
func SearchOmniboxContext(ctx context.Context, year int, query string) (*OmniboxResponse, error) {
	q := strings.TrimSpace(query)
	resp := &OmniboxResponse{
		Ckeys:      []OmniboxCkeyItem{},
		Characters: []CharacterSearchItem{},
	}
	if utf8.RuneCountInString(q) < 2 {
		return resp, nil
	}
	if r.Database == nil {
		return nil, fmt.Errorf("database not initialized")
	}

	cacheKey := fmt.Sprintf("%d|%s", year, strings.ToLower(q))
	now := time.Now()
	omniboxCacheMu.RLock()
	if entry, ok := omniboxCache[cacheKey]; ok && now.Before(entry.expiresAt) {
		out := &OmniboxResponse{
			Ckeys:      append([]OmniboxCkeyItem{}, entry.data.Ckeys...),
			Characters: append([]CharacterSearchItem{}, entry.data.Characters...),
		}
		omniboxCacheMu.RUnlock()
		return out, nil
	}
	omniboxCacheMu.RUnlock()

	res, err, _ := omniboxFlight.Do(cacheKey, func() (*OmniboxResponse, error) {
		now := time.Now()
		omniboxCacheMu.RLock()
		if entry, ok := omniboxCache[cacheKey]; ok && now.Before(entry.expiresAt) {
			omniboxCacheMu.RUnlock()
			return entry.data, nil
		}
		omniboxCacheMu.RUnlock()

		out := &OmniboxResponse{
			Ckeys:      []OmniboxCkeyItem{},
			Characters: []CharacterSearchItem{},
		}
		chars, err := SearchCharactersInYearContext(ctx, year, q)
		if err != nil {
			return nil, err
		}
		out.Characters = chars

		// Ckeys contain only lowercase ASCII letters/digits without spaces
		if !strings.Contains(q, " ") {
			ck := NormalizeCkey(q)
			if len(ck) >= 2 {
				db := r.Database.WithContext(ctx)
				dateFrom, dateTo, _ := YearDateRange(year)
				bounds := getYearRoundBoundsDB(db, dateFrom, dateTo)
				prefix := EscapeLikePattern(ck) + "%"
				var ckeys []OmniboxCkeyItem
				db.Raw(`
				WITH matched AS (
					SELECT DISTINCT ckey FROM (
						SELECT ckey FROM players WHERE ckey LIKE ? ESCAPE '\' OR (ckey % ? AND similarity(ckey, ?) > 0.35)
						UNION
						SELECT mind_ckey AS ckey FROM roles WHERE mind_ckey <> '' AND (mind_ckey LIKE ? ESCAPE '\' OR (mind_ckey % ? AND similarity(mind_ckey, ?) > 0.35))
						UNION
						SELECT regexp_replace(lower(richestkey), '[^a-z0-9]', '', 'g') AS ckey FROM scores WHERE regexp_replace(lower(richestkey), '[^a-z0-9]', '', 'g') = ?
						UNION
						SELECT regexp_replace(lower(dmgestkey), '[^a-z0-9]', '', 'g') AS ckey FROM scores WHERE regexp_replace(lower(dmgestkey), '[^a-z0-9]', '', 'g') = ?
						UNION
						SELECT regexp_replace(lower(key), '[^a-z0-9]', '', 'g') AS ckey FROM achievements WHERE regexp_replace(lower(key), '[^a-z0-9]', '', 'g') = ?
						UNION
						SELECT regexp_replace(lower(key), '[^a-z0-9]', '', 'g') AS ckey FROM medals WHERE regexp_replace(lower(key), '[^a-z0-9]', '', 'g') = ?
					) u
				),
				antag_yr AS (
					SELECT rl.mind_ckey AS ckey, COUNT(DISTINCT f.root_id)::int AS cnt
					FROM roles rl
					JOIN factions f ON f.id = rl.owner_id
					JOIN roots r ON r.round_id = f.root_id
					WHERE r.date BETWEEN ? AND ?
					  AND f.root_id BETWEEN ? AND ?
					  AND rl.mind_ckey IN (SELECT ckey FROM matched)
					GROUP BY rl.mind_ckey
				)
				SELECT m.ckey,
				       COALESCE(a.cnt, 0)::int AS antag_rounds,
				       COALESCE(p.mmr, 0)::int AS mmr
				FROM matched m
				LEFT JOIN antag_yr a ON a.ckey = m.ckey
				LEFT JOIN players p ON p.ckey = m.ckey
				ORDER BY (CASE WHEN m.ckey = ? THEN 0 WHEN m.ckey LIKE ? ESCAPE '\' THEN 1 ELSE 2 END),
				         antag_rounds DESC, mmr DESC
				LIMIT 6;
			`, prefix, ck, ck, prefix, ck, ck, ck, ck, ck, ck, dateFrom, dateTo, bounds.MinID, bounds.MaxID, ck, prefix).Scan(&ckeys)
				if ckeys != nil {
					out.Ckeys = ckeys
				}
			}
		}

		storeNow := time.Now()
		omniboxCacheMu.Lock()
		if len(omniboxCache) >= searchCacheMax {
			for k, v := range omniboxCache {
				if storeNow.After(v.expiresAt) {
					delete(omniboxCache, k)
				}
			}
			if len(omniboxCache) >= searchCacheMax {
				omniboxCache = make(map[string]cachedOmnibox)
			}
		}
		omniboxCache[cacheKey] = cachedOmnibox{
			data:      out,
			expiresAt: storeNow.Add(searchCacheTTL),
		}
		omniboxCacheMu.Unlock()

		return out, nil
	})
	if err != nil {
		return nil, err
	}
	return &OmniboxResponse{
		Ckeys:      append([]OmniboxCkeyItem{}, res.Ckeys...),
		Characters: append([]CharacterSearchItem{}, res.Characters...),
	}, nil
}

// DiscoverPlayerCharacters resolves a ckey and discovers all likely station characters linked to it.
func DiscoverPlayerCharacters(year int, rawCkey string) (*PlayerCharactersResponse, error) {
	ckey := NormalizeCkey(rawCkey)
	if ckey == "" {
		return nil, fmt.Errorf("empty ckey")
	}

	cacheKey := fmt.Sprintf("%d|%s", year, ckey)
	now := time.Now()
	discoverCacheMu.RLock()
	if entry, ok := discoverCache[cacheKey]; ok && now.Before(entry.expiresAt) {
		discoverCacheMu.RUnlock()
		return entry.data, nil
	}
	discoverCacheMu.RUnlock()

	res, err, _ := discoverFlight.Do(cacheKey, func() (*PlayerCharactersResponse, error) {
		return computeAndCacheDiscoverCharacters(year, ckey, cacheKey)
	})
	return res, err
}

func computeAndCacheDiscoverCharacters(year int, ckey, cacheKey string) (*PlayerCharactersResponse, error) {
	now := time.Now()
	discoverCacheMu.RLock()
	if entry, ok := discoverCache[cacheKey]; ok && now.Before(entry.expiresAt) {
		discoverCacheMu.RUnlock()
		return entry.data, nil
	}
	discoverCacheMu.RUnlock()

	if r.Database == nil {
		return nil, fmt.Errorf("database not initialized")
	}

	qctx, cancel := context.WithTimeout(context.Background(), discoverQueryTimeout)
	defer cancel()
	db := r.Database.WithContext(qctx)

	cacheDiscover := func(val *PlayerCharactersResponse, ttl time.Duration) {
		storeNow := time.Now()
		discoverCacheMu.Lock()
		if len(discoverCache) >= playerCacheMax {
			for k, v := range discoverCache {
				if storeNow.After(v.expiresAt) {
					delete(discoverCache, k)
				}
			}
			if len(discoverCache) >= playerCacheMax {
				discoverCache = make(map[string]cachedDiscoverChars)
			}
		}
		discoverCache[cacheKey] = cachedDiscoverChars{
			data:      val,
			expiresAt: storeNow.Add(ttl),
		}
		discoverCacheMu.Unlock()
	}

	resp := &PlayerCharactersResponse{
		QueryCkey:  ckey,
		Characters: []DiscoveredCharacter{},
	}

	// 1. Try exact match in players, roles, achievements, medals, scores
	var exactCount int
	if err := db.Raw(`
		SELECT CASE WHEN
			EXISTS (SELECT 1 FROM players WHERE ckey = ?)
			OR EXISTS (SELECT 1 FROM roles WHERE mind_ckey = ?)
			OR EXISTS (SELECT 1 FROM achievements WHERE regexp_replace(lower(key), '[^a-z0-9]', '', 'g') = ?)
			OR EXISTS (SELECT 1 FROM medals WHERE regexp_replace(lower(key), '[^a-z0-9]', '', 'g') = ?)
			OR EXISTS (SELECT 1 FROM scores WHERE regexp_replace(lower(richestkey), '[^a-z0-9]', '', 'g') = ?)
			OR EXISTS (SELECT 1 FROM scores WHERE regexp_replace(lower(dmgestkey), '[^a-z0-9]', '', 'g') = ?)
		THEN 1 ELSE 0 END;
	`, ckey, ckey, ckey, ckey, ckey, ckey).Scan(&exactCount).Error; err != nil {
		return nil, err
	}

	if exactCount == 0 {
		if eb := GetErroYearBundle(year); eb != nil {
			if _, ok := eb.ArenaPlayers[ckey]; ok {
				exactCount = 1
			}
		}
	}

	if exactCount > 0 {
		resp.ResolvedCkey = ckey
		resp.ExactMatch = true
	} else {
		var fuzzy struct {
			MindCkey string
		}
		if err := db.Raw(`
			SELECT mind_ckey
			FROM roles
			WHERE mind_ckey <> '' AND mind_ckey % ? AND similarity(mind_ckey, ?) > 0.4
			GROUP BY mind_ckey
			ORDER BY MAX(similarity(mind_ckey, ?)) DESC
			LIMIT 1;
		`, ckey, ckey, ckey).Scan(&fuzzy).Error; err != nil {
			return nil, err
		}
		if fuzzy.MindCkey == "" {
			cacheDiscover(resp, negativeDiscoverTTL)
			return resp, nil
		}
		resp.ResolvedCkey = fuzzy.MindCkey
		resp.ExactMatch = false
	}

	resolved := resp.ResolvedCkey
	db.Raw(`SELECT COALESCE(MAX(mmr), 0)::int FROM players WHERE ckey = ?;`, resolved).Scan(&resp.MMR)

	// 2. Collect raw (root_id, raw_name, source) observations for resolved ckey across all evidence tables
	var myRawRows []struct {
		RootID  int32
		RawName string
		Src     string
	}
	db.Raw(`
		SELECT f.root_id, rl.mind_name AS raw_name, 'role' AS src
		FROM roles rl
		JOIN factions f ON f.id = rl.owner_id
		WHERE rl.mind_ckey = ?
		  AND rl.mind_name <> ''
		  AND rl.role_name NOT IN ?
		UNION ALL
		SELECT root_id, name AS raw_name, 'achievement' AS src
		FROM achievements
		WHERE regexp_replace(lower(key), '[^a-z0-9]', '', 'g') = ? AND name <> ''
		UNION ALL
		SELECT root_id, target_name AS raw_name, 'medal' AS src
		FROM medals
		WHERE regexp_replace(lower(key), '[^a-z0-9]', '', 'g') = ? AND target_name <> ''
		UNION ALL
		SELECT root_id, richestname AS raw_name, 'score' AS src
		FROM scores
		WHERE regexp_replace(lower(richestkey), '[^a-z0-9]', '', 'g') = ? AND richestname <> ''
		UNION ALL
		SELECT root_id, dmgestname AS raw_name, 'score' AS src
		FROM scores
		WHERE regexp_replace(lower(dmgestkey), '[^a-z0-9]', '', 'g') = ? AND dmgestname <> '';
	`, resolved, offStationAntagRoles, resolved, resolved, resolved, resolved).Scan(&myRawRows)

	type rawCharObs struct {
		rootID int32
		key    string
		src    string
	}
	displayByKey := make(map[string]string)
	myObs := make([]rawCharObs, 0, len(myRawRows))
	for _, row := range myRawRows {
		clean := ExtractCharacterName(row.RawName)
		if clean == "" {
			continue
		}
		k := strings.ToLower(clean)
		if _, exists := displayByKey[k]; !exists {
			displayByKey[k] = clean
		}
		myObs = append(myObs, rawCharObs{rootID: row.RootID, key: k, src: row.Src})
	}
	if len(displayByKey) == 0 {
		cacheDiscover(resp, playerCacheTTL)
		return resp, nil
	}

	// 3. Fetch crew manifest entries for all candidate character names to verify per-round crew presence,
	// count shifts accurately, and detect same-round / cross-round co-occurrence conflicts.
	candNames := make([]string, 0, len(displayByKey))
	for _, dn := range displayByKey {
		candNames = append(candNames, dn)
	}
	variants := BuildNameVariants(candNames)
	crewPos := CrewPositions()

	// Transfer repeated attributes once, retaining all years for ownership checks.
	var groups []portraitRounds
	if err := db.Raw(`
		SELECT array_agg(DISTINCT m.root_id) AS rounds, m.species, m.gender, m.assigned_role AS job,
		       EXTRACT(YEAR FROM r.date)::int AS yr,
		       replace(replace(lower(btrim(m.name)), '&#39;', ''''), '&#34;', '"') AS char_key
		FROM manifest_entries m
		JOIN roots r ON r.round_id = m.root_id
		WHERE lower(m.name) = ANY(?)
		  AND m.assigned_role IN ? GROUP BY m.species, m.gender, m.assigned_role, yr, char_key
	`, pq.Array(variants), crewPos).Scan(&groups).Error; err != nil {
		return nil, err
	}
	manifestRows := expandPortraitRounds(groups)

	manifestRounds := make(map[string]map[int32]struct{}, len(displayByKey))
	roundYear := make(map[int32]int, len(manifestRows))
	for _, mr := range manifestRows {
		roundYear[mr.RootID] = mr.Yr
		rset := manifestRounds[mr.CharKey]
		if rset == nil {
			rset = make(map[int32]struct{})
			manifestRounds[mr.CharKey] = rset
		}
		rset[mr.RootID] = struct{}{}
	}

	ownersByKey := make(map[string]map[string]map[int32]struct{})
	mySourcesByKey := make(map[string]map[int32]map[string]struct{})
	verifiedKeys := make(map[string]struct{})

	addOwnerRound := func(charKey, ownerCkey string, rootID int32) {
		if ownersByKey[charKey] == nil {
			ownersByKey[charKey] = make(map[string]map[int32]struct{})
		}
		if ownersByKey[charKey][ownerCkey] == nil {
			ownersByKey[charKey][ownerCkey] = make(map[int32]struct{})
		}
		ownersByKey[charKey][ownerCkey][rootID] = struct{}{}
	}

	for _, obs := range myObs {
		if _, inCrew := manifestRounds[obs.key][obs.rootID]; !inCrew {
			continue
		}
		verifiedKeys[obs.key] = struct{}{}
		addOwnerRound(obs.key, resolved, obs.rootID)
		if mySourcesByKey[obs.key] == nil {
			mySourcesByKey[obs.key] = make(map[int32]map[string]struct{})
		}
		if mySourcesByKey[obs.key][obs.rootID] == nil {
			mySourcesByKey[obs.key][obs.rootID] = make(map[string]struct{})
		}
		mySourcesByKey[obs.key][obs.rootID][obs.src] = struct{}{}
	}
	if len(verifiedKeys) == 0 {
		cacheDiscover(resp, playerCacheTTL)
		return resp, nil
	}

	// 4. Query all ckey owners for verified candidate characters across roles, achievements, medals, scores
	verNames := make([]string, 0, len(verifiedKeys))
	roundSet := make(map[int32]struct{})
	for k := range verifiedKeys {
		verNames = append(verNames, displayByKey[k])
		for rid := range manifestRounds[k] {
			roundSet[rid] = struct{}{}
		}
	}
	verVariants := BuildNameVariants(verNames)
	verifiedRoundIDs := make([]int32, 0, len(roundSet))
	for rid := range roundSet {
		verifiedRoundIDs = append(verifiedRoundIDs, rid)
	}

	var ownerRows []struct {
		RootID    int32
		RawName   string
		OwnerCkey string
	}
	if len(verifiedRoundIDs) > 0 {
		roundArr := pq.Array(verifiedRoundIDs)
		db.Raw(`
			SELECT f.root_id, rl.mind_name AS raw_name, regexp_replace(lower(rl.mind_ckey), '[^a-z0-9]', '', 'g') AS owner_ckey
			FROM roles rl
			JOIN factions f ON f.id = rl.owner_id
			WHERE f.root_id = ANY(?)
			  AND lower(rl.mind_name) IN ?
			  AND rl.mind_ckey <> ''
			  AND rl.role_name NOT IN ?
			UNION ALL
			SELECT root_id, name AS raw_name, regexp_replace(lower(key), '[^a-z0-9]', '', 'g') AS owner_ckey
			FROM achievements
			WHERE root_id = ANY(?) AND key <> '' AND name <> ''
			UNION ALL
			SELECT root_id, target_name AS raw_name, regexp_replace(lower(key), '[^a-z0-9]', '', 'g') AS owner_ckey
			FROM medals
			WHERE root_id = ANY(?) AND key <> '' AND target_name <> ''
			UNION ALL
			SELECT root_id, richestname AS raw_name, regexp_replace(lower(richestkey), '[^a-z0-9]', '', 'g') AS owner_ckey
			FROM scores
			WHERE root_id = ANY(?) AND (lower(richestname) IN ? OR richestname ILIKE '%(as %') AND richestkey <> ''
			UNION ALL
			SELECT root_id, dmgestname AS raw_name, regexp_replace(lower(dmgestkey), '[^a-z0-9]', '', 'g') AS owner_ckey
			FROM scores
			WHERE root_id = ANY(?) AND (lower(dmgestname) IN ? OR dmgestname ILIKE '%(as %') AND dmgestkey <> '';
		`, roundArr, verVariants, offStationAntagRoles, roundArr, roundArr, roundArr, verVariants, roundArr, verVariants).Scan(&ownerRows)
	}

	for _, row := range ownerRows {
		if row.OwnerCkey == "" {
			continue
		}
		clean := ExtractCharacterName(row.RawName)
		if clean == "" {
			continue
		}
		k := strings.ToLower(clean)
		if _, ok := verifiedKeys[k]; !ok {
			continue
		}
		if _, inCrew := manifestRounds[k][row.RootID]; !inCrew {
			continue
		}
		addOwnerRound(k, row.OwnerCkey, row.RootID)
	}

	resp.Characters = ResolveDiscoveredCharacters(year, resolved, displayByKey, manifestRounds, roundYear, ownersByKey, mySourcesByKey)
	resp.YearPersona = mainPersona(resp.Characters, manifestRows, year, resolved, ownersByKey)
	resp.AllPersona = mainPersona(resp.Characters, manifestRows, 0, resolved, ownersByKey)

	if resp.ResolvedCkey != "" {
		cacheDiscover(resp, playerCacheTTL)
	}

	return resp, nil
}

type portraitRounds struct {
	Rounds                        pq.Int32Array `gorm:"type:integer[]"`
	Yr                            int
	CharKey, Species, Job, Gender string
}

func expandPortraitRounds(groups []portraitRounds) []portraitShift {
	var rows []portraitShift
	for _, g := range groups {
		for _, id := range g.Rounds {
			rows = append(rows, portraitShift{RootID: id, Yr: g.Yr, CharKey: g.CharKey, Species: g.Species, Job: g.Job, Gender: g.Gender})
		}
	}
	return rows
}

type portraitShift struct {
	RootID                        int32
	Yr                            int
	CharKey, Species, Job, Gender string
}

// Pick the character first. Other characters never vote on its species or job.
func mainPersona(chars []DiscoveredCharacter, rows []portraitShift, year int, owner string, owners map[string]map[string]map[int32]struct{}) *PortraitPersona {
	name, best := "", 0
	for _, c := range chars {
		n := c.ShiftsInYear
		if year == 0 {
			n = c.TotalShifts
		}
		if n > best || (n == best && n > 0 && c.Name < name) {
			name, best = c.Name, n
		}
	}
	if name == "" {
		return nil
	}
	key := CanonicalKey(name)
	blocked := map[int32]bool{}
	for other, rounds := range owners[key] {
		if other != owner {
			for id := range rounds {
				blocked[id] = true
			}
		}
	}
	jobs, species := map[string]map[int32]bool{}, map[string]map[int32]bool{}
	genders := map[string]map[int32]bool{}
	add := func(counts map[string]map[int32]bool, value string, id int32) {
		value = strings.TrimSpace(value)
		if value == "" {
			return
		}
		if counts[value] == nil {
			counts[value] = map[int32]bool{}
		}
		counts[value][id] = true
	}
	for _, row := range rows {
		if row.CharKey != key || blocked[row.RootID] || (year != 0 && row.Yr != year) {
			continue
		}
		add(jobs, row.Job, row.RootID)
		add(species, row.Species, row.RootID)
		add(genders, row.Gender, row.RootID)
	}
	mode := func(counts map[string]map[int32]bool) string {
		top := ""
		for value, ids := range counts {
			if len(ids) > len(counts[top]) || (len(ids) == len(counts[top]) && value < top) {
				top = value
			}
		}
		return top
	}
	return &PortraitPersona{Name: name, Species: mode(species), Job: mode(jobs), Gender: mode(genders)}
}

// ResolveDiscoveredCharacters filters and scores crew-manifest-verified candidate characters for a ckey
// using unified cross-table exclusivity, year-scoped account migration handling, same-round self-conflict
// removal, and cross-round manifest co-occurrence checks against confirmed anchor characters.
func ResolveDiscoveredCharacters(
	year int,
	resolvedCkey string,
	displayByKey map[string]string,
	manifestRounds map[string]map[int32]struct{},
	roundYear map[int32]int,
	ownersByKey map[string]map[string]map[int32]struct{},
	mySourcesByKey map[string]map[int32]map[string]struct{},
) []DiscoveredCharacter {
	if len(ownersByKey) == 0 {
		return []DiscoveredCharacter{}
	}

	calcStats := func(k string, myRids map[int32]struct{}) (myAll, totAll, exclAll, myYr, totYr, exclYr int) {
		myAll = len(myRids)
		for rid := range myRids {
			if roundYear[rid] == year {
				myYr++
			}
		}
		totAll = myAll
		totYr = myYr
		for ock, rset := range ownersByKey[k] {
			if ock == resolvedCkey {
				continue
			}
			totAll += len(rset)
			for rid := range rset {
				if roundYear[rid] == year {
					totYr++
				}
			}
		}
		if totAll > 0 {
			exclAll = myAll * 100 / totAll
		}
		if totYr > 0 {
			exclYr = myYr * 100 / totYr
		}
		return
	}

	prelimCounts := make(map[string]int, len(ownersByKey))
	anchors := make(map[string]struct{})
	for k := range ownersByKey {
		myRids := ownersByKey[k][resolvedCkey]
		if len(myRids) == 0 {
			continue
		}
		prelimCounts[k] = len(myRids)
		myAll, _, exclAll, myYr, _, exclYr := calcStats(k, myRids)
		hasNonScore := false
		for _, srcs := range mySourcesByKey[k] {
			if _, ok := srcs["role"]; ok {
				hasNonScore = true
				break
			}
			if _, ok := srcs["achievement"]; ok {
				hasNonScore = true
				break
			}
			if _, ok := srcs["medal"]; ok {
				hasNonScore = true
				break
			}
		}
		if (myAll >= 3 && exclAll >= 60) || (myYr >= 3 && exclYr >= 60) || (myAll >= 2 && hasNonScore && exclAll >= 75) {
			anchors[k] = struct{}{}
		}
	}

	out := make([]DiscoveredCharacter, 0, len(ownersByKey))
	for k := range ownersByKey {
		rawMyRids := ownersByKey[k][resolvedCkey]
		if len(rawMyRids) == 0 {
			continue
		}

		// Same-round self-conflict removal: drop rounds where a stronger character of this ckey
		// was already in the crew manifest or had a verified observation in the same round.
		cleanRids := make(map[int32]struct{}, len(rawMyRids))
		myPrelim := prelimCounts[k]
		for rid := range rawMyRids {
			conflict := false
			for ak := range anchors {
				if ak == k {
					continue
				}
				if prelimCounts[ak] > myPrelim {
					if _, inManifest := manifestRounds[ak][rid]; inManifest {
						conflict = true
						break
					}
				}
			}
			if !conflict {
				for ok := range ownersByKey {
					if ok == k {
						continue
					}
					if prelimCounts[ok] > myPrelim {
						if _, hasObs := ownersByKey[ok][resolvedCkey][rid]; hasObs {
							conflict = true
							break
						}
					}
				}
			}
			if !conflict {
				cleanRids[rid] = struct{}{}
			}
		}
		if len(cleanRids) == 0 {
			continue
		}

		myAll, _, exclAll, myYr, totYr, exclYr := calcStats(k, cleanRids)
		mRounds := manifestRounds[k]
		totalShifts := len(mRounds)
		shiftsInYear := 0
		for rid := range mRounds {
			if roundYear[rid] == year {
				shiftsInYear++
			}
		}

		// Cross-round manifest co-occurrence filter for weak links (<= 2 verified rounds)
		_, isAnchor := anchors[k]
		if !isAnchor && myAll <= 2 && totalShifts >= 5 && len(anchors) > 0 {
			cooccur := 0
			for rid := range mRounds {
				for ak := range anchors {
					if ak == k {
						continue
					}
					if _, present := manifestRounds[ak][rid]; present {
						cooccur++
						break
					}
				}
			}
			if cooccur >= 2 && cooccur*100 >= totalShifts*5 {
				continue
			}
		}

		// Year-scoped account migration check: exclude if another ckey dominates this character in the requested year
		if totYr > 0 {
			if (myYr == 0 && totYr >= 2) || (totYr >= 3 && exclYr < 40) {
				continue
			}
		}

		// Unified ownership threshold
		owned := exclAll >= 60 || (myYr >= 3 && exclYr >= 60)
		if !owned {
			continue
		}

		effExcl := exclAll
		if myYr >= 3 && exclYr > effExcl {
			effExcl = exclYr
		}

		srcSet := make(map[string]struct{})
		antagRounds := 0
		for rid := range cleanRids {
			srcs := mySourcesByKey[k][rid]
			for s := range srcs {
				srcSet[s] = struct{}{}
			}
			if _, ok := srcs["role"]; ok {
				antagRounds++
			}
		}
		srcList := make([]string, 0, len(srcSet))
		for s := range srcSet {
			srcList = append(srcList, s)
		}
		sort.Strings(srcList)

		displayName := displayByKey[k]
		if displayName == "" {
			displayName = k
		}
		out = append(out, DiscoveredCharacter{
			Name:              displayName,
			Source:            strings.Join(srcList, ", "),
			AntagRounds:       antagRounds,
			ShiftsInYear:      shiftsInYear,
			TotalShifts:       totalShifts,
			ExclusivityPct:    effExcl,
			SelectedByDefault: shiftsInYear > 0,
		})
	}

	sort.Slice(out, func(i, j int) bool {
		a, b := out[i], out[j]
		if a.SelectedByDefault != b.SelectedByDefault {
			return a.SelectedByDefault
		}
		if a.ShiftsInYear != b.ShiftsInYear {
			return a.ShiftsInYear > b.ShiftsInYear
		}
		if a.TotalShifts != b.TotalShifts {
			return a.TotalShifts > b.TotalShifts
		}
		if a.AntagRounds != b.AntagRounds {
			return a.AntagRounds > b.AntagRounds
		}
		return a.Name < b.Name
	})

	return out
}

// GetPlayerWrapped compiles personal year-in-review statistics for a ckey and/or explicit character list.
func GetPlayerWrapped(year int, rawCkey string, explicitChars []string) (*PlayerWrappedResponse, error) {
	return PlayerWithProgress(year, rawCkey, explicitChars, nil)
}

func PlayerWithProgress(year int, rawCkey string, explicitChars []string, progress Progress) (*PlayerWrappedResponse, error) {
	return PlayerWithPreview(year, rawCkey, explicitChars, progress, nil)
}

func PlayerWithPreview(year int, rawCkey string, explicitChars []string, progress Progress, preview Preview) (*PlayerWrappedResponse, error) {
	cacheKey := buildPlayerCacheKey(year, rawCkey, explicitChars)
	now := time.Now()
	playerCacheMu.RLock()
	if entry, ok := playerCache[cacheKey]; ok && entry.valid(year, now) {
		playerCacheMu.RUnlock()
		return entry.data, nil
	}
	playerCacheMu.RUnlock()

	resp, err, _ := playerFlight.Do(cacheKey, func() (*PlayerWrappedResponse, error) {
		return computeAndStorePlayerWrapped(year, rawCkey, explicitChars, cacheKey, progress, preview)
	})
	return resp, err
}

func computeAndStorePlayerWrapped(year int, rawCkey string, explicitChars []string, cacheKey string, progress Progress, preview Preview) (*PlayerWrappedResponse, error) {
	const total = 5 + serverPhases + 1

	now := time.Now()
	playerCacheMu.RLock()
	if entry, ok := playerCache[cacheKey]; ok && entry.valid(year, now) {
		playerCacheMu.RUnlock()
		return entry.data, nil
	}
	playerCacheMu.RUnlock()

	if r.Database == nil {
		return nil, fmt.Errorf("database not initialized")
	}

	qctx, cancel := context.WithTimeout(context.Background(), playerQueryTimeout)
	defer cancel()
	db := r.Database.WithContext(qctx)

	dateFrom, dateTo, _ := YearDateRange(year)
	bounds := getYearRoundBoundsDB(db, dateFrom, dateTo)
	progress.start(0, total, "identity")
	resp := &PlayerWrappedResponse{
		Year:        year,
		Characters:  []string{},
		Percentiles: []PercentileBadge{},
		Rankings:    []PlayerRankingItem{},
		Benchmarks:  []PeerBenchmark{},
		Crew: PlayerCrewDossier{
			TopJobs:         []NameCount{},
			Departments:     []NameCount{},
			Monthly:         make([]PlayerMonthlyStat, 0, 12),
			CombatBuddies:   []NameCount{},
			AnnounceSamples: []QuoteItem{},
		},
		Deaths: PlayerDeathDossier{
			TopNemesis:    []NameCount{},
			TopVictims:    []NameCount{},
			DeathPoints:   []HeatPoint{},
			DeathMaps:     []PlayerDeathMapLayer{},
			TopDeathRooms: []NameCount{},
			LastPhrases:   []QuoteItem{},
			DeathMapTitle: "Box Station",
			DeathMapImage: "/web/static/images/nanomap_exodus_1.png",
		},
		Arena: PlayerArenaDossier{
			TopNemesis: []NameCount{},
			TopVictims: []NameCount{},
		},
		Targeted: PlayerTargetedDossier{
			ObjectiveTypes: []NameCount{},
			Medals:         []MedalShowcaseItem{},
			Achievements:   []MedalShowcaseItem{},
		},
		Antag: PlayerAntagDossier{
			TopRoles:        []AntagStat{},
			TopUplinkItems:  []PurchaseStat{},
			TopLingPowers:   []PurchaseStat{},
			TopWizardSpells: []PurchaseStat{},
		},
	}

	// Resolve ckey and characters
	cleanExplicit := make([]string, 0, len(explicitChars))
	for _, ch := range explicitChars {
		ch = CleanText(ch)
		if ch != "" {
			cleanExplicit = append(cleanExplicit, ch)
		}
	}

	var primary *PortraitPersona
	isCustomCharSelection := false
	if strings.TrimSpace(rawCkey) != "" {
		disc, err := DiscoverPlayerCharacters(year, rawCkey)
		if err != nil {
			return nil, err
		}
		primary = disc.YearPersona
		resp.Ckey = disc.ResolvedCkey
		if resp.Ckey == "" {
			resp.Ckey = NormalizeCkey(rawCkey)
		}
		resp.MMR = disc.MMR

		defaultCharSet := make(map[string]struct{}, len(disc.Characters))
		for _, ch := range disc.Characters {
			if ch.SelectedByDefault {
				defaultCharSet[CanonicalKey(ch.Name)] = struct{}{}
			}
		}

		if len(cleanExplicit) > 0 {
			resp.Characters = cleanExplicit
			for _, ch := range cleanExplicit {
				if _, ok := defaultCharSet[CanonicalKey(ch)]; !ok {
					isCustomCharSelection = true
					break
				}
			}
		} else {
			for _, ch := range disc.Characters {
				if ch.SelectedByDefault {
					resp.Characters = append(resp.Characters, ch.Name)
				}
			}
			// Fallback if none passed trusted threshold
			if len(resp.Characters) == 0 {
				for i, ch := range disc.Characters {
					if i >= 3 {
						break
					}
					if ch.ShiftsInYear > 0 {
						resp.Characters = append(resp.Characters, ch.Name)
					}
				}
			}
		}
	} else {
		resp.Characters = cleanExplicit
		if len(resp.Characters) > 1 {
			isCustomCharSelection = true
		}
	}

	nameVariants := BuildNameVariants(resp.Characters)
	if resp.Ckey == "" && len(nameVariants) > 0 {
		conflicts, err := disputedCharactersDB(db, bounds, dateFrom, dateTo, nameVariants)
		if err != nil {
			return nil, err
		}
		resp.DisputedName = len(conflicts) > 0
	}

	monthlyCrew := make(map[int]int)
	monthlyAntag := make(map[int]int)
	monthlyDeaths := make(map[int]int)

	// A cold ERRO snapshot can take longer than all personal queries together.
	// Fetch it independently; only the request goroutine mutates the dossier.
	arenaReady := make(chan struct{})
	var arenaBundle *ErroYearBundle
	var arenaFailure any
	go func() {
		defer close(arenaReady)
		defer func() { arenaFailure = recover() }()
		arenaBundle = GetErroYearBundle(year)
	}()

	// Deaths need the manifest scope and total shifts, but not the bio,
	// communications or leave statistics. Hand off the scope once resolved.
	useStandardCrew := false
	crewScope := make(chan bool, 1)
	parallelReports(progress, preview, 1, total, func(progress Progress, publish Preview) {
		defer close(crewScope)
		progress.start(1, total, "crew")
		if len(nameVariants) > 0 {
			useStandardCrew = fillPlayerService(db, resp, nameVariants, dateFrom, dateTo, bounds, monthlyCrew)
			crewScope <- useStandardCrew
			publish("service", map[string]any{
				"ckey": resp.Ckey, "characters": resp.Characters,
				"total_shifts": resp.Crew.TotalShifts, "active_days": resp.Crew.ActiveDays,
				"top_jobs": resp.Crew.TopJobs,
			})
			fillPlayerCrewDetails(db, resp, nameVariants, dateFrom, dateTo, bounds, useStandardCrew, primary)
		}
		if resp.Ckey != "" || len(nameVariants) > 0 {
			fillPlayerScoreAwards(db, resp, year, nameVariants, dateFrom, dateTo, bounds)
		}
	}, func(progress Progress) {
		progress.start(3, total, "awards")
		if len(nameVariants) > 0 {
			fillPlayerTargeted(db, resp, nameVariants, dateFrom, dateTo, bounds)
		}

		fillPlayerAwards(db, resp, nameVariants, dateFrom, dateTo, bounds)

		fillPlayerAntag(db, resp, dateFrom, dateTo, bounds, monthlyAntag)
		if useStandardCrew, ok := <-crewScope; ok {
			progress.start(2, total, "deaths")
			fillPlayerDeaths(db, resp, nameVariants, dateFrom, dateTo, bounds, monthlyDeaths, useStandardCrew)
		}
	})
	if preview != nil {
		preview("record", map[string]any{
			"disputed_name": resp.DisputedName,
			"ckey":          resp.Ckey, "characters": resp.Characters,
			"crew": map[string]any{
				"total_shifts": resp.Crew.TotalShifts, "active_days": resp.Crew.ActiveDays,
				"survival_rate": resp.Crew.SurvivalRate, "top_jobs": resp.Crew.TopJobs,
			},
			"deaths": map[string]any{
				"total_deaths": resp.Deaths.TotalDeaths, "suicides": resp.Deaths.Suicides,
			},
			"antag": map[string]any{
				"antag_rounds": resp.Antag.AntagRounds, "winrate": resp.Antag.Winrate,
				"year_mmr_delta": resp.Antag.YearMMRDelta,
			},
			"targeted": map[string]any{
				"times_targeted": resp.Targeted.TimesTargeted, "survived_target": resp.Targeted.SurvivedTarget,
				"survival_pct": resp.Targeted.SurvivalPct,
			},
		})
	}
	progress.start(4, total, "arena")
	for m := 1; m <= 12; m++ {
		resp.Crew.Monthly = append(resp.Crew.Monthly, PlayerMonthlyStat{
			Month:       m,
			CrewShifts:  monthlyCrew[m],
			AntagRounds: monthlyAntag[m],
			Deaths:      monthlyDeaths[m],
		})
	}

	dists := yearDistributions(year, func(done, _ int, stage string) { progress.start(5+done, total, stage) })
	// The remote connection may still be retrying after the local dossier
	// is ready. For arena-only accounts the result is essential, so wait.
	remoteOptional := (resp.HasCrewData || resp.HasAntagData) && currentErroSourceTag(year) == "mysql"
	if !remoteOptional {
		<-arenaReady
	}
	missingRemote := remoteOptional
	select {
	case <-arenaReady:
		if arenaFailure != nil {
			panic(arenaFailure)
		}
		fillPlayerErroStats(arenaBundle, resp)
		missingRemote = remoteOptional && arenaBundle == nil
	default:
		// The goroutine only publishes into the year cache, never into resp.
	}
	// Use the same deduplicated credits and ownership rules as the station podium.
	if dists != nil && dists.DamageCredits != nil {
		if resp.Ckey != "" {
			resp.Crew.MostDamagedCount = dists.DamageCredits["ckey:"+NormalizeCkey(resp.Ckey)]
		}
		if resp.Ckey == "" && len(resp.Characters) == 1 {
			resp.Crew.MostDamagedCount = dists.CharDamageCredits[CanonicalKey(resp.Characters[0])]
		}
	}
	if resp.DisputedName {
		resp.Crew.MostDamagedCount = 0
	}
	progress.start(total-1, total, "compare")
	fillPlayerRankingsAndBenchmarksScoped(year, resp, isCustomCharSelection, dists, useStandardCrew)
	resp.Archetype = computeArchetype(resp)

	playerCacheMu.Lock()
	if len(playerCache) >= playerCacheMax {
		for k, v := range playerCache {
			if now.After(v.expiresAt) {
				delete(playerCache, k)
			}
		}
		if len(playerCache) >= playerCacheMax {
			playerCache = make(map[string]cachedPlayerWrapped)
		}
	}
	playerCache[cacheKey] = cachedPlayerWrapped{
		missingRemote: missingRemote,
		data:          resp,
		expiresAt:     now.Add(playerCacheTTL),
	}
	playerCacheMu.Unlock()

	return resp, nil
}

func fillPlayerService(db *gorm.DB, resp *PlayerWrappedResponse, variants []string, dateFrom, dateTo string, bounds roundBounds, monthlyCrew map[int]int) bool {
	// Decide the fallback once for the entire year, never per month.
	// DISTINCT keeps duplicate manifest entries from inflating shift counts.
	var rows []struct {
		Month, TotalShifts, ActiveDays int
		Standard                       bool
	}
	db.Raw(`
        WITH matching AS (
            SELECT m.root_id, r.date, m.assigned_role,
                   m.assigned_role IN ? AS standard
            FROM manifest_entries m
            JOIN roots r ON r.round_id = m.root_id
            WHERE r.date BETWEEN ? AND ?
              AND m.root_id BETWEEN ? AND ?
              AND lower(m.name) IN ?
        ), scoped AS (
            SELECT *, bool_or(standard) OVER () AS has_standard FROM matching
        )
        SELECT COALESCE(EXTRACT(MONTH FROM date)::int, 0) AS month,
               COUNT(DISTINCT root_id)::int AS total_shifts,
               COUNT(DISTINCT date)::int AS active_days,
               COALESCE(bool_or(standard), false) AS standard
        FROM scoped
        WHERE CASE WHEN has_standard THEN standard ELSE assigned_role <> 'MODE' END
        GROUP BY GROUPING SETS ((EXTRACT(MONTH FROM date)::int), ())
    `, CrewPositions(), dateFrom, dateTo, bounds.MinID, bounds.MaxID, variants).Scan(&rows)

	useStandardCrew := false
	for _, row := range rows {
		if row.Month != 0 {
			monthlyCrew[row.Month] = row.TotalShifts
			continue
		}
		resp.Crew.TotalShifts = row.TotalShifts
		resp.Crew.ActiveDays = row.ActiveDays
		resp.HasCrewData = row.TotalShifts > 0
		useStandardCrew = row.Standard
	}

	// Top jobs & departments (filter to CrewPositions when useStandardCrew is true)
	var jobRows []NameCount
	if useStandardCrew {
		db.Raw(`
			SELECT assigned_role AS name, COUNT(*)::int AS count
			FROM (
				SELECT DISTINCT ON (m.root_id, replace(replace(lower(btrim(m.name)), '&#39;', ''''), '&#34;', '"')) m.assigned_role
				FROM manifest_entries m
				JOIN roots r ON r.round_id = m.root_id
				WHERE r.date BETWEEN ? AND ?
				  AND m.root_id BETWEEN ? AND ?
				  AND lower(m.name) IN ?
				  AND m.assigned_role IN ?
				ORDER BY m.root_id, replace(replace(lower(btrim(m.name)), '&#39;', ''''), '&#34;', '"'), m.id
			) t
			GROUP BY assigned_role
			ORDER BY count DESC;
		`, dateFrom, dateTo, bounds.MinID, bounds.MaxID, variants, CrewPositions()).Scan(&jobRows)
	} else {
		db.Raw(`
			SELECT assigned_role AS name, COUNT(*)::int AS count
			FROM (
				SELECT DISTINCT ON (m.root_id, replace(replace(lower(btrim(m.name)), '&#39;', ''''), '&#34;', '"')) m.assigned_role
				FROM manifest_entries m
				JOIN roots r ON r.round_id = m.root_id
				WHERE r.date BETWEEN ? AND ?
				  AND m.root_id BETWEEN ? AND ?
				  AND lower(m.name) IN ?
				  AND m.assigned_role <> ''
				  AND m.assigned_role <> 'MODE'
				ORDER BY m.root_id, replace(replace(lower(btrim(m.name)), '&#39;', ''''), '&#34;', '"'), m.id
			) t
			GROUP BY assigned_role
			ORDER BY count DESC;
		`, dateFrom, dateTo, bounds.MinID, bounds.MaxID, variants).Scan(&jobRows)
	}

	deptAgg := make(map[string]int)
	for _, jr := range jobRows {
		deptAgg[ClassifyDepartment(jr.Name)] += jr.Count
	}
	deptSlice := make([]NameCount, 0, len(deptAgg))
	for k, v := range deptAgg {
		deptSlice = append(deptSlice, NameCount{Name: k, Count: v})
	}
	resp.Crew.Departments = sortNameCountsDesc(deptSlice, 0)
	resp.Crew.AllJobs = append([]NameCount(nil), jobRows...)
	resp.Crew.UniqueJobsCount = len(jobRows)
	if len(jobRows) > 6 {
		resp.Crew.TopJobs = jobRows[:6]
	} else {
		resp.Crew.TopJobs = jobRows
	}

	return useStandardCrew
}

type commLogRow struct {
	ID      int32
	RoundID int32
	Date    string
	Author  string
	Title   string
	Content string
	Type    string
}

func formatCommunicationQuote(cs commLogRow) (QuoteItem, bool) {
	cleanFull := SanitizeMarkupText(cs.Content)
	if cleanFull == "" {
		return QuoteItem{}, false
	}
	singleLine := strings.Join(strings.Fields(cleanFull), " ")
	preview := TruncateRunes(singleLine, 180)
	fullText := ""
	if cleanFull != preview {
		fullText = cleanFull
	}
	return QuoteItem{
		SourceID:  cs.ID,
		RoundID:   cs.RoundID,
		Date:      trimDate(cs.Date),
		Author:    CleanText(cs.Author),
		Role:      SanitizeMarkupText(cs.Title),
		Text:      preview,
		FullText:  fullText,
		ExtraInfo: cs.Type,
	}, true
}

const (
	defaultAnnouncesLimit = 50
	maxAnnouncesLimit     = 100
)

// NormalizeAnnounceKind validates and normalizes the teletype filter kind.
func NormalizeAnnounceKind(raw string) (string, bool) {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "", "all":
		return "all", true
	case "fax":
		return "fax", true
	case "station":
		return "station", true
	default:
		return "", false
	}
}

func clampAnnouncesPage(offset, limit int) (int, int) {
	if offset < 0 {
		offset = 0
	}
	if limit <= 0 {
		limit = defaultAnnouncesLimit
	}
	if limit > maxAnnouncesLimit {
		limit = maxAnnouncesLimit
	}
	return offset, limit
}

// PlayerAnnouncesContext returns paginated announcements and faxes for the player or characters in a year.
func PlayerAnnouncesContext(ctx context.Context, year int, rawCkey string, explicitChars []string, kind string, offset, limit int) (*PlayerAnnouncesResponse, error) {
	normKind, ok := NormalizeAnnounceKind(kind)
	if !ok {
		return nil, fmt.Errorf("invalid announce kind: %q", kind)
	}
	offset, limit = clampAnnouncesPage(offset, limit)

	if r.Database == nil {
		return nil, fmt.Errorf("database not initialized")
	}

	cleanExplicit := make([]string, 0, len(explicitChars))
	for _, ch := range explicitChars {
		ch = CleanText(ch)
		if ch != "" {
			cleanExplicit = append(cleanExplicit, ch)
		}
	}

	resolvedCkey := ""
	chars := cleanExplicit
	if strings.TrimSpace(rawCkey) != "" {
		if len(cleanExplicit) > 0 {
			resolvedCkey = NormalizeCkey(rawCkey)
		} else {
			disc, err := DiscoverPlayerCharacters(year, rawCkey)
			if err != nil {
				return nil, err
			}
			resolvedCkey = disc.ResolvedCkey
			if resolvedCkey == "" {
				resolvedCkey = NormalizeCkey(rawCkey)
			}
			for _, ch := range disc.Characters {
				if ch.SelectedByDefault {
					chars = append(chars, ch.Name)
				}
			}
			if len(chars) == 0 {
				for i, ch := range disc.Characters {
					if i >= 3 {
						break
					}
					if ch.ShiftsInYear > 0 {
						chars = append(chars, ch.Name)
					}
				}
			}
		}
	}
	if chars == nil {
		chars = []string{}
	}

	resp := &PlayerAnnouncesResponse{
		Year:       year,
		Ckey:       resolvedCkey,
		Characters: chars,
		Kind:       normKind,
		Offset:     offset,
		Limit:      limit,
		Items:      []QuoteItem{},
	}

	variants := BuildNameVariants(chars)
	if len(variants) == 0 {
		return resp, nil
	}

	db := r.Database.WithContext(ctx)
	dateFrom, dateTo, _ := YearDateRange(year)
	bounds := getYearRoundBoundsDB(db, dateFrom, dateTo)

	var counts struct {
		AllCount  int
		Announces int
		Faxes     int
	}
	if err := db.Raw(`
		SELECT COUNT(*)::int AS all_count,
		       COUNT(*) FILTER (WHERE c.type = 'station')::int AS announces,
		       COUNT(*) FILTER (WHERE c.type = 'fax-station')::int AS faxes
		FROM communication_logs c
		JOIN roots r ON r.round_id = c.root_id
		WHERE r.date BETWEEN ? AND ?
		  AND c.root_id BETWEEN ? AND ?
		  AND lower(c.author) IN ?
		  AND c.content <> '';
	`, dateFrom, dateTo, bounds.MinID, bounds.MaxID, variants).Scan(&counts).Error; err != nil {
		return nil, err
	}
	resp.AnnouncesCount = counts.Announces
	resp.FaxesCount = counts.Faxes
	switch normKind {
	case "fax":
		resp.Total = counts.Faxes
	case "station":
		resp.Total = counts.Announces
	default:
		resp.Total = counts.AllCount
	}

	var rows []commLogRow
	query := `
		SELECT c.id, c.root_id AS round_id, r.date::text AS date, c.author, c.title, c.content, c.type
		FROM communication_logs c
		JOIN roots r ON r.round_id = c.root_id
		WHERE r.date BETWEEN ? AND ?
		  AND c.root_id BETWEEN ? AND ?
		  AND lower(c.author) IN ?
		  AND c.content <> ''`
	args := []any{dateFrom, dateTo, bounds.MinID, bounds.MaxID, variants}
	if normKind == "fax" {
		query += ` AND c.type = 'fax-station'`
	} else if normKind == "station" {
		query += ` AND c.type = 'station'`
	}
	query += ` ORDER BY c.root_id DESC, c.id DESC LIMIT ? OFFSET ?;`
	args = append(args, limit+1, offset)

	if err := db.Raw(query, args...).Scan(&rows).Error; err != nil {
		return nil, err
	}
	if len(rows) > limit {
		resp.HasMore = true
		rows = rows[:limit]
	}
	for _, row := range rows {
		if item, ok := formatCommunicationQuote(row); ok {
			resp.Items = append(resp.Items, item)
		}
	}
	return resp, nil
}

func fillPlayerCrewDetails(db *gorm.DB, resp *PlayerWrappedResponse, variants []string, dateFrom, dateTo string, bounds roundBounds, useStandardCrew bool, primary *PortraitPersona) {
	crewPos := CrewPositions()
	// Captain round finishes (scores.captain)
	db.Raw(`
		WITH dedup_scores AS (
			SELECT DISTINCT ON (root_id) root_id, captain
			FROM scores
			WHERE root_id BETWEEN ? AND ?
			ORDER BY root_id, id DESC
		)
		SELECT COUNT(DISTINCT s.root_id)::int
		FROM dedup_scores s
		JOIN roots r ON r.round_id = s.root_id
		WHERE r.date BETWEEN ? AND ?
		  AND cardinality(s.captain) > 0
		  AND EXISTS (
			  SELECT 1 FROM unnest(s.captain) cap WHERE lower(cap) IN ?
		  );
	`, bounds.MinID, bounds.MaxID, dateFrom, dateTo, variants).Scan(&resp.Crew.CaptainFinishes)

	// Favorite species (exclude empty species: silicons & cryo'd characters)
	var favSpecies struct {
		Species string
	}
	if useStandardCrew {
		db.Raw(`
			SELECT m.species AS species
			FROM manifest_entries m
			JOIN roots r ON r.round_id = m.root_id
			WHERE r.date BETWEEN ? AND ?
			  AND m.root_id BETWEEN ? AND ?
			  AND lower(m.name) IN ?
			  AND m.assigned_role IN ?
			  AND m.species <> ''
			GROUP BY m.species
			ORDER BY COUNT(DISTINCT m.root_id) DESC
			LIMIT 1;
		`, dateFrom, dateTo, bounds.MinID, bounds.MaxID, variants, crewPos).Scan(&favSpecies)
	} else {
		db.Raw(`
			SELECT m.species AS species
			FROM manifest_entries m
			JOIN roots r ON r.round_id = m.root_id
			WHERE r.date BETWEEN ? AND ?
			  AND m.root_id BETWEEN ? AND ?
			  AND lower(m.name) IN ?
			  AND m.assigned_role <> 'MODE'
			  AND m.species <> ''
			GROUP BY m.species
			ORDER BY COUNT(DISTINCT m.root_id) DESC
			LIMIT 1;
		`, dateFrom, dateTo, bounds.MinID, bounds.MaxID, variants).Scan(&favSpecies)
	}
	resp.Crew.FavoriteSpecies = favSpecies.Species

	// Favorite daytime slot
	var favHour struct {
		Hinterval int
		Cnt       int
	}
	if useStandardCrew {
		db.Raw(`
			SELECT (EXTRACT(HOUR FROM r.end_time::time)::int - (EXTRACT(HOUR FROM r.end_time::time)::int % 2))::int AS hinterval,
			       COUNT(DISTINCT m.root_id)::int AS cnt
			FROM manifest_entries m
			JOIN roots r ON r.round_id = m.root_id
			WHERE r.date BETWEEN ? AND ?
			  AND m.root_id BETWEEN ? AND ?
			  AND lower(m.name) IN ?
			  AND m.assigned_role IN ?
			  AND r.end_time ~ '^\d{2}:\d{2}'
			GROUP BY hinterval
			ORDER BY cnt DESC
			LIMIT 1;
		`, dateFrom, dateTo, bounds.MinID, bounds.MaxID, variants, crewPos).Scan(&favHour)
	} else {
		db.Raw(`
			SELECT (EXTRACT(HOUR FROM r.end_time::time)::int - (EXTRACT(HOUR FROM r.end_time::time)::int % 2))::int AS hinterval,
			       COUNT(DISTINCT m.root_id)::int AS cnt
			FROM manifest_entries m
			JOIN roots r ON r.round_id = m.root_id
			WHERE r.date BETWEEN ? AND ?
			  AND m.root_id BETWEEN ? AND ?
			  AND lower(m.name) IN ?
			  AND m.assigned_role <> 'MODE'
			  AND r.end_time ~ '^\d{2}:\d{2}'
			GROUP BY hinterval
			ORDER BY cnt DESC
			LIMIT 1;
		`, dateFrom, dateTo, bounds.MinID, bounds.MaxID, variants).Scan(&favHour)
	}
	if favHour.Cnt > 0 {
		resp.Crew.FavoriteDaytime = fmt.Sprintf("%02d:00–%02d:00", favHour.Hinterval, (favHour.Hinterval+2)%24)
	}

	// Leave stats profile (deduplicated per round using latest leave row matching the player's manifest entry)
	var leaves []domain.LeaveStats
	if useStandardCrew {
		db.Raw(`
			SELECT DISTINCT ON (l.root_id)
				l.root_id, l.name, l.assigned_role, l.leave_type, l.leave_time
			FROM leave_stats l
			JOIN roots r ON r.round_id = l.root_id
			WHERE r.date BETWEEN ? AND ?
			  AND l.root_id BETWEEN ? AND ?
			  AND lower(l.name) IN ?
			  AND EXISTS (
			      SELECT 1 FROM manifest_entries m
			      WHERE m.root_id = l.root_id
			        AND lower(m.name) IN ?
			        AND replace(replace(lower(btrim(m.name)), '&#39;', ''''), '&#34;', '"') = replace(replace(lower(btrim(l.name)), '&#39;', ''''), '&#34;', '"')
			        AND m.assigned_role IN ?
			  )
			ORDER BY l.root_id, l.id DESC;
		`, dateFrom, dateTo, bounds.MinID, bounds.MaxID, variants, variants, crewPos).Scan(&leaves)
	} else {
		db.Raw(`
			SELECT DISTINCT ON (l.root_id)
				l.root_id, l.name, l.assigned_role, l.leave_type, l.leave_time
			FROM leave_stats l
			JOIN roots r ON r.round_id = l.root_id
			WHERE r.date BETWEEN ? AND ?
			  AND l.root_id BETWEEN ? AND ?
			  AND lower(l.name) IN ?
			  AND EXISTS (
			      SELECT 1 FROM manifest_entries m
			      WHERE m.root_id = l.root_id
			        AND lower(m.name) IN ?
			        AND replace(replace(lower(btrim(m.name)), '&#39;', ''''), '&#34;', '"') = replace(replace(lower(btrim(l.name)), '&#39;', ''''), '&#34;', '"')
			        AND m.assigned_role <> 'MODE'
			  )
			ORDER BY l.root_id, l.id DESC;
		`, dateFrom, dateTo, bounds.MinID, bounds.MaxID, variants, variants).Scan(&leaves)
	}

	lp := &resp.Crew.LeaveProfile
	lp.TotalLeaves = len(leaves)
	for _, lv := range leaves {
		switch lv.LeaveType {
		case stats.Cryo:
			lp.Cryopod++
		case stats.GhostedInCryo:
			lp.GhostedInCryo++
		case stats.Ghosted:
			lp.Ghosted++
		case stats.Disconnected:
			lp.Disconnected++
		}
		if stats.IsRoundStartLeaver(lv) {
			lp.EarlyLeaverCount++
		}
	}
	if resp.Crew.TotalShifts > lp.TotalLeaves {
		lp.StayedUntilEnd = resp.Crew.TotalShifts - lp.TotalLeaves
	}

	// Announcements & faxes authored
	var commCounts struct {
		Announces int
		Faxes     int
	}
	db.Raw(`
		SELECT COUNT(*) FILTER (WHERE c.type = 'station')::int AS announces,
		       COUNT(*) FILTER (WHERE c.type = 'fax-station')::int AS faxes
		FROM communication_logs c
		JOIN roots r ON r.round_id = c.root_id
		WHERE r.date BETWEEN ? AND ?
		  AND c.root_id BETWEEN ? AND ?
		  AND lower(c.author) IN ?;
	`, dateFrom, dateTo, bounds.MinID, bounds.MaxID, variants).Scan(&commCounts)
	resp.Crew.AnnouncesCount = commCounts.Announces
	resp.Crew.FaxesCount = commCounts.Faxes

	var commSamples []commLogRow
	db.Raw(`
		SELECT c.id, c.root_id AS round_id, r.date::text AS date, c.author, c.title, c.content, c.type
		FROM communication_logs c
		JOIN roots r ON r.round_id = c.root_id
		WHERE r.date BETWEEN ? AND ?
		  AND c.root_id BETWEEN ? AND ?
		  AND lower(c.author) IN ?
		  AND c.content <> ''
		ORDER BY char_length(c.content) DESC, c.root_id DESC
		LIMIT 8;
	`, dateFrom, dateTo, bounds.MinID, bounds.MaxID, variants).Scan(&commSamples)
	for _, cs := range commSamples {
		item, ok := formatCommunicationQuote(cs)
		if !ok {
			continue
		}
		resp.Crew.AnnounceSamples = append(resp.Crew.AnnounceSamples, item)
		if len(resp.Crew.AnnounceSamples) >= 4 {
			break
		}
	}

	// Combat Buddies (co-occurring crewmates across rounds)
	var buddyRows []NameCount
	db.Raw(`
		WITH my_rounds AS MATERIALIZED (
			SELECT DISTINCT m.root_id
			FROM manifest_entries m
			JOIN roots r ON r.round_id = m.root_id
			WHERE r.date BETWEEN ? AND ?
			  AND m.root_id BETWEEN ? AND ?
			  AND lower(m.name) IN ?
		)
		SELECT MAX(btrim(m.name)) AS name, COUNT(DISTINCT m.root_id)::int AS count
		FROM manifest_entries m
		JOIN my_rounds mr ON mr.root_id = m.root_id
		WHERE lower(m.name) NOT IN ?
		  AND btrim(m.name) <> ''
		  AND m.assigned_role <> 'MODE'
		  AND lower(m.name) NOT LIKE 'maintenance drone%'
		  AND lower(m.name) NOT LIKE 'syndicate drone%'
		GROUP BY replace(replace(lower(btrim(m.name)), '&#39;', ''''), '&#34;', '"')
		ORDER BY count DESC, name
		LIMIT 100;
	`, dateFrom, dateTo, bounds.MinID, bounds.MaxID, variants, variants).Scan(&buddyRows)
	resp.Crew.CombatBuddies = mergeCanonicalNameCounts(buddyRows, true, 6)

	// Favorite Bio (species, gender, age in year + flavor across all history due to CleanDuplicatedFlavors)
	bioName := ""
	if primary != nil {
		for _, name := range resp.Characters {
			if CanonicalKey(name) == CanonicalKey(primary.Name) {
				bioName = primary.Name
				break
			}
		}
	}
	useVerified := bioName != ""
	if !useVerified {
		var topChar struct {
			Name string
		}
		db.Raw(`
		SELECT m.name
		FROM manifest_entries m
		JOIN roots r ON r.round_id = m.root_id
		WHERE r.date BETWEEN ? AND ?
		  AND m.root_id BETWEEN ? AND ?
		  AND lower(m.name) IN ?
		GROUP BY m.name
		ORDER BY COUNT(DISTINCT m.root_id) DESC, m.name COLLATE "C"
		LIMIT 1;
	`, dateFrom, dateTo, bounds.MinID, bounds.MaxID, variants).Scan(&topChar)

		bioName = CleanText(topChar.Name)
	}
	if bioName == "" && len(resp.Characters) > 0 {
		bioName = resp.Characters[0]
	}
	if bioName != "" {
		bioVariants := BuildNameVariants([]string{bioName})
		var bioAgg struct {
			Species string
			Gender  string
			Age     int
		}
		db.Raw(`
			SELECT
				(SELECT m.species FROM manifest_entries m JOIN roots r ON r.round_id = m.root_id WHERE r.date BETWEEN ? AND ? AND m.root_id BETWEEN ? AND ? AND lower(m.name) IN ? AND m.species <> '' GROUP BY 1 ORDER BY COUNT(DISTINCT m.root_id) DESC, m.species LIMIT 1) AS species,
				(SELECT m.gender FROM manifest_entries m JOIN roots r ON r.round_id = m.root_id WHERE r.date BETWEEN ? AND ? AND m.root_id BETWEEN ? AND ? AND lower(m.name) IN ? AND m.gender <> '' GROUP BY 1 ORDER BY COUNT(DISTINCT m.root_id) DESC, m.gender LIMIT 1) AS gender,
				(SELECT m.age::int FROM manifest_entries m JOIN roots r ON r.round_id = m.root_id WHERE r.date BETWEEN ? AND ? AND m.root_id BETWEEN ? AND ? AND lower(m.name) IN ? AND m.age > 0 GROUP BY 1 ORDER BY COUNT(*) DESC LIMIT 1) AS age;
		`, dateFrom, dateTo, bounds.MinID, bounds.MaxID, bioVariants,
			dateFrom, dateTo, bounds.MinID, bounds.MaxID, bioVariants,
			dateFrom, dateTo, bounds.MinID, bounds.MaxID, bioVariants).Scan(&bioAgg)

		var flavorRow struct {
			ID     int32
			Flavor string
		}
		db.Raw(`
			WITH hits AS MATERIALIZED (
				SELECT m.id, m.root_id, m.flavor
				FROM manifest_entries m
				WHERE lower(m.name) IN ?
				  AND m.flavor IS NOT NULL
				  AND char_length(m.flavor) > 5
			)
			SELECT id, flavor
			FROM hits
			ORDER BY root_id DESC
			LIMIT 1;
		`, bioVariants).Scan(&flavorRow)

		if useVerified {
			bioAgg.Species = primary.Species
			bioAgg.Gender = primary.Gender
		}
		resp.Crew.FavoriteBio = CharacterBio{
			Name:          bioName,
			Species:       bioAgg.Species,
			Gender:        bioAgg.Gender,
			Age:           bioAgg.Age,
			SourceID:      flavorRow.ID,
			FlavorPreview: CleanText(flavorRow.Flavor),
		}
	}

}

func fillPlayerScoreAwards(db *gorm.DB, resp *PlayerWrappedResponse, year int, variants []string, dateFrom, dateTo string, bounds roundBounds) {
	// Richest & Most damaged hits in year (match by ckey OR character name, enforcing richestMinDate and > 0)
	richDateFrom := richestMinDate(year, dateFrom)
	var scoreAwards struct {
		RichestCount     int
		BestCash         float64
		MostDamagedCount int
		WorstDamage      int
	}
	switch {
	case resp.Ckey != "" && len(variants) > 0:
		db.Raw(`
			WITH dedup_scores AS (
				SELECT DISTINCT ON (root_id) root_id, richestkey, richestname, richestcash, dmgestkey, dmgestname, dmgestdamage
				FROM scores
				WHERE root_id BETWEEN ? AND ?
				ORDER BY root_id, id DESC
			)
			SELECT
				COUNT(*) FILTER (WHERE r.date >= ? AND s.richestcash > 0 AND (regexp_replace(lower(s.richestkey), '[^a-z0-9]', '', 'g') = ? OR (regexp_replace(lower(s.richestkey), '[^a-z0-9]', '', 'g') = '' AND lower(s.richestname) IN ?)))::int AS richest_count,
				COALESCE(MAX(s.richestcash) FILTER (WHERE r.date >= ? AND s.richestcash > 0 AND (regexp_replace(lower(s.richestkey), '[^a-z0-9]', '', 'g') = ? OR (regexp_replace(lower(s.richestkey), '[^a-z0-9]', '', 'g') = '' AND lower(s.richestname) IN ?))), 0) AS best_cash,
				COUNT(*) FILTER (WHERE s.dmgestdamage > 0 AND (regexp_replace(lower(s.dmgestkey), '[^a-z0-9]', '', 'g') = ? OR (regexp_replace(lower(s.dmgestkey), '[^a-z0-9]', '', 'g') = '' AND lower(s.dmgestname) IN ?)))::int AS most_damaged_count,
				COALESCE(MAX(s.dmgestdamage) FILTER (WHERE s.dmgestdamage > 0 AND (regexp_replace(lower(s.dmgestkey), '[^a-z0-9]', '', 'g') = ? OR (regexp_replace(lower(s.dmgestkey), '[^a-z0-9]', '', 'g') = '' AND lower(s.dmgestname) IN ?))), 0)::int AS worst_damage
			FROM dedup_scores s
			JOIN roots r ON r.round_id = s.root_id
			WHERE r.date BETWEEN ? AND ?;
		`, bounds.MinID, bounds.MaxID, richDateFrom, resp.Ckey, variants, richDateFrom, resp.Ckey, variants, resp.Ckey, variants, resp.Ckey, variants, dateFrom, dateTo).Scan(&scoreAwards)
	case resp.Ckey != "":
		db.Raw(`
			WITH dedup_scores AS (
				SELECT DISTINCT ON (root_id) root_id, richestkey, richestcash, dmgestkey, dmgestdamage
				FROM scores
				WHERE root_id BETWEEN ? AND ?
				ORDER BY root_id, id DESC
			)
			SELECT
				COUNT(*) FILTER (WHERE r.date >= ? AND s.richestcash > 0 AND regexp_replace(lower(s.richestkey), '[^a-z0-9]', '', 'g') = ?)::int AS richest_count,
				COALESCE(MAX(s.richestcash) FILTER (WHERE r.date >= ? AND s.richestcash > 0 AND regexp_replace(lower(s.richestkey), '[^a-z0-9]', '', 'g') = ?), 0) AS best_cash,
				COUNT(*) FILTER (WHERE s.dmgestdamage > 0 AND regexp_replace(lower(s.dmgestkey), '[^a-z0-9]', '', 'g') = ?)::int AS most_damaged_count,
				COALESCE(MAX(s.dmgestdamage) FILTER (WHERE s.dmgestdamage > 0 AND regexp_replace(lower(s.dmgestkey), '[^a-z0-9]', '', 'g') = ?), 0)::int AS worst_damage
			FROM dedup_scores s
			JOIN roots r ON r.round_id = s.root_id
			WHERE r.date BETWEEN ? AND ?;
		`, bounds.MinID, bounds.MaxID, richDateFrom, resp.Ckey, richDateFrom, resp.Ckey, resp.Ckey, resp.Ckey, dateFrom, dateTo).Scan(&scoreAwards)
	case len(variants) > 0:
		db.Raw(`
			WITH dedup_scores AS (
				SELECT DISTINCT ON (root_id) root_id, richestname, richestcash, dmgestname, dmgestdamage
				FROM scores
				WHERE root_id BETWEEN ? AND ?
				ORDER BY root_id, id DESC
			)
			SELECT
				COUNT(*) FILTER (WHERE r.date >= ? AND s.richestcash > 0 AND lower(s.richestname) IN ?)::int AS richest_count,
				COALESCE(MAX(s.richestcash) FILTER (WHERE r.date >= ? AND s.richestcash > 0 AND lower(s.richestname) IN ?), 0) AS best_cash,
				COUNT(*) FILTER (WHERE s.dmgestdamage > 0 AND lower(s.dmgestname) IN ?)::int AS most_damaged_count,
				COALESCE(MAX(s.dmgestdamage) FILTER (WHERE s.dmgestdamage > 0 AND lower(s.dmgestname) IN ?), 0)::int AS worst_damage
			FROM dedup_scores s
			JOIN roots r ON r.round_id = s.root_id
			WHERE r.date BETWEEN ? AND ?;
		`, bounds.MinID, bounds.MaxID, richDateFrom, variants, richDateFrom, variants, variants, variants, dateFrom, dateTo).Scan(&scoreAwards)
	}
	resp.Crew.RichestCount = scoreAwards.RichestCount
	resp.Crew.BestCash = scoreAwards.BestCash
	resp.Crew.MostDamagedCount = scoreAwards.MostDamagedCount
	resp.Crew.WorstDamage = scoreAwards.WorstDamage
}

func fillPlayerDeaths(db *gorm.DB, resp *PlayerWrappedResponse, variants []string, dateFrom, dateTo string, bounds roundBounds, monthlyDeaths map[int]int, useStandardCrew bool) {
	var deathAggRows []struct {
		RootID           int32
		Date             string
		Map              string
		Mode             string
		FromSuicide      int32
		LastAttackerName string
		TimeOfDeath      string
		Brute            float64
		Fire             float64
		Toxin            float64
		Oxy              float64
		Clone            float64
		Brain            float64
	}

	db.Raw(`
		WITH dedup_deaths AS (
			SELECT DISTINCT ON (d.root_id, replace(replace(lower(d.mind_name), '&#39;', ''''), '&#34;', '"'), d.time_of_death)
				d.id, d.root_id, r.date::text AS date, r.map, r.mode,
				d.from_suicide, d.last_attacker_name, d.time_of_death
			FROM deaths d
			JOIN roots r ON r.round_id = d.root_id
			WHERE r.date BETWEEN ? AND ?
			  AND d.root_id BETWEEN ? AND ?
			  AND lower(d.mind_name) IN ?
			ORDER BY d.root_id, replace(replace(lower(d.mind_name), '&#39;', ''''), '&#34;', '"'), d.time_of_death, d.id
		)
		SELECT dd.root_id, dd.date, dd.map, dd.mode,
		       dd.from_suicide,
		       COALESCE(dd.last_attacker_name, '') AS last_attacker_name,
		       COALESCE(dd.time_of_death, '') AS time_of_death,
		       COALESCE(dm.brute, 0) AS brute,
		       COALESCE(dm.fire, 0) AS fire,
		       COALESCE(dm.toxin, 0) AS toxin,
		       COALESCE(dm.oxy, 0) AS oxy,
		       COALESCE(dm.clone, 0) AS clone,
		       COALESCE(dm.brain, 0) AS brain
		FROM dedup_deaths dd
		LEFT JOIN damages dm ON dm.deaths_id = dd.id;
	`, dateFrom, dateTo, bounds.MinID, bounds.MaxID, variants).Scan(&deathAggRows)

	variantSet := make(map[string]struct{}, len(variants))
	for _, v := range variants {
		variantSet[v] = struct{}{}
	}
	diedRounds := make(map[int32]struct{}, len(deathAggRows))
	var sumBrute, sumFire, sumToxin, sumOxy, sumClone, sumBrain float64
	suicides := 0
	selfKills := 0
	sumDeathMin := 0
	cntDeathMin := 0
	fastestMin := 999999

	for _, dr := range deathAggRows {
		diedRounds[dr.RootID] = struct{}{}
		_, attackerIsSelf := variantSet[strings.ToLower(dr.LastAttackerName)]
		if dr.FromSuicide > 0 {
			suicides++
		}
		if dr.FromSuicide > 0 || attackerIsSelf {
			selfKills++
		}
		sumBrute += dr.Brute
		sumFire += dr.Fire
		sumToxin += dr.Toxin
		sumOxy += dr.Oxy
		sumClone += dr.Clone
		sumBrain += dr.Brain

		trimmedDate := trimDate(dr.Date)
		if len(trimmedDate) >= 7 {
			if month, err := strconv.Atoi(trimmedDate[5:7]); err == nil && month >= 1 && month <= 12 {
				monthlyDeaths[month]++
			}
		}

		if dr.TimeOfDeath != "" {
			if mins, ok := ParseElapsedShiftMinute(dr.TimeOfDeath); ok && mins >= 1 {
				sumDeathMin += mins
				cntDeathMin++
				if mins < fastestMin {
					fastestMin = mins
					resp.Deaths.FastestDeath = RecordRound{
						RoundID: dr.RootID,
						Date:    trimmedDate,
						Value:   float64(mins),
						Label:   fmt.Sprintf("на %d-й мин.", mins),
						SubText: fmt.Sprintf("%s · %s", NormalizeMapName(dr.Map), dr.Mode),
					}
				}
			}
		}
	}

	resp.Deaths.TotalDeaths = len(deathAggRows)
	resp.Deaths.RoundsDied = len(diedRounds)
	resp.Deaths.Suicides = suicides
	resp.Deaths.SelfKills = selfKills
	resp.Deaths.Damage = DamageBreakdown{
		Brute: float64(int(sumBrute)),
		Fire:  float64(int(sumFire)),
		Toxin: float64(int(sumToxin)),
		Oxy:   float64(int(sumOxy)),
		Clone: float64(int(sumClone)),
		Brain: float64(int(sumBrain)),
	}
	resp.Deaths.MainCause = dominantDamageLabel(resp.Deaths.Damage)
	if cntDeathMin > 0 {
		resp.Deaths.AvgDeathMin = int(math.Round(float64(sumDeathMin) / float64(cntDeathMin)))
	}

	// Survival rate across manifest shifts
	if resp.Crew.TotalShifts > 0 {
		var diedInManifestRounds int
		if useStandardCrew {
			db.Raw(`
				SELECT COUNT(DISTINCT m.root_id)::int
				FROM manifest_entries m
				JOIN roots r ON r.round_id = m.root_id
				JOIN deaths d ON d.root_id = m.root_id AND lower(d.mind_name) IN ?
				WHERE r.date BETWEEN ? AND ?
				  AND m.root_id BETWEEN ? AND ?
				  AND d.root_id BETWEEN ? AND ?
				  AND lower(m.name) IN ?
				  AND m.assigned_role IN ?;
			`, variants, dateFrom, dateTo, bounds.MinID, bounds.MaxID, bounds.MinID, bounds.MaxID, variants, CrewPositions()).Scan(&diedInManifestRounds)
		} else {
			db.Raw(`
				SELECT COUNT(DISTINCT m.root_id)::int
				FROM manifest_entries m
				JOIN roots r ON r.round_id = m.root_id
				JOIN deaths d ON d.root_id = m.root_id AND lower(d.mind_name) IN ?
				WHERE r.date BETWEEN ? AND ?
				  AND m.root_id BETWEEN ? AND ?
				  AND d.root_id BETWEEN ? AND ?
				  AND lower(m.name) IN ?
				  AND m.assigned_role <> 'MODE';
			`, variants, dateFrom, dateTo, bounds.MinID, bounds.MaxID, bounds.MinID, bounds.MaxID, variants).Scan(&diedInManifestRounds)
		}
		survived := resp.Crew.TotalShifts - diedInManifestRounds
		if survived < 0 {
			survived = 0
		}
		resp.Crew.SurvivalRate = roundPct(survived, resp.Crew.TotalShifts)
	}

	// Top Nemesis (who killed this player most often, deduplicating deaths before attacker filter)
	var nemesisRows []NameCount
	db.Raw(`
		WITH dedup_deaths AS (
			SELECT DISTINCT ON (d.root_id, replace(replace(lower(btrim(d.mind_name)), '&#39;', ''''), '&#34;', '"'), d.time_of_death)
				d.mind_name,
				d.last_attacker_name
			FROM deaths d
			JOIN roots r ON r.round_id = d.root_id
			WHERE r.date BETWEEN ? AND ?
			  AND d.root_id BETWEEN ? AND ?
			  AND lower(d.mind_name) IN ?
			ORDER BY d.root_id, replace(replace(lower(btrim(d.mind_name)), '&#39;', ''''), '&#34;', '"'), d.time_of_death, d.id
		)
		SELECT MAX(btrim(last_attacker_name)) AS name, COUNT(*)::int AS count
		FROM dedup_deaths
		WHERE btrim(last_attacker_name) <> ''
		  AND lower(btrim(last_attacker_name)) <> 'unknown'
		  AND lower(last_attacker_name) NOT IN ?
		  AND replace(replace(lower(btrim(last_attacker_name)), '&#39;', ''''), '&#34;', '"') <> replace(replace(lower(btrim(mind_name)), '&#39;', ''''), '&#34;', '"')
		GROUP BY replace(replace(lower(btrim(last_attacker_name)), '&#39;', ''''), '&#34;', '"')
		ORDER BY count DESC, name
		LIMIT 100;
	`, dateFrom, dateTo, bounds.MinID, bounds.MaxID, variants, variants).Scan(&nemesisRows)
	resp.Deaths.TopNemesis = mergeCanonicalNameCounts(nemesisRows, false, 5)

	// Kills made BY this player (matching server.go global death deduplication)
	var killVictimRows []struct {
		MindName string
	}
	db.Raw(`
		WITH candidate_rounds AS MATERIALIZED (
			SELECT DISTINCT d.root_id
			FROM deaths d
			JOIN roots r ON r.round_id = d.root_id
			WHERE r.date BETWEEN ? AND ?
			  AND d.root_id BETWEEN ? AND ?
			  AND lower(d.last_attacker_name) IN ?
		),
		dedup_deaths AS (
			SELECT DISTINCT ON (d.root_id, replace(replace(lower(btrim(d.mind_name)), '&#39;', ''''), '&#34;', '"'), d.time_of_death)
				d.mind_name,
				d.last_attacker_name
			FROM deaths d
			JOIN candidate_rounds cr ON cr.root_id = d.root_id
			WHERE d.root_id BETWEEN ? AND ?
			  AND btrim(d.mind_name) <> ''
			  AND lower(btrim(d.mind_name)) <> 'unknown'
			ORDER BY d.root_id, replace(replace(lower(btrim(d.mind_name)), '&#39;', ''''), '&#34;', '"'), d.time_of_death, d.id
		)
		SELECT mind_name
		FROM dedup_deaths
		WHERE lower(last_attacker_name) IN ?;
	`, dateFrom, dateTo, bounds.MinID, bounds.MaxID, variants, bounds.MinID, bounds.MaxID, variants).Scan(&killVictimRows)

	selfSet := make(map[string]struct{}, len(resp.Characters))
	for _, ch := range resp.Characters {
		selfSet[CanonicalKey(ch)] = struct{}{}
	}
	victimCounts := make(map[string]int)
	for _, kv := range killVictimRows {
		ck := CanonicalKey(kv.MindName)
		if ck == "" || ck == "unknown" {
			continue
		}
		if _, isSelf := selfSet[ck]; isSelf {
			continue
		}
		resp.Deaths.KillsTotal++
		victimCounts[CleanText(kv.MindName)]++
	}
	vSlice := make([]NameCount, 0, len(victimCounts))
	for name, cnt := range victimCounts {
		vSlice = append(vSlice, NameCount{Name: name, Count: cnt})
	}
	resp.Deaths.TopVictims = mergeCanonicalNameCounts(vSlice, false, 5)

	// Z=2 death points across supported maps (grouped with role, killer, round, and phrase metadata)
	var deathMapRows []struct {
		MapName          string
		X                int
		Y                int
		AssignedRole     string
		LastAttackerName string
		RoundID          int32
		LastPhrase       string
	}
	db.Raw(`
		SELECT DISTINCT ON (d.root_id, replace(replace(lower(d.mind_name), '&#39;', ''''), '&#34;', '"'), d.time_of_death)
			r.map AS map_name,
			d.death_x AS x,
			d.death_y AS y,
			COALESCE(d.assigned_role, '') AS assigned_role,
			COALESCE(d.last_attacker_name, '') AS last_attacker_name,
			d.root_id AS round_id,
			COALESCE(d.last_phrase, '') AS last_phrase
		FROM deaths d
		JOIN roots r ON r.round_id = d.root_id
		WHERE r.date BETWEEN ? AND ?
		  AND d.root_id BETWEEN ? AND ?
		  AND lower(d.mind_name) IN ?
		  AND (r.map LIKE 'Box Station%' OR r.map LIKE 'Gamma Station%' OR r.map LIKE 'Falcon Station%' OR r.map LIKE 'Prometheus Station%')
		  AND d.death_z = 2
		  AND d.death_x BETWEEN 1 AND 255
		  AND d.death_y BETWEEN 1 AND 255
		ORDER BY d.root_id DESC, replace(replace(lower(d.mind_name), '&#39;', ''''), '&#34;', '"'), d.time_of_death, d.id DESC;
	`, dateFrom, dateTo, bounds.MinID, bounds.MaxID, variants).Scan(&deathMapRows)

	type xyKey struct{ x, y int }
	type tileMetaAcc struct {
		count      int
		roleCounts map[string]int
		lastKiller string
		roundID    int32
		lastPhrase string
	}
	ptsByMap := make(map[string]map[xyKey]*tileMetaAcc)
	totByMap := make(map[string]int)
	for _, row := range deathMapRows {
		norm := NormalizeMapName(row.MapName)
		if _, _, img := StationMapImage(norm); img == "" {
			continue
		}
		if ptsByMap[norm] == nil {
			ptsByMap[norm] = make(map[xyKey]*tileMetaAcc)
		}
		k := xyKey{row.X, row.Y}
		cell := ptsByMap[norm][k]
		if cell == nil {
			cell = &tileMetaAcc{roleCounts: make(map[string]int, 2)}
			ptsByMap[norm][k] = cell
		}
		cell.count++
		totByMap[norm]++

		role := strings.TrimSpace(row.AssignedRole)
		if isInformativeHeatmapRole(role) {
			cell.roleCounts[role]++
		}
		if row.RoundID > cell.roundID {
			cell.roundID = row.RoundID
		}
		killer := CleanText(row.LastAttackerName)
		killerKey := CanonicalKey(killer)
		if killer != "" && killerKey != "unknown" {
			if _, isSelf := selfSet[killerKey]; !isSelf && cell.lastKiller == "" {
				cell.lastKiller = killer
			}
		}
		phrase := CleanText(row.LastPhrase)
		if phrase != "" && cell.lastPhrase == "" {
			cell.lastPhrase = TruncateRunes(phrase, 90)
		}
	}

	deathMaps := make([]PlayerDeathMapLayer, 0, len(ptsByMap))
	for _, norm := range supportedStationMaps() {
		mPts := ptsByMap[norm]
		mKey, mTitle, mImg := StationMapImage(norm)
		if mImg == "" {
			continue
		}
		pts := make([]HeatPoint, 0, len(mPts))
		for k, cell := range mPts {
			bestRole := ""
			bestRoleCnt := 0
			for role, cnt := range cell.roleCounts {
				if cnt > bestRoleCnt || (cnt == bestRoleCnt && role < bestRole) {
					bestRole = role
					bestRoleCnt = cnt
				}
			}
			pts = append(pts, HeatPoint{
				X:          k.x,
				Y:          k.y,
				Count:      cell.count,
				TopRole:    bestRole,
				LastKiller: cell.lastKiller,
				RoundID:    cell.roundID,
				LastPhrase: cell.lastPhrase,
			})
		}
		sort.Slice(pts, func(i, j int) bool {
			if pts[i].Count == pts[j].Count {
				if pts[i].RoundID != pts[j].RoundID {
					return pts[i].RoundID > pts[j].RoundID
				}
				if pts[i].X != pts[j].X {
					return pts[i].X < pts[j].X
				}
				return pts[i].Y < pts[j].Y
			}
			return pts[i].Count > pts[j].Count
		})
		deathMaps = append(deathMaps, PlayerDeathMapLayer{
			MapKey:      mKey,
			Title:       mTitle,
			ImageURL:    mImg,
			TotalDeaths: totByMap[norm],
			Points:      pts,
		})
	}
	sort.Slice(deathMaps, func(i, j int) bool {
		if deathMaps[i].TotalDeaths == deathMaps[j].TotalDeaths {
			return deathMaps[i].Title < deathMaps[j].Title
		}
		return deathMaps[i].TotalDeaths > deathMaps[j].TotalDeaths
	})
	resp.Deaths.DeathMaps = deathMaps
	resp.Deaths.DeathMapTitle = deathMaps[0].Title
	resp.Deaths.DeathMapImage = deathMaps[0].ImageURL
	resp.Deaths.DeathPoints = deathMaps[0].Points

	// The client shuffles the full pool. Collapse duplicate records of the
	// same line by the same character in one round, including reruns of imports.
	if len(variants) > 0 {
		resp.Deaths.LastPhrases, _ = lastWordsDB(db, dateFrom, dateTo, bounds, variants)
	}
}

const lastWordContextSQL = `
		SELECT q.*, dm.brute, dm.fire, dm.toxin, dm.oxy, dm.brain, dm.clone,
		       (SELECT CASE WHEN COUNT(DISTINCT m.assigned_role) = 1 THEN MIN(m.assigned_role) END
		        FROM manifest_entries m
		        WHERE m.root_id = q.round_id AND lower(btrim(m.name)) = lower(btrim(q.attacker))
		          AND m.assigned_role NOT IN ('', 'MODE')) AS attacker_role
		FROM sample q LEFT JOIN damages dm ON dm.deaths_id = q.id`

// RankedPhraseContext supplements the existing card title, text and round.
type RankedPhraseContext struct {
	MapName      string  `json:"-"`
	X            int     `json:"-"`
	Y            int     `json:"-"`
	Z            int     `json:"-"`
	Date         string  `json:"date,omitempty"`
	Time         string  `json:"time,omitempty"`
	Author       string  `json:"author,omitempty"`
	Role         string  `json:"role,omitempty"`
	DamageType   string  `json:"damage_type,omitempty"`
	DamageValue  float64 `json:"damage_value,omitempty"`
	Attacker     string  `json:"attacker,omitempty"`
	AttackerRole string  `json:"attacker_role,omitempty"`
}

// RankedPhraseContexts looks up both ends of the ranking in one query, independently
// of the year and random sample used by the station report.
func RankedPhraseContexts(db *gorm.DB, ids []int32) (map[int32]RankedPhraseContext, error) {
	result := make(map[int32]RankedPhraseContext)
	if len(ids) == 0 {
		return result, nil
	}
	var rows []lastWordRow
	err := db.Raw(`WITH sample AS (
        SELECT d.id,d.root_id AS round_id,r.date::text AS date,d.time_of_death,
            r.map AS map_name,d.death_x AS x,d.death_y AS y,d.death_z AS z,
            d.mind_name AS author,d.assigned_role,d.last_attacker_name AS attacker
        FROM deaths d LEFT JOIN roots r ON r.round_id=d.root_id
        WHERE d.id IN ?
    ) `+lastWordContextSQL, ids).Scan(&rows).Error
	if err != nil {
		return nil, err
	}
	for _, row := range rows {
		q := row.quote()
		if CanonicalKey(q.Author) == "unknown" {
			q.Author = ""
		}
		role, _, _ := TranslateJobMeta(q.Role)
		attackerRole, _, _ := TranslateJobMeta(q.AttackerRole)
		damage := ""
		if q.DamageValue > 0 {
			_, suffix, _ := strings.Cut(dominantDamageLabel(row.DamageBreakdown), " (")
			damage = strings.TrimSuffix(suffix, ")")
		}
		result[row.ID] = RankedPhraseContext{
			MapName: row.MapName, X: row.X, Y: row.Y, Z: row.Z,
			Date: q.Date, Time: CleanText(row.TimeOfDeath), Author: q.Author, Role: role,
			DamageType: damage, DamageValue: q.DamageValue, Attacker: q.Attacker, AttackerRole: attackerRole,
		}
	}
	return result, nil
}

// The station draws a bounded sample, a character gets their full pool.
// Select the exact death before joining damage and the same round's manifest.
func lastWords(from, to string, bounds roundBounds, variants []string) ([]QuoteItem, int) {
	return lastWordsDB(r.Database, from, to, bounds, variants)
}

func lastWordsDB(db *gorm.DB, from, to string, bounds roundBounds, variants []string) ([]QuoteItem, int) {
	distinct := "d.root_id, lower(btrim(d.last_phrase))"
	filter := "AND d.mind_name <> '' AND lower(d.mind_name) <> 'unknown'"
	order := "ORDER BY md5(round_id::text || last_phrase), round_id, last_phrase LIMIT 160"
	args := []any{from, to, bounds.MinID, bounds.MaxID}
	if len(variants) > 0 {
		distinct = "d.root_id, lower(d.mind_name), lower(btrim(d.last_phrase))"
		filter = "AND lower(d.mind_name) IN ?"
		order = "ORDER BY round_id DESC, id"
		args = append(args, variants)
	}
	var rows []lastWordRow
	query := `
		WITH dedup AS (
			SELECT DISTINCT ON (` + distinct + `)
			       d.id, d.root_id AS round_id, r.date::text AS date, d.mind_name AS author,
			       d.assigned_role, d.last_phrase, d.last_attacker_name AS attacker
			FROM deaths d JOIN roots r ON r.round_id = d.root_id
			WHERE r.date BETWEEN ? AND ? AND d.root_id BETWEEN ? AND ?
			  AND btrim(d.last_phrase) <> '' ` + filter + `
			ORDER BY ` + distinct + `, d.id
		), sample AS (
			SELECT *, COUNT(*) OVER () AS total_phrases FROM dedup ` + order + `
		)
		` + lastWordContextSQL + `
		ORDER BY q.round_id DESC, q.id`
	db.Raw(query, args...).Scan(&rows)
	out := make([]QuoteItem, 0, len(rows))
	total := 0
	for _, row := range rows {
		total = row.TotalPhrases
		quote := row.quote()
		if quote.Text != "" {
			out = append(out, quote)
		}
	}
	return out, total
}

type lastWordRow struct {
	MapName                                                        string
	X, Y, Z                                                        int
	TimeOfDeath                                                    string
	ID                                                             int32
	RoundID                                                        int32
	Date, Author, AssignedRole, LastPhrase, Attacker, AttackerRole string
	TotalPhrases                                                   int
	DamageBreakdown                                                `gorm:"embedded"`
}

func (row lastWordRow) quote() QuoteItem {
	q := QuoteItem{
		SourceID: row.ID, RoundID: row.RoundID, Date: trimDate(row.Date),
		Author: CleanText(row.Author), Role: CleanText(row.AssignedRole), Text: CleanText(row.LastPhrase),
	}
	if q.Role == "MODE" || CanonicalKey(q.Role) == "unknown" {
		q.Role = ""
	}
	if key := CanonicalKey(row.Attacker); key != "" && key != "unknown" && key != "none" && key != "null" {
		q.Attacker = CleanText(row.Attacker)
		q.AttackerRole = CleanText(row.AttackerRole)
	}
	d := row.DamageBreakdown
	q.DamageValue = max(0, d.Brute, d.Fire, d.Toxin, d.Oxy, d.Clone, d.Brain)
	if q.DamageValue > 0 {
		q.DamageType, _, _ = strings.Cut(dominantDamageLabel(d), " (")
	}
	return q
}

func fillPlayerTargeted(db *gorm.DB, resp *PlayerWrappedResponse, variants []string, dateFrom, dateTo string, bounds roundBounds) {
	var objRows []struct {
		Type      string
		Completed string
	}
	db.Raw(`
		SELECT ro.type, ro.completed
		FROM role_objectives ro
		JOIN roles rl ON rl.id = ro.owner_id
		JOIN factions f ON f.id = rl.owner_id
		JOIN roots r ON r.round_id = f.root_id
		WHERE r.date BETWEEN ? AND ?
		  AND f.root_id BETWEEN ? AND ?
		  AND lower(ro.target_name) IN ?
		  AND ro.type NOT ILIKE '%protect%';
	`, dateFrom, dateTo, bounds.MinID, bounds.MaxID, variants).Scan(&objRows)

	resp.Targeted.TimesTargeted = len(objRows)
	typeCounts := make(map[string]int)
	for _, row := range objRows {
		if !isObjectiveSuccess(row.Completed) {
			resp.Targeted.SurvivedTarget++
		}
		typeCounts[TranslateObjectiveType(row.Type)]++
	}
	resp.Targeted.SurvivalPct = roundPct(resp.Targeted.SurvivedTarget, resp.Targeted.TimesTargeted)

	typesSlice := make([]NameCount, 0, len(typeCounts))
	for k, v := range typeCounts {
		typesSlice = append(typesSlice, NameCount{Name: k, Count: v})
	}
	resp.Targeted.ObjectiveTypes = sortNameCountsDesc(typesSlice, 5)
}

func fillPlayerAwards(db *gorm.DB, resp *PlayerWrappedResponse, variants []string, dateFrom, dateTo string, bounds roundBounds) {
	// Medals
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
	if resp.Ckey != "" && len(variants) > 0 {
		db.Raw(`
			SELECT m.id, m.root_id AS round_id, r.date::text AS date, m.medal_name AS title,
			       m.key AS recipient, m.target_name, m.parent_name, m.reason
			FROM medals m
			JOIN roots r ON r.round_id = m.root_id
			WHERE r.date BETWEEN ? AND ?
			  AND m.root_id BETWEEN ? AND ?
			  AND (regexp_replace(lower(m.key), '[^a-z0-9]', '', 'g') = ? OR (regexp_replace(lower(m.key), '[^a-z0-9]', '', 'g') = '' AND lower(m.target_name) IN ?))
			ORDER BY m.root_id DESC;
		`, dateFrom, dateTo, bounds.MinID, bounds.MaxID, resp.Ckey, variants).Scan(&medalRows)
	} else if resp.Ckey != "" {
		db.Raw(`
			SELECT m.id, m.root_id AS round_id, r.date::text AS date, m.medal_name AS title,
			       m.key AS recipient, m.target_name, m.parent_name, m.reason
			FROM medals m
			JOIN roots r ON r.round_id = m.root_id
			WHERE r.date BETWEEN ? AND ?
			  AND m.root_id BETWEEN ? AND ?
			  AND regexp_replace(lower(m.key), '[^a-z0-9]', '', 'g') = ?
			ORDER BY m.root_id DESC;
		`, dateFrom, dateTo, bounds.MinID, bounds.MaxID, resp.Ckey).Scan(&medalRows)
	} else if len(variants) > 0 {
		db.Raw(`
			SELECT m.id, m.root_id AS round_id, r.date::text AS date, m.medal_name AS title,
			       m.key AS recipient, m.target_name, m.parent_name, m.reason
			FROM medals m
			JOIN roots r ON r.round_id = m.root_id
			WHERE r.date BETWEEN ? AND ?
			  AND m.root_id BETWEEN ? AND ?
			  AND lower(m.target_name) IN ?
			ORDER BY m.root_id DESC;
		`, dateFrom, dateTo, bounds.MinID, bounds.MaxID, variants).Scan(&medalRows)
	}
	for _, md := range medalRows {
		resp.Targeted.Medals = append(resp.Targeted.Medals, MedalShowcaseItem{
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

	// Achievements
	var achRows []struct {
		ID        int32
		RoundID   int32
		Date      string
		Title     string
		Recipient string
		Name      string
		Desc      string
	}
	if resp.Ckey != "" && len(variants) > 0 {
		db.Raw(`
			SELECT a.id, a.root_id AS round_id, r.date::text AS date, a.title, a.key AS recipient, a.name, a.desc
			FROM achievements a
			JOIN roots r ON r.round_id = a.root_id
			WHERE r.date BETWEEN ? AND ?
			  AND a.root_id BETWEEN ? AND ?
			  AND (regexp_replace(lower(a.key), '[^a-z0-9]', '', 'g') = ? OR (regexp_replace(lower(a.key), '[^a-z0-9]', '', 'g') = '' AND lower(a.name) IN ?))
			ORDER BY a.root_id DESC;
		`, dateFrom, dateTo, bounds.MinID, bounds.MaxID, resp.Ckey, variants).Scan(&achRows)
	} else if resp.Ckey != "" {
		db.Raw(`
			SELECT a.id, a.root_id AS round_id, r.date::text AS date, a.title, a.key AS recipient, a.name, a.desc
			FROM achievements a
			JOIN roots r ON r.round_id = a.root_id
			WHERE r.date BETWEEN ? AND ?
			  AND a.root_id BETWEEN ? AND ?
			  AND regexp_replace(lower(a.key), '[^a-z0-9]', '', 'g') = ?
			ORDER BY a.root_id DESC;
		`, dateFrom, dateTo, bounds.MinID, bounds.MaxID, resp.Ckey).Scan(&achRows)
	} else if len(variants) > 0 {
		db.Raw(`
			SELECT a.id, a.root_id AS round_id, r.date::text AS date, a.title, a.key AS recipient, a.name, a.desc
			FROM achievements a
			JOIN roots r ON r.round_id = a.root_id
			WHERE r.date BETWEEN ? AND ?
			  AND a.root_id BETWEEN ? AND ?
			  AND lower(a.name) IN ?
			ORDER BY a.root_id DESC;
		`, dateFrom, dateTo, bounds.MinID, bounds.MaxID, variants).Scan(&achRows)
	}
	for _, ac := range achRows {
		resp.Targeted.Achievements = append(resp.Targeted.Achievements, MedalShowcaseItem{
			SourceID:   ac.ID,
			RoundID:    ac.RoundID,
			Date:       trimDate(ac.Date),
			Title:      CleanText(ac.Title),
			Recipient:  NormalizeCkey(ac.Recipient),
			TargetName: CleanText(ac.Name),
			Reason:     CleanText(ac.Desc),
		})
	}
}

// Only a single name is a character identity. Never infer the entire account from it.
func antagIdentity(resp *PlayerWrappedResponse) (string, any) {
	if resp.DisputedName {
		return "", nil
	}
	if resp.Ckey != "" {
		return "rl.mind_ckey = ?", resp.Ckey
	}
	if len(resp.Characters) == 1 {
		if variants := BuildNameVariants(resp.Characters); len(variants) > 0 {
			return "lower(rl.mind_name) IN ?", variants
		}
	}
	return "", nil
}

type antagRound struct {
	RoleID, RoundID, FactionID int32
	Month                      int
	FactionName, RoleName      string
	Win, IsScored              int
	MMRWin, IsMMRScored        int
}

func applyAntagRounds(resp *PlayerWrappedResponse, roundRoles []antagRound, monthlyAntag map[int]int) {
	if len(roundRoles) == 0 {
		return
	}
	resp.HasAntagData = true

	sorted := append([]antagRound(nil), roundRoles...)
	sort.SliceStable(sorted, func(i, j int) bool {
		return sorted[i].RoleID < sorted[j].RoleID
	})

	uniqueRounds := make(map[int32]struct{})
	roleStats := make(map[string]*AntagStat)
	scoredRounds := make(map[int32]int) // round_id -> win (1 or 0)
	type rfKey struct{ roundID, factionID int32 }
	mmrFactions := make(map[rfKey]int)

	for _, rr := range sorted {
		if _, seen := uniqueRounds[rr.RoundID]; !seen {
			uniqueRounds[rr.RoundID] = struct{}{}
			monthlyAntag[rr.Month]++
		}
		st, ok := roleStats[rr.RoleName]
		if !ok {
			st = &AntagStat{Name: rr.RoleName}
			roleStats[rr.RoleName] = st
		}
		st.Count++
		st.Wins += rr.Win

		if rr.IsScored == 1 {
			prev, exists := scoredRounds[rr.RoundID]
			if !exists || rr.Win > prev {
				scoredRounds[rr.RoundID] = rr.Win
			}
		}
		if rr.IsMMRScored == 1 {
			fk := rfKey{rr.RoundID, rr.FactionID}
			if _, ok := mmrFactions[fk]; !ok {
				mmrFactions[fk] = rr.MMRWin
			}
		}
	}

	resp.Antag.AntagRounds = len(uniqueRounds)
	resp.Antag.ScoredRounds = len(scoredRounds)
	for _, w := range scoredRounds {
		if w == 1 {
			resp.Antag.Wins++
		}
	}
	for _, w := range mmrFactions {
		if w == 1 {
			resp.Antag.YearMMRDelta += 25
		} else if w == 0 {
			resp.Antag.YearMMRDelta -= 30
		}
	}
	if len(scoredRounds) > 0 {
		resp.Antag.Winrate = roundPct(resp.Antag.Wins, len(scoredRounds))
	} else {
		// Fallback if only special non-scored roles
		wins := 0
		for _, st := range roleStats {
			wins += st.Wins
		}
		resp.Antag.Wins = wins
		resp.Antag.Winrate = roundPct(wins, len(roundRoles))
	}

	rolesSlice := make([]AntagStat, 0, len(roleStats))
	for _, st := range roleStats {
		st.Winrate = roundPct(st.Wins, st.Count)
		rolesSlice = append(rolesSlice, *st)
	}
	sort.Slice(rolesSlice, func(i, j int) bool {
		if rolesSlice[i].Count == rolesSlice[j].Count {
			return rolesSlice[i].Wins > rolesSlice[j].Wins
		}
		return rolesSlice[i].Count > rolesSlice[j].Count
	})
	resp.Antag.TopRoles = rolesSlice

}

func fillPlayerAntag(db *gorm.DB, resp *PlayerWrappedResponse, dateFrom, dateTo string, bounds roundBounds, monthlyAntag map[int]int) {
	predicate, identity := antagIdentity(resp)
	if predicate == "" {
		return
	}
	soloRoles := ScoredSoloRoles()
	teamFactions := TeamAntagFactions()
	mmrTeam := mmrTeamFactions()
	mmrSolo := mmrSoloRoles()
	nonAntag := NonAntagFactions()
	var roundRoles []antagRound

	db.Raw(`
		SELECT DISTINCT ON (f.root_id, f.id, rl.role_name)
			rl.id AS role_id,
			f.root_id AS round_id,
			f.id AS faction_id,
			EXTRACT(MONTH FROM r.date)::int AS month,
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
		FROM roles rl
		JOIN factions f ON f.id = rl.owner_id
		JOIN roots r ON r.round_id = f.root_id
		WHERE r.date BETWEEN ? AND ?
		  AND f.root_id BETWEEN ? AND ?
		  AND `+predicate+`
		  AND f.faction_name NOT IN ?
		ORDER BY f.root_id, f.id, rl.role_name, rl.id;
	`, teamFactions, teamFactions, soloRoles, mmrTeam, mmrSolo, mmrTeam, mmrSolo, dateFrom, dateTo, bounds.MinID, bounds.MaxID, identity, nonAntag).Scan(&roundRoles)

	applyAntagRounds(resp, roundRoles, monthlyAntag)
	if len(roundRoles) == 0 {
		return
	}

	// Objectives completed
	var objCounts struct {
		Total     int
		Completed int
	}
	db.Raw(`
		SELECT COUNT(*)::int AS total,
		       COUNT(*) FILTER (WHERE ro.completed IN ?)::int AS completed
		FROM role_objectives ro
		JOIN roles rl ON rl.id = ro.owner_id
		JOIN factions f ON f.id = rl.owner_id
		JOIN roots r ON r.round_id = f.root_id
		WHERE r.date BETWEEN ? AND ?
		  AND f.root_id BETWEEN ? AND ?
		  AND `+predicate+`
		  AND f.faction_name NOT IN ?;
	`, stats.ObjectiveWIN, dateFrom, dateTo, bounds.MinID, bounds.MaxID, identity, nonAntag).Scan(&objCounts)
	resp.Antag.TotalObjectives = objCounts.Total
	resp.Antag.CompletedObjs = objCounts.Completed
	resp.Antag.ObjectiveRate = roundPct(objCounts.Completed, objCounts.Total)

	// Total TC spent & Ling victims
	db.Raw(`
		SELECT COALESCE(SUM(ui.spent_tc), 0)::int
		FROM uplink_infos ui
		JOIN roles rl ON rl.id = ui.role_id
		JOIN factions f ON f.id = rl.owner_id
		JOIN roots r ON r.round_id = f.root_id
		WHERE r.date BETWEEN ? AND ? AND f.root_id BETWEEN ? AND ? AND `+predicate+` AND f.faction_name NOT IN ?;
	`, dateFrom, dateTo, bounds.MinID, bounds.MaxID, identity, nonAntag).Scan(&resp.Antag.TotalTCSpent)

	db.Raw(`
		SELECT COALESCE(SUM(ci.victims_number), 0)::int
		FROM changeling_infos ci
		JOIN roles rl ON rl.id = ci.role_id
		JOIN factions f ON f.id = rl.owner_id
		JOIN roots r ON r.round_id = f.root_id
		WHERE r.date BETWEEN ? AND ? AND f.root_id BETWEEN ? AND ? AND `+predicate+` AND f.faction_name NOT IN ?;
	`, dateFrom, dateTo, bounds.MinID, bounds.MaxID, identity, nonAntag).Scan(&resp.Antag.LingVictims)

	// Top Uplink items
	var uplinkRows []struct {
		Name      string
		Count     int
		Wins      int
		TotalCost int
	}
	db.Raw(`
		SELECT bundlename AS name,
		       COUNT(*)::int AS count,
		       COALESCE(SUM(win), 0)::int AS wins,
		       COALESCE(SUM(cost_sum), 0)::int AS total_cost
		FROM (
			SELECT DISTINCT ON (f.root_id, rl.id, up.bundlename)
				up.bundlename,
				(CASE WHEN f.faction_name = 'Shadowlings' THEN (CASE WHEN f.victory = 1 THEN 1 ELSE 0 END)
				      WHEN f.faction_name IN ? THEN (CASE WHEN f.victory = 1 THEN 1 ELSE 0 END)
				      ELSE (CASE WHEN rl.victory = 1 THEN 1 ELSE 0 END) END) AS win,
				SUM(up.cost) OVER (PARTITION BY f.root_id, rl.id, up.bundlename) AS cost_sum
			FROM uplink_purchases up
			JOIN uplink_infos ui ON ui.id = up.uplink_info_id
			JOIN roles rl ON rl.id = ui.role_id
			JOIN factions f ON f.id = rl.owner_id
			JOIN roots r ON r.round_id = f.root_id
			WHERE r.date BETWEEN ? AND ?
			  AND f.root_id BETWEEN ? AND ?
			  AND `+predicate+`
			  AND f.faction_name NOT IN ?
			  AND up.bundlename <> ''
			ORDER BY f.root_id, rl.id, up.bundlename, up.id
		) t
		GROUP BY bundlename
		ORDER BY count DESC
		LIMIT 6;
	`, teamFactions, dateFrom, dateTo, bounds.MinID, bounds.MaxID, identity, nonAntag).Scan(&uplinkRows)
	for _, u := range uplinkRows {
		resp.Antag.TopUplinkItems = append(resp.Antag.TopUplinkItems, PurchaseStat{
			Name:      CleanText(u.Name),
			Count:     u.Count,
			Wins:      u.Wins,
			Winrate:   roundPct(u.Wins, u.Count),
			TotalCost: u.TotalCost,
		})
	}

	// Top Changeling powers (deduplicated per role-round)
	var lingRows []struct {
		Name      string
		Count     int
		Wins      int
		TotalCost int
	}
	db.Raw(`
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
			WHERE r.date BETWEEN ? AND ? AND f.root_id BETWEEN ? AND ? AND `+predicate+` AND f.faction_name NOT IN ? AND cp.power_name <> ''
			ORDER BY f.root_id, rl.id, cp.power_name, cp.id
		) t
		GROUP BY power_name
		ORDER BY count DESC
		LIMIT 5;
	`, dateFrom, dateTo, bounds.MinID, bounds.MaxID, identity, nonAntag).Scan(&lingRows)
	for _, l := range lingRows {
		resp.Antag.TopLingPowers = append(resp.Antag.TopLingPowers, PurchaseStat{
			Name:      CleanText(l.Name),
			Count:     l.Count,
			Wins:      l.Wins,
			Winrate:   roundPct(l.Wins, l.Count),
			TotalCost: l.TotalCost,
		})
	}

	// Top Wizard spells (deduplicated per role-round)
	var wizRows []struct {
		Name      string
		Count     int
		Wins      int
		TotalCost int
	}
	db.Raw(`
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
			WHERE r.date BETWEEN ? AND ? AND f.root_id BETWEEN ? AND ? AND `+predicate+` AND f.faction_name NOT IN ? AND wp.power_name <> ''
			ORDER BY f.root_id, rl.id, wp.power_name, wp.id
		) t
		GROUP BY power_name
		ORDER BY count DESC
		LIMIT 5;
	`, dateFrom, dateTo, bounds.MinID, bounds.MaxID, identity, nonAntag).Scan(&wizRows)
	for _, w := range wizRows {
		resp.Antag.TopWizardSpells = append(resp.Antag.TopWizardSpells, PurchaseStat{
			Name:      CleanText(w.Name),
			Count:     w.Count,
			Wins:      w.Wins,
			Winrate:   roundPct(w.Wins, w.Count),
			TotalCost: w.TotalCost,
		})
	}
}

func dominantDamageLabel(d DamageBreakdown) string {
	type dmgPair struct {
		label string
		val   float64
	}
	pairs := []dmgPair{
		{"Травмы (Brute)", d.Brute},
		{"Ожоги (Fire)", d.Fire},
		{"Токсины (Toxin)", d.Toxin},
		{"Удушье (Oxy)", d.Oxy},
		{"Повреждение мозга (Brain)", d.Brain},
		{"Клон-урон (Clone)", d.Clone},
	}
	best := dmgPair{label: "Без данных", val: 0}
	for _, p := range pairs {
		if p.val > best.val {
			best = p
		}
	}
	return best.label
}

func prestigeScore(rank, total, topPct int) float64 {
	score := float64(101-topPct) + math.Log1p(float64(total))*3.5
	if rank == 1 && total >= 5 {
		score += 120
	} else if rank <= 3 && total >= 6 {
		score += 75
	} else if rank <= 10 && total >= 12 {
		score += 40
	}
	return score
}

func qualifiesForRoleRank(d *RankedDist) bool {
	return d != nil && len(d.ValuesDesc) > 1 && d.ValuesDesc[0] >= 4
}

func leaderLabel(mean, value, leader string, shared int) string {
	if shared > 0 {
		return fmt.Sprintf("Среднее: %s · Рекорд: %s (на первом месте %d)", mean, value, shared+1)
	}
	leader = strings.TrimSpace(leader)
	if leader == "" {
		return fmt.Sprintf("Среднее: %s · Рекорд: %s", mean, value)
	}
	return fmt.Sprintf("Среднее: %s · Лидер: %s (%s)", mean, value, TruncateRunes(leader, 18))
}

func fillPlayerRankingsAndBenchmarks(year int, resp *PlayerWrappedResponse, isCustomCharSelection bool, dists *YearDistributions) {
	fillPlayerRankingsAndBenchmarksScoped(year, resp, isCustomCharSelection, dists, true)
}

func fillPlayerRankingsAndBenchmarksScoped(year int, resp *PlayerWrappedResponse, isCustomCharSelection bool, dists *YearDistributions, useStandardCrew bool) {
	if dists == nil {
		return
	}

	isSingleCharMode := resp.Ckey == "" && len(resp.Characters) == 1
	antagDists := dists
	crewDists := dists.PlayerCrew
	if isSingleCharMode {
		crewDists = dists.CharCrew
		antagDists = dists.CharAntag
		if antagDists == nil {
			antagDists = &YearDistributions{}
		}
	}
	allowCrewCrown := !isCustomCharSelection
	minWrGames := antagDists.AntagWinrateMinGames
	if minWrGames <= 0 {
		minWrGames = 5
	}

	// Suppress rankings for roles barely played even by the leader.
	if crewDists != nil && useStandardCrew {
		for _, group := range []struct {
			rows  []NameCount
			dists map[string]*RankedDist
		}{{resp.Crew.TopJobs, crewDists.JobShifts}, {resp.Crew.Departments, crewDists.DeptShifts}} {
			for i := range group.rows {
				row := &group.rows[i]
				if d := group.dists[row.Name]; qualifiesForRoleRank(d) {
					pos := d.standing(row.Count)
					row.Rank, row.TopPct, row.Peers, row.SharedWith = pos.rank, pos.topPct, pos.total, pos.sharedWith
				}
			}
		}
	}
	for i := range resp.Antag.TopRoles {
		row := &resp.Antag.TopRoles[i]
		if d := antagDists.AntagRoleCounts[row.Name]; qualifiesForRoleRank(d) {
			pos := d.standing(row.Count)
			row.Rank, row.TopPct, row.Peers, row.SharedWith = pos.rank, pos.topPct, pos.total, pos.sharedWith
		}
	}

	// 2. Build comparative ranking items across jobs, departments, crew, combat, social, and antag
	items := make([]PlayerRankingItem, 0, 20)
	addIntRank := func(cat, title, shortTitle, icon, theme, valLabel string, val, minVal int, d *RankedDist, subKey string, allowCrown bool) *PlayerRankingItem {
		if d == nil || val < minVal {
			return nil
		}
		pos := d.standing(val)
		rank, total, topPct, beatPct := pos.rank, pos.total, pos.topPct, pos.beatPct
		if rank == 0 || total < 2 {
			return nil
		}
		if rank > 10 && topPct > 50 {
			return nil
		}
		return &PlayerRankingItem{
			Category:     cat,
			Title:        title,
			ShortTitle:   shortTitle,
			Icon:         icon,
			Theme:        theme,
			ValueLabel:   valLabel,
			Rank:         rank,
			TotalPeers:   total,
			TopPct:       topPct,
			BeatPct:      beatPct,
			SharedWith:   pos.sharedWith,
			LeaderLabel:  leaderLabel(fmt.Sprintf("%.1f", d.Mean), fmt.Sprint(d.LeaderVal), d.LeaderName, d.standing(d.LeaderVal).sharedWith),
			Score:        prestigeScore(rank, total, topPct),
			RawValue:     val,
			SubKey:       subKey,
			IsSoleLeader: allowCrown && d.IsSoleLeaderInt(val),
		}
	}
	addFloatRank := func(cat, title, shortTitle, icon, theme, valLabel string, val float64, tieVal int, d *RankedFloatDist, allowCrown bool, fmtLeader func(float64) string) *PlayerRankingItem {
		if d == nil || val <= 0 {
			return nil
		}
		pos := d.standing(val, tieVal, true)
		rank, total, topPct, beatPct := pos.rank, pos.total, pos.topPct, pos.beatPct
		if rank == 0 || total < 2 {
			return nil
		}
		if rank > 10 && topPct > 50 {
			return nil
		}
		return &PlayerRankingItem{
			Category:     cat,
			Title:        title,
			ShortTitle:   shortTitle,
			Icon:         icon,
			Theme:        theme,
			ValueLabel:   valLabel,
			Rank:         rank,
			TotalPeers:   total,
			TopPct:       topPct,
			BeatPct:      beatPct,
			SharedWith:   pos.sharedWith,
			LeaderLabel:  leaderLabel(fmtLeader(d.Mean), fmtLeader(d.LeaderVal), d.LeaderName, d.standing(d.LeaderVal, d.leaderTie(), true).sharedWith),
			Score:        prestigeScore(rank, total, topPct),
			RawValue:     int(math.Round(val)),
			IsSoleLeader: allowCrown && d.IsSoleLeaderFloat(val, tieVal),
		}
	}

	if crewDists != nil && useStandardCrew {
		// Top 3 Job Mastery cards (evaluated across all jobs played by this player)
		jobCards := make([]PlayerRankingItem, 0)
		for _, jr := range resp.Crew.AllJobs {
			d := crewDists.JobShifts[jr.Name]
			if !qualifiesForRoleRank(d) {
				continue
			}
			minReq := 3
			if len(d.ValuesDesc) < 25 {
				minReq = 2
			}
			ruTitle, icon, theme := TranslateJobMeta(jr.Name)
			valLbl := PluralRu(jr.Count, "смена", "смены", "смен")
			if item := addIntRank("job", fmt.Sprintf("Должность: %s", ruTitle), ruTitle, icon, theme, valLbl, jr.Count, minReq, d, jr.Name, allowCrewCrown); item != nil {
				if item.Rank == 1 && allowCrewCrown {
					item.Citation = jobCitation(jr.Name)
				}
				jobCards = append(jobCards, *item)
			}
		}
		sort.Slice(jobCards, func(i, j int) bool { return jobCards[i].Score > jobCards[j].Score })
		if len(jobCards) > 3 {
			jobCards = jobCards[:3]
		}
		items = append(items, jobCards...)

		// Best 1 Department card
		var bestDept *PlayerRankingItem
		for _, dp := range resp.Crew.Departments {
			if dp.Count < 4 || dp.Name == "Прочее" {
				continue
			}
			icon, theme := TranslateDepartmentMeta(dp.Name)
			valLbl := PluralRu(dp.Count, "смена", "смены", "смен")
			if item := addIntRank("dept", fmt.Sprintf("Отдел: %s", dp.Name), dp.Name, icon, theme, valLbl, dp.Count, 4, crewDists.DeptShifts[dp.Name], dp.Name, allowCrewCrown); item != nil {
				if bestDept == nil || item.Score > bestDept.Score {
					bestDept = item
				}
			}
		}
		if bestDept != nil {
			items = append(items, *bestDept)
		}

		// Crew Activity & Stamina
		if item := addIntRank("crew", "Работяга года (смены)", "по сменам", "fa-clock-rotate-left", "nt", PluralRu(resp.Crew.TotalShifts, "смена", "смены", "смен"), resp.Crew.TotalShifts, 3, crewDists.CrewShifts, "", allowCrewCrown); item != nil {
			items = append(items, *item)
		}
		if item := addIntRank("crew", "Посещаемость (дни)", "по дням", "fa-calendar-check", "nt", PluralRu(resp.Crew.ActiveDays, "день", "дня", "дней"), resp.Crew.ActiveDays, 3, crewDists.ActiveDays, "", allowCrewCrown); item != nil {
			items = append(items, *item)
		}
		if item := addIntRank("crew", "Универсал профессий", "по профессиям", "fa-compass", "gold", PluralRu(resp.Crew.UniqueJobsCount, "профа", "профы", "проф"), resp.Crew.UniqueJobsCount, 5, crewDists.UniqueJobs, "", allowCrewCrown); item != nil {
			items = append(items, *item)
		}
		if resp.Crew.TotalShifts >= 10 {
			stayedPct := roundPct(resp.Crew.LeaveProfile.StayedUntilEnd, resp.Crew.TotalShifts)
			if item := addFloatRank("crew", "До конца смены (без ливов)", "без ливов", "fa-door-open", "nt", fmt.Sprintf("%.1f%%", stayedPct), stayedPct, resp.Crew.TotalShifts, crewDists.StayedUntilEndRate, allowCrewCrown, func(v float64) string { return fmt.Sprintf("%.1f%%", v) }); item != nil {
				items = append(items, *item)
			}
		}
		cryoTotal := resp.Crew.LeaveProfile.Cryopod + resp.Crew.LeaveProfile.GhostedInCryo
		if item := addIntRank("crew", "Мастер криосна", "в криоподе", "fa-snowflake", "nt", fmt.Sprintf("%d раз", cryoTotal), cryoTotal, 5, crewDists.CryoCount, "", allowCrewCrown); item != nil {
			items = append(items, *item)
		}
		if resp.Crew.TotalShifts > 10 {
			if item := addFloatRank("combat", "Индекс выживаемости", "живучесть", "fa-heart-pulse", "medbay", fmt.Sprintf("%.1f%%", resp.Crew.SurvivalRate), resp.Crew.SurvivalRate, resp.Crew.TotalShifts, crewDists.SurvivalRate, allowCrewCrown, func(v float64) string { return fmt.Sprintf("%.1f%%", v) }); item != nil {
				items = append(items, *item)
			}
		}
	}

	// Non-shift combat & targeting rankings (valid for both standard and non-standard manifest scopes)
	if crewDists != nil {
		if item := addIntRank("combat", "Боевой счёт (фраги)", "по фрагам", "fa-crosshairs", "syndicate", PluralRu(resp.Deaths.KillsTotal, "фраг", "фрага", "фрагов"), resp.Deaths.KillsTotal, 3, crewDists.Kills, "", allowCrewCrown); item != nil {
			items = append(items, *item)
		}
		if resp.Deaths.TotalDeaths >= 8 {
			if item := addIntRank("combat", "Постоянный клиент Морга", "по смертям", "fa-skull", "medbay", PluralRu(resp.Deaths.TotalDeaths, "смерть", "смерти", "смертей"), resp.Deaths.TotalDeaths, 8, crewDists.Deaths, "", allowCrewCrown); item != nil && item.TopPct <= 25 {
				items = append(items, *item)
			}
		}
		if item := addIntRank("combat", "Контракты на твою голову", "цель Синдиката", "fa-bullseye", "gold", fmt.Sprintf("%d раз", resp.Targeted.TimesTargeted), resp.Targeted.TimesTargeted, 3, crewDists.TargetedCount, "", allowCrewCrown); item != nil {
			items = append(items, *item)
		}
	}
	if resp.HasArenaData && resp.Arena.Kills > 0 && dists.ArenaKills != nil {
		pos := dists.ArenaKills.standing(resp.Arena.Kills)
		rank, total, topPct := pos.rank, pos.total, pos.topPct
		resp.Arena.KillsSharedWith = pos.sharedWith
		if rank > 0 {
			resp.Arena.KillsRank = rank
			resp.Arena.KillsTopPct = topPct
			resp.Arena.KillsPeers = total
		}
		if item := addIntRank("combat", "Гладиатор Арены (EORG)", "Арена EORG", "fa-burst", "syndicate", PluralRu(resp.Arena.Kills, "фраг", "фрага", "фрагов"), resp.Arena.Kills, 3, dists.ArenaKills, "ArenaKills", true); item != nil {
			items = append(items, *item)
		}
	}

	// Social, Wealth & Awards
	if crewDists != nil {
		commsTotal := resp.Crew.AnnouncesCount + resp.Crew.FaxesCount
		if item := addIntRank("social", "Голос интеркома и факсов", "по анонсам", "fa-bullhorn", "gold", fmt.Sprintf("%d сообщ.", commsTotal), commsTotal, 3, crewDists.CommsTotal, "", allowCrewCrown); item != nil {
			items = append(items, *item)
		}
		if item := addIntRank("social", "Корреспондент Центкома", "по факсам", "fa-fax", "nt", PluralRu(resp.Crew.FaxesCount, "факс", "факса", "факсов"), resp.Crew.FaxesCount, 2, crewDists.FaxesSent, "", allowCrewCrown); item != nil {
			items = append(items, *item)
		}
	}
	bestCashDist := dists.BestCash
	damageCountDist := dists.MostDamagedCount
	awardsTotalDist := dists.AwardsTotal
	if isSingleCharMode {
		bestCashDist = dists.CharBestCash
		damageCountDist = dists.CharMostDamagedCount
		awardsTotalDist = dists.CharAwardsTotal
	}
	if resp.Crew.BestCash > 0 {
		if item := addFloatRank("social", "Богатейший чек смены", "богатство", "fa-sack-dollar", "gold", fmt.Sprintf("%.0f$", resp.Crew.BestCash), resp.Crew.BestCash, 0, bestCashDist, true, func(v float64) string { return fmt.Sprintf("%.0f$", v) }); item != nil {
			items = append(items, *item)
		}
	}
	if item := addIntRank("social", "Губка для урона", "в титрах за урон", "fa-burst", "medbay", PluralRu(resp.Crew.MostDamagedCount, "раз", "раза", "раз"), resp.Crew.MostDamagedCount, 1, damageCountDist, "", true); item != nil {
		items = append(items, *item)
	}
	awardsTotal := len(resp.Targeted.Medals) + len(resp.Targeted.Achievements)
	if item := addIntRank("social", "Медали и ачивки года", "по наградам", "fa-medal", "gold", PluralRu(awardsTotal, "награда", "награды", "наград"), awardsTotal, 1, awardsTotalDist, "", true); item != nil {
		items = append(items, *item)
	}

	// Antagonist Mastery
	if resp.HasAntagData {
		if item := addIntRank("antag", "Активность на рольках", "на рольках", "fa-user-secret", "syndicate", PluralRu(resp.Antag.AntagRounds, "раунд", "раунда", "раундов"), resp.Antag.AntagRounds, 3, antagDists.AntagRounds, "", true); item != nil {
			items = append(items, *item)
		}
		if resp.Antag.ScoredRounds >= minWrGames {
			if item := addFloatRank("antag", "Винрейт антагониста", "WR антага", "fa-trophy", "syndicate", fmt.Sprintf("%.1f%%", resp.Antag.Winrate), resp.Antag.Winrate, resp.Antag.ScoredRounds, antagDists.AntagWinrate, true, func(v float64) string { return fmt.Sprintf("%.1f%%", v) }); item != nil {
				items = append(items, *item)
			}
		}
		antagRoleCards := make([]PlayerRankingItem, 0)
		for _, ar := range resp.Antag.TopRoles {
			if ar.Count < 2 || !qualifiesForRoleRank(antagDists.AntagRoleCounts[ar.Name]) {
				continue
			}
			ruRole, icon := TranslateAntagRoleMeta(ar.Name)
			valLbl := PluralRu(ar.Count, "игра", "игры", "игр")
			if item := addIntRank("antag", fmt.Sprintf("Роль: %s", ruRole), ruRole, icon, "syndicate", valLbl, ar.Count, 2, antagDists.AntagRoleCounts[ar.Name], ar.Name, true); item != nil {
				antagRoleCards = append(antagRoleCards, *item)
			}
		}
		sort.Slice(antagRoleCards, func(i, j int) bool { return antagRoleCards[i].Score > antagRoleCards[j].Score })
		if len(antagRoleCards) > 2 {
			antagRoleCards = antagRoleCards[:2]
		}
		items = append(items, antagRoleCards...)

		if item := addIntRank("antag", "Закупы в Аплинке (TC)", "потрачено TC", "fa-gem", "syndicate", fmt.Sprintf("%d TC", resp.Antag.TotalTCSpent), resp.Antag.TotalTCSpent, 20, antagDists.TCSpent, "", true); item != nil {
			items = append(items, *item)
		}
		if item := addIntRank("antag", "Выполнено целей Синдиката", "целей выполнено", "fa-check-double", "syndicate", PluralRu(resp.Antag.CompletedObjs, "цель", "цели", "целей"), resp.Antag.CompletedObjs, 3, antagDists.ObjectivesDone, "", true); item != nil {
			items = append(items, *item)
		}
		if item := addIntRank("antag", "Жертв за Генокрада", "поглощений", "fa-dna", "syndicate", PluralRu(resp.Antag.LingVictims, "жертва", "жертвы", "жертв"), resp.Antag.LingVictims, 3, antagDists.LingVictims, "", true); item != nil {
			items = append(items, *item)
		}
		if year == DefaultYear() && resp.MMR > 1000 {
			if item := addIntRank("antag", "Глобальный рейтинг MMR", "рейтинг MMR", "fa-ranking-star", "syndicate", fmt.Sprintf("%d MMR", resp.MMR), int(resp.MMR), 1001, dists.MMRGlobal, "", true); item != nil {
				items = append(items, *item)
			}
		}
		if resp.Antag.YearMMRDelta >= 50 {
			if item := addIntRank("antag", "Прирост MMR за год", "прирост MMR", "fa-arrow-trend-up", "gold", fmt.Sprintf("+%d MMR", resp.Antag.YearMMRDelta), resp.Antag.YearMMRDelta, 50, antagDists.YearMMRDelta, "", true); item != nil {
				items = append(items, *item)
			}
		}
	}

	sort.Slice(items, func(i, j int) bool {
		if items[i].Score == items[j].Score {
			if items[i].Rank == items[j].Rank {
				return items[i].TotalPeers > items[j].TotalPeers
			}
			return items[i].Rank < items[j].Rank
		}
		return items[i].Score > items[j].Score
	})
	if len(items) > 12 {
		items = items[:12]
	}
	resp.Rankings = items

	// Populate top 5 hero percentile pills directly from the strongest rankings
	for i, item := range resp.Rankings {
		if i >= 5 {
			break
		}
		var label string
		if item.Rank == 1 {
			label = fmt.Sprintf("#1 %s (%s)", item.ShortTitle, item.ValueLabel)
		} else if item.Rank <= 10 {
			label = fmt.Sprintf("#%d %s (Топ-%d%%)", item.Rank, item.ShortTitle, item.TopPct)
		} else {
			label = fmt.Sprintf("Топ-%d%% · %s", item.TopPct, item.ShortTitle)
		}
		if item.SharedWith > 0 {
			label += fmt.Sprintf(" · место делят %d", item.SharedWith+1)
		}
		resp.Percentiles = append(resp.Percentiles, PercentileBadge{
			SharedWith: item.SharedWith,
			Label:      label,
			TopPct:     item.TopPct,
			Icon:       item.Icon,
			Rank:       item.Rank,
			Peers:      item.TotalPeers,
			Theme:      item.Theme,
		})
	}

	// 3. Build "You vs Station Average & Year #1 Record" benchmarks
	addCountBenchmark := func(label string, playerVal int, d *RankedDist, unit string) {
		if d == nil {
			return
		}
		pv := float64(playerVal)
		var diff string
		if d.Mean > 0 && pv >= d.Mean*1.5 {
			diff = fmt.Sprintf("в %.1f× больше среднего", pv/d.Mean)
		} else if d.Mean > 0 && pv >= d.Mean {
			diff = fmt.Sprintf("+%.0f%% к среднему", (pv-d.Mean)*100.0/d.Mean)
		} else if d.Mean > 0 {
			diff = fmt.Sprintf("-%.0f%% от среднего", (d.Mean-pv)*100.0/d.Mean)
		}
		resp.Benchmarks = append(resp.Benchmarks, PeerBenchmark{
			Label:       label,
			PlayerVal:   pv,
			PlayerText:  fmt.Sprintf("%d %s", playerVal, unit),
			AvgVal:      d.Mean,
			AvgText:     fmt.Sprintf("%.1f %s", d.Mean, unit),
			LeaderVal:   float64(d.LeaderVal),
			LeaderText:  fmt.Sprintf("%d %s", d.LeaderVal, unit),
			DiffFromAvg: diff,
			IsAboveAvg:  pv >= d.Mean,
		})
	}
	addPctBenchmark := func(label string, playerPct float64, d *RankedFloatDist) {
		if d == nil {
			return
		}
		delta := playerPct - d.Mean
		diff := fmt.Sprintf("+%.1f%% к среднему", delta)
		if delta < 0 {
			diff = fmt.Sprintf("%.1f%% к среднему", delta)
		}
		resp.Benchmarks = append(resp.Benchmarks, PeerBenchmark{
			Label:       label,
			PlayerVal:   playerPct,
			PlayerText:  fmt.Sprintf("%.1f%%", playerPct),
			AvgVal:      d.Mean,
			AvgText:     fmt.Sprintf("%.1f%%", d.Mean),
			LeaderVal:   d.LeaderVal,
			LeaderText:  fmt.Sprintf("%.1f%%", d.LeaderVal),
			DiffFromAvg: diff,
			IsAboveAvg:  delta >= 0,
		})
	}

	if resp.HasCrewData && crewDists != nil {
		if useStandardCrew {
			addCountBenchmark("Смен за экипаж", resp.Crew.TotalShifts, crewDists.CrewShifts, "смен")
			if resp.Crew.TotalShifts >= 5 {
				addPctBenchmark("Выживаемость на сменах", resp.Crew.SurvivalRate, crewDists.SurvivalRate)
			}
			addCountBenchmark("Освоено профессий", resp.Crew.UniqueJobsCount, crewDists.UniqueJobs, "проф.")
			if resp.Crew.TotalShifts >= 5 {
				stayedPct := roundPct(resp.Crew.LeaveProfile.StayedUntilEnd, resp.Crew.TotalShifts)
				addPctBenchmark("До конца смены (без ливов)", stayedPct, crewDists.StayedUntilEndRate)
			}
		}
		if resp.Deaths.KillsTotal > 0 {
			addCountBenchmark("Повержено противников", resp.Deaths.KillsTotal, crewDists.Kills, "фрагов")
		} else if useStandardCrew {
			addCountBenchmark("Активных дней в году", resp.Crew.ActiveDays, crewDists.ActiveDays, "дней")
		}
	}
	if resp.HasAntagData {
		if resp.Antag.ScoredRounds >= minWrGames {
			addPctBenchmark("Винрейт на рольках", resp.Antag.Winrate, antagDists.AntagWinrate)
		} else {
			addCountBenchmark("Раундов антагонистом", resp.Antag.AntagRounds, antagDists.AntagRounds, "игр")
		}
	} else if resp.Targeted.TimesTargeted > 0 && crewDists != nil {
		addCountBenchmark("Контрактов Синдиката на тебя", resp.Targeted.TimesTargeted, crewDists.TargetedCount, "раз")
	}
}

func fillPlayerErroStats(eb *ErroYearBundle, resp *PlayerWrappedResponse) {
	if eb == nil {
		return
	}

	// 1. Personal favorite station death rooms (excluding Deathmatch Arena)
	if len(resp.Characters) > 0 && len(eb.CharDeathRooms) > 0 {
		roomTotals := make(map[string]int)
		seenChar := make(map[string]struct{}, len(resp.Characters))
		for _, ch := range resp.Characters {
			ck := CanonicalKey(ch)
			if ck == "" {
				continue
			}
			if _, dup := seenChar[ck]; dup {
				continue
			}
			seenChar[ck] = struct{}{}
			for pod, cnt := range eb.CharDeathRooms[ck] {
				roomTotals[TranslateAreaName(NormalizeStationRoomKey(pod))] += cnt
			}
		}
		resp.Deaths.TopDeathRooms = topMapCounts(roomTotals, 6)
	}

	// 2. Personal EORG Deathmatch Arena stats (matched by canonical ckey)
	if resp.Ckey != "" {
		ck := NormalizeCkey(resp.Ckey)
		if ap, ok := eb.ArenaPlayers[ck]; ok && (ap.Kills > 0 || ap.Deaths > 0) {
			resp.HasArenaData = true
			denom := ap.Deaths
			if denom < 1 {
				denom = 1
			}
			kd := math.Round((float64(ap.Kills)/float64(denom))*100) / 100
			resp.Arena = PlayerArenaDossier{
				Kills:      ap.Kills,
				Deaths:     ap.Deaths,
				SelfKills:  ap.SelfKills,
				KDRatio:    kd,
				TopNemesis: topMapCounts(ap.Nemesis, 5),
				TopVictims: topMapCounts(ap.Victims, 5),
			}
		}
	}
}

func computeArchetype(resp *PlayerWrappedResponse) PlayerArchetype {
	if !resp.HasCrewData && !resp.HasAntagData && !resp.HasArenaData {
		return PlayerArchetype{
			Title:       "Призрак Станции",
			Subtitle:    "Данных за этот год не обнаружено",
			Description: "За этот год вы не засветились в сводках — возможно, летали гостом, или стоит поискать досье по имени конкретного персонажа.",
			Theme:       "nt",
			Icon:        "fa-ghost",
		}
	}

	peerNoun := "игроков"
	if resp.Ckey == "" && len(resp.Characters) == 1 {
		peerNoun = "персонажей"
	}

	// Crown #1 archetypes for absolute sole server leaders
	for _, rnk := range resp.Rankings {
		if rnk.Rank != 1 || !rnk.IsSoleLeader {
			continue
		}
		if rnk.Title == "Работяга года (смены)" && rnk.TotalPeers >= 10 && rnk.RawValue >= 20 {
			return PlayerArchetype{
				Title:       "Главный Трудоголик Сектора (#1)",
				Subtitle:    fmt.Sprintf("Абсолютный лидер года: %s среди %d %s", rnk.ValueLabel, rnk.TotalPeers, peerNoun),
				Description: "Манифест «Исхода» без вашего имени уже выглядит неполным. Пока остальные уходили в крио, вы тащили смену за сменой.",
				Theme:       "gold",
				Icon:        "fa-trophy",
			}
		}
		if rnk.Title == "Активность на рольках" && rnk.TotalPeers >= 8 && resp.Antag.AntagRounds >= 10 {
			return PlayerArchetype{
				Title:       "Легенда Синдиката (#1 в году)",
				Subtitle:    fmt.Sprintf("#1 на сервере: %s (среди %d агентов)", rnk.ValueLabel, rnk.TotalPeers),
				Description: "Ваша папка на ЦК распухла от ориентировок, а СБ начинает искать вас в техах ещё на зелёном коде.",
				Theme:       "syndicate",
				Icon:        "fa-crown",
			}
		}
		if rnk.Title == "Винрейт антагониста" && rnk.TotalPeers >= 8 && resp.Antag.ScoredRounds >= 8 {
			return PlayerArchetype{
				Title:       "Непобедимый Агент Синдиката (#1 по винрейту)",
				Subtitle:    fmt.Sprintf("#1 на сервере: %s (среди %d агентов)", rnk.ValueLabel, rnk.TotalPeers),
				Description: "Сплошной гринтекст весь год: цели закрыты, улики в космосе, а на шаттле ЦК вы сидите с самым невинным видом.",
				Theme:       "syndicate",
				Icon:        "fa-trophy",
			}
		}
		if rnk.Title == "Гладиатор Арены (EORG)" && rnk.RawValue >= 15 {
			return PlayerArchetype{
				Title:       "Чемпион Арены EORG (#1)",
				Subtitle:    fmt.Sprintf("Абсолютный лидер послераундовой арены: %s среди %d бойцов", rnk.ValueLabel, rnk.TotalPeers),
				Description: "Шаттл пристыковался к ЦК, раунд окончен — и тут начинается ваша настоящая смена на послераундовой арене.",
				Theme:       "syndicate",
				Icon:        "fa-burst",
			}
		}
	}
	for _, rnk := range resp.Rankings {
		if rnk.Rank == 1 && rnk.IsSoleLeader && rnk.Category == "job" && rnk.TotalPeers >= 8 && rnk.RawValue >= 10 && rnk.SubKey != "CaptainFinish" {
			if rnk.SubKey == "Assistant" {
				return PlayerArchetype{
					Title:       "Король Грейтайда (#1 в году)",
					Subtitle:    fmt.Sprintf("Абсолютный лидер года среди %d коллег (%s)", rnk.TotalPeers, rnk.ValueLabel),
					Description: jobCitation("Assistant"),
					Theme:       "gold",
					Icon:        "fa-toolbox",
				}
			}
			ruJob, icon, theme := TranslateJobMeta(rnk.SubKey)
			return PlayerArchetype{
				Title:       fmt.Sprintf("%s года (#1)", ruJob),
				Subtitle:    fmt.Sprintf("Абсолютный лидер года среди %d коллег (%s)", rnk.TotalPeers, rnk.ValueLabel),
				Description: jobCitation(rnk.SubKey),
				Theme:       theme,
				Icon:        icon,
			}
		}
	}
	if resp.Antag.ScoredRounds >= 15 && resp.Antag.Winrate >= 55 {
		sub := fmt.Sprintf("%.1f%% винрейт за %d раундов на рольке", resp.Antag.Winrate, resp.Antag.ScoredRounds)
		if resp.Antag.ScoredRounds != resp.Antag.AntagRounds {
			sub = fmt.Sprintf("%.1f%% винрейт за %d рейтинговых раундов", resp.Antag.Winrate, resp.Antag.ScoredRounds)
		}
		return PlayerArchetype{
			Title:       "Элитный Оперативник Синдиката",
			Subtitle:    sub,
			Description: "Емаг в кармане, ТК потрачены с умом, а криминалист до сих пор гадает, чей КПК лежал в мусорке у брига.",
			Theme:       "syndicate",
			Icon:        "fa-user-secret",
		}
	}
	if resp.Targeted.TimesTargeted >= 10 && resp.Targeted.SurvivalPct >= 65 {
		return PlayerArchetype{
			Title:       "Неуязвимая Мишень",
			Subtitle:    fmt.Sprintf("Пережито %.0f%% из %d покушений", resp.Targeted.SurvivalPct, resp.Targeted.TimesTargeted),
			Description: "Агенты Синдиката раз за разом брали заказ на вашу голову — и уезжали в бриг с редтекстом, пока вы спокойно пили в баре.",
			Theme:       "gold",
			Icon:        "fa-shield-halved",
		}
	}
	if resp.Deaths.KillsTotal >= 25 && resp.Deaths.KillsTotal > resp.Deaths.TotalDeaths*2 {
		return PlayerArchetype{
			Title:       "Ангел Смерти Станции",
			Subtitle:    fmt.Sprintf("%d фрагов против %d собственных смертей", resp.Deaths.KillsTotal, resp.Deaths.TotalDeaths),
			Description: "Когда вы в раунде, парамедики не успевают складывать каталки, а свободные лотки в морге заканчиваются к середине смены.",
			Theme:       "syndicate",
			Icon:        "fa-skull",
		}
	}
	if resp.Crew.AnnouncesCount+resp.Crew.FaxesCount >= 25 {
		return PlayerArchetype{
			Title:       "Бюрократ Центкома",
			Subtitle:    fmt.Sprintf("%d анонсов и факсов за год", resp.Crew.AnnouncesCount+resp.Crew.FaxesCount),
			Description: "Звук станционного оповещения прочно ассоциируется с вами, а факс на ЦК печатает ваши докладные без перерыва на обед.",
			Theme:       "gold",
			Icon:        "fa-stamp",
		}
	}
	if resp.Crew.TotalShifts >= 5 && float64(resp.Deaths.TotalDeaths)/float64(resp.Crew.TotalShifts) >= 1.1 {
		return PlayerArchetype{
			Title:       "Постоянный Клиент Клонерки",
			Subtitle:    fmt.Sprintf("%d смертей за %d смен", resp.Deaths.TotalDeaths, resp.Crew.TotalShifts),
			Description: "В медбее ваш профиль ДНК даже не стирают из сканера, а запас биомассы в клонерке держат специально под вас.",
			Theme:       "medbay",
			Icon:        "fa-heart-pulse",
		}
	}
	if resp.Crew.TotalShifts >= 8 && float64(resp.Crew.LeaveProfile.Cryopod+resp.Crew.LeaveProfile.GhostedInCryo)/float64(resp.Crew.TotalShifts) >= 0.45 {
		return PlayerArchetype{
			Title:       "Хранитель Криопода",
			Subtitle:    fmt.Sprintf("%d смен завершено в криосне", resp.Crew.LeaveProfile.Cryopod+resp.Crew.LeaveProfile.GhostedInCryo),
			Description: "Заступили на смену, оценили обстановку в общем канале, всё поняли без слов — и спокойно легли в криопод до лучших времён.",
			Theme:       "nt",
			Icon:        "fa-snowflake",
		}
	}
	if len(resp.Crew.Departments) > 0 && resp.Crew.TotalShifts >= 5 {
		topDept := resp.Crew.Departments[0].Name
		switch topDept {
		case "СБ":
			return PlayerArchetype{
				Title:       "Щит Брига",
				Subtitle:    fmt.Sprintf("%d выходов в Службе Безопасности", resp.Crew.Departments[0].Count),
				Description: "Тазер, станбатон, стяжки на поясе и вечная охота за нарушителями по техам в красном коде.",
				Theme:       "nt",
				Icon:        "fa-handcuffs",
			}
		case "Медбей":
			return PlayerArchetype{
				Title:       "Спаситель Экипажа",
				Subtitle:    fmt.Sprintf("%d смен в Медбее", resp.Crew.Departments[0].Count),
				Description: "Пока станция горела, вы вытаскивали экипаж из крита бикаридином, дефибриллятором и криоксадоном.",
				Theme:       "medbay",
				Icon:        "fa-kit-medical",
			}
		case "Инженерия":
			return PlayerArchetype{
				Title:       "Укротитель Теслы и Разгермы",
				Subtitle:    fmt.Sprintf("%d смен в Инженерии", resp.Crew.Departments[0].Count),
				Description: "Синга не сбежала, свет есть, воздух в коридорах на месте — значит, ваша смена прошла не зря.",
				Theme:       "gold",
				Icon:        "fa-wrench",
			}
		case "Наука":
			return PlayerArchetype{
				Title:       "Архитектор Хаоса РнД",
				Subtitle:    fmt.Sprintf("%d смен в Научном отделе", resp.Crew.Departments[0].Count),
				Description: "Слаймы, артефакты, вкачанный протолат и пара канистр в токсинах «чисто для науки».",
				Theme:       "nt",
				Icon:        "fa-flask",
			}
		case "Командование":
			return PlayerArchetype{
				Title:       "Голос Капитанского Мостика",
				Subtitle:    fmt.Sprintf("%d смен в Командовании", resp.Crew.Departments[0].Count),
				Description: "Печати, директивы, красный код и ответственность за весь экипаж.",
				Theme:       "gold",
				Icon:        "fa-crown",
			}
		case "Карго":
			return PlayerArchetype{
				Title:       "Барон Каргонии",
				Subtitle:    fmt.Sprintf("%d смен в Карго и Шахтах", resp.Crew.Departments[0].Count),
				Description: "Руда течёт рекой, шаттл грузится, независимость Каргонии обеспечена.",
				Theme:       "gold",
				Icon:        "fa-boxes-stacked",
			}
		}
	}
	if resp.Antag.AntagRounds > resp.Crew.TotalShifts {
		return PlayerArchetype{
			Title:       "Агент Под Прикрытием",
			Subtitle:    fmt.Sprintf("%d раундов на рольках в этом году", resp.Antag.AntagRounds),
			Description: "Мирная форма на вас сидит хуже, чем красный скафандр.",
			Theme:       "syndicate",
			Icon:        "fa-mask",
		}
	}
	return PlayerArchetype{
		Title:       "Закалённый Космонавт Tau Ceti",
		Subtitle:    fmt.Sprintf("%d смен и %d раундов антагонистом", resp.Crew.TotalShifts, resp.Antag.AntagRounds),
		Description: "Смены на «Исходе», посиделки в баре, забеги до эвак-шаттла через разгерму — вы знаете жизнь в секторе Tau Ceti вдоль и поперёк.",
		Theme:       "nt",
		Icon:        "fa-rocket",
	}
}
