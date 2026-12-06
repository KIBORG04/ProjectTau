package wrapped

// YearOption represents an available calendar year with round counts.
type YearOption struct {
	Year   int `json:"year"`
	Rounds int `json:"rounds"`
}

// NameCount is a generic label-count pair.
type NameCount struct {
	Name  string `json:"name"`
	Count int    `json:"count"`
}

// MonthlyStat represents monthly round/crew activity.
type MonthlyStat struct {
	Month   int `json:"month"`
	Rounds  int `json:"rounds"`
	AvgCrew int `json:"avg_crew"`
	Peak    int `json:"peak_crew"`
}

// HourlyStat represents average crew per 2-hour interval (0, 2, ..., 22).
type HourlyStat struct {
	Hour    int `json:"hour"`
	AvgCrew int `json:"avg_crew"`
	Rounds  int `json:"rounds"`
}

// ChronicleItem represents a milestone event in a year.
type ChronicleItem struct {
	Date     string `json:"date"`
	Event    string `json:"event"`
	Priority int    `json:"priority"`
}

// RecordRound highlights a notable shift (longest, highest pop, richest, most damaged).
type RecordRound struct {
	RoundID int32   `json:"round_id"`
	Date    string  `json:"date"`
	Value   float64 `json:"value"`
	Label   string  `json:"label"`
	SubText string  `json:"sub_text"`
}

// HeatPoint represents an aggregated tile coordinate on Box Station Z=2.
type HeatPoint struct {
	X     int `json:"x"`
	Y     int `json:"y"`
	Count int `json:"count"`
}

// AntagStat represents winrate & counts for a faction or solo role.
type AntagStat struct {
	Name    string  `json:"name"`
	Count   int     `json:"count"`
	Wins    int     `json:"wins"`
	Winrate float64 `json:"winrate"`
}

// PurchaseStat represents popularity and winrate of uplink/ling/wizard purchases.
type PurchaseStat struct {
	Name      string  `json:"name"`
	Count     int     `json:"count"`
	Wins      int     `json:"wins"`
	Winrate   float64 `json:"winrate"`
	TotalCost int     `json:"total_cost"`
}

// CultSummary aggregates Blood Cult metrics for a year.
type CultSummary struct {
	Rounds          int         `json:"rounds"`
	RunesDrawn      int         `json:"runes_drawn"`
	Converted       int         `json:"converted"`
	Sacrificed      int         `json:"sacrificed"`
	NarsieSummons   int         `json:"narsie_summons"`
	BananaRituals   int         `json:"banana_rituals"`
	TopRites        []NameCount `json:"top_rites"`
	TopAspects      []NameCount `json:"top_aspects"`
}

// QuoteItem represents a memorable last phrase or announcement.
type QuoteItem struct {
	RoundID   int32  `json:"round_id"`
	Date      string `json:"date"`
	Author    string `json:"author"`
	Role      string `json:"role"`
	Text      string `json:"text"`
	ExtraInfo string `json:"extra_info,omitempty"`
}

// MedalShowcaseItem represents an awarded medal or achievement.
type MedalShowcaseItem struct {
	RoundID    int32  `json:"round_id"`
	Date       string `json:"date"`
	Title      string `json:"title"`
	Recipient  string `json:"recipient"`
	TargetName string `json:"target_name"`
	ParentName string `json:"parent_name,omitempty"`
	Reason     string `json:"reason"`
}

// ServerOverview holds headline numbers for the server's year.
type ServerOverview struct {
	TotalRounds      int         `json:"total_rounds"`
	TotalHours       int         `json:"total_hours"`
	AvgDurationMin   int         `json:"avg_duration_min"`
	TotalCrewEntries int         `json:"total_crew_entries"`
	AvgCrewPerRound  int         `json:"avg_crew_per_round"`
	PeakCrew         int         `json:"peak_crew"`
	SurvivalRate     float64     `json:"survival_rate"`
	EscapeRate       float64     `json:"escape_rate"`
	LongestRound     RecordRound `json:"longest_round"`
	PeakCrewRound    RecordRound `json:"peak_crew_round"`
}

// ServerChaosEconomy holds station-wide destruction & production stats.
type ServerChaosEconomy struct {
	NukedCount       int   `json:"nuked_count"`
	NarsieCount      int   `json:"narsie_count"`
	TotalDeaths      int   `json:"total_deaths"`
	SuicidesCount    int   `json:"suicides_count"`
	ExplosionsCount  int   `json:"explosions_count"`
	EMPsCount        int   `json:"emps_count"`
	OreMined         int64 `json:"ore_mined"`
	StuffShipped     int64 `json:"stuff_shipped"`
	StuffHarvested   int64 `json:"stuff_harvested"`
	ResearchDone     int64 `json:"research_done"`
	FoodEaten        int64 `json:"food_eaten"`
	MealsCooked      int64 `json:"meals_cooked"`
	MessCleaned      int64 `json:"mess_cleaned"`
	PowerLossEvents  int64 `json:"power_loss_events"`
	EventsEndured    int64 `json:"events_endured"`
	ClownAbuse       int64 `json:"clown_abuse"`
	MedalsAwarded    int   `json:"medals_awarded"`
	AchievementsGot  int   `json:"achievements_got"`
}

