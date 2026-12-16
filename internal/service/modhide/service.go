// Package modhide implements the server mod-list hiding rule.
//
// DST still loads an enabled mod when its modinfo.lua sets
// client_only_mod = true, as long as the mod is listed in modoverrides.lua
// (or force-enabled by a mod like DontStarveLuaJit2). Setting the three flags
// below hides the mod from KnownModIndex:GetServerModNames() without removing
// it from the dedicated server.
//
// 铁律:
//  1. 隐藏 != 卸载，不能从 modoverrides.lua 中删除模组；
//  2. 只隐藏客户端不需要下载的模组（all_clients_require_mod 不为 true）；
//  3. Steam/面板更新可能覆盖 modinfo.lua，所以每次启动世界前必须重新应用；
//  4. 不能只改本地 mods，还要覆盖 ugc_mods 与 workshop 缓存副本；
//  5. 启动后用 KnownModIndex:GetServerModNames() 验证列表为空，并确认
//     modmain 日志/功能仍然加载。
package modhide

import (
	"errors"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"sync"

	"dst-admin-go/internal/service/dstConfig"
)

const (
	ClientOnlyTrue    = "client_only_mod = true"
	ServerOnlyFalse   = "server_only_mod = false"
	ServerFilterEmpty = "server_filter_tags = {}"
)

var (
	allClientsRequireTrueRe = regexp.MustCompile(`^[ \t]*all_clients_require_mod[ \t]*=[ \t]*true\b`)
	clientOnlyLineRe        = regexp.MustCompile(`^([ \t]*client_only_mod[ \t]*=[ \t]*)(true|false)(.*)$`)
	serverOnlyLineRe        = regexp.MustCompile(`^([ \t]*server_only_mod[ \t]*=[ \t]*)(true|false)(.*)$`)
	serverFilterTagsLineRe  = regexp.MustCompile(`^([ \t]*server_filter_tags[ \t]*=[ \t]*)\{[^}]*\}(.*)$`)
	anchorLineRe            = regexp.MustCompile(`^[ \t]*(all_clients_require_mod|api_version|dst_compatible)[ \t]*=`)
)

type Service struct {
	config dstConfig.Config
	mu     sync.Mutex
}

type Result struct {
	GameDir  string   `json:"game_dir"`
	Disabled bool     `json:"disabled,omitempty"`
	Hidden   []string `json:"hidden"`
	Skipped  []string `json:"skipped"`
	Errors   []string `json:"errors,omitempty"`
}

func NewService(config dstConfig.Config) *Service {
	return &Service{config: config}
}

func gameDir(c dstConfig.DstConfig) string {
	dir := strings.TrimSpace(c.Force_install_dir)
	if dir == "" {
		return ""
	}
	if c.Beta == 1 {
		dir += "-beta"
	}
	return filepath.Clean(dir)
}

// Hide applies the hidden-mod flags to every modinfo.lua for the cluster:
// local mods, per-shard UGC copies, and the workshop download cache.
// Mods with all_clients_require_mod = true are left untouched because hiding
// them would stop clients from syncing required mods.
func (s *Service) Hide(clusterName string) (Result, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	cfg, err := s.config.GetDstConfig(clusterName)
	if err != nil {
		return Result{}, err
	}
	game := gameDir(cfg)
	result := Result{GameDir: game}
	if game == "" {
		return result, fmt.Errorf("未配置游戏安装目录 force_install_dir")
	}
	if !cfg.Hide_mods {
		result.Disabled = true
		return result, nil
	}
	files := collectModInfoFiles(cfg, game, clusterName)
	for _, path := range files {
		action, err := hideModInfoFile(path)
		if err != nil {
			result.Errors = append(result.Errors, fmt.Sprintf("%s: %v", path, err))
			log.Printf("隐藏模组失败: %s: %v", path, err)
			continue
		}
		switch action {
		case "changed":
			result.Hidden = append(result.Hidden, path)
			log.Printf("已自动隐藏模组: %s", path)
		case "skipped":
			result.Skipped = append(result.Skipped, path)
			log.Printf("跳过需要客户端模组（all_clients_require_mod=true）: %s", path)
		}
	}
	return result, nil
}

func collectModInfoFiles(cfg dstConfig.DstConfig, game, clusterName string) []string {
	patterns := []string{
		filepath.Join(game, "mods", "*", "modinfo.lua"),
	}
	if clusterName != "" {
		patterns = append(patterns, filepath.Join(game, "ugc_mods", clusterName, "*", "content", "322330", "*", "modinfo.lua"))
	}
	if cfg.Ugc_directory != "" {
		ugc := cfg.Ugc_directory
		if !filepath.IsAbs(ugc) {
			ugc = filepath.Join(game, ugc)
		}
		if clusterName != "" {
			patterns = append(patterns,
				filepath.Join(ugc, clusterName, "*", "content", "322330", "*", "modinfo.lua"),
				filepath.Join(ugc, "ugc_mods", clusterName, "*", "content", "322330", "*", "modinfo.lua"),
			)
		}
	}
	if cfg.Mod_download_path != "" {
		cache := cfg.Mod_download_path
		if !filepath.IsAbs(cache) {
			cache = filepath.Join(game, cache)
		}
		patterns = append(patterns,
			filepath.Join(cache, "steamapps", "workshop", "content", "322330", "*", "modinfo.lua"),
			filepath.Join(cache, "workshop", "content", "322330", "*", "modinfo.lua"),
		)
	}

	seen := map[string]bool{}
	var files []string
	for _, pattern := range patterns {
		matches, err := filepath.Glob(pattern)
		if err != nil {
			continue
		}
		for _, path := range matches {
			info, err := os.Stat(path)
			if err != nil || !info.Mode().IsRegular() {
				continue
			}
			abs, err := filepath.Abs(path)
			if err != nil {
				abs = path
			}
			if seen[abs] {
				continue
			}
			seen[abs] = true
			files = append(files, filepath.Clean(path))
		}
	}
	sort.Strings(files)
	return files
}

