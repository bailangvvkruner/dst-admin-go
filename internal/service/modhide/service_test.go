package modhide

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"dst-admin-go/internal/service/dstConfig"
)

type fakeConfig struct {
	cfg dstConfig.DstConfig
}

func (f fakeConfig) GetDstConfig(string) (dstConfig.DstConfig, error) { return f.cfg, nil }
func (f fakeConfig) SaveDstConfig(string, dstConfig.DstConfig) error  { return nil }

func writeModInfo(t *testing.T, path, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0644); err != nil {
		t.Fatal(err)
	}
}

func TestHideAppliesIronRuleToLocalUgcAndCache(t *testing.T) {
	root := t.TempDir()
	game := filepath.Join(root, "dst")
	cache := filepath.Join(root, "modcache")

	local := filepath.Join(game, "mods", "DontStarveLuaJit2", "modinfo.lua")
	writeModInfo(t, local, strings.Join([]string{
		"-- all_clients_require_mod = true comment must not skip",
		"name = \"DontStarveLuaJit2\"",
		"all_clients_require_mod = false",
		"client_only_mod = false",
		"server_only_mod = true",
		"server_filter_tags = {\"DontStarveLuaJit2\"} -- keep comment",
		"",
	}, "\n"))

	master := filepath.Join(game, "ugc_mods", "MyDediServer", "Master", "content", "322330", "3757274642", "modinfo.lua")
	writeModInfo(t, master, "name = \"地面清理Pro\"\napi_version = 10\ndst_compatible = true\nall_clients_require_mod = false\n")

	caves := filepath.Join(game, "ugc_mods", "MyDediServer", "Caves", "content", "322330", "3757274642", "modinfo.lua")
	writeModInfo(t, caves, "name = \"地面清理Pro\"\r\nall_clients_require_mod = false\r\n")

	clientRequired := filepath.Join(cache, "steamapps", "workshop", "content", "322330", "111", "modinfo.lua")
	originalClientRequired := "name = \"Client Required\"\napi_version = 10\nall_clients_require_mod = true\n"
	writeModInfo(t, clientRequired, originalClientRequired)

	cachedSafe := filepath.Join(cache, "steamapps", "workshop", "content", "322330", "222", "modinfo.lua")
	writeModInfo(t, cachedSafe, "name = \"Safe Cache Mod\"\napi_version = 10\n")

	svc := NewService(fakeConfig{cfg: dstConfig.DstConfig{
		Force_install_dir: game,
		Mod_download_path: cache,
		Hide_mods:         dstConfig.HideModsAuto,
	}})
	result, err := svc.Hide("MyDediServer")
	if err != nil {
		t.Fatal(err)
	}
	if len(result.Errors) != 0 {
		t.Fatalf("unexpected errors: %v", result.Errors)
	}
	if len(result.Hidden) != 4 {
		t.Fatalf("expected 4 changed files, got %v", result.Hidden)
	}
	if len(result.Skipped) != 1 || result.Skipped[0] != clientRequired {
		t.Fatalf("expected client-required mod to be skipped, got %v", result.Skipped)
	}

	localData, _ := os.ReadFile(local)
	localText := string(localData)
	for _, want := range []string{
		"-- all_clients_require_mod = true comment must not skip",
		"client_only_mod = true",
		"server_only_mod = false",
		"server_filter_tags = {} -- keep comment",
	} {
		if !strings.Contains(localText, want) {
			t.Errorf("local modinfo missing %q:\n%s", want, localText)
		}
	}
	if strings.Contains(localText, "server_filter_tags = {\"DontStarveLuaJit2\"}") {
		t.Errorf("local modinfo tags not cleared:\n%s", localText)
	}

	masterData, _ := os.ReadFile(master)
	masterText := string(masterData)
	for _, want := range []string{"client_only_mod = true", "server_only_mod = false", "server_filter_tags = {}"} {
		if !strings.Contains(masterText, want) {
			t.Errorf("master modinfo missing %q:\n%s", want, masterText)
		}
	}

	cavesData, _ := os.ReadFile(caves)
	cavesText := string(cavesData)
	if !strings.Contains(cavesText, "client_only_mod = true\r\nserver_only_mod = false\r\nserver_filter_tags = {}\r\n") {
		t.Errorf("caves modinfo should preserve CRLF and insert flags:\n%q", cavesText)
	}

	clientData, _ := os.ReadFile(clientRequired)
	if string(clientData) != originalClientRequired {
		t.Errorf("client-required mod must not be modified:\n%s", string(clientData))
	}

	cacheData, _ := os.ReadFile(cachedSafe)
	if !strings.Contains(string(cacheData), "client_only_mod = true") {
		t.Errorf("cache modinfo not hidden:\n%s", string(cacheData))
	}

	second, err := svc.Hide("MyDediServer")
	if err != nil {
		t.Fatal(err)
	}
	if len(second.Hidden) != 0 {
		t.Fatalf("second hide should be idempotent, changed: %v", second.Hidden)
	}
}

