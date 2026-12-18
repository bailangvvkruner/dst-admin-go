package tmi

import (
	"dst-admin-go/internal/service/dstConfig"
	_ "embed"
	"encoding/json"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"sync"
	"time"

	lua "github.com/yuin/gopher-lua"
)

//go:embed catalog_base.json
var catalogBaseJSON []byte

type baseCatalogFile struct {
	GeneratedFrom string            `json:"generated_from"`
	Items         []baseCatalogItem `json:"items"`
	Aliases       map[string]string `json:"aliases"`
}

type baseCatalogItem struct {
	Prefab     string `json:"prefab"`
	Name       string `json:"name"`
	NameEn     string `json:"name_en"`
	Category   string `json:"category"`
	RealPrefab string `json:"real_prefab"`
}

// CatalogItem 是统一搜索结果中的单个物品/实体。
type CatalogItem struct {
	Prefab     string `json:"prefab"`
	Name       string `json:"name"`
	NameEn     string `json:"name_en,omitempty"`
	Category   string `json:"category"`
	RealPrefab string `json:"real_prefab,omitempty"`
	Source     string `json:"source"` // base | mod
	ModID      string `json:"mod_id,omitempty"`
	ModName    string `json:"mod_name,omitempty"`
	Enabled    bool   `json:"enabled"`
	IconPrefab string `json:"icon_prefab"`
}

// CatalogMod 描述一个已安装的模组及其预制物数量。
type CatalogMod struct {
	ID          string          `json:"id"`
	Name        string          `json:"name"`
	Version     string          `json:"version,omitempty"`
	Enabled     bool            `json:"enabled"`
	Worlds      map[string]bool `json:"worlds,omitempty"`
	PrefabCount int             `json:"prefabCount"`
}

type Catalog struct {
	Items      []CatalogItem
	Aliases    map[string]string
	Categories []string
	Mods       []CatalogMod
	byPrefab   map[string]int
}

type catalogEntry struct {
	catalog  *Catalog
	loadedAt time.Time
}

var (
	baseOnce    sync.Once
	baseItems   []CatalogItem
	baseAliases map[string]string
	baseIndex   map[string]int
	baseErr     error
)

func loadBaseCatalog() error {
	baseOnce.Do(func() {
		var file baseCatalogFile
		if err := json.Unmarshal(catalogBaseJSON, &file); err != nil {
			baseErr = err
			return
		}
		if file.Aliases == nil {
			file.Aliases = map[string]string{}
		}
		baseAliases = file.Aliases
		baseItems = make([]CatalogItem, 0, len(file.Items))
		baseIndex = make(map[string]int, len(file.Items))
		for _, item := range file.Items {
			prefab := strings.TrimSpace(item.Prefab)
			if prefab == "" {
				continue
			}
			realPrefab := item.RealPrefab
			if realPrefab == "" {
				realPrefab = file.Aliases[prefab]
			}
			name := strings.TrimSpace(item.Name)
			if name == "" || name == "未翻译" {
				name = item.NameEn
			}
			if name == "" {
				name = prefab
			}
			iconPrefab := prefab
			if realPrefab != "" {
				iconPrefab = realPrefab
			}
			ci := CatalogItem{
				Prefab:     prefab,
				Name:       name,
				NameEn:     item.NameEn,
				Category:   item.Category,
				RealPrefab: realPrefab,
				Source:     "base",
				Enabled:    true,
				IconPrefab: iconPrefab,
			}
			baseIndex[prefab] = len(baseItems)
			baseItems = append(baseItems, ci)
		}
	})
	return baseErr
}

func (s *Service) getCatalog(clusterName string, force bool) (*Catalog, error) {
	if err := loadBaseCatalog(); err != nil {
		return nil, err
	}
	clusterName = strings.TrimSpace(clusterName)
	if clusterName == "" {
		return nil, fmt.Errorf("cluster name is empty")
	}

	s.catalogMu.RLock()
	entry := s.catalogs[clusterName]
	s.catalogMu.RUnlock()
	if !force && entry != nil && time.Since(entry.loadedAt) < catalogTTL {
		return entry.catalog, nil
	}

	catalog, err := s.buildCatalog(clusterName)
	if err != nil {
		return nil, err
	}

	s.catalogMu.Lock()
	if s.catalogs == nil {
		s.catalogs = map[string]*catalogEntry{}
	}
	s.catalogs[clusterName] = &catalogEntry{catalog: catalog, loadedAt: time.Now()}
	s.catalogMu.Unlock()
	return catalog, nil
}

