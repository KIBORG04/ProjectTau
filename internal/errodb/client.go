package errodb

import (
	"context"
	"database/sql"
	"fmt"
	"log"
	"net"
	"os"
	"strconv"
	"strings"
	"sync/atomic"
	"time"

	"github.com/go-sql-driver/mysql"
	"golang.org/x/crypto/ssh"
)

var dialerCounter atomic.Int64

// parseMySQLDateTime parses a MySQL datetime string, returning (time, false) for NULL/empty/zero dates.
func parseMySQLDateTime(raw string) (time.Time, bool) {
	s := strings.TrimSpace(raw)
	if s == "" || s == "NULL" || s == "null" || strings.HasPrefix(s, "0000-00-00") {
		return time.Time{}, false
	}
	for _, layout := range []string{
		"2006-01-02 15:04:05",
		time.RFC3339,
		"2006-01-02T15:04:05",
	} {
		if t, err := time.Parse(layout, s); err == nil {
			if t.Year() < 2000 {
				return time.Time{}, false
			}
			return t, true
		}
	}
	return time.Time{}, false
}

// WithMySQLConn opens a MySQL connection (routing through an SSH tunnel when SSHHost is configured),
// pings it, invokes fn, and tears down the tunnel and dialer cleanly.
func WithMySQLConn(cfg *DBConfig, fn func(db *sql.DB) error) error {
	if cfg == nil {
		return fmt.Errorf("errodb: nil DBConfig")
	}

	host := cfg.Host
	if host == "" {
		host = "127.0.0.1"
	}
	port := cfg.Port
	if port == 0 {
		port = 3306
	}
	mysqlAddr := fmt.Sprintf("%s:%d", host, port)

	var dsn string
	if cfg.SSHHost != "" {
		key, err := os.ReadFile(cfg.SSHPublicKey)
		if err != nil {
			return fmt.Errorf("failed to read SSH private key: %w", err)
		}
		signer, err := ssh.ParsePrivateKey(key)
		if err != nil {
			return fmt.Errorf("failed to parse SSH private key: %w", err)
		}

		sshConfig := &ssh.ClientConfig{
			User: cfg.SSHUser,
			Auth: []ssh.AuthMethod{
				ssh.PublicKeys(signer),
			},
			// TODO: replace InsecureIgnoreHostKey with known_hosts verification to prevent MITM attacks
			HostKeyCallback: ssh.InsecureIgnoreHostKey(),
			Timeout:         15 * time.Second,
		}

		sshPort := cfg.SSHPort
		if sshPort == 0 {
			sshPort = 22
		}
		sshAddr := fmt.Sprintf("%s:%d", cfg.SSHHost, sshPort)
		log.Printf("[errodb] Connecting to SSH %s...\n", sshAddr)
		sshClient, err := ssh.Dial("tcp", sshAddr, sshConfig)
		if err != nil {
			return fmt.Errorf("failed to dial ssh: %w", err)
		}
		defer sshClient.Close()

		networkName := fmt.Sprintf("mysql+ssh+%s+%d", sshAddr, dialerCounter.Add(1))
		mysql.RegisterDialContext(networkName, func(ctx context.Context, addr string) (net.Conn, error) {
			return sshClient.Dial("tcp", addr)
		})
		defer mysql.DeregisterDialContext(networkName)

		dsn = fmt.Sprintf("%s:%s@%s(%s)/%s?parseTime=true",
			cfg.User, cfg.Password, networkName, mysqlAddr, cfg.DBName)
	} else {
		dsn = fmt.Sprintf("%s:%s@tcp(%s)/%s?parseTime=true",
			cfg.User, cfg.Password, mysqlAddr, cfg.DBName)
	}

	log.Printf("[errodb] Connecting to MySQL (%s)...\n", mysqlAddr)
	db, err := sql.Open("mysql", dsn)
	if err != nil {
		return fmt.Errorf("failed to open mysql: %w", err)
	}
	defer db.Close()

	pingCtx, pingCancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer pingCancel()
	if err := db.PingContext(pingCtx); err != nil {
		return fmt.Errorf("failed to ping mysql: %w", err)
	}

	return fn(db)
}

