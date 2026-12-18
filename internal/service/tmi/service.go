package tmi

import (
	"dst-admin-go/internal/config"
	"dst-admin-go/internal/service/archive"
	"dst-admin-go/internal/service/dstConfig"
	"dst-admin-go/internal/service/game"
	"fmt"
	"log"
	"math"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/robfig/cron/v3"
	"gorm.io/gorm"
)

const catalogTTL = 20 * time.Second

var automationLocation = time.FixedZone("UTC+8", 8*60*60)

type Service struct {
	cfg         *config.Config
	db          *gorm.DB
	dstConfig   dstConfig.Config
	resolver    *archive.PathResolver
	gameProcess game.Process

	catalogMu sync.RWMutex
	catalogs  map[string]*catalogEntry

	iconMu    sync.Mutex
	iconReady bool
	iconErr   error
	iconDir   string

	cronMu   sync.Mutex
	cron     *cron.Cron
	entryIDs map[uint]cron.EntryID
	runMu    sync.Mutex
}

func NewService(cfg *config.Config, db *gorm.DB, dstConfigService dstConfig.Config, resolver *archive.PathResolver, gameProcess game.Process) *Service {
	s := &Service{
		cfg:         cfg,
		db:          db,
		dstConfig:   dstConfigService,
		resolver:    resolver,
		gameProcess: gameProcess,
		catalogs:    map[string]*catalogEntry{},
		cron:        cron.New(cron.WithLocation(automationLocation)),
		entryIDs:    map[uint]cron.EntryID{},
	}
	if cfg != nil {
		s.iconDir = filepath.Join(filepath.Dir(cfg.GetDbPath()), "tmi", "images")
	}
	// 后台预热图标缓存，避免第一次搜索/打开页面时等待解包。
	go func() {
		if err := s.EnsureIcons(); err != nil {
			log.Printf("TMI 图标初始化跳过: %v", err)
		}
	}()
	if db != nil {
		s.reloadAutomationScheduler()
		s.cron.Start()
	}
	return s
}

type SearchQuery struct {
	Keyword    string
	Category   string
	ModID      string
	OnlyEnable bool
	Page       int
	PageSize   int
}

type SearchResponse struct {
	Items      []CatalogItem `json:"items"`
	Total      int           `json:"total"`
	Page       int           `json:"page"`
	PageSize   int           `json:"pageSize"`
	TotalPages int           `json:"totalPages"`
	LoadedAt   time.Time     `json:"loadedAt"`
}

type CategoryMeta struct {
	Key   string `json:"key"`
	Count int    `json:"count"`
}

type MetaResponse struct {
	Categories []CategoryMeta `json:"categories"`
	Mods       []CatalogMod   `json:"mods"`
	Total      int            `json:"total"`
	BaseCount  int            `json:"baseCount"`
	ModCount   int            `json:"modCount"`
}

