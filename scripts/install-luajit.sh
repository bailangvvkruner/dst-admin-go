#!/usr/bin/env bash
# Fresh-install / repair DontStarveLuaJIT2 for the DST dedicated server on Linux.
#
# Supported layouts:
#   - 32-bit LuaJIT (panel bin=132): game/bin + game/bin/linux/lib32
#   - 64-bit LuaJIT (panel bin=100/200): game/bin64 + game/bin64/linux/lib64
#
# The package is downloaded from GitHub Releases through optional mirror
# prefixes (gh-proxy.com etc.) because direct github.com is often unreachable
# from game hosts. A local zip/tar.gz or a custom asset URL can be supplied
# with --asset-url.
#
# When the 64-bit payload needs a newer glibc than the host provides, this
# script automatically downloads the official Ubuntu 24.04 base tarball and
# extracts a private glibc 2.39 runtime into the mod directory. The dedicated
# x64 LuaJIT launcher then patches the game copy to use that private loader.
# This is the same layout used by the OpenWrt private runtime.
#
# Usage:
#   sudo bash scripts/install-luajit.sh [options]
#
# Options:
#   --game-dir PATH       DST dedicated server directory (default: config / /app/dst-dedicated-server)
#   --config PATH         panel dst_config (default: /app/data/dst_config, then /app/dst_config)
#   --arch auto|32|x86|64|x64
#                         payload architecture (default: auto from dst_config bin / binaries)
#   --repo OWNER/NAME     GitHub repo (default: bailangvvkruner/DontStarveLuaJIT2 for x86,
#                         fesily/DontStarveLuaJIT2 for x64)
#   --tag TAG             release tag (default: latest for x86, newest release feed for x64)
#   --asset-name NAME     release asset name (default: linux_x86_Mod.zip or linux_Mod.zip)
#   --asset-url URL|PATH  package URL or local file; skips release lookup/download
#   --mirrors "LIST"      space-separated mirror prefixes (default: GH_MIRRORS or built-in list)
#   --hide                hide the mod from the server mod list (modinfo/force_enable_mod + ugc copies)
#   --selftest            run live selftest after install
#   --repair              repair launchers/marker in place using the installed mod (no download)
#   --force               allow reinstall while DST is running; pass to install_linux.sh semantics
#   --no-set-bin          do not update bin= in dst_config
#   -h, --help
#
# Environment:
#   GH_MIRRORS            space-separated URL prefixes, empty entry = direct github
#   DSJ_GLIBC_URL         explicit Ubuntu base tar.gz URL/path for the private glibc runtime
#   DSJ_UBUNTU_MIRRORS    space-separated Ubuntu cdimage mirrors
#   DSJ_REPO, DSJ_TAG, DSJ_ARCH, DSJ_GAME_DIR, DSJ_CONFIG
#   DSJ_TIMEOUT           per-attempt curl timeout seconds (default 1800)

# Needs bash (arrays + pipefail); re-exec instead of dying when started as `sh`.
if [ -z "${BASH_VERSION:-}" ]; then
    exec bash "$0" "$@"
fi

set -euo pipefail

REPO="${DSJ_REPO:-}"
TAG="${DSJ_TAG:-}"
ARCH="${DSJ_ARCH:-auto}"
GAME_DIR_OVERRIDE="${DSJ_GAME_DIR:-}"
CONFIG_PATH="${DSJ_CONFIG:-}"
ASSET_URL="${DSJ_ASSET_URL:-}"
ASSET_NAME="${DSJ_ASSET_NAME:-}"
MIRRORS="${GH_MIRRORS:-https://gitproxy.eu.org/ https://gh-proxy.org/ https://gh-proxy.com/ https://ghfast.top/ }"
UBUNTU_MIRRORS="${DSJ_UBUNTU_MIRRORS:-https://mirrors.tuna.tsinghua.edu.cn/ubuntu-cdimage https://mirrors.aliyun.com/ubuntu-cdimage https://mirrors.ustc.edu.cn/ubuntu-cdimage https://cdimage.ubuntu.com}"
GLIBC_URL="${DSJ_GLIBC_URL:-}"
TIMEOUT="${DSJ_TIMEOUT:-1800}"
HIDE=0
SELFTEST=0
REPAIR=0
FORCE="${DSJ_FORCE:-0}"
SET_BIN=1

log()  { printf '[luajit-install] %s\n' "$*"; }
warn() { printf '[luajit-install] WARNING: %s\n' "$*" >&2; }
die()  { printf '[luajit-install] ERROR: %s\n' "$*" >&2; exit 1; }

