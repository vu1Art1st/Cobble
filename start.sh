#!/usr/bin/env bash
# Cobble one-command launcher.
#
# Typical usage:
#   cp deploy/cobble.env.example cobble.env
#   vi cobble.env
#   ./start.sh check
#   ./start.sh
#
# The script is intentionally self-contained: it loads cobble.env, validates
# the deployment, builds the Go binary when needed, and starts either the
# supervised production mode or a direct debug round.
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
cd "$ROOT_DIR"

ACTION="start"
DAEMON=0
FOREGROUND=0
BUILD_MODE="auto"
ENV_FILE="${COBBLE_ENV_FILE:-$ROOT_DIR/cobble.env}"
TAIL_LINES="${COBBLE_TAIL_LINES:-100}"

# Workbench (control-plane BFF + React/Vite UI).
WORKBENCH_DEV=0          # --dev: serve through the Vite dev server (HMR)
WORKBENCH_CORE=0         # --with-core: also start the Go core
WITH_WORKBENCH=0         # --with-workbench: attach the workbench to start/run/restart
CP_PORT_CLI=""           # --port N
CP_PORT_OVERRIDE=""      # effective control-plane port (CLI beats cobble.env)
FE_PORT="5173"
WORKBENCH_READY_TIMEOUT="20"
CP_CMD=()
FE_CMD=()
CP_URL=""
PAGE_URL=""
# Command-line needles used to confirm a recorded PID still belongs to us.
CORE_NEEDLE=""
CP_NEEDLE="cobble"
FE_NEEDLE="vite"

die() {
  echo "错误: $*" >&2
  exit 1
}

# Resolve workbench knobs from the environment. Called once after argument
# parsing (so a bad value fails fast) and again at the end of prepare_defaults
# (so values set in cobble.env also apply). A CLI --port always wins.
apply_workbench_env() {
  if [ -n "$CP_PORT_CLI" ]; then
    CP_PORT_OVERRIDE="$CP_PORT_CLI"
  else
    CP_PORT_OVERRIDE="${COBBLE_CP_PORT:-}"
  fi
  FE_PORT="${COBBLE_FE_PORT:-5173}"
  WORKBENCH_READY_TIMEOUT="${COBBLE_WORKBENCH_READY_TIMEOUT:-20}"

  # An empty value means "use the control-plane's configured port", which is the
  # normal case; only a non-numeric value is an error.
  case "$CP_PORT_OVERRIDE" in
    '') ;;
    *[!0-9]*) die "COBBLE_CP_PORT 必须是数字: $CP_PORT_OVERRIDE" ;;
  esac
  case "$FE_PORT" in
    '') ;;
    *[!0-9]*) die "COBBLE_FE_PORT 必须是数字: $FE_PORT" ;;
  esac
  case "$WORKBENCH_READY_TIMEOUT" in
    '') ;;
    *[!0-9]*) die "COBBLE_WORKBENCH_READY_TIMEOUT 必须是数字: $WORKBENCH_READY_TIMEOUT" ;;
  esac
}

usage() {
  cat <<'EOF'
Cobble 一键启动脚本

用法:
  ./start.sh [命令] [选项]

命令:
  start, selfheal   构建后启动 self-heal 自治运行（默认，前台）
  run, debug        构建后直接执行一轮 run（调试用，前台）
  workbench, ui     启动工作台：控制面 BFF + 前端页面（默认后台）
  check             校验配置、文件、构建，并检查平台连通性
  build             仅构建 bin/cobble
  status            显示 core 与工作台的进程、心跳、数据库和日志状态
  logs, log         查看 supervisor / agent / 控制面日志（默认 100 行）
  stop              停止由 start、workbench 或 --daemon 启动的进程
  restart           重启由 --daemon 启动的进程

选项:
  -d, --daemon      后台运行，PID 写入 var/data/cobble-supervisor.pid
      --foreground  前台运行（start/run 默认前台；workbench 默认后台）
      --with-workbench
                    在 start/run/restart 时一并拉起工作台
      --dev         工作台前端改用 Vite 开发服务器（默认 :5173，热更新）
      --with-core   workbench 时一并启动 Go core（selfheal run）
      --port N      工作台控制面端口（默认取控制面配置，通常 8765）
  -e, --env FILE    指定环境文件（默认 ./cobble.env）
      --rebuild     强制重新构建
      --no-build    跳过构建检查
  -h, --help        显示帮助

工作台访问:
  页面    http://127.0.0.1:<控制面端口>/   默认由控制面托管 frontend/dist
  页面    http://127.0.0.1:5173/           --dev 时由 Vite 提供，含热更新
  接口    http://127.0.0.1:<控制面端口>/api/v1/
  路由    页面为 hash 路由，如 /#overview、/#tools、/#settings
  说明    core 只写自己的库；工作台页面来自控制面，因此页面可见性不依赖 core

环境变量:
  COBBLE_CP_PORT              控制面端口（等价于 --port）
  COBBLE_FE_PORT              Vite 端口（默认 5173）
  COBBLE_WORKBENCH_READY_TIMEOUT
                              就绪探测上限秒数（默认 20）
  COBBLE_CP_PID_FILE / COBBLE_CP_LOG_FILE
  COBBLE_FE_PID_FILE / COBBLE_FE_LOG_FILE
                              覆盖工作台 PID 与日志路径

配置优先级:
  cobble.env 中的变量会导出到进程环境；未配置的路径使用项目内 var/ 默认值。
EOF
}

while [ "$#" -gt 0 ]; do
  case "$1" in
    start|selfheal)
      ACTION="start"; shift ;;
    run|debug)
      ACTION="run"; shift ;;
    check|build|status|stop|restart)
      ACTION="$1"; shift ;;
    workbench|ui|web)
      ACTION="workbench"; shift ;;
    logs|log)
      ACTION="logs"; shift ;;
    -d|--daemon)
      DAEMON=1; shift ;;
    --foreground)
      DAEMON=0; FOREGROUND=1; shift ;;
    --with-workbench)
      WITH_WORKBENCH=1; shift ;;
    --dev)
      WORKBENCH_DEV=1; shift ;;
    --with-core)
      WORKBENCH_CORE=1; shift ;;
    --port)
      [ "$#" -ge 2 ] || die "$1 需要一个端口号"
      case "$2" in
        ''|*[!0-9]*) die "端口必须是数字: $2" ;;
      esac
      CP_PORT_CLI="$2"; shift 2 ;;
    -e|--env)
      [ "$#" -ge 2 ] || die "$1 需要一个文件路径"
      ENV_FILE="$2"; shift 2 ;;
    --rebuild)
      BUILD_MODE="force"; shift ;;
    --no-build)
      BUILD_MODE="never"; shift ;;
    -h|--help)
      usage; exit 0 ;;
    --)
      shift; break ;;
    *)
      die "未知参数: $1（使用 ./start.sh --help 查看帮助）" ;;
  esac
