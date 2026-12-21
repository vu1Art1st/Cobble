# Windows 宿主机 Android 模拟器 + Linux/Cobble Frida 连接配置指南

> 状态：**配置指南（基于 `phase6_frida.go` 实际行为整理；真实 Windows/模拟器环境尚未在本仓库实测）**  
> 适用：Cobble core 运行在 Kali/Linux（含 WSL2/VM），Android 模拟器运行在 Windows 宿主机；通过 core 的 `frida_*` 工具做受治理的 Frida 会话。  
> 安全：ADB 等价于设备高权限调试接口，**只允许在受信主机/局域网暴露**，不要映射到公网；优先在 Windows 防火墙中只放行 Kali 的 IP。

## 1. 结论先看

- **可以连接**：Frida 不需要运行在 Windows 上。模拟器里的 `frida-server` 负责设备侧；Cobble 所在的 Linux 运行 `adb` + `frida`/`frida-ps`，通过 ADB 把 `127.0.0.1:27042` forward 到模拟器即可。
- **推荐拓扑**：Windows 上把模拟器的 ADB 端口（Android Studio AVD 默认 `5555`）用 `netsh portproxy` 暴露给 Kali；Kali 用 **本机 adb** `adb connect <Windows-IP>:5555`；之后 core 的 `adb forward tcp:27042 tcp:27042` 与 `frida -H 127.0.0.1:27042` 全部走 Linux 本机回环，默认 `COBBLE_FRIDA_HOST=127.0.0.1` 即可。
- **前提**：模拟器/镜像可 root（`adb root` 或带 `su`；Google Play 镜像通常不可 root，需改用 Google APIs/userdebug 或可 root 的厂商模拟器）；`frida-server` 的 Android ABI 与模拟器一致、版本尽量与 Linux `frida` CLI 一致。
- **不推荐**：让 Kali 的 `adb` 直连 Windows 的 ADB server（`ANDROID_ADB_SERVER_ADDRESS`）——core 会清洗子进程环境，该变量默认不会传入 Frida 子进程，且 `adb forward` 会建在 Windows 侧；若必须这样做见 §8。

## 2. 组件与端口

| 位置 | 组件 | 作用 | 默认端口 |
|---|---|---|---|
| Windows 宿主机 | Android 模拟器（AVD/MuMu/BlueStacks/LDPlayer/Genymotion 等） | 运行被测 App | ADB：AVD 常见 `5555`；厂商模拟器不同（见 §3） |
| Windows 宿主机 | `netsh portproxy` + 防火墙 | 把模拟器 ADB 暴露给 Kali | 透传模拟器 ADB 端口（如 `5555`） |
| Kali/Linux（Cobble） | `adb` | 连接设备、push、forward、`su -c` 启动 frida-server | 本机 `27042`（forward） |
| Kali/Linux（Cobble） | `frida` / `frida-ps` CLI | 会话/进程/模板/Java smoke | 连接 `127.0.0.1:27042` |
| Android 模拟器内 | `frida-server`（ELF，由 core push） | 设备侧 Frida 服务端 | 监听设备内 `127.0.0.1:27042` |
| Windows 宿主机 | 不需要安装 `frida`/`frida-tools`（推荐拓扑下） | — | — |

## 3. Windows 侧：找到模拟器 ADB 端口并暴露给 Kali

### 3.1 找到端口

在 Windows 的终端（有 adb 的目录）执行：

```powershell
adb devices -l
netstat -ano | findstr LISTENING | findstr 5555
```

- Android Studio AVD：通常 `emulator-5554`，ADB 端口 `5555`（第二个实例 `5557`…）。
- 厂商模拟器端口不同（示例：MuMu 常见 `16384` 或 `7555`；BlueStacks 常见 `5555`/`5565`；LDPlayer 常见 `5555`/`5557`；以你机器 `adb devices`/`netstat`/厂商设置里的 ADB 端口为准）。
- 若 `adb connect 127.0.0.1:<port>` 在 Windows 上能连上，说明端口正确；记下 `<EMU_ADB_PORT>`。

### 3.2 端口转发（模拟器只监听 127.0.0.1 时必需）

管理员 PowerShell / cmd：

```powershell
# <EMU_ADB_PORT> 替换为实际端口（AVD 默认 5555）
netsh interface portproxy add v4tov4 listenaddress=0.0.0.0 listenport=<EMU_ADB_PORT> connectaddress=127.0.0.1 connectport=<EMU_ADB_PORT>
# 防火墙只放行 Kali 的 IP（更安全；若临时测试可先放行 5555，测完删除规则）
netsh advfirewall firewall add rule name="Cobble ADB <EMU_ADB_PORT>" dir=in action=allow protocol=TCP localport=<EMU_ADB_PORT> remoteip=<KALI_IP>
```

