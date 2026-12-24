package autoCheck

import (
	"fmt"
	"log"
	"os"
	"strings"
	"sync"
	"time"

	"dst-admin-go/internal/model"
	"dst-admin-go/internal/service/archive"
	"dst-admin-go/internal/service/backup"
	"dst-admin-go/internal/service/dstConfig"
	"dst-admin-go/internal/service/game"
	"dst-admin-go/internal/service/levelConfig"
	"dst-admin-go/internal/service/mod"
	"dst-admin-go/internal/service/player"
	"dst-admin-go/internal/service/update"

	"gorm.io/gorm"
)

const (
	CheckTypeUpdateGame = "UPDATE_GAME"
	CheckTypeLevelMod   = "LEVEL_MOD"
	CheckTypeLevelDown  = "LEVEL_DOWN"
	CheckTypeIdleReset  = "IDLE_RESET"
)

const (
	defaultInterval     = 5
	defaultIdleInterval = 10
	defaultIdleDays     = 7
	maxIdleDays         = 3650
	pollInterval        = 30 * time.Second
	initialDelay        = 10 * time.Second
)

// Service restores the automatic maintenance features of the panel:
// automatic game updates, mod update restarts and crashed-world recovery.
type Service struct {
	db            *gorm.DB
	gameProcess   game.Process
	updateService update.Update
	configService dstConfig.Config
	levelConfig   *levelConfig.LevelConfigUtils
	resolver      *archive.PathResolver
	modService    *mod.ModService
	playerService *player.PlayerService
	backupService *backup.BackupService

	lastRun  sync.Map // task key -> time.Time
	running  sync.Map // task key -> struct{}
	updateMu sync.Mutex
	wakeCh   chan struct{}
	stopCh   chan struct{}
}

func NewService(
	db *gorm.DB,
	gameProcess game.Process,
	updateService update.Update,
	configService dstConfig.Config,
	levelConfigUtils *levelConfig.LevelConfigUtils,
	resolver *archive.PathResolver,
	modService *mod.ModService,
	playerService *player.PlayerService,
	backupService *backup.BackupService,
) *Service {
	s := &Service{
		db:            db,
		gameProcess:   gameProcess,
		updateService: updateService,
		configService: configService,
		levelConfig:   levelConfigUtils,
		resolver:      resolver,
		modService:    modService,
		playerService: playerService,
		backupService: backupService,
		wakeCh:        make(chan struct{}, 1),
		stopCh:        make(chan struct{}),
	}
	go s.loop()
	return s
}

func (s *Service) currentCluster() string {
	cfg, err := s.configService.GetDstConfig("")
	if err != nil || strings.TrimSpace(cfg.Cluster) == "" {
		return "MyDediServer"
	}
	return cfg.Cluster
}

func taskKey(task *model.AutoCheck) string {
	return fmt.Sprintf("%d|%s|%s", task.ID, task.CheckType, task.Uuid)
}

func idleResetUUID(clusterName string) string {
	return CheckTypeIdleReset + "_" + clusterName
}

func template(clusterName, levelName, uuid, checkType string) model.AutoCheck {
	return model.AutoCheck{
		ClusterName:  clusterName,
		LevelName:    levelName,
		Uuid:         uuid,
		Enable:       0,
		Announcement: "",
		Times:        1,
		Sleep:        5,
		Interval:     defaultInterval,
		CheckType:    checkType,
	}
}

func idleResetTemplate(clusterName string) model.AutoCheck {
	return model.AutoCheck{
		ClusterName: clusterName,
		Uuid:        idleResetUUID(clusterName),
		Enable:      0,
		Times:       1,
		Sleep:       5,
		Interval:    defaultIdleInterval,
		IdleDays:    defaultIdleDays,
		CheckType:   CheckTypeIdleReset,
	}
}

func mergeRow(dst *model.AutoCheck, src *model.AutoCheck) {
	if src == nil {
		return
	}
	dst.ID = src.ID
	dst.CreatedAt = src.CreatedAt
	dst.UpdatedAt = src.UpdatedAt
	dst.DeletedAt = src.DeletedAt
	dst.Enable = src.Enable
	dst.Announcement = src.Announcement
	dst.Times = src.Times
	dst.Sleep = src.Sleep
	dst.Interval = src.Interval
	dst.IdleDays = src.IdleDays
	dst.LastJoinAt = src.LastJoinAt
	dst.LastResetAt = src.LastResetAt
	if strings.TrimSpace(src.Uuid) != "" {
		dst.Uuid = src.Uuid
	}
	if strings.TrimSpace(src.ClusterName) != "" {
		dst.ClusterName = src.ClusterName
	}
}

