package dstConfig

import "strings"

const (
	HideModsAuto = "auto"
	HideModsHide = "hide"
	HideModsOff  = "off"
)

// NormalizeHideModsMode 将界面/配置值规范化为 auto、hide、off 三种模式。
// 兼容旧布尔配置：true/1 视为旧的自动检测行为（auto），false/0 视为不隐藏（off）。
func NormalizeHideModsMode(value string) (string, bool) {
	v := strings.ToLower(strings.TrimSpace(value))
	switch v {
	case HideModsAuto, "detect", "auto_detect", "auto-detect", "自动检测":
		return HideModsAuto, true
	case HideModsHide, "hidden", "force", "隐藏":
		return HideModsHide, true
	case HideModsOff, "none", "show", "visible", "不隐藏", "显示":
		return HideModsOff, true
	case "1", "true", "yes", "on":
		return HideModsAuto, true
	case "0", "false", "no":
		return HideModsOff, true
	default:
		return "", false
	}
}

// HideModsModeOrDefault 返回规范化后的模式，未知值回退到自动检测。
func HideModsModeOrDefault(value string) string {
	if mode, ok := NormalizeHideModsMode(value); ok {
		return mode
	}
	return HideModsAuto
}

type DstConfig struct {
	Steamcmd                   string `json:"steamcmd"`
	Force_install_dir          string `json:"force_install_dir"`
	DoNotStarveServerDirectory string `json:"donot_starve_server_directory"`
	Cluster                    string `json:"cluster"`
	Backup                     string `json:"backup"`
	Mod_download_path          string `json:"mod_download_path"`
	Bin                        int    `json:"bin"`
	Beta                       int    `json:"beta"`
	// Hide_mods 模组隐藏模式：auto=自动检测（跳过客户端必需模组），
	// hide=强制隐藏全部模组，off=不隐藏（恢复模组可见）。旧配置缺失或为布尔 true 时默认 auto。
	Hide_mods string `json:"hide_mods"`

	Ugc_directory string `json:"ugc_directory"`
	// 根目录位置
	Persistent_storage_root string `json:"persistent_storage_root"`
	// 存档相对位置
	Conf_dir string `json:"conf_dir"`

	// ContainerMode 由 DST_ADMIN_CONTAINER_MODE 环境变量决定，不写入配置文件。
	// 为 true 时，前端会锁定 steamcmd/force_install_dir/cluster 等由 Docker 镜像
	// 固定路径决定的字段，改用 volume 挂载来适配不同的存档/安装路径。
	ContainerMode    bool `json:"container_mode"`
	FlPatchSupported bool `json:"fl_patch_supported"`
}

type Config interface {
	GetDstConfig(clusterName string) (DstConfig, error)
	SaveDstConfig(clusterName string, config DstConfig) error
}