while [ $# -gt 0 ]; do
    case "$1" in
        --game-dir)    [ $# -ge 2 ] || die "--game-dir needs a value"; GAME_DIR_OVERRIDE="$2"; shift 2 ;;
        --game-dir=*)  GAME_DIR_OVERRIDE="${1#*=}"; shift ;;
        --config)      [ $# -ge 2 ] || die "--config needs a value"; CONFIG_PATH="$2"; shift 2 ;;
        --config=*)    CONFIG_PATH="${1#*=}"; shift ;;
        --arch)        [ $# -ge 2 ] || die "--arch needs a value"; ARCH="$2"; shift 2 ;;
        --arch=*)      ARCH="${1#*=}"; shift ;;
        --repo)        [ $# -ge 2 ] || die "--repo needs a value"; REPO="$2"; shift 2 ;;
        --repo=*)      REPO="${1#*=}"; shift ;;
        --tag)         [ $# -ge 2 ] || die "--tag needs a value"; TAG="$2"; shift 2 ;;
        --tag=*)       TAG="${1#*=}"; shift ;;
        --asset-name)  [ $# -ge 2 ] || die "--asset-name needs a value"; ASSET_NAME="$2"; shift 2 ;;
        --asset-name=*) ASSET_NAME="${1#*=}"; shift ;;
        --asset-url)   [ $# -ge 2 ] || die "--asset-url needs a value"; ASSET_URL="$2"; shift 2 ;;
        --asset-url=*) ASSET_URL="${1#*=}"; shift ;;
        --mirrors)     [ $# -ge 2 ] || die "--mirrors needs a value"; MIRRORS="$2"; shift 2 ;;
        --mirrors=*)   MIRRORS="${1#*=}"; shift ;;
        --hide)        HIDE=1; shift ;;
        --selftest)    SELFTEST=1; shift ;;
        --repair)      REPAIR=1; shift ;;
        --force)       FORCE=1; shift ;;
        --no-set-bin)  SET_BIN=0; shift ;;
        -h|--help)
            sed -n '2,/^$/s/^# \{0,1\}//p' "$0"
            exit 0 ;;
        *) die "unknown argument: $1 (try --help)" ;;
    esac
done

# ---------------------------------------------------------------- config/game
if [ -z "$CONFIG_PATH" ]; then
    for p in /app/data/dst_config /app/dst_config; do
        if [ -f "$p" ]; then CONFIG_PATH="$p"; break; fi
    done
fi

read_config() { # $1 key
    [ -n "$CONFIG_PATH" ] && [ -f "$CONFIG_PATH" ] || return 0
    sed -n "s/^$1=//p" "$CONFIG_PATH" 2>/dev/null | head -n1 | tr -d '\r'
}

if [ -z "$GAME_DIR_OVERRIDE" ] && [ -n "$CONFIG_PATH" ] && [ -f "$CONFIG_PATH" ]; then
    GAME_DIR_OVERRIDE="$(read_config force_install_dir)"
fi
if [ -z "$GAME_DIR_OVERRIDE" ]; then
    GAME_DIR_OVERRIDE="/app/dst-dedicated-server"
fi
[ -d "$GAME_DIR_OVERRIDE" ] || die "game directory not found: $GAME_DIR_OVERRIDE (use --game-dir)"
GAME_DIR="$(cd "$GAME_DIR_OVERRIDE" && pwd)"
[ -d "$GAME_DIR" ] || die "game directory not found: $GAME_DIR"
mkdir -p "$GAME_DIR/mods" || die "cannot create $GAME_DIR/mods"

if [ -n "$CONFIG_PATH" ] && [ -f "$CONFIG_PATH" ]; then
    log "config: $CONFIG_PATH (bin=$(read_config bin), dir=$(read_config force_install_dir))"
fi

# ---------------------------------------------------------------- architecture
case "$ARCH" in
    auto)
        cfg_bin="$(read_config bin)"
        case "$cfg_bin" in
            132) ARCH=32 ;;
            100|200) ARCH=64 ;;
            64|164) ARCH=64 ;;
            32|86) ARCH=32 ;;
            *)
                if [ -d "$GAME_DIR/bin/lib32" ] || [ -f "$GAME_DIR/bin/dontstarve_dedicated_server_nullrenderer" ]; then
                    ARCH=32
                elif [ -f "$GAME_DIR/bin64/dontstarve_dedicated_server_nullrenderer_x64" ]; then
                    ARCH=64
                else
                    die "cannot determine server architecture; pass --arch 32 or --arch 64"
                fi
                ;;
        esac
        ;;
    32|x86|x86_32|386|i386) ARCH=32 ;;
    64|x64|x86_64|amd64) ARCH=64 ;;
    *) die "--arch must be auto, 32/x86 or 64/x64 (got '$ARCH')" ;;
esac

case "$ARCH" in
    32)
        PAYLOAD_BINDIR=bin
        PAYLOAD_LIBDIR=lib32
        EXPECT_BIN=132
        DEFAULT_ASSET=linux_x86_Mod.zip
        PAYLOAD_STUB="bin/linux/lib32/libInjector.so"
        STOCK_NAME="dontstarve_dedicated_server_nullrenderer"
        STEAM_NAME="dontstarve_steam"
        LAUNCHER_NAME="${STOCK_NAME}_luajit"
        LAUNCHER="$GAME_DIR/bin/$LAUNCHER_NAME"
        GAME_STUB="$GAME_DIR/bin/lib32/libInjector.so"
        ;;
    64)
        PAYLOAD_BINDIR=bin64
        PAYLOAD_LIBDIR=lib64
        EXPECT_BIN=100
        DEFAULT_ASSET=linux_Mod.zip
        PAYLOAD_STUB="bin64/linux/lib64/libInjector.so"
        STOCK_NAME="dontstarve_dedicated_server_nullrenderer_x64"
        STEAM_NAME="dontstarve_steam_x64"
        LAUNCHER_NAME="${STOCK_NAME}_luajit"
        LAUNCHER="$GAME_DIR/bin64/$LAUNCHER_NAME"
        GAME_STUB="$GAME_DIR/bin64/lib64/libInjector.so"
        ;;
esac
if [ -z "$REPO" ]; then
    if [ "$ARCH" = 32 ]; then
        REPO="bailangvvkruner/DontStarveLuaJIT2"
    else
        REPO="fesily/DontStarveLuaJIT2"
    fi