func (s *Service) RefreshCatalog(clusterName string) error {
	_, err := s.getCatalog(clusterName, true)
	return err
}

func (s *Service) buildCatalog(clusterName string) (*Catalog, error) {
	cfg, err := s.dstConfig.GetDstConfig(clusterName)
	if err != nil {
		return nil, err
	}
	gameDir := strings.TrimSpace(cfg.Force_install_dir)
	if gameDir == "" {
		return nil, fmt.Errorf("未配置游戏安装目录 force_install_dir")
	}
	if cfg.Beta == 1 {
		gameDir += "-beta"
	}
	gameDir = filepath.Clean(gameDir)

	worldEnabled := s.readWorldModOverrides(clusterName)
	mods := s.collectModSources(gameDir, clusterName, cfg, worldEnabled)
	modIDs := make([]string, 0, len(mods))
	for id := range mods {
		modIDs = append(modIDs, id)
	}
	sort.Strings(modIDs)

	items := make([]CatalogItem, len(baseItems))
	copy(items, baseItems)
	aliases := make(map[string]string, len(baseAliases))
	for k, v := range baseAliases {
		aliases[k] = v
	}

	seen := make(map[string]bool, len(baseItems))
	for i := range items {
		seen[items[i].Prefab] = true
	}

	catalogMods := make([]CatalogMod, 0, len(modIDs))
	for _, id := range modIDs {
		src := mods[id]
		prefabs, stringsMap := scanModSource(src.Dir)
		enabled := false
		for _, en := range src.Worlds {
			if en {
				enabled = true
				break
			}
		}
		count := 0
		for _, prefab := range prefabs {
			if !isValidPrefabName(prefab) || isExcludedModPrefab(prefab) {
				continue
			}
			if seen[prefab] {
				continue
			}
			seen[prefab] = true
			name := stringsMap[strings.ToUpper(prefab)]
			if name == "" || name == "未翻译" {
				name = prefab
			}
			realPrefab := aliases[prefab]
			iconPrefab := prefab
			if realPrefab != "" {
				iconPrefab = realPrefab
			}
			items = append(items, CatalogItem{
				Prefab:     prefab,
				Name:       name,
				Category:   "itemlist_mod",
				RealPrefab: realPrefab,
				Source:     "mod",
				ModID:      id,
				ModName:    src.Name,
				Enabled:    enabled,
				IconPrefab: iconPrefab,
			})
			count++
		}
		if count > 0 {
			worlds := make(map[string]bool, len(src.Worlds))
			for w, v := range src.Worlds {
				worlds[w] = v
			}
			catalogMods = append(catalogMods, CatalogMod{
				ID:          id,
				Name:        src.Name,
				Version:     src.Version,
				Enabled:     enabled,
				Worlds:      worlds,
				PrefabCount: count,
			})
		}
	}

	sort.SliceStable(catalogMods, func(i, j int) bool {
		if catalogMods[i].Enabled != catalogMods[j].Enabled {
			return catalogMods[i].Enabled
		}
		if catalogMods[i].PrefabCount != catalogMods[j].PrefabCount {
			return catalogMods[i].PrefabCount > catalogMods[j].PrefabCount
		}
		return strings.ToLower(catalogMods[i].Name) < strings.ToLower(catalogMods[j].Name)
	})

	categorySet := map[string]bool{}
	for _, item := range items {
		if item.Category != "" {
			categorySet[item.Category] = true
		}
	}
	categories := make([]string, 0, len(categorySet))
	for c := range categorySet {
		categories = append(categories, c)
	}
	sort.Strings(categories)

	byPrefab := make(map[string]int, len(items))
	for i := range items {
		byPrefab[items[i].Prefab] = i
	}
	return &Catalog{
		Items:      items,
		Aliases:    aliases,
		Categories: categories,
		Mods:       catalogMods,
		byPrefab:   byPrefab,
	}, nil
}

