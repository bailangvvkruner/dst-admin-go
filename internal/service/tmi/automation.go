package tmi

import (
	"dst-admin-go/internal/model"
	"encoding/json"
	"fmt"
	"log"
	"strings"
	"time"

	"github.com/robfig/cron/v3"
)

type CommandRequest struct {
	LevelName string `json:"levelName"`
	CmdType   string `json:"cmdType"`
	UID       string `json:"uid,omitempty"`
	Prefab    string `json:"prefab,omitempty"`
	Num       int    `json:"num,omitempty"`
	Message   string `json:"message,omitempty"`
	Command   string `json:"command,omitempty"`
	DelayMs   int    `json:"delayMs,omitempty"`
}

type AutomationAction struct {
	CmdType string `json:"cmdType"`
	UID     string `json:"uid,omitempty"`
	Prefab  string `json:"prefab,omitempty"`
	Num     int    `json:"num,omitempty"`
	Message string `json:"message,omitempty"`
	Command string `json:"command,omitempty"`
	DelayMs int    `json:"delayMs,omitempty"`
}

type AutomationInput struct {
	Name      string             `json:"name"`
	LevelName string             `json:"levelName"`
	TargetUID string             `json:"targetUID,omitempty"`
	Cron      string             `json:"cron"`
	Enabled   bool               `json:"enabled"`
	Actions   []AutomationAction `json:"actions"`
}

type AutomationView struct {
	ID          uint               `json:"id"`
	ClusterName string             `json:"clusterName"`
	Name        string             `json:"name"`
	LevelName   string             `json:"levelName"`
	TargetUID   string             `json:"targetUID"`
	Cron        string             `json:"cron"`
	Enabled     bool               `json:"enabled"`
	Actions     []AutomationAction `json:"actions"`
	LastRunAt   *time.Time         `json:"lastRunAt"`
	LastStatus  string             `json:"lastStatus"`
	LastError   string             `json:"lastError"`
	NextRunAt   *time.Time         `json:"nextRunAt,omitempty"`
}

func normalizeCron(expr string) string {
	fields := strings.Fields(strings.TrimSpace(expr))
	if len(fields) > 0 && (strings.HasPrefix(fields[0], "TZ=") || strings.HasPrefix(fields[0], "CRON_TZ=")) {
		fields = fields[1:]
	}
	return strings.Join(fields, " ")
}

func validateAutomationInput(input *AutomationInput) error {
	input.Name = strings.TrimSpace(input.Name)
	if input.Name == "" {
		return fmt.Errorf("任务名称不能为空")
	}
	if len(input.Name) > 100 {
		return fmt.Errorf("任务名称过长")
	}
	input.LevelName = strings.TrimSpace(input.LevelName)
	if !safeWorldName(input.LevelName) {
		return fmt.Errorf("无效的世界名称")
	}
	if len(input.Actions) == 0 {
		return fmt.Errorf("至少需要一条指令")
	}
	if len(input.Actions) > 30 {
		return fmt.Errorf("指令数量过多（最多 30 条）")
	}
	expr := normalizeCron(input.Cron)
	if expr == "" {
		return fmt.Errorf("cron 表达式不能为空")
	}
	if _, err := cron.ParseStandard(expr); err != nil {
		return fmt.Errorf("cron 表达式格式错误: %v", err)
	}
	input.Cron = expr
	if len(input.TargetUID) > 80 || !safeUIDRe.MatchString(input.TargetUID) {
		return fmt.Errorf("无效的目标玩家 UID")
	}
	for i := range input.Actions {
		a := &input.Actions[i]
		a.CmdType = strings.TrimSpace(a.CmdType)
		a.Prefab = strings.TrimSpace(a.Prefab)
		a.UID = strings.TrimSpace(a.UID)
		if a.CmdType == "" {
			return fmt.Errorf("第 %d 条指令缺少类型", i+1)
		}
		if a.DelayMs < 0 {
			a.DelayMs = 0
		}
		if a.DelayMs > 60000 {
			a.DelayMs = 60000
		}
		if a.Num < 0 {
			a.Num = 0
		}
		// 校验指令参数；使用空 catalog 做基础校验
		if _, _, err := (&Service{}).buildCommand(nil, CommandRequest{
			LevelName: input.LevelName,
			CmdType:   a.CmdType,
			UID:       a.UID,
			Prefab:    a.Prefab,
			Num:       a.Num,
			Message:   a.Message,
			Command:   a.Command,
		}); err != nil {
			return fmt.Errorf("第 %d 条指令无效: %v", i+1, err)
		}
	}
	return nil
}

