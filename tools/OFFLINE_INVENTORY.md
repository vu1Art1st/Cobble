# Cobble 离线工具清单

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

Python 额外包：

- `pycryptodome 4.1.0`
- `gmpy2 2.3.2`
- `scapy 2.8.0`
- `beautifulsoup4 4.15.0`
- `r2pipe 2.1.0`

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