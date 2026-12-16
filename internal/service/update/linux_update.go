package update

import (
	"dst-admin-go/internal/pkg/utils/shellUtils"
	"dst-admin-go/internal/service/dstConfig"
	"dst-admin-go/internal/service/luajit"
	"dst-admin-go/internal/service/moddownload"
	"errors"
	"fmt"
	"log"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
)

type LinuxUpdate struct {
	dstConfig dstConfig.Config
	repair    *moddownload.Service
	luaJIT    *luajit.Service
}

func NewLinuxUpdate(dstConfig dstConfig.Config, repair *moddownload.Service, luaJIT *luajit.Service) *LinuxUpdate {
	return &LinuxUpdate{
		dstConfig: dstConfig,
		repair:    repair,
		luaJIT:    luaJIT,
	}
}

func (u LinuxUpdate) Update(clusterName string) error {
	config, err := u.dstConfig.GetDstConfig(clusterName)
	if err != nil {
		return err
	}
	updateCommand, err := LinuxUpdateCommand(config)
	if err != nil {
		return err
	}
	log.Println("正在更新游戏", "cluster: ", clusterName, "command: ", updateCommand)
	_, err = shellUtils.Shell(updateCommand)
	if err == nil {
		return u.repairAfterUpdate(clusterName)
	}

	log.Println("更新游戏失败，清理 Steam 下载缓存后重试一次", "cluster: ", clusterName, "error: ", err)
	cleanupSteamDownloadCache(config)
	_, retryErr := shellUtils.Shell(updateCommand)
	if retryErr != nil {
		return retryErr
	}
	return u.repairAfterUpdate(clusterName)
}

func (u LinuxUpdate) repairAfterUpdate(clusterName string) error {
	var errs []error
	if err := u.repair.Ensure(clusterName); err != nil {
		errs = append(errs, fmt.Errorf("游戏已更新，但模组下载自动修复失败: %w", err))
	}
	config, err := u.dstConfig.GetDstConfig(clusterName)
	if err != nil {
		errs = append(errs, err)
	} else if dstConfig.IsLuaJIT(config.Bin) {
		service := u.luaJIT
		if service == nil {
			service = luajit.NewService(u.dstConfig)
		}
		if err := service.Ensure(clusterName); err != nil {
			errs = append(errs, fmt.Errorf("游戏已更新，但 LuaJIT 启动器恢复失败: %w", err))
		}
	} else if err := restoreLuaJITLauncher(config); err != nil {
		errs = append(errs, fmt.Errorf("游戏已更新，但 LuaJIT 启动器恢复失败: %w", err))
	}
	return errors.Join(errs...)
}

// SteamCMD manifest validation restores the stock nullrenderer and overwrites
// the LuaJIT launcher shell. Re-run the mod's installer when it is present.
func restoreLuaJITLauncher(config dstConfig.DstConfig) error {
	installDir := config.Force_install_dir
	if config.Beta == 1 {
		installDir += "-beta"
	}
	entries, err := os.ReadDir(filepath.Join(installDir, "mods"))
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	for _, entry := range entries {
		if !entry.IsDir() || !strings.EqualFold(entry.Name(), "DontStarveLuaJIT2") {
			continue
		}
		modDir := filepath.Join(installDir, "mods", entry.Name())
		script := filepath.Join(modDir, "install_linux.sh")
		info, err := os.Stat(script)
		if errors.Is(err, os.ErrNotExist) {
			continue
		}
		if err != nil {
			return err
		}
		if !info.Mode().IsRegular() {
			continue
		}
		cmd := exec.Command("bash", script)
		cmd.Dir = modDir
		output, err := cmd.CombinedOutput()
		if err != nil {
			return fmt.Errorf("%s: %w: %s", script, err, strings.TrimSpace(string(output)))
		}
		log.Printf("LuaJIT 启动器已恢复: %s\n%s", script, strings.TrimSpace(string(output)))
		return nil
	}
	return nil
}

func cleanupSteamDownloadCache(config dstConfig.DstConfig) {
	dstInstallDir := config.Force_install_dir
	if config.Beta == 1 {
		dstInstallDir += "-beta"
	}
	paths := []string{
		filepath.Join(dstInstallDir, "steamapps", "downloading"),
		filepath.Join(dstInstallDir, "steamapps", "temp"),
		filepath.Join(dstInstallDir, "steamapps", "appmanifest_343050.acf"),
	}
	for _, path := range paths {
		if err := os.RemoveAll(path); err != nil {
			log.Println("清理 Steam 下载缓存失败", "path: ", path, "error: ", err)
		}
	}
}
