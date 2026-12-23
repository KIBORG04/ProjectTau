package wrapped

import "ssstatistics/internal/errodb"

// YearOption represents an available calendar year with round counts.
type YearOption struct {
	Year   int `json:"year"`
	Rounds int `json:"rounds"`
}

// NameCount is a generic label-count pair with optional inline peer ranking metadata.
type NameCount struct {
	Name       string `json:"name"`
	Count      int    `json:"count"`
	Rank       int    `json:"rank,omitempty"`
	TopPct     int    `json:"top_pct,omitempty"`
	Peers      int    `json:"peers,omitempty"`
	SharedWith int    `json:"shared_with,omitempty"`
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

// HeatPoint represents an aggregated tile coordinate on a station Z=2 map.
type HeatPoint struct {
	X          int    `json:"x"`
	Y          int    `json:"y"`
	Count      int    `json:"count"`
	TopRole    string `json:"top_role,omitempty"`
	LastKiller string `json:"last_killer,omitempty"`
	RoundID    int32  `json:"round_id,omitempty"`
	LastPhrase string `json:"last_phrase,omitempty"`
	MaxRange   int    `json:"max_range,omitempty"`
}

// HotspotZone represents a spatially clustered peak activity zone on a station map.
type HotspotZone struct {
	SourceID     int32   `json:"source_id,omitempty"`
	Rank         int     `json:"rank"`
	X            int     `json:"x"`
	Y            int     `json:"y"`
	AreaName     string  `json:"area_name,omitempty"`
	ZoneCount    int     `json:"zone_count"`
	PeakCount    int     `json:"peak_count"`
	SharePct     float64 `json:"share_pct"`
	TopRole      string  `json:"top_role,omitempty"`
	AntagPct     int     `json:"antag_pct,omitempty"`
	MaxRange     int     `json:"max_range,omitempty"`
	SamplePhrase string  `json:"sample_phrase,omitempty"`
	SampleAuthor string  `json:"sample_author,omitempty"`
	SampleRound  int32   `json:"sample_round,omitempty"`
}

// SafeZone represents a statistically calm interior zone on a station Z=2 map.
type SafeZone struct {
	Rank             int     `json:"rank"`
	X                int     `json:"x"`
	Y                int     `json:"y"`
	AreaName         string  `json:"area_name"`
	SurvivalPct      float64 `json:"survival_pct"`
	DeathFreePct     float64 `json:"death_free_pct"`
	ExplosionFreePct float64 `json:"explosion_free_pct"`
	EMPFreePct       float64 `json:"emp_free_pct"`
	HazardFreePct    float64 `json:"hazard_free_pct"`
	Deaths           int     `json:"deaths"`
	Explosions       int     `json:"explosions"`
	EMPs             int     `json:"emps"`
	IncidentRounds   int     `json:"incident_rounds"`
	DeathRounds      int     `json:"death_rounds"`
	ExplosionRounds  int     `json:"explosion_rounds"`
	EMPRounds        int     `json:"emp_rounds"`
	SaferFactor      float64 `json:"safer_factor,omitempty"`
	CalmStreak       int     `json:"calm_streak,omitempty"`
}

// SafeRoomStat summarizes shift survival odds for a named station compartment.
type SafeRoomStat struct {
	Name             string  `json:"name"`
	RawName          string  `json:"raw_name,omitempty"`
	X                int     `json:"x"`
	Y                int     `json:"y"`
	TotalDeaths      int     `json:"total_deaths"`
	DeathRounds      int     `json:"death_rounds"`
	NearbyExplosions int     `json:"nearby_explosions"`
	NearbyEMPs       int     `json:"nearby_emps"`
	IncidentRounds   int     `json:"incident_rounds"`
	SurvivalPct      float64 `json:"survival_pct"`
	DeathFreePct     float64 `json:"death_free_pct"`
	Source           string  `json:"source,omitempty"`
}

// MapSafetyProfile aggregates safe-zone and compartment survival metrics for one station map.
type MapSafetyProfile struct {
	TotalRounds         int            `json:"total_rounds"`
	NukedRounds         int            `json:"nuked_rounds"`
	NukePct             float64        `json:"nuke_pct"`
	SafeTileRatioPct    float64        `json:"safe_tile_ratio_pct"`
	SafeZones           []SafeZone     `json:"safe_zones"`
	DeathSafeZones      []SafeZone     `json:"death_safe_zones"`
	HazardSafeZones     []SafeZone     `json:"hazard_safe_zones"`
	SafestAntiDeath     *SafeZone      `json:"safest_anti_death,omitempty"`
	SafestBombShelter   *SafeZone      `json:"safest_bomb_shelter,omitempty"`
	SafestCyborgBunker  *SafeZone      `json:"safest_cyborg_bunker,omitempty"`
	SafestRooms         []SafeRoomStat `json:"safest_rooms"`
	DeadliestRoom       *SafeRoomStat  `json:"deadliest_room,omitempty"`
	DeadliestHotspotPct float64        `json:"deadliest_hotspot_pct,omitempty"`
}

// ShiftTimeBucket aggregates deaths, explosions, and EMPs in a shift-time window.
type ShiftTimeBucket struct {
	Label      string `json:"label"`
	Deaths     int    `json:"deaths"`
	Explosions int    `json:"explosions"`
	EMPs       int    `json:"emps"`
}

// ShiftHazardProfile captures when during a shift deaths and explosions typically strike.
type ShiftHazardProfile struct {
	Available            bool              `json:"available"`
	AvgFirstBloodMin     int               `json:"avg_first_blood_min"`
	AvgFirstExplosionMin int               `json:"avg_first_explosion_min"`
	QuietOpeningPct      float64           `json:"quiet_opening_pct"`
	PeakWindowLabel      string            `json:"peak_window_label"`
	PeakWindowSharePct   float64           `json:"peak_window_share_pct"`
	Buckets              []ShiftTimeBucket `json:"buckets"`
}

// AntagStat represents winrate & counts for a faction or solo role.
type AntagStat struct {
	Name       string  `json:"name"`
	Count      int     `json:"count"`
	Wins       int     `json:"wins"`
	Winrate    float64 `json:"winrate"`
	Rank       int     `json:"rank,omitempty"`
	TopPct     int     `json:"top_pct,omitempty"`
	Peers      int     `json:"peers,omitempty"`
	SharedWith int     `json:"shared_with,omitempty"`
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
	Rounds             int         `json:"rounds"`
	RunesDrawn         int         `json:"runes_drawn"`
	Converted          int         `json:"converted"`
	Sacrificed         int         `json:"sacrificed"`
	NarsieSummons      int         `json:"narsie_summons"`
	BananaRituals      int         `json:"banana_rituals"`
	AnomaliesDestroyed int         `json:"anomalies_destroyed"`
	TopRites           []NameCount `json:"top_rites"`
	TopAspects         []NameCount `json:"top_aspects"`
}

// QuoteItem represents a memorable last phrase or announcement.
type QuoteItem struct {
	SourceID     int32   `json:"source_id,omitempty"`
	DamageType   string  `json:"damage_type,omitempty"`
	DamageValue  float64 `json:"damage_value,omitempty"`
	Attacker     string  `json:"attacker,omitempty"`
	AttackerRole string  `json:"attacker_role,omitempty"`
	MapKey       string  `json:"map_key,omitempty"`
	MapName      string  `json:"map_name,omitempty"`
	DeathX       int     `json:"death_x,omitempty"`
	DeathY       int     `json:"death_y,omitempty"`
	AreaName     string  `json:"area_name,omitempty"`
	RoundID      int32   `json:"round_id"`
	Date         string  `json:"date"`
	Author       string  `json:"author"`
	Role         string  `json:"role"`
	Text         string  `json:"text"`
	FullText     string  `json:"full_text,omitempty"`
	ExtraInfo    string  `json:"extra_info,omitempty"`
}

// MedalShowcaseItem represents an awarded medal or achievement.
type MedalShowcaseItem struct {
	SourceID   int32  `json:"source_id,omitempty"`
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
	BloodiestRound   RecordRound `json:"bloodiest_round"`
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
	HasPrevYear      bool        `json:"has_prev_year"`
	PrevYear         int         `json:"prev_year"`
	PrevYearRounds   int         `json:"prev_year_rounds"`
	RoundsDeltaPct   float64     `json:"rounds_delta_pct"`
	PrevYearAvgCrew  int         `json:"prev_year_avg_crew"`
	AvgCrewDeltaPct  float64     `json:"avg_crew_delta_pct"`
	UniqueCharacters int         `json:"unique_characters"`
	UniqueAntagCkeys int         `json:"unique_antag_ckeys"`
}

// BlastFootprint stores nominal game ranges, before caps and obstruction.
type BlastFootprint struct {
	RoundID  int32  `json:"round_id"`
	Date     string `json:"date"`
	Time     string `json:"time,omitempty"`
	Matches  int    `json:"matches"`
	X        int    `json:"x"`
	Y        int    `json:"y"`
	Z        int    `json:"z"`
	Map      string `json:"map"`
	ImageURL string `json:"image_url,omitempty"`
	Dev      int    `json:"dev"`
	Heavy    int    `json:"heavy"`
	Light    int    `json:"light"`
}

// ServerChaosEconomy holds station-wide destruction & production stats.
type ServerChaosEconomy struct {
	MedianBlast        *BlastFootprint    `json:"median_blast,omitempty"`
	Blast              *BlastFootprint    `json:"blast,omitempty"`
	PerShift           map[string]float64 `json:"per_shift"`
	PreviousPerShift   map[string]float64 `json:"previous_per_shift"`
	NukedCount         int                `json:"nuked_count"`
	NarsieCount        int                `json:"narsie_count"`
	TotalDeaths        int                `json:"total_deaths"`
	SuicidesCount      int                `json:"suicides_count"`
	ExplosionsCount    int                `json:"explosions_count"`
	BigExplosionsCount int                `json:"big_explosions_count"`
	EMPsCount          int                `json:"emps_count"`
	OreMined           int64              `json:"ore_mined"`
	StuffShipped       int64              `json:"stuff_shipped"`
	StuffHarvested     int64              `json:"stuff_harvested"`
	ResearchDone       int64              `json:"research_done"`
	FoodEaten          int64              `json:"food_eaten"`
	MealsCooked        int64              `json:"meals_cooked"`
	MessUncleaned      int64              `json:"mess_uncleaned"`
	PowerLossEvents    int64              `json:"power_loss_events"`
	EventsEndured      int64              `json:"events_endured"`
	ClownAbuse         int64              `json:"clown_abuse"`
	ClownAbuseMax      int64              `json:"clown_abuse_max"`
	MedalsAwarded      int                `json:"medals_awarded"`
	AchievementsGot    int                `json:"achievements_got"`
	AnomaliesDestroyed int64              `json:"anomalies_destroyed"`
	OpsKilled          int64              `json:"ops_killed"`
	DeadCommand        int64              `json:"dead_command"`
	RoundsWithCaptain  int                `json:"rounds_with_captain"`
	CaptainlessPct     float64            `json:"captainless_pct"`
	FaxesSent          int                `json:"faxes_sent"`
	FaxesAnswered      int                `json:"faxes_answered"`
	StationAnnounces   int                `json:"station_announces"`
	UniqueCommits      int                `json:"unique_commits"`
	UniqueTestMerges   int                `json:"unique_test_merges"`
	BloodiestRound     RecordRound        `json:"bloodiest_round"`
	BiggestExplosion   RecordRound        `json:"biggest_explosion"`
}

// MapHeatLayer holds Z=2 death, explosion, and EMP points for a single station map.
type MapHeatLayer struct {
	MapKey               string           `json:"map_key"`
	Title                string           `json:"title"`
	ImageURL             string           `json:"image_url"`
	TotalDeaths          int              `json:"total_deaths"`
	TotalAntagDeaths     int              `json:"total_antag_deaths"`
	TotalSecDeaths       int              `json:"total_sec_deaths"`
	TotalExplodes        int              `json:"total_explodes"`
	TotalHeavyExplodes   int              `json:"total_heavy_explodes"`
	TotalEMPs            int              `json:"total_emps"`
	DeadliestTile        HeatPoint        `json:"deadliest_tile"`
	DeathPoints          []HeatPoint      `json:"death_points"`
	AntagDeathPoints     []HeatPoint      `json:"antag_death_points"`
	SecDeathPoints       []HeatPoint      `json:"sec_death_points"`
	ExplosionPoints      []HeatPoint      `json:"explosion_points"`
	HeavyExplosionPoints []HeatPoint      `json:"heavy_explosion_points"`
	EMPPoints            []HeatPoint      `json:"emp_points"`
	DeathHotspots        []HotspotZone    `json:"death_hotspots"`
	AntagHotspots        []HotspotZone    `json:"antag_hotspots"`
	SecHotspots          []HotspotZone    `json:"sec_hotspots"`
	ExplosionHotspots    []HotspotZone    `json:"explosion_hotspots"`
	HeavyExpHotspots     []HotspotZone    `json:"heavy_exp_hotspots"`
	EMPHotspots          []HotspotZone    `json:"emp_hotspots"`
	Safety               MapSafetyProfile `json:"safety"`
}

// ServerHeatmap holds station Z=2 death, explosion, and EMP points across supported maps.
type ServerHeatmap struct {
	MapName          string             `json:"map_name"`
	TotalBoxDeaths   int                `json:"total_box_deaths"`
	TotalBoxExplodes int                `json:"total_box_explodes"`
	TotalBoxEMPs     int                `json:"total_box_emps"`
	DeadliestTile    HeatPoint          `json:"deadliest_tile"`
	DeathPoints      []HeatPoint        `json:"death_points"`
	ExplosionPoints  []HeatPoint        `json:"explosion_points"`
	EMPPoints        []HeatPoint        `json:"emp_points"`
	Maps             []MapHeatLayer     `json:"maps"`
	ShiftTimeline    ShiftHazardProfile `json:"shift_timeline"`
}

// StealTargetStat tracks popularity and success rate of Syndicate steal objectives.
type StealTargetStat struct {
	Name        string  `json:"name"`
	Attempts    int     `json:"attempts"`
	Successes   int     `json:"successes"`
	SuccessRate float64 `json:"success_rate"`
}

// ServerAntagMeta aggregates antagonists performance and purchases.
type ServerAntagMeta struct {
	TotalAntagRounds int               `json:"total_antag_rounds"`
	TeamFactions     []AntagStat       `json:"team_factions"`
	SoloRoles        []AntagStat       `json:"solo_roles"`
	TopUplinkItems   []PurchaseStat    `json:"top_uplink_items"`
	TopLingPowers    []PurchaseStat    `json:"top_ling_powers"`
	TopWizardSpells  []PurchaseStat    `json:"top_wizard_spells"`
	Cult             CultSummary       `json:"cult"`
	TopStealTargets  []StealTargetStat `json:"top_steal_targets"`
	IanMeatCount     int               `json:"ian_meat_count"`
}

// CustomPollItem represents a notable admin/custom end-round vote.
type CustomPollItem struct {
	RoundID     int32  `json:"round_id"`
	Date        string `json:"date"`
	Question    string `json:"question"`
	Winner      string `json:"winner"`
	TotalVoters int    `json:"total_voters"`
}

// RatingStat holds the average score for a feedback rating category.
type RatingStat struct {
	Key    string  `json:"key"`
	Name   string  `json:"name"`
	Avg    float64 `json:"avg"`
	Rounds int     `json:"rounds"`
}

// ModeRatingStat holds average generic_rating for a game mode.
type ModeRatingStat struct {
	Mode   string  `json:"mode"`
	Avg    float64 `json:"avg"`
	Rounds int     `json:"rounds"`
}

// ServerDemocracyRatings aggregates end-round votes, custom polls, and player ratings.
type ServerDemocracyRatings struct {
	TransferTotal       int              `json:"transfer_total"`
	TransferEnd         int              `json:"transfer_end"`
	TransferContinue    int              `json:"transfer_continue"`
	TransferContinuePct float64          `json:"transfer_continue_pct"`
	ModeVotes           []NameCount      `json:"mode_votes"`
	CustomPolls         []CustomPollItem `json:"custom_polls"`
	Ratings             []RatingStat     `json:"ratings"`
	BestRatedModes      []ModeRatingStat `json:"best_rated_modes"`
	WorstRatedModes     []ModeRatingStat `json:"worst_rated_modes"`
	TopRatedRounds      []RecordRound    `json:"top_rated_rounds"`
}

// JobDangerStat tracks death and survival rates per station role.
type JobDangerStat struct {
	Job          string  `json:"job"`
	Department   string  `json:"department"`
	Shifts       int     `json:"shifts"`
	Deaths       int     `json:"deaths"`
	DeathRate    float64 `json:"death_rate"`
	SurvivalRate float64 `json:"survival_rate,omitempty"`
}

// ServerHallOfFame aggregates leaderboards, records, and memorable moments.
type ServerHallOfFame struct {
	JobLeaders       []JobLeaderboard        `json:"job_leaders,omitempty"`
	Nominations      []NominationLeaderboard `json:"nominations,omitempty"`
	TopWorkaholics   []NameCount             `json:"top_workaholics"`
	TopVictims       []NameCount             `json:"top_victims"`
	TopKillers       []NameCount             `json:"top_killers"`
	BestWinrateCkey  []AntagStat             `json:"best_winrate_ckeys"`
	MostActiveAntag  []AntagStat             `json:"most_active_antags"`
	RichestShift     RecordRound             `json:"richest_shift"`
	MostDamaged      RecordRound             `json:"most_damaged"`
	Species          []NameCount             `json:"species"`
	Departments      []NameCount             `json:"departments"`
	Medals           []MedalShowcaseItem     `json:"medals"`
	Achievements     []MedalShowcaseItem     `json:"achievements"`
	LastPhrases      []QuoteItem             `json:"last_phrases"`
	TotalLastPhrases int                     `json:"total_last_phrases"`
	CentcommVerdicts []NameCount             `json:"centcomm_verdicts"`
	TopCaptains      []NameCount             `json:"top_captains"`
	DeadliestJobs    []JobDangerStat         `json:"deadliest_jobs"`
	SafestJobs       []JobDangerStat         `json:"safest_jobs"`
}

// RoundReliability summarizes total server rounds, uptime, crashes, and end-of-round online from erro_round/erro_feedback.
type RoundReliability struct {
	TotalStarted      int     `json:"total_started"`
	ProperCompletions int     `json:"proper_completions"`
	NukeCompletions   int     `json:"nuke_completions"`
	RestartVotes      int     `json:"restart_votes"`
	AdminReboots      int     `json:"admin_reboots"`
	GracefulShutdowns int     `json:"graceful_shutdowns"`
	ServerCrashes     int     `json:"server_crashes"`
	UptimePct         float64 `json:"uptime_pct"`
	AvgLobbyMin       float64 `json:"avg_lobby_min"`
	AvgEndClients     float64 `json:"avg_end_clients"`
	AvgEndGhosts      float64 `json:"avg_end_ghosts"`
	GhostSharePct     float64 `json:"ghost_share_pct"`
}

// RadioTelemetry summarizes radio channel traffic, PDA messages, and request consoles.
type RadioTelemetry struct {
	TotalRadioMsgs     int         `json:"total_radio_msgs"`
	PDAMessages        int         `json:"pda_messages"`
	RequestConsoleMsgs int         `json:"request_console_msgs"`
	Channels           []NameCount `json:"channels"`
}

// ChemicalTelemetry summarizes station chemical reactions brewed during the year.
type ChemicalTelemetry struct {
	TotalUnits      int         `json:"total_units"`
	TeaUnits        int         `json:"tea_units"`
	RamenUnits      int         `json:"ramen_units"`
	BicaridineUnits int         `json:"bicaridine_units"`
	TopChemicals    []NameCount `json:"top_chemicals"`
}

// RoboticsTelemetry summarizes cyborg construction, modules, AIs, and exosuit mechs.
type RoboticsTelemetry struct {
	FramesBuilt   int         `json:"frames_built"`
	CyborgsBorn   int         `json:"cyborgs_born"`
	MMIsFilled    int         `json:"mmis_filled"`
	AIsCreated    int         `json:"ais_created"`
	TotalMechs    int         `json:"total_mechs"`
	CyborgModules []NameCount `json:"cyborg_modules"`
	MechsBuilt    []NameCount `json:"mechs_built"`
}

// LobbyTelemetry summarizes ready-player job demand and lobby job-ban counts.
type LobbyTelemetry struct {
	TotalDemand int         `json:"total_demand"`
	TopDemand   []NameCount `json:"top_demand"`
	TopBanned   []NameCount `json:"top_banned"`
}

// NuclearWarEvent captures a formal NUCLEAR_WAR declaration from erro_feedback.
type NuclearWarEvent struct {
	RoundID int32  `json:"round_id"`
	Ckey    string `json:"ckey"`
	Label   string `json:"label"`
}

// StationCultureTelemetry summarizes alerts, ERT, religions, arcade, newscaster, disposals, and cargo exports.
type StationCultureTelemetry struct {
	BlueAlerts         int               `json:"blue_alerts"`
	GreenAlerts        int               `json:"green_alerts"`
	RedAlerts          int               `json:"red_alerts"`
	ERTDispatches      int               `json:"ert_dispatches"`
	AhelpsHandled      int               `json:"ahelps_handled"`
	LegcuffEvents      int               `json:"legcuff_events"`
	DisposalFlushes    int               `json:"disposal_flushes"`
	NewscasterChannels int               `json:"newscaster_channels"`
	NewscasterStories  int               `json:"newscaster_stories"`
	NewspapersPrinted  int               `json:"newspapers_printed"`
	ArcadeWinsNormal   int               `json:"arcade_wins_normal"`
	ArcadeWinsEmagged  int               `json:"arcade_wins_emagged"`
	ArcadeLossesTotal  int               `json:"arcade_losses_total"`
	CargoExportItems   int               `json:"cargo_export_items"`
	CargoExportCredits int               `json:"cargo_export_credits"`
	TopReligions       []NameCount       `json:"top_religions"`
	TopDeities         []NameCount       `json:"top_deities"`
	NuclearWars        []NuclearWarEvent `json:"nuclear_wars"`
}

// ArenaKDStat holds K/D standings for a post-round EORG Deathmatch Arena gladiator.
type ArenaKDStat struct {
	Ckey   string  `json:"ckey"`
	Kills  int     `json:"kills"`
	Deaths int     `json:"deaths"`
	KD     float64 `json:"kd"`
}

// ServerArenaStats holds server-wide post-round EORG Deathmatch Arena stats.
type ServerArenaStats struct {
	TotalDeaths      int           `json:"total_deaths"`
	TotalKills       int           `json:"total_kills"`
	UniqueGladiators int           `json:"unique_gladiators"`
	TopKillers       []NameCount   `json:"top_killers"`
	TopVictims       []NameCount   `json:"top_victims"`
	TopKD            []ArenaKDStat `json:"top_kd"`
}

// ServerTelemetry aggregates blackbox/game-server metrics from erro_round, erro_feedback, and erro_death.
type ServerTelemetry struct {
	ArchivedAt     string                  `json:"archived_at,omitempty"`
	Available      bool                    `json:"available"`
	Source         string                  `json:"source,omitempty"`
	Reliability    RoundReliability        `json:"reliability"`
	Radio          RadioTelemetry          `json:"radio"`
	Chemicals      ChemicalTelemetry       `json:"chemicals"`
	Robotics       RoboticsTelemetry       `json:"robotics"`
	Lobby          LobbyTelemetry          `json:"lobby"`
	Culture        StationCultureTelemetry `json:"culture"`
	DeadliestRooms []NameCount             `json:"deadliest_rooms"`
	Arena          ServerArenaStats        `json:"arena"`
}

// ServerWrappedResponse is the complete payload for the server year-in-review.
type ServerWrappedResponse struct {
	Community       *errodb.CommunityStats `json:"community,omitempty"`
	Year            int                    `json:"year"`
	GeneratedAt     string                 `json:"generated_at"`
	Overview        ServerOverview         `json:"overview"`
	MonthlyActivity []MonthlyStat          `json:"monthly_activity"`
	HourlyActivity  []HourlyStat           `json:"hourly_activity"`
	Servers         []NameCount            `json:"servers"`
	TopMaps         []NameCount            `json:"top_maps"`
	TopModes        []NameCount            `json:"top_modes"`
	Chronicles      []ChronicleItem        `json:"chronicles"`
	ChaosEconomy    ServerChaosEconomy     `json:"chaos_and_economy"`
	Heatmap         ServerHeatmap          `json:"heatmap"`
	Telemetry       ServerTelemetry        `json:"telemetry"`
	AntagMeta       ServerAntagMeta        `json:"antag_meta"`
	Democracy       ServerDemocracyRatings `json:"democracy"`
	HallOfFame      ServerHallOfFame       `json:"hall_of_fame"`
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

type PortraitPersona struct {
	Gender  string `json:"gender"`
	Name    string `json:"name"`
	Species string `json:"species"`
	Job     string `json:"job"`
}

// PlayerCharactersResponse is returned by character discovery for a ckey.
type PlayerCharactersResponse struct {
	YearPersona  *PortraitPersona      `json:"year_persona,omitempty"`
	AllPersona   *PortraitPersona      `json:"all_persona,omitempty"`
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

// OmniboxCkeyItem represents a ckey match in the unified search omnibox.
type OmniboxCkeyItem struct {
	Ckey        string `json:"ckey"`
	AntagRounds int    `json:"antag_rounds"`
	MMR         int32  `json:"mmr"`
}

// OmniboxResponse returns both ckey and crew character matches for a single search query.
type OmniboxResponse struct {
	Ckeys      []OmniboxCkeyItem     `json:"ckeys"`
	Characters []CharacterSearchItem `json:"characters"`
}

// CharacterBio holds descriptive character metadata for the player's main persona.
type CharacterBio struct {
	SourceID      int32  `json:"source_id,omitempty"`
	Name          string `json:"name"`
	Species       string `json:"species"`
	Gender        string `json:"gender"`
	Age           int    `json:"age"`
	FlavorPreview string `json:"flavor_preview"`
}

// PercentileBadge highlights how a player ranks against peers in the same year.
type PercentileBadge struct {
	Label      string `json:"label"`
	TopPct     int    `json:"top_pct"`
	Icon       string `json:"icon"`
	Rank       int    `json:"rank,omitempty"`
	Peers      int    `json:"peers,omitempty"`
	Theme      string `json:"theme,omitempty"`
	SharedWith int    `json:"shared_with,omitempty"`
}

// PlayerRankingItem represents a comparative leaderboard standing against all peers in the year.
type PlayerRankingItem struct {
	Citation     string  `json:"citation,omitempty"`
	Category     string  `json:"category"` // "job", "dept", "crew", "combat", "social", "antag"
	Title        string  `json:"title"`    // e.g. "Должность: Капитан"
	Icon         string  `json:"icon"`
	Theme        string  `json:"theme"`        // "gold", "nt", "medbay", "syndicate"
	ValueLabel   string  `json:"value_label"`  // e.g. "50 смен"
	Rank         int     `json:"rank"`         // 1-based rank
	TotalPeers   int     `json:"total_peers"`  // qualified peer count
	TopPct       int     `json:"top_pct"`      // 1..100 ("Топ-X%")
	BeatPct      int     `json:"beat_pct"`     // 0..100 ("Обошёл X% игроков")
	LeaderLabel  string  `json:"leader_label"` // e.g. "Среднее: 4.8 · Лидер: 50 (Vladimir Lazarev)" / "(alphastrike9)"
	Score        float64 `json:"-"`            // internal sorting priority
	ShortTitle   string  `json:"-"`            // concise label for badges & archetypes
	RawValue     int     `json:"-"`            // numeric value for threshold checks
	SubKey       string  `json:"-"`            // raw job/role key if applicable
	IsSoleLeader bool    `json:"-"`            // true iff uniquely #1 in the underlying distribution
	AllowCrown   bool    `json:"-"`            // true iff standing is eligible for #1/#2/#3 archetypes
	SharedWith   int     `json:"shared_with,omitempty"`
}

// PeerBenchmark compares the player's metric against the station average and #1 record.
type PeerBenchmark struct {
	Label       string  `json:"label"`
	PlayerVal   float64 `json:"player_val"`
	PlayerText  string  `json:"player_text"`
	AvgVal      float64 `json:"avg_val"`
	AvgText     string  `json:"avg_text"`
	LeaderVal   float64 `json:"leader_val"`
	LeaderText  string  `json:"leader_text"`
	DiffFromAvg string  `json:"diff_from_avg"`
	IsAboveAvg  bool    `json:"is_above_avg"`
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
	TotalLeaves      int `json:"total_leaves"`
	Cryopod          int `json:"cryopod"`
	GhostedInCryo    int `json:"ghosted_in_cryo"`
	Ghosted          int `json:"ghosted"`
	Disconnected     int `json:"disconnected"`
	EarlyLeaverCount int `json:"early_leaver_count"`
	StayedUntilEnd   int `json:"stayed_until_end"`
}

// PlayerCrewDossier holds regular crew shift statistics.
type PlayerCrewDossier struct {
	TotalShifts      int                 `json:"total_shifts"`
	ActiveDays       int                 `json:"active_days"`
	FavoriteDaytime  string              `json:"favorite_daytime"`
	FavoriteSpecies  string              `json:"favorite_species"`
	SurvivalRate     float64             `json:"survival_rate"`
	AnnouncesCount   int                 `json:"announces_count"`
	FaxesCount       int                 `json:"faxes_count"`
	AnnounceSamples  []QuoteItem         `json:"announce_samples"`
	RichestCount     int                 `json:"richest_count"`
	BestCash         float64             `json:"best_cash"`
	MostDamagedCount int                 `json:"most_damaged_count"` // Positive damage credits, at most one per round.
	WorstDamage      int                 `json:"worst_damage"`
	UniqueJobsCount  int                 `json:"unique_jobs_count"`
	CaptainFinishes  int                 `json:"captain_finishes"`
	TopJobs          []NameCount         `json:"top_jobs"`
	AllJobs          []NameCount         `json:"-"`
	Departments      []NameCount         `json:"departments"`
	LeaveProfile     LeaveProfile        `json:"leave_profile"`
	Monthly          []PlayerMonthlyStat `json:"monthly"`
	CombatBuddies    []NameCount         `json:"combat_buddies"`
	FavoriteBio      CharacterBio        `json:"favorite_bio"`
}

// PlayerAnnouncesResponse holds a paginated list of player announcements and faxes.
type PlayerAnnouncesResponse struct {
	Year           int         `json:"year"`
	Ckey           string      `json:"ckey,omitempty"`
	Characters     []string    `json:"characters"`
	Kind           string      `json:"kind"`
	Total          int         `json:"total"`
	AnnouncesCount int         `json:"announces_count"`
	FaxesCount     int         `json:"faxes_count"`
	Offset         int         `json:"offset"`
	Limit          int         `json:"limit"`
	HasMore        bool        `json:"has_more"`
	Items          []QuoteItem `json:"items"`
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

// PlayerDeathMapLayer holds Z=2 personal death points for a single station map.
type PlayerDeathMapLayer struct {
	MapKey      string        `json:"map_key"`
	Title       string        `json:"title"`
	ImageURL    string        `json:"image_url"`
	TotalDeaths int           `json:"total_deaths"`
	Points      []HeatPoint   `json:"points"`
	Hotspots    []HotspotZone `json:"hotspots"`
}

// PlayerDeathDossier holds personal death & Nemesis stats.
type PlayerDeathDossier struct {
	TotalDeaths   int                   `json:"total_deaths"`
	RoundsDied    int                   `json:"rounds_died"`
	Suicides      int                   `json:"suicides"`
	SelfKills     int                   `json:"self_kills"`
	KillsTotal    int                   `json:"kills_total"`
	MainCause     string                `json:"main_cause"`
	Damage        DamageBreakdown       `json:"damage"`
	TopNemesis    []NameCount           `json:"top_nemesis"`
	TopVictims    []NameCount           `json:"top_victims"`
	AvgDeathMin   int                   `json:"avg_death_min"`
	FastestDeath  RecordRound           `json:"fastest_death"`
	DeathMapTitle string                `json:"death_map_title"`
	DeathMapImage string                `json:"death_map_image"`
	DeathPoints   []HeatPoint           `json:"death_points"`
	DeathMaps     []PlayerDeathMapLayer `json:"death_maps"`
	TopDeathRooms []NameCount           `json:"top_death_rooms"`
	LastPhrases   []QuoteItem           `json:"last_phrases"`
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
	AntagRounds     int            `json:"antag_rounds"`
	ScoredRounds    int            `json:"scored_rounds"`
	Wins            int            `json:"wins"`
	Winrate         float64        `json:"winrate"`
	YearMMRDelta    int            `json:"year_mmr_delta"`
	TotalObjectives int            `json:"total_objectives"`
	CompletedObjs   int            `json:"completed_objectives"`
	ObjectiveRate   float64        `json:"objective_rate"`
	TotalTCSpent    int            `json:"total_tc_spent"`
	LingVictims     int            `json:"ling_victims"`
	TopRoles        []AntagStat    `json:"top_roles"`
	TopUplinkItems  []PurchaseStat `json:"top_uplink_items"`
	TopLingPowers   []PurchaseStat `json:"top_ling_powers"`
	TopWizardSpells []PurchaseStat `json:"top_wizard_spells"`
}

// PlayerArenaDossier holds personal post-round EORG Deathmatch Arena stats keyed by ckey.
type PlayerArenaDossier struct {
	Kills           int         `json:"kills"`
	Deaths          int         `json:"deaths"`
	SelfKills       int         `json:"self_kills"`
	KDRatio         float64     `json:"kd_ratio"`
	KillsSharedWith int         `json:"kills_shared_with,omitempty"`
	KillsRank       int         `json:"kills_rank,omitempty"`
	KillsTopPct     int         `json:"kills_top_pct,omitempty"`
	KillsPeers      int         `json:"kills_peers,omitempty"`
	TopNemesis      []NameCount `json:"top_nemesis"`
	TopVictims      []NameCount `json:"top_victims"`
}

// PlayerWrappedResponse is the complete payload for the personal year-in-review.
type PlayerWrappedResponse struct {
	DisputedName bool                  `json:"disputed_name,omitempty"` // Several owners in this year. No keyed role or damage credit attribution.
	Year         int                   `json:"year"`
	Ckey         string                `json:"ckey"`
	MMR          int32                 `json:"mmr"`
	Characters   []string              `json:"characters"`
	HasCrewData  bool                  `json:"has_crew_data"`
	HasAntagData bool                  `json:"has_antag_data"`
	HasArenaData bool                  `json:"has_arena_data"`
	Archetype    PlayerArchetype       `json:"archetype"`
	Percentiles  []PercentileBadge     `json:"percentiles"`
	Rankings     []PlayerRankingItem   `json:"rankings"`
	Benchmarks   []PeerBenchmark       `json:"benchmarks"`
	Crew         PlayerCrewDossier     `json:"crew"`
	Deaths       PlayerDeathDossier    `json:"deaths"`
	Arena        PlayerArenaDossier    `json:"arena"`
	Targeted     PlayerTargetedDossier `json:"targeted"`
	Antag        PlayerAntagDossier    `json:"antag"`
}

// ServerPhrasesFeedResponse returns a deterministic seeded page of all unique last words for a year.
type ServerPhrasesFeedResponse struct {
	Year       int         `json:"year"`
	Seed       string      `json:"seed"`
	Offset     int         `json:"offset"`
	NextOffset int         `json:"next_offset"`
	Limit      int         `json:"limit"`
	Total      int         `json:"total"`
	HasMore    bool        `json:"has_more"`
	Items      []QuoteItem `json:"items"`
}

// ServerAnnouncesFeedResponse returns a deterministic seeded page of station faxes and announcements for a year.
type ServerAnnouncesFeedResponse struct {
	Year           int         `json:"year"`
	Kind           string      `json:"kind"`
	Seed           string      `json:"seed"`
	Offset         int         `json:"offset"`
	NextOffset     int         `json:"next_offset"`
	Limit          int         `json:"limit"`
	Total          int         `json:"total"`
	AllCount       int         `json:"all_count"`
	AnnouncesCount int         `json:"announces_count"`
	FaxesCount     int         `json:"faxes_count"`
	CentcommCount  int         `json:"centcomm_count"`
	HasMore        bool        `json:"has_more"`
	Items          []QuoteItem `json:"items"`
}
