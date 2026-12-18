package tmi

import (
	"dst-admin-go/internal/service/archive"
	"dst-admin-go/internal/service/dstConfig"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

type fakeDstConfig struct {
	cfg dstConfig.DstConfig
}

func (f fakeDstConfig) GetDstConfig(string) (dstConfig.DstConfig, error) {
	return f.cfg, nil
}
func (f fakeDstConfig) SaveDstConfig(string, dstConfig.DstConfig) error { return nil }

func TestBaseCatalogSearchAndAliases(t *testing.T) {
	if err := loadBaseCatalog(); err != nil {
		t.Fatalf("loadBaseCatalog: %v", err)
	}
	svc := &Service{}
	cat := &Catalog{
		Items:      append([]CatalogItem(nil), baseItems...),
		Aliases:    baseAliases,
		byPrefab:   map[string]int{},
		Categories: []string{},
	}
	for i := range cat.Items {
		cat.byPrefab[cat.Items[i].Prefab] = i
	}
	// 使用内存 catalog 验证排序/别名（不访问磁盘）
	item, ok := svc.catalogItem(cat, "goldnugget")
	if !ok {
		t.Fatal("expected goldnugget in base catalog")
	}
	if item.Name != "金块" {
		t.Fatalf("goldnugget name = %q, want 金块", item.Name)
	}
	if got := svc.realPrefabFor(cat, "heatrock_hot"); got != "heatrock" {
		t.Fatalf("heatrock_hot real prefab = %q, want heatrock", got)
	}
	if got := svc.iconPrefabFor(cat, "heatrock_hot"); got != "heatrock" {
		t.Fatalf("heatrock_hot icon prefab = %q, want heatrock", got)
	}
}

func TestBuildCatalogScansModsAndEnabledWorlds(t *testing.T) {
	root := t.TempDir()
	gameDir := filepath.Join(root, "game")
	persistRoot := filepath.Join(root, "data")
	cluster := "TestCluster"
	cfg := fakeDstConfig{cfg: dstConfig.DstConfig{
		Force_install_dir:       gameDir,
		Persistent_storage_root: persistRoot,
		Conf_dir:                "DoNotStarveTogether",
		Mod_download_path:       filepath.Join(root, "modcache"),
		Cluster:                 cluster,
	}}

	// 世界与 modoverrides：workshop-111 / localmod 启用，workshop-222 禁用
	clusterPath := filepath.Join(persistRoot, "DoNotStarveTogether", cluster)
	masterPath := filepath.Join(clusterPath, "Master")
	if err := os.MkdirAll(masterPath, 0o755); err != nil {
		t.Fatal(err)
	}
	overrides := `return {
  ["workshop-111"] = { enabled = true },
  ["workshop-222"] = { enabled = false },
  ["localmod"] = { enabled = true },
}`
	if err := os.WriteFile(filepath.Join(masterPath, "modoverrides.lua"), []byte(overrides), 0o644); err != nil {
		t.Fatal(err)
	}

	write := func(path, content string) {
		t.Helper()
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}

	// workshop-111 (enabled)
	mod111 := filepath.Join(gameDir, "ugc_mods", cluster, "Master", "content", "322330", "111")
	write(filepath.Join(mod111, "modinfo.lua"), `name = "测试模组一"`)
	write(filepath.Join(mod111, "modmain.lua"), `
Prefab("mod_item_one", function() end)
Prefab("mod_item_fx", function() end)
STRINGS.NAMES.MOD_ITEM_ONE = "模组物品一"
AddRecipe2("mod_recipe_one", {Ingredient("twigs", 1)}, {})
`)
	// workshop-222 (disabled)
	mod222 := filepath.Join(gameDir, "ugc_mods", cluster, "Master", "content", "322330", "222")
	write(filepath.Join(mod222, "modinfo.lua"), `name = "禁用模组二"`)
	write(filepath.Join(mod222, "scripts/prefabs.lua"), `Prefab("disabled_item", function() end)`)
	// local mod enabled
	localMod := filepath.Join(gameDir, "mods", "localmod")
	write(filepath.Join(localMod, "modinfo.lua"), `name = "本地模组"`)
	write(filepath.Join(localMod, "modmain.lua"), `Prefab("local_item", function() end)`)

	resolver, err := archive.NewPathResolver(cfg)
	if err != nil {
		t.Fatal(err)
	}
	svc := &Service{dstConfig: cfg, resolver: resolver, catalogs: map[string]*catalogEntry{}}
	catalog, err := svc.buildCatalog(cluster)
	if err != nil {
		t.Fatalf("buildCatalog: %v", err)
	}
	if _, ok := catalog.byPrefab["mod_item_one"]; !ok {
		t.Fatal("expected mod_item_one in catalog")
	}
	if _, ok := catalog.byPrefab["mod_recipe_one"]; !ok {
		t.Fatal("expected mod_recipe_one in catalog")
	}
	if _, ok := catalog.byPrefab["disabled_item"]; !ok {
		t.Fatal("expected disabled_item in catalog")
	}
	if _, ok := catalog.byPrefab["local_item"]; !ok {
		t.Fatal("expected local_item in catalog")
	}
	if _, ok := catalog.byPrefab["mod_item_fx"]; ok {
		t.Fatal("fx prefab should be filtered")
	}
	idx := catalog.byPrefab["mod_item_one"]
	if catalog.Items[idx].Name != "模组物品一" {
		t.Fatalf("mod item name = %q", catalog.Items[idx].Name)
	}
	if !catalog.Items[idx].Enabled || catalog.Items[idx].ModName != "测试模组一" {
		t.Fatalf("enabled/mod metadata wrong: %+v", catalog.Items[idx])
	}
	disabledIdx := catalog.byPrefab["disabled_item"]
	if catalog.Items[disabledIdx].Enabled {
		t.Fatal("disabled_item should be marked disabled")
	}
	if got := catalog.byPrefab["goldnugget"]; catalog.Items[got].Source != "base" {
		t.Fatal("base item missing")
	}
	if len(catalog.Mods) != 3 {
		t.Fatalf("mods = %d, want 3: %+v", len(catalog.Mods), catalog.Mods)
	}

	// 本地搜索验证（直接调用内部 search 不使用 getCatalog 缓存）
	resp, err := svc.searchCatalog(catalog, SearchQuery{Keyword: "模组物品一", Page: 1, PageSize: 10})
	if err != nil {
		t.Fatal(err)
	}
	if len(resp.Items) != 1 || resp.Items[0].Prefab != "mod_item_one" {
		t.Fatalf("unexpected search result: %+v", resp.Items)
	}
	resp, err = svc.searchCatalog(catalog, SearchQuery{Keyword: "金块", Page: 1, PageSize: 10})
	if err != nil || len(resp.Items) == 0 || resp.Items[0].Prefab != "goldnugget" {
		t.Fatalf("base search failed: %+v %v", resp, err)
	}
}

func TestBuildCommandValidationAndFallback(t *testing.T) {
	svc := &Service{}
	cmd, _, err := svc.buildCommand(nil, CommandRequest{
		CmdType: "generate",
		UID:     "KU_abc-1",
		Prefab:  "mod_item_one",
		Num:     2,
	})
	if err != nil {
		t.Fatalf("generate: %v", err)
	}
	if !strings.Contains(cmd, "SpawnPrefab('mod_item_one'") {
		t.Fatalf("unexpected generate lua: %s", cmd)
	}
	if _, _, err := svc.buildCommand(nil, CommandRequest{CmdType: "generate", Prefab: "x'); TheWorld:Remove() --"}); err == nil {
		t.Fatal("expected injection prefab to be rejected")
	}
	if _, _, err := svc.buildCommand(nil, CommandRequest{CmdType: "not_exists"}); err == nil {
		t.Fatal("expected unknown cmdType to be rejected")
	}
	cmd, _, err = svc.buildCommand(nil, CommandRequest{CmdType: "generate", UID: "", Prefab: "goldnugget", Num: 1})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(cmd, "_tmiPlayer()") {
		t.Fatalf("empty UID should fallback to first online player: %s", cmd)
	}
	cmd, _, err = svc.buildCommand(nil, CommandRequest{CmdType: "announce", Message: `hello "world"`})
	if err != nil || !strings.Contains(cmd, `c_announce("hello \"world\"")`) {
		t.Fatalf("announce command = %s, err = %v", cmd, err)
	}
	if _, _, err := svc.buildCommand(nil, CommandRequest{CmdType: "season", Prefab: "invalid"}); err == nil {
		t.Fatal("expected invalid season to be rejected")
	}
}

func TestAutomationInputValidation(t *testing.T) {
	input := AutomationInput{
		Name:      "定时补给",
		LevelName: "Master",
		Cron:      "*/5 * * * *",
		Enabled:   true,
		Actions: []AutomationAction{
			{CmdType: "generate", Prefab: "goldnugget", Num: 1},
			{CmdType: "announce", Message: "补给到了", DelayMs: 100},
		},
	}
	if err := validateAutomationInput(&input); err != nil {
		t.Fatalf("valid input rejected: %v", err)
	}
	if input.Cron != "*/5 * * * *" {
		t.Fatalf("cron = %q", input.Cron)
	}
	bad := input
	bad.Cron = "not a cron"
	if err := validateAutomationInput(&bad); err == nil {
		t.Fatal("invalid cron accepted")
	}
	bad = input
	bad.Actions = []AutomationAction{{CmdType: "announce"}}
	if err := validateAutomationInput(&bad); err == nil {
		t.Fatal("empty announce accepted")
	}
	encoded := encodeActions(input.Actions)
	decoded := decodeActions(encoded)
	if len(decoded) != 2 || decoded[0].Prefab != "goldnugget" {
		t.Fatalf("decode actions: %+v", decoded)
	}
	if nextRunAt("*/5 * * * *", true) == nil {
		t.Fatal("expected next run")
	}
	if nextRunAt("*/5 * * * *", false) != nil {
		t.Fatal("disabled task should have no next run")
	}
}
