package repository

import (
	"context"
	"log"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"gopkg.in/yaml.v3"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
	"gorm.io/gorm/schema"
	d "ssstatistics/internal/domain"
)

func TestBuildPostgresDSN(t *testing.T) {
	dsn := buildPostgresDSN("127.0.0.1", "pg_user", `p@ss 'with' \slash`, "ssstatistics", "5432", "")
	if !strings.Contains(dsn, "connect_timeout=10") {
		t.Fatalf("expected connect_timeout=10 in DSN, got: %s", dsn)
	}
	if !strings.Contains(dsn, "sslmode='disable'") {
		t.Fatalf("expected default sslmode='disable' in DSN, got: %s", dsn)
	}

	cfg, err := pgx.ParseConfig(dsn)
	if err != nil {
		t.Fatalf("pgx.ParseConfig failed: %v", err)
	}
	if cfg.Host != "127.0.0.1" || cfg.Port != 5432 || cfg.User != "pg_user" || cfg.Database != "ssstatistics" {
		t.Fatalf("unexpected parsed config: host=%s port=%d user=%s db=%s", cfg.Host, cfg.Port, cfg.User, cfg.Database)
	}
	if cfg.Password != `p@ss 'with' \slash` {
		t.Fatalf("password round-trip mismatch: got %q", cfg.Password)
	}
	if cfg.ConnectTimeout != 10*time.Second {
		t.Fatalf("expected 10s connect timeout, got %v", cfg.ConnectTimeout)
	}

	dsnSSL := buildPostgresDSN("db.internal", "u", "p", "db", "5432", "require")
	if !strings.Contains(dsnSSL, "sslmode='require'") {
		t.Fatalf("expected sslmode='require' in DSN, got: %s", dsnSSL)
	}
}

func TestParseAutoMigrateMode(t *testing.T) {
	cases := []struct {
		raw  string
		want autoMigrateMode
	}{
		{"", autoMigrateAuto},
		{"auto", autoMigrateAuto},
		{"  AUTO  ", autoMigrateAuto},
		{"false", autoMigrateSkip},
		{"FALSE", autoMigrateSkip},
		{"0", autoMigrateSkip},
		{"off", autoMigrateSkip},
		{"skip", autoMigrateSkip},
		{"no", autoMigrateSkip},
		{"force", autoMigrateForce},
		{"FORCE", autoMigrateForce},
		{"true", autoMigrateForce},
		{"1", autoMigrateForce},
		{"yes", autoMigrateForce},
		{"something-else", autoMigrateAuto},
	}

	for _, tc := range cases {
		if got := parseAutoMigrateMode(tc.raw); got != tc.want {
			t.Errorf("parseAutoMigrateMode(%q) = %v, want %v", tc.raw, got, tc.want)
		}
	}
}

func buildCompleteSnapshotForModels(t *testing.T, namer schema.Namer, models []any) *schemaSnapshot {
	t.Helper()
	snap := newEmptySchemaSnapshot()
	cache := &sync.Map{}

	for _, model := range models {
		sch, err := schema.Parse(model, cache, namer)
		if err != nil {
			t.Fatalf("schema.Parse(%T) failed: %v", model, err)
		}
		snap.tables[sch.Table] = struct{}{}
		for _, dbName := range sch.DBNames {
			field := sch.FieldsByDBName[dbName]
			if field != nil && field.IgnoreMigration {
				continue
			}
			snap.columns[sch.Table+"."+dbName] = "text"
		}
		for _, idx := range sch.ParseIndexes() {
			snap.indexes[idx.Name] = true
		}
	}

	// Set expected legacy column format_types
	snap.columns["scores.richestcash"] = "numeric"
	snap.columns["deaths.time_of_death"] = "character varying(128)"

	snap.hasTrgm = true
	snap.matviews["factions_statistics"] = struct{}{}
	snap.matviews["roles_statistics"] = struct{}{}
	for _, def := range wrappedIndexDefs {
		snap.indexes[def.name] = true
	}
	return snap
}

