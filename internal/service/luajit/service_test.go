package luajit

import (
	"dst-admin-go/internal/service/dstConfig"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

type fakeConfig struct {
	cfg dstConfig.DstConfig
}

func (f *fakeConfig) GetDstConfig(string) (dstConfig.DstConfig, error) {
	return f.cfg, nil
}

func (f *fakeConfig) SaveDstConfig(_ string, cfg dstConfig.DstConfig) error {
	f.cfg = cfg
	return nil
}

func writeFile(t *testing.T, path string, size int, mode os.FileMode) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, make([]byte, size), mode); err != nil {
		t.Fatal(err)
	}
}

func TestStatusDetectsHealthyX64Install(t *testing.T) {
	root := t.TempDir()
	writeFile(t, filepath.Join(root, "mods", DefaultModName, "libInjector.so"), 64, 0644)
	writeFile(t, filepath.Join(root, "mods", DefaultModName, "bin64", "linux", "runtime-glibc239", "ld-linux-x86-64.so.2"), 64, 0755)
	writeFile(t, filepath.Join(root, "bin64", "lib64", "libInjector.so"), 64, 0644)
	writeFile(t, filepath.Join(root, "bin64", "dontstarve_dedicated_server_nullrenderer_x64"), 2*1024*1024, 0755)
	launcher := filepath.Join(root, "bin64", "dontstarve_dedicated_server_nullrenderer_x64_luajit")
	writeFile(t, launcher, 64, 0755)
	marker := filepath.Join(root, MarkerRelPath)
	writeFile(t, marker, 1, 0644)
	if err := os.WriteFile(marker, []byte(filepath.Join(root, "mods", DefaultModName, "libInjector.so")+"\n"), 0644); err != nil {
		t.Fatal(err)
	}
	cfg := &fakeConfig{cfg: dstConfig.DstConfig{
		Force_install_dir: root,
		Bin:               dstConfig.BinLuaJITX64,
	}}
	service := NewService(cfg)
	status, err := service.Status("Cluster_1")
	if err != nil {
		t.Fatal(err)
	}
	if !status.Installed || !status.LuaJIT || status.Arch != "64" || status.Runtime != "glibc239" {
		t.Fatalf("unexpected status: %+v", status)
	}
	if err := service.Ensure("Cluster_1"); err != nil {
		t.Fatalf("ensure should be a no-op for healthy install: %v", err)
	}
}

func TestStatusRejectsStockWrapperForExplicitLuaJITMode(t *testing.T) {
	root := t.TempDir()
	writeFile(t, filepath.Join(root, "mods", DefaultModName, "libInjector.so"), 64, 0644)
	writeFile(t, filepath.Join(root, "bin64", "lib64", "libInjector.so"), 64, 0644)
	writeFile(t, filepath.Join(root, "bin64", "dontstarve_dedicated_server_nullrenderer_x64"), 200, 0755)
	writeFile(t, filepath.Join(root, "bin64", "dontstarve_dedicated_server_nullrenderer_x64_luajit"), 64, 0755)
	marker := filepath.Join(root, MarkerRelPath)
	writeFile(t, marker, 1, 0644)
	if err := os.WriteFile(marker, []byte(filepath.Join(root, "mods", DefaultModName, "libInjector.so")+"\n"), 0644); err != nil {
		t.Fatal(err)
	}
	service := NewService(&fakeConfig{cfg: dstConfig.DstConfig{
		Force_install_dir: root,
		Bin:               dstConfig.BinLuaJITX64,
	}})
	status, err := service.Status("Cluster_1")
	if err != nil {
		t.Fatal(err)
	}
	if status.Installed {
		t.Fatalf("stock wrapper must not count as an explicit LuaJIT installation: %+v", status)
	}
}

func TestStatusDetectsHealthyX86Install(t *testing.T) {
	root := t.TempDir()
	writeFile(t, filepath.Join(root, "mods", DefaultModName, "libInjector.so"), 64, 0644)
	writeFile(t, filepath.Join(root, "bin", "lib32", "libInjector.so"), 64, 0644)
	writeFile(t, filepath.Join(root, "bin", "dontstarve_dedicated_server_nullrenderer"), 2*1024*1024, 0755)
	writeFile(t, filepath.Join(root, "bin", "dontstarve_dedicated_server_nullrenderer_luajit"), 64, 0755)
	marker := filepath.Join(root, MarkerRelPath)
	writeFile(t, marker, 1, 0644)
	if err := os.WriteFile(marker, []byte(filepath.Join(root, "mods", DefaultModName, "libInjector.so")+"\n"), 0644); err != nil {
		t.Fatal(err)
	}
	service := NewService(&fakeConfig{cfg: dstConfig.DstConfig{
		Force_install_dir: root,
		Bin:               dstConfig.BinLuaJITX86,
	}})
	status, err := service.Status("Cluster_1")
	if err != nil {
		t.Fatal(err)
	}
	if !status.Installed || status.Arch != "32" || status.Runtime != "system" {
		t.Fatalf("unexpected status: %+v", status)
	}
}

