package luajit

import (
	"bytes"
	"dst-admin-go/internal/service/dstConfig"
	"fmt"
	"log"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
)

const (
	DefaultModName = "DontStarveLuaJIT2"
	MarkerRelPath  = "data/unsafedata/ds_luajit_injector.path"
	RuntimeDirRel  = "bin64/linux/runtime-glibc239"
	maxOutputBytes = 32 * 1024
)

type Service struct {
	config dstConfig.Config
	mu     sync.Mutex
}

func NewService(config dstConfig.Config) *Service {
	return &Service{config: config}
}

type Status struct {
	Bin        int    `json:"bin"`
	BinName    string `json:"bin_name"`
	Arch       string `json:"arch"`
	LuaJIT     bool   `json:"luajit"`
	Supported  bool   `json:"supported"`
	Reason     string `json:"reason,omitempty"`
	Installed  bool   `json:"installed"`
	GameDir    string `json:"game_dir"`
	ModDir     string `json:"mod_dir"`
	Stub       string `json:"stub"`
	Launcher   string `json:"launcher"`
	Marker     string `json:"marker"`
	Runtime    string `json:"runtime"`
	RuntimeDir string `json:"runtime_dir,omitempty"`
	Installer  string `json:"installer"`
}

type InstallOptions struct {
	Arch     string `json:"arch"`
	Hide     *bool  `json:"hide,omitempty"`
	Selftest *bool  `json:"selftest,omitempty"`
	Force    bool   `json:"force"`
	SetBin   bool   `json:"set_bin"`
	Repair   bool   `json:"repair,omitempty"`
}

type InstallResult struct {
	Status Status `json:"status"`
	Output string `json:"output"`
}

func boolPtr(value bool) *bool { return &value }

func gameDir(c dstConfig.DstConfig) string {
	dir := c.Force_install_dir
	if c.Beta == 1 {
		dir += "-beta"
	}
	if dir == "" {
		return ""
	}
	return filepath.Clean(dir)
}

func pathsFor(game, arch string) (bindir, launcherName, stockName string) {
	if arch == "32" {
		return "bin", "dontstarve_dedicated_server_nullrenderer_luajit", "dontstarve_dedicated_server_nullrenderer"
	}
	return "bin64", "dontstarve_dedicated_server_nullrenderer_x64_luajit", "dontstarve_dedicated_server_nullrenderer_x64"
}

func stubPath(game, arch string) string {
	if arch == "32" {
		return filepath.Join(game, "bin", "lib32", "libInjector.so")
	}
	return filepath.Join(game, "bin64", "lib64", "libInjector.so")
}

func findModDir(game string) string {
	for _, name := range []string{DefaultModName, "DontStarveLuaJit2"} {
		dir := filepath.Join(game, "mods", name)
		if info, err := os.Stat(dir); err == nil && info.IsDir() {
			return dir
		}
	}
	return filepath.Join(game, "mods", DefaultModName)
}

func isRegularNonEmpty(path string) bool {
	info, err := os.Stat(path)
	return err == nil && info.Mode().IsRegular() && info.Size() > 0
}

func isExecutable(path string) bool {
	info, err := os.Stat(path)
	return err == nil && info.Mode().IsRegular() && info.Mode().Perm()&0111 != 0
}

// Real DST binaries are several megabytes; LuaJIT wrappers are small shell
// scripts. This keeps the stock modes separate from the explicit LuaJIT modes.
func stockBinaryIntact(path string) bool {
	info, err := os.Stat(path)
	return err == nil && info.Mode().IsRegular() && info.Size() > 1024*1024
}

func markerMatches(game, modDir string) bool {
	data, err := os.ReadFile(filepath.Join(game, MarkerRelPath))
	if err != nil {
		return false
	}
	line := strings.TrimSpace(strings.Split(string(data), "\n")[0])
	want := filepath.Join(modDir, "libInjector.so")
	if line == want {
		return true
	}
	lineAbs, err1 := filepath.Abs(line)
	wantAbs, err2 := filepath.Abs(want)
	return err1 == nil && err2 == nil && lineAbs == wantAbs
}

