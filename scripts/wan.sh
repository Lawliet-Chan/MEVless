#!/bin/bash
set -euo pipefail
cd "$(dirname "$0")/.."
profile=${1:-local}
if (( $# )); then shift; fi
if (( $# == 0 )); then set -- 4 8 12; fi
for n in "$@"; do
  [[ $n =~ ^(4|8|12)$ ]] || { echo "Usage: $0 PROFILE [4 8 12]" >&2; exit 2; }
done
read -r name delay jitter loss mbit <<< "$(awk -v p="$profile" '$1==p && NF==5 {print;exit}' docker/profiles.tsv)"
[[ -n $name ]] || { echo "Unknown profile; see docker/profiles.tsv" >&2; exit 2; }
export BLOCKS=${BLOCKS:-20} RATE=${RATE:-20} SLOT_MS=${SLOT_MS:-1000} WINDOW=${WINDOW:-4} FINALITY=${FINALITY:-1}
mkdir -p results
out=$(mktemp -d "results/wan-$(date -u +%Y%m%dT%H%M%SZ)-XXXXXX")
echo "Results: $out"
docker build -q -f docker/Dockerfile . > "$out/image"
image=$(tail -1 "$out/image")
docker version > "$out/docker.txt"
git rev-parse HEAD > "$out/revision" 2>/dev/null || true
network=
containers=""
cleanup(){
  for id in $containers; do docker rm -f "$id" >/dev/null || true; done
  if [[ -n $network ]]; then docker network rm "$network" >/dev/null || true; fi
  network=; containers=""
}
trap cleanup EXIT
trap 'exit 130' INT TERM
for n in "$@"; do
  dir="$out/n$n"
  mkdir "$dir"
  echo "$name $n nodes, one-way delay ${delay}ms"
  network=$(docker network create --internal "mevless-${out##*/}-$n")
  export TOKEN=$(od -An -N32 -tx1 /dev/urandom | tr -d ' \n')
  [[ ${#TOKEN} == 64 ]]
  export PEERS=""
  for ((i=0;i<n;i++)); do PEERS="${PEERS:+$PEERS,}http://node$i:8080"; done
  options=(--network "$network" --cap-add NET_ADMIN -e TOKEN -e PEERS
    -e DELAY_MS="$delay" -e JITTER_MS="$jitter" -e LOSS_PCT="$loss" -e MBIT="$mbit")
  echo "nodes=$n profile=$name delay_ms=$delay jitter_ms=$jitter loss_pct=$loss mbit=$mbit blocks=$BLOCKS rate=$RATE slot_ms=$SLOT_MS window=$WINDOW finality=$FINALITY" > "$dir/config.txt"
  for ((i=0;i<n;i++)); do
    id=$(docker run -d "${options[@]}" --network-alias "node$i" -e ROLE=node -e NODE_ID="$i" "$image")
    containers="$containers $id"
    for attempt in {1..30}; do
      if docker exec "$id" nc -z 127.0.0.1 8080 2>/dev/null; then break; fi
      if [[ $(docker inspect -f '{{.State.Running}}' "$id") != true || $attempt == 30 ]]; then
        docker logs "$id" >&2; echo "Check Docker kernel netem support" >&2; exit 1
      fi
      sleep 0.2
    done
  done
  client=$(docker create "${options[@]}" -e ROLE=client -e BLOCKS -e RATE -e SLOT_MS -e WINDOW -e FINALITY "$image")
  containers="$containers $client"
  docker start -a "$client" > "$dir/blocks.csv" 2> "$dir/tx.csv" || { cat "$dir/tx.csv" >&2; exit 1; }
  [[ $(docker inspect -f '{{.State.ExitCode}}' "$client") == 0 ]] || { cat "$dir/tx.csv" >&2; exit 1; }
  docker cp "$client:/tmp/probe.txt" "$dir/probe.txt"
  docker cp "$client:/tmp/client_bytes" "$dir/client_bytes"
  for id in $containers; do
    if [[ $id != "$client" ]]; then docker exec "$id" tc -s qdisc show dev eth0 >> "$dir/qdisc.txt"; fi
  done
  awk -F, 'NR>1 {count[$6]++} END {for(k in count)print k,count[k]}' "$dir/tx.csv" | tee "$dir/outcomes.txt"
  cleanup
done