func TestOffModeRestoresVisibleFlags(t *testing.T) {
	root := t.TempDir()
	game := filepath.Join(root, "dst")
	path := filepath.Join(game, "mods", "Demo", "modinfo.lua")
	writeModInfo(t, path, strings.Join([]string{
		"-- client_only_mod = true comment",
		"client_only_mod = true",
		"server_only_mod = true",
		"server_filter_tags = {\"Demo\"} -- keep comment",
		"",
	}, "\n"))

	svc := NewService(fakeConfig{cfg: dstConfig.DstConfig{
		Force_install_dir: game,
		Hide_mods:         dstConfig.HideModsOff,
	}})
	result, err := svc.Hide("MyDediServer")
	if err != nil {
		t.Fatal(err)
	}
	if result.Mode != dstConfig.HideModsOff {
		t.Fatalf("mode = %q", result.Mode)
	}
	if len(result.Shown) != 1 || result.Shown[0] != path {
		t.Fatalf("expected file shown, got %v", result.Shown)
	}
	data, _ := os.ReadFile(path)
	text := string(data)
	for _, want := range []string{
		"-- client_only_mod = true comment",
		"client_only_mod = false",
		"server_only_mod = false",
		"server_filter_tags = {} -- keep comment",
	} {
		if !strings.Contains(text, want) {
			t.Errorf("shown modinfo missing %q:\n%s", want, text)
		}
	}
	second, err := svc.Hide("MyDediServer")
	if err != nil {
		t.Fatal(err)
	}
	if len(second.Shown) != 0 {
		t.Fatalf("second show should be idempotent, changed: %v", second.Shown)
	}
}

func TestForceHideIncludesClientRequiredMods(t *testing.T) {
	root := t.TempDir()
	game := filepath.Join(root, "dst")
	path := filepath.Join(game, "mods", "Required", "modinfo.lua")
	writeModInfo(t, path, "name = \"Required\"\napi_version = 10\nall_clients_require_mod = true\n")

	svc := NewService(fakeConfig{cfg: dstConfig.DstConfig{
		Force_install_dir: game,
		Hide_mods:         dstConfig.HideModsHide,
	}})
	result, err := svc.Hide("MyDediServer")
	if err != nil {
		t.Fatal(err)
	}
	if result.Mode != dstConfig.HideModsHide {
		t.Fatalf("mode = %q", result.Mode)
	}
	if len(result.Hidden) != 1 || result.Hidden[0] != path {
		t.Fatalf("expected client-required mod to be force hidden, got %v", result.Hidden)
	}
	if len(result.Skipped) != 0 {
		t.Fatalf("force hide should not skip mods, got %v", result.Skipped)
	}
	data, _ := os.ReadFile(path)
	if !strings.Contains(string(data), "client_only_mod = true") {
		t.Fatalf("force-hidden modinfo missing flags:\n%s", string(data))
	}
}

