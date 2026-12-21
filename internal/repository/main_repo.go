package repository

import (
	"context"
	"fmt"
	"log"
	"os"
	"strings"
	"sync"
	"time"

	"gorm.io/driver/postgres"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
	"gorm.io/gorm/schema"
	"ssstatistics/internal/config"
	d "ssstatistics/internal/domain"
	"ssstatistics/internal/service/stats"
)

// Raw().Scan() can pass expanded SQL to Trace even with ParameterizedQueries.
// Keep durations and row counts, never pass the statement to the log writer.
type queryTimingLogger struct{ logger.Interface }

func (l queryTimingLogger) Trace(ctx context.Context, start time.Time, query func() (string, int64), err error) {
	l.Interface.Trace(ctx, start, func() (string, int64) {
		_, rows := query()
		return "[SQL omitted]", rows
	}, err)
}

var Database *gorm.DB

type autoMigrateMode int

const (
	autoMigrateAuto autoMigrateMode = iota
	autoMigrateSkip
	autoMigrateForce
)

func parseAutoMigrateMode(raw string) autoMigrateMode {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "", "auto":
		return autoMigrateAuto
	case "false", "0", "off", "skip", "no":
		return autoMigrateSkip
	case "force", "true", "1", "yes":
		return autoMigrateForce
	default:
		log.Printf("[db] Unknown DB_AUTO_MIGRATE=%q, defaulting to auto\n", raw)
		return autoMigrateAuto
	}
}

