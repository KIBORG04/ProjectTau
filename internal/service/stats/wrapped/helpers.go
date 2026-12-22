package wrapped

import (
	"fmt"
	"html"
	"math"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"unicode/utf8"

	"golang.org/x/exp/slices"
	"ssstatistics/internal/service/stats"
	"ssstatistics/internal/utils"
)

var (
	ckeyCleanRegex     = regexp.MustCompile(`[^a-z0-9]`)
	styleScriptRegex   = regexp.MustCompile(`(?is)<(style|script)[^>]*>.*?</(style|script)>`)
	blockBreakTagRegex = regexp.MustCompile(`(?i)<\s*(br|hr)\s*/?\s*>|<\s*/\s*(p|div|tr|li|h[1-6])\s*>`)
	htmlTagRegex       = regexp.MustCompile(`<[^>]*>`)
	horizSpaceRegex    = regexp.MustCompile(`[ \t]+`)
	multiNewlineRegex  = regexp.MustCompile(`\n{3,}`)
	abductorNameRegex  = regexp.MustCompile(`(?i)^(alpha|beta|gamma|delta|epsilon|zeta|eta|theta|iota|kappa|lambda|mu|nu|xi|omicron|pi|rho|sigma|tau|upsilon|phi|chi|psi|omega)\s+(agent|scientist)$`)
	disguiseNameRegex  = regexp.MustCompile(`(?i)^(.*?)\s+\(as\s+(.*)\)$`)
)

// NormalizeCkey converts any BYOND key into canonical lowercase alphanumeric ckey.
func NormalizeCkey(raw string) string {
	return ckeyCleanRegex.ReplaceAllString(strings.ToLower(strings.TrimSpace(raw)), "")
}