done

# Reject meaningless combinations early instead of silently ignoring a flag.
if [ "$WORKBENCH_CORE" -eq 1 ] && [ "$ACTION" != "workbench" ]; then
  die "--with-core 只能配合 workbench 使用（start --with-workbench 本身就会启动 core）"
fi
if [ "$WITH_WORKBENCH" -eq 1 ] && [ "$ACTION" != "start" ] && [ "$ACTION" != "run" ] && [ "$ACTION" != "restart" ]; then
  die "--with-workbench 只能配合 start / run / restart 使用"
fi
if [ "$WORKBENCH_DEV" -eq 1 ] && [ "$ACTION" != "workbench" ] && [ "$WITH_WORKBENCH" -eq 0 ]; then
  die "--dev 只能配合 workbench 或 --with-workbench 使用"
fi
if [ -n "$CP_PORT_CLI" ] && [ "$ACTION" != "workbench" ] && [ "$WITH_WORKBENCH" -eq 0 ]; then
  die "--port 只能配合 workbench 或 --with-workbench 使用"
fi
if [ "$ACTION" = "workbench" ] && [ "$FOREGROUND" -eq 1 ] && [ "$WORKBENCH_CORE" -eq 1 ]; then
  die "--foreground 与 --with-core 不能同时使用（两者都要求占用当前终端）"
fi
apply_workbench_env

load_env() {
  [ -f "$ENV_FILE" ] || {
    cat >&2 <<EOF
错误: 未找到环境文件: $ENV_FILE

首次使用请执行:
  cp deploy/cobble.env.example cobble.env
  chmod 600 cobble.env
  vi cobble.env
EOF
    exit 1
  }
  set -a
  # shellcheck disable=SC1090
  . "$ENV_FILE"
  set +a
}

# ADR-0032: the Cobble harness variables win; Cairn-era names still work for
# one release cycle and emit a warning. Fixed pairs only, so no indirect
# parameter expansion (which zsh does not support the same way) is needed.
migrate_legacy_harness_env() {
  for _pair in \
    "COBBLE_MOCK_BASE_URL:CAIRN_MOCK_BASE_URL" \
    "COBBLE_MOCK_API_KEY:CAIRN_MOCK_API_KEY" \
    "COBBLE_STRATA_BASE_URL:CAIRN_STRATA_BASE_URL" \
    "COBBLE_STRATA_API_KEY:CAIRN_STRATA_API_KEY" \
    "COBBLE_PROMPT_STATE_PATH:CAIRN_PROMPT_STATE_PATH"; do
    _new="${_pair%%:*}"
    _old="${_pair##*:}"
    eval "_new_value=\${$_new:-}"
    eval "_old_value=\${$_old:-}"
    if [ -n "$_old_value" ]; then
      if [ -z "$_new_value" ]; then
        eval "export $_new=\"\$_old_value\""
        echo "WARN: 环境变量 $_old 已弃用，请改用 $_new" >&2
      elif [ "$_new_value" != "$_old_value" ]; then
        echo "WARN: $_new 与已弃用的 $_old 同时设置，以 $_new 为准" >&2
      fi
    fi
  done
}

resolve_root_path() {
  # NOTE: "path" is a zsh special parameter bound to PATH; never use it as a
  # local name here or the function loses its executable search path.
  local _rp="$1"
  case "$_rp" in
    /*) ;;
    *) _rp="$ROOT_DIR/$_rp" ;;
  esac
  realpath -m -- "$_rp"
}

resolve_executable_path() {
  local _re="$1"
  case "$_re" in
    */*) resolve_root_path "$_re" ;;
    *) command -v "$_re" 2>/dev/null || printf '%s\n' "$_re" ;;
  esac
}

