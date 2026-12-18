package tmi

import (
	"archive/zip"
	"dst-admin-go/internal/pkg/utils"
	"fmt"
	"io"
	"log"
	"os"
	"path/filepath"
	"regexp"
	"strings"
)

var iconEntryRe = regexp.MustCompile(`^images/inventoryimages\d+\.(xml|tex)$`)

// EnsureIcons 从游戏 data/databundles/images.zip 解包 inventoryimages 图集。
// 图标会缓存到 data/tmi/images，只需成功执行一次。
func (s *Service) EnsureIcons() error {
	s.iconMu.Lock()
	defer s.iconMu.Unlock()
	if s.iconReady {
		return nil
	}
	if s.iconErr != nil {
		return s.iconErr
	}
	if s.iconDir == "" {
		s.iconErr = fmt.Errorf("TMI 图标目录未初始化")
		return s.iconErr
	}
	if _, err := os.Stat(filepath.Join(s.iconDir, ".ready")); err == nil {
		s.iconReady = true
		return nil
	}
	if err := s.extractIcons(); err != nil {
		s.iconErr = err
		return err
	}
	s.iconReady = true
	return nil
}

func (s *Service) extractIcons() error {
	if s.dstConfig == nil {
		return fmt.Errorf("配置服务不可用")
	}
	cfg, err := s.dstConfig.GetDstConfig("")
	if err != nil {
		return err
	}
	gameDir := strings.TrimSpace(cfg.Force_install_dir)
	if gameDir == "" {
		return fmt.Errorf("未配置游戏安装目录")
	}
	if cfg.Beta == 1 {
		gameDir += "-beta"
	}
	zipPath := filepath.Join(gameDir, "data", "databundles", "images.zip")
	if _, err := os.Stat(zipPath); err != nil {
		return fmt.Errorf("未找到游戏图片包 %s: %w", zipPath, err)
	}
	if err := os.MkdirAll(s.iconDir, 0o755); err != nil {
		return err
	}
	extractDir := filepath.Join(s.iconDir, "_extract")
	_ = os.RemoveAll(extractDir)
	if err := os.MkdirAll(extractDir, 0o755); err != nil {
		return err
	}
	defer os.RemoveAll(extractDir)

	zr, err := zip.OpenReader(zipPath)
	if err != nil {
		return fmt.Errorf("打开 images.zip 失败: %w", err)
	}
	defer zr.Close()

	xmlCount := 0
	for _, f := range zr.File {
		if !iconEntryRe.MatchString(f.Name) {
			continue
		}
		if err := extractZipFile(f, extractDir); err != nil {
			return err
		}
		if strings.HasSuffix(f.Name, ".xml") {
			xmlCount++
		}
	}
	if xmlCount == 0 {
		return fmt.Errorf("images.zip 中未找到 inventoryimages 图集")
	}

	imagesDir := filepath.Join(extractDir, "images")
	entries, err := os.ReadDir(imagesDir)
	if err != nil {
		return err
	}
	moved := 0
	for _, entry := range entries {
		if entry.IsDir() || !strings.HasSuffix(strings.ToLower(entry.Name()), ".xml") {
			continue
		}
		xmlPath := filepath.Join(imagesDir, entry.Name())
		outputDir, count, err := utils.Unpack(xmlPath, extractDir)
		if err != nil {
			return fmt.Errorf("解包 %s 失败: %w", entry.Name(), err)
		}
		files, err := os.ReadDir(outputDir)
		if err != nil {
			return err
		}
		for _, f := range files {
			if f.IsDir() || !strings.HasSuffix(strings.ToLower(f.Name()), ".png") {
				continue
			}
			src := filepath.Join(outputDir, f.Name())
			dst := filepath.Join(s.iconDir, f.Name())
			if err := moveFile(src, dst); err != nil {
				return err
			}
			moved++
		}
		_ = os.RemoveAll(outputDir)
		log.Printf("TMI 图标图集 %s 解包完成: %d 张", entry.Name(), count)
	}
	if moved == 0 {
		return fmt.Errorf("图标解包结果为空")
	}
	if err := os.WriteFile(filepath.Join(s.iconDir, ".ready"), []byte("ok\n"), 0o644); err != nil {
		return err
	}
	log.Printf("TMI 图标缓存已就绪: %d 张，目录 %s", moved, s.iconDir)
	return nil
}

func extractZipFile(f *zip.File, destDir string) error {
	dest := filepath.Join(destDir, filepath.FromSlash(f.Name))
	absDest, err := filepath.Abs(dest)
	if err != nil {
		return err
	}
	absDir, err := filepath.Abs(destDir)
	if err != nil {
		return err
	}
	if !strings.HasPrefix(absDest, absDir+string(os.PathSeparator)) {
		return fmt.Errorf("非法压缩包路径: %s", f.Name)
	}
	if err := os.MkdirAll(filepath.Dir(dest), 0o755); err != nil {
		return err
	}
	rc, err := f.Open()
	if err != nil {
		return err
	}
	defer rc.Close()
	out, err := os.OpenFile(dest, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, 0o644)
	if err != nil {
		return err
	}
	_, copyErr := io.Copy(out, rc)
	closeErr := out.Close()
	if copyErr != nil {
		return copyErr
	}
	return closeErr
}

func moveFile(src, dst string) error {
	if err := os.Rename(src, dst); err == nil {
		return nil
	}
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()
	out, err := os.OpenFile(dst, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, 0o644)
	if err != nil {
		return err
	}
	if _, err := io.Copy(out, in); err != nil {
		out.Close()
		return err
	}
	if err := out.Close(); err != nil {
		return err
	}
	return os.Remove(src)
}

// IconFile 返回 prefab 对应的本地 PNG 路径。别名会回退到真实 prefab 的图标。
func (s *Service) IconFile(clusterName, prefab string) (string, error) {
	prefab = strings.TrimSpace(prefab)
	if !safePrefabRe.MatchString(prefab) || strings.Contains(prefab, "..") {
		return "", fmt.Errorf("无效的 prefab")
	}
	if err := s.EnsureIcons(); err != nil {
		return "", err
	}
	candidates := []string{prefab, strings.ToLower(prefab)}
	if catalog, err := s.getCatalog(clusterName, false); err == nil {
		iconPrefab := s.iconPrefabFor(catalog, prefab)
		if iconPrefab != prefab {
			candidates = append(candidates, iconPrefab, strings.ToLower(iconPrefab))
		}
	}
	seen := map[string]bool{}
	for _, c := range candidates {
		if c == "" || seen[c] {
			continue
		}
		seen[c] = true
		p := filepath.Join(s.iconDir, c+".png")
		if st, err := os.Stat(p); err == nil && !st.IsDir() {
			return p, nil
		}
	}
	return "", os.ErrNotExist
}
