package dstConfig

type DstConfig struct {
	Steamcmd                   string `json:"steamcmd"`
	Force_install_dir          string `json:"force_install_dir"`
	DoNotStarveServerDirectory string `json:"donot_starve_server_directory"`
	Cluster                    string `json:"cluster"`
	Backup                     string `json:"backup"`
	Mod_download_path          string `json:"mod_download_path"`
	Bin                        int    `json:"bin"`
	Beta                       int    `json:"beta"`
	// Hide_mods 开启后，面板在启动世界、保存模组配置/更新模组时自动隐藏
	// 非客户端必需模组的 modinfo.lua（铁律：隐藏不是卸载）。旧配置缺少此项时默认开启。
	Hide_mods bool `json:"hide_mods"`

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