// List returns the configured auto-check tasks merged with the built-in
// templates for the current cluster, matching the old panel API shape.
func (s *Service) List(clusterName, checkType string) ([]model.AutoCheck, error) {
	if strings.TrimSpace(clusterName) == "" {
		clusterName = s.currentCluster()
	}
	levelCfg, err := s.levelConfig.GetLevelConfig(clusterName)
	if err != nil {
		return nil, err
	}
	var levels []levelConfig.Item
	if levelCfg != nil {
		levels = levelCfg.LevelList
	}

	var result []model.AutoCheck
	switch checkType {
	case "":
		for _, lv := range levels {
			result = append(result, template(clusterName, lv.Name, lv.File, CheckTypeLevelMod))
			result = append(result, template(clusterName, lv.Name, lv.File, CheckTypeLevelDown))
		}
		result = append(result, template(clusterName, "", CheckTypeUpdateGame+"_"+clusterName, CheckTypeUpdateGame))
		result = append(result, idleResetTemplate(clusterName))
	case CheckTypeUpdateGame:
		result = append(result, template(clusterName, "", CheckTypeUpdateGame+"_"+clusterName, CheckTypeUpdateGame))
	case CheckTypeLevelDown, CheckTypeLevelMod:
		for _, lv := range levels {
			result = append(result, template(clusterName, lv.Name, lv.File, checkType))
		}
	case CheckTypeIdleReset:
		result = append(result, idleResetTemplate(clusterName))
	default:
		return []model.AutoCheck{}, nil
	}

	var rows []model.AutoCheck
	if checkType == "" {
		if err := s.db.Find(&rows).Error; err != nil {
			return nil, err
		}
	} else {
		q := s.db.Where("check_type = ?", checkType)
		if checkType == CheckTypeLevelDown || checkType == CheckTypeLevelMod {
			uuids := make([]string, 0, len(result))
			for i := range result {
				uuids = append(uuids, result[i].Uuid)
			}
			if len(uuids) == 0 {
				return result, nil
			}
			q = q.Where("uuid IN ?", uuids)
		}
		if err := q.Find(&rows).Error; err != nil {
			return nil, err
		}
	}

	for i := range result {
		var matched *model.AutoCheck
		for j := range rows {
			row := &rows[j]
			if row.CheckType != result[i].CheckType {
				continue
			}
			if result[i].CheckType == CheckTypeUpdateGame {
				if row.Uuid == result[i].Uuid || strings.TrimSpace(row.Uuid) == "" {
					matched = row
					break
				}
				continue
			}
			if result[i].CheckType == CheckTypeIdleReset {
				matched = row
				break
			}
			if row.Uuid == result[i].Uuid {
				matched = row
				break
			}
		}
		if matched != nil {
			mergeRow(&result[i], matched)
		}
		if result[i].CheckType == CheckTypeIdleReset {
			if joinAt := s.lastPlayerJoinAt(clusterName); joinAt != nil && (result[i].LastJoinAt == nil || joinAt.After(*result[i].LastJoinAt)) {
				result[i].LastJoinAt = joinAt
			}
		}
	}
	return result, nil
}

// lastPlayerJoinAt returns the wall-clock time of the latest real player join
// recorded from the server chat log ([Join Announcement]).
func (s *Service) lastPlayerJoinAt(clusterName string) *time.Time {
	if s.db == nil {
		return nil
	}
	var row model.PlayerLog
	err := s.db.Where(
		"cluster_name = ? AND (action = ? OR action = ?)",
		clusterName, "[JoinAnnouncement]", "[Join Announcement]",
	).Order("created_at DESC").First(&row).Error
	if err != nil || row.CreatedAt.IsZero() {
		return nil
	}
	t := row.CreatedAt
	return &t
}

