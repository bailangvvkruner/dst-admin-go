# dst-admin-go (rama Linux de 32 bits con LuaJIT)

[English](README-EN.md) / [中文](README.md) / [Español](README-ES.md)

> Rama de `dst-admin-go` para servidores dedicados de DST **Linux de 32 bits**: gestión de LuaJIT x86 (`bin=132`), imagen Docker Debian 12 y lista de mods “limpia / sin mods”.
>
> Proyecto original: [carrot-hu23/dst-admin-go](https://github.com/carrot-hu23/dst-admin-go)
> Inyector LuaJIT de 32 bits: [bailangvvkruner/DontStarveLuaJIT2](https://github.com/bailangvvkruner/DontStarveLuaJIT2)
> Interfaz web: [bailangvvkruner/dst-manage-web2](https://github.com/bailangvvkruner/dst-manage-web2)

## Regla de hierro: ocultar mods (servidor “sin mods”)

Documentación completa: [docs/mod-hiding.md](docs/mod-hiding.md) (en chino).

1. **Ocultar no es desinstalar**: no borres el mod de `modoverrides.lua`; el servidor dejaría de cargarlo.
2. **Edita solo `modinfo.lua`:**
   ```lua
   client_only_mod    = true
   server_only_mod    = false
   server_filter_tags = {}
   ```
3. **Solo oculta mods que el cliente no necesita**: si `all_clients_require_mod = true`, sáltalo o romperás la sincronización con los clientes.
4. **Aplica a todas las copias**: `mods/*/modinfo.lua`, `ugc_mods/<cluster>/<shard>/content/322330/*/modinfo.lua` y la caché de Workshop en `mod_download_path`.
5. **Reaplica antes de cada inicio del mundo**: Steam/el panel sobrescriben `modinfo.lua`. Este panel ya lo hace automáticamente e idempotentemente con `internal/service/modhide` en `Start` / `StartAll`.
6. **Verifica tras arrancar**:
   - `KnownModIndex:GetServerModNames()` devuelve 0 mods;
   - el log sigue mostrando `Loading mod: ...` y las funciones del mod existen (p. ej. `type(gc_clean) == "function"`).
7. **LuaJIT es especial**: tras actualizar DST, vuelve a ejecutar `install-luajit.sh --repair --hide --selftest --no-set-bin` (o `Mod/install_linux.sh`).

## Características

- Gestión de LuaJIT de 32 bits (`bin=132`, `bin=32`), estado, instalación/reparación, autodiagnóstico y ocultación.
- Paquete de 32 bits incluido en la imagen: `/app/packages/linux_x86_Mod.zip`; `/app/install-luajit.sh` lo usa sin conexión y comprueba glibc.
- Reparación automática del lanzador en el entrypoint y antes de iniciar mundos.
- Ocultación de mods con tres modos (esquina superior derecha de la página de Mods): `internal/service/modhide` ofrece el ajuste `hide_mods`: **Ocultar** (oculta todos los mods, incluidos `all_clients_require_mod=true`; usar con cuidado), **No ocultar** (restaura los campos visibles para que los mods aparezcan normalmente en la lista del servidor) y **Detección automática** (por defecto/recomendado, omite `all_clients_require_mod=true`). Conserva comentarios/CRLF y es idempotente; se aplica al cambiar de modo, guardar configuración DST/mods, descargar/actualizar mods y antes de iniciar el mundo, sin eliminar mods de `modoverrides.lua`.
- Selector de mundo con “Todos los mundos (sincronizar)” para guardar/activar/eliminar en todos los shards.
- Directorio único `/app/data` para configuración, partidas, copias, caché de mods, base SQLite y logs.

## Despliegue rápido (Docker)

Imagen basada en **Debian 12 (bookworm-slim)**, `bin=132` por defecto y paquete LuaJIT de 32 bits integrado.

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
# Abre http://<host>:8082 ; usuario inicial admin / 123456
# Cambia la contraseña y verifica bin=132 en /app/data/dst_config
```

Más detalles en [scripts/docker/README.md](scripts/docker/README.md) y [docs/32bit-luajit.md](docs/32bit-luajit.md).

## Modos de inicio (`bin`)

| `bin` | Modo |
|---|---|
| `32` | Servidor oficial de 32 bits (sin LuaJIT) |
| `132` | **LuaJIT x86 de 32 bits (recomendado/por defecto)** |
| `64` | Servidor oficial de 64 bits |
| `100` | LuaJIT x64 |
| `164` | 64 bits + parche de rendimiento |
| `200` | LuaJIT x64 + parche de rendimiento |
| `86` | box86 |
| `2664` | box64 / arm64 |

## Compilación y publicación

- `.github/workflows/release.yml` (tag o `workflow_dispatch`) compila el frontend `dst-manage-web2`, empaqueta binarios, descarga `LUAJIT_X86_PACKAGE_URL` y publica `ghcr.io/<owner>/dst-admin-go`.
- Construcción local:

```bash
bash scripts/build_linux.sh
cd scripts/docker
docker build --network host -t dst-admin-go:local-1.6.4-debian .
```

## Desarrollo y pruebas

```bash
go test ./...
go build -o dst-admin-go cmd/server/main.go

cd ../dst-admin-go-web && npm ci && npm run build
```

Consulta [CLAUDE.md](CLAUDE.md) para la arquitectura y reglas de desarrollo.

## Licencia

Ver [LICENSE](LICENSE).