type modSource struct {
	ID      string
	Name    string
	Version string
	Dir     string
	Worlds  map[string]bool
}

func (s *Service) collectModSources(gameDir, clusterName string, cfg dstConfig.DstConfig, worldEnabled map[string]map[string]bool) map[string]*modSource {
	mods := map[string]*modSource{}
	addMod := func(id, dir string, world string) {
		if id == "" {
			return
		}
		infoPath := filepath.Join(dir, "modinfo.lua")
		if st, err := os.Stat(infoPath); err != nil || st.IsDir() {
			return
		}
		src, ok := mods[id]
		if !ok {
			name, version := parseModInfoName(infoPath, id)
			if name == "" {
				name = id
			}
			src = &modSource{ID: id, Name: name, Version: version, Dir: dir, Worlds: map[string]bool{}}
			mods[id] = src
		}
		for w, enabled := range worldEnabled {
			if enabled[id] {
				if world == "" || world == w {
					src.Worlds[w] = true
				}
			}
		}
		if world != "" {
			if src.Worlds[world] {
				// keep
			} else if _, exists := src.Worlds[world]; !exists {
				src.Worlds[world] = false
			}
		}
	}

	// 1. 集群 ugc_mods 中各世界的已安装模组（优先使用）
	worlds := make([]string, 0, len(worldEnabled))
	for w := range worldEnabled {
		worlds = append(worlds, w)
	}
	if len(worlds) == 0 {
		worlds = append(worlds, "Master")
	}
	sort.Strings(worlds)
	for _, world := range worlds {
		pattern := filepath.Join(gameDir, "ugc_mods", clusterName, world, "content", "322330", "*")
		matches, _ := filepath.Glob(pattern)
		sort.Strings(matches)
		for _, dir := range matches {
			id := "workshop-" + filepath.Base(dir)
			addMod(id, dir, world)
		}
	}

	// 2. 本地 mods 目录
	localDirs, _ := filepath.Glob(filepath.Join(gameDir, "mods", "*"))
	sort.Strings(localDirs)
	for _, dir := range localDirs {
		st, err := os.Stat(dir)
		if err != nil || !st.IsDir() {
			continue
		}
		addMod(filepath.Base(dir), dir, "")
	}

	// 3. 自定义 ugc_directory
	if strings.TrimSpace(cfg.Ugc_directory) != "" {
		ugc := cfg.Ugc_directory
		if !filepath.IsAbs(ugc) {
			ugc = filepath.Join(gameDir, ugc)
		}
		patterns := []string{
			filepath.Join(ugc, clusterName, "*", "content", "322330", "*"),
			filepath.Join(ugc, "ugc_mods", clusterName, "*", "content", "322330", "*"),
			filepath.Join(ugc, "content", "322330", "*"),
		}
		for _, pattern := range patterns {
			matches, _ := filepath.Glob(pattern)
			sort.Strings(matches)
			for _, dir := range matches {
				addMod("workshop-"+filepath.Base(dir), dir, "")
			}
		}
	}

	// 4. 模组下载缓存
	if strings.TrimSpace(cfg.Mod_download_path) != "" {
		cache := cfg.Mod_download_path
		if !filepath.IsAbs(cache) {
			cache = filepath.Join(gameDir, cache)
		}
		patterns := []string{
			filepath.Join(cache, "steamapps", "workshop", "content", "322330", "*"),
			filepath.Join(cache, "workshop", "content", "322330", "*"),
		}
		for _, pattern := range patterns {
			matches, _ := filepath.Glob(pattern)
			sort.Strings(matches)
			for _, dir := range matches {
				addMod("workshop-"+filepath.Base(dir), dir, "")
			}
		}
	}

	// 为没有出现在 modoverrides 的已安装模组补上按世界记录的 false 状态
	for id, src := range mods {
		for _, world := range worlds {
			if _, ok := src.Worlds[world]; !ok {
				src.Worlds[world] = worldEnabled[world][id]
			}
		}
	}
	return mods
}

