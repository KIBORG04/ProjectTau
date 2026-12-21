package wrapped

import (
	"image/png"
	"math"
	"os"
	"path/filepath"
	"runtime"
	"sort"
	"strconv"
	"strings"
	"sync"
)

// RoundTileEvent represents a single Z=2 incident tied to a specific round and tile coordinate.
type RoundTileEvent struct {
	RoundID int32
	X       int
	Y       int
	Radius  int // 0 for point deaths; capped blast/EMP radius for explosions/EMPs
}

// StationMask represents the main connected interior hull of a 255x255 station Z=2 map.
type StationMask struct {
	MainHull        [256][256]bool
	InteriorDensity [256][256]int // count of MainHull tiles in R=5 disk (max 81)
	HullCount       int
	MinX, MaxX      int
	MinY, MaxY      int
}

var (
	stationMaskMu    sync.Mutex
	stationMaskCache = make(map[string]*StationMask)
)

var mapKeyToNanomapFile = map[string]string{
	"box":        "nanomap_exodus_1.png",
	"gamma":      "nanomap_gamma_1.png",
	"falcon":     "nanomap_falcon_1.png",
	"prometheus": "nanomap_prometheus_1.png",
}

func resolveNanomapPath(filename string) string {
	candidates := []string{
		filepath.Join("web", "static", "images", filename),
	}
	if _, thisFile, _, ok := runtime.Caller(0); ok {
		repoRoot := filepath.Join(filepath.Dir(thisFile), "..", "..", "..", "..")
		candidates = append(candidates, filepath.Join(repoRoot, "web", "static", "images", filename))
	}
	for _, p := range candidates {
		if info, err := os.Stat(p); err == nil && !info.IsDir() {
			return p
		}
	}
	return ""
}

// LoadStationMask decodes the static nanomap PNG for mapKey and extracts the largest connected station hull.
// Results are cached for the lifetime of the process.
func LoadStationMask(mapKey string) *StationMask {
	stationMaskMu.Lock()
	if m, ok := stationMaskCache[mapKey]; ok {
		stationMaskMu.Unlock()
		return m
	}
	stationMaskMu.Unlock()

	filename, ok := mapKeyToNanomapFile[mapKey]
	if !ok {
		return nil
	}
	path := resolveNanomapPath(filename)
	if path == "" {
		return nil
	}

	f, err := os.Open(path)
	if err != nil {
		return nil
	}
	defer f.Close()

	img, err := png.Decode(f)
	if err != nil {
		return nil
	}

	b := img.Bounds()
	w, h := b.Dx(), b.Dy()
	if w < 256 || h < 256 {
		return nil
	}

	r0, g0, b0, _ := img.At(b.Min.X, b.Min.Y).RGBA()
	bgR, bgG, bgB := int(r0>>8), int(g0>>8), int(b0>>8)

	var raw [256][256]bool
	for tx := 1; tx <= 255; tx++ {
		pxBase := tx*4 - 5
		for ty := 1; ty <= 255; ty++ {
			pyBase := 1025 - ty*4
			nonBg := 0
			for dx := 0; dx < 4; dx++ {
				px := pxBase + dx
				if px < 0 {
					px = 0
				} else if px >= w {
					px = w - 1
				}
				for dy := 0; dy < 4; dy++ {
					py := pyBase + dy
					if py < 0 {
						py = 0
					} else if py >= h {
						py = h - 1
					}
					rr, gg, bb, _ := img.At(b.Min.X+px, b.Min.Y+py).RGBA()
					dr := int(rr>>8) - bgR
					if dr < 0 {
						dr = -dr
					}
					dg := int(gg>>8) - bgG
					if dg < 0 {
						dg = -dg
					}
					db := int(bb>>8) - bgB
					if db < 0 {
						db = -db
					}
					if dr+dg+db > 12 {
						nonBg++
					}
				}
			}
			if nonBg >= 8 {
				raw[tx][ty] = true
			}
		}
	}

	mask := buildMaskFromRawGrid(raw)

	stationMaskMu.Lock()
	stationMaskCache[mapKey] = mask
	stationMaskMu.Unlock()
	return mask
}

func buildMaskFromRawGrid(raw [256][256]bool) *StationMask {
	// 4-connected BFS to keep only the largest connected component (the main station hull)
	var visited [256][256]bool
	type pt struct{ x, y int }
	var bestComp []pt
	queue := make([]pt, 0, 2048)

	dirs := [4]pt{{1, 0}, {-1, 0}, {0, 1}, {0, -1}}
	for tx := 1; tx <= 255; tx++ {
		for ty := 1; ty <= 255; ty++ {
			if !raw[tx][ty] || visited[tx][ty] {
				continue
			}
			visited[tx][ty] = true
			queue = queue[:0]
			queue = append(queue, pt{tx, ty})
			comp := make([]pt, 0, 256)
			for head := 0; head < len(queue); head++ {
				cur := queue[head]
				comp = append(comp, cur)
				for _, d := range dirs {
					nx, ny := cur.x+d.x, cur.y+d.y
					if nx >= 1 && nx <= 255 && ny >= 1 && ny <= 255 && raw[nx][ny] && !visited[nx][ny] {
						visited[nx][ny] = true
						queue = append(queue, pt{nx, ny})
					}
				}
			}
			if len(comp) > len(bestComp) {
				bestComp = comp
			}
		}
	}

	mask := &StationMask{
		MinX: 255, MaxX: 1,
		MinY: 255, MaxY: 1,
	}
	for _, p := range bestComp {
		mask.MainHull[p.x][p.y] = true
		mask.HullCount++
		if p.x < mask.MinX {
			mask.MinX = p.x
		}
		if p.x > mask.MaxX {
			mask.MaxX = p.x
		}
		if p.y < mask.MinY {
			mask.MinY = p.y
		}
		if p.y > mask.MaxY {
			mask.MaxY = p.y
		}
	}
	populateInteriorDensity(mask)
	return mask
}

