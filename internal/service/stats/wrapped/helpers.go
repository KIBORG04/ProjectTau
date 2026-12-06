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

var ckeyCleanRegex = regexp.MustCompile(`[^a-z0-9]`)

// NormalizeCkey converts any BYOND key into canonical lowercase alphanumeric ckey.
func NormalizeCkey(raw string) string {
	return ckeyCleanRegex.ReplaceAllString(strings.ToLower(strings.TrimSpace(raw)), "")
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
	for _, extra := range []string{"Assistant", "Blueshield Officer"} {
		if _, ok := seen[extra]; !ok {
			seen[extra] = struct{}{}
			out = append(out, extra)
		}
	}
	return out
}

// ScoredSoloRoles returns a deduplicated slice of solo antagonist roles including Shadowling.
func ScoredSoloRoles() []string {
	seen := make(map[string]struct{}, len(stats.SoloRoles)+1)
	out := make([]string, 0, len(stats.SoloRoles)+1)
	for _, role := range stats.SoloRoles {
		if _, ok := seen[role]; !ok {
			seen[role] = struct{}{}
			out = append(out, role)
		}
	}
	if _, ok := seen["Shadowling"]; !ok {
		out = append(out, "Shadowling")
	}
	return out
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

func isStationMobOrJunk(name string) bool {
	low := strings.ToLower(strings.TrimSpace(name))
	if low == "" || low == "unknown" {
		return true
	}
	if stats.IsMobName.MatchString(name) {
		return true
	}
	prefixes := []string{
		"homunculus",
		"syndicate robot",
		"syndicate drone",
		"maintenance drone",
		"primary ",
		"secondary ",
		"tertiary ",
		"quaternary ",
		"alpha agent",
		"beta scientist",
		"gamma scientist",
		"omega scientist",
		"rho scientist",
		"upsilon scientist",
		"zeta scientist",
	}
	for _, p := range prefixes {
		if strings.HasPrefix(low, p) {
			return true
		}
	}
	exactJunk := []string{"the eminence", "adamantine golem", "mimic", "d.a.e.m.o.n.", "tank transfer valve"}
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