func (s *Service) Meta(clusterName string) (MetaResponse, error) {
	catalog, err := s.getCatalog(clusterName, false)
	if err != nil {
		return MetaResponse{}, err
	}
	counts := map[string]int{}
	baseCount, modCount := 0, 0
	for _, item := range catalog.Items {
		if item.Category != "" && item.Category != "itemlist_mod" {
			counts[item.Category]++
		}
		if item.Source == "mod" {
			modCount++
		} else {
			baseCount++
		}
	}
	if modCount > 0 {
		counts["mod"] = modCount
	}
	keys := make([]string, 0, len(counts))
	for k := range counts {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	categories := make([]CategoryMeta, 0, len(keys))
	for _, key := range keys {
		categories = append(categories, CategoryMeta{Key: key, Count: counts[key]})
	}
	return MetaResponse{
		Categories: categories,
		Mods:       catalog.Mods,
		Total:      len(catalog.Items),
		BaseCount:  baseCount,
		ModCount:   modCount,
	}, nil
}

func (s *Service) Search(clusterName string, q SearchQuery) (SearchResponse, error) {
	catalog, err := s.getCatalog(clusterName, false)
	if err != nil {
		return SearchResponse{}, err
	}
	return s.searchCatalog(catalog, q)
}

func (s *Service) searchCatalog(catalog *Catalog, q SearchQuery) (SearchResponse, error) {
	if q.Page < 1 {
		q.Page = 1
	}
	if q.PageSize <= 0 {
		q.PageSize = 60
	}
	if q.PageSize > 200 {
		q.PageSize = 200
	}
	keyword := strings.ToLower(strings.TrimSpace(q.Keyword))
	tokens := strings.Fields(keyword)
	category := strings.TrimSpace(q.Category)
	if category == "" {
		category = "all"
	}
	modID := strings.TrimSpace(q.ModID)
	if modID == "" {
		modID = "all"
	}

	type rankedItem struct {
		item CatalogItem
		rank int
	}
	ranked := make([]rankedItem, 0, 64)
	for _, item := range catalog.Items {
		if q.OnlyEnable && item.Source == "mod" && !item.Enabled {
			continue
		}
		if category != "all" {
			if category == "mod" {
				if item.Source != "mod" {
					continue
				}
			} else if category == "base" {
				if item.Source != "base" {
					continue
				}
			} else if item.Category != category {
				continue
			}
		}
		if modID != "all" {
			if modID == "base" {
				if item.Source != "base" {
					continue
				}
			} else if item.ModID != modID {
				continue
			}
		}

		prefab := strings.ToLower(item.Prefab)
		name := strings.ToLower(item.Name)
		nameEn := strings.ToLower(item.NameEn)
		modName := strings.ToLower(item.ModName)
		matched := true
		for _, token := range tokens {
			if !strings.Contains(prefab, token) &&
				!strings.Contains(name, token) &&
				!strings.Contains(nameEn, token) &&
				!strings.Contains(modName, token) {
				matched = false
				break
			}
		}
		if !matched {
			continue
		}

		rank := 10
		if keyword == "" {
			rank = 0
			if item.Source == "mod" && item.Enabled {
				rank = 1
			}
		} else {
			switch {
			case prefab == keyword || name == keyword || nameEn == keyword:
				rank = 0
			case strings.HasPrefix(prefab, keyword) || strings.HasPrefix(name, keyword) || strings.HasPrefix(nameEn, keyword):
				rank = 1
			case strings.Contains(prefab, keyword):
				rank = 2
			case strings.Contains(name, keyword) || strings.Contains(nameEn, keyword):
				rank = 3
			case strings.Contains(modName, keyword):
				rank = 4
			default:
				rank = 5
			}
		}
		ranked = append(ranked, rankedItem{item: item, rank: rank})
	}

	sort.SliceStable(ranked, func(i, j int) bool {
		a, b := ranked[i], ranked[j]
		if a.rank != b.rank {
			return a.rank < b.rank
		}
		if a.item.Enabled != b.item.Enabled {
			return a.item.Enabled
		}
		if len(a.item.Prefab) != len(b.item.Prefab) {
			return len(a.item.Prefab) < len(b.item.Prefab)
		}
		if a.item.Prefab != b.item.Prefab {
			return a.item.Prefab < b.item.Prefab
		}
		return a.item.ModID < b.item.ModID
	})

	total := len(ranked)
	totalPages := 0
	if total > 0 {
		totalPages = int(math.Ceil(float64(total) / float64(q.PageSize)))
	}
	start := (q.Page - 1) * q.PageSize
	if start > total {
		start = total
	}
	end := start + q.PageSize
	if end > total {
		end = total
	}
	items := make([]CatalogItem, 0, end-start)
	for _, r := range ranked[start:end] {
		items = append(items, r.item)
	}
	return SearchResponse{
		Items:      items,
		Total:      total,
		Page:       q.Page,
		PageSize:   q.PageSize,
		TotalPages: totalPages,
		LoadedAt:   time.Now(),
	}, nil
}

// Execute 执行单条 TMI 控制台指令。
func (s *Service) Execute(clusterName string, req CommandRequest) error {
	if s.gameProcess == nil {
		return fmt.Errorf("游戏进程服务不可用")
	}
	levelName := strings.TrimSpace(req.LevelName)
	if !safeWorldName(levelName) {
		return fmt.Errorf("无效的世界名称")
	}
	req.LevelName = levelName
	if err := validateWorldExists(s.resolver, clusterName, levelName); err != nil {
		return err
	}
	running, _ := s.gameProcess.Status(clusterName, levelName)
	if !running {
		return fmt.Errorf("世界 %s 未运行", levelName)
	}
	catalog, _ := s.getCatalog(clusterName, false)
	cmd, cmd2, err := s.buildCommand(catalog, req)
	if err != nil {
		return err
	}
	if cmd2 != "" {
		if err := s.gameProcess.Command(clusterName, levelName, cmd2); err != nil {
			return err
		}
	}
	if err := s.gameProcess.Command(clusterName, levelName, cmd); err != nil {
		return err
	}
	return nil
}

var (
	safePrefabRe = regexp.MustCompile(`^[A-Za-z0-9_][A-Za-z0-9_.-]*$`)
	safeUIDRe    = regexp.MustCompile(`^[A-Za-z0-9_-]*$`)
)

func safeWorldName(level string) bool {
	if level == "" || level == "." || level == ".." {
		return false
	}
	return !strings.ContainsAny(level, "/\\\x00\r\n")
}

func validateWorldExists(resolver *archive.PathResolver, clusterName, level string) error {
	if resolver == nil {
		return nil
	}
	path := filepath.Join(resolver.ClusterPath(clusterName), level)
	st, err := os.Stat(path)
	if err != nil || !st.IsDir() {
		return fmt.Errorf("世界 %s 不存在", level)
	}
	return nil
}

func (s *Service) buildCommand(catalog *Catalog, req CommandRequest) (string, string, error) {
	cmdType := strings.TrimSpace(req.CmdType)
	if cmdType == "" {
		return "", "", fmt.Errorf("缺少指令类型 cmdType")
	}
	uid := strings.TrimSpace(req.UID)
	if !safeUIDRe.MatchString(uid) || len(uid) > 80 {
		return "", "", fmt.Errorf("无效的玩家 UID")
	}
	prefab := strings.TrimSpace(req.Prefab)
	if prefab != "" && !safePrefabRe.MatchString(prefab) {
		return "", "", fmt.Errorf("无效的 prefab 名称")
	}
	num := req.Num

	switch cmdType {
	case "announce":
		msg := strings.TrimSpace(req.Message)
		if msg == "" {
			return "", "", fmt.Errorf("公告内容不能为空")
		}
		if len(msg) > 2000 {
			return "", "", fmt.Errorf("公告内容过长")
		}
		return fmt.Sprintf("c_announce(%s)", luaQuote(msg)), "", nil
	case "raw":
		raw := strings.TrimSpace(req.Command)
		if raw == "" {
			return "", "", fmt.Errorf("指令内容不能为空")
		}
		if len(raw) > 8000 {
			return "", "", fmt.Errorf("指令内容过长")
		}
		if strings.ContainsAny(raw, "\r\x00") {
			return "", "", fmt.Errorf("指令包含非法控制字符")
		}
		return raw, "", nil
	case "moonstormOn":
		return `TheWorld:PushEvent("ms_startthemoonstorms")`, "", nil
	case "moonstormOff":
		return `TheWorld:PushEvent("ms_stopthemoonstorms")`, "", nil
	}

	needsPrefab := map[string]bool{
		"generate": true, "generateComponents": true, "teleport": true, "teleportToPos": true,
		"deleteItem": true, "season": true, "specialEvent": true,
	}
	if needsPrefab[cmdType] && prefab == "" {
		return "", "", fmt.Errorf("该操作需要 prefab/参数")
	}
	if cmdType == "teleportToPos" {
		if _, err := parseCoord(prefab); err != nil {
			return "", "", fmt.Errorf("坐标参数无效")
		}
	}
	if cmdType == "season" {
		switch prefab {
		case "spring", "summer", "autumn", "winter":
		default:
			return "", "", fmt.Errorf("无效的季节")
		}
	}
	if prefab != "" && catalog != nil {
		// 物品列表里的别名（heatrock_hot、record_classic 等）需要转换为真实 prefab
		prefab = s.realPrefabFor(catalog, prefab)
	}
	if num < 0 {
		num = 0
	}
	switch cmdType {
	case "generate":
		if num <= 0 {
			num = 1
		}
		if num > 999 {
			num = 999
		}
	case "deleteItem":
		if num <= 0 {
			num = 3
		}
		if num > 60 {
			num = 60
		}
	case "skipDays":
		if num <= 0 {
			num = 1
		}
		if num > 3650 {
			num = 3650
		}
	}

	cmd, cmd2 := generateTmiCmd(cmdType, uid, prefab, num)
	if cmd == "" && cmd2 == "" {
		return "", "", fmt.Errorf("不支持的控制台操作: %s", cmdType)
	}
	if uid == "" {
		// 自动化等未指定玩家时，默认选当前世界第一个在线玩家
		if strings.Contains(cmd, "UserToPlayer(uid)") {
			cmd = strings.ReplaceAll(cmd, "UserToPlayer(uid)", "_tmiPlayer()")
			cmd = "local function _tmiPlayer() local p=UserToPlayer('');if p==nil and AllPlayers then p=AllPlayers[1] end;return p end;" + cmd
		}
		if strings.Contains(cmd2, "UserToPlayer(uid)") {
			cmd2 = strings.ReplaceAll(cmd2, "UserToPlayer(uid)", "_tmiPlayer()")
			cmd2 = "local function _tmiPlayer() local p=UserToPlayer('');if p==nil and AllPlayers then p=AllPlayers[1] end;return p end;" + cmd2
		}
	}
	return cmd, cmd2, nil
}

func luaQuote(s string) string {
	var b strings.Builder
	b.WriteByte('"')
	for _, r := range s {
		switch r {
		case '\\':
			b.WriteString(`\\`)
		case '"':
			b.WriteString(`\"`)
		case '\n':
			b.WriteString(`\n`)
		case '\r':
			b.WriteString(`\r`)
		case '\t':
			b.WriteString(`\t`)
		default:
			if r < 0x20 {
				b.WriteString(fmt.Sprintf(`\x%02x`, r))
			} else {
				b.WriteRune(r)
			}
		}
	}
	b.WriteByte('"')
	return b.String()
}

func parseCoord(s string) (float64, error) {
	v, err := strconv.ParseFloat(strings.TrimSpace(s), 64)
	if err != nil {
		return 0, err
	}
	if math.IsNaN(v) || math.IsInf(v, 0) {
		return 0, fmt.Errorf("invalid coord")
	}
	return v, nil
}
