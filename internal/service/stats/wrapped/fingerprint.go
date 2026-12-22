package wrapped

import (
	"bytes"
	"crypto/sha256"
	"embed"
	"fmt"
	"strings"
	"sync"
	"time"

	r "ssstatistics/internal/repository"
)

//go:embed server.go player.go helpers.go job_leaders.go nominations.go archetypes.go models.go safety.go erro_source.go dossiers.go snapshot.go fingerprint.go
var calculationSources embed.FS

var calculationHash = sync.OnceValue(func() string {
	h := sha256.New()
	files, err := calculationSources.ReadDir(".")
	if err != nil {
		panic(err)
	}
	for _, file := range files {
		data, err := calculationSources.ReadFile(file.Name())
		if err != nil {
			panic(err)
		}
		fmt.Fprintf(h, "%s:%x\n", file.Name(), sha256.Sum256(bytes.ReplaceAll(data, []byte("\r\n"), []byte("\n"))))
	}
	return fmt.Sprintf("%x", h.Sum(nil))
})

// Ownership and character bios depend on earlier years too. PostgreSQL tracks
// changes without scanning historical manifests. Never include cache writes.
var reportTables = strings.Fields(`
    achievements aspects changeling_infos changeling_purchases chronicles
    communication_logs cult_infos damages deaths emp_explosions explosions
    factions leave_stats manifest_entries medals rating_values ratings
    role_objectives roles roots scores uplink_infos uplink_purchases votes
    wizard_infos wizard_purchases`)

func databaseRevision(year int) (string, error) {
	var revision string
	err := r.Database.Raw(`
        SELECT concat_ws('|',
            (SELECT extract(epoch FROM stats_reset) FROM pg_stat_database WHERE datname=current_database()),
            (SELECT string_agg(concat_ws(':',relname,relid,pg_relation_filenode(relid),
                       n_tup_ins,n_tup_upd,n_tup_del), ',' ORDER BY relname, relid)
               FROM pg_stat_user_tables WHERE relname IN ? AND pg_table_is_visible(relid)),
            (SELECT md5(string_agg(json_build_array(ckey,mmr)::text, ',' ORDER BY ckey,mmr)) FROM players),
            (SELECT extract(epoch FROM updated_at) FROM wrapped_snapshots WHERE kind='erro' AND year=?)
        )`, reportTables, year).Scan(&revision).Error
	return revision, err
}

func reportFingerprint(year int, code, database, erro, community string) string {
	digest := sha256.Sum256([]byte(fmt.Sprintf("%d|%d|%s|%s|%s|%s", year, time.Now().Year(), code, database, erro, community)))
	kind, _, _ := strings.Cut(erro, ":")
	return fmt.Sprintf("%s:v1:%x", kind, digest)
}