- 如果模拟器已经监听 `0.0.0.0:<port>`，可省略 portproxy，只加防火墙规则。
- 删除临时规则：

```powershell
netsh interface portproxy delete v4tov4 listenaddress=0.0.0.0 listenport=<EMU_ADB_PORT>
netsh advfirewall firewall delete rule name="Cobble ADB <EMU_ADB_PORT>"
```

### 3.3 Kali 到 Windows 的 IP

| Kali 运行方式 | Windows 宿主机可达地址 |
|---|---|
| 桥接/同局域网 | Windows 的局域网 IP（`ipconfig` 查看，如 `192.168.1.20`） |
| VirtualBox NAT | 常见 `10.0.2.2` |
| VMware NAT | 常见网关（`ip route` 的 default via，如 `192.168.x.1`） |
| WSL2 | 默认 NAT：`ip route show default` 的网关（Windows 主机侧）；Windows 11 mirrored 网络可用 `127.0.0.1`；以实际 `nc -vz` 为准 |

在 Kali 验证端口可达：

```bash
nc -vz <WIN_IP> <EMU_ADB_PORT>
```

## 4. Kali/Cobble 侧：安装与连接

### 4.1 安装工具（离线/系统环境按现有 Cobble 工具链约定）

```bash
# 例：Debian/Kali 的 adb；若团队有固定版本，请用 COBBLE_ADB_BIN 指向它
command -v adb || sudo apt-get install -y adb
# frida-tools 提供 frida 与 frida-ps；建议用 pipx 隔离（不要污染系统 Python）
command -v frida || pipx install frida-tools
frida --version
frida-ps --version
```

> Cobble 的 `frida_start` 依赖 Linux 侧 `adb`、`frida`、`frida-ps` 三个可执行文件；缺失会明确报 `dependency missing`。可用 `COBBLE_ADB_BIN` / `COBBLE_FRIDA_BIN` / `COBBLE_FRIDA_PS_BIN` 指向绝对路径（尤其 systemd/非交互启动时 PATH 不同）。

### 4.2 连接模拟器并验证 root/ABI

```bash
adb connect <WIN_IP>:<EMU_ADB_PORT>
adb devices -l
# 记下 serial（TCP 连接通常形如 192.168.1.20:5555；多设备时后续每个 frida 工具都传 serial）
adb -s <SERIAL> shell getprop ro.product.cpu.abi
adb -s <SERIAL> shell id
adb -s <SERIAL> root            # 可 root 镜像；Google Play 镜像通常不允许
adb -s <SERIAL> wait-for-device
adb -s <SERIAL> shell su -c id   # core 的 frida_start 用 su -c 启动 frida-server；应返回 uid=0
```

- 若显示 `unauthorized`：在模拟器屏幕/弹窗里允许 USB 调试/RSA 授权，再 `adb disconnect && adb connect`。
- 若显示 `offline`：`adb disconnect <WIN_IP>:<PORT>` 后重连；必要时在 Kali `adb kill-server` 再 `adb start-server`。
- 若 `su -c id` 失败：当前镜像不可 root 或没有 `su`。换 Google APIs/userdebug 镜像，或用带 root 开关的厂商模拟器；或按 §7 的“手动启动 frida-server”兜底（`frida_start` 会因 `su`/root 检查失败）。

### 4.3 准备匹配的 frida-server

1. 在 Linux 查看 ABI 对应关系：

| `ro.product.cpu.abi` | frida-server 资产名（官方 release，示例） |
|---|---|
| `x86_64` | `frida-server-<ver>-android-x86_64` |
| `arm64-v8a` | `frida-server-<ver>-android-arm64` |
| `armeabi-v7a` / `armeabi` | `frida-server-<ver>-android-arm` |

2. 从 Frida 官方 release 下载与 Linux `frida --version` 一致的 `frida-server`；**不要提交进仓库/发布包**，放到本机私有路径（如 `~/tools/frida-server-<ver>-android-x86_64`）。
3. 设置 `COBBLE_FRIDA_SERVER=<绝对路径>`（或 `COBBLE_FRIDA_SERVER_BIN`）；`frida_start` 会 push 到设备 `/data/local/tmp/frida-server` 并以 root 启动。
4. 可选：`COBBLE_FRIDA_EXPECTED_VERSION=<ver>` 强制校验设备侧版本，避免 CLI/server 不匹配。