func populateInteriorDensity(mask *StationMask) {
	if mask == nil || mask.HullCount == 0 {
		return
	}
	const r = 5
	const rSq = r * r
	for tx := mask.MinX; tx <= mask.MaxX; tx++ {
		for ty := mask.MinY; ty <= mask.MaxY; ty++ {
			if !mask.MainHull[tx][ty] {
				continue
			}
			cnt := 0
			x0, x1 := tx-r, tx+r
			if x0 < 1 {
				x0 = 1
			}
			if x1 > 255 {
				x1 = 255
			}
			y0, y1 := ty-r, ty+r
			if y0 < 1 {
				y0 = 1
			}
			if y1 > 255 {
				y1 = 255
			}
			for nx := x0; nx <= x1; nx++ {
				dx := nx - tx
				for ny := y0; ny <= y1; ny++ {
					dy := ny - ty
					if dx*dx+dy*dy <= rSq && mask.MainHull[nx][ny] {
						cnt++
					}
				}
			}
			mask.InteriorDensity[tx][ty] = cnt
		}
	}
}

// BuildFallbackMaskFromEvents builds a synthetic bounding-box StationMask when a nanomap PNG is unavailable.
func BuildFallbackMaskFromEvents(events ...[]RoundTileEvent) *StationMask {
	minX, maxX := 255, 1
	minY, maxY := 255, 1
	found := false
	for _, list := range events {
		for _, ev := range list {
			if ev.X < 1 || ev.X > 255 || ev.Y < 1 || ev.Y > 255 {
				continue
			}
			found = true
			if ev.X < minX {
				minX = ev.X
			}
			if ev.X > maxX {
				maxX = ev.X
			}
			if ev.Y < minY {
				minY = ev.Y
			}
			if ev.Y > maxY {
				maxY = ev.Y
			}
		}
	}
	if !found {
		return nil
	}
	var raw [256][256]bool
	for x := minX; x <= maxX; x++ {
		for y := minY; y <= maxY; y++ {
			raw[x][y] = true
		}
	}
	return buildMaskFromRawGrid(raw)
}

type stationLandmark struct {
	RawName   string
	RuName    string
	X         int
	Y         int
	Habitable bool
}

// Verified Box Station (NSS Exodus) Z=2 compartment centroids derived from station maps & blackbox logs.
var boxStationLandmarks = []stationLandmark{
	{"Central Primary Hallway", "Центральный коридор", 119, 129, false},
	{"Starboard Primary Hallway", "Коридор (правый борт)", 156, 129, false},
	{"Port Primary Hallway", "Коридор (левый борт)", 86, 141, false},
	{"Fore Primary Hallway", "Носовой коридор", 119, 156, false},
	{"Aft Primary Hallway", "Кормовой коридор", 119, 97, false},
	{"Entry Shuttles Hallway", "Коридор прибытия", 55, 139, false},
	{"Escape Shuttle Hallway", "Коридор эвакуации", 62, 160, false},
	{"Bridge", "Мостик", 120, 135, true},
	{"Captain's Office", "Каюта Капитана", 130, 126, true},
	{"Head of Personnel's Office", "Офис ГП", 111, 118, true},
	{"Heads of Staff Meeting Room", "Зал совещаний", 110, 128, true},
	{"Vault", "Хранилище (Vault)", 119, 122, true},
	{"Medbay", "Медбей", 153, 113, true},
	{"Cryogenics", "Криогеника", 150, 110, true},
	{"Operating Theatre 1", "Операционная 1", 149, 101, true},
	{"Operating Theatre 2", "Операционная 2", 144, 104, true},
	{"Chemistry", "Химия", 140, 123, true},
	{"Genetics Lab", "Генетика", 160, 122, true},
	{"Virology", "Вирусология", 155, 87, true},
	{"Morgue", "Морг", 168, 121, true},
	{"Psych Room", "Кабинет психиатра", 161, 96, true},
	{"Chief Medical Officer's office", "Кабинет Главврача", 159, 102, true},
	{"Medbay Breaktime Room", "Комната отдыха Медбея", 169, 102, true},
	{"Cloning Lab", "Клонирование", 161, 114, true},
	{"Brig", "Бриг", 118, 177, true},
	{"Security Office", "Офис СБ", 129, 186, true},
	{"Armory", "Оружейная СБ", 120, 187, true},
	{"Head of Security's Office", "Кабинет ГСБ", 132, 183, true},
	{"Detective's Office", "Офис Детектива", 122, 171, true},
	{"Forensic's Office", "Кабинет криминалиста", 135, 172, true},
	{"Blueshield Office", "Офис Синего Щита", 126, 164, true},
	{"Internal Affairs", "Офис АВД", 113, 159, true},
	{"Bar", "Бар", 96, 133, true},
	{"Kitchen", "Кухня", 84, 136, true},
	{"Theatre", "Театр", 94, 130, true},
	{"Hydroponics", "Гидропоника", 75, 134, true},
	{"Barbershop", "Парикмахерская", 102, 119, true},
	{"Custodial Closet", "Каморка уборщика", 124, 108, true},
	{"Cargo Bay", "Карго", 64, 118, true},
	{"Cargo Office", "Офис Карго", 49, 122, true},
	{"Quartermaster's Office", "Офис Квартирмейстера", 52, 126, true},
	{"Coworking", "Коворкинг", 56, 135, true},
	{"Recycler", "Утилизатор", 92, 107, true},
	{"Primary Tool Storage", "Склад инструментов", 80, 143, true},
	{"EVA Storage", "Склад скафандров (EVA)", 110, 148, true},
	{"Holodeck", "Голодек", 81, 165, true},
	{"Fitness Room", "Спортзал", 82, 154, true},
	{"Play Room", "Игровая комната", 86, 146, true},
	{"Dormitories", "Дормы", 129, 152, true},
	{"Cafeteria", "Кафетерий", 128, 155, true},
	{"Gym", "Тренажёрный зал", 141, 158, true},
	{"Research Division", "Научный отдел", 153, 140, true},
	{"Robotics Lab", "Робототехника", 154, 135, true},
	{"Mech Bay", "Ангар мехов", 162, 134, true},
	{"Xenobiology Lab", "Ксенобиология", 170, 165, true},
	{"Toxins Mixing Room", "Токсины", 158, 150, true},
	{"Telescience Lab", "Теленаука", 169, 135, true},
	{"Research Director's Office", "Кабинет Директора Науки", 154, 146, true},
	{"Science Breaktime Room", "Комната отдыха РнД", 143, 144, true},
	{"Chapel", "Церковь", 183, 138, true},
	{"Chapel Office", "Кабинет капеллана", 187, 147, true},
	{"Library", "Библиотека", 179, 119, true},
	{"Garden", "Сад", 189, 118, true},
	{"Mail Office", "Почтовое отделение", 175, 134, true},
	{"Engine Room", "Двигательный отсек", 121, 74, true},
	{"Engineering Break Room", "Инженерный отсек", 125, 86, true},
	{"Chief Engineer's office", "Офис Главного Инженера", 121, 82, true},
	{"Atmospherics", "Атмосферный отсек", 136, 86, true},
}

