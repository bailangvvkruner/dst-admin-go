# CLAUDE.md

本文件指导在本仓库（`bailangvvkruner/dst-admin-go`，32 位 Linux LuaJIT 分支）中开发和维护代码。改动前先读 [docs/mod-hiding.md](docs/mod-hiding.md) 与 [docs/32bit-luajit.md](docs/32bit-luajit.md)。

## 铁律（必须遵守）

1. **模组隐藏铁律**：服务器模组列表必须保持“纯净无 mod”，但功能模组必须继续运行。
   - 只改 `modinfo.lua`：`client_only_mod = true`、`server_only_mod = false`、`server_filter_tags = {}`。
   - **禁止**从 `modoverrides.lua` / `modsettings.lua` 删除模组来“隐藏”。
   - `all_clients_require_mod = true` 的模组必须跳过，不能隐藏。
   - 必须覆盖本地 `mods/`、`ugc_mods/<cluster>/<shard>/content/322330/*` 和 `mod_download_path` 下的工坊缓存副本。
   - 必须自动执行（`internal/service/modhide`，幂等，保留注释/CRLF）：启动世界前、保存模组配置、下载/更新模组后、保存 `dst_config` 时；不能只靠一次性手动修改，Steam/面板更新会覆盖 `modinfo.lua`。
   - 模组页右上角“模组隐藏”三选一（`dst_config` 的 `hide_mods`）：`auto`=自动检测（默认，跳过客户端必需模组）、`hide`=强制隐藏全部（含 `all_clients_require_mod=true`，慎用）、`off`=不隐藏并恢复可见字段；切换模式/保存配置后立即按当前模式执行。
   - 启动后验证：控制台 `KnownModIndex:GetServerModNames()` 为 0 个，同时日志有 `Loading mod:` 且功能函数存在。
2. **LuaJIT 隐藏/修复铁律**：`DontStarveLuaJit2` 依赖 `force_enable_mod.lua` 转换模组强启；DST 更新后必须重新执行 `install-luajit.sh --repair --hide --selftest --no-set-bin`（或 `Mod/install_linux.sh`），否则启动器/ELF/UGC 副本会被 SteamCMD 覆盖。
3. **禁止用 `cp -al` 硬链接复制游戏目录做安装器测试**：`install_linux.sh` 会原地改写启动器并嵌入 `mod_root=<game>/mods/...`，硬链接会把测试路径泄漏到真实目录。测试必须用独立副本。
4. **32 位 Linux 范围**：本分支只针对 32 位 Linux DST（`bin=132`）及其面板镜像；不要引入只能 64 位运行且无回退的依赖。当前镜像为 Debian 12（glibc 2.36），32 位 `libInjector.so` 最高需要 `GLIBC_2.29`，包内自带 32 位 `libstdc++.so.6.0.35`。
5. **不要在源码/文档/提交中写入账号密码、PAT、cluster token、Steam token 等真实凭据**；历史中的旧 Discord token 已从本仓库历史移除，不要把类似密钥再带回来。
6. **数据目录单一挂载**：容器默认 `persistent_storage_root=/app/data`、`force_install_dir=/app/dst-dedicated-server`、`mod_download_path=/app/mod`（OpenWrt 宿主映射到 `/data/dst/mod`），`dst_config` 位于 `/app/data/dst_config`。重建容器前先确认宿主卷挂载，不要把数据只留在容器层。
7. **前端/镜像改动必须重建并验证**：仅 `docker cp dist` 只对当前容器临时生效；必须重建镜像（`scripts/docker` 目录需包含 `dist/`、`static/`、`config.yml`、`install-luajit.sh`、`packages/linux_x86_Mod.zip`），并用 API/日志确认新版本实际生效。

## 项目概览

`dst-admin-go` 是 Go 编写的 DST 专用服务器管理面板，前端在配套仓库 `bailangvvkruner/dst-manage-web2`。本分支新增/重点维护：

- `internal/service/modhide/`：启动世界前自动隐藏模组（铁律实现）。
- `internal/service/luajit/`：32 位/64 位 LuaJIT 状态检测、安装/修复、自检。
- `internal/service/moddownload/`：`steamclient.so` 自动修复。
- `internal/service/update/`：SteamCMD 参数顺序（`+force_install_dir` 必须在 `+login` 前）及更新后恢复 LuaJIT 启动器。
- `internal/service/dstConfig/bin.go`：`bin` 模式识别（`32/64/86/100/132/164/200/2664`），`bin=132` 为 32 位 LuaJIT x86。
- `scripts/install-luajit.sh`：离线优先（`/app/packages/linux_x86_Mod.zip`）、glibc 预检、32 位包校验、`--repair`、`--hide`、`--selftest`、`--no-set-bin`。
- `scripts/docker/`：Debian 12 镜像、入口脚本（种子配置、LuaJIT 自动安装）。
- 前端“全部世界（同步修改）”：模组页可选择同步保存/开关/删除到所有世界。

