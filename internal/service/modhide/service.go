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
//  2. 自动检测模式只隐藏客户端不需要下载的模组（all_clients_require_mod 不为 true）；
//  3. Steam/面板更新可能覆盖 modinfo.lua，所以每次启动世界/保存配置/更新模组后必须重新应用；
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
	serverFilterTagsStartRe = regexp.MustCompile(`^([ \t]*server_filter_tags[ \t]*=[ \t]*)(\{.*)$`)
	anchorLineRe            = regexp.MustCompile(`^[ \t]*(all_clients_require_mod|api_version|dst_compatible)[ \t]*=`)
)

// hideExemptModIDs lists mods that must stay visible to DST's server mod list.
// DST creates actionreplica.modactioncomponents only for
// ModManager:GetEnabledServerModNames(), which excludes client_only_mod mods.
// A mod that calls AddComponentAction in its server-side modmain will crash
// when hidden with client_only_mod=true, so keep it visible instead.
var hideExemptModIDs = map[string]struct{}{
	"1916988643": {}, // 纯净辅助: uses AddComponentAction in server modules
}

type Service struct {
	config dstConfig.Config
	mu     sync.Mutex
}

type Result struct {
	GameDir string   `json:"game_dir"`
	Mode    string   `json:"mode"`
	Hidden  []string `json:"hidden"`
	Shown   []string `json:"shown,omitempty"`
	Skipped []string `json:"skipped"`
	Errors  []string `json:"errors,omitempty"`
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

// Hide applies the configured mod hiding mode for the cluster:
//   - auto: hide every modinfo.lua except all_clients_require_mod = true;
//   - hide: force-hide every modinfo.lua, including client-required mods;
//   - off:  restore mods to visible (client_only_mod=false, server_only_mod=false).
//
// It scans local mods, per-shard UGC copies, and the workshop download cache.
// The method name is kept for existing callers; it always applies the current mode.
func (s *Service) Hide(clusterName string) (Result, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	cfg, err := s.config.GetDstConfig(clusterName)
	if err != nil {
		return Result{}, err
	}
	game := gameDir(cfg)
	mode := dstConfig.HideModsModeOrDefault(cfg.Hide_mods)
	result := Result{GameDir: game, Mode: mode}
	if game == "" {
		return result, fmt.Errorf("未配置游戏安装目录 force_install_dir")
	}
	files := collectModInfoFiles(cfg, game, clusterName)
	if mode == dstConfig.HideModsOff {
		for _, path := range files {
			action, err := showModInfoFile(path)
			if err != nil {
				result.Errors = append(result.Errors, fmt.Sprintf("%s: %v", path, err))
				log.Printf("取消隐藏模组失败: %s: %v", path, err)
				continue
			}
			if action == "changed" {
				result.Shown = append(result.Shown, path)
				log.Printf("已取消隐藏模组: %s", path)
			}
		}
		return result, nil
	}

	force := mode == dstConfig.HideModsHide
	for _, path := range files {
		if isHideExemptPath(path) {
			action, err := showModInfoFile(path)
			if err != nil {
				result.Errors = append(result.Errors, fmt.Sprintf("%s: %v", path, err))
				log.Printf("保持模组可见失败: %s: %v", path, err)
				continue
			}
			if action == "changed" {
				result.Shown = append(result.Shown, path)
			}
			result.Skipped = append(result.Skipped, path)
			log.Printf("跳过隐藏（使用服务端 AddComponentAction，隐藏会破坏 actionreplica）: %s", path)
			continue
		}
		action, err := hideModInfoFile(path, force)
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

func isHideExemptPath(path string) bool {
	clean := filepath.ToSlash(filepath.Clean(path))
	for id := range hideExemptModIDs {
		if strings.Contains(clean, "/content/322330/"+id+"/") ||
			strings.Contains(clean, "/mods/workshop-"+id+"/") {
			return true
		}
	}
	return false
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

func readModInfoLines(path string) (info os.FileInfo, original string, lines []string, crlf bool, err error) {
	info, err = os.Stat(path)
	if err != nil {
		return nil, "", nil, false, err
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		return nil, "", nil, false, err
	}
	original = string(raw)
	crlf = strings.Contains(original, "\r\n")
	content := strings.ReplaceAll(original, "\r\n", "\n")
	return info, original, strings.Split(content, "\n"), crlf, nil
}

func writeModInfoLines(path string, info os.FileInfo, original string, lines []string, crlf bool) (string, error) {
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

// hideModInfoFile returns one of "changed", "unchanged" or "skipped".
// When force is true, mods with all_clients_require_mod = true are hidden too.
func hideModInfoFile(path string, force bool) (string, error) {
	info, original, lines, crlf, err := readModInfoLines(path)
	if err != nil {
		return "", err
	}

	if !force {
		for _, line := range lines {
			if isCommentLine(line) {
				continue
			}
			if allClientsRequireTrueRe.MatchString(line) {
				return "skipped", nil
			}
		}
	}

	hasClientOnly := false
	hasServerOnly := false
	lines, hasFilterTags := normalizeServerFilterTags(lines)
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

	return writeModInfoLines(path, info, original, lines, crlf)
}

// showModInfoFile restores visible flags without inventing missing fields:
// missing client_only_mod/server_only_mod already mean visible in DST.
func showModInfoFile(path string) (string, error) {
	info, original, lines, crlf, err := readModInfoLines(path)
	if err != nil {
		return "", err
	}
	lines, _ = normalizeServerFilterTags(lines)
	for i, line := range lines {
		if isCommentLine(line) {
			continue
		}
		if m := clientOnlyLineRe.FindStringSubmatch(line); m != nil {
			lines[i] = m[1] + "false" + m[3]
			continue
		}
		if m := serverOnlyLineRe.FindStringSubmatch(line); m != nil {
			lines[i] = m[1] + "false" + m[3]
		}
	}
	return writeModInfoLines(path, info, original, lines, crlf)
}

// normalizeServerFilterTags collapses every active server_filter_tags
// assignment, including multi-line table blocks, into a single "{}" line.
// Mods such as Show Me assign server_filter_tags twice (one of them a
// multi-line table); a line-based regex would insert another empty assignment
// and leave the later table to override it at Lua runtime.
func normalizeServerFilterTags(lines []string) ([]string, bool) {
	out := make([]string, 0, len(lines))
	replaced := false
	for i := 0; i < len(lines); {
		line := lines[i]
		if isCommentLine(line) {
			out = append(out, line)
			i++
			continue
		}
		m := serverFilterTagsStartRe.FindStringSubmatch(line)
		if m == nil {
			out = append(out, line)
			i++
			continue
		}
		endLine, endCol, ok := findTableBlockEnd(lines, i, len(m[1]))
		if !ok {
			out = append(out, line)
			i++
			continue
		}
		suffix := lines[endLine][endCol+1:]
		if !replaced {
			out = append(out, m[1]+"{}"+suffix)
			replaced = true
		}
		i = endLine + 1
	}
	return out, replaced
}

// findTableBlockEnd finds the closing '}' for the table beginning at
// lines[startLine][startCol]. It skips string literals, escapes and Lua line
// comments so braces inside values do not prematurely end the table.
func findTableBlockEnd(lines []string, startLine, startCol int) (int, int, bool) {
	depth := 0
	var quote byte
	for li := startLine; li < len(lines); li++ {
		line := lines[li]
		col := 0
		if li == startLine {
			col = startCol
		}
		for col < len(line) {
			c := line[col]
			if quote != 0 {
				if c == '\\' {
					col += 2
					continue
				}
				if c == quote {
					quote = 0
				}
				col++
				continue
			}
			if c == '"' || c == '\'' {
				quote = c
				col++
				continue
			}
			if c == '-' && col+1 < len(line) && line[col+1] == '-' {
				break
			}
			if c == '{' {
				depth++
			} else if c == '}' {
				depth--
				if depth == 0 {
					return li, col, true
				}
			}
			col++
		}
	}
	return 0, 0, false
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
// result without distinguishing configuration errors. It applies auto mode.
func HideAll(files []string) (Result, error) {
	result := Result{Mode: dstConfig.HideModsAuto}
	for _, path := range files {
		action, err := hideModInfoFile(path, false)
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