## 5. Cobble 环境变量（`cobble.env` 或启动环境）

```sh
# 推荐：Linux 本机 adb，默认回环地址
COBBLE_ADB_BIN=/usr/bin/adb                 # 可选；默认 PATH 中 adb
COBBLE_FRIDA_BIN=/home/kali/.local/bin/frida     # 可选；默认 PATH 中 frida
COBBLE_FRIDA_PS_BIN=/home/kali/.local/bin/frida-ps
COBBLE_FRIDA_HOST=127.0.0.1                 # 默认；不要填 Windows IP（推荐拓扑下）
COBBLE_FRIDA_PORT=27042                     # 默认
COBBLE_FRIDA_SERVER=/home/kali/tools/frida-server-<ver>-android-x86_64
# 可选：模板/锁、超时、输出上限、临时目录
# COBBLE_FRIDA_TEMPLATES_DIR=/absolute/path/to/frida-templates
# COBBLE_FRIDA_TEMPLATES_LOCK=/absolute/path/to/frida-templates.lock.json
# COBBLE_FRIDA_READY_TIMEOUT=500ms
# COBBLE_FRIDA_SMOKE_TIMEOUT=20s
# COBBLE_FRIDA_CMD_TIMEOUT=15s
# COBBLE_FRIDA_STOP_GRACE=2s
# COBBLE_FRIDA_MAX_OUTPUT=262144
# COBBLE_FRIDA_TMP_DIR=$PWD/var/data/frida
```

- `start.sh` 会加载仓库根 `cobble.env`；也可在启动 workbench 前 `export`。
- 修改后重启 workbench/core；`frida_preflight` 会报告依赖/设备/server 进程状态。
- 模板：默认使用内置 `heartbeat`/`java_smoke`；如使用 `control-plane/config/frida-templates.lock.json` 或自备模板目录，设置 `COBBLE_FRIDA_TEMPLATES_DIR` / `COBBLE_FRIDA_TEMPLATES_LOCK`（lock 校验 sha256）。

## 6. 在 Cobble 中验证（Agent 工具）

以 `command` 或 `solver` 角色进入会话（Frida 工具对 command/solver 开放；写操作按策略可能要求审批），依次：

1. `frida_preflight {serial?: "<SERIAL>"}`：检查 adb/frida/frida-ps、设备状态、frida-server 进程；缺依赖会明确列出。
2. 安装/确认目标 App：`adb -s <SERIAL> install -r <apk>`，或 `device_install {apk_path, serial}`（需审批；APK 必须已在会话 workspace）。`frida_start` 会 `pm list packages` 检查包已安装。
3. `frida_start {package_name: "com.example.app", serial: "<SERIAL>"}`：
   - core 会 push/启动 `frida-server`（必要时）、执行 `adb -s <SERIAL> forward tcp:27042 tcp:27042`、用 `frida-ps -H 127.0.0.1:27042` 探测就绪；
   - `spawn: true` 会被明确拒绝（`frida_start` 只起 server，不建持久 spawn 会话；用后续 `frida_spawn`）。
4. `frida_ps {serial}`：确认进程可见；`frida_spawn {package_name, serial}` / `frida_attach {package_name, serial}` / `frida_spawn_template {package_name, serial, template_id}` 启动受管会话。
5. `frida_session {session_id}` 查看状态/日志；`frida_java_smoke {package_name, serial, mode: "spawn"|"attach"}` 做 Java smoke（需 `java_smoke` 模板与 `cobble.java_smoke` marker）。
6. `frida_stop {session_id}` 停止；Engine Close/session 清理会回收进程组与日志。

手动排障命令（与 core 行为一致）：

```bash
adb -s <SERIAL> forward tcp:27042 tcp:27042
frida-ps -H 127.0.0.1:27042 -a -j -e
frida -H 127.0.0.1:27042 -q -t 5 -p <PID> -e 'send("ok")'  # 可选探活
```

## 7. 兜底：`su` 不可用但 `adb root` 可用

部分 AVD 镜像 `adb root` 可把 adbd 提权，但没有 `su` 二进制，导致 `frida_start` 的 `su -c` 启动失败。此时手动启动 `frida-server`，再让 core 的 `frida_ps`/`frida_spawn`/`frida_attach` 通过已建立的 forward 连接：

```bash
adb -s <SERIAL> root
adb -s <SERIAL> wait-for-device
adb -s <SERIAL> push /home/kali/tools/frida-server-<ver>-android-x86_64 /data/local/tmp/frida-server
adb -s <SERIAL> shell "chmod 755 /data/local/tmp/frida-server; nohup /data/local/tmp/frida-server -l 127.0.0.1:27042 >/dev/null 2>&1 &"
adb -s <SERIAL> forward tcp:27042 tcp:27042
frida-ps -H 127.0.0.1:27042 -a -j -e
```