fi
[ -n "$ASSET_NAME" ] || ASSET_NAME="$DEFAULT_ASSET"
[ -d "$GAME_DIR/$PAYLOAD_BINDIR" ] || die "$GAME_DIR/$PAYLOAD_BINDIR not found; cannot install a $ARCH-bit payload"
log "target: arch=$ARCH game=$GAME_DIR (panel bin=$EXPECT_BIN, repo=$REPO, asset=$ASSET_NAME)"

# -------------------------------------------------------------- process check
if command -v pgrep >/dev/null 2>&1 && pgrep -f 'dontstarve_dedicated_server_nullrenderer' >/dev/null 2>&1; then
    if [ "$FORCE" != 1 ]; then
        die "DST server process is running; stop the worlds before installing (or pass --force)"
    fi
    warn "DST server process is running; the installer may terminate it (--force)"
fi

# ---------------------------------------------------------------- networking
validate_file() { # $1 file, $2 kind (atom|zip|tgz|any)
    local f="$1" kind="$2" magic
    [ -s "$f" ] || return 1
    case "$kind" in
        atom)
            grep -q '</feed>' "$f" 2>/dev/null || return 1
            ;;
        zip)
            [ "$(head -c 2 "$f" 2>/dev/null)" = "PK" ] || return 1
            [ "$(wc -c < "$f" 2>/dev/null || echo 0)" -gt 100000 ] || return 1
            ;;
        tgz)
            magic="$(od -An -tx1 -N2 "$f" 2>/dev/null | tr -d ' \n')"
            [ "$magic" = "1f8b" ] || return 1
            ;;
        any) ;;
    esac
    return 0
}

fetch_one() { # $1 url, $2 out
    local url="$1" out="$2" part="${2}.part"
    rm -f "$part"
    if command -v curl >/dev/null 2>&1; then
        # Abort stalled mirrors instead of blocking the whole install on one
        # dead proxy; --retry only reconnects transient errors.
        if curl -fLsS --retry 1 --connect-timeout 10 \
                --speed-limit 1024 --speed-time 30 \
                --max-time "$TIMEOUT" -o "$part" "$url"; then
            mv -f "$part" "$out"
            return 0
        fi
    elif command -v wget >/dev/null 2>&1; then
        if wget -q -T 15 -O "$part" "$url"; then
            mv -f "$part" "$out"
            return 0
        fi
    else
        die "neither curl nor wget is available"
    fi
    rm -f "$part"
    return 1
}

fetch_mirrored() { # $1 url, $2 out, $3 validation kind
    local url="$1" out="$2" kind="$3" prefix candidate
    case "$url" in
        https://github.com/*)
            for prefix in $MIRRORS ""; do
                candidate="${prefix}${url}"
                log "  download: ${prefix:-direct github.com}" >&2
                if fetch_one "$candidate" "$out" && validate_file "$out" "$kind"; then
                    return 0
                fi
            done
            return 1
            ;;
        *)
            if fetch_one "$url" "$out" && validate_file "$out" "$kind"; then
                return 0
            fi
            return 1
            ;;
    esac
}

pick_tag_from_atom() { # $1 atom file
    awk '
        /releases\/tag\// {
            tag = $0; sub(/.*releases\/tag\//, "", tag); sub(/".*/, "", tag)
        }
        /<updated>/ {
            ts = $0; sub(/.*<updated>/, "", ts); sub(/<\/updated>.*/, "", ts)
        }
        /<\/entry>/ {
            if (tag != "" && ts != "") {
                is_pr = (tag ~ /^preview-pr-/)
                want = !is_pr
                if (want && ts > best_ts) { best_ts = ts; best_tag = tag }
            }
            tag = ""; ts = ""
        }
        END { if (best_tag != "") print best_tag }
    ' "$1"
}

TMP="$(mktemp -d "${TMPDIR:-/tmp}/dsj-install.XXXXXX")" || die "cannot create temp directory"
cleanup() { rm -rf "$TMP"; }
trap cleanup EXIT INT TERM

find_mod_dir() {
    local d
    for d in "$GAME_DIR/mods/DontStarveLuaJIT2" "$GAME_DIR/mods/DontStarveLuaJit2"; do
        if [ -d "$d" ]; then
            printf '%s\n' "$d"
            return 0
        fi
    done
    return 1
}

check_elf_class() {
    local f="$1" expected="$2" elf_class
    [ -f "$f" ] || die "missing file: $f"
    elf_class="$(od -An -tu1 -j4 -N1 "$f" 2>/dev/null | tr -d ' \n')"
    if [ "$ARCH" = 32 ]; then
        [ "$elf_class" = "1" ] || die "expected ELF32 libInjector.so for arch=32 (got ELF class '$elf_class')"
    else
        [ "$elf_class" = "2" ] || die "expected ELF64 libInjector.so for arch=64 (got ELF class '$elf_class')"
    fi
}

