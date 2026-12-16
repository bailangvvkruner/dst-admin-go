package moddownload

import (
	"os"
	"path/filepath"
	"testing"

	"dst-admin-go/internal/service/dstConfig"
)

type fakeConfig struct {
	config dstConfig.DstConfig
}

func (f fakeConfig) GetDstConfig(string) (dstConfig.DstConfig, error) {
	return f.config, nil
}

func (f fakeConfig) SaveDstConfig(string, dstConfig.DstConfig) error { return nil }

func TestReplaceCopiesSteamclientIntoLibDirs(t *testing.T) {
	root := t.TempDir()
	steamcmd := filepath.Join(root, "steamcmd")
	installDir := filepath.Join(root, "dst")
	for _, dir := range []string{
		filepath.Join(steamcmd, "linux32"),
		filepath.Join(steamcmd, "linux64"),
		filepath.Join(installDir, "bin", "lib32"),
		filepath.Join(installDir, "bin64", "lib64"),
	} {
		if err := os.MkdirAll(dir, 0755); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(filepath.Join(steamcmd, "linux32", "steamclient.so"), []byte("steam32"), 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(steamcmd, "linux64", "steamclient.so"), []byte("steam64"), 0755); err != nil {
		t.Fatal(err)
	}
	svc := NewService(fakeConfig{config: dstConfig.DstConfig{
		Steamcmd:          steamcmd,
		Force_install_dir: installDir,
	}}, root)
	if err := svc.replace("cluster", true); err != nil {
		t.Fatalf("replace: %v", err)
	}
	for path, want := range map[string]string{
		filepath.Join(installDir, "bin", "lib32", "steamclient.so"):   "steam32",
		filepath.Join(installDir, "bin64", "lib64", "steamclient.so"): "steam64",
	} {
		data, err := os.ReadFile(path)
		if err != nil {
			t.Fatalf("read %s: %v", path, err)
		}
		if string(data) != want {
			t.Fatalf("%s = %q, want %q", path, data, want)
		}
	}
	for _, wrong := range []string{
		filepath.Join(installDir, "bin", "steamclient.so"),
		filepath.Join(installDir, "bin64", "steamclient.so"),
	} {
		if _, err := os.Stat(wrong); !os.IsNotExist(err) {
			t.Fatalf("unexpected file %s (err=%v)", wrong, err)
		}
	}
}
