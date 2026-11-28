#!/usr/bin/env bash
# Rebuild Cobble's ignored binary entry points and portable offline tool packs.
set -euo pipefail

# Portable self-location: works under bash and zsh, executed or sourced.
if [ -n "${ZSH_VERSION:-}" ]; then
  _cobble_self="${(%):-%x}"
elif [ -n "${BASH_VERSION:-}" ]; then
  _cobble_self="${BASH_SOURCE[0]}"
else
  _cobble_self="$0"
fi
ROOT_DIR="$(cd "$(dirname "$_cobble_self")" && pwd)"
unset _cobble_self
TOOLS_DIR="$ROOT_DIR/tools"
# shellcheck source=tools/mirrors.env
. "$TOOLS_DIR/mirrors.env"
DOWNLOAD_DIR="${COBBLE_DOWNLOAD_DIR:-$TOOLS_DIR/downloads}"
BUILD_DIR="$TOOLS_DIR/.build"
LOG_DIR="$TOOLS_DIR/logs"
INSTALL_LOG="$LOG_DIR/tools-install.log"
JOBS="${COBBLE_JOBS:-$(getconf _NPROCESSORS_ONLN 2>/dev/null || echo 2)}"
FORCE=0; OFFLINE=0; NO_DEPS=0; VERIFY_ONLY=0
MODE=all; SKIP_GHIDRA=0; SKIP_STATIC=0

usage() {
    cat <<'EOF'
Usage: ./tools-install.sh [options]

Default: install/repair every Cobble offline runtime component.

Modes:
  --all             Runtime, Ghidra/JDK, and static CLI (default)
  --runtime         Python, Go, rootfs, wrappers, Python packages
  --ghidra          Restore/install JDK and Ghidra
  --static          Build/install the static Linux CLI pack
  --verify          Only verify an existing installation

Options:
  --skip-ghidra     Omit Ghidra/JDK during --all
  --skip-static     Omit static CLI during --all
  --offline         Never access the network; use tools/downloads only
  --force           Re-extract/rebuild selected components
  --no-deps         Do not install missing host build dependencies
  --jobs N          Parallel make jobs (default: CPU count)
  -h, --help        Show this help
EOF
}

log() { printf '[tools-install] %s\n' "$*"; }
warn() { printf '[tools-install] WARNING: %s\n' "$*" >&2; }
die() { printf '[tools-install] ERROR: %s\n' "$*" >&2; exit 1; }

while [ "$#" -gt 0 ]; do
    case "$1" in
        --all) MODE=all ;;
        --runtime) MODE=runtime ;;
        --ghidra) MODE=ghidra ;;
        --static) MODE=static ;;
        --verify) VERIFY_ONLY=1 ;;
        --skip-ghidra) SKIP_GHIDRA=1 ;;
        --skip-static) SKIP_STATIC=1 ;;
        --offline) OFFLINE=1 ;;
        --force) FORCE=1 ;;
        --no-deps) NO_DEPS=1 ;;
        --jobs) shift; [ "$#" -gt 0 ] || die "--jobs requires a number"; JOBS="$1" ;;
        -h|--help) usage; exit 0 ;;
        *) die "unknown option: $1 (use --help)" ;;
    esac
    shift
done
case "$JOBS" in ''|*[!0-9]*|0) die "--jobs must be a positive integer" ;; esac

prepare_layout() {
    [ "$(uname -s)" = Linux ] || die "Cobble offline tools require Linux"
    [ "$(uname -m)" = x86_64 ] || die "the shipped runtime packs are x86_64 only"
    mkdir -p "$DOWNLOAD_DIR" "$BUILD_DIR" "$LOG_DIR" "$TOOLS_DIR/bin" "$TOOLS_DIR/run"
    command -v curl >/dev/null || die "required command not found: curl"
    command -v tar >/dev/null || die "required command not found: tar"
    command -v sha256sum >/dev/null || die "required command not found: sha256sum"
    command -v unzip >/dev/null || die "required command not found: unzip"
    command -v dpkg-deb >/dev/null || die "required command not found: dpkg-deb"
    printf '[tools-install] %s start mode=%s\n' "$(date -Is)" "$MODE" >>"$INSTALL_LOG"
}

acquire_lock() {
    command -v flock >/dev/null 2>&1 || return 0
    exec 9>"$TOOLS_DIR/run/tools-install.lock"
    flock -n 9 || die "another tools-install.sh process is running"
}

checksum_ok() {
    # NOTE: "path" is a zsh special parameter bound to PATH; avoid it here.
    local _f="$1" expected="$2"
    [ -f "$_f" ] || return 1
    [ -n "$expected" ] || return 0
    [ "$(sha256sum "$_f" | awk '{print $1}')" = "$expected" ]
}