func (s *Service) findInstaller() string {
	if override := strings.TrimSpace(os.Getenv("DST_ADMIN_LUAJIT_SCRIPT")); override != "" {
		if isRegularNonEmpty(override) {
			return override
		}
		return ""
	}
	candidates := []string{}
	if exe, err := os.Executable(); err == nil {
		dir := filepath.Dir(exe)
		candidates = append(candidates,
			filepath.Join(dir, "install-luajit.sh"),
			filepath.Join(dir, "scripts", "install-luajit.sh"),
		)
	}
	if cwd, err := os.Getwd(); err == nil {
		candidates = append(candidates,
			filepath.Join(cwd, "install-luajit.sh"),
			filepath.Join(cwd, "scripts", "install-luajit.sh"),
		)
	}
	candidates = append(candidates, "/app/install-luajit.sh", "/app/scripts/install-luajit.sh")
	for _, candidate := range candidates {
		if isRegularNonEmpty(candidate) {
			return candidate
		}
	}
	return ""
}

func (s *Service) statusForArch(c dstConfig.DstConfig, arch string) Status {
	game := gameDir(c)
	status := Status{
		Bin:       c.Bin,
		BinName:   dstConfig.BinName(c.Bin),
		Arch:      arch,
		LuaJIT:    dstConfig.IsLuaJIT(c.Bin),
		GameDir:   game,
		Installer: s.findInstaller(),
	}
	if runtime.GOOS != "linux" {
		status.Reason = "LuaJIT 自动安装仅支持 Linux 面板"
		return status
	}
	status.Supported = true
	if arch == "" {
		status.Arch = dstConfig.ArchForBin(c.Bin)
		arch = status.Arch
	}
	if arch == "64" && runtime.GOARCH != "amd64" {
		status.Supported = false
		status.Reason = "64 位 LuaJIT 自动安装需要 amd64 面板环境"
	}
	if game == "" {
		status.Reason = "请先在面板中配置游戏安装目录"
		return status
	}
	bindir, launcherName, stockName := pathsFor(game, arch)
	modDir := findModDir(game)
	status.ModDir = modDir
	status.Stub = stubPath(game, arch)
	status.Launcher = filepath.Join(game, bindir, launcherName)
	status.Marker = filepath.Join(game, MarkerRelPath)
	if arch == "64" {
		status.Runtime = "system"
		status.RuntimeDir = filepath.Join(modDir, RuntimeDirRel)
		if isRegularNonEmpty(filepath.Join(status.RuntimeDir, "ld-linux-x86-64.so.2")) {
			status.Runtime = "glibc239"
		}
	} else {
		status.Runtime = "system"
	}
	status.Installed = isRegularNonEmpty(filepath.Join(modDir, "libInjector.so")) &&
		isRegularNonEmpty(status.Stub) &&
		isExecutable(status.Launcher) &&
		stockBinaryIntact(filepath.Join(game, bindir, stockName)) &&
		markerMatches(game, modDir)
	return status
}

func (s *Service) Status(clusterName string) (Status, error) {
	c, err := s.config.GetDstConfig(clusterName)
	if err != nil {
		return Status{}, err
	}
	return s.statusForArch(c, dstConfig.ArchForBin(c.Bin)), nil
}

func normalizeArch(arch string) (string, error) {
	switch strings.ToLower(strings.TrimSpace(arch)) {
	case "32", "x86", "x86_32", "386", "i386":
		return "32", nil
	case "64", "x64", "x86_64", "amd64":
		return "64", nil
	case "", "auto":
		return "", nil
	default:
		return "", fmt.Errorf("不支持的 LuaJIT 架构: %s", arch)
	}
}

func resolveArch(c dstConfig.DstConfig, requested string) (string, error) {
	arch, err := normalizeArch(requested)
	if err != nil {
		return "", err
	}
	if arch != "" {
		return arch, nil
	}
	if fromBin, ok := dstConfig.LuaJITArch(c.Bin); ok {
		return fromBin, nil
	}
	return dstConfig.ArchForBin(c.Bin), nil
}

func canRepair(game, modDir, arch string) bool {
	if !isRegularNonEmpty(filepath.Join(modDir, "libInjector.so")) {
		return false
	}
	if !isRegularNonEmpty(filepath.Join(modDir, "install_linux.sh")) {
		return false
	}
	var payloadStub string
	if arch == "32" {
		payloadStub = filepath.Join(modDir, "bin", "linux", "lib32", "libInjector.so")
	} else {
		payloadStub = filepath.Join(modDir, "bin64", "linux", "lib64", "libInjector.so")
	}
	return isRegularNonEmpty(payloadStub)
}

func tailOutput(s string) string {
	if len(s) <= maxOutputBytes {
		return s
	}
	return s[len(s)-maxOutputBytes:]
}