# Keep configuration relative; convert only at the process boundary.
prepare_defaults() {
  migrate_legacy_harness_env
  export COBBLE_ROOT="$ROOT_DIR"
  export COBBLE_WORKDIR="$(resolve_root_path "${COBBLE_WORKDIR:-var}")"

  BIN="$(resolve_root_path "${COBBLE_BIN:-bin/cobble}")"
  DB="$(resolve_root_path "${COBBLE_DB:-$COBBLE_WORKDIR/data/cobble.db}")"
  STATE="$(resolve_root_path "${COBBLE_STATE:-$COBBLE_WORKDIR/data/state.json}")"
  WORKER="$(resolve_root_path "${COBBLE_WORKER:-worker/main.py}")"
  TOOLS="$(resolve_root_path "${COBBLE_TOOLS_MANIFEST:-tools/manifest.json}")"
  SKILLS="$(resolve_root_path "${COBBLE_SKILLS:-skills/manifest.json}")"
  PID_FILE="$(resolve_root_path "${COBBLE_PID_FILE:-$COBBLE_WORKDIR/data/cobble-supervisor.pid}")"
  LOG_FILE="$(resolve_root_path "${COBBLE_LOG_FILE:-$COBBLE_WORKDIR/data/logs/cobble.log}")"

  # Workbench: the control-plane owns its own data (control-plane/data, resolved
  # from its config file), so only the launcher's PID/log files live under var/.
  CP_DIR="$ROOT_DIR/control-plane"
  FE_DIR="$ROOT_DIR/frontend"
  CP_PID_FILE="$(resolve_root_path "${COBBLE_CP_PID_FILE:-$COBBLE_WORKDIR/data/control-plane.pid}")"
  CP_LOG_FILE="$(resolve_root_path "${COBBLE_CP_LOG_FILE:-$COBBLE_WORKDIR/data/logs/control-plane.log}")"
  FE_PID_FILE="$(resolve_root_path "${COBBLE_FE_PID_FILE:-$COBBLE_WORKDIR/data/frontend.pid}")"
  FE_LOG_FILE="$(resolve_root_path "${COBBLE_FE_LOG_FILE:-$COBBLE_WORKDIR/data/logs/frontend.log}")"
  AGENT_PID_FILE="$(resolve_root_path "${COBBLE_AGENT_PID_FILE:-$COBBLE_WORKDIR/data/agent-core.pid}")"
  AGENT_LOG_FILE="$(resolve_root_path "${COBBLE_AGENT_LOG_FILE:-$COBBLE_WORKDIR/data/logs/agent-core.log}")"
  AGENT_HOST="${COBBLE_AGENT_HOST:-127.0.0.1}"
  AGENT_PORT="${COBBLE_AGENT_PORT:-8766}"
  case "$AGENT_PORT" in
    ''|*[!0-9]*) die "COBBLE_AGENT_PORT 必须是数字: $AGENT_PORT" ;;
  esac
  AGENT_ADDR="${COBBLE_AGENT_ADDR:-$AGENT_HOST:$AGENT_PORT}"
  export COBBLE_AGENT_ADDR="$AGENT_ADDR"
  export COBBLE_AGENT_CORE_URL="${COBBLE_AGENT_CORE_URL:-http://$AGENT_ADDR}"

  export COBBLE_BIN="$BIN"
  CORE_NEEDLE="$BIN"
  AGENT_NEEDLE="$BIN"
  export COBBLE_DB="$DB"
  export COBBLE_STATE="$STATE"
  export COBBLE_WORKER="$WORKER"
  export COBBLE_TOOLS_MANIFEST="$TOOLS"
  export COBBLE_SKILLS="$SKILLS"
  export COBBLE_PID_FILE="$PID_FILE"
  export COBBLE_LOG_FILE="$LOG_FILE"
  export COBBLE_CP_PID_FILE="$CP_PID_FILE"
  export COBBLE_CP_LOG_FILE="$CP_LOG_FILE"
  export COBBLE_FE_PID_FILE="$FE_PID_FILE"
  export COBBLE_FE_LOG_FILE="$FE_LOG_FILE"
  export COBBLE_AGENT_PID_FILE="$AGENT_PID_FILE"
  export COBBLE_AGENT_LOG_FILE="$AGENT_LOG_FILE"
  export COBBLE_COOKIE_PATH="$(resolve_root_path "${COBBLE_COOKIE_PATH:-$COBBLE_WORKDIR/data/cookies.json}")"
  export COBBLE_MODEL_AUDIT_PATH="$(resolve_root_path "${COBBLE_MODEL_AUDIT_PATH:-$COBBLE_WORKDIR/data/model-calls/model-calls.jsonl}")"
  export COBBLE_SELFHEAL_LOG_DIR="$(resolve_root_path "${COBBLE_SELFHEAL_LOG_DIR:-$COBBLE_WORKDIR/data/selfheal}")"
  export COBBLE_MODEL_BASE_URL="${COBBLE_MODEL_BASE_URL:-https://api.deepseek.com}"
  export COBBLE_MODEL="${COBBLE_MODEL:-deepseek-v4.1-flash}"
  export COBBLE_MODEL_FORMAT="${COBBLE_MODEL_FORMAT:-openai}"

  if [ -z "${COBBLE_PYTHON:-}" ]; then
    if [ -x "$ROOT_DIR/tools/bin/python" ]; then
      export COBBLE_PYTHON="$ROOT_DIR/tools/bin/python"
    elif [ -x "$ROOT_DIR/tools/bin/python3" ]; then
      export COBBLE_PYTHON="$ROOT_DIR/tools/bin/python3"
    elif command -v python3 >/dev/null 2>&1; then
      export COBBLE_PYTHON="$(command -v python3)"
    else
      die "找不到 Python 解释器，请设置 COBBLE_PYTHON"
    fi
  fi
  export COBBLE_PYTHON="$(resolve_executable_path "$COBBLE_PYTHON")"
  PY="$COBBLE_PYTHON"

  if [ -z "${COBBLE_GO:-}" ]; then
    if [ -x "$ROOT_DIR/tools/bin/go" ]; then
      export COBBLE_GO="$ROOT_DIR/tools/bin/go"
    elif command -v go >/dev/null 2>&1; then
      export COBBLE_GO="$(command -v go)"
    fi
  fi
  if [ -n "${COBBLE_GO:-}" ]; then
    export COBBLE_GO="$(resolve_executable_path "$COBBLE_GO")"
  fi

  # cobble.env may set the workbench knobs; a CLI --port still wins.
  apply_workbench_env
}

required_files() {
  local missing=0
  # NOTE: loop variable must not be "path" (zsh binds it to PATH).
  for _rf in "$WORKER" "$TOOLS" "$SKILLS"; do
    if [ ! -f "$_rf" ]; then
      echo "缺少文件: $_rf" >&2
      missing=1
    fi
  done
  if [ ! -x "$PY" ]; then
    echo "Python 不可执行: $PY" >&2
    missing=1
  fi
  [ "$missing" -eq 0 ] || exit 1
}

validate_env() {
  local missing=()
  local var
  for var in COBBLE_PLATFORM_URL COBBLE_UID COBBLE_PASSWORD COBBLE_MODEL_API_KEY; do
    # zsh has no ${!var} indirection; eval works in both shells.
    eval "_bv=\${$var-}"
    if [ -z "$_bv" ]; then
      missing+=("$var")
    fi
  done
  if [ "${#missing[@]}" -gt 0 ]; then
    echo "缺少必填环境变量: ${missing[*]}" >&2
    echo "请检查 $ENV_FILE" >&2
    exit 1
  fi
}

prepare_dirs() {
  mkdir -p \
    "$(dirname "$DB")" \
    "$(dirname "$STATE")" \
    "$(dirname "$PID_FILE")" \
    "$(dirname "$LOG_FILE")" \
    "$(dirname "$COBBLE_COOKIE_PATH")" \
    "$(dirname "$COBBLE_MODEL_AUDIT_PATH")" \
    "$COBBLE_SELFHEAL_LOG_DIR"
}

build_binary() {
  if [ "$BUILD_MODE" = "never" ]; then
    [ -x "$BIN" ] || die "--no-build 已指定，但二进制不存在或不可执行: $BIN"
    return 0
  fi

  local need_build=0
  if [ ! -x "$BIN" ]; then
    need_build=1
  elif [ "$BUILD_MODE" = "force" ]; then
    need_build=1
  elif [ -n "$(find "$ROOT_DIR/cmd" "$ROOT_DIR/internal" "$ROOT_DIR/go.mod" "$ROOT_DIR/go.sum" \
      -type f -newer "$BIN" -print -quit 2>/dev/null || true)" ]; then
    need_build=1
  fi

  [ "$need_build" -eq 1 ] || return 0
  [ -n "${COBBLE_GO:-}" ] || die "找不到 Go 工具链，请设置 COBBLE_GO"
  command -v "$COBBLE_GO" >/dev/null 2>&1 || [ -x "$COBBLE_GO" ] || die "Go 不可执行: $COBBLE_GO"

  echo "构建 $BIN"
  mkdir -p "$(dirname "$BIN")"
  "$COBBLE_GO" build -trimpath -ldflags="-s -w" -o "$BIN" ./cmd/cobble
}