download() {
    local url="$1" output="$2" expected="${3:-}"
    if checksum_ok "$output" "$expected"; then log "cached $(basename "$output")"; return 0; fi
    [ "$OFFLINE" -eq 0 ] || die "offline mode: missing or invalid $(basename "$output")"
    mkdir -p "$(dirname "$output")"
    local -a candidates=()
    if [[ "$url" == https://github.com/* ]] && [ -n "${COBBLE_GITHUB_MIRROR:-}" ] && [ "$COBBLE_GITHUB_MIRROR" != direct ]; then
        candidates+=("${COBBLE_GITHUB_MIRROR%/}/$url")
    fi
    candidates+=("$url")
    local candidate part actual
    part="$output.part"
    for candidate in "${candidates[@]}"; do
        rm -f "$part"
        log "download $(basename "$output")"
        if curl -fL --retry 5 --retry-delay 2 --retry-all-errors \
            --connect-timeout 20 --proto '=https,http' "$candidate" -o "$part"; then
            actual="$(sha256sum "$part" | awk '{print $1}')"
            if [ -z "$expected" ] || [ "$actual" = "$expected" ]; then mv -f "$part" "$output"; return 0; fi
            warn "checksum mismatch for $(basename "$output") from $candidate"
        else
            warn "download failed: $candidate"
        fi
    done
    rm -f "$part"; die "could not download $(basename "$output")"
}

extract_archive() {
    local archive="$1" destination="$2"
    mkdir -p "$destination"
    case "$archive" in
        *.tar.gz|*.tgz) tar -xzf "$archive" -C "$destination" ;;
        *.tar.xz) tar -xJf "$archive" -C "$destination" ;;
        *.zip) unzip -q "$archive" -d "$destination" ;;
        *) die "unsupported archive: $archive" ;;
    esac
}

copy_tree() { mkdir -p "$2"; cp -a "$1/." "$2/"; }
copy_missing_tree() { mkdir -p "$2"; cp -a -n "$1/." "$2/"; }

install_python_runtime() {
    local archive="$DOWNLOAD_DIR/cpython-3.12.15+20261021-x86_64-unknown-linux-gnu-install_only_stripped.tar.gz"
    if [ "$FORCE" -eq 0 ] && [ -x "$TOOLS_DIR/python/bin/python3" ]; then
        log "portable Python present"; return 0
    fi
    download "https://github.com/astral-sh/python-build-standalone/releases/download/20261021/cpython-3.12.15%2B20261021-x86_64-unknown-linux-gnu-install_only_stripped.tar.gz" "$archive" "6d7521138fd33afddc1ccd08abb007d9a2829e38117c2576f9efdc0ec73ce772"
    local work; work="$(mktemp -d "$BUILD_DIR/python.XXXXXX")"
    extract_archive "$archive" "$work"
    local dir
    for dir in bin lib include share; do
        if [ "$FORCE" -eq 1 ] || [ ! -e "$TOOLS_DIR/python/$dir" ]; then
            copy_tree "$work/python/$dir" "$TOOLS_DIR/python/$dir"
        fi
    done
    copy_tree "$work/python/bin" "$TOOLS_DIR/python/bin"
    rm -rf "$work"
    [ -x "$TOOLS_DIR/python/bin/python3" ] || die "portable Python extraction failed"
}

install_go_runtime() {
    local archive="$DOWNLOAD_DIR/go1.26.10.linux-amd64.tar.gz"
    if [ "$FORCE" -eq 0 ] && [ -x "$TOOLS_DIR/go/bin/go" ]; then log "portable Go present"; return 0; fi
    download "https://go.dev/dl/go1.26.10.linux-amd64.tar.gz" "$archive" "ccfe7ae822d2c2f41f4fe7c956199967a4dac22d0ee0d2b2bfdb440aab3b20c5"
    local work; work="$(mktemp -d "$BUILD_DIR/go.XXXXXX")"
    extract_archive "$archive" "$work"
    if [ "$FORCE" -eq 1 ] || [ ! -d "$TOOLS_DIR/go/src" ] || [ ! -d "$TOOLS_DIR/go/lib" ]; then
        copy_tree "$work/go" "$TOOLS_DIR/go"
    else
        copy_tree "$work/go/bin" "$TOOLS_DIR/go/bin"
    fi
    rm -rf "$work"
    [ -x "$TOOLS_DIR/go/bin/go" ] || die "portable Go extraction failed"
}

apt_options() {
    APT_WORK="$BUILD_DIR/apt"; APT_LISTS="$APT_WORK/lists"
    mkdir -p "$APT_LISTS/partial" "$APT_WORK/cache/archives/partial"
    chmod 0777 "$APT_LISTS/partial" "$APT_WORK/cache/archives/partial"
    APT_SOURCES="$APT_WORK/sources.list"
    cat >"$APT_SOURCES" <<EOF
deb $COBBLE_APT_MIRROR $COBBLE_APT_CODENAME main restricted universe multiverse
deb $COBBLE_APT_MIRROR ${COBBLE_APT_CODENAME}-updates main restricted universe multiverse
deb $COBBLE_APT_MIRROR ${COBBLE_APT_CODENAME}-backports main restricted universe multiverse
deb $COBBLE_APT_MIRROR ${COBBLE_APT_CODENAME}-security main restricted universe multiverse
EOF
    APT_OPTS=(
        -o "Dir::Etc::sourcelist=$APT_SOURCES"
        -o "Dir::Etc::sourceparts=-"
        -o "Dir::State::lists=$APT_LISTS"
        -o "Dir::Cache::archives=$APT_WORK/cache/archives"
        -o "APT::Get::List-Cleanup=0"
        -o "APT::Architectures::="
        -o "APT::Architectures::=amd64"
        -o "Acquire::Languages=none"
        -o "Acquire::Retries=3"
        -o "DPkg::Lock::Timeout=60"
    )
}

apt_update_user() { apt_options; apt-get "${APT_OPTS[@]}" update; }

apt_as_root() {
    if [ "$(id -u)" -eq 0 ]; then apt-get "${APT_OPTS[@]}" "$@"
    elif command -v sudo >/dev/null 2>&1; then sudo apt-get "${APT_OPTS[@]}" "$@"
    else die "root or sudo is required to install host build dependencies"; fi
}