func TestPlanSchemaMigration(t *testing.T) {
	namer := schema.NamingStrategy{IdentifierMaxLength: 63}

	t.Run("empty snapshot requires full creation without view drop", func(t *testing.T) {
		plan, err := planSchemaMigration(namer, d.Models, newEmptySchemaSnapshot())
		if err != nil {
			t.Fatalf("planSchemaMigration failed: %v", err)
		}
		if len(plan.modelsToMigrate) != len(d.Models) {
			t.Fatalf("expected %d models, got %d", len(d.Models), len(plan.modelsToMigrate))
		}
		if !plan.needPgTrgm || !plan.needFactionsView || !plan.needRolesView {
			t.Fatalf("expected pg_trgm and both matviews to be needed")
		}
		if len(plan.wrappedIndexesToCreate) != len(wrappedIndexDefs) {
			t.Fatalf("expected %d wrapped indexes, got %d", len(wrappedIndexDefs), len(plan.wrappedIndexesToCreate))
		}
		if plan.needsViewDrop {
			t.Fatalf("empty DB should not require dropping views")
		}
		if len(plan.legacyColumnMigrations) != 0 {
			t.Fatalf("empty DB should not queue legacy column migrations")
		}
	})

	t.Run("complete snapshot is a no-op", func(t *testing.T) {
		snap := buildCompleteSnapshotForModels(t, namer, d.Models)
		plan, err := planSchemaMigration(namer, d.Models, snap)
		if err != nil {
			t.Fatalf("planSchemaMigration failed: %v", err)
		}
		if !plan.isEmpty() {
			t.Fatalf("expected empty plan, got models=%d legacy=%d trgm=%v fview=%v rview=%v widx=%d",
				len(plan.modelsToMigrate), len(plan.legacyColumnMigrations), plan.needPgTrgm,
				plan.needFactionsView, plan.needRolesView, len(plan.wrappedIndexesToCreate))
		}
	})

	t.Run("missing one column only migrates that model", func(t *testing.T) {
		snap := buildCompleteSnapshotForModels(t, namer, d.Models)
		delete(snap.columns, "roots.completion_html")

		plan, err := planSchemaMigration(namer, d.Models, snap)
		if err != nil {
			t.Fatalf("planSchemaMigration failed: %v", err)
		}
		if len(plan.modelsToMigrate) != 1 {
			t.Fatalf("expected 1 model to migrate, got %d", len(plan.modelsToMigrate))
		}
		if _, ok := plan.modelsToMigrate[0].(*d.Root); !ok {
			t.Fatalf("expected *domain.Root, got %T", plan.modelsToMigrate[0])
		}
		if plan.needFactionsView || plan.needRolesView || len(plan.wrappedIndexesToCreate) != 0 {
			t.Fatalf("unexpected extra migration work")
		}
	})

	t.Run("missing one wrapped index only creates that index", func(t *testing.T) {
		snap := buildCompleteSnapshotForModels(t, namer, d.Models)
		delete(snap.indexes, "idx_wrapped_roots_date")

		plan, err := planSchemaMigration(namer, d.Models, snap)
		if err != nil {
			t.Fatalf("planSchemaMigration failed: %v", err)
		}
		if len(plan.modelsToMigrate) != 0 || plan.needFactionsView || plan.needRolesView {
			t.Fatalf("expected only wrapped index creation")
		}
		if len(plan.wrappedIndexesToCreate) != 1 || plan.wrappedIndexesToCreate[0].def.name != "idx_wrapped_roots_date" {
			t.Fatalf("unexpected wrapped indexes plan: %+v", plan.wrappedIndexesToCreate)
		}
		if plan.wrappedIndexesToCreate[0].dropInvalidFirst {
			t.Fatalf("missing index should not set dropInvalidFirst")
		}
	})

	t.Run("invalid wrapped index sets dropInvalidFirst", func(t *testing.T) {
		snap := buildCompleteSnapshotForModels(t, namer, d.Models)
		snap.indexes["idx_wrapped_deaths_mind_name_lower"] = false

		plan, err := planSchemaMigration(namer, d.Models, snap)
		if err != nil {
			t.Fatalf("planSchemaMigration failed: %v", err)
		}
		if len(plan.wrappedIndexesToCreate) != 1 {
			t.Fatalf("expected 1 wrapped index, got %d", len(plan.wrappedIndexesToCreate))
		}
		if !plan.wrappedIndexesToCreate[0].dropInvalidFirst {
			t.Fatalf("expected dropInvalidFirst=true for invalid index")
		}
	})

	t.Run("legacy deaths.time_of_death triggers only Deaths legacy migration", func(t *testing.T) {
		snap := buildCompleteSnapshotForModels(t, namer, d.Models)
		snap.columns["deaths.time_of_death"] = "character varying(64)"

		plan, err := planSchemaMigration(namer, d.Models, snap)
		if err != nil {
			t.Fatalf("planSchemaMigration failed: %v", err)
		}
		if len(plan.legacyColumnMigrations) != 1 {
			t.Fatalf("expected 1 legacy migration, got %d", len(plan.legacyColumnMigrations))
		}
		if _, ok := plan.legacyColumnMigrations[0].(*d.Deaths); !ok {
			t.Fatalf("expected *domain.Deaths, got %T", plan.legacyColumnMigrations[0])
		}
		if plan.needsViewDrop {
			t.Fatalf("deaths is not referenced by materialized views, should not drop views")
		}
	})

	t.Run("missing factions_statistics only recreates that view", func(t *testing.T) {
		snap := buildCompleteSnapshotForModels(t, namer, d.Models)
		delete(snap.matviews, "factions_statistics")

		plan, err := planSchemaMigration(namer, d.Models, snap)
		if err != nil {
			t.Fatalf("planSchemaMigration failed: %v", err)
		}
		if !plan.needFactionsView || plan.needRolesView {
			t.Fatalf("expected only factions_statistics view to be needed, got factions=%v roles=%v",
				plan.needFactionsView, plan.needRolesView)
		}
	})
}

