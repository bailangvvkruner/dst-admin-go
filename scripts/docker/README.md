# Docker 部署（32 位 Linux LuaJIT 分支）

本目录是 `dst-admin-go` 的 Debian 12（bookworm-slim）镜像构建与运行文档。镜像内置 32 位 LuaJIT x86 安装包，默认 `bin=132`，启动世界前自动隐藏模组。

## 铁律（先看）

1. **隐藏模组只改 `modinfo.lua` 三个字段**：`client_only_mod = true`、`server_only_mod = false`、`server_filter_tags = {}`；**不要**从 `modoverrides.lua` 删除模组。
2. **只隐藏 `all_clients_require_mod` 不为 true 的模组**；需要客户端同步的模组必须保持可见。
3. **模组隐藏三选一（模组页右上角）**：`hide_mods` 支持 `hide`（隐藏：强制隐藏全部模组，含 `all_clients_require_mod=true`，慎用）、`off`（不隐藏：恢复模组可见字段）、`auto`（自动检测，默认/推荐：跳过 `all_clients_require_mod=true`）。面板在切换模式、保存模组配置/饥荒配置、启动世界前、下载/更新模组后立即按当前模式执行（`internal/service/modhide`，覆盖本地 `mods/`、`ugc_mods/<cluster>/<shard>/content/322330/*` 与工坊缓存），无需手动 sed；不会从 `modoverrides.lua` 删除模组。
4. **LuaJIT 更新/修复**：DST 更新会恢复官方 ELF，之后执行：

   ```bash
   docker exec dst-admin-go bash /app/install-luajit.sh --repair --hide --selftest --no-set-bin
   ```

   若启动器完全丢失，可去掉 `--repair` 用镜像内置 `/app/packages/linux_x86_Mod.zip` 自动重装。
5. **验证铁律**：两个分片控制台 `KnownModIndex:GetServerModNames()` 返回空；日志仍有 `Loading mod:` 和 `[luajit] current vm type: jit`；功能模组函数仍存在。

完整说明见 [docs/mod-hiding.md](../../docs/mod-hiding.md) 与 [docs/32bit-luajit.md](../../docs/32bit-luajit.md)。

## 镜像特性

- 基础镜像：`debian:bookworm-slim`（glibc 2.36；32 位 `libInjector.so` 最高需 `GLIBC_2.29`，满足）。
- 默认配置：`bin=132`（32 位 LuaJIT x86）、`persistent_storage_root=/app/data`、`force_install_dir=/app/dst-dedicated-server`、`mod_download_path=/app/mod`。
- 已内置：SteamCMD 运行时依赖（`libcurl4-gnutls-dev:i386`、`lib32gcc-s1`、`lib32stdc++6`）、`screen`、`unzip`、`curl`、`procps`、`/app/install-luajit.sh`、`/app/packages/linux_x86_Mod.zip`。
- 入口脚本 `docker-entrypoint.sh`：首次启动播种 `/app/data/dst_config` 与默认账号；当 `bin=132` 且 LuaJIT 启动器缺失时自动执行 `install-luajit.sh --arch 32 --hide --selftest --no-set-bin`。
- 不默认内置 DST 游戏本体（约 4.5GB）；可挂载卷复用，或用 `--build-arg BAKE_GAME_SERVER=true` 离线内置。
- 入口自动安装 + 面板 `luajit.Service.Ensure()` 双重保障；游戏更新后仍建议手动执行上面的 `--repair` 命令并检查日志。

