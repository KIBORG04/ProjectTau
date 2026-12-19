package wrapped

import (
	"bytes"
	"encoding/json"
	"slices"
	"testing"
)

func TestDossierCandidates(t *testing.T) {
	shifts := func(n int) map[int32]struct{} {
		rounds := make(map[int32]struct{})
		for i := range n {
			rounds[int32(i)] = struct{}{}
		}
		return rounds
	}
	crew := map[string]map[int32]struct{}{
		"ckey:large": shifts(101), "ckey:edge": shifts(100), "ckey:small": shifts(99),
		"char:unknown": shifts(300), "ckey:tied": shifts(100),
	}
	got := dossierCandidates(crew, []peerIntEntry{{"large", 60}, {"antag", 50}, {"other", 49}})
	if !slices.Equal(got, []string{"large", "edge", "tied", "antag"}) {
		t.Fatalf("unexpected candidates %v", got)
	}
	if len(dossierCandidates(nil, nil)) != 0 {
		t.Fatal("empty year")
	}
}

func TestDossierArchive(t *testing.T) {
	d := &PlayerCharactersResponse{ResolvedCkey: "test", ExactMatch: true, Characters: []DiscoveredCharacter{
		{Name: "A", SelectedByDefault: true, ShiftsInYear: 1},
		{Name: "B", SelectedByDefault: true, ShiftsInYear: 2},
		{Name: "C", SelectedByDefault: false, ShiftsInYear: 100},
		{Name: "D", SelectedByDefault: true, ShiftsInYear: 0},
	}}
	report := &PlayerWrappedResponse{Year: 2026, Ckey: "test", Characters: []string{"A", "B"}, Rankings: []PlayerRankingItem{}}
	record, err := packPair(preparedPair{d, report})
	if err != nil {
		t.Fatal(err)
	}
	raw, err := encodeGobGzip(dossierIndex{Year: 2026, Items: map[string][]byte{"test": record}})
	if err != nil {
		t.Fatal(err)
	}
	var idx dossierIndex
	if err = decodeGobGzip(raw, &idx); err != nil {
		t.Fatal(err)
	}
	chars, p := idx.lookup(2026, "Test", []string{"B", "A"})
	if chars == nil || p == nil {
		t.Fatal("missing prepared dossier")
	}
	before, _ := json.Marshal(report)
	after, _ := json.Marshal(p)
	if !bytes.Equal(before, after) {
		t.Fatal("changed JSON contract")
	}
	for _, names := range [][]string{{"A"}, {"A", "B", "C"}, {"C"}} {
		if _, p := idx.lookup(2026, "test", names); p != nil {
			t.Fatal("custom selection matched default")
		}
	}
	if d, _ := idx.lookup(2025, "test", nil); d != nil {
		t.Fatal("wrong year")
	}
	idx.Items["other"] = record
	if d, _ := idx.lookup(2026, "other", nil); d != nil {
		t.Fatal("wrong owner")
	}
	idx.Items["test"] = record[:len(record)-4]
	if d, _ := idx.lookup(2026, "test", nil); d != nil {
		t.Fatal("truncated checksum")
	}
	idx.Items["test"] = []byte("corrupt")
	if d, _ := idx.lookup(2026, "test", nil); d != nil {
		t.Fatal("invalid archive")
	}
}

func TestAnonymousRecord(t *testing.T) {
	want := "Среднее: 7 · Рекорд: 33"
	if leaderLabel("7", "33", 0) != want || leaderLabel("7", "33", 1) != want+" (на первом месте 2)" {
		t.Fatal("unexpected record or tie")
	}
	old, err := packPair(preparedPair{&PlayerCharactersResponse{ResolvedCkey: "test"}, &PlayerWrappedResponse{Year: 2026, Ckey: "test", Rankings: []PlayerRankingItem{{LeaderLabel: "Среднее: 7 · Лидер: 33 (example)"}}}})
	if err != nil {
		t.Fatal(err)
	}
	idx := dossierIndex{Year: 2026, Items: map[string][]byte{"test": old}}
	_, d := idx.lookup(2026, "test", nil)
	if d == nil || d.Rankings[0].LeaderLabel != want {
		t.Fatal("legacy record not anonymized")
	}
}