func isGenericCoordRoom(room string) bool {
	low := strings.ToLower(strings.TrimSpace(room))
	return low == "" || low == "space" || low == "snow field" || strings.HasPrefix(low, "nss ")
}

// ResolveZoneLabel returns a human-readable Russian compartment label for Z=2 coordinates (x, y) on mapKey.
func ResolveZoneLabel(mapKey string, x, y int, erroCoords []ErroCoordLabel, mask *StationMask) string {
	// 1. Live telemetry room labels within radius 7 tiles
	if len(erroCoords) > 0 {
		const maxDistSq = 7 * 7
		votes := make(map[string]float64)
		for _, ec := range erroCoords {
			if isGenericCoordRoom(ec.Room) {
				continue
			}
			dx := ec.X - x
			dy := ec.Y - y
			d2 := dx*dx + dy*dy
			if d2 <= maxDistSq {
				w := 1.0 / (1.0 + float64(d2)*0.35)
				votes[ec.Room] += w
			}
		}
		bestRoom := ""
		bestScore := 0.0
		for rm, sc := range votes {
			if sc > bestScore || (sc == bestScore && rm < bestRoom) {
				bestRoom = rm
				bestScore = sc
			}
		}
		if bestRoom != "" {
			return TranslateAreaName(bestRoom)
		}
	}

	// 2. Curated Box Station landmarks within radius 11 tiles
	if mapKey == "box" {
		const maxDistSq = 11 * 11
		bestName := ""
		bestD2 := maxDistSq + 1
		for _, lm := range boxStationLandmarks {
			dx := lm.X - x
			dy := lm.Y - y
			d2 := dx*dx + dy*dy
			if d2 <= maxDistSq && d2 < bestD2 {
				bestD2 = d2
				bestName = lm.RuName
			}
		}
		if bestName != "" {
			return bestName
		}
	}

	// 3. Sector quadrant fallback relative to station hull center
	cx, cy := 128, 128
	if mask != nil && mask.HullCount > 0 {
		cx = (mask.MinX + mask.MaxX) / 2
		cy = (mask.MinY + mask.MaxY) / 2
	}
	dx := x - cx
	dy := y - cy
	if dx*dx+dy*dy <= 16*16 {
		return "Центральный сектор"
	}
	ns := ""
	if dy > 14 {
		ns = "Север"
	} else if dy < -14 {
		ns = "Юг"
	}
	ew := ""
	if dx > 14 {
		ew = "восток"
	} else if dx < -14 {
		ew = "запад"
	}
	switch {
	case ns == "Север" && ew == "восток":
		return "Северо-восточный сектор"
	case ns == "Север" && ew == "запад":
		return "Северо-западный сектор"
	case ns == "Юг" && ew == "восток":
		return "Юго-восточный сектор"
	case ns == "Юг" && ew == "запад":
		return "Юго-западный сектор"
	case ns == "Север":
		return "Северное крыло"
	case ns == "Юг":
		return "Южное крыло"
	case ew == "восток":
		return "Восточное крыло"
	case ew == "запад":
		return "Западное крыло"
	default:
		return "Внутренний сектор"
	}
}

// safePct computes the exact percentage of rounds without incidents, capping at 99.9% whenever incidentRounds > 0.
func safePct(incidentRounds, totalRounds int) float64 {
	if totalRounds <= 0 {
		return 0
	}
	if incidentRounds <= 0 {
		return 100.0
	}
	if incidentRounds >= totalRounds {
		return 0.0
	}
	p := math.Round(float64(totalRounds-incidentRounds)*1000.0/float64(totalRounds)) / 10.0
	if p >= 100.0 {
		p = 99.9
	}
	return p
}

// clampEffectiveExplosionRadius returns a realistic Z=2 impact radius for safety analysis.
func clampEffectiveExplosionRadius(dev, heavy, light int) int {
	l := light
	if l > 6 {
		l = 6
	}
	r := dev
	if heavy > r {
		r = heavy
	}
	if l > r {
		r = l
	}
	if r < 1 {
		r = 1
	}
	if r > 6 {
		r = 6
	}
	return r
}

