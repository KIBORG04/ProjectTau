package wrapped

import (
	"fmt"
	"strings"
	"testing"
)

func TestArchetypeTextCoverageAndUniqueness(t *testing.T) {
	seenAntag := make(map[string]bool)
	for role := range antagRoleMetaMap {
		line := antagRoleCitations[role]
		if strings.TrimSpace(line) == "" {
			t.Errorf("missing antag citation for %q", role)
			continue
		}
		if seenAntag[line] {
			t.Errorf("duplicate antag citation for %q: %q", role, line)
		}
		seenAntag[line] = true
	}

	seenDept := make(map[string]bool)
	depts := make(map[string]bool)
	for _, dept := range jobDepartmentMap {
		depts[dept] = true
	}
	for dept := range depts {
		spec, ok := deptLeaderSpecs[dept]
		if !ok {
			t.Errorf("missing dept leader spec for %q", dept)
			continue
		}
		if strings.TrimSpace(spec.CrownTitle) == "" || strings.TrimSpace(spec.PodiumTitle) == "" || strings.TrimSpace(spec.Description) == "" {
			t.Errorf("empty field in dept leader spec for %q: %+v", dept, spec)
		}
		if seenDept[spec.Description] {
			t.Errorf("duplicate dept leader description for %q: %q", dept, spec.Description)
		}
		seenDept[spec.Description] = true
	}

	allSpecs := make([]nominationArchetypeSpec, 0, len(flagshipNominationSpecs)+len(majorNominationSpecs)+len(secondaryNominationSpecs))
	allSpecs = append(allSpecs, flagshipNominationSpecs...)
	allSpecs = append(allSpecs, majorNominationSpecs...)
	allSpecs = append(allSpecs, secondaryNominationSpecs...)
	if len(allSpecs) != 22 {
		t.Fatalf("expected 22 nomination archetype specs, got %d", len(allSpecs))
	}

	seenDesc := make(map[string]bool)
	seenTitles := make(map[string]bool)
	for _, spec := range allSpecs {
		if strings.TrimSpace(spec.Title) == "" || strings.TrimSpace(spec.CrownTitle) == "" || strings.TrimSpace(spec.PodiumTitle) == "" || strings.TrimSpace(spec.Description) == "" {
			t.Errorf("empty field in nomination spec %+v", spec)
		}
		podiumRendered := fmt.Sprintf(spec.PodiumTitle, 2)
		if spec.CrownTitle == podiumRendered {
			t.Errorf("crown and podium titles match for %q: %q", spec.Title, spec.CrownTitle)
		}
		if seenDesc[spec.Description] {
			t.Errorf("duplicate nomination description for %q", spec.Title)
		}
		seenDesc[spec.Description] = true
		if seenTitles[spec.Title] {
			t.Errorf("duplicate nomination title %q", spec.Title)
		}
		seenTitles[spec.Title] = true
	}
}

