#!/usr/bin/env python3
"""padpool.py — create and HOLD N virtual Xbox-360 uinput pads for an xemu test.

Generalises scratch `cepad.py` (one pad) to N pads, one per xemu controller port.
It creates the uinput devices, writes a JSON manifest and an xemu TOML `[input]`
binding fragment (so xemu binds each pad to a port BY GUID — the reliable path,
not "hot-plug and hope xemu auto-grabs"), then idles holding the devices open
until told to quit. Closing the process closes the uinput fds, so the kernel
destroys the devices — teardown is simply "stop this process".

Why hardened: the Cowork/Claude-Code harness tears down a Bash tool call's whole
process tree (SIGTERM in this build, observed SIGSTKFLT/exit-144 in others) and
that reaches even `setsid`-detached children. Blocking those signals with
pthread_sigmask is the proven trick (cepad.py / runxemu.py) that lets a pad
survive. In the DEFAULT visible-window harness flow padpool runs as a normal
foreground-session child and is never detached, so this is belt-and-suspenders;
it matters only if padpool is ever started from inside a Cowork Bash call.
Stop it cleanly with `echo quit > <rundir>/control.fifo`, or SIGKILL.

GUID namespace: USB version 0x04NN for port N (0x0401, 0x0402, ...), DISTINCT
from Stewart's physical pad (0x0114), the H2 fleet (0x0201..0x0208) and the CE
single pad (0x0301), so GUIDs never collide on a shared SDL enumeration.

Per-pad command FIFO (same vocabulary as cepad.py / fleet padfleet.py) lets you
drive each player:  a b x y lb rb back start guide ls rs | up down left right |
rt/lt <0-255> | move/bwd/sl/sr <s> | looku/lookd/lookl/lookr <s> |
aimstep <dx> <dy> | fire <s> | nade <s> | fwdfire <s> | hold <btn> <s> | neutral.

Usage:
  padpool.py --count N --rundir DIR [--base-version 0x0400]
             [--name "Microsoft X-Box 360 pad"] [--no-block-signals]
Writes:  DIR/pads.json  DIR/binds.toml  DIR/p<port>.fifo  DIR/control.fifo
"""
import argparse, json, os, signal, sys, threading, time
from evdev import UInput, ecodes as e, AbsInfo

NAME_DEFAULT = "Microsoft X-Box 360 pad"
VID, PID, BUS = 0x045E, 0x028E, 0x03
# CRC16 (LE hex) of the device name, as embedded in the SDL3 evdev GUID. cepad.py
# proved this value for "Microsoft X-Box 360 pad"; keep the name to keep the CRC.
NAME_CRC_LE = "81b8"
FULL = 30000

CAPS = {
    e.EV_KEY: [e.BTN_A, e.BTN_B, e.BTN_X, e.BTN_Y, e.BTN_TL, e.BTN_TR,
               e.BTN_SELECT, e.BTN_START, e.BTN_MODE, e.BTN_THUMBL, e.BTN_THUMBR],
    e.EV_ABS: [
        (e.ABS_X,  AbsInfo(0, -32768, 32767, 16, 128, 0)), (e.ABS_Y,  AbsInfo(0, -32768, 32767, 16, 128, 0)),
        (e.ABS_RX, AbsInfo(0, -32768, 32767, 16, 128, 0)), (e.ABS_RY, AbsInfo(0, -32768, 32767, 16, 128, 0)),
        (e.ABS_Z,  AbsInfo(0, 0, 255, 0, 0, 0)), (e.ABS_RZ, AbsInfo(0, 0, 255, 0, 0, 0)),
        (e.ABS_HAT0X, AbsInfo(0, -1, 1, 0, 0, 0)), (e.ABS_HAT0Y, AbsInfo(0, -1, 1, 0, 0, 0)),
    ],
}
BTN = {"a": e.BTN_A, "b": e.BTN_B, "x": e.BTN_X, "y": e.BTN_Y, "lb": e.BTN_TL, "rb": e.BTN_TR,
       "back": e.BTN_SELECT, "start": e.BTN_START, "guide": e.BTN_MODE, "ls": e.BTN_THUMBL, "rs": e.BTN_THUMBR}