// clampEffectiveEMPRadius returns a realistic Z=2 EMP impact radius for safety analysis.
func clampEffectiveEMPRadius(heavy, light int) int {
	l := light
	if l > 5 {
		l = 5
	}
	r := heavy
	if l > r {
		r = l
	}
	if r < 1 {
		r = 1
	}
	if r > 5 {
		r = 5
	}
	return r
}

func markDiskGrid(grid *[256][256]int, cx, cy, r int) {
	if cx < 1 || cx > 255 || cy < 1 || cy > 255 {
		return
	}
	if r <= 0 {
		grid[cx][cy]++
		return
	}
	rSq := r * r
	x0, x1 := cx-r, cx+r
	if x0 < 1 {
		x0 = 1
	}
	if x1 > 255 {
		x1 = 255
	}
	y0, y1 := cy-r, cy+r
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
			if dx*dx+dy*dy <= rSq {
				grid[tx][ty]++
			}
		}
	}
}

func evalZoneExactRounds(
	cx, cy, zoneRadius, totalRounds int,
	deaths, exps, emps []RoundTileEvent,
) (deathCnt, expCnt, empCnt, deathRndCnt, expRndCnt, empRndCnt, hazRndCnt, anyRndCnt int) {
	zrSq := zoneRadius * zoneRadius
	dRounds := make(map[int32]struct{})
	eRounds := make(map[int32]struct{})
	mRounds := make(map[int32]struct{})
	hazRounds := make(map[int32]struct{})
	anyRounds := make(map[int32]struct{})

	for _, ev := range deaths {
		dx := ev.X - cx
		dy := ev.Y - cy
		if dx*dx+dy*dy <= zrSq {
			deathCnt++
			dRounds[ev.RoundID] = struct{}{}
			anyRounds[ev.RoundID] = struct{}{}
		}
	}
	for _, ev := range exps {
		lim := zoneRadius + ev.Radius
		dx := ev.X - cx
		dy := ev.Y - cy
		if dx*dx+dy*dy <= lim*lim {
			expCnt++
			eRounds[ev.RoundID] = struct{}{}
			hazRounds[ev.RoundID] = struct{}{}
			anyRounds[ev.RoundID] = struct{}{}
		}
	}
	for _, ev := range emps {
		lim := zoneRadius + ev.Radius
		dx := ev.X - cx
		dy := ev.Y - cy
		if dx*dx+dy*dy <= lim*lim {
			empCnt++
			mRounds[ev.RoundID] = struct{}{}
			hazRounds[ev.RoundID] = struct{}{}
			anyRounds[ev.RoundID] = struct{}{}
		}
	}
	_ = totalRounds
	return deathCnt, expCnt, empCnt, len(dRounds), len(eRounds), len(mRounds), len(hazRounds), len(anyRounds)
}

func collectHazardRoundSets(
	cx, cy, zoneRadius int,
	exps, emps []RoundTileEvent,
) (expCnt, empCnt int, hazRounds map[int32]struct{}) {
	hazRounds = make(map[int32]struct{})
	for _, ev := range exps {
		lim := zoneRadius + ev.Radius
		dx := ev.X - cx
		dy := ev.Y - cy
		if dx*dx+dy*dy <= lim*lim {
			expCnt++
			hazRounds[ev.RoundID] = struct{}{}
		}
	}
	for _, ev := range emps {
		lim := zoneRadius + ev.Radius
		dx := ev.X - cx
		dy := ev.Y - cy
		if dx*dx+dy*dy <= lim*lim {
			empCnt++
			hazRounds[ev.RoundID] = struct{}{}
		}
	}
	return expCnt, empCnt, hazRounds
}

