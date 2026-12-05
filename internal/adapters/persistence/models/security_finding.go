package models

import "time"

// SecurityFinding tracks when each security check (code SEC-xxx) first failed,
// so the admin page can show how long it has been open against the urgency deadline.
// One row per check code; reopened (FirstSeen reset) after it has passed.
type SecurityFinding struct {
	Code       string     `gorm:"primaryKey;size:20" json:"code"`
	FirstSeen  time.Time  `gorm:"not null" json:"first_seen"`
	LastSeen   time.Time  `gorm:"not null" json:"last_seen"`
	LastStatus string     `gorm:"size:20;not null" json:"last_status"`
	ResolvedAt *time.Time `json:"resolved_at,omitempty"`
}

// TableName overrides GORM default
func (SecurityFinding) TableName() string {
	return "security_findings"
}
