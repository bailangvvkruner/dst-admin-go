# Mac ARM64 手动环境安装（上游 Box64 方案）

> 本文件仅用于在 ARM64 Linux（如 Apple Silicon 上的 Linux 容器/虚拟机）手动搭建 **x86_64 DST** + Box64 环境；不是 32 位 Linux LuaJIT（`bin=132`）部署指南。32 位主分支请用 [docs/32bit-luajit.md](../../docs/32bit-luajit.md)。
>
> **模组隐藏铁律**：功能模组应通过 `modinfo.lua` 的 `client_only_mod = true`、`server_only_mod = false`、`server_filter_tags = {}` 隐藏，禁止从 `modoverrides.lua` 删除；必须覆盖本地 `mods/`、各分片 `ugc_mods/` 与工坊缓存，并在每次启动前重新应用（面板自动完成）；`all_clients_require_mod = true` 的模组不能隐藏。启动后用 `KnownModIndex:GetServerModNames()` 验证为空，同时日志仍有 `Loading mod:`。

## 安装基础依赖

```bash
apt update
apt install -y wget unzip tar ca-certificates git cmake build-essential
```

## 安装 DepotDownloader 与 .NET 8

```bash
cd /opt
wget https://github.com/SteamRE/DepotDownloader/releases/latest/download/DepotDownloader-linux-arm64.zip -O DepotDownloader.zip
unzip DepotDownloader.zip -d DepotDownloader

wget https://packages.microsoft.com/config/ubuntu/22.04/packages-microsoft-prod.deb -O packages-microsoft-prod.deb
dpkg -i packages-microsoft-prod.deb
apt update
apt install -y dotnet-runtime-8.0
```

## 下载 x86_64 DST 服务器

```bash
cd /opt/DepotDownloader
./DepotDownloader -app 343050 -os linux -osarch 64 -dir /app/dst-dedicated-server -validate
```

## 编译安装 Box64

```bash
git clone https://github.com/ptitSeb/box64.git /opt/box64
cd /opt/box64
mkdir build && cd build
cmake .. -DARM_DYNAREC=ON -DCMAKE_BUILD_TYPE=RelWithDebInfo
make -j"$(nproc)"
make install
```

## 启用 amd64 运行库

```bash
dpkg --add-architecture amd64
cat > /etc/apt/sources.list.d/amd64.list <<'LIST'
deb [arch=amd64] http://archive.ubuntu.com/ubuntu jammy main universe multiverse restricted
deb [arch=amd64] http://archive.ubuntu.com/ubuntu jammy-updates main universe multiverse restricted
deb [arch=amd64] http://archive.ubuntu.com/ubuntu jammy-security main universe multiverse restricted
LIST
apt update
apt install -y libc6:amd64 libstdc++6:amd64
```

完成后用 `box64 /app/dst-dedicated-server/bin/dontstarve_dedicated_server_nullrenderer` 验证，运行方式参考 `scripts/docker-build-mac/`；面板中 Mac ARM64 模式为 `bin=2664`（不加载 32 位 LuaJIT）。