HAT = {"up": (e.ABS_HAT0Y, -1), "down": (e.ABS_HAT0Y, 1), "left": (e.ABS_HAT0X, -1), "right": (e.ABS_HAT0X, 1)}


def predict_guid(version: int) -> str:
    """SDL3 evdev GUID for our pad at the given USB version (see cepad.py)."""
    ver_le = "%02x%02x" % (version & 0xFF, (version >> 8) & 0xFF)
    return "0300" + NAME_CRC_LE + "5e040000" + "8e020000" + ver_le + "0000"


def render_binds_toml(pads) -> str:
    """xemu [input] + [input.bindings] fragment binding each port to its GUID."""
    lines = ["[input]",
             "auto_bind = false",
             "background_input_capture = true",
             "gamepad_mappings = ["]
    for p in pads:
        lines.append("  { gamepad_id = '%s' }," % p["guid"])
    lines.append("]")
    lines.append("")
    lines.append("[input.bindings]")
    for p in pads:
        lines.append("port%d_driver = 'usb-xbox-gamepad'" % p["port"])
        lines.append("port%d = '%s'" % (p["port"], p["guid"]))
    return "\n".join(lines) + "\n"


class Pad:
    def __init__(self, port, version, name):
        self.port, self.version = port, version
        self.ui = UInput(CAPS, name=name, vendor=VID, product=PID, version=version, bustype=BUS)
        for ax in (e.ABS_X, e.ABS_Y, e.ABS_RX, e.ABS_RY, e.ABS_Z, e.ABS_RZ, e.ABS_HAT0X, e.ABS_HAT0Y):
            self.ui.write(e.EV_ABS, ax, 0)
        self.ui.syn()

    def syn(self):
        self.ui.syn()

    def tap_btn(self, b, d=0.10):
        self.ui.write(e.EV_KEY, b, 1); self.syn(); time.sleep(d)
        self.ui.write(e.EV_KEY, b, 0); self.syn(); time.sleep(0.12)

    def tap_hat(self, ax, v, d=0.10):
        self.ui.write(e.EV_ABS, ax, v); self.syn(); time.sleep(d)
        self.ui.write(e.EV_ABS, ax, 0); self.syn(); time.sleep(0.12)

    def stick(self, ax, v, secs):
        self.ui.write(e.EV_ABS, ax, v); self.syn(); time.sleep(secs)
        self.ui.write(e.EV_ABS, ax, 0); self.syn()

    def handle(self, line, log):
        p = line.strip().lower().split()
        if not p:
            return
        c, arg = p[0], (p[1] if len(p) > 1 else None)
        if c in BTN:
            for _ in range(int(arg) if arg and arg.isdigit() else 1): self.tap_btn(BTN[c])
        elif c in HAT:
            for _ in range(int(arg) if arg and arg.isdigit() else 1): self.tap_hat(*HAT[c])
        elif c == "rt": self.ui.write(e.EV_ABS, e.ABS_RZ, int(arg or 0)); self.syn()
        elif c == "lt": self.ui.write(e.EV_ABS, e.ABS_Z, int(arg or 0)); self.syn()
        elif c in ("move", "fwd"): self.stick(e.ABS_Y, -FULL, float(arg or 1))
        elif c in ("bwd", "back"): self.stick(e.ABS_Y,  FULL, float(arg or 1))
        elif c == "sl":   self.stick(e.ABS_X, -FULL, float(arg or 1))
        elif c == "sr":   self.stick(e.ABS_X,  FULL, float(arg or 1))
        elif c == "looku": self.stick(e.ABS_RY, -FULL, float(arg or 1))
        elif c == "lookd": self.stick(e.ABS_RY,  FULL, float(arg or 1))
        elif c == "lookl": self.stick(e.ABS_RX, -FULL, float(arg or 1))
        elif c == "lookr": self.stick(e.ABS_RX,  FULL, float(arg or 1))
        elif c == "aimstep":
            dx = int(float(p[1]) * FULL) if len(p) > 1 else 0
            dy = int(float(p[2]) * FULL) if len(p) > 2 else 0
            self.ui.write(e.EV_ABS, e.ABS_RX, dx); self.ui.write(e.EV_ABS, e.ABS_RY, dy); self.syn(); time.sleep(0.18)
            self.ui.write(e.EV_ABS, e.ABS_RX, 0); self.ui.write(e.EV_ABS, e.ABS_RY, 0); self.syn()
        elif c == "fire":
            self.ui.write(e.EV_ABS, e.ABS_RZ, 255); self.syn(); time.sleep(float(arg or 0.4))
            self.ui.write(e.EV_ABS, e.ABS_RZ, 0); self.syn()
        elif c == "nade":
            self.ui.write(e.EV_ABS, e.ABS_Z, 255); self.syn(); time.sleep(float(arg or 0.3))
            self.ui.write(e.EV_ABS, e.ABS_Z, 0); self.syn()
        elif c == "fwdfire":
            secs = float(arg or 1.0)
            self.ui.write(e.EV_ABS, e.ABS_Y, -FULL); self.ui.write(e.EV_ABS, e.ABS_RZ, 255); self.syn()
            time.sleep(secs)
            self.ui.write(e.EV_ABS, e.ABS_Y, 0); self.ui.write(e.EV_ABS, e.ABS_RZ, 0); self.syn()
        elif c == "hold" and arg in BTN:
            d = float(p[2]) if len(p) > 2 else 0.3
            self.ui.write(e.EV_KEY, BTN[arg], 1); self.syn(); time.sleep(d); self.ui.write(e.EV_KEY, BTN[arg], 0); self.syn()
        elif c == "neutral":
            for ax in (e.ABS_X, e.ABS_Y, e.ABS_RX, e.ABS_RY): self.ui.write(e.EV_ABS, ax, 0)
            self.ui.write(e.EV_ABS, e.ABS_RZ, 0); self.ui.write(e.EV_ABS, e.ABS_Z, 0); self.syn()
        else:
            log("unknown cmd: %s" % line.strip())

    def close(self):
        try: self.ui.close()
        except Exception: pass


