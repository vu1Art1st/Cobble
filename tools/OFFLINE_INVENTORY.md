# Cobble 离线工具清单

一键重建或修复全部离线工具：

```bash
./tools-install.sh
```

详细参数、国内镜像和离线缓存说明见 [`INSTALL.md`](INSTALL.md)。

目标主机：`xue@10.28.0.132`  
安装目录：`/home/xue/Cobble`  
运行方式：正式比赛无需联网、无需 apt/pip/go 在线安装；Python、Go、工具链和 Go 依赖都在 Cobble 目录内。

## 快速使用

```bash
cd ~/Cobble
source tools/env.sh
tools/bin/cobble-toolcheck

tools/bin/python --version
tools/bin/go version
tools/bin/go test ./...
tools/bin/go build -o bin/cobble ./cmd/cobble
./bin/cobble -h
```

## 可重定位运行时

| 运行时 | 版本 | 便携路径 |
| --- | --- | --- |
| Python | 3.12.15 standalone | `tools/python` |
| Go | 1.26.10 | `tools/go` |
| Cobble binary | prebuilt static | `bin/cobble` |
| Go 依赖 | vendored | `vendor/` |
| Ghidra | 12.2 PUBLIC 20261016 | `tools/opt/ghidra_12.2_PUBLIC` |
| Temurin JDK | 25.0.5+8 LTS | `tools/opt/jdk-25.0.5+8` |
| radare2 / rabin2 | 6.2.4 | `tools/opt/radare2-root/usr/bin` |
| UPX | 5.2.1 | `tools/opt/upx/upx` |
| 7-Zip | 26.05 | `tools/opt/7zip/7zz` |
| TShark / capinfos | 3.6.2 | `tools/rootfs/usr/bin` |
| binwalk | 2.3.3 | `tools/rootfs/usr/bin/binwalk` |
| ExifTool | 12.40 | `tools/rootfs/usr/bin/exiftool` |
| ZBar | 0.23.92 | `tools/rootfs/usr/bin/zbarimg` |

### Python 3.12 离线库

直接依赖定义在 [`python-requirements.txt`](python-requirements.txt)，完整精确锁在
[`python-freeze.txt`](python-freeze.txt)。安装后的 `tools/python` 约 1.7 GB，
正式比赛运行时不需要联网或执行 pip。

| 分类 | 主要直接依赖 |
| --- | --- |
| 基础 / Web | `beautifulsoup4 4.15.0`、`soupsieve 3.0.4`、`requests 2.34.2`、`lxml 6.1.3`、`httpx 0.28.1`、`aiohttp 3.14.5`、`PyJWT 2.15.1`、`websocket-client 1.9.2`、`websockets 17.3`、`html5lib 1.1`、`tldextract 5.4.0`、`dnspython 2.9.0` |
| PWN / REV | `scapy 2.8.0`、`r2pipe 2.1.0`、`pwntools 4.15.0`、`z3-solver 4.15.4.0`、`pyelftools 0.33`、`capstone 5.0.9`、`unicorn 2.1.2`、`ropper 1.13.13`、`ROPGadget 7.7`、`lief 1.0.0`、`keystone-engine 0.9.2`、`qiling 1.4.6`、`frida 17.24.3`、`androguard 4.1.4`、`pefile 2024.8.26`、`bitstring 5.0.0`、`construct 2.10.70` |
| Crypto | `pycryptodome 4.1.0`、`gmpy2 2.3.2`、`cryptography 50.0.2`、`sympy 1.14.0`、`numpy 2.5.4`、`scipy 1.18.1`、`ecdsa 0.19.2`、`primefac 2.0.12`、`xortool 1.1.0`、`fpylll 0.6.4`、`cypari2 2.2.4` |
| Forensics / Stego / OCR | `Pillow 13.0.0`、`ddddocr 1.6.1`、`opencv-python-headless 5.0.0.93`、`matplotlib 3.11.2`、`imageio 2.38.1`、`ExifRead 3.5.1`、`piexif 1.1.3`、`pypdf 6.21.2`、`PyMuPDF 2.0`、`python-magic 0.4.27`、`yara-python 4.5.4`、`pytsk3 20260715`、`oletools 0.60.2`、`qrcode 8.2`、`pyzbar 0.1.9` |
| Python 字节码 | `xdis 6.1.8`、`uncompyle6 3.9.3`、`decompyle3 3.9.3` |

`ddddocr 1.6.1` 自带 ONNX 模型，支持普通验证码识别、目标检测和滑块匹配；运行时通过
`tools/python` 加载，不需要联网下载模型。

当前明确不纳入基础镜像的能力：

| 能力 | 未安装包 | 说明 |
| --- | --- | --- |
| 音频隐写 / 音频分析 | `librosa`、`numba`、`llvmlite`、`soundfile`、`pydub`、`mutagen` | 会额外引入约 200 MB 级依赖和 Numba JIT 内存峰值 |
| 内存取证 | `volatility3` | 磁盘占用小，但处理大内存镜像时运行内存不可控 |
| 符号执行 | `angr`、`claripy` | 依赖树大，且最新版对 `z3-solver` 版本有独立约束 |