bin_args() {
  BIN_ARGS=(
    -db "$DB"
    -state "$STATE"
    -worker "$WORKER"
    -tools "$TOOLS"
    -skills "$SKILLS"
    -python "$PY"
  )
}

# ---------------------------------------------------------------------------
# Workbench (后端 control-plane BFF + 前端 React/Vite 页面)
#
# The page itself is served by the control-plane from frontend/dist, so a
# production-style bring-up needs one long-running process; --dev adds the Vite
# dev server for hot reload. Neither depends on the Go core being up, which is
# why `workbench` alone does not require platform credentials.
# ---------------------------------------------------------------------------

prepare_workbench_dirs() {
  mkdir -p \
    "$(dirname "$CP_PID_FILE")" \
    "$(dirname "$CP_LOG_FILE")" \
    "$(dirname "$FE_PID_FILE")" \
    "$(dirname "$FE_LOG_FILE")" \
    "$(dirname "$AGENT_PID_FILE")" \
    "$(dirname "$AGENT_LOG_FILE")"
}

# Start the native Cobble core agent API (norma runtime + ToolBroker + SSE).
# The control-plane proxies /api/v1/agent/** to this local process; core is the
# only writer of agent/session/turn/tool/evidence facts (ADR-0034).
start_agent_core() {
  if [ ! -x "$BIN" ]; then
    if [ "$BUILD_MODE" = "never" ]; then
      echo "警告: 未找到核心二进制 $BIN，跳过启动核心 Agent API（先运行 ./start.sh build）" >&2
      return 0
    fi
    build_binary || return 1
  fi
  if proc_alive_file "$AGENT_PID_FILE" "$AGENT_NEEDLE"; then
    echo "核心 Agent API 已在运行 (PID=$(pid_value_of "$AGENT_PID_FILE"))，跳过"
    return 0
  fi
  mkdir -p "$(dirname "$AGENT_PID_FILE")" "$(dirname "$AGENT_LOG_FILE")"
  start_detached "核心 Agent API" "$AGENT_PID_FILE" "$AGENT_LOG_FILE" "$ROOT_DIR" "$AGENT_NEEDLE" \
    "$BIN" -db "$DB" serve -addr "$AGENT_ADDR" || return 1
  if wait_http "$COBBLE_AGENT_CORE_URL/api/v1/agent/health"; then
    echo "核心 Agent API 就绪: $COBBLE_AGENT_CORE_URL/api/v1/agent/health"
  else
    echo "核心 Agent API 未在 ${WORKBENCH_READY_TIMEOUT}s 内就绪" >&2
    show_tail "$AGENT_LOG_FILE"
    return 1
  fi
}

build_frontend() {
  command -v pnpm >/dev/null 2>&1 \
    || die "找不到 pnpm，无法构建前端（先在 frontend/ 执行 pnpm install 与 pnpm run build）"
  [ -d "$FE_DIR/node_modules" ] \
    || die "缺少前端依赖 $FE_DIR/node_modules（先在 frontend/ 执行 pnpm install）"
  echo "构建前端产物 $FE_DIR/dist"
  ( cd "$FE_DIR" && pnpm run build ) || die "前端构建失败，未产出 $FE_DIR/dist"
}

# The venv console script pins its interpreter through its shebang, and the
# control-plane resolves config/ relative to its own package, so both are safe
# from any working directory.
resolve_workbench_commands() {
  CP_CMD=()
  if [ -x "$CP_DIR/.venv/bin/cobble-api" ]; then
    CP_CMD=("$CP_DIR/.venv/bin/cobble-api")
  elif [ -x "$CP_DIR/.venv/bin/python" ]; then
    CP_CMD=("$CP_DIR/.venv/bin/python" "-m" "cobble.main")
  elif command -v uv >/dev/null 2>&1; then
    # `uv run` stays in front of the real server; stop_pidfile signals the whole
    # process group so the server cannot outlive its wrapper.
    CP_CMD=("uv" "run" "--locked" "--no-dev" "cobble-api")
  else
    die "找不到控制面运行环境：需要 control-plane/.venv（跑 scripts/run_full_workbench.sh 或 uv sync），或安装 uv"
  fi

  FE_CMD=()
  if [ "$WORKBENCH_DEV" -eq 1 ]; then
    [ -f "$FE_DIR/node_modules/vite/bin/vite.js" ] \
      || die "缺少前端依赖 $FE_DIR/node_modules（先在 frontend/ 执行 pnpm install）"
    command -v node >/dev/null 2>&1 || die "找不到 node，无法运行 Vite 开发服务器"
    # Invoke the Vite entry point with node directly: node_modules/.bin/vite is a
    # shim, and this keeps the tracked PID equal to the server process.
    FE_CMD=("node" "$FE_DIR/node_modules/vite/bin/vite.js" \
      "--host" "127.0.0.1" "--port" "$FE_PORT" "--strictPort")
  fi
}

# Ask the control-plane for its own host/port so the printed URL cannot drift
# from control-plane/config/app.yaml. Falls back to the documented default.
control_plane_url() {
  local _reported=""
  if [ -x "$CP_DIR/.venv/bin/python" ]; then
    _reported="$(
      cd "$CP_DIR" && "$CP_DIR/.venv/bin/python" -c \
        'from cobble.settings import SettingsStore; s = SettingsStore.load().get_server(); print(f"http://{s.host}:{s.port}")' \
        2>/dev/null || true
    )"
  fi
  if [ -n "$_reported" ]; then
    printf '%s\n' "$_reported"
  else
    printf 'http://127.0.0.1:%s\n' "${CP_PORT_OVERRIDE:-8765}"
  fi
}

# If the recorded control-plane is still ours, its environment carries the port
# override the launcher exported, so `status` can report the port actually in
# use instead of the configured default.
running_control_plane_port() {
  local _rpid="" _rport=""
  _rpid="$(pid_value_of "$CP_PID_FILE" || true)"
  [ -n "$_rpid" ] || return 1
  kill -0 "$_rpid" 2>/dev/null || return 1
  proc_matches "$_rpid" "$CP_NEEDLE" || return 1
  [ -r "/proc/$_rpid/environ" ] || return 1
  _rport="$(tr '\0' '\n' < "/proc/$_rpid/environ" 2>/dev/null \
    | sed -n -e 's/^COBBLE_SERVER_PORT=//p' -e 's/^CAIRNRE_SERVER_PORT=//p' \
    | head -n 1)"
  [ -n "$_rport" ] || return 1
  printf '%s\n' "$_rport"
}