patch_elf_interp() { # $1 ELF64 file, $2 new interpreter path
    local f="$1" interp="$2" phoff phes phnum i b off size need
    [ -f "$f" ] || return 1
    [ "$(od -An -tu1 -j4 -N1 "$f" 2>/dev/null | tr -d ' \n')" = "2" ] || return 1
    phoff="$(od -An -tu8 -j32 -N8 "$f" 2>/dev/null | tr -d ' \n')"
    phes="$(od -An -tu2 -j54 -N2 "$f" 2>/dev/null | tr -d ' \n')"
    phnum="$(od -An -tu2 -j56 -N2 "$f" 2>/dev/null | tr -d ' \n')"
    need=$(( ${#interp} + 1 ))
    i=0
    while [ "$i" -lt "$phnum" ]; do
        b=$((phoff + i * phes))
        if [ "$(od -An -tu4 -j"$b" -N4 "$f" 2>/dev/null | tr -d ' \n')" = "3" ]; then
            off="$(od -An -tu8 -j$((b + 8)) -N8 "$f" 2>/dev/null | tr -d ' \n')"
            size="$(od -An -tu8 -j$((b + 32)) -N8 "$f" 2>/dev/null | tr -d ' \n')"
            [ "$size" -ge "$need" ] || return 1
            printf '%s\0' "$interp" | dd of="$f" bs=1 seek="$off" conv=notrunc status=none 2>/dev/null || return 1
            return 0
        fi
        i=$((i + 1))
    done
    return 1
}

# ------------------------------------------------------------------ stage
if [ "$REPAIR" = 1 ]; then
    MOD_DIR="$(find_mod_dir || true)"
    [ -n "$MOD_DIR" ] || die "--repair: installed LuaJIT mod directory not found"
    [ -f "$MOD_DIR/libInjector.so" ] || die "--repair: $MOD_DIR/libInjector.so missing"
    [ -f "$MOD_DIR/install_linux.sh" ] || die "--repair: $MOD_DIR/install_linux.sh missing"
    [ -f "$MOD_DIR/$PAYLOAD_STUB" ] || die "--repair: $MOD_DIR/$PAYLOAD_STUB missing"
    check_elf_class "$MOD_DIR/libInjector.so" "$ARCH"
    log "repairing existing mod in place: $MOD_DIR"
else
    # ------------------------------------------------------------ resolve pkg
    # Prefer a package bundled in the image (offline-friendly). Explicit
    # --asset-url still wins; --repair never downloads anything.
    if [ -z "$ASSET_URL" ]; then
        script_dir="$(cd -- "$(dirname -- "$0")" && pwd)"
        for pkg_dir in ${DSJ_PACKAGE_DIR:-} "$script_dir/packages" "$script_dir/../packages" /app/packages; do
            [ -n "$pkg_dir" ] || continue
            if [ -f "$pkg_dir/$ASSET_NAME" ]; then
                ASSET_URL="$pkg_dir/$ASSET_NAME"
                log "using bundled package: $ASSET_URL"
                break
            fi
        done
    fi
    if [ -n "$ASSET_URL" ]; then
        case "$ASSET_URL" in
            http://*|https://*)
                url_path="${ASSET_URL%%\?*}"
                case "$url_path" in
                    *.tar.gz|*.tgz) KIND=tgz ;;
                    *) KIND=zip ;;
                esac
                archive="$TMP/$ASSET_NAME"
                log "downloading package: $ASSET_URL"
                fetch_mirrored "$ASSET_URL" "$archive" "$KIND" || die "download failed: $ASSET_URL"
                ;;
            file://*)
                archive="${ASSET_URL#file://}"
                case "$archive" in
                    *.tar.gz|*.tgz) KIND=tgz ;;
                    *) KIND=zip ;;
                esac
                validate_file "$archive" "$KIND" || die "invalid package file: $archive"
                ;;
            *)
                archive="$ASSET_URL"
                case "$archive" in
                    *.tar.gz|*.tgz) KIND=tgz ;;
                    *) KIND=zip ;;
                esac
                validate_file "$archive" "$KIND" || die "invalid package file: $archive"
                ;;
        esac
        log "package: $archive ($KIND)"
    else
        if [ -z "$TAG" ]; then
            log "resolving latest release from $REPO ..."
            atom="$TMP/releases.atom"
            if fetch_mirrored "https://github.com/$REPO/releases.atom" "$atom" atom; then
                TAG="$(pick_tag_from_atom "$atom" || true)"
            fi
            if [ -z "$TAG" ] && [ "$ARCH" = 64 ] && [ "$REPO" = "fesily/DontStarveLuaJIT2" ]; then
                TAG="preview-48296153137-a929541"
                log "release feed unavailable, using fallback x64 tag: $TAG"
            fi
            if [ -z "$TAG" ] && [ "$ARCH" = 32 ] && [ "$REPO" = "bailangvvkruner/DontStarveLuaJIT2" ]; then
                TAG="preview-49721099639-5ccd530"
                log "release feed unavailable, using fallback x86 tag: $TAG"
            fi
            [ -n "$TAG" ] || die "cannot read release feed for $REPO (try --tag TAG or --asset-url URL)"
        fi
        ASSET_URL="https://github.com/$REPO/releases/download/$TAG/$ASSET_NAME"
        case "$ASSET_NAME" in
            *.tar.gz|*.tgz) KIND=tgz ;;
            *) KIND=zip ;;
        esac
        archive="$TMP/$ASSET_NAME"
        log "release: $TAG asset: $ASSET_NAME"
        fetch_mirrored "$ASSET_URL" "$archive" "$KIND" || {
            if [ "$ARCH" = 32 ]; then
                die "download failed: $ASSET_URL. Pass --repo/--tag/--asset-url with a release containing $ASSET_NAME"
            fi
            die "download failed: $ASSET_URL"
        }
    fi

    # -------------------------------------------------------------- extract
    mkdir -p "$TMP/pkg"
    case "$KIND" in
        zip)
            if command -v unzip >/dev/null 2>&1; then
                unzip -q -o "$archive" -d "$TMP/pkg"
            elif command -v bsdtar >/dev/null 2>&1; then
                bsdtar -xf "$archive" -C "$TMP/pkg"
            elif command -v python3 >/dev/null 2>&1; then
                python3 -c 'import sys, zipfile; zipfile.ZipFile(sys.argv[1]).extractall(sys.argv[2])' "$archive" "$TMP/pkg"
            else
                die "need unzip, bsdtar or python3 to unpack $archive"
            fi
            ;;
        tgz)
            tar xzf "$archive" -C "$TMP/pkg" || die "cannot unpack $archive"
            ;;
    esac

    SRC="$TMP/pkg/Mod"
    if [ ! -f "$SRC/modinfo.lua" ]; then
        manifest="$(find "$TMP/pkg" -maxdepth 3 -name modinfo.lua -type f | head -n1)"
        [ -n "$manifest" ] || die "modinfo.lua not found in package"
        SRC="$(dirname "$manifest")"
    fi
    [ -f "$SRC/modmain.lua" ] || die "package is incomplete: modmain.lua missing"
    [ -f "$SRC/install_linux.sh" ] || die "package is incomplete: install_linux.sh missing"
    [ -f "$SRC/libInjector.so" ] || die "package is incomplete: libInjector.so missing"
    [ -f "$SRC/$PAYLOAD_STUB" ] || die "package has no $ARCH-bit payload ($PAYLOAD_STUB missing)"
    check_elf_class "$SRC/libInjector.so" "$ARCH"
    log "package looks valid: $ARCH-bit payload"

    # -------------------------------------------------------------------- stage
    MOD_DIR="$(find_mod_dir || true)"
    [ -n "$MOD_DIR" ] || MOD_DIR="$GAME_DIR/mods/DontStarveLuaJIT2"
    if [ -d "$MOD_DIR/bin64/linux/runtime-glibc239" ]; then
        cp -a "$MOD_DIR/bin64/linux/runtime-glibc239" "$TMP/runtime-glibc239"
    fi
    if [ -e "$MOD_DIR" ]; then
        if [ "${DSJ_BACKUP_OLD:-1}" = 1 ]; then
            backup="${MOD_DIR}.bak-$(date +%Y%m%d-%H%M%S)"
            log "backing up existing mod -> $backup"
            mv "$MOD_DIR" "$backup"
        else
            log "replacing existing mod: $MOD_DIR"
            rm -rf "$MOD_DIR"
        fi
    fi
    mkdir -p "$MOD_DIR"
    cp -a "$SRC"/. "$MOD_DIR"/
    if [ -d "$TMP/runtime-glibc239" ] && [ ! -d "$MOD_DIR/bin64/linux/runtime-glibc239" ]; then
        mkdir -p "$MOD_DIR/bin64/linux"
        cp -a "$TMP/runtime-glibc239" "$MOD_DIR/bin64/linux/runtime-glibc239"
    fi
    log "staged mod -> $MOD_DIR"
