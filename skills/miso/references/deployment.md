# Deployment (Plain Binary)

Running a miso service as a plain Linux binary: start/stop by pidfile, with graceful shutdown.

**Table of Contents:**
- What miso already does
- `appctl`
- Usage
- Deploying a new binary
- Guard notes

## What miso already does

`miso.BootstrapServer` blocks until it receives `SIGINT` or `SIGTERM`, then runs the shutdown hooks
in order and returns from `main` (`miso/app.go`). The whole shutdown is bounded by
`server.graceful-shutdown-time-sec` (default 30s).

Two consequences for the deploy scripts:

- Stop must send `SIGTERM`, not `SIGKILL`, or the hooks never run.
- Only `SIGINT` and `SIGTERM` are trapped. If a `SIGHUP` ever reaches the process it dies without
  running a hook. More commonly the process survives the terminal closing but keeps writing to a
  dead stdout: miso logs to stdout unless `logging.rolling.file` is set, so the logs vanish.

## `appctl`

One script with subcommands, no `.sh` suffix so it reads as a command and is never sourced. Place it
beside the binary; every path resolves from the script's own directory, so it works from `ssh`,
`cron`, or any other working directory.

```bash
#!/usr/bin/env bash
# appctl - start/stop a miso service deployed as a plain binary.

set -euo pipefail

APP="${APP:-app}"                 # binary in this directory; set per project, e.g. APP=bifrostapp
DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
PIDFILE="$DIR/$APP.pid"
LOGFILE="$DIR/$APP.out"
GRACE_SEC="${GRACE_SEC:-30}"      # must be >= server.graceful-shutdown-time-sec

is_ours() {
    local pid="$1" stat cmd
    kill -0 "$pid" 2>/dev/null || return 1
    stat=$(ps -p "$pid" -o stat= 2>/dev/null || true)
    case "$stat" in *Z*) return 1 ;; esac            # zombie: already dead
    cmd=$(ps -p "$pid" -o comm= 2>/dev/null || true)
    case "$cmd" in *"$APP"*) return 0 ;; *) return 1 ;; esac
}

read_pid() {
    [ -f "$PIDFILE" ] || return 1
    local pid
    pid=$(cat "$PIDFILE" 2>/dev/null || true)
    case "$pid" in '' | *[!0-9]*) return 1 ;; esac   # missing or corrupt
    printf '%s' "$pid"
}

cmd_start() {
    local pid
    if pid=$(read_pid) && is_ours "$pid"; then
        echo "Already running: $APP (pid $pid)" >&2
        return 1
    fi
    rm -f "$PIDFILE"                                  # stale
    [ -f "$DIR/$APP" ] || { echo "binary not found: $DIR/$APP" >&2; return 1; }
    [ -x "$DIR/$APP" ] || chmod +x "$DIR/$APP"
    cd "$DIR"
    # nohup + redirect: survive the caller's terminal closing (SIGHUP skips shutdown hooks),
    # and never hold the caller's stdout open.
    nohup "./$APP" >> "$LOGFILE" 2>&1 &
    pid=$!
    echo "$pid" > "$PIDFILE"
    sleep 1
    if ! is_ours "$pid"; then
        echo "Failed to start $APP; last log lines:" >&2
        tail -n 20 "$LOGFILE" >&2 || true
        rm -f "$PIDFILE"
        return 1
    fi
    echo "Started $APP (pid $pid), log: $LOGFILE"
}

cmd_stop() {
    local pid i
    if ! pid=$(read_pid); then
        echo "No pidfile: $PIDFILE" >&2
        return 0
    fi
    if ! is_ours "$pid"; then
        echo "pid $pid is not $APP (stale pidfile), removing $PIDFILE" >&2
        rm -f "$PIDFILE"
        return 0
    fi
    kill -TERM "$pid"
    for ((i = 0; i < GRACE_SEC * 5; i++)); do
        if ! is_ours "$pid"; then
            rm -f "$PIDFILE"
            echo "Stopped $APP (pid $pid)"
            return 0
        fi
        sleep 0.2
    done
    echo "$APP (pid $pid) alive after ${GRACE_SEC}s, sending SIGKILL" >&2
    kill -KILL "$pid" 2>/dev/null || true
    rm -f "$PIDFILE"
    return 1
}

cmd_status() {
    local pid
    if pid=$(read_pid) && is_ours "$pid"; then
        echo "Running: $APP (pid $pid)"
        return 0
    fi
    echo "Not running: $APP"
    return 1
}

case "${1:-}" in
start) cmd_start ;;
stop) cmd_stop ;;
restart) cmd_stop || true; cmd_start ;;
status) cmd_status ;;
*)
    echo "usage: $0 {start|stop|restart|status}" >&2
    exit 2
    ;;
esac
```

## Usage

```bash
./appctl start     # refuses to start if the pidfile's process is still alive
./appctl status
./appctl restart
./appctl stop      # SIGTERM, wait, then SIGKILL after GRACE_SEC

APP=bifrostapp ./appctl start
GRACE_SEC=60 ./appctl stop    # shutdown hooks need longer than 30s
```

The pidfile and the `*.out` log live beside the binary. Keep the binary name at 15 characters or
fewer on Linux: `ps -o comm=` truncates there, and the identity check would stop matching.

## Deploying a new binary

Never overwrite the running executable in place (`scp` straight onto it fails with `ETXTBSY`).
Transfer to a temporary path and `mv` over it — a rename replaces the directory entry and leaves
the running process on its old inode:

```bash
scp bifrostapp server:/tmp/bifrostapp.new
ssh server 'cd /data/apps/bifrost && mv /tmp/bifrostapp.new ./bifrostapp && ./appctl restart'
```

Do the `mv` before `restart`, and `restart` does only stop then start.
Set `APP` in the script (or export it) once, so the deploy line stays short.

## Guard notes

| Guard | Reason |
| --- | --- |
| `nohup` + `>> LOGFILE 2>&1` | unredirected stdout holds the caller's terminal open (a one-shot `ssh host ./appctl start` hangs) and loses every log write once that terminal is gone |
| pid identity check (`ps -o comm=`) | a stale pidfile can name a recycled pid; killing it would hit an unrelated process |
| zombie check (`ps -o stat=`) | `kill -0` and `ps -p` both succeed for a zombie, which reads as "still running" |
| wait loop then `SIGKILL` | `SIGTERM` can be ignored or a hook can hang; a silent pidfile removal leaves a live process |
| `cd "$(dirname "$0")"` | relative paths break under `cron`/`ssh`; stop would say "not found" and start a second instance |
| start refuses when running | prevents a second process competing for the same port |
| tail the log on failed start | port-in-use and config errors otherwise leave no clue |

`GRACE_SEC` must be at least `server.graceful-shutdown-time-sec`, otherwise the script escalates to
`SIGKILL` while miso is still flushing.