func encodeActions(actions []AutomationAction) string {
	b, err := json.Marshal(actions)
	if err != nil {
		return "[]"
	}
	return string(b)
}

func decodeActions(raw string) []AutomationAction {
	var actions []AutomationAction
	if strings.TrimSpace(raw) == "" {
		return []AutomationAction{}
	}
	_ = json.Unmarshal([]byte(raw), &actions)
	if actions == nil {
		actions = []AutomationAction{}
	}
	return actions
}

func nextRunAt(expr string, enabled bool) *time.Time {
	if !enabled {
		return nil
	}
	expr = normalizeCron(expr)
	sched, err := cron.ParseStandard(expr)
	if err != nil {
		return nil
	}
	next := sched.Next(time.Now().In(automationLocation))
	return &next
}

func (s *Service) toAutomationView(task *model.TmiAutomation) AutomationView {
	return AutomationView{
		ID:          task.ID,
		ClusterName: task.ClusterName,
		Name:        task.Name,
		LevelName:   task.LevelName,
		TargetUID:   task.TargetUID,
		Cron:        task.Cron,
		Enabled:     task.Enabled,
		Actions:     decodeActions(task.Actions),
		LastRunAt:   task.LastRunAt,
		LastStatus:  task.LastStatus,
		LastError:   task.LastError,
		NextRunAt:   nextRunAt(task.Cron, task.Enabled),
	}
}

func (s *Service) ListAutomations(clusterName string) ([]AutomationView, error) {
	if s.db == nil {
		return []AutomationView{}, nil
	}
	var tasks []model.TmiAutomation
	if err := s.db.Where("cluster_name = ?", clusterName).Order("id ASC").Find(&tasks).Error; err != nil {
		return nil, err
	}
	result := make([]AutomationView, 0, len(tasks))
	for i := range tasks {
		result = append(result, s.toAutomationView(&tasks[i]))
	}
	return result, nil
}

func (s *Service) CreateAutomation(clusterName string, input AutomationInput) (*AutomationView, error) {
	if s.db == nil {
		return nil, fmt.Errorf("数据库不可用")
	}
	if err := validateWorldExists(s.resolver, clusterName, strings.TrimSpace(input.LevelName)); err != nil {
		return nil, err
	}
	if err := validateAutomationInput(&input); err != nil {
		return nil, err
	}
	task := model.TmiAutomation{
		ClusterName: clusterName,
		Name:        input.Name,
		LevelName:   input.LevelName,
		TargetUID:   strings.TrimSpace(input.TargetUID),
		Cron:        input.Cron,
		Enabled:     input.Enabled,
		Actions:     encodeActions(input.Actions),
	}
	if err := s.db.Create(&task).Error; err != nil {
		return nil, err
	}
	s.reloadAutomationScheduler()
	view := s.toAutomationView(&task)
	return &view, nil
}

func (s *Service) UpdateAutomation(clusterName string, id uint, input AutomationInput) (*AutomationView, error) {
	if s.db == nil {
		return nil, fmt.Errorf("数据库不可用")
	}
	var task model.TmiAutomation
	if err := s.db.Where("id = ? AND cluster_name = ?", id, clusterName).First(&task).Error; err != nil {
		return nil, fmt.Errorf("任务不存在")
	}
	if err := validateWorldExists(s.resolver, clusterName, strings.TrimSpace(input.LevelName)); err != nil {
		return nil, err
	}
	if err := validateAutomationInput(&input); err != nil {
		return nil, err
	}
	task.Name = input.Name
	task.LevelName = input.LevelName
	task.TargetUID = strings.TrimSpace(input.TargetUID)
	task.Cron = input.Cron
	task.Enabled = input.Enabled
	task.Actions = encodeActions(input.Actions)
	if err := s.db.Save(&task).Error; err != nil {
		return nil, err
	}
	s.reloadAutomationScheduler()
	view := s.toAutomationView(&task)
	return &view, nil
}

