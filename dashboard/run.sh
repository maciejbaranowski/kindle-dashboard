#!/bin/sh
set -u
export PATH="/sbin:/usr/sbin:/bin:/usr/bin:$PATH"

DURATION="${1:-0s}"
APP_DIR="/mnt/us/apps/dashboard"
BIN_SRC="$APP_DIR/kindle-dashboard"
BIN_RUN="/tmp/kindle-dashboard"

if [ ! -f "$BIN_SRC" ]; then
    echo "ERROR: missing $BIN_SRC" >&2
    exit 1
fi

# Auto-detect Upstart UI job unless UI_SERVICE is explicitly provided
if [ -z "${UI_SERVICE:-}" ]; then
    if initctl status lab126_gui >/dev/null 2>&1; then
        UI_SERVICE="lab126_gui"
    elif initctl status framework >/dev/null 2>&1; then
        UI_SERVICE="framework"
    else
        echo "ERROR: could not detect Upstart UI service (try UI_SERVICE=lab126_gui or framework)" >&2
        exit 1
    fi
fi

echo "Using UI_SERVICE=$UI_SERVICE, duration=$DURATION"

CHILD_PID=""
NTP_PID=""
restore_ui() {
    if [ -n "$NTP_PID" ]; then
        kill -TERM "$NTP_PID" 2>/dev/null || true
        NTP_PID=""
    fi
    if [ -n "$CHILD_PID" ]; then
        kill -TERM "$CHILD_PID" 2>/dev/null || true
        wait "$CHILD_PID" 2>/dev/null || true
        CHILD_PID=""
    fi
    echo "Restoring native UI ($UI_SERVICE)..."
    lipc-set-prop com.lab126.powerd preventScreenSaver 0 >/dev/null 2>&1 || true
    start "$UI_SERVICE" >/dev/null 2>&1 || true
    rm -f "$BIN_RUN" /tmp/fbink
}
trap restore_ui EXIT INT TERM HUP

lipc-set-prop com.lab126.powerd preventScreenSaver 1 >/dev/null 2>&1 || true

stop "$UI_SERVICE" || exit 1
sleep 1

# Keep system clock synced via NTP in background (required for HTTPS TLS verification)
if [ -x /usr/bin/ntpdate ]; then
    (
        while [ "$(date +%Y 2>/dev/null || echo 0)" -lt 2025 ]; do
            if [ -f /etc/resolv.conf ] && grep -q '^nameserver' /etc/resolv.conf 2>/dev/null; then
                /usr/bin/ntpdate -u -t 5 pool.ntp.org 0.pl.pool.ntp.org ntp-g7g.amazon.com >/tmp/ntp-sync.log 2>&1 && break
            fi
            sleep 10
        done
    ) &
    NTP_PID=$!
fi

# Copy binaries off potentially noexec /mnt/us into exec-capable /tmp
if [ ! -x /var/local/kmc/bin/fbink ]; then
    for fb_src in /mnt/us/usbnet/bin/fbink /mnt/us/extensions/MRInstaller/bin/PW2/fbink /mnt/us/apps/bin/fbink; do
        if [ -f "$fb_src" ]; then
            cp -f "$fb_src" /tmp/fbink
            chmod 755 /tmp/fbink
            break
        fi
    done
fi

cp -f "$BIN_SRC" "$BIN_RUN"
chmod 755 "$BIN_RUN"

# Run in background + wait so sh trap forwards SIGTERM cleanly to child
"$BIN_RUN" -duration "$DURATION" &
CHILD_PID=$!
wait "$CHILD_PID"
CHILD_PID=""