fi

# --------------------------------------------------------------- glibc check
install_glibc_runtime() {
    local rt="$MOD_DIR/bin64/linux/runtime-glibc239"
    local loader="$rt/ld-linux-x86-64.so.2"
    if [ -x "$loader" ] && [ -f "$rt/libc.so.6" ]; then
        log "using existing private glibc runtime: $rt"
        return 0
    fi
    log "system glibc is too old for the 64-bit LuaJIT payload; downloading Ubuntu 24.04 glibc runtime ..."
    local archive="$TMP/ubuntu-base.tar.gz"
    local listing_file="$TMP/ubuntu-listing.html"
    local file="ubuntu-base-24.04.5-base-amd64.tar.gz"
    local base candidate got=0 found=""
    if [ -n "$GLIBC_URL" ]; then
        case "$GLIBC_URL" in
            http://*|https://*)
                log "  download: $GLIBC_URL"
                if fetch_one "$GLIBC_URL" "$archive" && validate_file "$archive" tgz; then got=1; fi
                ;;
            *)
                archive="$GLIBC_URL"
                validate_file "$archive" tgz && got=1
                ;;
        esac
    else
        for base in $UBUNTU_MIRRORS; do
            found=""
            if fetch_one "$base/ubuntu-base/releases/24.04/release/" "$listing_file"; then
                found="$(grep -oE 'ubuntu-base-24\.04\.[0-9]+-base-amd64\.tar\.gz' "$listing_file" 2>/dev/null | sort -V | tail -n1 || true)"
            fi
            [ -n "$found" ] && file="$found"
            for candidate in \
                "$base/ubuntu-base/releases/24.04/release/$file" \
                "$base/ubuntu-base/releases/24.04/release/ubuntu-base-24.04.5-base-amd64.tar.gz"; do
                log "  download: $candidate"
                if fetch_one "$candidate" "$archive" && validate_file "$archive" tgz; then
                    got=1
                    break
                fi
            done
            [ "$got" = 1 ] && break
        done
    fi
    [ "$got" = 1 ] || die "cannot download Ubuntu 24.04 glibc runtime (set DSJ_GLIBC_URL to a local ubuntu-base tar.gz)"
    mkdir -p "$TMP/ubunturt"
    tar xzf "$archive" -C "$TMP/ubunturt" \
        usr/lib/x86_64-linux-gnu/ld-linux-x86-64.so.2 \
        usr/lib/x86_64-linux-gnu/libc.so.6 \
        usr/lib/x86_64-linux-gnu/libm.so.6 \
        usr/lib/x86_64-linux-gnu/libdl.so.2 \
        usr/lib/x86_64-linux-gnu/libpthread.so.0 \
        usr/lib/x86_64-linux-gnu/librt.so.1 \
        usr/lib/x86_64-linux-gnu/libmvec.so.1 \
        usr/lib/x86_64-linux-gnu/libresolv.so.2 \
        usr/lib/x86_64-linux-gnu/libutil.so.1 \
        usr/lib/x86_64-linux-gnu/libgcc_s.so.1 \
        usr/lib/x86_64-linux-gnu/libstdc++.so.6.0.33 \
        usr/lib/x86_64-linux-gnu/libnss_files.so.2 || die "failed to extract Ubuntu glibc runtime"
    mkdir -p "$rt"
    cp -a "$TMP/ubunturt/usr/lib/x86_64-linux-gnu/." "$rt/"
    local libstd
    libstd="$(find "$rt" -maxdepth 1 -name 'libstdc++.so.6.*' | sort | tail -n1 || true)"
    [ -n "$libstd" ] || die "libstdc++ missing from Ubuntu glibc runtime"
    ln -sf "$(basename "$libstd")" "$rt/libstdc++.so.6"
    chmod 755 "$rt/ld-linux-x86-64.so.2"
    local out
    out="$("$rt/ld-linux-x86-64.so.2" --library-path "$rt:$MOD_DIR/deps:$GAME_DIR/bin64/lib64" --list "$MOD_DIR/libInjector.so" 2>&1 || true)"
    if printf '%s\n' "$out" | grep -qE 'not found|version .* not found'; then
        printf '%s\n' "$out" | sed 's/^/[luajit-install]   /' >&2
        die "private glibc runtime installed but dependencies are still unresolved"
    fi
    log "private glibc runtime installed -> $rt"
}