// FetchNewOnlineRounds fetches new completed rounds with round_end_clients > 0 after lastID.
func FetchNewOnlineRounds(cfg *DBConfig, lastID int) ([]OnlineRound, error) {
	var newRounds []OnlineRound
	err := WithMySQLConn(cfg, func(db *sql.DB) error {
		query := `
SELECT
    id,
    server_port,
    start_datetime,
    end_datetime,
    players
FROM (
    SELECT
        r.id,
        r.server_port,
        r.start_datetime,
        r.end_datetime,
        f.var_value AS players,
        ROW_NUMBER() OVER (PARTITION BY r.id ORDER BY f.id DESC) AS rn
    FROM erro_round r
    JOIN erro_feedback f ON r.id = f.round_id
    WHERE f.var_name = 'round_end_clients'
      AND r.start_datetime IS NOT NULL
      AND r.end_datetime IS NOT NULL
      AND r.start_datetime > '2000-01-01'
      AND r.end_datetime > '2000-01-01'
      AND f.var_value > 0
      AND r.id > ?
) t
WHERE rn = 1
ORDER BY id ASC;`

		log.Printf("[errodb] Fetching online rounds > %d...\n", lastID)
		queryCtx, queryCancel := context.WithTimeout(context.Background(), 2*time.Minute)
		defer queryCancel()

		rows, err := db.QueryContext(queryCtx, query, lastID)
		if err != nil {
			return fmt.Errorf("failed to execute online rounds query: %w", err)
		}
		defer rows.Close()

		for rows.Next() {
			var r OnlineRound
			var playersStr string
			var start, end sql.NullTime

			if err := rows.Scan(&r.ID, &r.ServerPort, &start, &end, &playersStr); err != nil {
				log.Printf("[errodb] Warning: failed to scan online round row: %v\n", err)
				continue
			}
			if !start.Valid || !end.Valid {
				continue
			}

			r.StartDatetime = start.Time
			r.EndDatetime = end.Time
			players, _ := strconv.Atoi(playersStr)
			r.Players = players

			if r.Players > 0 {
				newRounds = append(newRounds, r)
			}
		}

		if err := rows.Err(); err != nil {
			return fmt.Errorf("online rounds rows error: %w", err)
		}

		log.Printf("[errodb] Fetched %d new online rounds from DB.\n", len(newRounds))
		return nil
	})
	if err != nil {
		return nil, err
	}
	return newRounds, nil
}