# wait_http <url> — probe until the endpoint answers. Returns 0 when curl is
# unavailable, so a missing probe tool can never block a start.
wait_http() {
  local _url="$1" _i=0
  command -v curl >/dev/null 2>&1 || return 0
  while [ "$_i" -lt "$WORKBENCH_READY_TIMEOUT" ]; do
    if curl -fsS -o /dev/null -m 2 "$_url" 2>/dev/null; then
      return 0
    fi
    _i=$((_i + 1))
    sleep 1
  done
  return 1
}

show_tail() {
  local _tf="$1"
  [ -f "$_tf" ] || return 0
  echo "----- $_tf (最后 20 行) -----" >&2
  tail -n 20 "$_tf" >&2 2>/dev/null || true
}

# wait_log_line <文件> <起始偏移> <子串> — wait until the bytes appended after the
# offset contain the substring. A child that fails to bind never writes uvicorn's
# "running" line, so this tells our own server apart from whoever already held the
# port (that process's line sits before the offset).
wait_log_line() {
  local _lf="$1" _loff="$2" _lneedle="$3" _li=0 _lsaw=""
  while [ "$_li" -lt "$WORKBENCH_READY_TIMEOUT" ]; do
    if [ -f "$_lf" ]; then
      _lsaw="$(tail -c "+$((_loff + 1))" "$_lf" 2>/dev/null || true)"
      case "$_lsaw" in
        *"$_lneedle"*) return 0 ;;
      esac
    fi
    _li=$((_li + 1))
    sleep 1
  done
  return 1
}

# start_detached <名称> <PID 文件> <日志文件> <工作目录> <身份匹配串> <命令...>
start_detached() {
  local _name="$1" _dpf="$2" _dlf="$3" _dwd="$4" _dneedle="$5"
  shift 5
  if proc_alive_file "$_dpf" "$_dneedle"; then
    echo "$_name 已在运行 (PID=$(pid_value_of "$_dpf"))，跳过"
    return 0
  fi
  mkdir -p "$(dirname "$_dpf")" "$(dirname "$_dlf")"
  rm -f "$_dpf"
  # setsid puts the child in its own process group so `stop` can signal the whole
  # tree (Vite/esbuild children). The subshell is exec'd, so $! is the server PID.
  if command -v setsid >/dev/null 2>&1; then
    ( cd "$_dwd" && exec setsid nohup "$@" >>"$_dlf" 2>&1 </dev/null ) &
  else
    ( cd "$_dwd" && exec nohup "$@" >>"$_dlf" 2>&1 </dev/null ) &
  fi
  local _dpid=$!
  printf '%s\n' "$_dpid" > "$_dpf"
  sleep 1
  if kill -0 "$_dpid" 2>/dev/null; then
    echo "$_name 已启动 (PID=$_dpid)"
    return 0
  fi
  rm -f "$_dpf"
  echo "$_name 启动后立即退出" >&2
  show_tail "$_dlf"
  return 1
}

# stop_pidfile <名称> <PID 文件> <身份匹配串>
stop_pidfile() {
  local _name="$1" _xpf="$2" _xneedle="${3:-}" _xpid="" _i=0
  _xpid="$(pid_value_of "$_xpf" || true)"
  if [ -z "$_xpid" ]; then
    rm -f "$_xpf"
    return 0
  fi
  if ! kill -0 "$_xpid" 2>/dev/null; then
    rm -f "$_xpf"
    echo "$_name: 进程已停止，清理过期 PID 文件"
    return 0
  fi
  if ! proc_matches "$_xpid" "$_xneedle"; then
    rm -f "$_xpf"
    echo "$_name: PID $_xpid 已被其他进程复用，仅清理 PID 文件（不发送信号）"
    return 0
  fi

  echo "停止 $_name PID=$_xpid"
  # A setsid launch makes the PID a process-group leader, so the group signal
  # reaches its children too. When it is not a leader, no process group can carry
  # its PID, so the attempt is a harmless no-op.
  kill -TERM -- "-$_xpid" 2>/dev/null || true
  kill -TERM "$_xpid" 2>/dev/null || true
  while [ "$_i" -lt 50 ]; do
    if ! kill -0 "$_xpid" 2>/dev/null; then
      rm -f "$_xpf"
      echo "$_name: 已停止"
      return 0
    fi
    _i=$((_i + 1))
    sleep 0.2
  done
  echo "$_name: 未在 10 秒内退出，发送 SIGKILL" >&2
  kill -KILL -- "-$_xpid" 2>/dev/null || true
  kill -KILL "$_xpid" 2>/dev/null || true
  rm -f "$_xpf"
  return 0
}

workbench_env() {
  resolve_workbench_commands
  prepare_workbench_dirs
  if [ -n "$CP_PORT_OVERRIDE" ]; then
    export COBBLE_SERVER_PORT="$CP_PORT_OVERRIDE"
  fi
  CP_URL="$(control_plane_url)"
  # Keep the Vite proxy pointed at the control-plane we are actually starting.
  export VITE_COBBLE_PROXY_TARGET="$CP_URL"
  if [ "$WORKBENCH_DEV" -eq 1 ]; then
    PAGE_URL="http://127.0.0.1:$FE_PORT"
  else
    PAGE_URL="$CP_URL"
  fi
}