// Save upserts an auto-check task and wakes the scheduler so the new setting
// takes effect without restarting the panel.
func (s *Service) Save(input model.AutoCheck) (*model.AutoCheck, error) {
	if strings.TrimSpace(input.ClusterName) == "" {
		input.ClusterName = s.currentCluster()
	}
	input.CheckType = strings.TrimSpace(input.CheckType)
	if input.CheckType == "" {
		return nil, fmt.Errorf("checkType is required")
	}
	if input.Enable != 0 {
		input.Enable = 1
	}
	if input.CheckType == CheckTypeUpdateGame && strings.TrimSpace(input.Uuid) == "" {
		input.Uuid = CheckTypeUpdateGame + "_" + input.ClusterName
	}
	if input.CheckType == CheckTypeIdleReset {
		input.LevelName = ""
		input.Uuid = idleResetUUID(input.ClusterName)
		if input.IdleDays <= 0 {
			input.IdleDays = defaultIdleDays
		}
		if input.IdleDays > maxIdleDays {
			return nil, fmt.Errorf("idleDays must be %d or fewer", maxIdleDays)
		}
		if input.Interval <= 0 {
			input.Interval = defaultIdleInterval
		}
	}
	if (input.CheckType == CheckTypeLevelDown || input.CheckType == CheckTypeLevelMod) && strings.TrimSpace(input.Uuid) == "" {
		levelCfg, err := s.levelConfig.GetLevelConfig(input.ClusterName)
		if err == nil && levelCfg != nil {
			for _, lv := range levelCfg.LevelList {
				if lv.Name == input.LevelName || lv.File == input.LevelName {
					input.Uuid = lv.File
					input.LevelName = lv.Name
					break
				}
			}
		}
	}
	if strings.TrimSpace(input.Uuid) == "" {
		return nil, fmt.Errorf("uuid is required")
	}
	if input.Interval <= 0 {
		if input.CheckType == CheckTypeIdleReset {
			input.Interval = defaultIdleInterval
		} else {
			input.Interval = defaultInterval
		}
	}
	if input.Times <= 0 {
		input.Times = 1
	}
	if input.Sleep < 0 {
		input.Sleep = 0
	}

	var existing model.AutoCheck
	q := s.db.Where("check_type = ?", input.CheckType)
	if input.ID != 0 {
		q = q.Where("id = ?", input.ID)
	} else if input.CheckType == CheckTypeUpdateGame {
		q = q.Where("uuid = ? OR uuid = '' OR uuid IS NULL", input.Uuid)
	} else {
		q = q.Where("uuid = ?", input.Uuid)
	}
	err := q.Order("id ASC").First(&existing).Error
	if err == nil {
		if input.CheckType == CheckTypeUpdateGame && strings.TrimSpace(existing.Uuid) != "" {
			input.Uuid = existing.Uuid
		}
		updates := map[string]interface{}{
			"cluster_name": input.ClusterName,
			"level_name":   input.LevelName,
			"uuid":         input.Uuid,
			"enable":       input.Enable,
			"announcement": input.Announcement,
			"times":        input.Times,
			"sleep":        input.Sleep,
			"interval":     input.Interval,
			"check_type":   input.CheckType,
			"idle_days":    input.IdleDays,
		}
		if err := s.db.Model(&model.AutoCheck{}).Where("id = ?", existing.ID).Updates(updates).Error; err != nil {
			return nil, err
		}
		var saved model.AutoCheck
		if err := s.db.First(&saved, existing.ID).Error; err != nil {
			return nil, err
		}
		s.lastRun.Delete(taskKey(&saved))
		s.wake()
		return &saved, nil
	}
	if err != gorm.ErrRecordNotFound {
		return nil, err
	}

	input.ID = 0
	if err := s.db.Create(&input).Error; err != nil {
		return nil, err
	}
	s.lastRun.Delete(taskKey(&input))
	s.wake()
	return &input, nil
}

func (s *Service) wake() {
	select {
	case s.wakeCh <- struct{}{}:
	default:
	}
}

func (s *Service) loop() {
	timer := time.NewTimer(initialDelay)
	defer timer.Stop()
	for {
		select {
		case <-s.stopCh:
			return
		case <-s.wakeCh:
			if !timer.Stop() {
				select {
				case <-timer.C:
				default:
				}
			}
			timer.Reset(2 * time.Second)
		case <-timer.C:
			s.dispatch()
			timer.Reset(pollInterval)
		}
	}
}