// FetchYearDataFromMySQL pulls erro_round, erro_feedback, and erro_death rows for a given calendar year.
func FetchYearDataFromMySQL(cfg *DBConfig, year int) (*YearRawData, error) {
	fromStr := fmt.Sprintf("%04d-01-01 00:00:00", year)
	toStr := fmt.Sprintf("%04d-01-01 00:00:00", year+1)

	out := &YearRawData{
		Year:   year,
		Source: "mysql",
	}

	err := WithMySQLConn(cfg, func(db *sql.DB) error {
		ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
		defer cancel()

		// 1. erro_round
		roundQuery := `
SELECT
    id,
    NULLIF(CAST(initialize_datetime AS CHAR), '0000-00-00 00:00:00'),
    NULLIF(CAST(start_datetime AS CHAR), '0000-00-00 00:00:00'),
    NULLIF(CAST(end_datetime AS CHAR), '0000-00-00 00:00:00'),
    NULLIF(CAST(shutdown_datetime AS CHAR), '0000-00-00 00:00:00'),
    server_port,
    COALESCE(game_mode, ''),
    COALESCE(game_mode_result, ''),
    COALESCE(end_state, ''),
    COALESCE(map_name, '')
FROM erro_round
WHERE COALESCE(
          NULLIF(start_datetime, '0000-00-00 00:00:00'),
          NULLIF(initialize_datetime, '0000-00-00 00:00:00')
      ) >= ?
  AND COALESCE(
          NULLIF(start_datetime, '0000-00-00 00:00:00'),
          NULLIF(initialize_datetime, '0000-00-00 00:00:00')
      ) < ?
ORDER BY id ASC;`

		rRows, err := db.QueryContext(ctx, roundQuery, fromStr, toStr)
		if err != nil {
			return fmt.Errorf("erro_round query failed: %w", err)
		}
		for rRows.Next() {
			var row RoundRow
			var initS, startS, endS, shutS sql.NullString
			if err := rRows.Scan(
				&row.ID, &initS, &startS, &endS, &shutS,
				&row.ServerPort, &row.GameMode, &row.GameModeResult, &row.EndState, &row.MapName,
			); err != nil {
				continue
			}
			if initS.Valid {
				row.InitAt, row.HasInit = parseMySQLDateTime(initS.String)
			}
			if startS.Valid {
				row.StartAt, row.HasStart = parseMySQLDateTime(startS.String)
			}
			if endS.Valid {
				row.EndAt, row.HasEnd = parseMySQLDateTime(endS.String)
			}
			if shutS.Valid {
				row.ShutdownAt, row.HasShutdown = parseMySQLDateTime(shutS.String)
			}
			out.Rounds = append(out.Rounds, row)
		}
		rRows.Close()
		if err := rRows.Err(); err != nil {
			return fmt.Errorf("erro_round read failed: %w", err)
		}

		// 2. erro_feedback
		fbQuery := `
SELECT
    COALESCE(round_id, 0),
    CAST(time AS CHAR),
    var_name,
    COALESCE(var_value, 0),
    COALESCE(details, '')
FROM erro_feedback
WHERE time >= ?
  AND time < ?
  AND var_name NOT LIKE '%_objective'
  AND var_name NOT LIKE '%_success'
  AND var_name NOT IN ('server_ip', 'round_start', 'round_end', 'game_mode')
ORDER BY id ASC;`

		fRows, err := db.QueryContext(ctx, fbQuery, fromStr, toStr)
		if err != nil {
			return fmt.Errorf("erro_feedback query failed: %w", err)
		}
		for fRows.Next() {
			var row FeedbackRow
			var timeS sql.NullString
			if err := fRows.Scan(&row.RoundID, &timeS, &row.VarName, &row.VarValue, &row.Details); err != nil {
				continue
			}
			if timeS.Valid {
				row.Time, _ = parseMySQLDateTime(timeS.String)
			}
			out.Feedback = append(out.Feedback, row)
		}
		fRows.Close()
		if err := fRows.Err(); err != nil {
			return fmt.Errorf("erro_feedback read failed: %w", err)
		}

		// 3. erro_death
		deathQuery := `
SELECT
    CAST(tod AS CHAR),
    COALESCE(pod, ''),
    COALESCE(coord, ''),
    COALESCE(job, ''),
    COALESCE(special, ''),
    COALESCE(name, ''),
    COALESCE(laname, ''),
    bruteloss,
    brainloss,
    fireloss,
    oxyloss
FROM erro_death
WHERE tod >= ?
  AND tod < ?
ORDER BY id ASC;`

		dRows, err := db.QueryContext(ctx, deathQuery, fromStr, toStr)
		if err != nil {
			return fmt.Errorf("erro_death query failed: %w", err)
		}
		for dRows.Next() {
			var row DeathRow
			var todS sql.NullString
			if err := dRows.Scan(
				&todS, &row.Pod, &row.Coord, &row.Job, &row.Special,
				&row.Name, &row.Laname, &row.Brute, &row.Brain, &row.Fire, &row.Oxy,
			); err != nil {
				continue
			}
			if todS.Valid {
				row.Tod, _ = parseMySQLDateTime(todS.String)
			}
			out.Deaths = append(out.Deaths, row)
		}
		dRows.Close()
		if err := dRows.Err(); err != nil {
			return fmt.Errorf("erro_death read failed: %w", err)
		}

		out.Community = fetchCommunity(ctx, db, year)

		log.Printf("[errodb] Fetched year %d from MySQL: %d rounds, %d feedback, %d deaths\n",
			year, len(out.Rounds), len(out.Feedback), len(out.Deaths))
		return nil
	})
	if err != nil {
		return nil, err
	}
	return out, nil
}
