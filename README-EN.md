# dst-admin-go (32-bit Linux LuaJIT Fork)

[English](README-EN.md) / [中文](README.md) / [Español](README-ES.md)

> A fork of `dst-admin-go` for **32-bit Linux DST dedicated servers**: manage 32-bit LuaJIT x86 (`bin=132`), a Debian 12 container image, and the "clean/no-mods" server mod list.
>
> Upstream: [carrot-hu23/dst-admin-go](https://github.com/carrot-hu23/dst-admin-go) (originally [hujinbo23/dst-admin-go](https://github.com/hujinbo23/dst-admin-go))
> 32-bit LuaJIT injector: [bailangvvkruner/DontStarveLuaJIT2](https://github.com/bailangvvkruner/DontStarveLuaJIT2)
> Web UI: [bailangvvkruner/dst-manage-web2](https://github.com/bailangvvkruner/dst-manage-web2)

## Iron Rule: Hiding Mods (Clean "No Mods" Server)

The most important rule of this fork. Full details: [docs/mod-hiding.md](docs/mod-hiding.md).

1. **Hiding != uninstalling.** Never remove the mod from `modoverrides.lua`, or its server logic stops loading.
2. **Hide by editing `modinfo.lua` only:**
   ```lua
   client_only_mod    = true
   server_only_mod    = false
   server_filter_tags = {}
   ```
3. **Only hide mods that clients do not require.** Skip any mod with `all_clients_require_mod = true`; hiding it would break client sync.
4. **Patch every copy:** local `mods/*/modinfo.lua`, every `ugc_mods/<cluster>/<shard>/content/322330/*/modinfo.lua`, and the workshop cache under `mod_download_path`.
5. **Re-apply before every world start.** Steam/panel updates overwrite `modinfo.lua`; a one-time manual edit is not a fix. This panel now does it automatically and idempotently in `internal/service/modhide` during `Start` / `StartAll`.
6. **Verify two things after boot:**
   - `KnownModIndex:GetServerModNames()` returns zero mods;
   - server logs still contain `Loading mod: ...` and the mod's functions/commands still exist (e.g. `type(gc_clean) == "function"`).
7. **LuaJIT is special:** `DontStarveLuaJit2` uses `force_enable_mod.lua` to force-load a conversion mod. After a DST update, rerun `install-luajit.sh --repair --hide --selftest --no-set-bin` (or `Mod/install_linux.sh`).

## Features

- **32-bit LuaJIT management**: `bin=132` (x86 LuaJIT), `bin=32` (stock 32-bit), status detection, one-click install/repair, self-test, hide.
- **Bundled 32-bit package**: `/app/packages/linux_x86_Mod.zip`; `/app/install-luajit.sh` prefers it offline, checks glibc, and ships a 32-bit `libstdc++`.
- **Automatic launcher recovery**: entrypoint and panel both check the LuaJIT launcher before starting worlds; `moddownload` repairs `steamclient.so`.
- **Three-mode mod hiding (top-right of the Mod page)**: `internal/service/modhide` provides the `hide_mods` setting: **Hide** (force-hide every mod, including `all_clients_require_mod=true`; use with care), **Don't hide** (restore visible flags so mods appear normally in the server list), and **Auto-detect** (default/recommended, skips `all_clients_require_mod=true`). Comments/CRLF are preserved and writes are idempotent. The current mode is applied immediately after mode change, DST/mod settings save, mod download/update, and before world start; mods are never removed from `modoverrides.lua`.
- **Sync mod config to all worlds**: the mod page's world selector includes "All worlds (sync changes)"; save, toggle and delete apply to all shards.
- **Single `/app/data` volume**: `dst_config`, saves, backups, mod cache, credentials, SQLite DB and logs.
- **Panel features**: world config, mod manager, player lists, backup/restore, logs/console, game update, performance patch (64-bit/amd64).

## Quick Deploy (Docker)

The image is based on **Debian 12 (bookworm-slim)**, defaults to `bin=132`, and bundles the 32-bit LuaJIT package.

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
# Open http://<host>:8082 , default login admin / 123456
# Change password after login; make sure bin=132 in /app/data/dst_config
```

See [scripts/docker/README.md](scripts/docker/README.md) for volumes, GHCR publishing and migration, and [docs/32bit-luajit.md](docs/32bit-luajit.md) for 32-bit LuaJIT maintenance.

## Launch Modes (`bin`)

| `bin` | Mode |
|---|---|
| `32` | Stock 32-bit server (no LuaJIT) |
| `132` | **32-bit LuaJIT x86 (recommended/default)** |
| `64` | Stock 64-bit server |
| `100` | 64-bit LuaJIT x64 |
| `164` | 64-bit + performance patch |
| `200` | 64-bit LuaJIT x64 + performance patch |
| `86` | box86 |
| `2664` | box64 / arm64 |

## Build & Publish

- GitHub Actions `.github/workflows/release.yml` runs on tag push or `workflow_dispatch`: builds the companion frontend `FRONTEND_REPO` (default same-owner `dst-manage-web2`), packages Linux/Windows binaries, downloads `LUAJIT_X86_PACKAGE_URL` into `scripts/docker/packages/linux_x86_Mod.zip`, builds the image and pushes `ghcr.io/<owner>/dst-admin-go:<tag>` and `:latest`.
- Local build:

```bash
bash scripts/build_linux.sh
cd scripts/docker
# stage dist/, static/, config.yml, install-luajit.sh, packages/linux_x86_Mod.zip
docker build --network host -t dst-admin-go:local-1.6.4-debian .
```

## Development & Tests

```bash
# Backend (Go 1.24+, CGO_ENABLED=0 recommended)
go test ./...
go build -o dst-admin-go cmd/server/main.go

# Frontend (separate repo)
cd ../dst-admin-go-web && npm ci && npm run build
```

Key packages: `internal/service/modhide` (automatic hiding), `internal/service/luajit` (32-bit LuaJIT), `internal/service/game` (start order), `internal/service/update` (SteamCMD order + post-update repair).

See [CLAUDE.md](CLAUDE.md) for architecture and development rules.

## License

See [LICENSE](LICENSE). Upstream copyrights remain with their authors.