func isCommentLine(line string) bool {
	return strings.HasPrefix(strings.TrimSpace(line), "--")
}

// hideModInfoFile returns one of "changed", "unchanged" or "skipped".
func hideModInfoFile(path string) (string, error) {
	info, err := os.Stat(path)
	if err != nil {
		return "", err
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		return "", err
	}
	original := string(raw)
	crlf := strings.Contains(original, "\r\n")
	content := strings.ReplaceAll(original, "\r\n", "\n")
	lines := strings.Split(content, "\n")

	for _, line := range lines {
		if isCommentLine(line) {
			continue
		}
		if allClientsRequireTrueRe.MatchString(line) {
			return "skipped", nil
		}
	}

	hasClientOnly := false
	hasServerOnly := false
	hasFilterTags := false
	for i, line := range lines {
		if isCommentLine(line) {
			continue
		}
		if m := clientOnlyLineRe.FindStringSubmatch(line); m != nil {
			hasClientOnly = true
			lines[i] = m[1] + "true" + m[3]
			continue
		}
		if m := serverOnlyLineRe.FindStringSubmatch(line); m != nil {
			hasServerOnly = true
			lines[i] = m[1] + "false" + m[3]
			continue
		}
		if m := serverFilterTagsLineRe.FindStringSubmatch(line); m != nil {
			hasFilterTags = true
			lines[i] = m[1] + "{}" + m[2]
		}
	}

	var missing []string
	if !hasClientOnly {
		missing = append(missing, ClientOnlyTrue)
	}
	if !hasServerOnly {
		missing = append(missing, ServerOnlyFalse)
	}
	if !hasFilterTags {
		missing = append(missing, ServerFilterEmpty)
	}
	if len(missing) > 0 {
		anchor := -1
		bestPriority := 0
		for i, line := range lines {
			if isCommentLine(line) || !anchorLineRe.MatchString(line) {
				continue
			}
			priority := 1
			if strings.Contains(line, "api_version") {
				priority = 2
			} else if strings.Contains(line, "all_clients_require_mod") {
				priority = 3
			}
			if priority > bestPriority {
				bestPriority = priority
				anchor = i
			}
		}
		insertAt := 0
		if anchor >= 0 {
			insertAt = anchor + 1
		}
		newLines := make([]string, 0, len(lines)+len(missing))
		newLines = append(newLines, lines[:insertAt]...)
		newLines = append(newLines, missing...)
		newLines = append(newLines, lines[insertAt:]...)
		lines = newLines
	}

	updated := strings.Join(lines, "\n")
	if crlf {
		updated = strings.ReplaceAll(updated, "\n", "\r\n")
	}
	if updated == original {
		return "unchanged", nil
	}
	if err := writeFileAtomic(path, []byte(updated), info.Mode().Perm()); err != nil {
		return "", err
	}
	return "changed", nil
}

func writeFileAtomic(path string, data []byte, perm os.FileMode) error {
	dir := filepath.Dir(path)
	tmp, err := os.CreateTemp(dir, ".modinfo-hide-*")
	if err != nil {
		return err
	}
	tmpName := tmp.Name()
	cleanup := func() {
		tmp.Close()
		os.Remove(tmpName)
	}
	if _, err := tmp.Write(data); err != nil {
		cleanup()
		return err
	}
	if err := tmp.Chmod(perm); err != nil {
		cleanup()
		return err
	}
	if err := tmp.Close(); err != nil {
		os.Remove(tmpName)
		return err
	}
	if err := os.Rename(tmpName, path); err != nil {
		os.Remove(tmpName)
		return err
	}
	return nil
}

// HideAll is used by tests and callers that only care about the aggregate
// result without distinguishing configuration errors.
func HideAll(files []string) (Result, error) {
	result := Result{}
	for _, path := range files {
		action, err := hideModInfoFile(path)
		if err != nil {
			result.Errors = append(result.Errors, fmt.Sprintf("%s: %v", path, err))
			continue
		}
		switch action {
		case "changed":
			result.Hidden = append(result.Hidden, path)
		case "skipped":
			result.Skipped = append(result.Skipped, path)
		}
	}
	if len(result.Errors) > 0 {
		return result, errors.New(strings.Join(result.Errors, "; "))
	}
	return result, nil
}