USE_PRIVATE_GLIBC=0
if [ "$ARCH" = 64 ] && [ -x "$MOD_DIR/bin64/linux/runtime-glibc239/ld-linux-x86-64.so.2" ]; then
    USE_PRIVATE_GLIBC=1
    log "using bundled/private glibc runtime: $MOD_DIR/bin64/linux/runtime-glibc239"
elif command -v ldd >/dev/null 2>&1; then
    ldd_path="$MOD_DIR/deps:$GAME_DIR/$PAYLOAD_BINDIR/$PAYLOAD_LIBDIR"
    ldd_out="$(LD_LIBRARY_PATH="$ldd_path${LD_LIBRARY_PATH:+:$LD_LIBRARY_PATH}" ldd "$MOD_DIR/libInjector.so" 2>&1 || true)"
    missing="$(printf '%s\n' "$ldd_out" | grep -E 'not found|not a dynamic executable|version .* not found' || true)"
    if [ -z "$missing" ]; then
        log "glibc check OK ($(ldd --version 2>/dev/null | head -n1))"
    else
        printf '%s\n' "$missing" | sed 's/^/[luajit-install]   /' >&2
        if printf '%s\n' "$missing" | grep -qE 'GLIBC|GLIBCXX|CXXABI'; then
            if [ "$ARCH" = 64 ]; then
                install_glibc_runtime
                USE_PRIVATE_GLIBC=1
            else
                die "32-bit payload needs GLIBC_2.29+, unavailable on this system. Use a Debian 12 / Ubuntu 20.04+ container."
            fi
        else
            die "libInjector.so dependency check failed (see above); verify the game lib directory and 32/64-bit runtime packages are installed."
        fi
    fi
else
    warn "ldd not found; skipping glibc preflight"
fi

# ------------------------------------------------------------------ install
log "running packaged installer ..."
install_log="$TMP/install.log"
set +e
(cd "$MOD_DIR" && bash ./install_linux.sh) 2>&1 | tee "$install_log"
install_rc=${PIPESTATUS[0]}
set -e
if [ "$USE_PRIVATE_GLIBC" = 0 ]; then
    if [ "$install_rc" -ne 0 ]; then
        die "install_linux.sh failed"
    fi
    if ! grep -q '\[CHECK\] install OK' "$install_log"; then
        die "install_linux.sh self-check failed (see output above)"
    fi
else
    log "private glibc runtime active; package ldd check uses host glibc and is verified separately below"
fi

# ------------------------------------------------- dedicated launcher layout
# The packaged installer rewrites the stock binary into a small wrapper and
# puts the real ELF at <name>_1. Restore the stock binary so bin=32/64 stays
# stock, and give LuaJIT (bin=132/100) its own launcher.
restore_stock() {
    local base="$1" dir="$2" target="$2/$1" real="$2/${1}_1"
    if [ -f "$target" ] && [ -f "$real" ]; then
        if [ "$(stat -c%s "$target" 2>/dev/null || echo 0)" -lt 1048576 ]; then
            mv -f "$real" "$target"
            log "restored stock binary: $base"
        fi
    fi
}
restore_stock "$STOCK_NAME" "$GAME_DIR/$PAYLOAD_BINDIR"
restore_stock "$STEAM_NAME" "$GAME_DIR/$PAYLOAD_BINDIR"

if [ "$ARCH" = 32 ]; then
    cat > "$LAUNCHER" <<LAUNCHER
#!/bin/sh
set -eu
bin_dir=\$(CDPATH= cd -- "\$(dirname -- "\$0")" && pwd)
mod_root="$MOD_DIR"
export TRACY_NO_INVARIANT_CHECK="\${TRACY_NO_INVARIANT_CHECK:-1}"
export LD_LIBRARY_PATH="\$bin_dir/lib32:\$mod_root/deps\${LD_LIBRARY_PATH:+:\$LD_LIBRARY_PATH}"
export LD_PRELOAD="\$bin_dir/lib32/libInjector.so\${LD_PRELOAD:+:\$LD_PRELOAD}"
cd "\$bin_dir"
exec "\$bin_dir/$STOCK_NAME" "\$@"
LAUNCHER
elif [ "$USE_PRIVATE_GLIBC" = 1 ]; then
    cat > "$LAUNCHER" <<LAUNCHER