func TestArchetypeNominationsOverrideBureaucracy(t *testing.T) {
	base := func(rankings ...PlayerRankingItem) *PlayerWrappedResponse {
		return &PlayerWrappedResponse{
			Ckey:         "hero",
			HasCrewData:  true,
			HasAntagData: true,
			Crew: PlayerCrewDossier{
				TotalShifts:    30,
				AnnouncesCount: 25,
				FaxesCount:     15,
			},
			Rankings: rankings,
		}
	}

	t.Run("medals #1 beats bureaucrat", func(t *testing.T) {
		arch := computeArchetype(base(PlayerRankingItem{
			Category: "social", Title: "Медали и ачивки года", ValueLabel: "12 наград",
			Rank: 1, TotalPeers: 40, RawValue: 12, IsSoleLeader: true, AllowCrown: true,
		}))
		if arch.Title != "Кавалер Центкома (#1 по наградам)" {
			t.Fatalf("got %+v, want Кавалер Центкома (#1 по наградам)", arch)
		}
		if !strings.Contains(arch.Subtitle, "40 игроков") {
			t.Fatalf("unexpected subtitle %q", arch.Subtitle)
		}
	})

	t.Run("changeling victims #1 beats bureaucrat", func(t *testing.T) {
		arch := computeArchetype(base(PlayerRankingItem{
			Category: "antag", Title: "Жертв за Генокрада", ValueLabel: "18 жертв",
			Rank: 1, TotalPeers: 25, RawValue: 18, IsSoleLeader: true, AllowCrown: true,
		}))
		if arch.Title != "Альфа-Генокрад Сектора (#1)" {
			t.Fatalf("got %+v, want Альфа-Генокрад Сектора (#1)", arch)
		}
	})

	t.Run("changeling role #1 beats bureaucrat and uses role citation", func(t *testing.T) {
		arch := computeArchetype(base(PlayerRankingItem{
			Category: "antag", SubKey: "Changeling", Title: "Роль: Генокрад", ValueLabel: "9 игр",
			Rank: 1, TotalPeers: 20, RawValue: 9, IsSoleLeader: true, AllowCrown: true,
		}))
		if arch.Title != "Генокрад года (#1)" || arch.Description != antagRoleCitations["Changeling"] {
			t.Fatalf("unexpected changeling role archetype: %+v", arch)
		}
	})

	t.Run("deterministic priority regardless of ranking order", func(t *testing.T) {
		arch := computeArchetype(base(
			PlayerRankingItem{
				Category: "social", Title: "Голос интеркома и факсов", ValueLabel: "60 сообщ.",
				Rank: 1, TotalPeers: 30, RawValue: 60, IsSoleLeader: true, AllowCrown: true,
			},
			PlayerRankingItem{
				Category: "crew", Title: "Посещаемость (дни)", ValueLabel: "120 дней",
				Rank: 1, TotalPeers: 50, RawValue: 120, IsSoleLeader: true, AllowCrown: true,
			},
			PlayerRankingItem{
				Category: "crew", Title: "Работяга года (смены)", ValueLabel: "250 смен",
				Rank: 1, TotalPeers: 80, RawValue: 250, IsSoleLeader: true, AllowCrown: true,
			},
		))
		if arch.Title != "Главный Трудоголик Сектора (#1)" {
			t.Fatalf("expected Работяга года to win priority, got %+v", arch)
		}

		arch2 := computeArchetype(base(
			PlayerRankingItem{
				Category: "crew", Title: "Мастер криосна", ValueLabel: "30 раз",
				Rank: 1, TotalPeers: 40, RawValue: 30, IsSoleLeader: true, AllowCrown: true,
			},
			PlayerRankingItem{
				Category: "social", Title: "Медали и ачивки года", ValueLabel: "8 наград",
				Rank: 1, TotalPeers: 20, RawValue: 8, IsSoleLeader: true, AllowCrown: true,
			},
		))
		if arch2.Title != "Кавалер Центкома (#1 по наградам)" {
			t.Fatalf("expected Медали to beat Мастер криосна, got %+v", arch2)
		}
	})
}

