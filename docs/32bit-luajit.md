# 32 位 Linux LuaJIT 部署与维护

本分支面向 **32 位 Linux DST 专用服务器（`EM_386`/ELF32）** + `dst-admin-go` 面板，提供开箱即用的 Debian 12 镜像和 `bin=132` LuaJIT x86 启动模式。

## 关键事实

- 面板启动模式：
  - `bin=32`：32 位官方服务器（未注入 LuaJIT）
  - `bin=132`：32 位 LuaJIT x86（别名 `BinLuaJITX86`，**推荐/默认**）
  - `bin=64` / `100` / `200` / `164` / `86` / `2664`：其它 64 位/兼容模式
- 32 位 LuaJIT 包资产名为 `linux_x86_Mod.zip`，已内置在镜像 `/app/packages/linux_x86_Mod.zip`；安装脚本 `/app/install-luajit.sh` 优先使用内置包，离线可用。
- 32 位安装器自动检测 glibc（Debian 12 = glibc 2.36，满足 32 位 `libInjector.so` 最高 `GLIBC_2.29`），自带 32 位 `deps/libstdc++.so.6.0.35`。
- 32 位 DST 二进制默认位于 `<game>/bin/dontstarve_dedicated_server_nullrenderer`；LuaJIT 启动器为 `<game>/bin/dontstarve_dedicated_server_nullrenderer_luajit`，真实 ELF 被重命名为 `..._1`，marker 为 `<game>/data/unsafedata/ds_luajit_injector.path`。
- 镜像重建/游戏更新后，容器入口脚本会自动检查 `bin=132` 且启动器缺失时执行 `install-luajit.sh --arch 32 --hide --selftest --no-set-bin`；面板启动世界时 `luajit.Service.Ensure()` 也会再次检查/修复。

## Docker 快速启动

镜像内默认 `dst_config`（`scripts/docker/docker_dst_config`）：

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

数据全部放 `/app/data` 一个挂载点即可：`dst_config`、`DoNotStarveTogether/` 存档、`backup/`、`mod/`、`password.txt`、SQLite 数据库。建议额外挂载 `/app/steamcmd`、`/app/dst-dedicated-server`（以及需要时 `/app/mod`）避免重建容器重复下载。

### 现有 OpenWrt 风格 compose 示例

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

注意：容器内配置里的 `mod_download_path=/app/mod` 对应宿主机 `/data/dst/mod`；`persistent_storage_root=/app/data` 对应宿主机 `/data/dst/data`。从旧布局迁移时务必先备份，不要把旧 `/data/dst/dstsave` 与新 `/data/dst/data` 同时写。

## 构建与发布

- 前端：配套仓库 `bailangvvkruner/dst-manage-web2`，`npm ci && npm run build` 产物 `dist/`。
- 后端：`go test ./... && go build -o dst-admin-go cmd/server/main.go`。
- Docker 构建上下文需要：
  - `dst-admin-go`
  - `dist/`、`static/`
  - `config.yml`、`scripts/docker/docker-entrypoint.sh`、`scripts/docker/docker_dst_config`
  - `scripts/install-luajit.sh`
  - `packages/linux_x86_Mod.zip`
- GitHub Actions `.github/workflows/release.yml` 在推送 tag 或手动触发时会构建前端、打包二进制，并下载 `LUAJIT_X86_PACKAGE_URL`（32 位包）放入 `scripts/docker/packages/` 后构建镜像，发布到 `ghcr.io/<owner>/dst-admin-go`。
- 手工构建：

```bash
# 在仓库根目录准备脚本/包/前端 dist 后：
cd scripts/docker
docker build --network host -t dst-admin-go:local-1.6.4-debian .
```

## 更新游戏后恢复 LuaJIT 与隐藏

1. 停止所有世界。
2. 更新 DST（SteamCMD 会覆盖 `bin/dontstarve_dedicated_server_nullrenderer` 及 `bin/lib32` 部分文件）。
3. 修复 LuaJIT 安装：

   ```bash
   docker exec dst-admin-go bash /app/install-luajit.sh --repair --hide --selftest --no-set-bin
   ```

   如果启动器完全丢失，可去掉 `--repair` 让入口脚本/面板使用内置 `linux_x86_Mod.zip` 重新安装：

   ```bash
   docker exec dst-admin-go bash /app/install-luajit.sh --arch 32 --hide --selftest --no-set-bin
   ```

4. 启动世界。面板会在 `Start`/`StartAll` 前按“模组页 → 模组隐藏”三选一模式自动执行（见 [mod-hiding.md](mod-hiding.md)），无需手动改 `modinfo.lua`。该模式对应 `dst_config` 的 `hide_mods`：`auto`=自动检测（默认，跳过客户端必需模组）、`hide`=强制隐藏全部、`off`=不隐藏并恢复可见；保存模组设置/切换模式/更新模组后也会立即执行。
5. 验证两个分片：

   ```text
   Mode: 32-bit
   AppVersion::GetArchitecture() x32
   [luajit] current vm type:  jit  target vm type:  jit
   Online Server Started on port: 10999 / 10998
   MODTEST mods=0 list=
   ```

## 已知坑 / 铁律

- **不要用 `cp -al` 硬链接复制游戏目录做安装器测试**：`install_linux.sh` 会原地改写启动器并嵌入 `mod_root=<game>/mods/...`，硬链接会把测试路径泄漏到真实游戏目录，导致真实服务器启动时找不到 `mods/DontStarveLuaJIT2` 或 32 位库。测试必须复制独立目录。
- **不要只依赖 `docker cp` 更新前端而不重建镜像**：运行中的容器可临时 `docker cp`，但下次 `docker compose up` 会回到镜像里的旧版本。改完代码要重建镜像并重新创建容器。
- **游戏更新会恢复官方 ELF**：SteamCMD 校验 `app_update 343050` 会覆盖启动器/库，更新后必须重新执行 LuaJIT 修复。
- **不要删除 `modoverrides.lua` 里的模组条目来实现“隐藏”**：隐藏按 [mod-hiding.md](mod-hiding.md) 的铁律只改 `modinfo.lua`。
- **服务端模组列表必须验证为空**，同时确认日志里模组仍在 `Loading mod:` 且 LuaJIT 为 `current vm type: jit`。