func (s *Service) readWorldModOverrides(clusterName string) map[string]map[string]bool {
	result := map[string]map[string]bool{}
	if s.resolver == nil {
		return result
	}
	clusterPath := s.resolver.ClusterPath(clusterName)
	entries, err := os.ReadDir(clusterPath)
	if err != nil {
		result["Master"] = map[string]bool{}
		return result
	}
	for _, entry := range entries {
		if !entry.IsDir() {
			continue
		}
		world := entry.Name()
		path := filepath.Join(clusterPath, world, "modoverrides.lua")
		if _, err := os.Stat(path); err != nil {
			continue
		}
		result[world] = parseModOverrides(path)
	}
	if len(result) == 0 {
		result["Master"] = map[string]bool{}
	}
	return result
}

func parseModOverrides(path string) map[string]bool {
	enabled := map[string]bool{}
	content, err := os.ReadFile(path)
	if err != nil {
		return enabled
	}
	L := lua.NewState()
	defer L.Close()
	if err := L.DoString(string(content)); err != nil {
		log.Printf("解析 modoverrides 失败 %s: %v", path, err)
		return enabled
	}
	ret := L.Get(-1)
	tbl, ok := ret.(*lua.LTable)
	if !ok {
		return enabled
	}
	tbl.ForEach(func(k, v lua.LValue) {
		key := strings.TrimSpace(k.String())
		if key == "" {
			return
		}
		itemTbl, ok := v.(*lua.LTable)
		if !ok {
			enabled[key] = true
			return
		}
		val := itemTbl.RawGetString("enabled")
		if val == lua.LNil {
			enabled[key] = true
			return
		}
		if b, ok := val.(lua.LBool); ok {
			enabled[key] = bool(b)
			return
		}
		enabled[key] = strings.EqualFold(strings.TrimSpace(val.String()), "true")
	})
	return enabled
}

func parseModInfoName(path, folder string) (string, string) {
	content, err := os.ReadFile(path)
	if err != nil {
		return "", ""
	}
	L := lua.NewState()
	defer L.Close()
	L.SetGlobal("locale", lua.LString("zh"))
	L.SetGlobal("folder_name", lua.LString(folder))
	L.SetGlobal("ChooseTranslationTable", L.NewFunction(func(L *lua.LState) int {
		tbl := L.ToTable(1)
		langTbl := tbl.RawGetString("zh")
		if langTbl != lua.LNil {
			L.Push(langTbl)
		} else {
			L.Push(tbl.RawGetInt(1))
		}
		return 1
	}))
	name, version := "", ""
	if err := L.DoString(string(content)); err == nil {
		global := L.Get(lua.GlobalsIndex)
		if tbl, ok := global.(*lua.LTable); ok {
			if v := tbl.RawGetString("name"); v != lua.LNil {
				name = strings.TrimSpace(v.String())
			}
			if v := tbl.RawGetString("version"); v != lua.LNil {
				version = strings.TrimSpace(v.String())
			}
		}
	}
	if name == "" {
		re := regexp.MustCompile(`(?m)^\s*name\s*=\s*["']([^"']+)["']`)
		if m := re.FindStringSubmatch(string(content)); len(m) > 1 {
			name = strings.TrimSpace(m[1])
		}
	}
	return name, version
}

var (
	modPrefabRe    = regexp.MustCompile(`(?:^|[^A-Za-z0-9_])Prefab\s*\(\s*["']([A-Za-z0-9_][A-Za-z0-9_.-]*)["']`)
	modRecipeRe    = regexp.MustCompile(`AddRecipe2?\s*\(\s*["']([A-Za-z0-9_][A-Za-z0-9_.-]*)["']`)
	modNameDotRe   = regexp.MustCompile(`STRINGS\.NAMES\.([A-Za-z0-9_]+)\s*=\s*["']([^"'\n]*)["']`)
	modNameIndexRe = regexp.MustCompile(`STRINGS\.NAMES\[\s*["']([A-Za-z0-9_]+)["']\s*\]\s*=\s*["']([^"'\n]*)["']`)
	validPrefabRe  = regexp.MustCompile(`^[A-Za-z0-9_][A-Za-z0-9_.-]*$`)
)

