#!/usr/bin/env bash
# Builds a release of this repo for Linux and installs it on a host set up as readme.md's
# "On a host of its own" describes (the groddle user, /opt/groddle-realtime, /etc/groddle/realtime.secret,
# the systemd unit). The build comes from a temporary worktree of the ref, never the working tree,
# and /healthz then reports the ref as its version.
# With players online the running server is told first (SIGUSR1, restart_notice.go): they see a 30 second
# countdown, nothing new starts, and the restart waits for it. With nobody online it restarts at once, and so
# it does when the running server is from before the notice. NOW=1 skips the countdown (a server in trouble).
# Usage: deploy/install-remote.sh <user@host> <tag>     e.g. deploy/install-remote.sh root@<host> v0.2.0
set -euo pipefail
host=${1:?usage: deploy/install-remote.sh <user@host> <tag>}
ref=${2:?usage: deploy/install-remote.sh <user@host> <tag>}
repo=$(cd "$(dirname "$0")/.." && pwd)
commit=$(git -C "$repo" rev-parse --verify "$ref^{commit}")
version=$(git -C "$repo" describe --tags --always "$commit")
tmp=$(mktemp -d)
trap 'git -C "$repo" worktree remove --force "$tmp/src" >/dev/null 2>&1 || true; rm -rf "$tmp"' EXIT
git -C "$repo" worktree add --detach --quiet "$tmp/src" "$commit"
(cd "$tmp/src" && GOOS=linux GOARCH=amd64 CGO_ENABLED=0 go build -trimpath -ldflags "-s -w -X main.version=$version" -o "$tmp/groddle-realtime" .)
# A drop-in that replaces ExecStart keeps an old flag list: new state files then default to read-only /etc.
if ssh "$host" 'grep -ls "^ExecStart=" /etc/systemd/system/groddle-realtime.service.d/*.conf 2>/dev/null' | grep -q .; then
	echo "a drop-in in /etc/systemd/system/groddle-realtime.service.d/ replaces ExecStart: move its flags to Environment=GRODDLE_REALTIME_EXTRA=..." >&2
	exit 1
fi
scp -q "$tmp/groddle-realtime" "$host:/opt/groddle-realtime/groddle-realtime.new"
scp -q "$tmp/src/deploy/groddle-realtime.service" "$host:/etc/systemd/system/groddle-realtime.service"
# Everything is in place, so from here only the restart is left: tell the players and wait it out. One script on
# the host looks and signals, so the signal only ever goes to a server that just said it knows it ("notice" in
# /healthz): it would end an older one on the spot. It prints how many players and the seconds to wait.
if [ "${NOW:-}" != 1 ]; then
	told=$(ssh "$host" sh -s <<'REMOTE' || true
health() { curl -s -m 5 http://127.0.0.1:8793/healthz || true; }
field() { sed -n "s/.*\"$1\":\([0-9][0-9]*\).*/\1/p"; }
h=$(health)
players=$(printf '%s\n' "$h" | field players)
[ "${players:-0}" -gt 0 ] || { echo "0 0"; exit 0; }
[ -n "$(printf '%s\n' "$h" | field notice)" ] || { echo "$players old"; exit 0; }
pid=$(systemctl show -p MainPID --value groddle-realtime)
[ "${pid:-0}" -gt 1 ] && kill -USR1 "$pid" || { echo "$players 0"; exit 0; }
sleep 1
echo "$players $(health | field restarting)"
REMOTE
	)
	read -r players left <<<"${told:-}" || true
	case "${players:-}:${left:-}" in
		:*) echo "could not ask $host who is online: restarting without a notice" >&2 ;;
		0:*) echo "nobody online on $host: restarting now" ;;
		*:old) echo "$players online, but the running server is from before the restart notice: restarting now" ;;
		*:[1-9] | *:[1-5][0-9]) echo "$players online and told: restarting in $left seconds"; sleep "$left" ;;
		*) echo "$players online, but the server did not take the notice: restarting now" >&2 ;;
	esac
fi
ssh "$host" 'chmod 0755 /opt/groddle-realtime/groddle-realtime.new \
	&& mv /opt/groddle-realtime/groddle-realtime.new /opt/groddle-realtime/groddle-realtime \
	&& systemctl daemon-reload && systemctl restart groddle-realtime && sleep 2 \
	&& systemctl is-active groddle-realtime && curl -s http://127.0.0.1:8793/healthz && echo'
echo "installed $version ($(git -C "$repo" rev-parse --short "$commit")) on $host"
