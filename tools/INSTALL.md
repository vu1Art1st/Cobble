# One-command offline tool setup

Cobble tracks most runtime libraries, while Git ignores directories named
`bin`. A fresh checkout can therefore contain `tools/python/lib` and
`tools/go/src` without the actual commands. `tools-install.sh` restores those
entry points and builds the fully untracked static CLI pack.

## Default install

Run on x86_64 Ubuntu 22.04 (recommended and used by the pinned rootfs):

```bash
./tools-install.sh
```

The default profile installs or repairs:

- Python 3.12 and Go 1.26 executable entry points;
- the portable Ubuntu 22.04 rootfs commands;
- the Python CTF package set from a local wheel cache;
- Temurin JDK 25 and Ghidra 12.2;
- static BusyBox, ripgrep, fd, jq/yq, sqlite3, `bsdtar`, `strace`, `lsof`,
  `socat`, `rg`, and the other tools listed in `STATIC_CLI.md`;
- `tools/bin/*` compatibility wrappers.

Expect roughly 4 GB of free space. The first install needs network access.
Later installs can run with `--offline` using the `tools/downloads/` cache.

## Common commands

```bash
./tools-install.sh --runtime       # Python, Go, rootfs, packages, wrappers
./tools-install.sh --static        # static CLI pack only
./tools-install.sh --ghidra        # JDK/Ghidra only
./tools-install.sh --verify        # verify an existing installation
./tools-install.sh --force         # rebuild the selected components
./tools-install.sh --offline       # never access the network
```

## Mirrors and proxies

`tools/mirrors.env` is sourced automatically and configures mainland-China
defaults for pip, Go, npm, Rustup, Hugging Face, and Ubuntu package downloads.
Existing shell variables always win:

```bash
PIP_INDEX_URL=https://mirrors.aliyun.com/pypi/simple ./tools-install.sh
COBBLE_APT_MIRROR=https://mirrors.ustc.edu.cn/ubuntu ./tools-install.sh
COBBLE_GITHUB_MIRROR= ./tools-install.sh
```

For a CONNECT proxy, including the private `10.28.0.1:12306` endpoint used in
the development environment:

```bash
COBBLE_HTTPS_PROXY=http://10.28.0.1:12306 ./tools-install.sh
```

The script does not modify `/etc/apt/sources.list`; apt operations use a
temporary source list and private list/cache directories. Missing host build
dependencies are installed through the system package manager when permitted.

## Caches and failure recovery

- Downloads: `tools/downloads/`
- Python wheels: `tools/downloads/wheels/`
- Apt packages: `tools/downloads/debs/`
- Static source/build tree: `tools/.build/static-src/`
- Install log: `tools/logs/tools-install.log`
- Per-machine static hashes: `tools/logs/static-cli.manifest.local.tsv`

Downloads and compiled tools are idempotent. A failed run can be repeated with
the same command. `--force` discards only the selected build directory or
static pack, not the download cache.

## Verification

```bash
source tools/env.sh
tools/bin/cobble-toolcheck
```

The verifier checks Python CTF imports, Go, JDK, rootfs binaries, static
linkage, BusyBox applets, and Ghidra headless startup.
