package dstConfig

import "testing"

func TestParseDstConfigHandlesEqualsAndExactKeys(t *testing.T) {
	data := []string{
		"steamcmd=/opt/steamcmd",
		"force_install_dir=/data/steamcmd=dst",
		"foo=steamcmd=/should-not-override",
		"cluster=MyDediServer\r",
		"bin=32",
		"beta=0",
		"conf_dir=DoNotStarveTogether",
	}
	got := parseDstConfig(data)
	if got.Steamcmd != "/opt/steamcmd" {
		t.Fatalf("Steamcmd = %q", got.Steamcmd)
	}
	if got.Force_install_dir != "/data/steamcmd=dst" {
		t.Fatalf("Force_install_dir = %q", got.Force_install_dir)
	}
	if got.Cluster != "MyDediServer" {
		t.Fatalf("Cluster = %q", got.Cluster)
	}
	if got.Bin != 32 || got.Beta != 0 {
		t.Fatalf("Bin=%d Beta=%d", got.Bin, got.Beta)
	}
	if got.Conf_dir != "DoNotStarveTogether" {
		t.Fatalf("Conf_dir = %q", got.Conf_dir)
	}
}

func TestParseDstConfigHideModsDefaultsAndParses(t *testing.T) {
	if got := parseDstConfig([]string{"bin=132"}); got.Hide_mods != HideModsAuto {
		t.Fatalf("missing hide_mods should default to auto, got %q", got.Hide_mods)
	}
	for _, raw := range []string{"1", "true", "TRUE", "yes", "on", "auto", "detect", "自动检测"} {
		if got := parseDstConfig([]string{"hide_mods=" + raw}); got.Hide_mods != HideModsAuto {
			t.Errorf("hide_mods=%s should be auto, got %q", raw, got.Hide_mods)
		}
	}
	for _, raw := range []string{"hide", "hidden", "force", "隐藏"} {
		if got := parseDstConfig([]string{"hide_mods=" + raw}); got.Hide_mods != HideModsHide {
			t.Errorf("hide_mods=%s should be hide, got %q", raw, got.Hide_mods)
		}
	}
	for _, raw := range []string{"0", "false", "no", "off", "none", "不隐藏"} {
		if got := parseDstConfig([]string{"hide_mods=" + raw}); got.Hide_mods != HideModsOff {
			t.Errorf("hide_mods=%s should be off, got %q", raw, got.Hide_mods)
		}
	}
}
