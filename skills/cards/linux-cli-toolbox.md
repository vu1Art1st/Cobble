---
id: linux-cli-toolbox
title: Static Linux CLI toolbox
tags: [cli, search, files, json, yaml, sqlite, archive, tracing]
priority: 88
max_chars: 3200
---

# Goal
Use the bundled static Linux tools for fast, bounded triage before writing a custom parser.

# Available commands
- Search: `rg`, `fdfind`/`fd`, BusyBox `find`, `grep`, `xargs`
- Structure: `jq`, `yq`, `dasel`, `mlr`, `qsv`
- Inspect: `tree`, `bat`/`batcat`, `hexyl`, `file`, `strings`, `xxd`
- Databases: `sqlite3`
- Archives: `bsdtar`, `zstd`, BusyBox `xz`, `bzip2`, `cpio`, `tar`
- Process/runtime: `ps`, `free`, `top`, `pstree`, `lsof`, `strace`
- Network: BusyBox `nc`, `socat`, `wget`
- Helpers: `fzf --filter`, `pv`, `sponge`, `rga`, `scc`

# Invocation rules
1. Use `python_script` and `subprocess.run([...], capture_output=True, text=True, timeout=...)`.
2. Never pass `shell=True`; never concatenate user text into a shell command.
3. Use fixed flags, cap results (`rg -m`, `fd -1`, SQL `LIMIT`, `head` in Python), and keep timeouts short.
4. Only inspect files under the current challenge directory. Do not scan host paths.
5. Treat `socat`, `nc`, `strace`, and `wget` as high risk. Use them only for an explicit authorized target and bounded duration.

# Recommended sequence
- Inventory: `tree -a -L 3 -n`; `fdfind --hidden --no-ignore --type f .`
- Content search: `rg -uuu -n -m 200 <pattern> <dir>`
- JSON/YAML: pipe only the target file through `jq`/`yq`/`dasel`; use `mlr` or `qsv` for CSV.
- SQLite: `sqlite3 -readonly -json <db> '<SELECT ... LIMIT 100>'`
- Text: `bat --plain --paging=never --color=never --line-range <a>:<b> <file>`
- Hexadecimal: `hexyl -n 512 <file>` or `xxd -l 512 <file>`
- Archive listing: `bsdtar -tf <archive>` before extraction; extract only into the challenge directory.
- System tracing: `strace -f -tt -T -s 160 -e trace=file,network -o <log> <bounded target>`

# Guardrails
- `rg` and `fd` honor ignore files by default; use `-uuu` / `--hidden --no-ignore` only for full challenge scans.
- `fzf` is non-interactive in this environment; use `--filter`, never wait for a terminal UI.
- `rga` may skip formats whose adapter is unavailable; fall back to `strings`, `file`, or Python libraries.
- `scc` is the bundled replacement for `tokei`; `sponge` is the bundled moreutils helper.
- BusyBox is the fallback for missing GNU utilities: `busybox <applet> ...`.

# Output facts
Record the exact command class, path scope, result count, and evidence path. Do not infer a flag from filenames alone.
