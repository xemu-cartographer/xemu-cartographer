#!/usr/bin/env bash
# =============================================================================
# xemu-test-harness.sh — spin up xemu with N TOML-bound virtual controllers.
#
# DEFAULT (recommended): launch xemu as a NORMAL VISIBLE WINDOW in the
# FOREGROUND (not detached / not setsid), with N virtual Xbox-360 pads BOUND to
# its controller ports via the xemu TOML (the reliable path — not "hot-plug a
# pad and hope xemu auto-grabs it"). When xemu exits, the pads are removed.
#
# Run it FROM YOUR GRAPHICAL SESSION (so DISPLAY/XAUTHORITY are inherited). A
# foreground, non-detached xemu is never subject to the Cowork harness's
# per-Bash-call process-tree teardown — which is what was SIGSTKFLT/SIGTERM-
# killing *detached* xemu/pads. See docs/XEMU-TEST-SETUP.md §"controller killer".
#
#   ./xemu-test-harness.sh -n 4 -t ~/.local/share/xemu/xemu/xemu.toml \
#                          -d "/path/Halo CE.iso"
#
# Flags:
#   -n N            number of controllers / ports to create+bind (1..4, def 1)
#   -t FILE         base xemu TOML to merge controller binds into
#                   (def: $XEMU_BASE_TOML or ~/.local/share/xemu/xemu/xemu.toml)
#   -d FILE         disc image -> [sys.files].dvd_path (optional)
#   --hdd FILE      hdd image  -> [sys.files].hdd_path (optional)
#   -q SOCK         add QMP: -qmp unix:SOCK,server,nowait (for cartographer)
#   --render MODE   window (default, visible) | none (clamp resources, no window)
#                   | egl-headless (offscreen GL, no window, QMP-screenshot-able)
#   --null          alias for --render none  ("null renderer")
#   --display :N    X display (default: $DISPLAY, else :0)
#   --name NAME     xemu instance name / idempotency key (def: cart-test)
#   --detach-pads   start padpool detached+hardened (legacy; default is attached)
#   --keep          do NOT tear down pads on exit (debugging)
#   --dry-run       create pads + build TOML + print the xemu command, then
#                   clean up WITHOUT launching xemu (offline verification)
#   -h|--help       this help
# =============================================================================
set -uo pipefail

HERE="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
PADPOOL="$HERE/padpool.py"

COUNT=1
BASE_TOML="${XEMU_BASE_TOML:-$HOME/.local/share/xemu/xemu/xemu.toml}"
DISC=""; HDD=""; QMP=""
RENDER="window"
DISPLAY_ARG="${DISPLAY:-:0}"
NAME="cart-test"
DETACH_PADS=0; KEEP=0; DRYRUN=0

die() { echo "xemu-test-harness: $*" >&2; exit 1; }

while [ $# -gt 0 ]; do
  case "$1" in
    -n) COUNT="$2"; shift 2;;
    -t) BASE_TOML="$2"; shift 2;;
    -d) DISC="$2"; shift 2;;
    --hdd) HDD="$2"; shift 2;;
    -q) QMP="$2"; shift 2;;
    --render) RENDER="$2"; shift 2;;
    --null) RENDER="none"; shift;;
    --display) DISPLAY_ARG="$2"; shift 2;;
    --name) NAME="$2"; shift 2;;
    --detach-pads) DETACH_PADS=1; shift;;
    --keep) KEEP=1; shift;;
    --dry-run) DRYRUN=1; shift;;
    -h|--help) sed -n '2,40p' "$0" | sed 's/^# \{0,1\}//'; exit 0;;
    *) die "unknown arg: $1";;
  esac
done

case "$COUNT" in (''|*[!0-9]*) die "-n must be an integer 1..4";; esac
[ "$COUNT" -ge 1 ] && [ "$COUNT" -le 4 ] || die "-n must be 1..4 (xemu has 4 ports)"
case "$RENDER" in window|none|egl-headless) ;; *) die "--render must be window|none|egl-headless";; esac
command -v xemu >/dev/null 2>&1 || die "xemu not on PATH"
python3 -c 'import evdev' 2>/dev/null || die "python3 evdev missing (pip install evdev)"
[ -f "$BASE_TOML" ] || die "base TOML not found: $BASE_TOML  (pass -t FILE)"
[ -r "/dev/uinput" ] || echo "xemu-test-harness: WARN /dev/uinput not readable; pad creation may fail (need 'input' group or udev rule)" >&2

RUNDIR="${XDG_RUNTIME_DIR:-/tmp}/xemu-harness/$NAME"
EFFECTIVE_TOML="$RUNDIR/xemu.toml"
PADPOOL_PID=""

cleanup() {
  local rc=$?
  if [ "$KEEP" = 1 ]; then
    echo "xemu-test-harness: --keep set; leaving pads + $RUNDIR in place" >&2
    return $rc
  fi
  if [ -n "$PADPOOL_PID" ] && kill -0 "$PADPOOL_PID" 2>/dev/null; then
    # padpool blocks SIGTERM when hardened -> ask it to quit, then SIGKILL.
    [ -p "$RUNDIR/control.fifo" ] && (printf 'quit\n' > "$RUNDIR/control.fifo" &) 2>/dev/null
    for _ in 1 2 3 4 5 6 7 8 9 10; do kill -0 "$PADPOOL_PID" 2>/dev/null || break; sleep 0.2; done
    kill -KILL "$PADPOOL_PID" 2>/dev/null || true
  fi
  rm -f "$RUNDIR"/p*.fifo "$RUNDIR"/control.fifo "$RUNDIR"/pads.json "$RUNDIR"/binds.toml "$EFFECTIVE_TOML" 2>/dev/null || true
  rmdir "$RUNDIR" 2>/dev/null || true
  [ -n "$QMP" ] && rm -f "$QMP" 2>/dev/null || true
  return $rc
}
trap cleanup EXIT INT TERM

