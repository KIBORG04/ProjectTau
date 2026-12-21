package last_phrase

import (
	"encoding/json"
	"ssstatistics/internal/service/stats/wrapped"
	"testing"
)

func TestPhraseContext(t *testing.T) {
	rows := []lastPhrase{{SourceID: 1, RoundID: 5}, {SourceID: 2, RoundID: 5}}
	attachContexts(rows, map[int32]wrapped.RankedPhraseContext{2: {DamageType: "Brute", DamageValue: 42, Attacker: "Pat"}})
	if rows[0].Context != nil || rows[1].Context == nil {
		t.Fatal(rows)
	}
	data, err := json.Marshal(rows[1])
	if err != nil || string(data) != `{"source_id":2,"Name":"","RoundID":5,"Phrase":"","TimeOfDeath":"","context":{"damage_type":"Brute","damage_value":42,"attacker":"Pat"}}` {
		t.Fatal(string(data), err)
	}
}