start_workbench() {
  workbench_env

  start_agent_core || echo "警告: 核心 Agent API 启动失败，对话将返回 agent.core_unavailable；详见 $AGENT_LOG_FILE" >&2

  if [ "$WORKBENCH_DEV" -eq 0 ] && [ ! -f "$FE_DIR/dist/index.html" ]; then
    if [ "$BUILD_MODE" = "never" ]; then
      die "缺少前端构建产物 $FE_DIR/dist/index.html（去掉 --no-build 可自动构建，或改用 --dev）"
    fi
    build_frontend
  fi

  # A successful probe is only evidence about the port, not about our child: an
  # unrelated process already on the port answers the probe too, and that is how a
  # stale control plane made an old backend look freshly started. Liveness is not
  # enough either - a child that cannot bind is still alive for a moment while
  # uvicorn tears down. Uvicorn writes its "running" line only after a successful
  # bind, so this run's readiness is judged by the bytes appended to the log since
  # the start, and the probe only confirms the app answers.
  local ok=1 _cp_was_running=0 _cp_log_off=0
  proc_alive_file "$CP_PID_FILE" "$CP_NEEDLE" && _cp_was_running=1
  if [ -f "$CP_LOG_FILE" ]; then
    _cp_log_off="$(wc -c < "$CP_LOG_FILE" 2>/dev/null | tr -d '[:space:]')"
  fi
  case "$_cp_log_off" in
    ''|*[!0-9]*) _cp_log_off=0 ;;
  esac

  start_detached "控制面" "$CP_PID_FILE" "$CP_LOG_FILE" "$CP_DIR" "$CP_NEEDLE" "${CP_CMD[@]}" \
    || die "控制面启动失败，请查看 $CP_LOG_FILE"

  if [ "$_cp_was_running" -eq 1 ]; then
    # Reused an already running control plane: there is no new log line to wait for.
    if wait_http "$CP_URL/api/v1/health"; then
      echo "控制面就绪: $CP_URL/api/v1/health"
    else
      ok=0
      echo "控制面未在 ${WORKBENCH_READY_TIMEOUT}s 内就绪" >&2
      show_tail "$CP_LOG_FILE"
    fi
  elif wait_log_line "$CP_LOG_FILE" "$_cp_log_off" "Uvicorn running on $CP_URL" \
    && wait_http "$CP_URL/api/v1/health"; then
    echo "控制面就绪: $CP_URL/api/v1/health"
  else
    ok=0
    if grep -q "address already in use" "$CP_LOG_FILE" 2>/dev/null; then
      echo "控制面端口已被其它进程占用：$CP_URL 由那个进程应答，本次启动的控制面已退出。" >&2
      echo "  换端口，或先停掉占用者（旧进程可能残留自上一个会话）:" >&2
      echo "    ./start.sh workbench --port 18766      # 换端口后重试" >&2
      echo "    ./start.sh stop                        # 停掉本仓库记录的进程" >&2
    else
      echo "控制面未在 ${WORKBENCH_READY_TIMEOUT}s 内就绪" >&2
    fi
    show_tail "$CP_LOG_FILE"
  fi

  if [ "$WORKBENCH_DEV" -eq 1 ]; then
    start_detached "前端(Vite :$FE_PORT)" "$FE_PID_FILE" "$FE_LOG_FILE" "$FE_DIR" "$FE_NEEDLE" "${FE_CMD[@]}" \
      || die "前端启动失败，请查看 $FE_LOG_FILE"
    if wait_http "$PAGE_URL/"; then
      echo "前端就绪: $PAGE_URL/"
    else
      ok=0
      echo "前端未在 ${WORKBENCH_READY_TIMEOUT}s 内就绪" >&2
      show_tail "$FE_LOG_FILE"
    fi
  fi

  if [ "$WORKBENCH_CORE" -eq 1 ]; then
    bin_args
    run_daemon selfheal run
  fi

  # Never advertise the address of a workbench this run failed to bring up: the
  # URL is answered by whoever already held the port, which is exactly the mistake
  # the readiness check above exists to prevent.
  if [ "$ok" -eq 1 ]; then
    echo
    echo "工作台地址"
    echo "  页面:  $PAGE_URL/    (hash 路由: #overview / #tools / #settings)"
    echo "  接口:  $CP_URL/api/v1/"
    echo "  日志:  $CP_LOG_FILE"
    if [ "$WORKBENCH_DEV" -eq 1 ]; then
      echo "         $FE_LOG_FILE"
    fi
    echo "  停止:  ./start.sh stop"
  else
    return 1
  fi
  return 0
}

run_workbench_foreground() {
  workbench_env

  start_agent_core || echo "警告: 核心 Agent API 启动失败，对话将返回 agent.core_unavailable；详见 $AGENT_LOG_FILE" >&2

  if [ "$WORKBENCH_DEV" -eq 1 ]; then
    start_detached "前端(Vite :$FE_PORT)" "$FE_PID_FILE" "$FE_LOG_FILE" "$FE_DIR" "$FE_NEEDLE" "${FE_CMD[@]}" \
      || die "前端启动失败，请查看 $FE_LOG_FILE"
    echo "前端: $PAGE_URL/"
  elif [ ! -f "$FE_DIR/dist/index.html" ]; then
    echo "注意: $FE_DIR/dist/index.html 不存在，控制面不会挂载页面路由" >&2
    echo "      改用 --dev，或先执行: (cd frontend && pnpm run build)" >&2
  fi

  echo "前台运行控制面（Ctrl-C 停止）: $CP_URL"
  cd "$CP_DIR" || die "无法进入 $CP_DIR"
  exec "${CP_CMD[@]}"
}

# Model runtime availability: a product-level WARN, never a FAIL. A deployment
# without the model runtime is a supported read-only workbench, so this reports
# what a turn would answer instead of blocking the bring-up.
runtime_check() {
  local _py="$CP_DIR/.venv/bin/python"
  if [ ! -x "$_py" ]; then
    if command -v uv >/dev/null 2>&1; then
      echo "模型运行时: 未静态检查（无 .venv；workbench 将经 uv run 启动，Agent 使用 core 模型配置）" >&2
    else
      echo "模型运行时: 未知（缺少 $CP_DIR/.venv 且未找到 uv，跳过）" >&2
    fi
    return 0
  fi
  local _report
  _report="$("$_py" - "$CP_DIR/config/app.yaml" <<'PY'
import os
import socket
import sys
from pathlib import Path
from urllib.parse import urlparse

try:
    from cobble.settings import SettingsStore

    store = SettingsStore.load(Path(sys.argv[1]))
    harness = store.get_harness()
except Exception as error:  # configuration is invalid; say so and move on
    print(f"WARN 模型运行时: 配置无法解析 — {type(error).__name__}: {error}")
    raise SystemExit(0)

if not harness.enabled:
    print(
        "模型运行时: 未启用（harness.enabled=false）—"
        " POST /api/v1/tasks/{task_id}/turns 将返回 503 model.runtime_disabled，"
        "工作台保持只读"
    )
    raise SystemExit(0)

missing = [
    str(path)
    for path in (harness.dsh_home, harness.workspace)
    if not Path(path).is_dir()
]
missing += [str(path) for path in harness.effective_patches if not Path(path).is_file()]
detail = f"profile={harness.profile} provider={harness.provider} model={harness.model} mode={harness.mode}"
if missing:
    print(f"WARN 模型运行时: 已启用但缺少 {', '.join(missing)}（{detail}）")
    raise SystemExit(0)

# The mock provider is a loopback HTTP endpoint: probe it, because a turn would
# otherwise start the runtime only to fail on the first request.
base_url = None
for patch in harness.effective_patches:
    text = Path(patch).read_text(encoding="utf-8", errors="replace")
    if "COBBLE_MOCK_BASE_URL" in text:
        base_url = os.environ.get("COBBLE_MOCK_BASE_URL", "http://127.0.0.1:18082")
        break
if base_url is not None:
    parsed = urlparse(base_url)
    target = (parsed.hostname or "127.0.0.1", parsed.port or 80)
    try:
        with socket.create_connection(target, timeout=0.5):
            pass
    except OSError:
        print(
            f"WARN 模型运行时: 已启用但 mock provider {base_url} 不可达"
            f"（{detail}）— 起 mock 或改用真实 provider"
        )
        raise SystemExit(0)
print(f"模型运行时: 就绪（{detail}）")
PY
)" && [ -n "$_report" ] || {
    echo "模型运行时: 检查未产出结果" >&2
    return 0
  }
  case "$_report" in
    WARN*) echo "${_report#WARN }" >&2 ;;
    *) echo "$_report" ;;
  esac
  return 0
}