func (s *Service) runInstaller(clusterName string, opts InstallOptions, arch string) (InstallResult, error) {
	script := s.findInstaller()
	if script == "" {
		return InstallResult{}, fmt.Errorf("找不到 LuaJIT 安装脚本 install-luajit.sh，请确认镜像内包含 /app/install-luajit.sh")
	}
	c, err := s.config.GetDstConfig(clusterName)
	if err != nil {
		return InstallResult{}, err
	}
	game := gameDir(c)
	if game == "" {
		return InstallResult{}, fmt.Errorf("未配置游戏安装目录 force_install_dir")
	}
	if info, err := os.Stat(game); err != nil || !info.IsDir() {
		return InstallResult{}, fmt.Errorf("游戏目录不存在: %s", game)
	}
	args := []string{script, "--arch", arch, "--game-dir", game, "--no-set-bin"}
	if opts.Repair {
		args = append(args, "--repair")
	}
	if opts.Hide != nil && *opts.Hide {
		args = append(args, "--hide")
	}
	if opts.Selftest != nil && *opts.Selftest {
		args = append(args, "--selftest")
	}
	if opts.Force {
		args = append(args, "--force")
	}
	cmd := exec.Command("bash", args...)
	cmd.Dir = game
	var out bytes.Buffer
	cmd.Stdout = &out
	cmd.Stderr = &out
	log.Printf("运行 LuaJIT 安装器: arch=%s repair=%v hide=%v selftest=%v", arch, opts.Repair, opts.Hide != nil && *opts.Hide, opts.Selftest != nil && *opts.Selftest)
	runErr := cmd.Run()
	output := out.String()
	result := InstallResult{Output: output}
	if runErr != nil {
		return result, fmt.Errorf("LuaJIT 安装失败: %w\n%s", runErr, tailOutput(output))
	}
	if opts.SetBin {
		newBin := dstConfig.BinLuaJITX64
		if arch == "32" {
			newBin = dstConfig.BinLuaJITX86
		}
		c.Bin = newBin
		if err := s.config.SaveDstConfig(clusterName, c); err != nil {
			return result, fmt.Errorf("LuaJIT 已安装，但保存面板启动模式失败: %w", err)
		}
	}
	status := s.statusForArch(c, arch)
	if !status.Installed {
		return result, fmt.Errorf("LuaJIT 安装脚本执行完成，但安装校验未通过；请查看安装日志\n%s", tailOutput(output))
	}
	result.Status = status
	return result, nil
}

func (s *Service) Install(clusterName string, opts InstallOptions) (InstallResult, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if runtime.GOOS != "linux" {
		return InstallResult{}, fmt.Errorf("LuaJIT 自动安装仅支持 Linux 面板")
	}
	c, err := s.config.GetDstConfig(clusterName)
	if err != nil {
		return InstallResult{}, err
	}
	arch, err := resolveArch(c, opts.Arch)
	if err != nil {
		return InstallResult{}, err
	}
	game := gameDir(c)
	modDir := findModDir(game)
	if opts.Repair && !canRepair(game, modDir, arch) {
		return InstallResult{}, fmt.Errorf("当前没有可修复的 %s 位 LuaJIT 安装包，请先执行完整安装", arch)
	}
	return s.runInstaller(clusterName, opts, arch)
}

// Ensure is called before launching a world and after a game update. It is a
// no-op for stock binary modes and for an already healthy LuaJIT installation.
func (s *Service) Ensure(clusterName string) error {
	if runtime.GOOS != "linux" {
		return nil
	}
	c, err := s.config.GetDstConfig(clusterName)
	if err != nil {
		return err
	}
	if !dstConfig.IsLuaJIT(c.Bin) {
		return nil
	}
	arch, ok := dstConfig.LuaJITArch(c.Bin)
	if !ok {
		return nil
	}
	status := s.statusForArch(c, arch)
	if status.Installed {
		return nil
	}
	game := gameDir(c)
	modDir := findModDir(game)
	repair := canRepair(game, modDir, arch)
	hide := true
	selftest := true
	if repair {
		log.Printf("检测到 LuaJIT 启动器/运行环境不完整，执行离线修复: arch=%s", arch)
	} else {
		log.Printf("未检测到 %s 位 LuaJIT 运行环境，准备自动下载安装", arch)
	}
	_, err = s.Install(clusterName, InstallOptions{
		Arch:     arch,
		Hide:     &hide,
		Selftest: &selftest,
		Repair:   repair,
	})
	return err
}

func (s *Service) Repair(clusterName string) error {
	return s.Ensure(clusterName)
}