func isValidPrefabName(name string) bool {
	return len(name) > 0 && len(name) <= 128 && validPrefabRe.MatchString(name)
}

func isExcludedModPrefab(name string) bool {
	if strings.Contains(name, "MOD_") {
		return true
	}
	lower := strings.ToLower(name)
	if lower == "world" || lower == "forest" || lower == "cave" || lower == "frontend" || lower == "global" ||
		lower == "hud" || lower == "impact" || lower == "cave_network" || lower == "buildgridplacer" {
		return true
	}
	for _, pattern := range []string{"_fx", "_placer", "_builder", "_classified", "_network", "_lvl", "blueprint", "buff", "map", "workshop"} {
		if strings.Contains(lower, pattern) {
			return true
		}
	}
	return false
}

// scanModSource 扫描模组 Lua 脚本，提取注册的 Prefab / 配方以及 STRINGS.NAMES 名称。
func scanModSource(dir string) ([]string, map[string]string) {
	prefabSet := map[string]bool{}
	names := map[string]string{}
	_ = filepath.WalkDir(dir, func(path string, d os.DirEntry, err error) error {
		if err != nil {
			return nil
		}
		if d.IsDir() {
			name := d.Name()
			if name == ".git" || name == "node_modules" {
				return filepath.SkipDir
			}
			return nil
		}
		if !strings.HasSuffix(strings.ToLower(d.Name()), ".lua") {
			return nil
		}
		info, err := d.Info()
		if err != nil || info.Size() > 4*1024*1024 {
			return nil
		}
		content, err := os.ReadFile(path)
		if err != nil {
			return nil
		}
		text := string(content)
		for _, m := range modPrefabRe.FindAllStringSubmatch(text, -1) {
			if len(m) > 1 && isValidPrefabName(m[1]) {
				prefabSet[m[1]] = true
			}
		}
		for _, m := range modRecipeRe.FindAllStringSubmatch(text, -1) {
			if len(m) > 1 && isValidPrefabName(m[1]) {
				prefabSet[m[1]] = true
			}
		}
		addName := func(key, value string) {
			key = strings.ToUpper(strings.TrimSpace(key))
			value = strings.TrimSpace(value)
			if key == "" || value == "" || len(value) > 200 {
				return
			}
			prev := names[key]
			if prev == "" || (!containsHan(prev) && containsHan(value)) {
				names[key] = value
			}
		}
		for _, m := range modNameDotRe.FindAllStringSubmatch(text, -1) {
			if len(m) > 2 {
				addName(m[1], m[2])
			}
		}
		for _, m := range modNameIndexRe.FindAllStringSubmatch(text, -1) {
			if len(m) > 2 {
				addName(m[1], m[2])
			}
		}
		return nil
	})
	prefabs := make([]string, 0, len(prefabSet))
	for p := range prefabSet {
		prefabs = append(prefabs, p)
	}
	sort.Strings(prefabs)
	return prefabs, names
}

func containsHan(s string) bool {
	for _, r := range s {
		if r >= 0x4E00 && r <= 0x9FFF {
			return true
		}
	}
	return false
}

func (s *Service) realPrefabFor(catalog *Catalog, prefab string) string {
	if catalog != nil {
		if idx, ok := catalog.byPrefab[prefab]; ok {
			if real := catalog.Items[idx].RealPrefab; real != "" {
				return real
			}
			return prefab
		}
		if real := catalog.Aliases[prefab]; real != "" {
			return real
		}
	}
	return prefab
}

func (s *Service) catalogItem(catalog *Catalog, prefab string) (CatalogItem, bool) {
	if catalog == nil {
		return CatalogItem{}, false
	}
	if idx, ok := catalog.byPrefab[prefab]; ok {
		return catalog.Items[idx], true
	}
	return CatalogItem{}, false
}

func (s *Service) iconPrefabFor(catalog *Catalog, prefab string) string {
	if item, ok := s.catalogItem(catalog, prefab); ok {
		return item.IconPrefab
	}
	return prefab
}
