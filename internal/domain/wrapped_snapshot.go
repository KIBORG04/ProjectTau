package domain

import "time"

// WrappedSnapshot stores precomputed gzip-compressed gob payloads for wrapped reports and ERRO bundles.
type WrappedSnapshot struct {
	Kind             string    `gorm:"primaryKey;size:32"`
	Year             int       `gorm:"primaryKey"`
	SchemaVersion    int       `gorm:"not null"`
	SourceMaxRoundID int32     `gorm:"not null"`
	SourceRoundCount int       `gorm:"not null"`
	SourceTag        string    `gorm:"size:128;not null"`
	Payload          []byte    `gorm:"type:bytea;not null"`
	UpdatedAt        time.Time `gorm:"not null"`
}