func formatPGDSNValue(v string) string {
	escaped := strings.ReplaceAll(v, `\`, `\\`)
	escaped = strings.ReplaceAll(escaped, `'`, `\'`)
	return "'" + escaped + "'"
}

func buildPostgresDSN(host, user, password, dbname, port, sslmode string) string {
	if strings.TrimSpace(sslmode) == "" {
		sslmode = "disable"
	}
	return fmt.Sprintf(
		"host=%s user=%s password=%s dbname=%s port=%s sslmode=%s connect_timeout=10",
		formatPGDSNValue(host),
		formatPGDSNValue(user),
		formatPGDSNValue(password),
		formatPGDSNValue(dbname),
		formatPGDSNValue(port),
		formatPGDSNValue(sslmode),
	)
}

func CreateConnection() {
	var host, user, password, dbname, port, source string

	if _, exists := os.LookupEnv("POSTGRES_HOST"); exists {
		host = os.Getenv("POSTGRES_HOST")
		user = os.Getenv("POSTGRES_USER")
		password = os.Getenv("POSTGRES_PASSWORD")
		dbname = os.Getenv("POSTGRES_DB")
		port = os.Getenv("POSTGRES_PORT")
		source = "env"
	} else {
		c := &config.Config.DatabaseConfig
		host = c.Host
		user = c.User
		password = c.Password
		dbname = c.Dbname
		port = c.Port
		source = "config.yaml"
	}

	if strings.TrimSpace(host) == "" || strings.TrimSpace(dbname) == "" {
		panic("Database configuration not created!!!")
	}

	sslmode := os.Getenv("POSTGRES_SSLMODE")
	dsn := buildPostgresDSN(host, user, password, dbname, port, sslmode)
	log.Printf("[db] Connecting to PostgreSQL %s:%s/%s (user=%s, source=%s)\n", host, port, dbname, user, source)

	var err error
	Database, err = gorm.Open(
		postgres.Open(dsn),
		&gorm.Config{
			// Background dossier queries contain private character lists.
			Logger: queryTimingLogger{logger.New(log.Default(), logger.Config{
				SlowThreshold:        200 * time.Millisecond,
				LogLevel:             logger.Warn,
				ParameterizedQueries: true,
			})},
			DisableForeignKeyConstraintWhenMigrating: true,
			PrepareStmt:                              false,
		})
	if err != nil {
		panic(fmt.Errorf("failed to connect to PostgreSQL %s:%s/%s: %w", host, port, dbname, err))
	}

	if sqlDB, err := Database.DB(); err == nil {
		sqlDB.SetMaxOpenConns(25)
		sqlDB.SetMaxIdleConns(10)
		sqlDB.SetConnMaxLifetime(30 * time.Minute)
		sqlDB.SetConnMaxIdleTime(5 * time.Minute)
	}

	AutoMigrate()
}

type schemaSnapshot struct {
	tables   map[string]struct{}
	columns  map[string]string // "table.column" -> format_type
	indexes  map[string]bool   // indexname -> indisvalid
	matviews map[string]struct{}
	hasTrgm  bool
}

func newEmptySchemaSnapshot() *schemaSnapshot {
	return &schemaSnapshot{
		tables:   make(map[string]struct{}),
		columns:  make(map[string]string),
		indexes:  make(map[string]bool),
		matviews: make(map[string]struct{}),
	}
}

func loadSchemaSnapshot(db *gorm.DB) (*schemaSnapshot, error) {
	type snapshotRow struct {
		Kind   string `gorm:"column:kind"`
		Obj    string `gorm:"column:obj"`
		Sub    string `gorm:"column:sub"`
		Detail string `gorm:"column:detail"`
	}

	var rows []snapshotRow
	err := db.Raw(`
		SELECT 'column' AS kind, c.relname AS obj, a.attname AS sub, format_type(a.atttypid, a.atttypmod) AS detail
		FROM pg_class c
		JOIN pg_namespace n ON n.oid = c.relnamespace
		JOIN pg_attribute a ON a.attrelid = c.oid
		WHERE n.nspname = current_schema()
		  AND c.relkind = 'r'
		  AND a.attnum > 0
		  AND NOT a.attisdropped
		UNION ALL
		SELECT 'index' AS kind, i.relname AS obj, '' AS sub, CASE WHEN ix.indisvalid THEN 'valid' ELSE 'invalid' END AS detail
		FROM pg_index ix
		JOIN pg_class i ON i.oid = ix.indexrelid
		JOIN pg_namespace n ON n.oid = i.relnamespace
		WHERE n.nspname = current_schema()
		UNION ALL
		SELECT 'matview' AS kind, c.relname AS obj, '' AS sub, '' AS detail
		FROM pg_class c
		JOIN pg_namespace n ON n.oid = c.relnamespace
		WHERE n.nspname = current_schema()
		  AND c.relkind = 'm'
		UNION ALL
		SELECT 'extension' AS kind, extname AS obj, '' AS sub, '' AS detail
		FROM pg_extension
		WHERE extname = 'pg_trgm'
	`).Scan(&rows).Error
	if err != nil {
		return nil, err
	}

	snap := newEmptySchemaSnapshot()
	for _, row := range rows {
		switch row.Kind {
		case "column":
			snap.tables[row.Obj] = struct{}{}
			snap.columns[row.Obj+"."+row.Sub] = row.Detail
		case "index":
			snap.indexes[row.Obj] = row.Detail == "valid"
		case "matview":
			snap.matviews[row.Obj] = struct{}{}
		case "extension":
			if row.Obj == "pg_trgm" {
				snap.hasTrgm = true
			}
		}
	}
	return snap, nil
}

type wrappedIndexDef struct {
	name string
	sql  string
}

var wrappedIndexDefs = []wrappedIndexDef{
	{
		name: "idx_wrapped_roots_date",
		sql:  `CREATE INDEX CONCURRENTLY IF NOT EXISTS idx_wrapped_roots_date ON roots (date);`,
	},
	{
		name: "idx_wrapped_roles_mind_ckey",
		sql:  `CREATE INDEX CONCURRENTLY IF NOT EXISTS idx_wrapped_roles_mind_ckey ON roles (mind_ckey);`,
	},
	{
		name: "idx_wrapped_manifest_name_lower",
		sql:  `CREATE INDEX CONCURRENTLY IF NOT EXISTS idx_wrapped_manifest_name_lower ON manifest_entries (lower(name));`,
	},
	{
		name: "idx_wrapped_deaths_mind_name_lower",
		sql:  `CREATE INDEX CONCURRENTLY IF NOT EXISTS idx_wrapped_deaths_mind_name_lower ON deaths (lower(mind_name));`,
	},
	{
		name: "idx_wrapped_deaths_attacker_lower",
		sql:  `CREATE INDEX CONCURRENTLY IF NOT EXISTS idx_wrapped_deaths_attacker_lower ON deaths (lower(last_attacker_name));`,
	},
	{
		name: "idx_wrapped_leave_name_lower",
		sql:  `CREATE INDEX CONCURRENTLY IF NOT EXISTS idx_wrapped_leave_name_lower ON leave_stats (lower(name));`,
	},
	{
		name: "idx_wrapped_role_obj_target_lower",
		sql:  `CREATE INDEX CONCURRENTLY IF NOT EXISTS idx_wrapped_role_obj_target_lower ON role_objectives (lower(target_name));`,
	},
	{
		name: "idx_wrapped_achievements_key_norm",
		sql:  `CREATE INDEX CONCURRENTLY IF NOT EXISTS idx_wrapped_achievements_key_norm ON achievements (regexp_replace(lower(key), '[^a-z0-9]', '', 'g'));`,
	},
	{
		name: "idx_wrapped_medals_key_norm",
		sql:  `CREATE INDEX CONCURRENTLY IF NOT EXISTS idx_wrapped_medals_key_norm ON medals (regexp_replace(lower(key), '[^a-z0-9]', '', 'g'));`,
	},
	{
		name: "idx_wrapped_scores_richkey_norm",
		sql:  `CREATE INDEX CONCURRENTLY IF NOT EXISTS idx_wrapped_scores_richkey_norm ON scores (regexp_replace(lower(richestkey), '[^a-z0-9]', '', 'g'));`,
	},
	{
		name: "idx_wrapped_scores_dmgkey_norm",
		sql:  `CREATE INDEX CONCURRENTLY IF NOT EXISTS idx_wrapped_scores_dmgkey_norm ON scores (regexp_replace(lower(dmgestkey), '[^a-z0-9]', '', 'g'));`,
	},
	{
		name: "idx_wrapped_comm_logs_author_lower",
		sql:  `CREATE INDEX CONCURRENTLY IF NOT EXISTS idx_wrapped_comm_logs_author_lower ON communication_logs (lower(author));`,
	},
	{
		name: "idx_wrapped_comm_logs_root_type_author",
		sql:  `CREATE INDEX CONCURRENTLY IF NOT EXISTS idx_wrapped_comm_logs_root_type_author ON communication_logs (root_id, type) INCLUDE (author);`,
	},
	{
		name: "idx_wrapped_scores_root_id_desc",
		sql:  `CREATE INDEX CONCURRENTLY IF NOT EXISTS idx_wrapped_scores_root_id_desc ON scores (root_id, id DESC);`,
	},
	{
		name: "idx_wrapped_manifest_name_lower_root_desc",
		sql:  `CREATE INDEX CONCURRENTLY IF NOT EXISTS idx_wrapped_manifest_name_lower_root_desc ON manifest_entries (lower(name), root_id DESC);`,
	},
	{
		name: "idx_wrapped_roles_mind_name_lower",
		sql:  `CREATE INDEX CONCURRENTLY IF NOT EXISTS idx_wrapped_roles_mind_name_lower ON roles (lower(mind_name));`,
	},
	{
		name: "idx_wrapped_manifest_name_trgm",
		sql:  `CREATE INDEX CONCURRENTLY IF NOT EXISTS idx_wrapped_manifest_name_trgm ON manifest_entries USING gin (lower(name) gin_trgm_ops);`,
	},
	{
		name: "idx_wrapped_roles_mind_ckey_trgm",
		sql:  `CREATE INDEX CONCURRENTLY IF NOT EXISTS idx_wrapped_roles_mind_ckey_trgm ON roles USING gin (mind_ckey gin_trgm_ops);`,
	},
	{
		name: "idx_wrapped_players_ckey_trgm",
		sql:  `CREATE INDEX CONCURRENTLY IF NOT EXISTS idx_wrapped_players_ckey_trgm ON players USING gin (ckey gin_trgm_ops);`,
	},
}

var viewDependentTables = map[string]struct{}{
	"roots":              {},
	"factions":           {},
	"roles":              {},
	"leave_stats":        {},
	"faction_objectives": {},
	"role_objectives":    {},
}

type legacyColumnExpectation struct {
	column       string
	allowedTypes []string
}

var legacyTableColumnExpectations = map[string][]legacyColumnExpectation{
	"scores": {
		{column: "richestname", allowedTypes: []string{"text"}},
		{column: "richestjob", allowedTypes: []string{"text"}},
		{column: "richestkey", allowedTypes: []string{"text"}},
		{column: "richestcash", allowedTypes: []string{"numeric", "double precision"}},
		{column: "dmgestname", allowedTypes: []string{"text"}},
		{column: "dmgestjob", allowedTypes: []string{"text"}},
		{column: "dmgestkey", allowedTypes: []string{"text"}},
	},
	"communication_logs": {
		{column: "title", allowedTypes: []string{"text"}},
	},
	"deaths": {
		{column: "time_of_death", allowedTypes: []string{"character varying(128)"}},
	},
}

type wrappedIndexAction struct {
	def              wrappedIndexDef
	dropInvalidFirst bool
}

type schemaPlan struct {
	modelsToMigrate        []any
	legacyColumnMigrations []d.MyMigrator
	needsViewDrop          bool
	needPgTrgm             bool
	needFactionsView       bool
	needRolesView          bool
	wrappedIndexesToCreate []wrappedIndexAction
}

func (p *schemaPlan) isEmpty() bool {
	return len(p.modelsToMigrate) == 0 &&
		len(p.legacyColumnMigrations) == 0 &&
		!p.needsViewDrop &&
		!p.needPgTrgm &&
		!p.needFactionsView &&
		!p.needRolesView &&
		len(p.wrappedIndexesToCreate) == 0
}

func hasAllowedType(actual string, allowed []string) bool {
	for _, a := range allowed {
		if actual == a {
			return true
		}
	}
	return false
}

func planSchemaMigration(namer schema.Namer, models []any, snap *schemaSnapshot) (*schemaPlan, error) {
	if namer == nil {
		namer = schema.NamingStrategy{IdentifierMaxLength: 63}
	}
	plan := &schemaPlan{}
	cache := &sync.Map{}

	for _, model := range models {
		sch, err := schema.Parse(model, cache, namer)
		if err != nil {
			return nil, fmt.Errorf("failed to parse model %T: %w", model, err)
		}

		table := sch.Table
		_, tableExists := snap.tables[table]
		modelNeedsMigrate := !tableExists

		if tableExists {
			for _, dbName := range sch.DBNames {
				field := sch.FieldsByDBName[dbName]
				if field != nil && field.IgnoreMigration {
					continue
				}
				if _, ok := snap.columns[table+"."+dbName]; !ok {
					modelNeedsMigrate = true
					break
				}
			}
			if !modelNeedsMigrate {
				for _, idx := range sch.ParseIndexes() {
					valid, exists := snap.indexes[idx.Name]
					if !exists || !valid {
						modelNeedsMigrate = true
						break
					}
				}
			}
		}

		if modelNeedsMigrate {
			plan.modelsToMigrate = append(plan.modelsToMigrate, model)
		}

		if migrator, ok := model.(d.MyMigrator); ok && tableExists {
			if expectations, hasExp := legacyTableColumnExpectations[table]; hasExp {
				needsLegacy := false
				for _, exp := range expectations {
					if actualType, colExists := snap.columns[table+"."+exp.column]; colExists && !hasAllowedType(actualType, exp.allowedTypes) {
						needsLegacy = true
						break
					}
				}
				if needsLegacy {
					plan.legacyColumnMigrations = append(plan.legacyColumnMigrations, migrator)
					if _, isViewDep := viewDependentTables[table]; isViewDep {
						plan.needsViewDrop = true
					}
				}
			}
		}
	}

	plan.needPgTrgm = !snap.hasTrgm
	if _, ok := snap.matviews["factions_statistics"]; !ok {
		plan.needFactionsView = true
	}
	if _, ok := snap.matviews["roles_statistics"]; !ok {
		plan.needRolesView = true
	}

	for _, def := range wrappedIndexDefs {
		valid, exists := snap.indexes[def.name]
		if !exists || !valid {
			plan.wrappedIndexesToCreate = append(plan.wrappedIndexesToCreate, wrappedIndexAction{
				def:              def,
				dropInvalidFirst: exists && !valid,
			})
		}
	}

	return plan, nil
}

func AutoMigrate() {
	mode := parseAutoMigrateMode(os.Getenv("DB_AUTO_MIGRATE"))
	if mode == autoMigrateSkip {
		log.Println("[db] AutoMigrate skipped (DB_AUTO_MIGRATE)")
		return
	}

	start := time.Now()
	migrateDB := Database.Session(&gorm.Session{
		PrepareStmt:            false,
		SkipDefaultTransaction: true,
	})

	if mode == autoMigrateForce {
		log.Println("[db] Running forced AutoMigrate (DB_AUTO_MIGRATE=force)")
		dropViews(migrateDB)
		if err := migrateDB.AutoMigrate(d.Models...); err != nil {
			log.Printf("[db] AutoMigrate error: %v\n", err)
		}
		for _, model := range d.Models {
			if migrator, ok := model.(d.MyMigrator); ok {
				migrator.ColumnsMigration(migrateDB)
			}
		}
		if err := migrateDB.Exec(`CREATE EXTENSION IF NOT EXISTS pg_trgm;`).Error; err != nil {
			log.Printf("[db] CREATE EXTENSION pg_trgm failed: %v\n", err)
		}
		createViews(migrateDB)
		actions := make([]wrappedIndexAction, 0, len(wrappedIndexDefs))
		for _, def := range wrappedIndexDefs {
			actions = append(actions, wrappedIndexAction{def: def})
		}
		ensureWrappedIndexes(migrateDB, actions)
		log.Printf("[db] Forced AutoMigrate finished in %s\n", time.Since(start).Round(time.Millisecond))
		return
	}

	snap, err := loadSchemaSnapshot(migrateDB)
	if err != nil {
		log.Printf("[db] Failed to inspect schema snapshot (skipping AutoMigrate to avoid destructive DDL): %v\n", err)
		return
	}

	plan, err := planSchemaMigration(Database.NamingStrategy, d.Models, snap)
	if err != nil {
		log.Printf("[db] Failed to plan schema migration: %v\n", err)
		return
	}

	if plan.isEmpty() {
		log.Printf("[db] Schema is up to date (checked in %s)\n", time.Since(start).Round(time.Millisecond))
		return
	}

	missingViews := 0
	if plan.needFactionsView {
		missingViews++
	}
	if plan.needRolesView {
		missingViews++
	}
	log.Printf("[db] Applying incremental schema updates: models=%d legacyCols=%d pgTrgm=%v views=%d wrappedIndexes=%d\n",
		len(plan.modelsToMigrate), len(plan.legacyColumnMigrations), plan.needPgTrgm, missingViews, len(plan.wrappedIndexesToCreate))

	if plan.needsViewDrop {
		dropViews(migrateDB)
		plan.needFactionsView = true
		plan.needRolesView = true
	}

	if len(plan.modelsToMigrate) > 0 {
		if err := migrateDB.AutoMigrate(plan.modelsToMigrate...); err != nil {
			log.Printf("[db] AutoMigrate error: %v\n", err)
		}
	}

	for _, migrator := range plan.legacyColumnMigrations {
		migrator.ColumnsMigration(migrateDB)
	}

	if plan.needPgTrgm {
		if err := migrateDB.Exec(`CREATE EXTENSION IF NOT EXISTS pg_trgm;`).Error; err != nil {
			log.Printf("[db] CREATE EXTENSION pg_trgm failed: %v\n", err)
		}
	}

	if plan.needFactionsView {
		createFactionsView(migrateDB)
	}
	if plan.needRolesView {
		createRolesView(migrateDB)
	}

	if len(plan.wrappedIndexesToCreate) > 0 {
		ensureWrappedIndexes(migrateDB, plan.wrappedIndexesToCreate)
	}

	log.Printf("[db] Incremental AutoMigrate finished in %s\n", time.Since(start).Round(time.Millisecond))
}

func ensureWrappedIndexes(db *gorm.DB, actions []wrappedIndexAction) {
	for _, action := range actions {
		if action.dropInvalidFirst {
			log.Printf("[db] Dropping invalid index %s before recreating\n", action.def.name)
			if err := db.Exec(`DROP INDEX CONCURRENTLY IF EXISTS ` + action.def.name + `;`).Error; err != nil {
				log.Printf("[db] Failed to drop invalid index %s: %v\n", action.def.name, err)
			}
		}
		if err := db.Exec(action.def.sql).Error; err != nil {
			log.Printf("[db] Failed to create index %s: %v\n", action.def.name, err)
		}
	}
}

func dropViews(db *gorm.DB) {
	// Спасибо gorm
	// который пытается мигрировать каюку-то хуйню чисто по приколу
	db.Exec(`drop materialized view if exists factions_statistics;`)
	db.Exec(`drop materialized view if exists roles_statistics;`)
}

func createViews(db *gorm.DB) {
	createFactionsView(db)
	createRolesView(db)
}

func createFactionsView(db *gorm.DB) {
	// Спасибо gorm
	// он не может создать вьюху, если я передаю в Exec параметр-лист. Он его куда-то отсылает
	// и постгресс ругается с "определять материализованные представления со связанными параметрами нельзя"
	// так что костыль через fmt.Sprintf()
	if err := db.Exec(fmt.Sprintf(`
CREATE MATERIALIZED VIEW IF NOT EXISTS factions_statistics AS
	SELECT factions.faction_name,
		   (select (select sum(a.leaves)
					from (SELECT distinct on (leave_stats.id) CASE
								  WHEN leave_time = ''
									  THEN 0
								  WHEN leave_type = 'Cryopod' AND split_part(leave_time, ':', 2)::int < 15
									  THEN 0
								  WHEN split_part(leave_time, ':', 2)::int > 5 AND split_part(leave_time, ':', 2)::int < 30
									  THEN 1
								  WHEN leave_type = 'Cryopod' AND split_part(leave_time, ':', 2)::int < 45
									  THEN 1
								  END AS leaves
						  FROM leave_stats
						  JOIN roots aaa on aaa.round_id = leave_stats.root_id
						  JOIN factions bbb on bbb.root_id = aaa.round_id
						  WHERE bbb.faction_name = factions.faction_name
							AND assigned_role IN %s
							AND leave_stats.name NOT LIKE 'maintenance drone%%') as a))::real / COUNT(factions.id)                                                          AS avg_leavers,
		   COUNT(factions.id)                                                                                                                                              AS count,
		   SUM(victory)                                                                                                                                                    AS wins,
		   SUM(victory)::real * 100 / COUNT(factions.id)::real                                                                                                                   AS winrate,
		   SUM((SELECT count(1) FROM roles where roles.owner_id = factions.id))                                                     AS members_count,
		   SUM((SELECT count(1) FROM faction_objectives fo1 where fo1.owner_id = factions.id))                                      AS total_objectives,
		   SUM((SELECT count(1) FROM faction_objectives fo1 where fo1.owner_id = factions.id and fo1.completed in ('SUCCESS', 'УСПЕХ')))        AS completed_objectives,
		   SUM((SELECT count(1) FROM faction_objectives fo1 where fo1.owner_id = factions.id and fo1.completed in ('SUCCESS', 'УСПЕХ')))::real * 100 /
				GREATEST(SUM((SELECT count(1) FROM faction_objectives fo1 where fo1.owner_id = factions.id)) ::real, 1)             AS winrate_objectives
	
			FROM factions
			group by factions.faction_name;
	`, stats.CompiledStationPositionsForSQLList)).Error; err != nil {
		log.Printf("[db] Failed to create factions_statistics view: %v\n", err)
	}
}

func createRolesView(db *gorm.DB) {
	if err := db.Exec(`
	CREATE MATERIALIZED VIEW IF NOT EXISTS roles_statistics AS
		select roles.role_name,
			   COUNT(1)                                                                                                  AS count,
			   SUM(roles.victory)                                                                                        AS wins,
			   SUM(roles.victory)::real * 100 / COUNT(1)::real                                                           AS winrate,
			   SUM((SELECT count(1)
					FROM role_objectives
					WHERE roles.id = role_objectives.owner_id))                                                          AS total_objectives,
			   SUM((SELECT count(1)
					FROM role_objectives
					WHERE roles.id = role_objectives.owner_id
					  AND completed in ('SUCCESS', 'УСПЕХ')))                                                                        AS completed_objectives,
			   SUM((SELECT count(1)
					FROM role_objectives
					WHERE roles.id = role_objectives.owner_id
					  AND completed in ('SUCCESS', 'УСПЕХ')))::real * 100 /
			   GREATEST(SUM((SELECT count(1) FROM role_objectives WHERE roles.id = role_objectives.owner_id)) ::real,
						1)                                                                                               AS winrate_objectives
		
		from roles
		group by roles.role_name;
	`).Error; err != nil {
		log.Printf("[db] Failed to create roles_statistics view: %v\n", err)
	}
}

func RefreshMaterializedViews() []string {
	Database.Exec(`refresh materialized view factions_statistics;`)
	Database.Exec(`refresh materialized view roles_statistics;`)
	return []string{
		"Materialized views updated!",
	}
}

func Save(v any) {
	Database.Save(v)
}

func PreloadSelect(args ...string) func(*gorm.DB) *gorm.DB {
	return func(tx *gorm.DB) *gorm.DB {
		return tx.Select(args)
	}
}