func TestArchetypeTiesPodiumsAndThresholds(t *testing.T) {
	makeResp := func(rankings ...PlayerRankingItem) *PlayerWrappedResponse {
		return &PlayerWrappedResponse{
			Ckey:        "player",
			HasCrewData: true,
			Crew: PlayerCrewDossier{
				TotalShifts:    30,
				AnnouncesCount: 30,
			},
			Rankings: rankings,
		}
	}

	t.Run("small tied first gets nomination title without absolute leader", func(t *testing.T) {
		arch := computeArchetype(makeResp(PlayerRankingItem{
			Category: "social", Title: "Медали и ачивки года", ValueLabel: "6 наград",
			Rank: 1, TotalPeers: 30, RawValue: 6, IsSoleLeader: false, AllowCrown: true, SharedWith: 1,
		}))
		if arch.Title != "Кавалер Центкома (#1 по наградам)" {
			t.Fatalf("got %+v", arch)
		}
		if !strings.Contains(arch.Subtitle, "место делят 2") || strings.Contains(arch.Subtitle, "Абсолютный лидер") {
			t.Fatalf("bad tied subtitle: %q", arch.Subtitle)
		}
	})

	t.Run("mass tie does not get crown", func(t *testing.T) {
		arch := computeArchetype(makeResp(PlayerRankingItem{
			Category: "social", Title: "Медали и ачивки года", ValueLabel: "6 наград",
			Rank: 1, TotalPeers: 30, RawValue: 6, IsSoleLeader: false, AllowCrown: true, SharedWith: 3,
		}))
		if arch.Title != "Бюрократ Центкома" {
			t.Fatalf("mass tie should fall back, got %+v", arch)
		}
	})

	t.Run("custom character selection without AllowCrown does not get crown or podium", func(t *testing.T) {
		arch := computeArchetype(makeResp(
			PlayerRankingItem{
				Category: "crew", Title: "Работяга года (смены)", ValueLabel: "100 смен",
				Rank: 1, TotalPeers: 50, RawValue: 100, IsSoleLeader: false, AllowCrown: false,
			},
			PlayerRankingItem{
				Category: "social", Title: "Медали и ачивки года", ValueLabel: "5 наград",
				Rank: 2, TotalPeers: 30, RawValue: 5, IsSoleLeader: false, AllowCrown: false,
			},
		))
		if arch.Title != "Бюрократ Центкома" {
			t.Fatalf("custom selection should not claim crown/podium, got %+v", arch)
		}
	})

	t.Run("podium #2/#3 beats bureaucrat and uses podium title", func(t *testing.T) {
		arch := computeArchetype(makeResp(PlayerRankingItem{
			Category: "social", Title: "Медали и ачивки года", ValueLabel: "9 наград",
			Rank: 2, TotalPeers: 40, RawValue: 9, AllowCrown: true, SharedWith: 1,
		}))
		if arch.Title != "Орденоносец Центкома (#2 по наградам)" {
			t.Fatalf("got %+v", arch)
		}
		if !strings.Contains(arch.Subtitle, "#2 в году") || !strings.Contains(arch.Subtitle, "место делят 2") {
			t.Fatalf("bad podium subtitle: %q", arch.Subtitle)
		}
	})

	t.Run("small sample below thresholds falls back", func(t *testing.T) {
		arch := computeArchetype(makeResp(
			PlayerRankingItem{
				Category: "social", Title: "Медали и ачивки года", ValueLabel: "1 награда",
				Rank: 1, TotalPeers: 20, RawValue: 1, IsSoleLeader: true, AllowCrown: true,
			},
			PlayerRankingItem{
				Category: "antag", Title: "Жертв за Генокрада", ValueLabel: "10 жертв",
				Rank: 1, TotalPeers: 4, RawValue: 10, IsSoleLeader: true, AllowCrown: true,
			},
		))
		if arch.Title != "Бюрократ Центкома" {
			t.Fatalf("below-threshold rankings should fall back, got %+v", arch)
		}
	})

	t.Run("new department fallbacks", func(t *testing.T) {
		synth := computeArchetype(&PlayerWrappedResponse{
			HasCrewData: true,
			Crew: PlayerCrewDossier{
				TotalShifts: 10,
				Departments: []NameCount{{Name: "Синтетики", Count: 8}},
			},
		})
		if synth.Title != "Хранитель Законов ИИ" {
			t.Fatalf("unexpected synth fallback: %+v", synth)
		}
		service := computeArchetype(&PlayerWrappedResponse{
			HasCrewData: true,
			Crew: PlayerCrewDossier{
				TotalShifts: 10,
				Departments: []NameCount{{Name: "Сервис и Гражданские", Count: 8}},
			},
		})
		if service.Title != "Душа Коридоров и Бара" {
			t.Fatalf("unexpected service fallback: %+v", service)
		}
	})
}

func TestFillPlayerRankingsSetsAllowCrownAndAntagCitation(t *testing.T) {
	dists := &YearDistributions{
		PlayerCrew:  newCrewDistSet(),
		CharCrew:    newCrewDistSet(),
		CharAntag:   &YearDistributions{AntagRoleCounts: map[string]*RankedDist{}},
		AwardsTotal: &RankedDist{ValuesDesc: []int{10, 5, 4, 3, 2}, LeaderVal: 10, LeaderName: "medalhero"},
		CharAwardsTotal: &RankedDist{
			ValuesDesc: []int{10, 5, 4, 3, 2}, LeaderVal: 10, LeaderName: "Hero Char",
		},
		AntagRoleCounts: map[string]*RankedDist{
			"Changeling": {ValuesDesc: []int{9, 5, 4, 3, 2}, LeaderVal: 9, LeaderName: "lingmaster"},
		},
	}
	dists.CharAntag.AntagRoleCounts = map[string]*RankedDist{
		"Changeling": {ValuesDesc: []int{9, 5, 4, 3, 2}, LeaderVal: 9, LeaderName: "Ling Char"},
	}

	// Single-character mode should use "персонажей" and set Citation for #1 antag role.
	charResp := &PlayerWrappedResponse{
		Year:         2026,
		Characters:   []string{"Ling Char"},
		HasCrewData:  true,
		HasAntagData: true,
		Crew:         PlayerCrewDossier{TotalShifts: 20},
		Targeted:     PlayerTargetedDossier{Medals: make([]MedalShowcaseItem, 10)},
		Antag:        PlayerAntagDossier{TopRoles: []AntagStat{{Name: "Changeling", Count: 9}}},
	}
	fillPlayerRankingsAndBenchmarks(2026, charResp, false, dists)

	var foundMedals, foundLing *PlayerRankingItem
	for i := range charResp.Rankings {
		switch charResp.Rankings[i].Title {
		case "Медали и ачивки года":
			foundMedals = &charResp.Rankings[i]
		case "Роль: Генокрад":
			foundLing = &charResp.Rankings[i]
		}
	}
	if foundMedals == nil || !foundMedals.AllowCrown || !foundMedals.IsSoleLeader {
		t.Fatalf("expected medals #1 with AllowCrown & IsSoleLeader, got %+v", foundMedals)
	}
	if foundLing == nil || !foundLing.AllowCrown || foundLing.Citation != antagRoleCitations["Changeling"] {
		t.Fatalf("expected Changeling #1 with AllowCrown & citation, got %+v", foundLing)
	}
	arch := computeArchetype(charResp)
	if arch.Title != "Кавалер Центкома (#1 по наградам)" || !strings.Contains(arch.Subtitle, "персонажей") {
		t.Fatalf("unexpected single-char archetype: %+v", arch)
	}
}