// BuildMapSafetyProfile computes top statistically safe interior zones, specialist bunkers,
// and named compartment survival probabilities for a single station map.
func BuildMapSafetyProfile(
	mapKey string,
	mask *StationMask,
	totalRounds, nukedRounds int,
	deaths, exps, emps []RoundTileEvent,
	deadliestHotspot *HotspotZone,
	erroRooms []ErroRoomAgg,
	erroCoords []ErroCoordLabel,
	validRounds map[int32]struct{},
) MapSafetyProfile {
	prof := MapSafetyProfile{
		TotalRounds:     totalRounds,
		NukedRounds:     nukedRounds,
		NukePct:         roundPct(nukedRounds, totalRounds),
		SafeZones:       []SafeZone{},
		DeathSafeZones:  []SafeZone{},
		HazardSafeZones: []SafeZone{},
		SafestRooms:     []SafeRoomStat{},
	}

	if mask == nil || mask.HullCount == 0 {
		mask = BuildFallbackMaskFromEvents(deaths, exps, emps)
	}
	if mask == nil || mask.HullCount == 0 || totalRounds <= 0 {
		return prof
	}

	var deathGrid [256][256]int
	var expGrid [256][256]int
	var empGrid [256][256]int
	for _, ev := range deaths {
		markDiskGrid(&deathGrid, ev.X, ev.Y, 0)
	}
	for _, ev := range exps {
		markDiskGrid(&expGrid, ev.X, ev.Y, ev.Radius)
	}
	for _, ev := range emps {
		markDiskGrid(&empGrid, ev.X, ev.Y, ev.Radius)
	}

	// Safe tile ratio inside main hull
	calmTiles := 0
	for tx := mask.MinX; tx <= mask.MaxX; tx++ {
		for ty := mask.MinY; ty <= mask.MaxY; ty++ {
			if !mask.MainHull[tx][ty] {
				continue
			}
			if deathGrid[tx][ty] == 0 && expGrid[tx][ty] == 0 && empGrid[tx][ty] == 0 {
				calmTiles++
			}
		}
	}
	prof.SafeTileRatioPct = roundPct(calmTiles, mask.HullCount)

	const (
		safeZoneRadius = 5
		minSepSq       = 18 * 18
		poolSepSq      = 6 * 6
		maxExactPool   = 400
	)

	// Deadliest hotspot incident-round rate evaluated at the same radius as safe zones
	deadliestRate := 0.0
	if deadliestHotspot != nil && deadliestHotspot.X > 0 && deadliestHotspot.Y > 0 {
		_, _, _, _, _, _, _, hotAny := evalZoneExactRounds(deadliestHotspot.X, deadliestHotspot.Y, safeZoneRadius, totalRounds, deaths, exps, emps)
		if hotAny > 0 {
			deadliestRate = float64(hotAny) / float64(totalRounds)
			prof.DeadliestHotspotPct = roundPct(hotAny, totalRounds)
		}
	}

	// Gather interior candidates (prefer >= 78% hull fill in R=5 disk; relax for tiny synthetic masks)
	type tilePt struct {
		x, y    int
		density int
	}
	gatherCandidates := func(minDensity int) []tilePt {
		out := make([]tilePt, 0, 2048)
		for tx := mask.MinX; tx <= mask.MaxX; tx++ {
			for ty := mask.MinY; ty <= mask.MaxY; ty++ {
				if mask.MainHull[tx][ty] && mask.InteriorDensity[tx][ty] >= minDensity {
					out = append(out, tilePt{x: tx, y: ty, density: mask.InteriorDensity[tx][ty]})
				}
			}
		}
		return out
	}
	candidates := gatherCandidates(63)
	if len(candidates) < 25 {
		candidates = gatherCandidates(40)
	}
	if len(candidates) < 5 {
		candidates = gatherCandidates(1)
	}
	if len(candidates) == 0 {
		return prof
	}

	// Precompute 2D prefix sums of deathGrid, expGrid, empGrid for O(1) square-window scoring
	var pDeath, pExp, pEmp [257][257]int
	for x := 1; x <= 255; x++ {
		for y := 1; y <= 255; y++ {
			pDeath[x][y] = deathGrid[x][y] + pDeath[x-1][y] + pDeath[x][y-1] - pDeath[x-1][y-1]
			pExp[x][y] = expGrid[x][y] + pExp[x-1][y] + pExp[x][y-1] - pExp[x-1][y-1]
			pEmp[x][y] = empGrid[x][y] + pEmp[x-1][y] + pEmp[x][y-1] - pEmp[x-1][y-1]
		}
	}
	boxSum := func(p *[257][257]int, cx, cy, r int) int {
		x0, x1 := cx-r, cx+r
		if x0 < 1 {
			x0 = 1
		}
		if x1 > 255 {
			x1 = 255
		}
		y0, y1 := cy-r, cy+r
		if y0 < 1 {
			y0 = 1
		}
		if y1 > 255 {
			y1 = 255
		}
		return p[x1][y1] - p[x0-1][y1] - p[x1][y0-1] + p[x0-1][y0-1]
	}

	pickTopSafeZones := func(mode string, limit int) []SafeZone {
		type scoredCand struct {
			x, y       int
			innerScore int
			outerScore int
			density    int
		}
		scored := make([]scoredCand, 0, len(candidates))
		for _, c := range candidates {
			var inner, outer int
			switch mode {
			case "deaths":
				inner = boxSum(&pDeath, c.x, c.y, safeZoneRadius)
				outer = boxSum(&pDeath, c.x, c.y, 10)*3 + boxSum(&pExp, c.x, c.y, 10)
			case "hazards":
				inner = boxSum(&pExp, c.x, c.y, safeZoneRadius)*2 + boxSum(&pEmp, c.x, c.y, safeZoneRadius)
				outer = boxSum(&pExp, c.x, c.y, 10)*2 + boxSum(&pEmp, c.x, c.y, 10) + boxSum(&pDeath, c.x, c.y, 10)
			case "bombs":
				inner = boxSum(&pExp, c.x, c.y, safeZoneRadius)
				outer = boxSum(&pExp, c.x, c.y, 11)*4 + boxSum(&pDeath, c.x, c.y, 10)
			case "emps":
				inner = boxSum(&pEmp, c.x, c.y, safeZoneRadius)
				outer = boxSum(&pEmp, c.x, c.y, 11)*4 + boxSum(&pDeath, c.x, c.y, 10)
			default: // "all"
				inner = boxSum(&pDeath, c.x, c.y, safeZoneRadius)*3 +
					boxSum(&pExp, c.x, c.y, safeZoneRadius)*4 +
					boxSum(&pEmp, c.x, c.y, safeZoneRadius)*2
				outer = boxSum(&pDeath, c.x, c.y, 10)*3 +
					boxSum(&pExp, c.x, c.y, 10)*4 +
					boxSum(&pEmp, c.x, c.y, 10)*2
			}
			scored = append(scored, scoredCand{
				x:          c.x,
				y:          c.y,
				innerScore: inner,
				outerScore: outer,
				density:    c.density,
			})
		}

		sort.Slice(scored, func(i, j int) bool {
			if scored[i].innerScore != scored[j].innerScore {
				return scored[i].innerScore < scored[j].innerScore
			}
			if scored[i].outerScore != scored[j].outerScore {
				return scored[i].outerScore < scored[j].outerScore
			}
			if scored[i].density != scored[j].density {
				return scored[i].density > scored[j].density
			}
			if scored[i].x != scored[j].x {
				return scored[i].x < scored[j].x
			}
			return scored[i].y < scored[j].y
		})

		type exactCand struct {
			sc                                    scoredCand
			dCnt, eCnt, mCnt                      int
			dRnds, eRnds, mRnds, hazRnds, anyRnds int
			primaryRounds, primaryEvents          int
		}
		pool := make([]exactCand, 0, min(len(scored), maxExactPool))
		for _, sc := range scored {
			if len(pool) >= maxExactPool {
				break
			}
			tooClose := false
			for _, prev := range pool {
				dx := sc.x - prev.sc.x
				dy := sc.y - prev.sc.y
				if dx*dx+dy*dy < poolSepSq {
					tooClose = true
					break
				}
			}
			if tooClose {
				continue
			}
			dCnt, eCnt, mCnt, dRnds, eRnds, mRnds, hazRnds, anyRnds := evalZoneExactRounds(
				sc.x, sc.y, safeZoneRadius, totalRounds, deaths, exps, emps,
			)
			var pRnds, pEvts int
			switch mode {
			case "deaths":
				pRnds, pEvts = dRnds, dCnt
			case "hazards":
				pRnds, pEvts = hazRnds, eCnt+mCnt
			case "bombs":
				pRnds, pEvts = eRnds, eCnt
			case "emps":
				pRnds, pEvts = mRnds, mCnt
			default:
				pRnds, pEvts = anyRnds, dCnt+eCnt+mCnt
			}
			pool = append(pool, exactCand{
				sc:            sc,
				dCnt:          dCnt,
				eCnt:          eCnt,
				mCnt:          mCnt,
				dRnds:         dRnds,
				eRnds:         eRnds,
				mRnds:         mRnds,
				hazRnds:       hazRnds,
				anyRnds:       anyRnds,
				primaryRounds: pRnds,
				primaryEvents: pEvts,
			})
		}

		sort.Slice(pool, func(i, j int) bool {
			if pool[i].primaryRounds != pool[j].primaryRounds {
				return pool[i].primaryRounds < pool[j].primaryRounds
			}
			if pool[i].primaryEvents != pool[j].primaryEvents {
				return pool[i].primaryEvents < pool[j].primaryEvents
			}
			if pool[i].anyRnds != pool[j].anyRnds {
				return pool[i].anyRnds < pool[j].anyRnds
			}
			if pool[i].sc.outerScore != pool[j].sc.outerScore {
				return pool[i].sc.outerScore < pool[j].sc.outerScore
			}
			if pool[i].sc.density != pool[j].sc.density {
				return pool[i].sc.density > pool[j].sc.density
			}
			if pool[i].sc.x != pool[j].sc.x {
				return pool[i].sc.x < pool[j].sc.x
			}
			return pool[i].sc.y < pool[j].sc.y
		})

		chosen := make([]SafeZone, 0, limit)
		for _, ec := range pool {
			if len(chosen) >= limit {
				break
			}
			tooClose := false
			for _, prev := range chosen {
				dx := ec.sc.x - prev.X
				dy := ec.sc.y - prev.Y
				if dx*dx+dy*dy < minSepSq {
					tooClose = true
					break
				}
			}
			if tooClose {
				continue
			}

			saferFactor := 0.0
			calmStreak := 0
			if ec.anyRnds > 0 {
				calmStreak = int(math.Round(float64(totalRounds) / float64(ec.anyRnds)))
				if calmStreak < 1 {
					calmStreak = 1
				}
				if deadliestRate > 0 {
					zoneRate := float64(ec.anyRnds) / float64(totalRounds)
					if zoneRate > 0 {
						saferFactor = math.Round((deadliestRate/zoneRate)*10.0) / 10.0
					}
				}
			}
			chosen = append(chosen, SafeZone{
				Rank:             len(chosen) + 1,
				X:                ec.sc.x,
				Y:                ec.sc.y,
				AreaName:         ResolveZoneLabel(mapKey, ec.sc.x, ec.sc.y, erroCoords, mask),
				SurvivalPct:      safePct(ec.anyRnds, totalRounds),
				DeathFreePct:     safePct(ec.dRnds, totalRounds),
				ExplosionFreePct: safePct(ec.eRnds, totalRounds),
				EMPFreePct:       safePct(ec.mRnds, totalRounds),
				HazardFreePct:    safePct(ec.hazRnds, totalRounds),
				Deaths:           ec.dCnt,
				Explosions:       ec.eCnt,
				EMPs:             ec.mCnt,
				IncidentRounds:   ec.anyRnds,
				DeathRounds:      ec.dRnds,
				ExplosionRounds:  ec.eRnds,
				EMPRounds:        ec.mRnds,
				SaferFactor:      saferFactor,
				CalmStreak:       calmStreak,
			})
		}
		return chosen
	}

	prof.SafeZones = pickTopSafeZones("all", 5)
	prof.DeathSafeZones = pickTopSafeZones("deaths", 5)
	prof.HazardSafeZones = pickTopSafeZones("hazards", 5)

	if len(prof.DeathSafeZones) > 0 {
		z := prof.DeathSafeZones[0]
		prof.SafestAntiDeath = &z
	}
	if bombs := pickTopSafeZones("bombs", 1); len(bombs) > 0 {
		z := bombs[0]
		prof.SafestBombShelter = &z
	}
	if cyb := pickTopSafeZones("emps", 1); len(cyb) > 0 {
		z := cyb[0]
		prof.SafestCyborgBunker = &z
	}

	// Named compartment safety ranking
	if len(erroRooms) > 0 {
		habitable := make([]SafeRoomStat, 0, len(erroRooms)+len(boxStationLandmarks))
		seenHabitable := make(map[string]struct{}, len(erroRooms)*2)
		var deadliest *SafeRoomStat
		for _, rm := range erroRooms {
			if rm.CentroidX < 1 || rm.CentroidX > 255 || rm.CentroidY < 1 || rm.CentroidY > 255 {
				continue
			}
			if isGenericCoordRoom(rm.RawName) {
				continue
			}
			eCnt, mCnt, hazSet := collectHazardRoundSets(rm.CentroidX, rm.CentroidY, 6, exps, emps)
			// Build exact round-set union of room deaths (intersected with validRounds when available) and nearby hazards
			deathSet := make(map[int32]struct{}, len(rm.RoundIDs))
			if len(rm.RoundIDs) > 0 {
				for _, rid := range rm.RoundIDs {
					if len(validRounds) > 0 && rid > 0 {
						if _, ok := validRounds[rid]; !ok {
							continue
						}
					}
					deathSet[rid] = struct{}{}
				}
			}
			deathRnds := len(deathSet)
			if len(rm.RoundIDs) == 0 {
				deathRnds = rm.DeathRounds
			}
			if deathRnds > totalRounds {
				deathRnds = totalRounds
			}
			var incRnds int
			if len(rm.RoundIDs) > 0 {
				unionSet := make(map[int32]struct{}, len(deathSet)+len(hazSet))
				for rid := range deathSet {
					unionSet[rid] = struct{}{}
				}
				for rid := range hazSet {
					unionSet[rid] = struct{}{}
				}
				incRnds = len(unionSet)
			} else {
				incRnds = deathRnds + len(hazSet)
			}
			if incRnds > totalRounds {
				incRnds = totalRounds
			}
			ruName := TranslateAreaName(rm.RawName)
			totalDeaths := rm.TotalDeaths
			if len(rm.RoundDeathCounts) > 0 {
				filtered := 0
				for rid, cnt := range rm.RoundDeathCounts {
					if len(validRounds) > 0 && rid > 0 {
						if _, ok := validRounds[rid]; !ok {
							continue
						}
					}
					filtered += cnt
				}
				totalDeaths = filtered
			}
			stat := SafeRoomStat{
				Name:             ruName,
				RawName:          rm.RawName,
				X:                rm.CentroidX,
				Y:                rm.CentroidY,
				TotalDeaths:      totalDeaths,
				DeathRounds:      deathRnds,
				NearbyExplosions: eCnt,
				NearbyEMPs:       mCnt,
				IncidentRounds:   incRnds,
				SurvivalPct:      safePct(incRnds, totalRounds),
				DeathFreePct:     safePct(deathRnds, totalRounds),
				Source:           "telemetry",
			}
			if deadliest == nil || stat.DeathRounds > deadliest.DeathRounds || (stat.DeathRounds == deadliest.DeathRounds && stat.TotalDeaths > deadliest.TotalDeaths) {
				cp := stat
				deadliest = &cp
			}
			if IsHabitableStationRoom(rm.RawName) && mask.MainHull[rm.CentroidX][rm.CentroidY] {
				habitable = append(habitable, stat)
				seenHabitable[CanonicalKey(rm.RawName)] = struct{}{}
				seenHabitable[CanonicalKey(ruName)] = struct{}{}
			}
		}
		// Include habitable Box Station landmarks that had 0 deaths in erro_death so they aren't excluded from SafestRooms
		if mapKey == "box" {
			for _, lm := range boxStationLandmarks {
				if !lm.Habitable {
					continue
				}
				if _, ok := seenHabitable[CanonicalKey(lm.RawName)]; ok {
					continue
				}
				if _, ok := seenHabitable[CanonicalKey(lm.RuName)]; ok {
					continue
				}
				dCnt, eCnt, mCnt, dRnds, _, _, _, anyRnds := evalZoneExactRounds(lm.X, lm.Y, safeZoneRadius, totalRounds, deaths, exps, emps)
				habitable = append(habitable, SafeRoomStat{
					Name:             lm.RuName,
					RawName:          lm.RawName,
					X:                lm.X,
					Y:                lm.Y,
					TotalDeaths:      dCnt,
					DeathRounds:      dRnds,
					NearbyExplosions: eCnt,
					NearbyEMPs:       mCnt,
					IncidentRounds:   anyRnds,
					SurvivalPct:      safePct(anyRnds, totalRounds),
					DeathFreePct:     safePct(dRnds, totalRounds),
					Source:           "spatial",
				})
				seenHabitable[CanonicalKey(lm.RawName)] = struct{}{}
				seenHabitable[CanonicalKey(lm.RuName)] = struct{}{}
			}
		}
		sort.Slice(habitable, func(i, j int) bool {
			if habitable[i].IncidentRounds != habitable[j].IncidentRounds {
				return habitable[i].IncidentRounds < habitable[j].IncidentRounds
			}
			if habitable[i].TotalDeaths != habitable[j].TotalDeaths {
				return habitable[i].TotalDeaths < habitable[j].TotalDeaths
			}
			hazI := habitable[i].NearbyExplosions + habitable[i].NearbyEMPs
			hazJ := habitable[j].NearbyExplosions + habitable[j].NearbyEMPs
			if hazI != hazJ {
				return hazI < hazJ
			}
			return habitable[i].Name < habitable[j].Name
		})
		if len(habitable) > 8 {
			habitable = habitable[:8]
		}
		prof.SafestRooms = habitable
		prof.DeadliestRoom = deadliest
	} else if mapKey == "box" {
		// Spatial fallback using verified Box Station landmarks (works for years without erro_* telemetry)
		habitable := make([]SafeRoomStat, 0, len(boxStationLandmarks))
		var deadliest *SafeRoomStat
		for _, lm := range boxStationLandmarks {
			dCnt, eCnt, mCnt, dRnds, _, _, _, anyRnds := evalZoneExactRounds(lm.X, lm.Y, safeZoneRadius, totalRounds, deaths, exps, emps)
			stat := SafeRoomStat{
				Name:             lm.RuName,
				RawName:          lm.RawName,
				X:                lm.X,
				Y:                lm.Y,
				TotalDeaths:      dCnt,
				DeathRounds:      dRnds,
				NearbyExplosions: eCnt,
				NearbyEMPs:       mCnt,
				IncidentRounds:   anyRnds,
				SurvivalPct:      safePct(anyRnds, totalRounds),
				DeathFreePct:     safePct(dRnds, totalRounds),
				Source:           "spatial",
			}
			if deadliest == nil || stat.DeathRounds > deadliest.DeathRounds || (stat.DeathRounds == deadliest.DeathRounds && stat.TotalDeaths > deadliest.TotalDeaths) {
				cp := stat
				deadliest = &cp
			}
			if lm.Habitable {
				habitable = append(habitable, stat)
			}
		}
		sort.Slice(habitable, func(i, j int) bool {
			if habitable[i].IncidentRounds != habitable[j].IncidentRounds {
				return habitable[i].IncidentRounds < habitable[j].IncidentRounds
			}
			if habitable[i].TotalDeaths != habitable[j].TotalDeaths {
				return habitable[i].TotalDeaths < habitable[j].TotalDeaths
			}
			return habitable[i].Name < habitable[j].Name
		})
		if len(habitable) > 8 {
			habitable = habitable[:8]
		}
		prof.SafestRooms = habitable
		prof.DeadliestRoom = deadliest
	}

	return prof
}

