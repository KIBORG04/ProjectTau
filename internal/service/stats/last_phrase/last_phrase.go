package last_phrase

import (
	"sync"

	"ssstatistics/internal/service/stats/wrapped"

	r "ssstatistics/internal/repository"
)

const (
	lastPhrasesLimit = 500
)

type lastPhrase struct {
	SourceID    int32 `json:"source_id"`
	Name        string
	RoundID     int32
	Phrase      string
	TimeOfDeath string
	Context     *wrapped.RankedPhraseContext `gorm:"-" json:"context,omitempty"`
}

var (
	poolMu          sync.Mutex
	refilling       chan struct{}
	lastPhrasesPool = make([]lastPhrase, 0, lastPhrasesLimit)
)

func fetchPhrases() []lastPhrase {
	var phrases []lastPhrase
	r.Database.Raw(`SELECT *
						FROM (
							SELECT distinct on (last_phrase, real_name) id as source_id, last_phrase as phrase, real_name as name, root_id as round_id, time_of_death as Time_of_death
							from deaths
							WHERE btrim(last_phrase) <> '' ORDER BY last_phrase, real_name, id) as d
						ORDER BY random()
						LIMIT ?
		`, lastPhrasesLimit).
		Scan(&phrases)
	ids := make([]int32, len(phrases))
	for i, p := range phrases {
		ids[i] = p.SourceID
	}
	if details, err := wrapped.RankedPhraseContexts(r.Database, ids); err == nil {
		attachContexts(phrases, details)
	}
	return phrases
}

func attachContexts(phrases []lastPhrase, details map[int32]wrapped.RankedPhraseContext) {
	for i := range phrases {
		if detail, ok := details[phrases[i].SourceID]; ok {
			phrases[i].Context = &detail
		}
	}
}

func GetRandomLastPhrase() lastPhrase {
	poolMu.Lock()
	if len(lastPhrasesPool) == 0 && refilling == nil {
		refilling = make(chan struct{})
		poolMu.Unlock()
		batch := fetchPhrases()
		poolMu.Lock()
		lastPhrasesPool = batch
		close(refilling)
		refilling = nil
	} else if wait := refilling; wait != nil {
		poolMu.Unlock()
		<-wait
		poolMu.Lock()
	}
	defer poolMu.Unlock()
	if len(lastPhrasesPool) == 0 {
		return lastPhrase{}
	}
	last := len(lastPhrasesPool) - 1
	phrase := lastPhrasesPool[last]
	lastPhrasesPool = lastPhrasesPool[:last]
	return phrase
}