# --- idempotency: clear any stale run dir / pads for this instance ------------
# Kill a stale hardened padpool for THIS instance (pattern is rundir-specific, so
# it won't match an unrelated padpool — nor this script, which isn't padpool.py).
if [ -d "$RUNDIR" ]; then
  echo "xemu-test-harness: clearing stale run dir $RUNDIR" >&2
  pkill -KILL -f "padpool.py --count .* --rundir $RUNDIR" 2>/dev/null || true
  rm -rf "$RUNDIR"
fi
mkdir -p "$RUNDIR"

# --- 1. create the pads (attached child by default; detached if requested) ----
echo "xemu-test-harness: creating $COUNT pad(s) in $RUNDIR" >&2
if [ "$DETACH_PADS" = 1 ]; then
  setsid python3 "$PADPOOL" --count "$COUNT" --rundir "$RUNDIR" >"$RUNDIR/padpool.out" 2>&1 </dev/null &
else
  python3 "$PADPOOL" --count "$COUNT" --rundir "$RUNDIR" >"$RUNDIR/padpool.out" 2>&1 </dev/null &
fi
PADPOOL_PID=$!

# wait (≤10s) for the manifest = pads ready
for _ in $(seq 1 50); do
  [ -f "$RUNDIR/pads.json" ] && break
  kill -0 "$PADPOOL_PID" 2>/dev/null || { echo "--- padpool output ---" >&2; cat "$RUNDIR/padpool.out" >&2; die "padpool exited before creating pads"; }
  sleep 0.2
done
[ -f "$RUNDIR/pads.json" ] || die "timed out waiting for pads.json"
echo "xemu-test-harness: pads ready:" >&2
sed 's/^/    /' "$RUNDIR/binds.toml" >&2

# --- 2. build the effective TOML (base, minus [input*], plus our binds) -------
# Strip any existing [input] / [input.bindings] / [input.*] tables, then append
# padpool's fresh binds. (Mirrors the textual-patch style of 02-patch-toml.sh.)
awk '
  /^[[:space:]]*\[/ { skip = ($0 ~ /^[[:space:]]*\[input(\]|\.)/) ? 1 : 0 }
  !skip { print }
' "$BASE_TOML" > "$EFFECTIVE_TOML"
printf '\n' >> "$EFFECTIVE_TOML"
cat "$RUNDIR/binds.toml" >> "$EFFECTIVE_TOML"

# optional dvd_path / hdd_path under [sys.files] (replace if present, else inject)
inject_sysfile() {  # $1=key  $2=value
  local key="$1" val="$2"
  [ -n "$val" ] || return 0
  sed -i "/^[[:space:]]*${key}[[:space:]]*=/d" "$EFFECTIVE_TOML"
  if grep -q '^\[sys.files\]' "$EFFECTIVE_TOML"; then
    sed -i "/^\[sys.files\]/a ${key} = '${val}'" "$EFFECTIVE_TOML"
  else
    printf "\n[sys.files]\n%s = '%s'\n" "$key" "$val" >> "$EFFECTIVE_TOML"
  fi
}
inject_sysfile dvd_path "$DISC"
inject_sysfile hdd_path "$HDD"

# --- 3. assemble the xemu command (visible window by default) -----------------
# NOTE: this xemu build (0.8.136) compiles ONLY the 'none' and 'xemu' display
# backends (verify: `xemu -display help`). Stock QEMU 'sdl'/'egl-headless' are
# NOT available and abort with "Display 'sdl' is not available". The visible
# window IS xemu's native 'xemu' display. (Live-launch fix 2026-06-29.)
DISPLAY_OPT=( -display xemu )
case "$RENDER" in
  none)         DISPLAY_OPT=( -display none );;
  egl-headless) DISPLAY_OPT=( -display egl-headless );;
esac
XEMU_CMD=( xemu -config_path "$EFFECTIVE_TOML" "${DISPLAY_OPT[@]}" -name "$NAME" )
[ -n "$QMP" ] && XEMU_CMD+=( -qmp "unix:$QMP,server,nowait" )

# environment for a visible window in the KDE/Xwayland session
export DISPLAY="$DISPLAY_ARG"
export SDL_VIDEODRIVER=x11
if [ -z "${XAUTHORITY:-}" ]; then
  cand="$(ls -t /run/user/"$(id -u)"/xauth_* 2>/dev/null | head -1)"
  [ -n "$cand" ] && export XAUTHORITY="$cand" || { [ -f "$HOME/.Xauthority" ] && export XAUTHORITY="$HOME/.Xauthority"; }
fi

echo "xemu-test-harness: effective TOML  -> $EFFECTIVE_TOML" >&2
echo "xemu-test-harness: DISPLAY=$DISPLAY XAUTHORITY=${XAUTHORITY:-<unset>} render=$RENDER" >&2
echo "xemu-test-harness: command -> ${XEMU_CMD[*]}" >&2

if [ "$DRYRUN" = 1 ]; then
  echo "xemu-test-harness: --dry-run: NOT launching xemu; cleaning up." >&2
  exit 0
fi

# --- 4. launch xemu in the FOREGROUND; trap tears pads down on exit -----------
"${XEMU_CMD[@]}"
echo "xemu-test-harness: xemu exited; cleaning up pads." >&2