// ParseElapsedShiftMinute parses elapsed shift duration strings ("HH:MM" or "HH:MM:SS")
// stored in deaths.time_of_death and explosions/emp_explosions.occurred_time into minutes in [0, 600].
func ParseElapsedShiftMinute(raw string) (int, bool) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return 0, false
	}
	parts := strings.Split(raw, ":")
	if len(parts) < 2 {
		return 0, false
	}
	h, err1 := strconv.Atoi(parts[0])
	m, err2 := strconv.Atoi(parts[1])
	if err1 != nil || err2 != nil || h < 0 || m < 0 || m > 59 {
		return 0, false
	}
	mins := h*60 + m
	if mins < 0 || mins > 600 {
		return 0, false
	}
	return mins, true
}

func medianInt(vals []int) int {
	if len(vals) == 0 {
		return 0
	}
	cp := append([]int(nil), vals...)
	sort.Ints(cp)
	mid := len(cp) / 2
	if len(cp)%2 == 1 {
		return cp[mid]
	}
	return int(math.Round(float64(cp[mid-1]+cp[mid]) / 2.0))
}

func shiftMinuteBucketIndex(min int) int {
	switch {
	case min < 15:
		return 0
	case min < 30:
		return 1
	case min < 45:
		return 2
	case min < 60:
		return 3
	case min < 75:
		return 4
	case min < 90:
		return 5
	case min < 120:
		return 6
	default:
		return 7
	}
}