// ServerHeatmap holds Box Station Z=2 death and explosion points.
type ServerHeatmap struct {
	MapName           string      `json:"map_name"`
	TotalBoxDeaths    int         `json:"total_box_deaths"`
	TotalBoxExplodes  int         `json:"total_box_explodes"`
	DeadliestTile     HeatPoint   `json:"deadliest_tile"`
	DeathPoints       []HeatPoint `json:"death_points"`
	ExplosionPoints   []HeatPoint `json:"explosion_points"`
}

// ServerAntagMeta aggregates antagonists performance and purchases.
type ServerAntagMeta struct {
	TotalAntagRounds  int            `json:"total_antag_rounds"`
	TeamFactions      []AntagStat    `json:"team_factions"`
	SoloRoles         []AntagStat    `json:"solo_roles"`
	TopUplinkItems    []PurchaseStat `json:"top_uplink_items"`
	TopLingPowers     []PurchaseStat `json:"top_ling_powers"`
	TopWizardSpells   []PurchaseStat `json:"top_wizard_spells"`
	Cult              CultSummary    `json:"cult"`
}

// ServerHallOfFame aggregates leaderboards, records, and memorable moments.
type ServerHallOfFame struct {
	TopWorkaholics  []NameCount         `json:"top_workaholics"`
	TopVictims      []NameCount         `json:"top_victims"`
	TopKillers      []NameCount         `json:"top_killers"`
	BestWinrateCkey []AntagStat         `json:"best_winrate_ckeys"`
	MostActiveAntag []AntagStat         `json:"most_active_antags"`
	RichestShift    RecordRound         `json:"richest_shift"`
	MostDamaged     RecordRound         `json:"most_damaged"`
	Species         []NameCount         `json:"species"`
	Departments     []NameCount         `json:"departments"`
	Medals          []MedalShowcaseItem `json:"medals"`
	Achievements    []MedalShowcaseItem `json:"achievements"`
	LastPhrases     []QuoteItem         `json:"last_phrases"`
}

// ServerWrappedResponse is the complete payload for the server year-in-review.
type ServerWrappedResponse struct {
	Year            int                `json:"year"`
	GeneratedAt     string             `json:"generated_at"`
	Overview        ServerOverview     `json:"overview"`
	MonthlyActivity []MonthlyStat      `json:"monthly_activity"`
	HourlyActivity  []HourlyStat       `json:"hourly_activity"`
	Servers         []NameCount        `json:"servers"`
	TopMaps         []NameCount        `json:"top_maps"`
	TopModes        []NameCount        `json:"top_modes"`
	Chronicles      []ChronicleItem    `json:"chronicles"`
	ChaosEconomy    ServerChaosEconomy `json:"chaos_and_economy"`
	Heatmap         ServerHeatmap      `json:"heatmap"`
	AntagMeta       ServerAntagMeta    `json:"antag_meta"`
	HallOfFame      ServerHallOfFame   `json:"hall_of_fame"`
}

// DiscoveredCharacter describes a character linked to a ckey.
type DiscoveredCharacter struct {
	Name              string `json:"name"`
	Source            string `json:"source"`
	AntagRounds       int    `json:"antag_rounds"`
	ShiftsInYear      int    `json:"shifts_in_year"`
	TotalShifts       int    `json:"total_shifts"`
	ExclusivityPct    int    `json:"exclusivity_pct"`
	SelectedByDefault bool   `json:"selected_by_default"`
}

// PlayerCharactersResponse is returned by character discovery for a ckey.
type PlayerCharactersResponse struct {
	QueryCkey    string                `json:"query_ckey"`
	ResolvedCkey string                `json:"resolved_ckey"`
	ExactMatch   bool                  `json:"exact_match"`
	MMR          int32                 `json:"mmr"`
	Characters   []DiscoveredCharacter `json:"characters"`
}

// CharacterSearchItem represents an autocomplete match from manifest_entries.
type CharacterSearchItem struct {
	Name    string `json:"name"`
	Shifts  int    `json:"shifts"`
	TopRole string `json:"top_role"`
}

// PlayerArchetype is the fun SS13 title assigned to the player for the year.
type PlayerArchetype struct {
	Title       string `json:"title"`
	Subtitle    string `json:"subtitle"`
	Description string `json:"description"`
	Theme       string `json:"theme"` // "nt", "medbay", "syndicate", "gold"
	Icon        string `json:"icon"`
}

