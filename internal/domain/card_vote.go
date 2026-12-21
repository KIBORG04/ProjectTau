package domain

import "time"

// CardVote is one anonymous ballot. A rollback keeps its unique slot occupied.
type CardVote struct {
	ID        int64     `gorm:"primaryKey"`
	Kind      string    `gorm:"size:16;not null;uniqueIndex:card_ballot"`
	SourceID  int32     `gorm:"not null;uniqueIndex:card_ballot"`
	Voter     string    `gorm:"size:64;not null;uniqueIndex:card_ballot"`
	Network   string    `gorm:"size:64;not null;index:card_network_time"`
	CreatedAt time.Time `gorm:"not null;index:card_network_time"`
	Value     int16     `gorm:"not null;check:value IN (-1,1)"`
	Revoked   bool      `gorm:"not null;default:false"`
}

// One installation key shared between application instances and restarts.
type CardVoteKey struct {
	ID     int    `gorm:"primaryKey;autoIncrement:false"`
	Secret string `gorm:"not null"`
}