#!/bin/bash
# DontStarveLuaJIT2 x64 launcher with a private Ubuntu glibc 2.39 runtime.
set -u
BIN_DIR=\$(cd -- "\$(dirname -- "\$0")" && pwd) || exit 1
GAME_ROOT=\$(cd -- "\$BIN_DIR/.." && pwd) || exit 1
MOD_DIR="$MOD_DIR"
RT="\$MOD_DIR/bin64/linux/runtime-glibc239"
STUB="\$BIN_DIR/lib64/libInjector.so"
REAL="\$BIN_DIR/$STOCK_NAME"
RUN="\$REAL.luajit"
INTERP=/dsj39
args=("\$@")
fallback() { echo "[ds-luajit] \$1 -- falling back to stock launcher" >&2; exec "\$REAL" "\${args[@]}"; }
[ -f "\$STUB" ] || fallback "stub missing: \$STUB"
[ -x "\$RT/ld-linux-x86-64.so.2" ] || fallback "runtime missing: \$RT"
[ -f "\$REAL" ] || fallback "game binary missing: \$REAL"
if ! cmp -s "\$RT/ld-linux-x86-64.so.2" "\$INTERP" 2>/dev/null; then
    cp -f "\$RT/ld-linux-x86-64.so.2" "\$INTERP" 2>/dev/null && chmod 755 "\$INTERP" 2>/dev/null \\
        || fallback "cannot stage private loader at \$INTERP"
fi
elf_interp() {
    _f=\$1
    [ "\$(od -An -tu1 -j4 -N1 "\$_f" | tr -d ' \n')" = "2" ] || return 1
    _phoff=\$(od -An -tu8 -j32 -N8 "\$_f" | tr -d ' \n')
    _phes=\$(od -An -tu2 -j54 -N2 "\$_f" | tr -d ' \n')
    _phnum=\$(od -An -tu2 -j56 -N2 "\$_f" | tr -d ' \n')
    _i=0
    while [ "\$_i" -lt "\$_phnum" ]; do
        _b=\$((_phoff + _i * _phes))
        if [ "\$(od -An -tu4 -j"\$_b" -N4 "\$_f" | tr -d ' \n')" = "3" ]; then
            printf '%s %s\n' \\
                "\$(od -An -tu8 -j\$((_b + 8)) -N8 "\$_f" | tr -d ' \n')" \\
                "\$(od -An -tu8 -j\$((_b + 32)) -N8 "\$_f" | tr -d ' \n')"
            return 0
        fi
        _i=\$((_i + 1))
    done
    return 1
}
needs_patch=1
if [ -f "\$RUN" ] && [ "\$RUN" -nt "\$REAL" ] \\
   && [ "\$(stat -c %s "\$RUN" 2>/dev/null)" = "\$(stat -c %s "\$REAL" 2>/dev/null)" ]; then
    needs_patch=0