func TestHideCollapsesMultilineAndDuplicateServerFilterTags(t *testing.T) {
	root := t.TempDir()
	game := filepath.Join(root, "dst")
	path := filepath.Join(game, "ugc_mods", "MyDediServer", "Master", "content", "322330", "2287303119", "modinfo.lua")
	writeModInfo(t, path, strings.Join([]string{
		`name = "Show Me"`,
		`all_clients_require_mod = true`,
		`server_filter_tags = {}`,
		`client_only_mod = false`,
		`server_only_mod = false`,
		`api_version = 10`,
		`server_filter_tags = {`,
		`    "showme " .. version,`,
		`    "show me new",`,
		`}`,
		``,
	}, "\n"))

	svc := NewService(fakeConfig{cfg: dstConfig.DstConfig{
		Force_install_dir: game,
		Hide_mods:         dstConfig.HideModsHide,
	}})
	if _, err := svc.Hide("MyDediServer"); err != nil {
		t.Fatal(err)
	}
	data, _ := os.ReadFile(path)
	text := string(data)
	for _, want := range []string{"client_only_mod = true", "server_only_mod = false", "server_filter_tags = {}"} {
		if !strings.Contains(text, want) {
			t.Errorf("modinfo missing %q:\n%s", want, text)
		}
	}
	if strings.Contains(text, "show me new") || strings.Contains(text, `"showme " .. version`) {
		t.Errorf("multiline server_filter_tags block was not removed:\n%s", text)
	}
	if got := strings.Count(text, "server_filter_tags"); got != 1 {
		t.Errorf("expected exactly one server_filter_tags assignment, got %d:\n%s", got, text)
	}

	second, err := svc.Hide("MyDediServer")
	if err != nil {
		t.Fatal(err)
	}
	if len(second.Hidden) != 0 {
		t.Fatalf("second hide should be idempotent, changed: %v", second.Hidden)
	}

	offSvc := NewService(fakeConfig{cfg: dstConfig.DstConfig{
		Force_install_dir: game,
		Hide_mods:         dstConfig.HideModsOff,
	}})
	if _, err := offSvc.Hide("MyDediServer"); err != nil {
		t.Fatal(err)
	}
	data, _ = os.ReadFile(path)
	text = string(data)
	for _, want := range []string{"client_only_mod = false", "server_only_mod = false", "server_filter_tags = {}"} {
		if !strings.Contains(text, want) {
			t.Errorf("shown modinfo missing %q:\n%s", want, text)
		}
	}
	if got := strings.Count(text, "server_filter_tags"); got != 1 {
		t.Errorf("expected exactly one server_filter_tags assignment after off mode, got %d:\n%s", got, text)
	}
}

func TestHideExemptsServerComponentActionMod(t *testing.T) {
	root := t.TempDir()
	game := filepath.Join(root, "dst")
	exemptPath := filepath.Join(game, "ugc_mods", "MyDediServer", "Master", "content", "322330", "1916988643", "modinfo.lua")
	writeModInfo(t, exemptPath, strings.Join([]string{
		`name = "纯净辅助"`,
		`all_clients_require_mod = true`,
		`client_only_mod = true`,
		`server_only_mod = true`,
		`api_version = 10`,
		``,
	}, "\n"))
	otherPath := filepath.Join(game, "ugc_mods", "MyDediServer", "Master", "content", "322330", "3757274642", "modinfo.lua")
	writeModInfo(t, otherPath, strings.Join([]string{
		`name = "cleanupPro"`,
		`all_clients_require_mod = true`,
		`client_only_mod = false`,
		`api_version = 10`,
		``,
	}, "\n"))

	svc := NewService(fakeConfig{cfg: dstConfig.DstConfig{
		Force_install_dir: game,
		Hide_mods:         dstConfig.HideModsHide,
	}})
	result, err := svc.Hide("MyDediServer")
	if err != nil {
		t.Fatal(err)
	}
	exemptData, _ := os.ReadFile(exemptPath)
	exemptText := string(exemptData)
	if strings.Contains(exemptText, "client_only_mod = true") {
		t.Fatalf("exempt mod must not be made client_only:\n%s", exemptText)
	}
	if !strings.Contains(exemptText, "server_only_mod = false") {
		t.Fatalf("exempt mod should be shown server_only_mod = false:\n%s", exemptText)
	}
	otherData, _ := os.ReadFile(otherPath)
	if !strings.Contains(string(otherData), "client_only_mod = true") {
		t.Fatalf("non-exempt mod should still be force hidden:\n%s", string(otherData))
	}
	if !containsString(result.Skipped, exemptPath) {
		t.Fatalf("expected exempt mod in skipped, got %v", result.Skipped)
	}
	if !containsString(result.Hidden, otherPath) {
		t.Fatalf("expected other mod in hidden, got %v", result.Hidden)
	}
}

func containsString(list []string, want string) bool {
	for _, item := range list {
		if item == want {
			return true
		}
	}
	return false
}
