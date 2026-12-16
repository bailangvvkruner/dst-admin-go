# Docker 部署脚本（Mac ARM64 / Box64，上游兼容）

本目录保留上游的 Mac ARM64（Apple Silicon）通过 Box64 运行 x86_64 DST 专用服务器的方案；**它不属于 32 位 Linux LuaJIT 主分支的默认部署方式**。32 位 Linux + LuaJIT 请使用仓库根目录 [scripts/docker/README.md](../docker/README.md) 的 Debian 12 镜像（`bin=132`）；Mac ARM64 面板模式对应 `bin=2664`（box64/arm64），不注入 32 位 LuaJIT。

> **模组隐藏铁律**：无论使用哪种启动模式（包括 `bin=2664`），服务器模组列表要保持“纯净无 mod”都必须遵守 [docs/mod-hiding.md](../../docs/mod-hiding.md)：只改 `modinfo.lua` 的 `client_only_mod = true`、`server_only_mod = false`、`server_filter_tags = {}`，**不要**从 `modoverrides.lua` 删除模组；覆盖本地 `mods/`、`ugc_mods/` 与工坊缓存；每次启动前重新应用（面板 `internal/service/modhide` 已自动化）；`all_clients_require_mod = true` 的模组不隐藏。启动后确认 `KnownModIndex:GetServerModNames()` 为空且日志仍有 `Loading mod:`。

## 架构

```text
ARM64 主机（Apple Silicon Mac）
  └─> Docker 容器（linux/arm64）
       ├─> dst-admin-go（原生 ARM64 Go 程序）
       ├─> Box64（x86_64 → ARM64 动态翻译）
       │    └─> DST Server（x86_64 游戏服务器）
       └─> DepotDownloader（ARM64，用于下载游戏文件）
```

## 目录内容

- `Dockerfile`：Ubuntu 22.04 ARM64 基础（Box64 + .NET 8 + DepotDownloader）。
- `docker-entrypoint.sh`：容器入口。
- `docker_dst_config`：ARM64/box64 默认配置。
- `dst-mac-arm64-env-install.md`：非 Docker 的手动安装步骤。

## 快速开始

```bash
cd scripts/docker-build-mac
docker build --platform linux/arm64 -t dst-admin-go-arm64:latest .

mkdir -p ~/dstsave/{back,dst-dedicated-server}
docker run -d \
  --name dst-admin-arm64 \
  --platform linux/arm64 \
  -p 8082:8082 \
  -p 10888:10888/udp -p 10998:10998/udp -p 10999:10999/udp \
  -v ~/dstsave:/root/.klei/DoNotStarveTogether \
  -v ~/dstsave/back:/app/backup \
  -v ~/dstsave/dst-dedicated-server:/app/dst-dedicated-server \
  dst-admin-go-arm64:latest
# 访问 http://localhost:8082（默认 admin / 123456，请立即修改）
```

性能参考（上游数据）：ARM64 + Box64 约为原生 x86_64 的 60–80%，内存 +30–40%，稳定性良好但偶有崩溃；生产 32 位 Linux 环境优先使用 Debian 12 镜像。