workbench_check() {
  local _missing=""
  if [ -x "$CP_DIR/.venv/bin/cobble-api" ] || [ -x "$CP_DIR/.venv/bin/python" ]; then
    echo "工作台控制面: 就绪 ($CP_DIR/.venv)"
  elif command -v uv >/dev/null 2>&1; then
    echo "工作台控制面: 可用（经 uv run，未找到 $CP_DIR/.venv）"
  else
    _missing="控制面运行环境（control-plane/.venv 或 uv）"
  fi
  if [ -f "$FE_DIR/dist/index.html" ]; then
    echo "工作台前端:   就绪 ($FE_DIR/dist)"
  elif [ -d "$FE_DIR/node_modules" ]; then
    echo "工作台前端:   未构建（./start.sh workbench 会自动构建；--dev 可跳过）"
  else
    if [ -n "$_missing" ]; then _missing="$_missing、前端依赖"; else _missing="前端依赖"; fi
  fi
  if [ -n "$_missing" ]; then
    echo "工作台前置缺失: $_missing（core/Contest Auto 不受影响；工作台不可用，检查未通过）" >&2
    return 1
  fi
  if [ -f "$FE_DIR/dist/index.html" ]; then
    echo "工作台就绪: 控制面可用（.venv 或 uv run）、前端产物就绪（$FE_DIR/dist）"
  else
    echo "工作台就绪: 控制面可用（.venv 或 uv run）；前端产物待首次 workbench 构建（$FE_DIR/node_modules）"
  fi
  return 0
}

# Generic PID-file helpers: the core, the control-plane and the Vite dev server
# all record a PID under var/data/ and are inspected the same way.
pid_value_of() {
  # NOTE: never name a local "path" (zsh binds it to PATH) or "pid_file" here.
  local _pidf="$1" _pv
  [ -f "$_pidf" ] || return 1
  _pv="$(tr -d '[:space:]' < "$_pidf" 2>/dev/null || true)"
  [ -n "$_pv" ] || return 1
  printf '%s\n' "$_pv"
}

pid_value() {
  pid_value_of "$PID_FILE"
}

# proc_matches <pid> <needle> — confirm the command line still looks like the
# process we started, so a recycled PID is never mistaken for ours (and `stop`
# never signals an unrelated process). Returns "match" when /proc is
# unreadable, so this degrades to the old behaviour instead of blocking stop.
proc_matches() {
  local _mpid="$1" _mneedle="$2" _mcmd=""
  [ -n "$_mneedle" ] || return 0
  [ -r "/proc/$_mpid/cmdline" ] || return 0
  _mcmd="$(tr '\0' ' ' < "/proc/$_mpid/cmdline" 2>/dev/null || true)"
  case "$_mcmd" in
    *"$_mneedle"*) return 0 ;;
  esac
  return 1
}

proc_alive_file() {
  local _apf="$1" _aneedle="${2:-}" _apid=""
  _apid="$(pid_value_of "$_apf")" || return 1
  kill -0 "$_apid" 2>/dev/null || return 1
  proc_matches "$_apid" "$_aneedle"
}

proc_state() {
  local _spidf="$1" _sneedle="${2:-}" _spv=""
  _spv="$(pid_value_of "$_spidf" || true)"
  if [ -n "$_spv" ] && kill -0 "$_spv" 2>/dev/null && proc_matches "$_spv" "$_sneedle"; then
    printf 'running (PID=%s)\n' "$_spv"
  elif [ -n "$_spv" ] && kill -0 "$_spv" 2>/dev/null; then
    printf 'stopped (PID 已被其他进程复用)\n'
  elif [ -f "$_spidf" ]; then
    printf 'stopped (PID 文件已过期)\n'
  else
    printf 'stopped\n'
  fi
}

is_running() {
  proc_alive_file "$PID_FILE" "$CORE_NEEDLE"
}

run_foreground() {
  local -a subcommand=("$@")
  if is_running; then
    die "已有 Cobble 进程正在运行，PID=$(pid_value)，如需重启请执行 ./start.sh restart"
  fi
  rm -f "$PID_FILE"
  echo "启动 Cobble: ${subcommand[*]}"
  echo "工作目录: $COBBLE_WORKDIR"
  echo "数据库: $DB"
  echo "状态文件: $STATE"

  "$BIN" "${BIN_ARGS[@]}" "${subcommand[@]}" &
  local pid=$!
  printf '%s\n' "$pid" > "$PID_FILE"
  trap 'kill -TERM "$pid" 2>/dev/null || true' INT TERM
  # NOTE: "status" is read-only in zsh (bound to $?); use rc instead.
  local rc=0
  wait "$pid" || rc=$?
  rm -f "$PID_FILE"
  trap - INT TERM
  echo "Cobble 已退出，exit_code=$rc"
  echo "查看日志: ./start.sh logs"
  return "$rc"
}

run_daemon() {
  local -a subcommand=("$@")
  if is_running; then
    die "已有 Cobble 进程正在运行，PID=$(pid_value)，如需重启请执行 ./start.sh restart"
  fi
  rm -f "$PID_FILE"
  echo "后台启动 Cobble: ${subcommand[*]}"
  echo "日志文件: $LOG_FILE"
  nohup "$BIN" "${BIN_ARGS[@]}" "${subcommand[@]}" >> "$LOG_FILE" 2>&1 < /dev/null &
  local pid=$!
  printf '%s\n' "$pid" > "$PID_FILE"
  sleep 1
  if kill -0 "$pid" 2>/dev/null; then
    echo "已启动，PID=$pid"
  else
    rm -f "$PID_FILE"
    die "进程启动后立即退出，请查看日志: $LOG_FILE"
  fi
}

latest_agent_log() {
  find "$COBBLE_SELFHEAL_LOG_DIR/rounds" -type f -name 'agent-*.log' -printf '%T@ %p\n' 2>/dev/null \
    | sort -nr \
    | head -n 1 \
    | cut -d' ' -f2- || true
}