func (s *Service) dispatch() {
	var tasks []model.AutoCheck
	if err := s.db.Where("enable = ?", 1).Find(&tasks).Error; err != nil {
		log.Printf("自动维护: 读取任务失败: %v", err)
		return
	}
	for i := range tasks {
		task := tasks[i]
		key := taskKey(&task)
		if _, loaded := s.running.LoadOrStore(key, struct{}{}); loaded {
			continue
		}
		go func(task model.AutoCheck, key string) {
			defer s.running.Delete(key)
			defer func() {
				if r := recover(); r != nil {
					log.Printf("自动维护任务异常: %s: %v", key, r)
				}
			}()
			s.maybeRun(task, key)
		}(task, key)
	}
}

func (s *Service) maybeRun(task model.AutoCheck, key string) {
	interval := time.Duration(task.Interval) * time.Minute
	if interval <= 0 {
		interval = defaultInterval * time.Minute
	}
	if v, ok := s.lastRun.Load(key); ok {
		if last, ok := v.(time.Time); ok && time.Since(last) < interval {
			return
		}
	}

	// Re-read the row so changes made while the task was queued are respected.
	var latest model.AutoCheck
	if err := s.db.First(&latest, task.ID).Error; err != nil || latest.Enable != 1 {
		return
	}
	defer s.lastRun.Store(key, time.Now())

	switch latest.CheckType {
	case CheckTypeUpdateGame:
		s.checkUpdateGame(&latest)
	case CheckTypeLevelDown:
		s.checkLevelDown(&latest)
	case CheckTypeLevelMod:
		s.checkLevelMod(&latest)
	case CheckTypeIdleReset:
		s.checkIdleReset(&latest)
	}
}

func (s *Service) announce(task *model.AutoCheck, worlds []string) {
	text := strings.TrimSpace(task.Announcement)
	if text == "" || s.gameProcess == nil {
		return
	}
	times := task.Times
	if times <= 0 {
		times = 1
	}
	sleep := task.Sleep
	if sleep < 0 {
		sleep = 0
	}
	lines := strings.Split(text, "\n")
	for i := 0; i < times; i++ {
		for _, line := range lines {
			line = strings.TrimSpace(line)
			if line == "" {
				continue
			}
			line = strings.ReplaceAll(line, "\\", "\\\\")
			line = strings.ReplaceAll(line, "\"", "\\\"")
			cmd := fmt.Sprintf("c_announce(\"%s\")", line)
			for _, world := range worlds {
				if world == "" {
					continue
				}
				if err := s.gameProcess.Command(task.ClusterName, world, cmd); err != nil {
					log.Printf("自动维护公告发送失败: cluster=%s world=%s err=%v", task.ClusterName, world, err)
				}
			}
		}
		if i < times-1 && sleep > 0 {
			time.Sleep(time.Duration(sleep) * time.Second)
		}
	}
}

func (s *Service) levelNames(clusterName string) []string {
	cfg, err := s.levelConfig.GetLevelConfig(clusterName)
	if err != nil || cfg == nil {
		return nil
	}
	names := make([]string, 0, len(cfg.LevelList))
	for _, item := range cfg.LevelList {
		if strings.TrimSpace(item.File) != "" {
			names = append(names, item.File)
		}
	}
	return names
}

func (s *Service) checkUpdateGame(task *model.AutoCheck) {
	local, err := s.resolver.GetLocalDstVersion(task.ClusterName)
	if err != nil {
		log.Printf("自动检测游戏更新失败: 读取本地版本: %v", err)
		return
	}
	latest, err := s.resolver.GetLastDstVersion()
	if err != nil {
		log.Printf("自动检测游戏更新失败: 获取最新版本: %v", err)
		return
	}
	log.Printf("自动检测游戏更新: 本地=%d 最新=%d", local, latest)
	if latest <= 0 || latest <= local {
		return
	}

	s.updateMu.Lock()
	defer s.updateMu.Unlock()

	levels := s.levelNames(task.ClusterName)
	worlds := levels
	if len(worlds) == 0 {
		worlds = []string{"Master", "Caves"}
	}
	s.announce(task, worlds)

	running := make([]string, 0, len(levels))
	for _, level := range levels {
		if ok, err := s.gameProcess.Status(task.ClusterName, level); err == nil && ok {
			running = append(running, level)
		}
	}
	for _, level := range running {
		if err := s.gameProcess.Stop(task.ClusterName, level); err != nil {
			log.Printf("自动更新游戏前停止世界失败: %s: %v", level, err)
		}
	}
	if s.updateService == nil {
		log.Printf("自动更新游戏失败: 更新服务未初始化")
	} else if err := s.updateService.Update(task.ClusterName); err != nil {
		log.Printf("自动更新游戏失败: %v", err)
	} else {
		log.Printf("自动更新游戏成功: 本地 %d -> 最新 %d", local, latest)
	}
	for _, level := range running {
		if err := s.gameProcess.Start(task.ClusterName, level); err != nil {
			log.Printf("自动更新游戏后启动世界失败: %s: %v", level, err)
		}
	}
}