之后 `frida_preflight` 应看到 root 运行中的 frida-server；`frida_ps`/`frida_spawn`/`frida_attach`/`frida_stop` 可工作（`frida_start` 仍可能因 `su` 失败，不必重复调用）。使用前确认 `frida-server` 进程属主为 root（`adb shell ps -A -o USER,PID,NAME | grep frida`）。

## 8. 备选（不推荐）：远程 ADB server 在 Windows

仅当无法把模拟器 ADB 端口暴露给 Kali 时考虑：

- Windows：`adb -a -P 5037 nodaemon server`（监听 `0.0.0.0:5037`；防火墙只放行 Kali IP）；模拟器仍由 Windows adb 管理。
- Kali：core 的 `shellEnvFor` 会清理环境（只保留 PATH/LANG 等），`ANDROID_ADB_SERVER_ADDRESS`/`ANDROID_ADB_SERVER_PORT` **不会自动传给** adb 子进程；需要把 `COBBLE_ADB_BIN` 指向一个包装脚本，例如：

```sh
#!/bin/sh
export ANDROID_ADB_SERVER_ADDRESS=<WIN_IP>
export ANDROID_ADB_SERVER_PORT=5037
exec /usr/bin/adb "$@"
```

- 此时 `adb forward tcp:27042 tcp:27042` 建在 Windows 侧；需要再在 Windows 把 `27042` 用 portproxy 暴露给 Kali，并设置 `COBBLE_FRIDA_HOST=<WIN_IP>`（`frida-ps`/`frida` 的 `-H` 会连 `<WIN_IP>:27042`）。
- 该方案链路长、排障点多；优先用 §3–§6 的“Linux 本机 adb + TCP 连接模拟器”。

## 9. 常见问题

| 现象 | 原因/处理 |
|---|---|
| `frida_preflight` 报 `dependency missing: adb/frida/frida-ps` | Linux 侧未安装或 PATH 不同；安装并设置 `COBBLE_*_BIN` 绝对路径后重启 core |
| `adb devices` 为空/`offline`/`unauthorized` | 检查 Windows portproxy/防火墙/模拟器端口；Kali `nc -vz`；模拟器内允许调试授权；重连 adb |
| `more than one ADB device is connected; pass serial` | 给每个 frida/device 工具传 `serial`，或 `adb disconnect` 多余设备 |
| `frida_start` 报 `su`/root 失败 | 镜像不可 root 或无 `su`；换镜像/厂商模拟器，或按 §7 手动启动 |
| `frida-ps` 报 server unreachable | `adb forward` 不存在/`frida-server` 未运行/端口不一致；检查 `COBBLE_FRIDA_PORT` 与 forward；确认 server 监听 `127.0.0.1:27042` |
| 版本不匹配/协议错误 | Linux `frida` CLI 与设备 `frida-server` 版本对齐；必要时设 `COBBLE_FRIDA_EXPECTED_VERSION` |
| `frida_java_smoke` marker 缺失/超时 | App 未运行或 Java 层未就绪、模板不匹配；用 `frida_attach` 确认进程；`COBBLE_FRIDA_SMOKE_TIMEOUT` 可调 |
| ABI 不匹配（exec format error） | 按 §4.3 选择对应 `android-x86_64`/`android-arm64`/`android-arm` |
| `spawn=true` 被拒绝 | 设计如此：先 `frida_start`，再用 `frida_spawn` |
| 多开/重启模拟器后连不上 | Windows 端口可能变化；重新 `adb connect`/portproxy；清理旧 `adb forward` |

## 10. 实测后要补的记录（当前仓库状态）

- 本指南是配置步骤，**不是已验证结论**；首次成功后请把以下证据落到 `var/evidence/gates/`（忽略不入库）并更新 `phase-5-final-review.md` / `ADR-0039`：
  - Windows 模拟器型号/镜像、`adb devices -l`、`adb shell getprop ro.product.cpu.abi`、`su -c id`；
  - Linux `frida --version` / `frida-server` 版本与 `adb forward` 结果；
  - `frida_preflight`、`frida_start`、`frida_ps`、`frida_spawn`/`frida_attach`、`frida_java_smoke`、`frida_stop` 的工具结果/截图（脱敏，不含凭据/业务敏感数据）；
  - 若走兜底路径（§7）或远程 ADB server（§8），记录实际使用的 `COBBLE_*` 配置与非默认行为。
