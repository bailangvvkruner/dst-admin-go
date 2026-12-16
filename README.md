# dst-admin-go（32 位 Linux LuaJIT 分支）

[English](README-EN.md) / [中文](README.md) / [Español](README-ES.md)

> 面向 *Don't Starve Together*（DST）**32 位 Linux 专用服务器**的 `dst-admin-go` 分支：在面板中一键管理 32 位 LuaJIT x86（`bin=132`）、Debian 12 容器镜像、模组隐藏与“纯净无 mod”服务器列表。
>
> 上游项目：[carrot-hu23/dst-admin-go](https://github.com/carrot-hu23/dst-admin-go)（原 [hujinbo23/dst-admin-go](https://github.com/hujinbo23/dst-admin-go)）
> 32 位 LuaJIT 注入： [bailangvvkruner/DontStarveLuaJIT2](https://github.com/bailangvvkruner/DontStarveLuaJIT2)
> 前端： [bailangvvkruner/dst-manage-web2](https://github.com/bailangvvkruner/dst-manage-web2)

## 铁律：模组隐藏（纯净无 mod）

本分支最重要的规则，完整说明见 [docs/mod-hiding.md](docs/mod-hiding.md)：

1. **隐藏 ≠ 卸载**：不要从 `modoverrides.lua` 删除模组，否则服务器功能也会失效。
2. **隐藏写法**：只把 `modinfo.lua` 改为：
   ```lua
   client_only_mod    = true
   server_only_mod    = false
   server_filter_tags = {}
   ```
3. **只隐藏客户端不需要下载的模组**：`all_clients_require_mod = true` 的模组必须跳过，否则联机会缺模组。
4. **必须覆盖所有副本**：本地 `mods/`、`ugc_mods/<cluster>/<shard>/content/322330/*`、`mod_download_path` 工坊缓存都要改。
5. **每次启动世界前必须重新应用**：Steam/面板更新会覆盖 `modinfo.lua`，手动改一次不算修好；本面板已由 `internal/service/modhide` 在 `Start` / `StartAll` 启动前自动完成并幂等执行。
6. **启动后双重验证**：
   - 控制台 `KnownModIndex:GetServerModNames()` 必须为空（0 个服务器可见模组）；
   - 服务器日志仍有 `Loading mod: ...`，且功能模组函数/命令仍存在（如 `type(gc_clean) == "function"`）。
7. **LuaJIT 特殊处理**：`DontStarveLuaJit2` 靠 `force_enable_mod.lua` 转换模组强启；游戏更新后必须重新运行 `install-luajit.sh --repair --hide --selftest --no-set-bin`（或 `Mod/install_linux.sh`）。

## 功能特性

- **32 位 LuaJIT 管理**：支持 `bin=132`（32 位 LuaJIT x86）、`bin=32`（32 位原版）等启动模式；检测安装状态、一键安装/修复、自检、自动隐藏。
- **镜像内置 32 位包**：`/app/packages/linux_x86_Mod.zip`，安装脚本 `/app/install-luajit.sh` 优先离线使用，自动检查 glibc，自带 32 位 `libstdc++`。
- **自动修复启动器**：容器入口脚本和面板启动世界前都会检查 LuaJIT 启动器，缺失时自动安装；游戏更新后由 `moddownload` 修复 `steamclient.so`。
- **模组隐藏三模式（模组页右上角）**：`internal/service/modhide` 提供“模组隐藏”设置（`hide_mods`）：**隐藏**（强制隐藏全部模组，包括 `all_clients_require_mod=true`，慎用）、**不隐藏**（恢复模组可见字段，正常显示在服务器列表）、**自动检测**（默认/推荐，跳过 `all_clients_require_mod=true`）。保留日志、注释、换行与幂等性；启动世界前、保存模组配置/饥荒配置、切换模式、下载/更新模组后都会立即按当前模式执行，且不会从 `modoverrides.lua` 删除模组。
- **全选同步模组配置**：模组页右上角可选“全部世界（同步修改）”，保存、开关和删除同步到 Master/Caves 等所有世界。
- **统一 `/app/data` 数据目录**：`dst_config`、存档、备份、MOD 缓存、账号、SQLite 数据库、日志集中在一个挂载点。
- **常用管理能力**：世界配置、模组管理、玩家名单、备份恢复、日志/控制台、游戏更新、性能补丁（64 位/amd64）。

## 快速部署（Docker）

镜像基于 **Debian 12 (bookworm-slim)**，默认 `bin=132`，内置 32 位 LuaJIT 安装包。

```yaml
services:
  dst-admin-go:
    image: dst-admin-go:local-1.6.4-debian
    container_name: dst-admin-go
    init: true
    network_mode: host
    ulimits:
      stack: 67108864
      core: 0
    tmpfs:
      - /tmp:exec,mode:1777
    volumes:
      - /etc/localtime:/etc/localtime:ro
      - /data/dst/data:/app/data
      - /data/dst/steamcmd:/app/steamcmd
      - /data/dst/dst-dedicated-server:/app/dst-dedicated-server
      - /data/dst/mod:/app/mod
    restart: unless-stopped
```

```bash
docker compose up -d
# 首次访问 http://<host>:8082 ，初始账号 admin / 123456
# 登录后立即修改密码，并确认 /app/data/dst_config 中 bin=132
```

数据卷说明、GHCR 自动发布、离线包、迁移与排错见 [scripts/docker/README.md](scripts/docker/README.md)，32 位 LuaJIT 维护细节见 [docs/32bit-luajit.md](docs/32bit-luajit.md)。

## 运行模式（`bin`）

| `bin` | 含义 |
|---|---|
| `32` | 32 位官方服务器（未注入 LuaJIT） |
| `132` | **32 位 LuaJIT x86（推荐/镜像默认）** |
| `64` | 64 位官方服务器 |
| `100` | 64 位 LuaJIT x64 |
| `164` | 64 位 + 性能补丁 |
| `200` | 64 位 LuaJIT x64 + 性能补丁 |
| `86` | box86 |
| `2664` | box64 / arm64 |

模组页选择“全部世界（同步修改）”后，绿色保存按钮会同步写入所有世界；只选择单个世界时仅修改该世界。

## Docker 镜像构建与发布

- 自动工作流：`.github/workflows/release.yml`，推送 tag 或手动 `workflow_dispatch` 触发：
  1. 拉取并构建前端 `FRONTEND_REPO`（默认同账号下 `dst-manage-web2`）；
  2. 构建 Linux/Windows 二进制归档；
  3. 下载 `LUAJIT_X86_PACKAGE_URL` 作为 `scripts/docker/packages/linux_x86_Mod.zip`；
  4. 构建并推送镜像到 `ghcr.io/<owner>/dst-admin-go:<tag>` 与 `:latest`。
- 本地手工构建（需先准备前端 `dist/`、二进制和 `packages/linux_x86_Mod.zip`）：

```bash
bash scripts/build_linux.sh
cd scripts/docker
# 将前端 dist、static、config.yml、install-luajit.sh、packages/linux_x86_Mod.zip 放进当前目录
docker build --network host -t dst-admin-go:local-1.6.4-debian .
```

## 开发与测试

```bash
# 后端（Go 1.24+，建议 CGO_ENABLED=0）
go test ./...
go build -o dst-admin-go cmd/server/main.go

# 前端（另一仓库）
cd ../dst-admin-go-web && npm ci && npm run build
```

重点测试：

- `internal/service/modhide`：隐藏字段替换/缺失插入、CRLF/注释保留、跳过 `all_clients_require_mod=true`、覆盖本地 + UGC + 缓存、幂等。
- `internal/service/luajit`：32 位状态检测/安装/修复。
- `internal/service/game`：`Start`/`StartAll` 启动前自动隐藏、LuaJIT 准备。
- `internal/service/update`：SteamCMD 参数顺序与更新后修复。

开发规范与更多铁律见 [CLAUDE.md](CLAUDE.md)。

## 目录结构（新增/重点）

```text
docs/
├── mod-hiding.md          # 模组隐藏铁律
└── 32bit-luajit.md        # 32 位 LuaJIT 部署与维护
internal/service/
├── luajit/                # 32 位 LuaJIT 状态/安装/修复
├── modhide/               # 启动前自动隐藏模组（铁律实现）
└── moddownload/           # steamclient 修复
scripts/
├── install-luajit.sh      # 面板/容器使用的 LuaJIT 安装修复脚本
└── docker/                # Debian 镜像与入口脚本
```

## 许可

见 [LICENSE](LICENSE)。上游版权归原作者所有；本分支修改同样遵循原许可证。