func (s *Service) checkLevelDown(task *model.AutoCheck) {
	if strings.TrimSpace(task.Uuid) == "" {
		return
	}
	var rec model.LogRecord
	if err := s.db.Where("cluster_name = ? AND level_name = ?", task.ClusterName, task.Uuid).
		Order("id DESC").First(&rec).Error; err == nil && rec.Action == model.STOP {
		return
	}
	status, err := s.gameProcess.Status(task.ClusterName, task.Uuid)
	if err != nil {
		log.Printf("自动宕机恢复: 检查世界状态失败: %s: %v", task.Uuid, err)
		return
	}
	if status {
		return
	}
	log.Printf("自动宕机恢复: 世界未运行，正在启动 %s/%s", task.ClusterName, task.Uuid)
	if err := s.gameProcess.Start(task.ClusterName, task.Uuid); err != nil {
		log.Printf("自动宕机恢复启动失败: %s: %v", task.Uuid, err)
	}
}

func (s *Service) updateAutoCheckState(id uint, state map[string]interface{}) {
	if err := s.db.Model(&model.AutoCheck{}).Where("id = ?", id).Updates(state).Error; err != nil {
		log.Printf("自动维护: 更新闲置重置状态失败: id=%d err=%v", id, err)
	}
}

func (s *Service) onlinePlayers(clusterName string) int {
	if s.playerService == nil || s.gameProcess == nil {
		return -1
	}
	return len(s.playerService.GetPlayerAllList(clusterName, s.gameProcess))
}

func (s *Service) checkIdleReset(task *model.AutoCheck) {
	if s.gameProcess == nil || s.playerService == nil {
		return
	}
	// The timer is wall-clock based and must keep running even when the world
	// has been stopped: an empty or stopped DST server never advances in-game
	// time, so counting game days would never trigger.
	masterRunning, err := s.gameProcess.Status(task.ClusterName, "Master")
	if err != nil {
		masterRunning = false
	}
	players := 0
	if masterRunning {
		players = s.onlinePlayers(task.ClusterName)
		if players < 0 {
			return
		}
	}
	now := time.Now()

	var latest model.AutoCheck
	if err := s.db.First(&latest, task.ID).Error; err != nil {
		return
	}

	// The threshold is measured from the last real player join, not from the
	// in-game day counter: an empty dedicated server is paused, so only wall
	// clock time since the last join is meaningful.
	lastJoin := latest.LastJoinAt
	if joinAt := s.lastPlayerJoinAt(task.ClusterName); joinAt != nil && (lastJoin == nil || joinAt.After(*lastJoin)) {
		lastJoin = joinAt
		s.updateAutoCheckState(task.ID, map[string]interface{}{"last_join_at": joinAt})
	}
	if players > 0 {
		if lastJoin == nil {
			s.updateAutoCheckState(task.ID, map[string]interface{}{"last_join_at": &now})
		}
		return
	}
	if lastJoin == nil {
		// No join record yet: start counting from the first idle observation.
		s.updateAutoCheckState(task.ID, map[string]interface{}{"last_join_at": &now})
		return
	}

	days := latest.IdleDays
	if days <= 0 {
		days = defaultIdleDays
	}
	threshold := time.Duration(days) * 24 * time.Hour
	idleFor := now.Sub(*lastJoin)

	// Do not reset again until a new player joins after the previous reset.
	if latest.LastResetAt != nil && latest.LastResetAt.After(*lastJoin) {
		return
	}
	if idleFor < threshold {
		return
	}

	log.Printf("无人重置: %s 距离上次有玩家进入游戏已 %s（阈值 %d 天），准备重置世界", task.ClusterName, idleFor.Round(time.Minute), days)

	// Re-check right before doing anything irreversible: a player may have
	// joined between the first check and this point.
	if !s.idleResetHasNoPlayers(task.ClusterName, "重置前") {
		return
	}

	if s.backupService != nil {
		log.Printf("无人重置: 重置前自动备份存档: %s", task.ClusterName)
		s.backupService.CreateBackup(task.ClusterName, "")
	}
	// Check once more after the backup (which can take seconds) before sending
	// the reset command.
	if !s.idleResetHasNoPlayers(task.ClusterName, "备份期间") {
		return
	}

	if ok, _ := s.gameProcess.Status(task.ClusterName, "Master"); !ok {
		log.Printf("无人重置: %s 世界当前未运行，启动世界后执行重置", task.ClusterName)
		if err := s.gameProcess.StartAll(task.ClusterName); err != nil {
			log.Printf("无人重置: 启动世界失败: %s: %v", task.ClusterName, err)
			return
		}
		if !s.waitForMasterReady(task.ClusterName, 2*time.Minute) {
			log.Printf("无人重置: 等待 Master 就绪超时，将在下次检查时重试: %s", task.ClusterName)
			return
		}
		if !s.idleResetHasNoPlayers(task.ClusterName, "启动期间") {
			return
		}
	}

	if err := s.gameProcess.Command(task.ClusterName, "Master", "c_regenerateworld()"); err != nil {
		log.Printf("无人重置: 发送重置命令失败: %s: %v", task.ClusterName, err)
		return
	}
	now = time.Now()
	s.updateAutoCheckState(task.ID, map[string]interface{}{
		"last_reset_at": &now,
	})
	log.Printf("无人重置: 已触发世界重置: %s", task.ClusterName)
}

