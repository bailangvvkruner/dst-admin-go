package update

import (
	"os"
	"path/filepath"
	"runtime"
	"testing"

	"dst-admin-go/internal/service/dstConfig"
)

func TestRestoreLuaJITLauncherRunsInstaller(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("install_linux.sh requires bash")
	}
	root := t.TempDir()
	modDir := filepath.Join(root, "mods", "DontStarveLuaJit2")
	if err := os.MkdirAll(modDir, 0755); err != nil {
		t.Fatal(err)
	}
	script := filepath.Join(modDir, "install_linux.sh")
	if err := os.WriteFile(script, []byte("#!/bin/bash\nprintf installed > installed.txt\n"), 0755); err != nil {
		t.Fatal(err)
	}
	if err := restoreLuaJITLauncher(dstConfig.DstConfig{Force_install_dir: root}); err != nil {
		t.Fatalf("restoreLuaJITLauncher: %v", err)
	}
	data, err := os.ReadFile(filepath.Join(modDir, "installed.txt"))
	if err != nil {
		t.Fatal(err)
	}
	if string(data) != "installed" {
		t.Fatalf("unexpected installer output %q", data)
	}
}

func TestRestoreLuaJITLauncherWithoutMods(t *testing.T) {
	if err := restoreLuaJITLauncher(dstConfig.DstConfig{Force_install_dir: t.TempDir()}); err != nil {
		t.Fatalf("missing mods dir should be a no-op: %v", err)
	}
}