func TestUpdatedLegacyArchetypesAndCitations(t *testing.T) {
	robust := computeArchetype(&PlayerWrappedResponse{
		HasCrewData: true,
		Deaths:      PlayerDeathDossier{KillsTotal: 30, TotalDeaths: 5},
	})
	if robust.Title != "Машина Робаста" || !strings.Contains(robust.Description, "ячейки в морге") {
		t.Fatalf("unexpected robust archetype: %+v", robust)
	}

	cryo := computeArchetype(&PlayerWrappedResponse{
		HasCrewData: true,
		Crew: PlayerCrewDossier{
			TotalShifts:  10,
			LeaveProfile: LeaveProfile{Cryopod: 5},
		},
	})
	if cryo.Title != "Хранитель Криопода" || !strings.Contains(cryo.Description, "SSD") {
		t.Fatalf("unexpected cryo archetype: %+v", cryo)
	}

	sec := computeArchetype(&PlayerWrappedResponse{
		HasCrewData: true,
		Crew: PlayerCrewDossier{
			TotalShifts: 10,
			Departments: []NameCount{{Name: "СБ", Count: 8}},
		},
	})
	if sec.Title != "Щит Брига" || !strings.Contains(sec.Description, "наручники") {
		t.Fatalf("unexpected security archetype: %+v", sec)
	}

	eng := computeArchetype(&PlayerWrappedResponse{
		HasCrewData: true,
		Crew: PlayerCrewDossier{
			TotalShifts: 10,
			Departments: []NameCount{{Name: "Инженерия", Count: 8}},
		},
	})
	if eng.Title != "Укротитель Синги и Разгермы" || !strings.Contains(eng.Description, "СМЕСы") {
		t.Fatalf("unexpected engineering archetype: %+v", eng)
	}

	cmd := computeArchetype(&PlayerWrappedResponse{
		HasCrewData: true,
		Crew: PlayerCrewDossier{
			TotalShifts: 10,
			Departments: []NameCount{{Name: "Командование", Count: 8}},
		},
	})
	if cmd.Title != "Голос Мостика" {
		t.Fatalf("unexpected command archetype: %+v", cmd)
	}

	antag := computeArchetype(&PlayerWrappedResponse{
		HasAntagData: true,
		Crew:         PlayerCrewDossier{TotalShifts: 2},
		Antag:        PlayerAntagDossier{AntagRounds: 5},
	})
	if antag.Title != "Ветеран Ролек" || !strings.Contains(antag.Description, "синдикатовский комбез") {
		t.Fatalf("unexpected antag fallback archetype: %+v", antag)
	}

	def := computeArchetype(&PlayerWrappedResponse{
		HasCrewData: true,
		Crew:        PlayerCrewDossier{TotalShifts: 3},
	})
	if def.Title != "Ветеран «Исхода»" || !strings.Contains(def.Description, "жизнь на станции вдоль и поперёк") || strings.Contains(def.Description, "NanoTrasen") {
		t.Fatalf("unexpected default archetype: %+v", def)
	}

	if !strings.Contains(jobCitations["AI"], "«ИИ, открой!»") {
		t.Fatalf("unexpected AI citation: %q", jobCitations["AI"])
	}
	if !strings.Contains(jobCitations["Bartender"], "жукбоксе") {
		t.Fatalf("unexpected Bartender citation: %q", jobCitations["Bartender"])
	}
	if !strings.Contains(jobCitations["Research Director"], "уровни РнД вкачаны") {
		t.Fatalf("unexpected RD citation: %q", jobCitations["Research Director"])
	}
}
