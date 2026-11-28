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
BUILD_MODE="auto"
ENV_FILE="${COBBLE_ENV_FILE:-$ROOT_DIR/cobble.env}"
TAIL_LINES="${COBBLE_TAIL_LINES:-100}"

die() {
  echo "错误: $*" >&2
  exit 1
}

usage() {
  cat <<'EOF'
Cobble 一键启动脚本

用法:
  ./start.sh [命令] [选项]

命令:
  start, selfheal   构建后启动 self-heal 自治运行（默认，前台）
  run, debug        构建后直接执行一轮 run（调试用，前台）
  check             校验配置、文件、构建，并检查平台连通性
  build             仅构建 bin/cobble
  status            显示进程、心跳、数据库和日志状态
  logs, log         查看最近 supervisor 日志和最新 agent 日志（默认 100 行）
  stop              停止由 start 或 --daemon 启动的进程
  restart           重启由 --daemon 启动的进程

选项:
  -d, --daemon      后台运行，PID 写入 data/cobble-supervisor.pid
      --foreground  前台运行（默认）
  -e, --env FILE    指定环境文件（默认 ./cobble.env）
      --rebuild     强制重新构建
      --no-build    跳过构建检查
  -h, --help        显示帮助

配置优先级:
  cobble.env 中的变量会导出到进程环境；未配置的路径使用项目内 data/ 默认值。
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
    logs|log)
      ACTION="logs"; shift ;;
    -d|--daemon)
      DAEMON=1; shift ;;
    --foreground)
      DAEMON=0; shift ;;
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

  export COBBLE_BIN="$BIN"
  export COBBLE_DB="$DB"
  export COBBLE_STATE="$STATE"
  export COBBLE_WORKER="$WORKER"
  export COBBLE_TOOLS_MANIFEST="$TOOLS"
  export COBBLE_SKILLS="$SKILLS"
  export COBBLE_PID_FILE="$PID_FILE"
  export COBBLE_LOG_FILE="$LOG_FILE"
  export COBBLE_COOKIE_PATH="$(resolve_root_path "${COBBLE_COOKIE_PATH:-$COBBLE_WORKDIR/data/cookies.json}")"
  export COBBLE_MODEL_AUDIT_PATH="$(resolve_root_path "${COBBLE_MODEL_AUDIT_PATH:-$COBBLE_WORKDIR/data/model-calls/model-calls.jsonl}")"
  export COBBLE_SELFHEAL_LOG_DIR="$(resolve_root_path "${COBBLE_SELFHEAL_LOG_DIR:-$COBBLE_WORKDIR/data/selfheal}")"
  export COBBLE_MODEL_BASE_URL="${COBBLE_MODEL_BASE_URL:-https://api.deepseek.com}"
  export COBBLE_MODEL="${COBBLE_MODEL:-deepseek-v4.1-flash}"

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

pid_value() {
  [ -f "$PID_FILE" ] || return 1
  local pid
  pid="$(tr -d '[:space:]' < "$PID_FILE" 2>/dev/null || true)"
  [ -n "$pid" ] || return 1
  printf '%s\n' "$pid"
}

is_running() {
  local pid
  pid="$(pid_value)" || return 1
  kill -0 "$pid" 2>/dev/null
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

  [ "$shown" -eq 1 ] || die "未找到日志。前台 self-heal 日志位于 $COBBLE_SELFHEAL_LOG_DIR/rounds/*/agent-*.log"
}

show_status() {
  echo "项目目录: $ROOT_DIR"
  echo "环境文件: $ENV_FILE"
  echo "二进制:   $BIN $([ -x "$BIN" ] && echo '(存在)' || echo '(缺失)')"
  echo "数据库:   $DB $([ -f "$DB" ] && echo '(存在)' || echo '(未创建)')"
  echo "状态文件: $STATE"

  if is_running; then
    echo "进程:     running (PID=$(pid_value))"
  elif [ -f "$PID_FILE" ]; then
    echo "进程:     stopped (PID 文件已过期)"
  else
    echo "进程:     stopped"
  fi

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
}

stop_daemon() {
  local pid
  if ! pid="$(pid_value)"; then
    echo "没有找到 PID 文件，无需停止"
    return 0
  fi
  if ! kill -0 "$pid" 2>/dev/null; then
    rm -f "$PID_FILE"
    echo "进程已停止，清理过期 PID 文件"
    return 0
  fi

  echo "停止 Cobble PID=$pid"
  kill "$pid" 2>/dev/null || true
  local i
  for i in $(seq 1 50); do
    if ! kill -0 "$pid" 2>/dev/null; then
      rm -f "$PID_FILE"
      echo "已停止"
      return 0
    fi
    sleep 0.2
  done
  echo "进程未在 10 秒内退出，发送 SIGKILL" >&2
  kill -9 "$pid" 2>/dev/null || true
  rm -f "$PID_FILE"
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

load_env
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
    echo "检查通过: $ENV_FILE"
    ;;
  run)
    validate_env
    required_files
    prepare_dirs
    build_binary
    bin_args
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
    ;;
  start|selfheal)
    validate_env
    required_files
    prepare_dirs
    build_binary
    bin_args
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