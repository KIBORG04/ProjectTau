package errodb

import "time"

// OnlineRound represents a completed round with end-of-round player count for online_stats.
type OnlineRound struct {
	ID            int
	StartDatetime time.Time
	EndDatetime   time.Time
	ServerPort    int
	Players       int
}

// RoundRow holds a single record from erro_round.
type RoundRow struct {
	ID             int
	InitAt         time.Time
	StartAt        time.Time
	EndAt          time.Time
	ShutdownAt     time.Time
	HasInit        bool
	HasStart       bool
	HasEnd         bool
	HasShutdown    bool
	ServerPort     int
	GameMode       string
	GameModeResult string
	EndState       string
	MapName        string
}

// FeedbackRow holds a single record from erro_feedback.
type FeedbackRow struct {
	RoundID  int
	Time     time.Time
	VarName  string
	VarValue int
	Details  string
}

// DeathRow holds a single record from erro_death.
type DeathRow struct {
	Tod     time.Time
	Pod     string
	Coord   string
	Job     string
	Special string
	Name    string
	Laname  string
	Brute   int
	Brain   int
	Fire    int
	Oxy     int
}

// YearRawData contains all erro_* records for a single calendar year.
type YearRawData struct {
	Community CommunityStats
	Year      int
	Source    string // "csv" or "mysql"
	Rounds    []RoundRow
	Feedback  []FeedbackRow
	Deaths    []DeathRow
}