show_logs() {
  local shown=0
  local agent_log

  if [ -f "$LOG_FILE" ]; then
    echo "===== supervisor 日志: $LOG_FILE ====="
    tail -n "$TAIL_LINES" "$LOG_FILE"
    shown=1
  fi

  agent_log="$(latest_agent_log)"
  if [ -n "$agent_log" ]; then
    echo "===== agent 日志: $agent_log ====="
    tail -n "$TAIL_LINES" "$agent_log"
    shown=1
  fi

  local _wlog
  for _wlog in "$CP_LOG_FILE" "$FE_LOG_FILE"; do
    if [ -f "$_wlog" ]; then
      echo "===== 工作台日志: $_wlog ====="
      tail -n "$TAIL_LINES" "$_wlog"
      shown=1
    fi
  done

  [ "$shown" -eq 1 ] || die "未找到日志。前台 self-heal 日志位于 $COBBLE_SELFHEAL_LOG_DIR/rounds/*/agent-*.log"
}

show_status() {
  echo "项目目录: $ROOT_DIR"
  echo "环境文件: $ENV_FILE"
  echo "二进制:   $BIN $([ -x "$BIN" ] && echo '(存在)' || echo '(缺失)')"
  echo "数据库:   $DB $([ -f "$DB" ] && echo '(存在)' || echo '(未创建)')"
  echo "状态文件: $STATE"

  echo "进程:     $(proc_state "$PID_FILE" "$CORE_NEEDLE")"

  if [ -f "$STATE" ]; then
    local now mtime age
    now="$(date +%s)"
    mtime="$(stat -c %Y "$STATE" 2>/dev/null || echo "$now")"
    age=$((now - mtime))
    echo "心跳:     ${age}s 前更新"
  else
    echo "心跳:     未找到"
  fi

  if [ -f "$LOG_FILE" ]; then
    echo "日志:     $LOG_FILE"
  else
    echo "日志:     尚未创建"
  fi
  local agent_log
  agent_log="$(latest_agent_log)"
  if [ -n "$agent_log" ]; then
    echo "Agent日志: $agent_log"
  fi

  echo
  echo "工作台"
  echo "  控制面:   $(proc_state "$CP_PID_FILE" "$CP_NEEDLE")"
  echo "  前端:     $(proc_state "$FE_PID_FILE" "$FE_NEEDLE")"
  echo "  Agent API: $(proc_state "$AGENT_PID_FILE" "$AGENT_NEEDLE")"
  # Report the port the running control-plane actually uses, not the default.
  local _live_port=""
  _live_port="$(running_control_plane_port || true)"
  if [ -n "$_live_port" ]; then
    COBBLE_SERVER_PORT="$_live_port"
    export COBBLE_SERVER_PORT
  fi
  echo "  页面:     $(control_plane_url)/"
  if [ -f "$FE_DIR/dist/index.html" ]; then
    echo "  前端产物: 就绪 ($FE_DIR/dist)"
  else
    echo "  前端产物: 未构建（./start.sh workbench 会自动构建，--dev 可跳过）"
  fi
}

stop_daemon() {
  if [ ! -f "$PID_FILE" ] && [ ! -f "$CP_PID_FILE" ] && [ ! -f "$FE_PID_FILE" ] && [ ! -f "$AGENT_PID_FILE" ]; then
    echo "没有找到 PID 文件，无需停止"
    return 0
  fi
  stop_pidfile "核心 Agent API" "$AGENT_PID_FILE" "$AGENT_NEEDLE"
  stop_pidfile "Cobble core" "$PID_FILE" "$CORE_NEEDLE"
  stop_pidfile "控制面" "$CP_PID_FILE" "$CP_NEEDLE"
  stop_pidfile "前端(Vite)" "$FE_PID_FILE" "$FE_NEEDLE"
}

case "$ACTION" in
  stop)
    [ -f "$ENV_FILE" ] && load_env
    prepare_defaults
    stop_daemon
    exit 0
    ;;
  logs)
    [ -f "$ENV_FILE" ] && load_env
    prepare_defaults
    show_logs
    exit 0
    ;;
  status|build)
    [ -f "$ENV_FILE" ] && load_env
    prepare_defaults
    if [ "$ACTION" = "status" ]; then
      show_status
    else
      build_binary
      echo "构建完成: $BIN"
    fi
    exit 0
    ;;
esac

if [ "$ACTION" = "workbench" ] && [ "$WORKBENCH_CORE" -eq 0 ]; then
  # A UI-only bring-up needs no platform credentials, so a missing cobble.env
  # must not block it. `check` and the core paths still require the file.
  [ -f "$ENV_FILE" ] && load_env
else
  load_env
fi
prepare_defaults

case "$ACTION" in
  check)
    validate_env
    required_files
    prepare_dirs
    build_binary
    bin_args
    # Validate profile/manifest compatibility first: a profile whose capability
    # namespaces expose no worker tools used to pass `check` and then kill `run`
    # on the first round. Failing here keeps that failure at deploy time.
    echo "检查 profile 与工具清单..."
    "$BIN" "${BIN_ARGS[@]}" profile-check
    echo "检查平台连通性..."
    "$BIN" "${BIN_ARGS[@]}" platform-check
    echo "检查工作台..."
    workbench_check
    echo "检查模型运行时..."
    runtime_check
    echo "检查通过: $ENV_FILE"
    ;;
  workbench)
    if [ "$WORKBENCH_CORE" -eq 1 ]; then
      validate_env
      required_files
      prepare_dirs
      build_binary
    fi
    if [ "$FOREGROUND" -eq 1 ]; then
      run_workbench_foreground
    else
      start_workbench
    fi
    ;;
  run)
    validate_env
    required_files
    prepare_dirs
    build_binary
    bin_args
    if [ "$WITH_WORKBENCH" -eq 1 ]; then
      start_workbench
    fi
    if [ "$DAEMON" -eq 1 ]; then
      run_daemon run
    else
      run_foreground run
    fi
    ;;
  restart)
    stop_daemon
    DAEMON=1
    validate_env
    required_files
    prepare_dirs
    build_binary
    bin_args
    run_daemon selfheal run
    if [ "$WITH_WORKBENCH" -eq 1 ]; then
      start_workbench
    fi
    ;;
  start|selfheal)
    validate_env
    required_files
    prepare_dirs
    build_binary
    bin_args
    if [ "$WITH_WORKBENCH" -eq 1 ]; then
      start_workbench
    fi
    if [ "$DAEMON" -eq 1 ]; then
      run_daemon selfheal run
    else
      run_foreground selfheal run
    fi
    ;;
  *)
    die "未知命令: $ACTION"
    ;;
esac