## 快速运行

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
# Web: http://<host>:8082
# 首次默认账号：admin / 123456（请立刻修改）
```

如果是单容器 `docker run`，保留 `-p 8082:8082` 与以下 UDP 端口；实际 OpenWrt 部署使用 `network_mode: host`，无需显式端口映射。

| 端口 | 协议 | 用途 |
|---|---|---|
| 8082 | TCP | 面板 Web |
| 10888 | UDP | Master 通信 |
| 10998 | UDP | Caves |
| 10999 | UDP | Master |

## 数据卷

| 容器路径 | 用途 | 建议 |
|---|---|---|
| `/app/data` | `dst_config`、存档 `DoNotStarveTogether/`、`backup/`、`mod/`、`password.txt`、`dst-db`、`first` | **必须挂载** |
| `/app/steamcmd` | SteamCMD 安装目录 | 建议挂载，避免重建后重下 |
| `/app/dst-dedicated-server` | DST 游戏本体与 LuaJIT Mod | 建议挂载 |
| `/app/mod` | 工坊模组下载缓存（`mod_download_path`） | OpenWrt 部署挂载 `/data/dst/mod` |
| `/app/config.yml` | 面板配置 | 可选 |

**迁移提示**：旧部署的 `/data/dst/dstsave`、`/data/dst/dst_config` 不会自动迁移。迁移前备份；新布局把旧 `MyDediServer`、`backup`、`mod`、`dst-db`、`password.txt` 等复制到宿主 `/data/dst/data`，并确认 `dst_config` 中 `persistent_storage_root=/app/data`、`force_install_dir=/app/dst-dedicated-server`、`mod_download_path=/app/mod`、`bin=132`。

## 构建镜像

### 本地手工构建

镜像构建上下文必须是 `scripts/docker/`，并包含：

```text
scripts/docker/
├── Dockerfile
├── docker-entrypoint.sh
├── docker_dst_config
├── config.yml
├── dst-admin-go              # linux/amd64 二进制
├── dist/                     # 前端构建产物
├── static/                   # 后端静态模板
├── install-luajit.sh
└── packages/linux_x86_Mod.zip
```

```bash
# 1. 后端
go test ./...
go build -o dst-admin-go cmd/server/main.go

# 2. 前端（配套仓库）
cd ../dst-admin-go-web && npm ci && npm run build

# 3. 准备构建上下文后构建
cd scripts/docker
docker build --network host -t dst-admin-go:local-1.6.4-debian .
```

### GitHub Actions 发布（GHCR）

`.github/workflows/release.yml` 在推送 tag（如 `v1.6.4-luajit.1`）或手动 `workflow_dispatch` 时执行：

1. 构建 `FRONTEND_REPO`（默认同账号 `dst-manage-web2`）前端；
2. 打包 Linux/Windows 二进制并上传 artifact；
3. 下载 `LUAJIT_X86_PACKAGE_URL`（32 位 `linux_x86_Mod.zip`）到 `scripts/docker/packages/`；
4. 构建并推送 `ghcr.io/<owner>/dst-admin-go:<tag>` 与 `:latest`。

镜像内默认路径固定，面板通过 `DST_ADMIN_CONTAINER_MODE=true` 锁定相关设置字段；如要改变路径，请修改 `docker_dst_config` / compose 挂载并重新构建，而不是只改面板。

## 更新游戏后的标准流程

```bash
# 1. 停止所有世界
# 2. 在面板触发游戏更新，或直接执行 steamcmd app_update 343050
# 3. 恢复 LuaJIT 启动器并自检
docker exec dst-admin-go bash /app/install-luajit.sh --repair --hide --selftest --no-set-bin
# 4. 启动所有世界（自动隐藏模组会在启动前执行）
# 5. 查看日志确认：Mode: 32-bit、x32、current vm type: jit
#    控制台确认 KnownModIndex:GetServerModNames() 为 0
```

如果 DST 更新后需要重新生成 32 位特征码，请到 [DontStarveLuaJIT2](https://github.com/bailangvvkruner/DontStarveLuaJIT2) 仓库按 `docs/linux-signatures-x86-765779.md` / README 操作。

## 常见问题

| 现象 | 处理 |
|---|---|
| 面板显示旧前端 | 重建镜像并重新创建容器；仅 `docker cp dist` 不会在下次 `compose up` 保留 |
| `GLIBCXX_3.4.31 not found` | 启动了泄露测试路径的旧启动器；执行 `docker exec dst-admin-go bash /app/install-luajit.sh --repair --hide --selftest --no-set-bin` |
| 启动器又变成官方 ELF | SteamCMD 更新覆盖；重新执行 `--repair` |
| 地面清理Pro/LuaJIT 出现在服务器列表 | 确认模组页“模组隐藏”为“自动检测”或“隐藏”，查看日志 `已自动隐藏模组: ...`；仍出现时重启世界触发 |
| 容器重建后配置丢失 | 确认 `/data/dst/data:/app/data` 已挂载；不要只写容器内 `/app/dst_config` |

## 相关链接

- [dst-admin-go 仓库](https://github.com/bailangvvkruner/dst-admin-go)
- [dst-manage-web2 前端](https://github.com/bailangvvkruner/dst-manage-web2)
- [DontStarveLuaJIT2 32 位分支](https://github.com/bailangvvkruner/DontStarveLuaJIT2)
- [上游 dst-admin-go](https://github.com/carrot-hu23/dst-admin-go)