var likeEscaper = strings.NewReplacer(`\`, `\\`, `%`, `\%`, `_`, `\_`)

// EscapeLikePattern escapes PostgreSQL LIKE wildcards (%, _, \) using backslash as escape char.
func EscapeLikePattern(s string) string {
	return likeEscaper.Replace(s)
}

// YearDateRange returns inclusive [YYYY-01-01, YYYY-12-31] bounds and exclusive next-year start.
func YearDateRange(year int) (string, string, string) {
	return fmt.Sprintf("%04d-01-01", year),
		fmt.Sprintf("%04d-12-31", year),
		fmt.Sprintf("%04d-01-01", year+1)
}

// CleanText unescapes HTML entities stored by BYOND/parser and trims whitespace.
func CleanText(s string) string {
	return strings.TrimSpace(html.UnescapeString(s))
}

// SanitizeMarkupText strips BYOND/HTML markup tags while preserving readable line breaks and text.
func SanitizeMarkupText(s string) string {
	txt := html.UnescapeString(s)
	txt = styleScriptRegex.ReplaceAllString(txt, " ")
	txt = blockBreakTagRegex.ReplaceAllString(txt, "\n")
	txt = htmlTagRegex.ReplaceAllString(txt, "")
	txt = html.UnescapeString(txt)
	txt = strings.ReplaceAll(txt, "\u00a0", " ")
	txt = strings.ReplaceAll(txt, "\r\n", "\n")
	txt = strings.ReplaceAll(txt, "\r", "\n")

	lines := strings.Split(txt, "\n")
	cleaned := make([]string, 0, len(lines))
	for _, line := range lines {
		line = horizSpaceRegex.ReplaceAllString(line, " ")
		cleaned = append(cleaned, strings.TrimSpace(line))
	}
	txt = strings.Join(cleaned, "\n")
	txt = multiNewlineRegex.ReplaceAllString(txt, "\n\n")
	return strings.TrimSpace(txt)
}

// CanonicalKey unescapes HTML entities, trims, and lowercases a character or entity name.
func CanonicalKey(s string) string {
	return strings.ToLower(CleanText(s))
}

// TruncateRunes truncates UTF-8 text cleanly by rune count, appending "…" if truncated.
func TruncateRunes(s string, max int) string {
	if max <= 0 {
		return ""
	}
	if utf8.RuneCountInString(s) <= max {
		return s
	}
	runes := []rune(s)
	return strings.TrimSpace(string(runes[:max])) + "…"
}

// CrewPositions returns a deduplicated slice of station crew positions including Assistant and Blueshield Officer.
func CrewPositions() []string {
	seen := make(map[string]struct{}, len(stats.StationPositions)+2)
	out := make([]string, 0, len(stats.StationPositions)+2)
	for _, pos := range stats.StationPositions {
		if _, ok := seen[pos]; !ok {
			seen[pos] = struct{}{}
			out = append(out, pos)
		}
	}
	for _, extra := range []string{"Assistant", "Blueshield Officer", "Waiter", "Prisoner", "Tourist"} {
		if _, ok := seen[extra]; !ok {
			seen[extra] = struct{}{}
			out = append(out, extra)
		}
	}
	return out
}

// richestMinDate enforces the historical TopRichStareDate ("2023-07-01") cutoff for richest-cash stats.
func richestMinDate(year int, dateFrom string) string {
	if year == 2023 && dateFrom < stats.TopRichStareDate {
		return stats.TopRichStareDate
	}
	return dateFrom
}

// quantizeFloat rounds float rankings to 4 decimal places so sorting, podium ties, and lookups agree.
func quantizeFloat(v float64) float64 {
	return math.Round(v*1e4) / 1e4
}

// mmrTeamFactions returns the team antagonist factions counted in mmr.ParseMMR.
func mmrTeamFactions() []string {
	seen := make(map[string]struct{}, len(stats.TeamlRoles))
	out := make([]string, 0, len(stats.TeamlRoles))
	for _, f := range stats.TeamlRoles {
		if _, ok := seen[f]; !ok {
			seen[f] = struct{}{}
			out = append(out, f)
		}
	}
	return out
}

// mmrSoloRoles returns the solo antagonist roles counted in mmr.ParseMMR.
func mmrSoloRoles() []string {
	seen := make(map[string]struct{}, len(stats.SoloRoles))
	out := make([]string, 0, len(stats.SoloRoles))
	for _, role := range stats.SoloRoles {
		if _, ok := seen[role]; !ok {
			seen[role] = struct{}{}
			out = append(out, role)
		}
	}
	return out
}

// ScoredSoloRoles returns a deduplicated slice of solo antagonist roles,
// excluding Shadowlings team members (Thrall, Shadowling) which are tracked under TeamAntagFactions.
func ScoredSoloRoles() []string {
	seen := make(map[string]struct{}, len(stats.SoloRoles))
	out := make([]string, 0, len(stats.SoloRoles))
	for _, role := range stats.SoloRoles {
		if role == "Thrall" || role == "Shadowling" {
			continue
		}
		if _, ok := seen[role]; !ok {
			seen[role] = struct{}{}
			out = append(out, role)
		}
	}
	return out
}

// NonAntagFactions returns helper/neutral/crew-allied factions stored in factions table that are not antagonists.
func NonAntagFactions() []string {
	return []string{
		"Emergency Response Team",
		"Security Team",
		"Marine Squad",
		"Space Traders",
		"Space Circus",
		"Props",
		"Custom Squad",
		"Red Team",
	}
}

// TeamAntagFactions returns team antagonist factions whose victory is evaluated at faction level (f.victory).
func TeamAntagFactions() []string {
	seen := make(map[string]struct{}, len(stats.TeamlRoles)+2)
	out := make([]string, 0, len(stats.TeamlRoles)+2)
	for _, f := range stats.TeamlRoles {
		if _, ok := seen[f]; !ok {
			seen[f] = struct{}{}
			out = append(out, f)
		}
	}
	for _, extra := range []string{"Malf Drones", "Spiders"} {
		if _, ok := seen[extra]; !ok {
			seen[extra] = struct{}{}
			out = append(out, extra)
		}
	}
	return out
}

// NormalizeFactionDisplayName fixes known game-code faction typos for UI display.
func NormalizeFactionDisplayName(name string) string {
	if name == "Zobmies" {
		return "Zombies"
	}
	return name
}

// PluralRu formats an integer with the grammatically correct Russian noun declension.
func PluralRu(n int, one, few, many string) string {
	abs := n
	if abs < 0 {
		abs = -abs
	}
	mod100 := abs % 100
	mod10 := abs % 10
	form := many
	if mod10 == 1 && mod100 != 11 {
		form = one
	} else if mod10 >= 2 && mod10 <= 4 && (mod100 < 12 || mod100 > 14) {
		form = few
	}
	return fmt.Sprintf("%d %s", n, form)
}

// FormatDurationHoursMins formats a duration in minutes as Russian hours and minutes (e.g. "36 ч 24 мин").
func FormatDurationHoursMins(totalMins int) string {
	if totalMins <= 0 {
		return ""
	}
	h := totalMins / 60
	m := totalMins % 60
	switch {
	case h > 0 && m > 0:
		return fmt.Sprintf("%d ч %d мин", h, m)
	case h > 0:
		return fmt.Sprintf("%d ч", h)
	default:
		return fmt.Sprintf("%d мин", m)
	}
}

func supportedStationMaps() []string {
	return []string{"Box Station", "Gamma Station", "Falcon Station", "Prometheus Station"}
}

// StationMapImage maps normalized map names to heatmap layer key, title, and static nanomap path.
func StationMapImage(normMap string) (key, title, imgURL string) {
	switch normMap {
	case "Box Station":
		return "box", "Box Station", "/web/static/images/nanomap_exodus_1.png"
	case "Gamma Station":
		return "gamma", "Gamma Station", "/web/static/images/nanomap_gamma_1.png"
	case "Falcon Station":
		return "falcon", "Falcon Station", "/web/static/images/nanomap_falcon_1.png"
	case "Prometheus Station":
		return "prometheus", "Prometheus Station", "/web/static/images/nanomap_prometheus_1.png"
	default:
		return "", "", ""
	}
}

// ParseShiftMinute converts SS13 station IC clock (starting at 12:00) into elapsed minutes in [0, 480].
func ParseShiftMinute(clock string) (int, bool) {
	clock = strings.TrimSpace(clock)
	if clock == "" {
		return 0, false
	}
	parts := strings.Split(clock, ":")
	if len(parts) < 2 {
		return 0, false
	}
	h, err1 := strconv.Atoi(parts[0])
	m, err2 := strconv.Atoi(parts[1])
	if err1 != nil || err2 != nil || h < 0 || h > 23 || m < 0 || m > 59 {
		return 0, false
	}
	var mins int
	if h >= 12 {
		mins = (h-12)*60 + m
	} else if h < 6 {
		mins = (h+12)*60 + m
	} else {
		return 0, false
	}
	if mins < 0 || mins > 480 {
		return 0, false
	}
	return mins, true
}

// BuildNameVariants returns unique lowercase name variants accounting for HTML-escaped apostrophes and quotes.
func BuildNameVariants(names []string) []string {
	seen := make(map[string]struct{}, len(names)*2)
	variants := make([]string, 0, len(names)*2)
	add := func(v string) {
		v = strings.ToLower(strings.TrimSpace(v))
		if v == "" {
			return
		}
		if _, ok := seen[v]; !ok {
			seen[v] = struct{}{}
			variants = append(variants, v)
		}
	}
	for _, n := range names {
		unescaped := CleanText(n)
		add(unescaped)
		add(strings.ReplaceAll(unescaped, "'", "&#39;"))
		add(strings.ReplaceAll(unescaped, "\"", "&#34;"))
	}
	return variants
}

// ServerDisplayName maps server_address to human-readable Tau Ceti server label.
func ServerDisplayName(addr string) string {
	switch addr {
	case stats.ServerAlphaAddress:
		return stats.Alpha + " (2506)"
	case stats.ServerBetaAddress:
		return stats.Beta + " (2507)"
	case stats.ServerGammaAddress:
		return stats.Gamma + " (2508)"
	case "":
		return "Не указан"
	default:
		return addr
	}
}

// NormalizeMapName merges snowy variants into base station names for cleaner year charts.
func NormalizeMapName(m string) string {
	switch m {
	case "Box Station (Snowy)":
		return "Box Station"
	case "Falcon Station (Snowy)":
		return "Falcon Station"
	case "Gamma Station (Snowy)":
		return "Gamma Station"
	case "Prometheus Station (Snowy)":
		return "Prometheus Station"
	case "":
		return "Неизвестно"
	default:
		return m
	}
}

var jobDepartmentMap = map[string]string{
	"Captain":                "Командование",
	"Head of Personnel":      "Командование",
	"Head of Security":       "Командование",
	"Chief Engineer":         "Командование",
	"Research Director":      "Командование",
	"Chief Medical Officer":  "Командование",
	"Blueshield Officer":     "Командование",
	"Warden":                 "СБ",
	"Detective":              "СБ",
	"Security Officer":       "СБ",
	"Forensic Technician":    "СБ",
	"Security Cadet":         "СБ",
	"Station Engineer":       "Инженерия",
	"Atmospheric Technician": "Инженерия",
	"Technical Assistant":    "Инженерия",
	"Medical Doctor":         "Медбей",
	"Geneticist":             "Медбей",
	"Psychiatrist":           "Медбей",
	"Chemist":                "Медбей",
	"Virologist":             "Медбей",
	"Paramedic":              "Медбей",
	"Medical Intern":         "Медбей",
	"Scientist":              "Наука",
	"Roboticist":             "Наука",
	"Xenobiologist":          "Наука",
	"Xenoarchaeologist":      "Наука",
	"Research Assistant":     "Наука",
	"Quartermaster":          "Карго",
	"Cargo Technician":       "Карго",
	"Shaft Miner":            "Карго",
	"Recycler":               "Карго",
	"AI":                     "Синтетики",
	"Cyborg":                 "Синтетики",
	"pAI":                    "Синтетики",
	"Assistant":              "Сервис и Гражданские",
	"Barber":                 "Сервис и Гражданские",
	"Bartender":              "Сервис и Гражданские",
	"Botanist":               "Сервис и Гражданские",
	"Chef":                   "Сервис и Гражданские",
	"Janitor":                "Сервис и Гражданские",
	"Librarian":              "Сервис и Гражданские",
	"Internal Affairs Agent": "Сервис и Гражданские",
	"Chaplain":               "Сервис и Гражданские",
	"Test Subject":           "Сервис и Гражданские",
	"Clown":                  "Сервис и Гражданские",
	"Mime":                   "Сервис и Гражданские",
	"Waiter":                 "Сервис и Гражданские",
	"Prisoner":               "Сервис и Гражданские",
	"Tourist":                "Сервис и Гражданские",
}

// ClassifyDepartment maps an assigned_role to an SS13 station department.
func ClassifyDepartment(role string) string {
	if dept, ok := jobDepartmentMap[role]; ok {
		return dept
	}
	if role == "" {
		return "Прочее"
	}
	return "Прочее"
}

// TranslateObjectiveType converts BYOND datum paths to concise Russian labels.
func TranslateObjectiveType(datum string) string {
	switch {
	case strings.Contains(datum, "download_telecommunications_data"):
		return "Кража данных телекомов"
	case strings.Contains(datum, "research_sabotage"):
		return "Саботаж РнД"
	case strings.Contains(datum, "bomb"):
		return "Подрыв станции"
	case strings.Contains(datum, "spider_evolve"):
		return "Эволюция паука"
	case strings.Contains(datum, "spider_reproduce"):
		return "Кладбище коконов"
	case strings.Contains(datum, "borer_survive"):
		return "Выживание борера"
	case strings.Contains(datum, "borer_reproduce"):
		return "Размножение бореров"
	case strings.Contains(datum, "nuclear"):
		return "Ядерный удар"
	case strings.Contains(datum, "custom"):
		return "Особый приказ"
	case strings.Contains(datum, "block"):
		return "Блокировка шаттла"
	case strings.Contains(datum, "assassinate"):
		return "Убийство"
	case strings.Contains(datum, "dehead"):
		return "Обезглавливание"
	case strings.Contains(datum, "harm"):
		return "Избиение / Вред"
	case strings.Contains(datum, "protect"):
		return "Защита"
	case strings.Contains(datum, "debrain"):
		return "Извлечение мозга"
	case strings.Contains(datum, "absorb"):
		return "Поглощение"
	case strings.Contains(datum, "steal"):
		return "Кража"
	case strings.Contains(datum, "hijack"):
		return "Угон шаттла"
	case strings.Contains(datum, "escape"):
		return "Побег"
	case strings.Contains(datum, "survive"):
		return "Выживание"
	default:
		parts := strings.Split(strings.TrimRight(datum, "/"), "/")
		if len(parts) > 0 && parts[len(parts)-1] != "" {
			return parts[len(parts)-1]
		}
		return "Другая цель"
	}
}

// TranslateStealTarget maps steal objective explanation text to a concise Russian label.
func TranslateStealTarget(expl string) string {
	clean := CleanText(expl)
	low := strings.ToLower(clean)
	switch {
	case strings.Contains(low, "golden fire extinguisher"):
		return "Золотой огнетушитель"
	case strings.Contains(low, "antique laser gun"):
		return "Антикварный лазер капитана"
	case strings.Contains(low, "ian's meat"):
		return "Кусок мяса корги Яна"
	case strings.Contains(low, "hand teleporter"):
		return "Ручной телепортер"
	case strings.Contains(low, "hypospray"):
		return "Гипоспрей Главврача"
	case strings.Contains(low, "captain's jetpack"):
		return "Джетпак капитана"
	case strings.Contains(low, "binary decoder"):
		return "Бинарный декодер ДН"
	case strings.Contains(low, "station blueprints"):
		return "Чертежи станции"
	case strings.Contains(low, "teleport armor"):
		return "Телепорт-броня ДН"
	case strings.Contains(low, "pinpointer"):
		return "Пинпоинтер капитана"
	case strings.Contains(low, "augmented shades"):
		return "Очки ГСБ"
	case strings.Contains(low, "functional ai"):
		return "Функционирующий ИИ"
	case strings.Contains(low, "nuclear authentication disk"):
		return "Диск ядерной авторизации"
	case strings.Contains(low, "ablative"):
		return "Абляционная броня"
	case strings.Contains(low, "slime extract"):
		return "Экстракт слайма"
	default:
		res := strings.TrimSpace(strings.TrimSuffix(clean, "."))
		res = strings.TrimPrefix(res, "Steal ")
		res = strings.TrimPrefix(res, "steal ")
		return TruncateRunes(res, 56)
	}
}

func signedDeltaPct(cur, prev int) float64 {
	if prev <= 0 {
		return 0
	}
	return math.Round(float64(cur-prev)*1000.0/float64(prev)) / 10.0
}

func isObjectiveSuccess(completed string) bool {
	return slices.Contains(stats.ObjectiveWIN, strings.TrimSpace(completed))
}

func roundPct(num, den int) float64 {
	if den <= 0 {
		return 0
	}
	return float64(int(float64(num)*1000.0/float64(den)+0.5)) / 10.0
}

func trimDate(pgDate string) string {
	return utils.TrimPGDate(pgDate)
}

func sortNameCountsDesc(items []NameCount, limit int) []NameCount {
	sort.Slice(items, func(i, j int) bool {
		if items[i].Count == items[j].Count {
			return items[i].Name < items[j].Name
		}
		return items[i].Count > items[j].Count
	})
	if limit > 0 && len(items) > limit {
		return items[:limit]
	}
	return items
}

var genericRoleTitleSet = func() map[string]struct{} {
	set := make(map[string]struct{}, len(jobDepartmentMap)+20)
	for job := range jobDepartmentMap {
		set[strings.ToLower(job)] = struct{}{}
	}
	for _, extra := range []string{
		"syndicate operative",
		"nuclear operative",
		"emergency responder",
		"responder",
		"death commando",
		"colonist",
		"archmage",
		"changeling",
		"traitor",
		"cultist",
		"wizard",
		"xenomorph",
		"space ninja",
		"abductor",
		"clown candidate",
	} {
		set[extra] = struct{}{}
	}
	return set
}()

func isStationMobOrJunk(name string) bool {
	low := strings.ToLower(strings.TrimSpace(name))
	if low == "" || low == "unknown" {
		return true
	}
	if stats.IsMobName.MatchString(name) || abductorNameRegex.MatchString(low) {
		return true
	}
	prefixes := []string{
		"homunculus",
		"familiar of ",
		"syndicate robot",
		"syndicate drone",
		"maintenance drone",
		"primary ",
		"secondary ",
		"tertiary ",
		"quaternary ",
	}
	for _, p := range prefixes {
		if strings.HasPrefix(low, p) {
			return true
		}
	}
	exactJunk := []string{
		"the eminence",
		"eminence",
		"adamantine golem",
		"mimic",
		"d.a.e.m.o.n.",
		"tank transfer valve",
		"shade",
		"artificer",
		"wraith",
		"juggernaut",
		"proteon",
		"behemoth",
		"corgi",
		"slime",
		"positronic brain",
	}
	for _, j := range exactJunk {
		if low == j {
			return true
		}
	}
	if strings.HasSuffix(low, " presence") {
		return true
	}
	return false
}

func isNonCharacterName(clean string) bool {
	if isStationMobOrJunk(clean) {
		return true
	}
	low := strings.ToLower(strings.TrimSpace(clean))
	if _, ok := genericRoleTitleSet[low]; ok {
		return true
	}
	return false
}

// ExtractCharacterName unescapes HTML, resolves SS13 "RealName (as Disguise)" / "Unknown (as IDName)"
// notation, and rejects station mobs, constructs, job titles, and generic role labels.
func ExtractCharacterName(raw string) string {
	clean := CleanText(raw)
	if clean == "" {
		return ""
	}
	if m := disguiseNameRegex.FindStringSubmatch(clean); len(m) == 3 {
		prefix := strings.TrimSpace(m[1])
		inner := strings.TrimSpace(m[2])
		if prefix != "" && !isNonCharacterName(prefix) {
			clean = prefix
		} else {
			clean = inner
		}
	}
	if isNonCharacterName(clean) {
		return ""
	}
	return clean
}

type jobMetaInfo struct {
	ruTitle string
	icon    string
	theme   string
}

var jobMetaMap = map[string]jobMetaInfo{
	"Captain":                {"Капитан", "fa-crown", "gold"},
	"Head of Personnel":      {"Глава Персонала", "fa-id-card", "gold"},
	"Head of Security":       {"Глава СБ", "fa-shield-halved", "gold"},
	"Chief Engineer":         {"Главный Инженер", "fa-helmet-safety", "gold"},
	"Research Director":      {"Директор Науки", "fa-atom", "gold"},
	"Chief Medical Officer":  {"Главврач", "fa-user-doctor", "gold"},
	"Blueshield Officer":     {"Офицер Синего Щита", "fa-user-shield", "gold"},
	"Security Officer":       {"Офицер СБ", "fa-handcuffs", "nt"},
	"Warden":                 {"Смотритель Брига", "fa-dungeon", "nt"},
	"Detective":              {"Детектив", "fa-magnifying-glass", "nt"},
	"Forensic Technician":    {"Криминалист", "fa-fingerprint", "nt"},
	"Security Cadet":         {"Кадет СБ", "fa-shield", "nt"},
	"Station Engineer":       {"Инженер", "fa-wrench", "gold"},
	"Atmospheric Technician": {"Атмосферник", "fa-fan", "gold"},
	"Technical Assistant":    {"Тех. ассистент", "fa-screwdriver-wrench", "gold"},
	"Medical Doctor":         {"Врач Медбея", "fa-kit-medical", "medbay"},
	"Paramedic":              {"Парамедик", "fa-truck-medical", "medbay"},
	"Chemist":                {"Химик", "fa-prescription-bottle-medical", "medbay"},
	"Virologist":             {"Вирусолог", "fa-virus", "medbay"},
	"Geneticist":             {"Генетик", "fa-dna", "medbay"},
	"Psychiatrist":           {"Психиатр", "fa-brain", "medbay"},
	"Medical Intern":         {"Интерн Медбея", "fa-stethoscope", "medbay"},
	"Scientist":              {"Учёный РнД", "fa-flask", "nt"},
	"Roboticist":             {"Робототехник", "fa-robot", "nt"},
	"Xenoarchaeologist":      {"Ксеноархеолог", "fa-gem", "nt"},
	"Xenobiologist":          {"Ксенобиолог", "fa-bacterium", "nt"},
	"Research Assistant":     {"Лаборант РнД", "fa-vial", "nt"},
	"Quartermaster":          {"Квартирмейстер", "fa-clipboard-check", "gold"},
	"Shaft Miner":            {"Шахтёр", "fa-hammer", "gold"},
	"Cargo Technician":       {"Грузчик Карго", "fa-boxes-stacked", "gold"},
	"Recycler":               {"Мусорщик", "fa-recycle", "gold"},
	"AI":                     {"ИИ Станции", "fa-microchip", "nt"},
	"Cyborg":                 {"Киборг", "fa-robot", "nt"},
	"pAI":                    {"пИИ", "fa-mobile-screen", "nt"},
	"Assistant":              {"Ассистент", "fa-toolbox", "nt"},
	"Clown":                  {"Клоун", "fa-masks-theater", "nt"},
	"Mime":                   {"Мим", "fa-comment-slash", "nt"},
	"Chef":                   {"Шеф-повар", "fa-utensils", "nt"},
	"Bartender":              {"Бармен", "fa-martini-glass-citrus", "nt"},
	"Botanist":               {"Ботаник", "fa-seedling", "nt"},
	"Janitor":                {"Уборщик", "fa-broom", "nt"},
	"Chaplain":               {"Капеллан", "fa-cross", "nt"},
	"Librarian":              {"Библиотекарь", "fa-book", "nt"},
	"Internal Affairs Agent": {"Агент Внутренних Дел", "fa-briefcase", "nt"},
	"Barber":                 {"Парикмахер", "fa-scissors", "nt"},
	"Test Subject":           {"Подопытный", "fa-person-rays", "nt"},
}

// TranslateJobMeta maps an SS13 assigned_role to a Russian title, FontAwesome 6 Free Solid icon, and theme.
func TranslateJobMeta(job string) (ruTitle string, icon string, theme string) {
	if info, ok := jobMetaMap[job]; ok {
		return info.ruTitle, info.icon, info.theme
	}
	return job, "fa-id-badge", "nt"
}

// TranslateDepartmentMeta maps a Russian department label to a FontAwesome 6 Free Solid icon and theme.
func TranslateDepartmentMeta(dept string) (icon string, theme string) {
	switch dept {
	case "Командование":
		return "fa-crown", "gold"
	case "СБ":
		return "fa-shield-halved", "nt"
	case "Инженерия":
		return "fa-wrench", "gold"
	case "Медбей":
		return "fa-kit-medical", "medbay"
	case "Наука":
		return "fa-flask", "nt"
	case "Карго":
		return "fa-boxes-stacked", "gold"
	case "Синтетики":
		return "fa-microchip", "nt"
	default:
		return "fa-users", "nt"
	}
}

var antagRoleMetaMap = map[string]struct {
	ruTitle string
	icon    string
}{
	"Traitor":                  {"Агент Синдиката", "fa-user-secret"},
	"TraitorChan":              {"Агент Синдиката", "fa-user-secret"},
	"Cultist":                  {"Культист Крови", "fa-eye"},
	"Changeling":               {"Генокрад", "fa-dna"},
	"Wizard":                   {"Маг Федерации", "fa-hat-wizard"},
	"Wizard Apprentice":        {"Ученик Мага", "fa-hat-wizard"},
	"Nuclear Operative":        {"Ядерный Оперативник", "fa-radiation"},
	"Nuclear Operative Leader": {"Лидер Ядерных Оперов", "fa-radiation"},
	"Revolutionary":            {"Революционер", "fa-hand-fist"},
	"Head Revolutionary":       {"Глава Революции", "fa-hand-fist"},
	"Xenomorph":                {"Ксеноморф", "fa-bug"},
	"Shadowling":               {"Тенелинг", "fa-moon"},
	"Thrall":                   {"Раб Тенелинга", "fa-link"},
	"Gangster":                 {"Гангстер Семьи", "fa-briefcase"},
	"Gangster Leader":          {"Глава Семьи", "fa-briefcase"},
	"Replicator":               {"Репликатор", "fa-cubes"},
	"Spider":                   {"Гигантский Паук", "fa-spider"},
	"Cortical Borer":           {"Мозговой Червь", "fa-worm"},
	"Abductor Scientist":       {"Абдуктор-учёный", "fa-user-astronaut"},
	"Abductor Agent":           {"Абдуктор-агент", "fa-user-astronaut"},
	"Space Ninja":              {"Космический Ниндзя", "fa-user-ninja"},
	"Emergency Responder":      {"Боец ОБР", "fa-shield-halved"},
	"Death Commando":           {"Боец Эскадрона Смерти", "fa-skull"},
	"Malf Drone":               {"Сбойный Дрон", "fa-robot"},
}

// TranslateAntagRoleMeta maps an antagonist role_name to a Russian title and FontAwesome 6 Free Solid icon.
func TranslateAntagRoleMeta(role string) (ruTitle string, icon string) {
	if info, ok := antagRoleMetaMap[role]; ok {
		return info.ruTitle, info.icon
	}
	return role, "fa-mask"
}

var radioChannelRuMap = map[string]string{
	"COM": "Общий канал",
	"SEC": "Служба Безопасности",
	"ENG": "Инженерия",
	"HEA": "Командование",
	"CAR": "Карго и снабжение",
	"SCI": "Наука (РнД)",
	"MED": "Медбей",
	"SYN": "Канал Синдиката",
	"DTH": "Эскадрон Смерти",
	"VOX": "Канал Воксов",
	"MIN": "Шахтёры",
	"OTH": "Прочие частоты",
}

// TranslateRadioChannel maps blackbox radio_usage channel codes to Russian names.
func TranslateRadioChannel(code string) string {
	key := strings.ToUpper(strings.TrimSpace(code))
	if ru, ok := radioChannelRuMap[key]; ok {
		return ru
	}
	return key
}

var chemicalNameRuMap = map[string]string{
	"bicaridine":     "Бикаридин",
	"tea":            "Чай",
	"anti_toxin":     "Диловен (Антитоксин)",
	"tricordrazine":  "Трикордразин",
	"tramadol":       "Трамадол",
	"dexalinp":       "Дексалин Плюс",
	"dexalin":        "Дексалин",
	"hot_ramen":      "Горячий рамен",
	"hot_hell_ramen": "Адский рамен",
	"dermaline":      "Дермалин",
	"clonexadone":    "Клонексадон",
	"kelotane":       "Келотан",
	"oxycodone":      "Оксикодон",
	"inaprovaline":   "Инапровалин",
	"alkysine":       "Алкизин",
	"spaceacillin":   "Спейсациллин",
	"peridaxon":      "Перидаксон",
	"hyronalin":      "Гироналин",
	"imidazoline":    "Имидазолин",
	"sterilizine":    "Стерилизин",
	"cryoxadone":     "Криоксадон",
	"synaptizine":    "Синаптизин",
	"ryetalyn":       "Рьеталин",
	"leporazine":     "Лепоразин",
	"hot_coco":       "Горячий какао",
	"coffee":         "Кофе",
	"vodka":          "Водка",
	"space_drugs":    "Космонаркотики",
	"thermite":       "Термит",
	"lube":           "Космосмазка",
	"space_lube":     "Космосмазка",
	"mutagen":        "Мутаген",
	"blackpowder":    "Порох",
	"napalm":         "Напалм",
	"phlogiston":     "Флогистон",
	"ethanol":        "Этанол",
	"paracetamol":    "Парацетамол",
	"epinephrine":    "Адреналин",
	"rejuvenators":   "Регенератор",
}

// TranslateChemicalName maps SS13 chemical_reaction reagent IDs to readable Russian labels.
func TranslateChemicalName(id string) string {
	key := strings.ToLower(strings.TrimSpace(id))
	if ru, ok := chemicalNameRuMap[key]; ok {
		return ru
	}
	pretty := strings.ReplaceAll(key, "_", " ")
	if pretty == "" {
		return "Неизвестный реагент"
	}
	runes := []rune(pretty)
	runes[0] = []rune(strings.ToUpper(string(runes[0])))[0]
	return string(runes)
}

var stationAreaRuMap = map[string]string{
	"Central Primary Hallway":        "Центральный коридор",
	"Starboard Primary Hallway":      "Коридор (правый борт)",
	"Port Primary Hallway":           "Коридор (левый борт)",
	"Fore Primary Hallway":           "Носовой коридор",
	"Aft Primary Hallway":            "Кормовой коридор",
	"Cryogenics":                     "Криогеника",
	"Space":                          "Открытый космос",
	"Emergency Treatment Centre":     "Приёмный покой",
	"Medbay":                         "Медбей",
	"Medbay Lobby":                   "Холл Медбея",
	"Operating Theatre 1":            "Операционная 1",
	"Operating Theatre 2":            "Операционная 2",
	"Entry Shuttles Hallway":         "Коридор прибытия",
	"Escape Shuttle Hallway":         "Коридор эвакуации",
	"Escape Shuttle":                 "Шаттл эвакуации",
	"Mine":                           "Шахта (Астероид)",
	"Mining Outpost":                 "Аванпост шахтёров",
	"Engineering Maintenance":        "Инженерные техи",
	"Medbay Maintenance":             "Техи Медбея",
	"Bar Maintenance":                "Техи Бара",
	"Dormitories Maintenance":        "Техи Дормов",
	"Cargo Maintenance":              "Техи Карго",
	"Brig":                           "Бриг",
	"Security":                       "Служба Безопасности",
	"Security Checkpoint":            "КПП СБ",
	"Security Lobby":                 "Холл СБ",
	"Armory":                         "Оружейная СБ",
	"Bar":                            "Бар",
	"Kitchen":                        "Кухня",
	"Cargo Bay":                      "Карго",
	"Cargo Office":                   "Офис Карго",
	"Chemistry":                      "Химия",
	"Dormitories":                    "Дормы",
	"Bridge":                         "Мостик",
	"Captain's Quarters":             "Каюта Капитана",
	"Science":                        "Научный отдел",
	"Research Division":              "Исследовательский отдел",
	"Robotics":                       "Робототехника",
	"Genetics":                       "Генетика",
	"Virology":                       "Вирусология",
	"Chapel":                         "Церковь",
	"Hydroponics":                    "Гидропоника",
	"Custodial Closet":               "Каморка уборщика",
	"Recycler":                       "Утилизатор",
	"Engineering":                    "Инженерный отсек",
	"Atmospherics":                   "Атмосферный отсек",
	"Tool Storage":                   "Склад инструментов",
	"EVA Storage":                    "Склад скафандров (EVA)",
	"Library":                        "Библиотека",
	"Morgue":                         "Морг",
	"Arrival Shuttle":                "Шаттл прибытия",
	"Arrivals":                       "Прибытие",
	"Head of Personnel's Office":     "Офис ГП",
	"AI Upload Chamber":              "Загрузочная ИИ",
	"AI Satellite":                   "Спутник ИИ",
	"Teleporter":                     "Телепорт",
	"Xenobiology":                    "Ксенобиология",
	"Xenoarchaeology":                "Ксеноархеология",
	"Syndicate Base":                 "База Синдиката",
	"Derelict":                       "Заброшенная станция",
	"Abandoned Satellite":            "Заброшенный спутник",
	"Psych Room":                     "Кабинет психиатра",
	"Cafeteria":                      "Кафетерий",
	"Forensic's Office":              "Кабинет криминалиста",
	"Blueshield Office":              "Офис Синего Щита",
	"Barbershop":                     "Парикмахерская",
	"Mail Office":                    "Почтовое отделение",
	"Quartermaster's Office":         "Офис Квартирмейстера",
	"Detective's Office":             "Офис Детектива",
	"Chief Medical Officer's office": "Кабинет Главврача",
	"Research Director's Office":     "Кабинет Директора Науки",
	"Chief Engineer's office":        "Офис Главного Инженера",
	"Head of Security's Office":      "Кабинет ГСБ",
	"Internal Affairs":               "Офис АВД",
	"Chapel Office":                  "Кабинет капеллана",
	"Holodeck":                       "Голодек",
	"Coworking":                      "Коворкинг",
	"Theatre":                        "Театр",
	"Mech Bay":                       "Ангар мехов",
	"Play Room":                      "Игровая комната",
	"Fitness Room":                   "Спортзал",
	"Gym":                            "Тренажёрный зал",
	"Garden":                         "Сад",
	"Genetics Lab":                   "Генетика",
	"Robotics Lab":                   "Робототехника",
	"Xenobiology Lab":                "Ксенобиология",
	"Telescience Lab":                "Теленаука",
	"Science Breaktime Room":         "Комната отдыха РнД",
	"Medbay Breaktime Room":          "Комната отдыха Медбея",
	"Medbay Reception":               "Регистратура Медбея",
	"Medbay Storage":                 "Склад Медбея",
	"Security Office":                "Офис СБ",
	"Security lobby":                 "Холл СБ",
	"Captain's Office":               "Каюта Капитана",
	"Heads of Staff Meeting Room":    "Зал совещаний",
	"Vault":                          "Хранилище (Vault)",
	"Primary Tool Storage":           "Склад инструментов",
	"Auxiliary Tool Storage":         "Вспом. склад инструментов",
	"Locker Room":                    "Раздевалка",
	"Cargo Lobby":                    "Холл Карго",
	"Engine Room":                    "Двигательный отсек",
	"Engineering Break Room":         "Комната отдыха инженеров",
	"Engineering Monitoring Room":    "Мониторинг инженерии",
	"Toxins Mixing Room":             "Токсины",
	"Toxins Storage":                 "Склад токсинов",
	"Cloning Lab":                    "Клонирование",
	"Server Room":                    "Серверная",
	"Warden":                         "Кабинет Смотрителя",
	"Prison Wing":                    "Тюремный блок",
	"Cold Room":                      "Морозилка",
	"Gateway":                        "Врата",
	"Drone Fabrication":              "Сборка дронов",
	"Recycleroffice":                 "Офис утилизатора",
	"Brainstorm Center":              "Брейнсторм-центр",
	"Research and Development":       "РнД",
	"Dormitory Toilets":              "Туалет дормов",
	"Patient's Rooms":                "Палаты Медбея",
	"Firing Range":                   "Тир",
	"Interrogation":                  "Допросная",
	"Arrival Shuttle Hallway":        "Коридор прибытия",
	"Emergency Shuttle Station":      "Станция эвак-шаттла",
	"Operation Observation Room":     "Смотровая операционной",
	"Altar":                          "Алтарь церкви",
	"Mining office":                  "Офис шахтёров",
	"Bridge Primary Hallway":         "Коридор Мостика",
}

// TranslateAreaName maps SS13 erro_death.pod area names to Russian display names.
func TranslateAreaName(pod string) string {
	clean := CleanText(pod)
	if clean == "" {
		return "Неизвестный отсек"
	}
	if ru, ok := stationAreaRuMap[clean]; ok {
		return ru
	}
	return clean
}

// NormalizeStationRoomKey canonicalizes variant room names (e.g. Holodeck presets, Dorm rooms, Patient rooms).
func NormalizeStationRoomKey(pod string) string {
	clean := CleanText(pod)
	if clean == "" {
		return ""
	}
	low := strings.ToLower(clean)
	switch {
	case strings.HasPrefix(low, "holodeck"):
		return "Holodeck"
	case low == "first dorm room" || low == "second dorm room" || low == "third dorm room":
		return "Dormitories"
	case low == "patient room one" || low == "patient room two":
		return "Patient's Rooms"
	default:
		return clean
	}
}

var nonHabitableRoomExact = map[string]struct{}{
	"deathmatch arena":              {},
	"space":                         {},
	"snow field":                    {},
	"mine":                          {},
	"mining outpost":                {},
	"derelict":                      {},
	"north-east of station":         {},
	"toxins test site":              {},
	"crematorium":                   {},
	"incinerator":                   {},
	"singularity area":              {},
	"execution":                     {},
	"solitary confinement":          {},
	"waste disposal":                {},
	"warehouse":                     {},
	"technical storage":             {},
	"north technical storage":       {},
	"construction area":             {},
	"assembly line":                 {},
	"emergency bar":                 {},
	"chapel mass driver":            {},
	"ai chamber":                    {},
	"ai upload chamber":             {},
	"secure storage":                {},
	"prison toilet":                 {},
	"cmf altering room":             {},
	"engineering equipment storage": {},
	"toxins launch roon":            {},
	"toxins launch room":            {},
	"miscellaneous research":        {},
	"emergency storage":             {},
	"port emergency storage":        {},
	"starboard emergency storage":   {},
}

// IsHabitableStationRoom reports whether an erro_death area is a recognizable crew-habitable station compartment
// suitable for the "Safest Compartments" leaderboard.
func IsHabitableStationRoom(pod string) bool {
	norm := NormalizeStationRoomKey(pod)
	if norm == "" {
		return false
	}
	low := strings.ToLower(norm)
	if _, bad := nonHabitableRoomExact[low]; bad {
		return false
	}
	badSubstrings := []string{
		"maintenance",
		"solar",
		"shuttle",
		"satellite",
		"telecoms",
		"syndicate",
		"abandoned",
		"escape pod",
		"emergency storage",
	}
	for _, sub := range badSubstrings {
		if strings.Contains(low, sub) {
			return false
		}
	}
	if strings.HasPrefix(low, "nss ") {
		return false
	}
	return true
}
