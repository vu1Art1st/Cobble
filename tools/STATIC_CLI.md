# Cobble Static CLI Pack

Location: `tools/opt/static-cli/bin` with BusyBox applet links in
`tools/opt/static-cli/applets`. `tools/env.sh` and the Python `python_script`
runner prepend these directories to `PATH`; no shell wrapper is required.

The complete SHA-256 manifest is `tools/static-cli.manifest.tsv`.

## Main commands

| Area | Commands |
| --- | --- |
| Search | `rg`, `fd`/`fdfind`, BusyBox `find`, `grep`, `xargs` |
| Data | `jq`, `yq`, `dasel`, `mlr`, `qsv` |
| Files | `tree`, `bat`/`batcat`, `hexyl`, `file`, `strings`, `xxd` |
| Database | `sqlite3` |
| Archive | `bsdtar`, `zstd`, `xz`, BusyBox `bzip2`, `cpio`, `tar` |
| Runtime | `ps`, `free`, `top`, `pstree`, `lsof`, `strace` |
| Network | BusyBox `nc`, `socat`, `wget` |
| Helpers | `fzf --filter`, `pv`, `sponge`, `rga`, `scc` |

## Intentional exclusions

- `tokei` has no upstream Linux executable release; use `scc` as the static
  line/code counter replacement.
- `moreutils` is represented by static `sponge`; `ts` and `vipe` are scripts or
  interactive helpers and are not part of the static binary set.
- `qsvdp` (107 MB) is omitted. The main `qsv` binary is included.
- `bsdtar` is built without zstd/lz4 support. Use the standalone `zstd` binary or
  `7zz` when those formats are required.
- `socat` is the static 1.7.3.0 build. Prefer BusyBox `nc` for simple transfers.

## Usage examples

```bash
rg -uuu -n -m 200 'flag{' .
fdfind --hidden --no-ignore --type f .
tree -a -L 3 -n
jq '.items[] | select(.score > 0)' data.json
yq '.services.web.image' compose.yml
sqlite3 -readonly -json var/data/cobble.db 'SELECT id,status FROM challenges LIMIT 20'
bat --plain --paging=never --color=never --line-range 1:120 source.py
hexyl -n 512 sample.bin
bsdtar -tf archive.tar
```

`fzf` is intended for `--filter` in non-interactive Agent scripts. `rga` may
silently skip formats whose optional adapter is absent; fall back to `strings`,
`file`, or the bundled Python parsers.

## Build source

From the repository root, rebuild or repair this pack with:

```bash
./tools-install.sh --static
```

Official musl/static GitHub release assets are used where available. Missing
tools are compiled from pinned source on the remote Ubuntu host. Downloads may
use:

```bash
export https_proxy=http://10.28.0.1:12306
export http_proxy=http://10.28.0.1:12306
```

All shipped executables must pass:

```bash
file tools/opt/static-cli/bin/*
```

and report `statically linked` or `static-pie linked`.