func TestEnsureNoopForStockModes(t *testing.T) {
	root := t.TempDir()
	service := NewService(&fakeConfig{cfg: dstConfig.DstConfig{
		Force_install_dir: root,
		Bin:               dstConfig.Bin32,
	}})
	if err := service.Ensure("Cluster_1"); err != nil {
		t.Fatalf("stock mode should not auto-install LuaJIT: %v", err)
	}
}

func TestInstallReportsScriptFailure(t *testing.T) {
	root := t.TempDir()
	script := filepath.Join(t.TempDir(), "fake-install.sh")
	if err := os.WriteFile(script, []byte("#!/bin/bash\necho fake-failure >&2\nexit 7\n"), 0755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("DST_ADMIN_LUAJIT_SCRIPT", script)
	service := NewService(&fakeConfig{cfg: dstConfig.DstConfig{
		Force_install_dir: root,
		Bin:               dstConfig.BinLuaJITX86,
	}})
	_, err := service.Install("Cluster_1", InstallOptions{Arch: "32"})
	if err == nil {
		t.Fatal("expected install failure")
	}
	if !strings.Contains(err.Error(), "fake-failure") {
		t.Fatalf("install error should include script output: %v", err)
	}
}

func TestEnsureRepairsBrokenLuaJITViaScript(t *testing.T) {
	root := t.TempDir()
	writeFile(t, filepath.Join(root, "mods", DefaultModName, "libInjector.so"), 64, 0644)
	writeFile(t, filepath.Join(root, "mods", DefaultModName, "install_linux.sh"), 64, 0644)
	writeFile(t, filepath.Join(root, "mods", DefaultModName, "bin", "linux", "lib32", "libInjector.so"), 64, 0644)
	writeFile(t, filepath.Join(root, "bin", "lib32", "libInjector.so"), 64, 0644)
	writeFile(t, filepath.Join(root, "bin", "dontstarve_dedicated_server_nullrenderer"), 200, 0755)
	writeFile(t, filepath.Join(root, "bin", "dontstarve_dedicated_server_nullrenderer_luajit"), 64, 0755)
	argsFile := filepath.Join(t.TempDir(), "args.txt")
	script := filepath.Join(t.TempDir(), "fake-install.sh")
	body := "#!/bin/bash\nprintf '%s\\n' \"$@\" > \"$FAKE_ARGS\"\necho ensure-failure >&2\nexit 9\n"
	if err := os.WriteFile(script, []byte(body), 0755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("DST_ADMIN_LUAJIT_SCRIPT", script)
	t.Setenv("FAKE_ARGS", argsFile)
	service := NewService(&fakeConfig{cfg: dstConfig.DstConfig{
		Force_install_dir: root,
		Bin:               dstConfig.BinLuaJITX86,
	}})
	err := service.Ensure("Cluster_1")
	if err == nil || !strings.Contains(err.Error(), "ensure-failure") {
		t.Fatalf("Ensure should run the repair installer and return its error: %v", err)
	}
	data, readErr := os.ReadFile(argsFile)
	if readErr != nil {
		t.Fatal(readErr)
	}
	args := string(data)
	for _, want := range []string{"--arch\n32", "--repair", "--hide", "--selftest", "--no-set-bin"} {
		if !strings.Contains(args, want) {
			t.Fatalf("installer args missing %q:\n%s", want, args)
		}
	}
}

func TestResolveArch(t *testing.T) {
	if arch, err := resolveArch(dstConfig.DstConfig{Bin: dstConfig.BinLuaJITX86}, "auto"); err != nil || arch != "32" {
		t.Fatalf("resolveArch x86: %q %v", arch, err)
	}
	if arch, err := resolveArch(dstConfig.DstConfig{Bin: dstConfig.BinLuaJITX64}, "auto"); err != nil || arch != "64" {
		t.Fatalf("resolveArch x64: %q %v", arch, err)
	}
	if arch, err := resolveArch(dstConfig.DstConfig{Bin: dstConfig.Bin64}, "x86"); err != nil || arch != "32" {
		t.Fatalf("resolveArch explicit: %q %v", arch, err)
	}
	if _, err := resolveArch(dstConfig.DstConfig{}, "mips"); err == nil {
		t.Fatal("expected unsupported arch error")
	}
}