// PlayerMonthlyStat tracks crew shifts vs antag rounds per month.
type PlayerMonthlyStat struct {
	Month       int `json:"month"`
	CrewShifts  int `json:"crew_shifts"`
	AntagRounds int `json:"antag_rounds"`
	Deaths      int `json:"deaths"`
}

// LeaveProfile breaks down how a player's shifts end.
type LeaveProfile struct {
	TotalLeaves       int `json:"total_leaves"`
	Cryopod           int `json:"cryopod"`
	GhostedInCryo     int `json:"ghosted_in_cryo"`
	Ghosted           int `json:"ghosted"`
	Disconnected      int `json:"disconnected"`
	EarlyLeaverCount  int `json:"early_leaver_count"`
	StayedUntilEnd    int `json:"stayed_until_end"`
}

// PlayerCrewDossier holds regular crew shift statistics.
type PlayerCrewDossier struct {
	TotalShifts      int                 `json:"total_shifts"`
	ActiveDays       int                 `json:"active_days"`
	FavoriteMap      string              `json:"favorite_map"`
	FavoriteDaytime  string              `json:"favorite_daytime"`
	FavoriteSpecies  string              `json:"favorite_species"`
	SurvivalRate     float64             `json:"survival_rate"`
	AnnouncesCount   int                 `json:"announces_count"`
	RichestCount     int                 `json:"richest_count"`
	BestCash         float64             `json:"best_cash"`
	MostDamagedCount int                 `json:"most_damaged_count"`
	WorstDamage      int                 `json:"worst_damage"`
	TopJobs          []NameCount         `json:"top_jobs"`
	Departments      []NameCount         `json:"departments"`
	LeaveProfile     LeaveProfile        `json:"leave_profile"`
	Monthly          []PlayerMonthlyStat `json:"monthly"`
}

// DamageBreakdown represents cumulative damage across 6 SS13 damage types.
type DamageBreakdown struct {
	Brute float64 `json:"brute"`
	Fire  float64 `json:"fire"`
	Toxin float64 `json:"toxin"`
	Oxy   float64 `json:"oxy"`
	Clone float64 `json:"clone"`
	Brain float64 `json:"brain"`
}

// PlayerDeathDossier holds personal death & Nemesis stats.
type PlayerDeathDossier struct {
	TotalDeaths    int             `json:"total_deaths"`
	RoundsDied     int             `json:"rounds_died"`
	Suicides       int             `json:"suicides"`
	MainCause      string          `json:"main_cause"`
	Damage         DamageBreakdown `json:"damage"`
	TopNemesis     []NameCount     `json:"top_nemesis"`
	DeathPoints    []HeatPoint     `json:"death_points"`
	LastPhrases    []QuoteItem     `json:"last_phrases"`
}

// PlayerTargetedDossier tracks how often antagonists targeted the player's characters.
type PlayerTargetedDossier struct {
	TimesTargeted  int                 `json:"times_targeted"`
	SurvivedTarget int                 `json:"survived_target"`
	SurvivalPct    float64             `json:"survival_pct"`
	ObjectiveTypes []NameCount         `json:"objective_types"`
	Medals         []MedalShowcaseItem `json:"medals"`
	Achievements   []MedalShowcaseItem `json:"achievements"`
}

// PlayerAntagDossier holds personal antagonist statistics.
type PlayerAntagDossier struct {
	AntagRounds        int            `json:"antag_rounds"`
	Wins               int            `json:"wins"`
	Winrate            float64        `json:"winrate"`
	YearMMRDelta       int            `json:"year_mmr_delta"`
	TotalObjectives    int            `json:"total_objectives"`
	CompletedObjs      int            `json:"completed_objectives"`
	ObjectiveRate      float64        `json:"objective_rate"`
	TotalTCSpent       int            `json:"total_tc_spent"`
	LingVictims        int            `json:"ling_victims"`
	TopRoles           []AntagStat    `json:"top_roles"`
	TopUplinkItems     []PurchaseStat `json:"top_uplink_items"`
	TopLingPowers      []PurchaseStat `json:"top_ling_powers"`
	TopWizardSpells    []PurchaseStat `json:"top_wizard_spells"`
}

// PlayerWrappedResponse is the complete payload for the personal year-in-review.
type PlayerWrappedResponse struct {
	Year         int                   `json:"year"`
	Ckey         string                `json:"ckey"`
	MMR          int32                 `json:"mmr"`
	Characters   []string              `json:"characters"`
	HasCrewData  bool                  `json:"has_crew_data"`
	HasAntagData bool                  `json:"has_antag_data"`
	Archetype    PlayerArchetype       `json:"archetype"`
	Crew         PlayerCrewDossier     `json:"crew"`
	Deaths       PlayerDeathDossier    `json:"deaths"`
	Targeted     PlayerTargetedDossier `json:"targeted"`
	Antag        PlayerAntagDossier    `json:"antag"`
}