func TestSchemaSnapshotReadOnlyIntegration(t *testing.T) {
	var host, user, password, dbname, port string
	if h, exists := os.LookupEnv("POSTGRES_HOST"); exists && strings.TrimSpace(h) != "" {
		getEnv := func(k, def string) string {
			if v, ok := os.LookupEnv(k); ok && v != "" {
				return v
			}
			return def
		}
		host = h
		user = getEnv("POSTGRES_USER", "postgres")
		password = getEnv("POSTGRES_PASSWORD", "postgres")
		dbname = getEnv("POSTGRES_DB", "ssstatistics")
		port = getEnv("POSTGRES_PORT", "5432")
	} else {
		cfgPath := filepath.Join("..", "..", "config", "config.yaml")
		raw, err := os.ReadFile(cfgPath)
		if err != nil {
			t.Skipf("config.yaml not found (%v), skipping read-only DB integration test", err)
		}
		var cfg struct {
			DatabaseConfig struct {
				User     string `yaml:"user"`
				Password string `yaml:"password"`
				Host     string `yaml:"host"`
				Port     string `yaml:"port"`
				Dbname   string `yaml:"dbname"`
			} `yaml:"db"`
		}
		if err := yaml.Unmarshal(raw, &cfg); err != nil {
			t.Fatalf("failed to parse config.yaml: %v", err)
		}
		host = cfg.DatabaseConfig.Host
		user = cfg.DatabaseConfig.User
		password = cfg.DatabaseConfig.Password
		dbname = cfg.DatabaseConfig.Dbname
		port = cfg.DatabaseConfig.Port
	}

	dsn := buildPostgresDSN(host, user, password, dbname, port, os.Getenv("POSTGRES_SSLMODE"))
	db, err := gorm.Open(postgres.Open(dsn), &gorm.Config{
		Logger: logger.Default.LogMode(logger.Silent),
	})
	if err != nil {
		t.Skipf("database unreachable (%v), skipping read-only DB integration test", err)
	}
	sqlDB, err := db.DB()
	if err != nil {
		t.Fatalf("failed to get sql.DB: %v", err)
	}
	defer sqlDB.Close()
	sqlDB.SetMaxOpenConns(1)

	if err := db.Exec("SET SESSION CHARACTERISTICS AS TRANSACTION READ ONLY").Error; err != nil {
		t.Fatalf("failed to set read-only session: %v", err)
	}

	start := time.Now()
	snap, err := loadSchemaSnapshot(db)
	elapsed := time.Since(start)
	if err != nil {
		t.Fatalf("loadSchemaSnapshot failed: %v", err)
	}
	t.Logf("loadSchemaSnapshot against %s:%s/%s took %s (tables=%d cols=%d indexes=%d matviews=%d trgm=%v)",
		host, port, dbname, elapsed.Round(time.Millisecond),
		len(snap.tables), len(snap.columns), len(snap.indexes), len(snap.matviews), snap.hasTrgm)

	plan, err := planSchemaMigration(db.NamingStrategy, d.Models, snap)
	if err != nil {
		t.Fatalf("planSchemaMigration failed: %v", err)
	}
	if !plan.isEmpty() {
		t.Fatalf("expected up-to-date schema plan to be empty, got models=%d legacy=%d trgm=%v fview=%v rview=%v widx=%d",
			len(plan.modelsToMigrate), len(plan.legacyColumnMigrations), plan.needPgTrgm,
			plan.needFactionsView, plan.needRolesView, len(plan.wrappedIndexesToCreate))
	}
}

func TestQueryTimingLoggerRedactsExpandedSQL(t *testing.T) {
	var out strings.Builder
	l := queryTimingLogger{logger.New(log.New(&out, "", 0), logger.Config{LogLevel: logger.Info})}
	l.Trace(context.Background(), time.Now(), func() (string, int64) { return "SELECT 'private-character'", 3 }, nil)
	if strings.Contains(out.String(), "private-character") || !strings.Contains(out.String(), "rows:3") {
		t.Fatal("expected only timing and row count")
	}
}