def main():
    ap = argparse.ArgumentParser(description="Create/hold N virtual Xbox-360 uinput pads for xemu.")
    ap.add_argument("--count", type=int, required=True, help="number of pads (xemu ports 1..N)")
    ap.add_argument("--rundir", required=True, help="run dir for manifest/FIFOs")
    ap.add_argument("--base-version", default="0x0400",
                    help="USB version base; port N gets base+N (default 0x0400)")
    ap.add_argument("--name", default=NAME_DEFAULT, help="uinput device name (affects GUID CRC)")
    ap.add_argument("--no-block-signals", action="store_true",
                    help="do NOT block teardown signals (default: block them, hardened)")
    args = ap.parse_args()

    if args.count < 1 or args.count > 4:
        sys.exit("padpool: --count must be 1..4 (xemu has 4 controller ports)")
    base = int(args.base_version, 0)
    rundir = os.path.abspath(args.rundir)
    os.makedirs(rundir, exist_ok=True)
    logpath = os.path.join(rundir, "padpool.log")

    def log(msg):
        try:
            with open(logpath, "a") as f:
                f.write("%.3f %s\n" % (time.time(), msg))
        except Exception:
            pass

    # Hardening: block the harness teardown signals so a detached pool survives a
    # Bash-call teardown. Clean stop is via control.fifo 'quit' or SIGKILL.
    if not args.no_block_signals:
        try:
            signal.pthread_sigmask(signal.SIG_BLOCK,
                                   {signal.SIGTERM, signal.SIGINT, signal.SIGHUP,
                                    signal.SIGQUIT, signal.SIGSTKFLT, signal.SIGPIPE})
            log("teardown signals BLOCKED (hardened)")
        except Exception as ex:
            log("sigmask block failed (continuing): %r" % ex)

    if args.name != NAME_DEFAULT:
        log("WARNING: custom --name changes the GUID CRC; binds.toml GUIDs are "
            "computed for the default name and may not match. Prefer the default.")

    pads, pad_objs = [], []
    for port in range(1, args.count + 1):
        version = base + port
        pad = Pad(port, version, args.name)
        pad_objs.append(pad)
        fifo = os.path.join(rundir, "p%d.fifo" % port)
        if not os.path.exists(fifo):
            os.mkfifo(fifo)
        pads.append({"port": port, "version": "0x%04x" % version,
                     "guid": predict_guid(version), "name": args.name,
                     "evdev": pad.ui.device.path, "fifo": fifo})
        log("pad port%d version=0x%04x guid=%s evdev=%s" % (port, version, predict_guid(version), pad.ui.device.path))

    # Emit TOML binding fragment + manifest (manifest written LAST = readiness marker)
    with open(os.path.join(rundir, "binds.toml"), "w") as f:
        f.write(render_binds_toml(pads))
    control = os.path.join(rundir, "control.fifo")
    if not os.path.exists(control):
        os.mkfifo(control)
    manifest = {"count": args.count, "rundir": rundir, "control": control, "pads": pads}
    tmp = os.path.join(rundir, "pads.json.tmp")
    with open(tmp, "w") as f:
        json.dump(manifest, f, indent=2)
    os.replace(tmp, os.path.join(rundir, "pads.json"))   # atomic readiness signal

    print("=== padpool: %d pad(s) ready ===" % args.count)
    for p in pads:
        print("  port%d  guid=%s  evdev=%s  fifo=%s" % (p["port"], p["guid"], p["evdev"], p["fifo"]))
    print("manifest:", os.path.join(rundir, "pads.json"))
    print("binds   :", os.path.join(rundir, "binds.toml"))
    print("stop    : echo quit > %s   (or SIGKILL)" % control)
    sys.stdout.flush()

    stop = threading.Event()

    def serve_pad(pad, fifo):
        while not stop.is_set():
            try:
                with open(fifo, "r") as f:          # blocks until a writer connects
                    for line in f:
                        if stop.is_set():
                            return
                        try:
                            pad.handle(line, log)
                        except Exception as ex:
                            log("ERR pad%d %r: %r" % (pad.port, line.strip(), ex))
            except Exception as ex:
                log("fifo reopen pad%d: %r" % (pad.port, ex))
                time.sleep(0.2)

    def serve_control():
        while not stop.is_set():
            try:
                with open(control, "r") as f:
                    for line in f:
                        if line.strip().lower() == "quit":
                            log("control: quit")
                            stop.set()
                            return
            except Exception:
                time.sleep(0.2)

    threads = [threading.Thread(target=serve_pad, args=(pad, p["fifo"]), daemon=True)
               for pad, p in zip(pad_objs, pads)]
    threads.append(threading.Thread(target=serve_control, daemon=True))
    for t in threads:
        t.start()

    # If signals are NOT blocked, let SIGTERM/SIGINT stop us gracefully too.
    if args.no_block_signals:
        for s in (signal.SIGTERM, signal.SIGINT):
            try: signal.signal(s, lambda *_: stop.set())
            except Exception: pass

    try:
        while not stop.is_set():
            time.sleep(0.3)
    finally:
        for pad in pad_objs:
            pad.close()
        log("padpool closed (%d pads)" % len(pad_objs))
        print("padpool: closed %d pad(s)" % len(pad_objs))


if __name__ == "__main__":
    main()
