package model

import "time"

// TmiAutomation 保存 TMI 控制台的自动化任务（cron 驱动的一组控制台指令）。
type TmiAutomation struct {
	ID          uint       `gorm:"primaryKey" json:"id"`
	CreatedAt   time.Time  `json:"createdAt"`
	UpdatedAt   time.Time  `json:"updatedAt"`
	ClusterName string     `gorm:"index" json:"clusterName"`
	Name        string     `json:"name"`
	LevelName   string     `json:"levelName"`
	TargetUID   string     `json:"targetUID"`
	Cron        string     `json:"cron"`
	Enabled     bool       `json:"enabled"`
	Actions     string     `gorm:"type:text" json:"actions"`
	LastRunAt   *time.Time `json:"lastRunAt"`
	LastStatus  string     `json:"lastStatus"`
	LastError   string     `json:"lastError"`
}