// BuildShiftHazardProfile computes when during a shift deaths, explosions, and EMPs typically occur.
func BuildShiftHazardProfile(
	totalRounds int,
	deathMinutesByRound map[int32][]int,
	expMinutesByRound map[int32][]int,
	empMinutes []int,
) ShiftHazardProfile {
	labels := []string{"0–15", "15–30", "30–45", "45–60", "60–75", "75–90", "90–120", "120+"}
	buckets := make([]ShiftTimeBucket, len(labels))
	for i, lbl := range labels {
		buckets[i].Label = lbl
	}

	prof := ShiftHazardProfile{
		Buckets: buckets,
	}

	totalDeaths := 0
	firstBloodMins := make([]int, 0, len(deathMinutesByRound))
	earlyDeathRounds := 0

	for _, mins := range deathMinutesByRound {
		if len(mins) == 0 {
			continue
		}
		minVal := mins[0]
		hasEarly := false
		for _, m := range mins {
			if m < minVal {
				minVal = m
			}
			if m < 15 {
				hasEarly = true
			}
			buckets[shiftMinuteBucketIndex(m)].Deaths++
			totalDeaths++
		}
		firstBloodMins = append(firstBloodMins, minVal)
		if hasEarly {
			earlyDeathRounds++
		}
	}

	firstExpMins := make([]int, 0, len(expMinutesByRound))
	for _, mins := range expMinutesByRound {
		if len(mins) == 0 {
			continue
		}
		minVal := mins[0]
		for _, m := range mins {
			if m < minVal {
				minVal = m
			}
			buckets[shiftMinuteBucketIndex(m)].Explosions++
		}
		firstExpMins = append(firstExpMins, minVal)
	}

	for _, m := range empMinutes {
		buckets[shiftMinuteBucketIndex(m)].EMPs++
	}

	if totalDeaths == 0 && len(firstExpMins) == 0 && len(empMinutes) == 0 {
		return prof
	}
	prof.Available = true

	if len(firstBloodMins) > 0 {
		prof.AvgFirstBloodMin = medianInt(firstBloodMins)
	}
	if len(firstExpMins) > 0 {
		prof.AvgFirstExplosionMin = medianInt(firstExpMins)
	}
	if totalRounds > 0 {
		prof.QuietOpeningPct = safePct(earlyDeathRounds, totalRounds)
	}

	peakIdx := 0
	for i := 1; i < len(buckets); i++ {
		if buckets[i].Deaths > buckets[peakIdx].Deaths {
			peakIdx = i
		}
	}
	if totalDeaths > 0 && buckets[peakIdx].Deaths > 0 {
		prof.PeakWindowLabel = buckets[peakIdx].Label + " мин."
		prof.PeakWindowSharePct = roundPct(buckets[peakIdx].Deaths, totalDeaths)
	}

	return prof
}
