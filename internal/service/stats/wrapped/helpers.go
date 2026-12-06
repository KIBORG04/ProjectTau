package wrapped

import (
	"fmt"
	"html"
	"regexp"
	"sort"
	"strings"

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

// BuildNameVariants returns unique lowercase name variants accounting for HTML-escaped apostrophes.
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