## 目录结构（重点）

```text
cmd/server/                 # 入口
internal/api/               # handler + router（DI 在 router.go）
internal/service/
├── dstConfig/              # dst_config 解析/保存，bin 模式
├── game/                   # LinuxProcess/WindowProcess；Start/StartAll 调用顺序
├── luajit/                 # LuaJIT 管理
├── modhide/                # 自动隐藏模组铁律
├── moddownload/            # 模组下载/steamclient 修复
├── level/ levelConfig/     # 世界/配置
├── mod/                    # 模组下载、解析
├── player/ backup/ update/ flpatch/
scripts/
├── install-luajit.sh
└── docker/{Dockerfile,docker-entrypoint.sh,docker_dst_config,...}
docs/{mod-hiding.md,32bit-luajit.md}
```

## 开发命令

```bash
# 后端
go test ./...
go build -o dst-admin-go cmd/server/main.go

# 前端（配套仓库 dst-admin-go-web）
npm ci
npm run build

# 容器（构建上下文需包含 dist/static/config.yml/install-luajit.sh/packages）
cd scripts/docker
docker build --network host -t dst-admin-go:local-1.6.4-debian .
```

在无本地 Go 的机器上，可通过远程/构建机上的 Go 1.24 工具链执行 `go test ./...` 与 `go build`；测试须覆盖所有包。前端构建后检查 `dist/assets/index-*.js` 是否包含新文案。

## 关键调用顺序

`LinuxProcess.Start(cluster, level)` 与 `StartAll` 顺序：

1. `repair.Ensure(cluster)`（修复 `steamclient.so`）
2. `patch.LaunchSettings`（性能补丁环境变量）
3. `stop` / `stopAll`（停止旧进程）
4. `ensureLuaJIT`（`luajit.Service.Ensure`，缺失时调用 `install-luajit.sh`）
5. `applyModHide`（`modhide.Service.Hide`，按 `hide_mods` 模式处理全部副本：`auto` 跳过客户端必需模组，`hide` 强制隐藏，`off` 恢复可见）
6. 启动 `screen` 世界

保存模组配置（`LevelService.UpdateLevels`/`UpdateLevel`）和下载/更新模组（`ModHandler`）之后也会立即调用 `modhide.Service.Hide`。

修改启动流程时不要把 `applyModHide` 移到启动之后，也不要删掉 `StartAll` 中的调用。

## 配置与数据

镜像默认配置 `scripts/docker/docker_dst_config`：

```ini
steamcmd=/app/steamcmd
force_install_dir=/app/dst-dedicated-server
cluster=Cluster_1
backup=/app/data/backup
mod_download_path=/app/data/mod
bin=132
beta=0
persistent_storage_root=/app/data
```

- 容器 `DST_ADMIN_CONTAINER_MODE=true`（前端锁定固定路径字段）。
- 数据目录：`/app/data/{dst_config,dst-db,password.txt,backup,mod,DoNotStarveTogether}`。
- 实际 OpenWrt 部署集群名 `MyDediServer`，宿主 `/data/dst/data` 挂载到 `/app/data`，`/data/dst/mod` 挂载到 `/app/mod`。

## 测试要点

- `internal/service/modhide/service_test.go`：字段替换/缺失插入、注释和 CRLF 保留、跳过 `all_clients_require_mod=true`、本地+UGC+缓存覆盖、幂等。
- `internal/service/luajit/service_test.go`：健康安装检测、路径/脚本查找、错误提示。
- `internal/service/game/linux_process_test.go`：`bin` 到启动目标的映射。
- `internal/service/update/linux_update_test.go`、`update_test.go`：SteamCMD 参数顺序、更新后修复逻辑。
- 启动世界后必须验证控制台模组列表和 `[luajit] current vm type: jit`，只跑 Go 单测不能替代真实启动验证。

## 提交与推送

- 远端：`target` → `https://github.com/bailangvvkruner/dst-admin-go.git`，分支 `main`。
- 前端远端：`https://github.com/bailangvvkruner/dst-manage-web2.git`。
- LuaJIT 远端：`https://github.com/bailangvvkruner/DontStarveLuaJIT2.git`。
- 推送前确保 `gofmt`、`go test ./...`、`git diff --check` 通过，并确认没有引入真实凭据/大文件/构建产物。
