package wrapped

import (
	"encoding/json"
	"testing"
)

func TestMainPersona(t *testing.T) {
	chars := []DiscoveredCharacter{{Name: "Alpha", ShiftsInYear: 3, TotalShifts: 3}, {Name: "Beta", ShiftsInYear: 2, TotalShifts: 5}}
	rows := []portraitShift{
		{1, 2026, "alpha", "Unathi", "Chef", "female"}, {2, 2026, "alpha", "Unathi", "Chef", "female"},
		{3, 2026, "alpha", "Human", "Mime", "male"}, {3, 2026, "alpha", "Human", "Mime", "male"},
		{4, 2026, "alpha", "Human", "Mime", "male"}, {5, 2025, "beta", "Machine", "Engineer", ""},
	}
	owners := map[string]map[string]map[int32]struct{}{"alpha": {"other": {4: {}}}}
	annual := mainPersona(chars, rows, 2026, "me", owners)
	all := mainPersona(chars, rows, 0, "me", owners)
	if annual == nil || annual.Species != "Unathi" || annual.Job != "Chef" || all == nil || all.Species != "Machine" || all.Gender != "" || annual.Gender != "female" {
		t.Fatalf("%+v %+v", annual, all)
	}
	if mainPersona(nil, rows, 2026, "me", owners) != nil {
		t.Fatal("empty roster")
	}
	data, err := json.Marshal(PlayerCharactersResponse{YearPersona: annual, AllPersona: all})
	var contract struct {
		Year struct {
			Species string `json:"species"`
			Gender  string `json:"gender"`
		} `json:"year_persona"`
		All struct {
			Job string `json:"job"`
		} `json:"all_persona"`
	}
	if err != nil || json.Unmarshal(data, &contract) != nil || contract.Year.Gender != "female" || contract.Year.Species != "Unathi" || contract.All.Job != "Engineer" {
		t.Fatal(string(data))
	}
}