rootfs_ready() {
    local name
    for name in file strings readelf objdump unzip openssl xxd tshark capinfos exiftool zbarimg binwalk curl; do
        [ -x "$TOOLS_DIR/rootfs/usr/bin/$name" ] || return 1
    done
}

install_rootfs_runtime() {
    if [ "$FORCE" -eq 0 ] && rootfs_ready && [ -x "$TOOLS_DIR/rootfs/bin/busybox" ]; then
        log "portable rootfs present"; return 0
    fi
    apt_options
    local debs="$DOWNLOAD_DIR/debs"; mkdir -p "$debs"
    local -a packages=()
    # zsh has no mapfile; process substitution + read loop works in both shells.
    packages=()
    while IFS= read -r _pkg; do
        [ -n "$_pkg" ] && packages+=("$_pkg")
    done < <(grep -vE '^[[:space:]]*(#|$)' "$TOOLS_DIR/apt-packages.txt")
    packages+=(curl busybox-static)
    local package file need_update=0
    deb_cached() {
        compgen -G "$debs/${1}_*_amd64.deb" >/dev/null || compgen -G "$debs/${1}_*_all.deb" >/dev/null
    }
    for package in "${packages[@]}"; do
        if [ "$FORCE" -eq 0 ] && deb_cached "$package"; then continue; fi
        need_update=1
    done
    if [ "$need_update" -eq 1 ]; then
        [ "$OFFLINE" -eq 0 ] || die "offline mode: one or more apt package files are missing"
        apt_update_user
    fi
    for package in "${packages[@]}"; do
        if [ "$FORCE" -eq 0 ] && deb_cached "$package"; then continue; fi
        log "apt download $package"
        if ! (cd "$debs" && apt-get "${APT_OPTS[@]}" download "$package") >>"$INSTALL_LOG" 2>&1; then
            die "apt download failed: $package"
        fi
        deb_cached "$package" || die "package file missing after download: $package"
    done
    local stage="$BUILD_DIR/rootfs-stage"
    rm -rf "$stage"; mkdir -p "$stage"
    for file in "$debs"/*_amd64.deb "$debs"/*_all.deb; do
        [ -e "$file" ] || continue
        dpkg-deb -x "$file" "$stage"
    done
    if [ "$FORCE" -eq 1 ]; then copy_tree "$stage" "$TOOLS_DIR/rootfs"; else copy_missing_tree "$stage" "$TOOLS_DIR/rootfs"; fi
    rm -rf "$stage"
    local zbar="$TOOLS_DIR/rootfs/usr/lib/x86_64-linux-gnu"
    if [ -f "$zbar/libzbar.so.0.3.0" ]; then ln -sfn libzbar.so.0.3.0 "$zbar/libzbar.so"; fi
    rootfs_ready || die "portable rootfs is incomplete"
}

install_ghidra_runtime() {
    local jdk_archive="$DOWNLOAD_DIR/OpenJDK25U-jdk_x64_linux_hotspot_25.0.5_8.tar.gz"
    if [ "$FORCE" -eq 0 ] && [ -x "$TOOLS_DIR/opt/jdk-25.0.5+8/bin/java" ] && [ -x "$TOOLS_DIR/opt/ghidra_12.2_PUBLIC/support/analyzeHeadless" ]; then
        log "Ghidra and JDK present"; return 0
    fi
    download "https://github.com/adoptium/temurin25-binaries/releases/download/jdk-25.0.5%2B8/OpenJDK25U-jdk_x64_linux_hotspot_25.0.5_8.tar.gz" "$jdk_archive" "68982529869257d0ee6b824ec5aa270ff8b118bb438670da0b97ebdab178d7fb"
    local work; work="$(mktemp -d "$BUILD_DIR/jdk.XXXXXX")"
    extract_archive "$jdk_archive" "$work"
    copy_tree "$work/jdk-25.0.5+8/bin" "$TOOLS_DIR/opt/jdk-25.0.5+8/bin"
    if [ "$FORCE" -eq 1 ] || [ ! -f "$TOOLS_DIR/opt/jdk-25.0.5+8/lib/modules" ]; then
        copy_tree "$work/jdk-25.0.5+8" "$TOOLS_DIR/opt/jdk-25.0.5+8"
    fi
    rm -rf "$work"
    if [ ! -x "$TOOLS_DIR/opt/ghidra_12.2_PUBLIC/support/analyzeHeadless" ]; then
        local ghidra_archive="$DOWNLOAD_DIR/ghidra_12.2_PUBLIC_20261016.zip"
        download "https://github.com/NationalSecurityAgency/ghidra/releases/download/Ghidra_12.2_build/ghidra_12.2_PUBLIC_20261016.zip" "$ghidra_archive" "2c2cd776db3c1f6a097ba418922378ac3649cadd5e844a6f5f088ae628a7be67"
        work="$(mktemp -d "$BUILD_DIR/ghidra.XXXXXX")"; extract_archive "$ghidra_archive" "$work"
        copy_tree "$work/ghidra_12.2_PUBLIC" "$TOOLS_DIR/opt/ghidra_12.2_PUBLIC"
        rm -rf "$work"
    fi
    [ -x "$TOOLS_DIR/opt/jdk-25.0.5+8/bin/java" ] || die "JDK extraction failed"
    [ -x "$TOOLS_DIR/opt/ghidra_12.2_PUBLIC/support/analyzeHeadless" ] || die "Ghidra extraction failed"
}

python_ctf_imports() {
    "$TOOLS_DIR/python/bin/python3" -c 'import Crypto, gmpy2, scapy, bs4, pwn, z3, numpy, sympy, cryptography, scipy, PIL, cv2, pymupdf, pypdf, magic, yara, pytsk3, qrcode, pyzbar, oletools, xdis, ddddocr, qiling, frida, androguard, lief, unicorn, capstone, pefile, bitstring, construct' >/dev/null 2>&1
}

install_python_packages() {
    if [ "$FORCE" -eq 0 ] && python_ctf_imports; then log "Python CTF package set present"; return 0; fi
    [ "$OFFLINE" -eq 0 ] || [ -d "$DOWNLOAD_DIR/wheels" ] || die "offline mode: tools/downloads/wheels is missing"
    local python="$TOOLS_DIR/python/bin/python3" wheels="$DOWNLOAD_DIR/wheels"
    local requirements="$TOOLS_DIR/python-requirements.txt"
    local cache_key marker
    cache_key="$({ sha256sum "$requirements"; printf '%s\n' 'qiling==1.4.6' 'setuptools>=75' 'wheel>=0.45'; } | sha256sum | awk '{print $1}')"
    marker="$wheels/.complete-$cache_key"
    mkdir -p "$wheels"
    export PIP_CACHE_DIR="$BUILD_DIR/pip-cache" PIP_DISABLE_PIP_VERSION_CHECK=1
    if [ "$FORCE" -eq 1 ] || [ ! -f "$marker" ]; then
        [ "$OFFLINE" -eq 0 ] || die "offline mode: complete wheel cache is missing"
        log "downloading Python wheels from $PIP_INDEX_URL"
        "$python" -m pip download --dest "$wheels" --prefer-binary -i "$PIP_INDEX_URL" -r "$requirements" >>"$INSTALL_LOG" 2>&1
        "$python" -m pip download --dest "$wheels" --prefer-binary --no-deps -i "$PIP_INDEX_URL" qiling==1.4.6 >>"$INSTALL_LOG" 2>&1
        "$python" -m pip download --dest "$wheels" --only-binary=:all: -i "$PIP_INDEX_URL" \
            "setuptools>=75" "wheel>=0.45" >>"$INSTALL_LOG" 2>&1
        touch "$marker"
    fi
    log "installing Python packages from local wheel cache"
    "$python" -m pip install --no-index --find-links "$wheels" setuptools wheel >>"$INSTALL_LOG" 2>&1
    "$python" -m pip install --no-index --find-links "$wheels" --prefer-binary --no-build-isolation \
        -r "$requirements" >>"$INSTALL_LOG" 2>&1
    "$python" -m pip install --no-index --find-links "$wheels" --no-deps qiling==1.4.6 >>"$INSTALL_LOG" 2>&1
    python_ctf_imports || die "Python CTF imports failed after installation"
}

install_host_build_deps() {
    [ "$NO_DEPS" -eq 0 ] || die "missing static-build dependencies and --no-deps was requested"
    command -v apt-get >/dev/null 2>&1 || die "automatic dependency install requires apt-get"
    apt_options
    log "installing missing static-build dependencies from $COBBLE_APT_MIRROR"
    apt_as_root update
    apt_as_root install -y --no-install-recommends \
        build-essential libc6-dev zlib1g-dev libbz2-dev liblzma-dev \
        libexpat1-dev libncurses-dev pkg-config unzip
}

ensure_static_build_deps() {
    local missing=0
    command -v gcc >/dev/null 2>&1 || missing=1
    command -v make >/dev/null 2>&1 || missing=1
    [ -f /usr/lib/x86_64-linux-gnu/libc.a ] || missing=1
    [ -f /usr/lib/x86_64-linux-gnu/libz.a ] || missing=1
    [ -f /usr/lib/x86_64-linux-gnu/libbz2.a ] || missing=1
    [ -f /usr/lib/x86_64-linux-gnu/liblzma.a ] || missing=1
    [ -f /usr/lib/x86_64-linux-gnu/libexpat.a ] || missing=1
    [ -f /usr/lib/x86_64-linux-gnu/libtinfo.a ] || missing=1
    [ "$missing" -eq 0 ] || install_host_build_deps
}

install_direct_binary() {
    local name="$1" url="$2" expected="$3"
    local destination="$TOOLS_DIR/opt/static-cli/bin/$name"
    if [ "$FORCE" -eq 0 ] && checksum_ok "$destination" "$expected"; then return 0; fi
    download "$url" "$DOWNLOAD_DIR/static/$name" "$expected"
    mkdir -p "$(dirname "$destination")"
    install -m 0755 "$DOWNLOAD_DIR/static/$name" "$destination.part"
    mv -f "$destination.part" "$destination"
}

install_archive_binary() {
    local name="$1" url="$2" archive_name="$3" inner_name="$4" expected="$5"
    local destination="$TOOLS_DIR/opt/static-cli/bin/$name"
    if [ "$FORCE" -eq 0 ] && checksum_ok "$destination" "$expected"; then return 0; fi
    local archive="$DOWNLOAD_DIR/static/$archive_name"
    local attempt work source actual
    for attempt in 1 2; do
        if [ ! -f "$archive" ]; then download "$url" "$archive" ""; fi
        work="$(mktemp -d "$BUILD_DIR/archive.XXXXXX")"
        if ! extract_archive "$archive" "$work"; then
            rm -rf "$work"; rm -f "$archive"
            [ "$OFFLINE" -eq 0 ] || die "offline mode: invalid archive $archive_name"
            warn "invalid archive $archive_name; retrying"; continue
        fi
        source="$(find "$work" -type f -name "$inner_name" -perm /111 -print -quit)"
        if [ -z "$source" ]; then source="$(find "$work" -type f -name "$inner_name" -print -quit)"; fi
        if [ -z "$source" ]; then
            rm -rf "$work"; rm -f "$archive"
            [ "$OFFLINE" -eq 0 ] || die "offline mode: $inner_name absent from $archive_name"
            warn "$inner_name absent from $archive_name; redownloading"; continue
        fi
        actual="$(sha256sum "$source" | awk '{print $1}')"
        if [ -z "$expected" ] || [ "$actual" = "$expected" ]; then
            mkdir -p "$(dirname "$destination")"
            install -m 0755 "$source" "$destination.part"
            mv -f "$destination.part" "$destination"
            rm -rf "$work"; return 0
        fi
        warn "binary checksum mismatch for $name; redownloading"
        rm -rf "$work"; rm -f "$archive"
        [ "$OFFLINE" -eq 0 ] || die "offline mode: invalid cached binary for $name"
    done
    die "could not install $name"
}

install_release_static_tools() {
    install_archive_binary rg "https://github.com/BurntSushi/ripgrep/releases/download/15.2.0/ripgrep-15.2.0-x86_64-unknown-linux-musl.tar.gz" "ripgrep-15.2.0-x86_64-unknown-linux-musl.tar.gz" rg "e62198eb19b136b88c330af83647b5a962cb99b6b1f066758568f12de1974849"
    install_archive_binary fd "https://github.com/sharkdp/fd/releases/download/v10.5.0/fd-v10.5.0-x86_64-unknown-linux-musl.tar.gz" "fd-v10.5.0-x86_64-unknown-linux-musl.tar.gz" fd "e79642a479d2816c887047476bbe6ad229465f30de031033574dee2a095e0037"
    install_direct_binary jq "https://github.com/jqlang/jq/releases/download/jq-1.8.2/jq-linux-amd64" "b1c22172dd303f3be49e935aa56aa48a8b7a46e0bc838b4997d3bb451495870f"
    install_direct_binary yq "https://github.com/mikefarah/yq/releases/download/v4.54.1/yq_linux_amd64" "8e34fc298390875de416e6a4afcb8cabeceb25d9aa8506c1a2f9353cf702ea5f"
    install_archive_binary bat "https://github.com/sharkdp/bat/releases/download/v0.26.1/bat-v0.26.1-x86_64-unknown-linux-musl.tar.gz" "bat-v0.26.1-x86_64-unknown-linux-musl.tar.gz" bat "fe686142ae007618f92a9ece304bf5a83499436447ddb983baa1c144566451d2"
    install_direct_binary dasel "https://github.com/TomWright/dasel/releases/download/v3.11.2/dasel_linux_amd64" "5006ee3a4239ab6a3edb1bf5c932874d814f7c276117ca677352697a4f547799"
    install_archive_binary mlr "https://github.com/johnkerl/miller/releases/download/v6.22.0/miller-6.22.0-linux-amd64.tar.gz" "miller-6.22.0-linux-amd64.tar.gz" mlr "9044e7e926d131f1d0b6a895aa52e53168551e184491b4bdbb356facdfe1dd6e"
    install_archive_binary qsv "https://github.com/dathere/qsv/releases/download/26.0.0/qsv-26.0.0-x86_64-unknown-linux-musl.zip" "qsv-26.0.0-x86_64-unknown-linux-musl.zip" qsv "2d710cdd8c3dbcbbdc861c9df042f949741d6b96bf1997e9405e0595feb1974e"
    install_archive_binary sd "https://github.com/chmln/sd/releases/download/v1.1.0/sd-v1.1.0-x86_64-unknown-linux-musl.tar.gz" "sd-v1.1.0-x86_64-unknown-linux-musl.tar.gz" sd "302e73682783eeeaee5d8be154d1bb9eb855f562f1537f3a77cfe58d2838a29e"
    install_direct_binary choose "https://github.com/theryangeary/choose/releases/download/v1.3.7/choose-x86_64-unknown-linux-musl" "f9958b15b9c5e2ed21162dcd21e514b51a03efc8dcbf730546c3dbef8a2eba2a"
    install_archive_binary hexyl "https://github.com/sharkdp/hexyl/releases/download/v0.17.0/hexyl-v0.17.0-x86_64-unknown-linux-musl.tar.gz" "hexyl-v0.17.0-x86_64-unknown-linux-musl.tar.gz" hexyl "0168ff73113de5ed1b22128c23270e93ddae7d94df16c1df1f8e273ab693aea4"
    install_archive_binary fzf "https://github.com/junegunn/fzf/releases/download/v0.74.5/fzf-0.74.5-linux_amd64.tar.gz" "fzf-0.74.5-linux_amd64.tar.gz" fzf "c8d3ac08594f271a108528beb15338c42be113d392816b10bf5955cd139293e8"
    install_archive_binary rga "https://github.com/phiresky/ripgrep-all/releases/download/v0.10.10/ripgrep_all-v0.10.10-x86_64-unknown-linux-musl.tar.gz" "ripgrep_all-v0.10.10-x86_64-unknown-linux-musl.tar.gz" rga "886a3e0bc8a9094cd9fcdf792a2a7dd7b4da87f41a3c7e492a1e3c3d5d7674c1"
    install_archive_binary rga-preproc "https://github.com/phiresky/ripgrep-all/releases/download/v0.10.10/ripgrep_all-v0.10.10-x86_64-unknown-linux-musl.tar.gz" "ripgrep_all-v0.10.10-x86_64-unknown-linux-musl.tar.gz" rga-preproc "884792518d64df793cae7308457bdc76fe0ae8cb910d5533af05a82064fcb24d"
    install_archive_binary rga-fzf "https://github.com/phiresky/ripgrep-all/releases/download/v0.10.10/ripgrep_all-v0.10.10-x86_64-unknown-linux-musl.tar.gz" "ripgrep_all-v0.10.10-x86_64-unknown-linux-musl.tar.gz" rga-fzf "a67ce193c952240fa36e013f2c5bbbb846adaba6d3c84c87e8a9f6a3bbfc9f8e"
    install_archive_binary scc "https://github.com/boyter/scc/releases/download/v4.1.0/scc_Linux_x86_64.tar.gz" "scc_Linux_x86_64.tar.gz" scc "4763d7437218d2d642e2f2a4f7f078e044aa67e0e15b90bab6c70d5fc0ab4022"
    install_direct_binary socat "https://github.com/andrew-d/static-binaries/raw/master/binaries/linux/x86_64/socat" "71c81cb46dd1903f12f3aef844b0fc559f31e2f613a8ae91ffb5630bc7011ef5"
}

fetch_static_source() {
    local filename="$1" url="$2" sha="$3"
    download "$url" "$DOWNLOAD_DIR/static-src/$filename" "$sha"
}

build_static_sources() {
    local src="$BUILD_DIR/static-src"
    local out="$TOOLS_DIR/opt/static-cli/bin"
    fetch_static_source sqlite-amalgamation-3540100.zip "https://www.sqlite.org/2026/sqlite-amalgamation-3540100.zip" "0a9c8e34352dad46006aa82836d5383bff9dc6bc9ce5a60553c05aa30e6ad1f9"
    fetch_static_source tree-2.3.2.tar.gz "https://github.com/Old-Man-Programmer/tree/archive/refs/tags/2.3.2.tar.gz" "22cf32e84e3eb508d97a9e991c2c3cc006b9dcf4afed201d96311c5c57d08fcf"
    fetch_static_source zstd-1.5.7.tar.gz "https://github.com/facebook/zstd/releases/download/v1.5.7/zstd-1.5.7.tar.gz" "eb33e51f49a15e023950cd7825ca74a4a2b43db8354825ac24fc1b7ee09e6fa3"
    fetch_static_source libarchive-3.8.10.tar.xz "https://github.com/libarchive/libarchive/releases/download/v3.8.10/libarchive-3.8.10.tar.xz" "56cad765459d5ee25a3b761f90c47d99379d28297fbfb72d908880d6b875fb96"
    fetch_static_source lsof-4.99.7.tar.gz "https://github.com/lsof-org/lsof/releases/download/4.99.7/lsof-4.99.7.tar.gz" "4a10391aab0b8ce1f539e82a1966693b2a6cf225972a6504ebb7ec4fa71675de"
    fetch_static_source strace-7.3.tar.xz "https://github.com/strace/strace/releases/download/v7.3/strace-7.3.tar.xz" "529634c40910895a9a1f3c5c1e65da2ca9ed72fb158dfc4bcc89efdf05e39b72"
    fetch_static_source psmisc-23.4.tar.xz "https://archive.ubuntu.com/ubuntu/pool/main/p/psmisc/psmisc_23.4.orig.tar.xz" "cde09e491b8beda2dec11bdfa9ed8de6ccfde6394cd1c280f6a0fbff52b84d37"
    fetch_static_source moreutils-0.66.tar.gz "https://archive.ubuntu.com/ubuntu/pool/universe/m/moreutils/moreutils_0.66.orig.tar.gz" "dc079e018aaff22446cf36eccb298627bb0222ec6dc23a173860c9e1f16e214d"
    fetch_static_source pv-1.7.24.tar.gz "https://github.com/a-j-wood/pv/releases/download/v1.7.24/pv-1.7.24.tar.gz" "3bf43c5809c8d50066eaeaea5a115f6503c57a38c151975b710aa2bee857b65e"
    fetch_static_source xz-5.8.4.tar.xz "https://github.com/tukaani-project/xz/releases/download/v5.8.4/xz-5.8.4.tar.xz" "4ce24038fd4221e0d13bc1a2de7a4db56e90b92b3bf75321f6c14be73f65de4b"

    rm -rf "$src"; mkdir -p "$src"
    local name
    for name in sqlite-amalgamation-3540100.zip tree-2.3.2.tar.gz zstd-1.5.7.tar.gz libarchive-3.8.10.tar.xz lsof-4.99.7.tar.gz strace-7.3.tar.xz psmisc-23.4.tar.xz moreutils-0.66.tar.gz pv-1.7.24.tar.gz xz-5.8.4.tar.xz; do
        extract_archive "$DOWNLOAD_DIR/static-src/$name" "$src"
    done

    log "building sqlite3"
    gcc -O2 -static -s -DSQLITE_THREADSAFE=0 -DSQLITE_OMIT_LOAD_EXTENSION \
        "$src/sqlite-amalgamation-3540100/shell.c" "$src/sqlite-amalgamation-3540100/sqlite3.c" \
        -o "$out/sqlite3" -lm -ldl -lpthread >>"$INSTALL_LOG" 2>&1

    log "building tree"
    make -C "$src/tree-2.3.2" -j"$JOBS" CFLAGS='-O2' LDFLAGS='-static -s' >>"$INSTALL_LOG" 2>&1
    install -m 0755 "$src/tree-2.3.2/tree" "$out/tree"

    log "building zstd"
    make -C "$src/zstd-1.5.7/programs" -j"$JOBS" zstd-release LDFLAGS='-static -s' >>"$INSTALL_LOG" 2>&1
    install -m 0755 "$src/zstd-1.5.7/programs/zstd" "$out/zstd"

    log "building bsdtar"
    (
        cd "$src/libarchive-3.8.10"
        ./configure --disable-shared --enable-static --enable-bsdtar=static \
            --disable-bsdcpio --disable-bsdcat --disable-bsdunzip \
            --disable-xattr --disable-acl --without-zstd --without-lz4 \
            --without-xml2 --without-openssl --without-xmllite \
            LDFLAGS='-static -s'
        make -j"$JOBS" bsdtar
        gcc -static -s -o bsdtar.static \
            tar/bsdtar-bsdtar.o tar/bsdtar-cmdline.o tar/bsdtar-creation_set.o \
            tar/bsdtar-read.o tar/bsdtar-subst.o tar/bsdtar-util.o \
            tar/bsdtar-write.o .libs/libarchive.a .libs/libarchive_fe.a \
            -lbz2 -lz -llzma -lexpat -lm
        install -m 0755 bsdtar.static "$out/bsdtar"
    ) >>"$INSTALL_LOG" 2>&1

    log "building strace"
    (
        cd "$src/strace-7.3"
        ./configure --enable-mpers=no LDFLAGS='-static -s'
        make -j"$JOBS"
        install -m 0755 src/strace "$out/strace"
    ) >>"$INSTALL_LOG" 2>&1

    log "building xz"
    (
        cd "$src/xz-5.8.4"
        ./configure --disable-shared --enable-static --disable-doc --disable-nls LDFLAGS='-static -s'
        make -j"$JOBS" LDFLAGS='-all-static -s'
        install -m 0755 src/xz/xz "$out/xz"
    ) >>"$INSTALL_LOG" 2>&1

    log "building psmisc"
    (
        cd "$src/psmisc-23.4"
        ./configure --disable-nls
        make -j"$JOBS" src/pstree src/fuser src/killall LDFLAGS='-static -s'
        install -m 0755 src/pstree src/fuser src/killall "$out/"
    ) >>"$INSTALL_LOG" 2>&1

    log "building sponge"
    gcc -O2 -static -s "$src/moreutils-0.66/sponge.c" -o "$out/sponge" >>"$INSTALL_LOG" 2>&1

    log "building pv"
    (
        cd "$src/pv-1.7.24"
        ./configure LDFLAGS='-static -s'
        make -j"$JOBS"
        install -m 0755 pv "$out/pv"
    ) >>"$INSTALL_LOG" 2>&1

    log "building lsof"
    (
        cd "$src/lsof-4.99.7"
        ./configure --without-selinux --without-libtirpc LDFLAGS='-static -s'
        make -j"$JOBS" LDFLAGS='-all-static -s'
        install -m 0755 lsof "$out/lsof"
    ) >>"$INSTALL_LOG" 2>&1
    chmod 0755 "$out"/*
}

install_busybox() {
    local busybox="$TOOLS_DIR/rootfs/bin/busybox"
    if [ ! -x "$busybox" ]; then
        busybox="$(find "$TOOLS_DIR/rootfs" -type f -name busybox -perm /111 -print -quit)"
    fi
    [ -n "$busybox" ] || die "busybox-static was not found in the portable rootfs"
    install -m 0755 "$busybox" "$TOOLS_DIR/opt/static-cli/bin/busybox"
    local applets="$TOOLS_DIR/opt/static-cli/applets"
    rm -rf "$applets"; mkdir -p "$applets"
    local applet
    for applet in awk bunzip2 bzip2 cpio diff find free grep gunzip gzip hexdump killall less lzma nc netstat od patch ps sed top unxz unzip watch wget xargs xz zcat; do
        ln -s ../bin/busybox "$applets/$applet"
    done
}

verify_static_pack() {
    local name
    for name in busybox rg fd jq yq sqlite3 tree bat zstd xz bsdtar lsof strace socat pstree fuser killall dasel mlr qsv sd choose hexyl fzf sponge pv rga rga-preproc rga-fzf scc; do
        [ -x "$TOOLS_DIR/opt/static-cli/bin/$name" ] || die "missing static tool: $name"
        file "$TOOLS_DIR/opt/static-cli/bin/$name" | grep -Eq 'statically linked|static-pie linked' \
            || die "not statically linked: $name"
    done
    [ -L "$TOOLS_DIR/opt/static-cli/bin/fdfind" ] || ln -sfn fd "$TOOLS_DIR/opt/static-cli/bin/fdfind"
    [ -L "$TOOLS_DIR/opt/static-cli/bin/batcat" ] || ln -sfn bat "$TOOLS_DIR/opt/static-cli/bin/batcat"
}

write_local_static_manifest() {
    local manifest="$TOOLS_DIR/static-cli.manifest.tsv"
    local destination="$LOG_DIR/static-cli.manifest.local.tsv"
    {
        head -1 "$manifest"
        tail -n +2 "$manifest" | while IFS=$'\t' read -r name version _sha _bytes source; do
            local file="$TOOLS_DIR/opt/static-cli/bin/$name"
            [ -f "$file" ] || continue
            printf '%s\t%s\t%s\t%s\t%s\n' "$name" "$version" \
                "$(sha256sum "$file" | awk '{print $1}')" "$(stat -c %s "$file")" "$source"
        done
    } >"$destination"
}

install_static_pack() {
    local static_dir="$TOOLS_DIR/opt/static-cli" ready=1 name
    for name in busybox rg fd fdfind jq yq sqlite3 tree bat batcat zstd xz bsdtar lsof strace socat pstree fuser killall dasel mlr qsv sd choose hexyl fzf sponge pv rga rga-preproc rga-fzf scc; do
        [ -e "$static_dir/bin/$name" ] || { ready=0; break; }
    done
    if [ "$FORCE" -eq 0 ] && [ "$ready" -eq 1 ]; then log "static CLI pack present"; verify_static_pack; return 0; fi
    ensure_static_build_deps
    if [ "$FORCE" -eq 1 ]; then rm -rf "$static_dir"; fi
    mkdir -p "$static_dir/bin" "$static_dir/applets"
    install_release_static_tools
    build_static_sources
    install_busybox
    verify_static_pack
    write_local_static_manifest
}

install_wrappers() {
    local bin="$TOOLS_DIR/bin" name
    mkdir -p "$bin"
    # Only link names the dispatcher handles explicitly plus names that ship as
    # real binaries in opt/static-cli/bin. Applet-only names (grep, sed, awk, ps,
    # find, ...) live in opt/static-cli/applets and are deliberately NOT linked:
    # a tools/bin/<name> entry shadows the real applet and makes `command -v`,
    # `file` and readlink-based tooling report the dispatcher script instead of
    # the static binary. Keep this list in sync with tools/bin in the pack.
    #
    # HARD links, not symlinks: cobble-dispatch branches on "${0##*/}", and
    # start.sh canonicalizes tool paths with `realpath -m`, which resolves a
    # symlink to tools/wrappers/cobble-dispatch and loses the tool name
    # (exit 127 "unknown Cobble command"). A hard link keeps $0 and survives
    # canonicalization while still sharing one implementation.
    for name in python python3 pip go gofmt 7z 7zz upx r2 rabin2 radare2 \
        file strings readelf objdump unzip openssl xxd tshark capinfos exiftool \
        zbarimg binwalk curl tar gzip rg fd fdfind jq yq sqlite3 tree bat batcat busybox \
        zstd xz bsdtar lsof strace socat pstree fuser killall dasel mlr qsv sd \
        choose hexyl fzf sponge pv rga rga-preproc rga-fzf scc; do
        ln -f "$TOOLS_DIR/wrappers/cobble-dispatch" "$bin/$name"
    done
    ln -f "$TOOLS_DIR/cobble-toolcheck" "$bin/cobble-toolcheck"
    ln -f "$TOOLS_DIR/wrappers/ghidra-headless-capped" "$bin/ghidra-headless-capped"
    chmod 0755 "$TOOLS_DIR/cobble-toolcheck" "$TOOLS_DIR"/wrappers/*
}

verify_runtime_installation() {
    log "verifying runtime components"
    [ -x "$TOOLS_DIR/python/bin/python3" ] || die "portable Python is missing"
    python_ctf_imports || die "Python CTF imports failed"
    [ -x "$TOOLS_DIR/go/bin/go" ] || die "portable Go is missing"
    rootfs_ready || die "portable rootfs is incomplete"
}

verify_ghidra_installation() {
    log "verifying Ghidra components"
    [ -x "$TOOLS_DIR/opt/jdk-25.0.5+8/bin/java" ] || die "JDK is missing"
    [ -x "$TOOLS_DIR/opt/ghidra_12.2_PUBLIC/support/analyzeHeadless" ] || die "Ghidra is missing"
}

verify_installation() {
    log "running Cobble tool verification"
    "$TOOLS_DIR/cobble-toolcheck"
}

main() {
    prepare_layout
    if [ "$VERIFY_ONLY" -eq 1 ]; then
        install_wrappers
        verify_installation
        return
    fi
    acquire_lock
    if [ "$MODE" = all ] || [ "$MODE" = runtime ]; then
        install_python_runtime
        install_go_runtime
        install_rootfs_runtime
        install_python_packages
        install_wrappers
    fi
    if [ "$MODE" = all ] || [ "$MODE" = ghidra ]; then
        if [ "$SKIP_GHIDRA" -eq 0 ]; then install_ghidra_runtime; fi
    fi
    if [ "$MODE" = all ] || [ "$MODE" = static ]; then
        if [ "$SKIP_STATIC" -eq 0 ]; then
            if [ "$MODE" = static ]; then install_rootfs_runtime; fi
            install_static_pack
        fi
    fi
    install_wrappers
    case "$MODE" in
        runtime) verify_runtime_installation ;;
        ghidra) verify_ghidra_installation ;;
        static) verify_static_pack ;;
        all)
            if [ "$SKIP_GHIDRA" -eq 0 ] && [ "$SKIP_STATIC" -eq 0 ]; then
                verify_installation
            else
                verify_runtime_installation
                [ "$SKIP_GHIDRA" -eq 1 ] || verify_ghidra_installation
                [ "$SKIP_STATIC" -eq 1 ] || verify_static_pack
            fi
            ;;
    esac
}

main "$@"