保留 `pytsk3` 用于磁盘镜像取证，保留 `z3-solver` 用于约束求解，但它们不等同于
`volatility3` 或 `angr`。

#### 兼容性决策

- `capstone` 固定为 `5.0.9`，避免解析到预发布版本。
- `Qiling 1.4.6` 本体及核心依赖可用；未安装 `python-fx`，因为它强制
  `Pillow<11`，且只服务于 Qiling 的交互界面/示例。`pip check` 会提示该声明依赖
  缺失，但这不影响当前核心运行路径。
- `pyzbar` 通过 `tools/rootfs/usr/lib/x86_64-linux-gnu/libzbar.so` 符号链接定位
  可重定位的 `libzbar`。
- `ropper -> filebytes`、`xortool -> docopt`、`oletools -> pcodedmp` 的小型源码
  依赖已在构建期完成 wheel 构建和安装。

#### 重建与验证

仅在构建/更新离线包时执行：

```bash
source tools/env.sh
tools/install_python_packages.sh
tools/bin/cobble-toolcheck
```

`install_python_packages.sh` 需要联网；正式运行和 `cobble-toolcheck` 不需要联网。

### 静态 Linux CLI 工具包

位置：`tools/opt/static-cli/bin`（约 163 MB），BusyBox applet 链接位于
`tools/opt/static-cli/applets`。详细用法、来源和限制见
[`STATIC_CLI.md`](STATIC_CLI.md)，完整 SHA-256 清单见
[`static-cli.manifest.tsv`](static-cli.manifest.tsv)。

| 分类 | 工具 |
| --- | --- |
| 搜索 | `rg`、`fd`/`fdfind`、BusyBox `find/grep/xargs` |
| 结构化数据 | `jq`、`yq`、`dasel`、`mlr`、`qsv` |
| 文件与二进制 | `tree`、`bat`/`batcat`、`hexyl`、`file`、`strings`、`xxd` |
| 数据库 | `sqlite3` |
| 归档压缩 | `bsdtar`、`zstd`、`xz`、BusyBox `bzip2/cpio/tar` |
| 运行时排查 | `ps`、`free`、`top`、`pstree`、`lsof`、`strace` |
| 网络 | BusyBox `nc`、`socat`、`wget` |
| 辅助 | `fzf --filter`、`pv`、`sponge`、`rga`、`scc` |

所有随包二进制均为静态链接。`tokei` 用静态 `scc` 替代；`moreutils` 仅包含静态
`sponge`；`qsvdp` 因体积达 107 MB 未纳入。`tools/env.sh` 和 `python_script` 会自动
把静态工具目录放在 `PATH` 前部。

## 打包与部署

在任意位置打包：

```bash
tar -cf Cobble_offline.tar Cobble
# 或压缩：
tar -czf Cobble_offline.tar.gz Cobble
```

比赛服务器解压：

```bash
tar -xf Cobble_offline.tar
cd Cobble
source tools/env.sh
tools/bin/cobble-toolcheck
```

已验证：将 Cobble 打成 tar 后，解压到 `/tmp/cobble-relocate-test/Cobble`，在无代理、`GOPROXY=off` 条件下通过 Python import、Go 测试和完整 toolcheck。

## 官方下载校验

```text
2c2cd776db3c1f6a097ba418922378ac3649cadd5e844a6f5f088ae628a7be67  ghidra_12.2_PUBLIC_20261016.zip
68982529869257d0ee6b824ec5aa270ff8b118bb438670da0b97ebdab178d7fb  OpenJDK25U-jdk_x64_linux_hotspot_25.0.5_8.tar.gz
6d7521138fd33afddc1ccd08abb007d9a2829e38117c2576f9efdc0ec73ce772  cpython-3.12.15+20261021-x86_64-unknown-linux-gnu-install_only_stripped.tar.gz
ccfe7ae822d2c2f41f4fe7c956199967a4dac22d0ee0d2b2bfdb440aab3b20c5  go1.26.10.linux-amd64.tar.gz
7019eedc0e0e87d1f53d6b8f5fc62b898567679c5efdce7fbfc557c9e7655e90  radare2_6.2.4_amd64.deb
402162aad30af47e60dbd767fb2e64ca394ace9727ba1f40283641f1d1b91657  upx-5.2.1-amd64_linux.tar.xz
22cf82fcc6eb7474f1d5bb4f02c0f8ebd573a718089d6833dc30f8350a3b232e  7z2605-linux-x64.tar.xz
```

## Ghidra 说明

Ghidra 12.2 官方要求 JDK 25。JDK 25 的虚拟地址空间需求高于旧 JDK，`ulimit -v 700MB` 会导致 JVM 无法启动；包装脚本采用：

- `RLIMIT_AS`：1.5 GB 虚拟地址空间
- `-Xmx384m/512m/640m` 按输入文件大小分档
- `-XX:+UseSerialGC`
- `-XX:CompressedClassSpaceSize=64m`
- `-XX:MaxMetaspaceSize=128m`
- 单实例 flock 与临时项目自动清理

这是为兼容 Ghidra 12.2 + JDK 25 的必要调整；物理内存仍由 `-Xmx` 和单实例策略限制。