fi
if [ "\$needs_patch" = 1 ]; then
    cp -f "\$REAL" "\$RUN" 2>/dev/null || fallback "cannot copy game binary"
    info=\$(elf_interp "\$RUN") || { rm -f "\$RUN"; fallback "cannot read PT_INTERP"; }
    off=\${info% *}; size=\${info#* }
    if [ "\$size" -ge 7 ] && printf '/dsj39\000' | dd of="\$RUN" bs=1 seek="\$off" conv=notrunc status=none 2>/dev/null; then
        chmod 755 "\$RUN"
    else
        rm -f "\$RUN"; fallback "cannot patch PT_INTERP"
    fi
fi
export TRACY_NO_INVARIANT_CHECK="\${TRACY_NO_INVARIANT_CHECK:-1}"
export LD_LIBRARY_PATH="\$RT:\$BIN_DIR/lib64:\$MOD_DIR/deps\${LD_LIBRARY_PATH:+:\$LD_LIBRARY_PATH}"
export LD_PRELOAD="\$STUB\${LD_PRELOAD:+:\$LD_PRELOAD}"
exec "\$RUN" "\${args[@]}"
LAUNCHER
else
    cat > "$LAUNCHER" <<LAUNCHER
#!/bin/sh
set -eu
bin_dir=\$(CDPATH= cd -- "\$(dirname -- "\$0")" && pwd)
mod_root="$MOD_DIR"
export TRACY_NO_INVARIANT_CHECK="\${TRACY_NO_INVARIANT_CHECK:-1}"
export LD_LIBRARY_PATH="\$bin_dir/lib64:\$mod_root/deps\${LD_LIBRARY_PATH:+:\$LD_LIBRARY_PATH}"
export LD_PRELOAD="\$bin_dir/lib64/libInjector.so\${LD_PRELOAD:+:\$LD_PRELOAD}"
cd "\$bin_dir"
exec "\$bin_dir/$STOCK_NAME" "\$@"
LAUNCHER
fi
chmod 755 "$LAUNCHER"
log "installed dedicated launcher: $LAUNCHER"

marker="$GAME_DIR/data/unsafedata/ds_luajit_injector.path"
expected_marker="$MOD_DIR/libInjector.so"
if [ ! -f "$marker" ] || [ "$(head -n1 "$marker" 2>/dev/null)" != "$expected_marker" ]; then
    die "injector marker mismatch: expected $expected_marker in $marker"
fi
[ -f "$GAME_STUB" ] || die "injector stub missing after install: $GAME_STUB"
[ -x "$LAUNCHER" ] || die "launcher missing after install: $LAUNCHER"
stock_path="$GAME_DIR/$PAYLOAD_BINDIR/$STOCK_NAME"
[ -f "$stock_path" ] || die "stock game binary missing: $stock_path"
if [ "$(stat -c%s "$stock_path" 2>/dev/null || echo 0)" -lt 1048576 ]; then
    die "stock game binary was not restored: $stock_path"
fi
log "installed: launcher=$LAUNCHER stub=$GAME_STUB marker=$expected_marker"

# ----------------------------------------------------------------- optional hide
hide_file() { # $1 file
    local f="$1" tmp="$1.tmp.$$"
    [ -f "$f" ] || return 0
    sed -E \
        -e 's/^([[:space:]]*client_only_mod[[:space:]]*=[[:space:]]*)(true|false)/\1true/' \
        -e 's/^([[:space:]]*server_only_mod[[:space:]]*=[[:space:]]*)(true|false)/\1false/' \
        -e 's/^([[:space:]]*server_filter_tags[[:space:]]*=[[:space:]]*)\{[^}]*\}/\1{}/' \
        "$f" > "$tmp" && mv -f "$tmp" "$f"
}

if [ "$HIDE" = 1 ]; then
    hide_file "$MOD_DIR/modinfo.lua"
    hide_file "$MOD_DIR/force_enable_mod.lua"
    ugc_count=0
    shopt -s nullglob
    for f in "$GAME_DIR"/ugc_mods/*/*/content/322330/3444078585/modinfo.lua \
             "$GAME_DIR"/ugc_mods/*/*/content/322330/3444078585/force_enable_mod.lua; do
        hide_file "$f"
        ugc_count=$((ugc_count + 1))
    done
    shopt -u nullglob
    log "hide applied: local mod + $ugc_count ugc file(s)"
fi

# ---------------------------------------------------------------- panel bin
if [ "$SET_BIN" = 1 ]; then
    if [ -n "$CONFIG_PATH" ] && [ -f "$CONFIG_PATH" ]; then
        current_bin="$(read_config bin)"
        if [ "$current_bin" = "$EXPECT_BIN" ]; then
            log "dst_config bin=$EXPECT_BIN already set"
        else
            tmp_cfg="${CONFIG_PATH}.tmp.$$"
            if grep -q '^bin=' "$CONFIG_PATH"; then
                sed "s/^bin=.*/bin=$EXPECT_BIN/" "$CONFIG_PATH" > "$tmp_cfg"
            else
                { cat "$CONFIG_PATH"; printf '\nbin=%s\n' "$EXPECT_BIN"; } > "$tmp_cfg"
            fi
            cat "$tmp_cfg" > "$CONFIG_PATH"
            rm -f "$tmp_cfg"
            log "dst_config bin updated: ${current_bin:-<unset>} -> $EXPECT_BIN"
        fi
    else
        warn "dst_config not found; set panel startup bin=$EXPECT_BIN manually"
    fi
fi

# ---------------------------------------------------------------- selftest
if [ "$SELFTEST" = 1 ]; then
    log "running selftest ..."
    if [ "$USE_PRIVATE_GLIBC" = 1 ]; then
        RT="$MOD_DIR/bin64/linux/runtime-glibc239"
        boot_log="$GAME_DIR/data/unsafedata/ds_luajit_boot.log"
        probe="$GAME_DIR/bin64/.ds_luajit_selftest_probe"
        # Run the probe with a patched PT_INTERP, exactly like the production
        # launcher. Running the loader directly makes /proc/self/exe point at
        # the loader, so the stub cannot derive the game root or find marker.
        if ! cmp -s "$RT/ld-linux-x86-64.so.2" /dsj39 2>/dev/null; then
            cp -f "$RT/ld-linux-x86-64.so.2" /dsj39 && chmod 755 /dsj39 \
                || die "cannot stage private loader at /dsj39 for selftest"
        fi
        cp -f /bin/true "$probe" || die "cannot stage selftest probe"
        chmod 755 "$probe"
        patch_elf_interp "$probe" /dsj39 || { rm -f "$probe"; die "cannot patch selftest probe PT_INTERP"; }
        rm -f "$boot_log"
        out="$(DS_LUAJIT_FORCE_NO_CORE_VM=1 \
               LD_PRELOAD="$GAME_STUB" \
               LD_LIBRARY_PATH="$RT:$GAME_DIR/bin64:$GAME_DIR/bin64/lib64:$MOD_DIR/deps" \
               "$probe" 2>&1 || true)"
        rm -f "$probe"
        printf '%s\n' "$out" | sed 's/^/[SELFTEST] /'
        if [ -f "$boot_log" ]; then
            log "boot log:"
            sed 's/^/[luajit-install]   /' "$boot_log"
        fi
        if ! printf '%s\n' "$out" | grep -q 'HookStartupEntry OK'; then
            if ! { [ -f "$boot_log" ] && grep -q 'HookStartupEntry OK' "$boot_log"; }; then
                printf '%s\n' "$out" | sed 's/^/[SELFTEST] /' >&2
                die "selftest failed: private glibc loader did not load the injector stub"
            fi
        fi
        log "selftest OK with private glibc runtime"
    else
        (cd "$MOD_DIR" && bash ./install_linux.sh selftest) || die "selftest failed"
    fi
fi

log "done. Start the server and verify the log contains:"
log "  Mode: $([ "$ARCH" = 32 ] && echo '32-bit' || echo '64-bit')"
log "  [luajit] current vm type: jit target vm type: jit"
log "Boot diagnostics: $GAME_DIR/data/unsafedata/ds_luajit_boot.log"