func (s *Service) SetAutomationEnabled(clusterName string, id uint, enabled bool) (*AutomationView, error) {
	if s.db == nil {
		return nil, fmt.Errorf("数据库不可用")
	}
	var task model.TmiAutomation
	if err := s.db.Where("id = ? AND cluster_name = ?", id, clusterName).First(&task).Error; err != nil {
		return nil, fmt.Errorf("任务不存在")
	}
	task.Enabled = enabled
	if err := s.db.Save(&task).Error; err != nil {
		return nil, err
	}
	s.reloadAutomationScheduler()
	view := s.toAutomationView(&task)
	return &view, nil
}

func (s *Service) DeleteAutomation(clusterName string, id uint) error {
	if s.db == nil {
		return fmt.Errorf("数据库不可用")
	}
	var task model.TmiAutomation
	if err := s.db.Where("id = ? AND cluster_name = ?", id, clusterName).First(&task).Error; err != nil {
		return fmt.Errorf("任务不存在")
	}
	if err := s.db.Delete(&task).Error; err != nil {
		return err
	}
	s.reloadAutomationScheduler()
	return nil
}

func (s *Service) RunAutomationNow(clusterName string, id uint) error {
	if s.db == nil {
		return fmt.Errorf("数据库不可用")
	}
	var task model.TmiAutomation
	if err := s.db.Where("id = ? AND cluster_name = ?", id, clusterName).First(&task).Error; err != nil {
		return fmt.Errorf("任务不存在")
	}
	return s.runAutomation(&task)
}

func (s *Service) runAutomation(task *model.TmiAutomation) error {
	s.runMu.Lock()
	defer s.runMu.Unlock()

	actions := decodeActions(task.Actions)
	start := time.Now()
	var runErr error
	for i, action := range actions {
		if action.DelayMs > 0 {
			time.Sleep(time.Duration(action.DelayMs) * time.Millisecond)
		}
		uid := action.UID
		if strings.TrimSpace(uid) == "" {
			uid = task.TargetUID
		}
		req := CommandRequest{
			LevelName: task.LevelName,
			CmdType:   action.CmdType,
			UID:       uid,
			Prefab:    action.Prefab,
			Num:       action.Num,
			Message:   action.Message,
			Command:   action.Command,
		}
		if err := s.Execute(task.ClusterName, req); err != nil {
			runErr = fmt.Errorf("第 %d 条指令失败: %v", i+1, err)
			break
		}
	}
	status := "success"
	errMsg := ""
	if runErr != nil {
		status = "error"
		errMsg = runErr.Error()
	}
	if s.db != nil {
		task.LastRunAt = &start
		task.LastStatus = status
		task.LastError = errMsg
		if err := s.db.Model(&model.TmiAutomation{}).Where("id = ?", task.ID).Updates(map[string]interface{}{
			"last_run_at": task.LastRunAt,
			"last_status": status,
			"last_error":  errMsg,
		}).Error; err != nil {
			log.Printf("更新 TMI 自动化任务状态失败: %v", err)
		}
	}
	return runErr
}

func (s *Service) reloadAutomationScheduler() {
	if s.db == nil || s.cron == nil {
		return
	}
	s.cronMu.Lock()
	defer s.cronMu.Unlock()
	for id, entryID := range s.entryIDs {
		s.cron.Remove(entryID)
		delete(s.entryIDs, id)
	}
	var tasks []model.TmiAutomation
	if err := s.db.Where("enabled = ?", true).Find(&tasks).Error; err != nil {
		log.Printf("加载 TMI 自动化任务失败: %v", err)
		return
	}
	for i := range tasks {
		task := tasks[i]
		expr := normalizeCron(task.Cron)
		if _, err := cron.ParseStandard(expr); err != nil {
			log.Printf("跳过 cron 无效的 TMI 自动化任务 #%d: %v", task.ID, err)
			continue
		}
		entryID, err := s.cron.AddFunc(expr, func() {
			var fresh model.TmiAutomation
			if err := s.db.Where("id = ?", task.ID).First(&fresh).Error; err != nil {
				log.Printf("TMI 自动化任务 #%d 已不存在: %v", task.ID, err)
				return
			}
			if !fresh.Enabled {
				return
			}
			go func() {
				if err := s.runAutomation(&fresh); err != nil {
					log.Printf("TMI 自动化任务 #%d (%s) 执行失败: %v", fresh.ID, fresh.Name, err)
				}
			}()
		})
		if err != nil {
			log.Printf("注册 TMI 自动化任务 #%d 失败: %v", task.ID, err)
			continue
		}
		s.entryIDs[task.ID] = entryID
	}
}
