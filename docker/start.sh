#!/bin/sh
set -eu
# Only shape the container's single bridge interface.
set -- delay "${DELAY_MS}ms"
if [ "$JITTER_MS" != 0 ]; then set -- "$@" "${JITTER_MS}ms" distribution normal; fi
if [ "$LOSS_PCT" != 0 ]; then set -- "$@" loss "${LOSS_PCT}%"; fi
if [ "$MBIT" != 0 ]; then set -- "$@" rate "${MBIT}mbit"; fi
tc qdisc replace dev eth0 root netem limit 10000 "$@"
tc qdisc show dev eth0 | grep -q netem
if [ "$ROLE" = client ]; then
  ping -c 4 -W 2 node0 > /tmp/probe.txt || exit 1
fi
exec mevless wan
