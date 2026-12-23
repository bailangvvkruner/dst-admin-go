package model

import (
	"time"

	"gorm.io/gorm"
)

type AutoCheck struct {
	gorm.Model
	Name         string `json:"name"`
	ClusterName  string `json:"clusterName"`
	LevelName    string `json:"levelName"`
	Uuid         string `json:"uuid"`
	Enable       int    `json:"enable"`
	Announcement string `json:"announcement"`
	Times        int    `json:"times"`
	Sleep        int    `json:"sleep"`
	Interval     int    `json:"interval"`
	CheckType    string `json:"checkType"`

	// IdleDays is the number of consecutive days without any online player
	// before the IDLE_RESET task resets the world.
	IdleDays int `json:"idleDays"`

	// LastActiveAt records the last time a real player was seen online, and
	// LastResetAt records the last automatic idle reset. They are maintained
	// by the auto-check service, not by the settings UI.
	LastActiveAt *time.Time `json:"lastActiveAt,omitempty"`
	LastResetAt  *time.Time `json:"lastResetAt,omitempty"`
}