// idleResetHasNoPlayers returns true when no real player is online. A stopped
// Master cannot be queried but also has no online players.
func (s *Service) idleResetHasNoPlayers(clusterName, stage string) bool {
	ok, err := s.gameProcess.Status(clusterName, "Master")
	if err != nil || !ok {
		return true
	}
	players := s.onlinePlayers(clusterName)
	if players == 0 {
		return true
	}
	if players > 0 {
		log.Printf("无人重置: %s检测到玩家上线，取消本次重置", stage)
	}
	return false
}

// waitForMasterReady waits until the freshly started Master console has loaded
// the world and is ready to accept console commands.
func (s *Service) waitForMasterReady(clusterName string, timeout time.Duration) bool {
	start := time.Now()
	deadline := start.Add(timeout)
	logPath := ""
	if s.resolver != nil {
		logPath = s.resolver.ServerLogPath(clusterName, "Master")
	}
	for time.Now().Before(deadline) {
		time.Sleep(2 * time.Second)
		ok, err := s.gameProcess.Status(clusterName, "Master")
		if err != nil || !ok {
			continue
		}
		if logPath == "" {
			// No log resolver available: give the world enough time to load.
			if time.Since(start) >= 30*time.Second {
				return true
			}
			continue
		}
		info, err := os.Stat(logPath)
		if err != nil || info.ModTime().Before(start) {
			continue
		}
		data, err := os.ReadFile(logPath)
		if err != nil {
			continue
		}
		text := string(data)
		if strings.Contains(text, "Sim paused") || strings.Contains(text, "Sim unpaused") {
			// Let mod/main initialization finish before using the console.
			time.Sleep(3 * time.Second)
			return true
		}
	}
	return false
}

func (s *Service) checkLevelMod(task *model.AutoCheck) {
	if strings.TrimSpace(task.Uuid) == "" || s.modService == nil {
		return
	}
	details, err := s.modService.GetUgcModInfo(task.ClusterName, task.Uuid)
	if err != nil {
		log.Printf("自动检测模组更新失败: %s/%s: %v", task.ClusterName, task.Uuid, err)
		return
	}
	hasUpdate := false
	for _, detail := range details {
		if detail.Timelast > float64(detail.Timeupdated) {
			hasUpdate = true
			log.Printf("自动检测模组更新: %s/%s 模组 %s 有更新", task.ClusterName, task.Uuid, detail.WorkShopId)
			break
		}
	}
	if !hasUpdate {
		return
	}
	s.announce(task, []string{task.Uuid})
	log.Printf("自动模组更新: 正在重启世界 %s/%s 以加载新模组", task.ClusterName, task.Uuid)
	if err := s.gameProcess.Start(task.ClusterName, task.Uuid); err != nil {
		log.Printf("自动模组更新重启世界失败: %s: %v", task.Uuid, err)
	}
}
