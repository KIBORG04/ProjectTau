package errodb

import (
	"encoding/csv"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
)

func shouldSkipFeedbackVar(vn string) bool {
	if vn == "" || vn == "server_ip" || vn == "round_start" || vn == "round_end" || vn == "game_mode" {
		return true
	}
	return strings.HasSuffix(vn, "_objective") || strings.HasSuffix(vn, "_success")
}

func findNewestCSV(dir, needle string) string {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return ""
	}
	needle = strings.ToLower(needle)
	var matches []string
	for _, e := range entries {
		if e.IsDir() {
			continue
		}
		lower := strings.ToLower(e.Name())
		if strings.HasSuffix(lower, ".csv") && strings.Contains(lower, needle) {
			matches = append(matches, e.Name())
		}
	}
	if len(matches) == 0 {
		return ""
	}
	sort.Strings(matches)
	return filepath.Join(dir, matches[len(matches)-1])
}

func readSemicolonCSV(path string, fn func(colIdx map[string]int, rec []string)) error {
	f, err := os.Open(path)
	if err != nil {
		return err
	}
	defer f.Close()

	r := csv.NewReader(f)
	r.Comma = ';'
	r.LazyQuotes = true
	r.FieldsPerRecord = -1

	header, err := r.Read()
	if err != nil {
		if err == io.EOF {
			return nil
		}
		return err
	}
	colIdx := make(map[string]int, len(header))
	for i, h := range header {
		clean := strings.TrimSpace(strings.TrimPrefix(h, "\ufeff"))
		clean = strings.Trim(clean, `"`)
		colIdx[strings.ToLower(clean)] = i
	}

	for {
		rec, err := r.Read()
		if err == io.EOF {
			break
		}
		if err != nil {
			continue
		}
		fn(colIdx, rec)
	}
	return nil
}

func csvField(colIdx map[string]int, rec []string, name string) string {
	idx, ok := colIdx[name]
	if !ok || idx < 0 || idx >= len(rec) {
		return ""
	}
	return strings.TrimSpace(rec[idx])
}

func csvInt(colIdx map[string]int, rec []string, name string) int {
	v, _ := strconv.Atoi(csvField(colIdx, rec, name))
	return v
}

// LoadYearDataFromCSVDir loads erro_round, erro_feedback, and erro_death semicolon-delimited CSV
// exports from dir, filtering records to the requested calendar year.
func LoadYearDataFromCSVDir(dir string, year int) (*YearRawData, error) {
	info, err := os.Stat(dir)
	if err != nil || !info.IsDir() {
		return nil, fmt.Errorf("errodb csv dir unavailable: %s", dir)
	}

	out := &YearRawData{
		Year:      year,
		Source:    "csv",
		Community: LoadCommunityCSV(dir, year),
	}

	// 1. erro_round
	if roundPath := findNewestCSV(dir, "erro_round"); roundPath != "" {
		if err := readSemicolonCSV(roundPath, func(col map[string]int, rec []string) {
			initAt, hasInit := parseMySQLDateTime(csvField(col, rec, "initialize_datetime"))
			startAt, hasStart := parseMySQLDateTime(csvField(col, rec, "start_datetime"))
			ref := startAt
			if !hasStart {
				if !hasInit {
					return
				}
				ref = initAt
			}
			if ref.Year() != year {
				return
			}
			endAt, hasEnd := parseMySQLDateTime(csvField(col, rec, "end_datetime"))
			shutAt, hasShut := parseMySQLDateTime(csvField(col, rec, "shutdown_datetime"))
			out.Rounds = append(out.Rounds, RoundRow{
				ID:             csvInt(col, rec, "id"),
				InitAt:         initAt,
				StartAt:        startAt,
				EndAt:          endAt,
				ShutdownAt:     shutAt,
				HasInit:        hasInit,
				HasStart:       hasStart,
				HasEnd:         hasEnd,
				HasShutdown:    hasShut,
				ServerPort:     csvInt(col, rec, "server_port"),
				GameMode:       csvField(col, rec, "game_mode"),
				GameModeResult: csvField(col, rec, "game_mode_result"),
				EndState:       csvField(col, rec, "end_state"),
				MapName:        csvField(col, rec, "map_name"),
			})
		}); err != nil {
			return nil, fmt.Errorf("failed reading %s: %w", roundPath, err)
		}
	}

	// 2. erro_feedback
	if fbPath := findNewestCSV(dir, "erro_feedback"); fbPath != "" {
		if err := readSemicolonCSV(fbPath, func(col map[string]int, rec []string) {
			ts, ok := parseMySQLDateTime(csvField(col, rec, "time"))
			if !ok || ts.Year() != year {
				return
			}
			vn := csvField(col, rec, "var_name")
			if shouldSkipFeedbackVar(vn) {
				return
			}
			out.Feedback = append(out.Feedback, FeedbackRow{
				RoundID:  csvInt(col, rec, "round_id"),
				Time:     ts,
				VarName:  vn,
				VarValue: csvInt(col, rec, "var_value"),
				Details:  csvField(col, rec, "details"),
			})
		}); err != nil {
			return nil, fmt.Errorf("failed reading %s: %w", fbPath, err)
		}
	}

	// 3. erro_death
	if deathPath := findNewestCSV(dir, "erro_death"); deathPath != "" {
		if err := readSemicolonCSV(deathPath, func(col map[string]int, rec []string) {
			tod, ok := parseMySQLDateTime(csvField(col, rec, "tod"))
			if !ok || tod.Year() != year {
				return
			}
			out.Deaths = append(out.Deaths, DeathRow{
				Tod:     tod,
				Pod:     csvField(col, rec, "pod"),
				Coord:   csvField(col, rec, "coord"),
				Job:     csvField(col, rec, "job"),
				Special: csvField(col, rec, "special"),
				Name:    csvField(col, rec, "name"),
				Laname:  csvField(col, rec, "laname"),
				Brute:   csvInt(col, rec, "bruteloss"),
				Brain:   csvInt(col, rec, "brainloss"),
				Fire:    csvInt(col, rec, "fireloss"),
				Oxy:     csvInt(col, rec, "oxyloss"),
			})
		}); err != nil {
			return nil, fmt.Errorf("failed reading %s: %w", deathPath, err)
		}
	}

	return out, nil
}
