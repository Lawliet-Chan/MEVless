#!/bin/bash
# Compatible with macOS Bash 3.2.
set -euo pipefail
export LC_ALL=C
cd "$(dirname "$0")/.."

die() { echo "$*" >&2; exit 1; }
usage() {
  echo "Usage: $0 [--nodes 4 8 12] [--delay-ms 0 20 50] [--warmup 10] [--blocks 30] [--rate 50] [--repeat 1]"
}
number() {
  [[ $1 =~ ^(0|[1-9][0-9]{0,8})$ ]] && (( $1 >= $2 && $1 <= $3 )) ||
    die "Expected integer $2..$3, got '$1'"
}
nodes="4 8 12"; delays=0; warmup=10; blocks=30; rate=50; repeat=1
while (( $# )); do
  opt=$1; shift
  case "$opt" in
    -h|--help) usage; exit 0 ;;
    --nodes|--delay-ms)
      vals=""
      while (( $# )) && [[ $1 != --* ]]; do
        if [[ $opt == --nodes ]]; then number "$1" 4 64; else number "$1" 0 1000; fi
        if [[ " $vals " != *" $1 "* ]]; then vals="${vals:+$vals }$1"; fi
        shift
      done
      [[ -n $vals ]] || die "Missing values for $opt"
      if [[ $opt == --nodes ]]; then nodes=$vals; else delays=$vals; fi ;;
    --warmup|--blocks|--rate|--repeat)
      (( $# )) || die "Missing value for $opt"
      case "$opt" in
        --warmup) number "$1" 3 999999999; warmup=$1 ;;
        --blocks) number "$1" 1 999999999; blocks=$1 ;;
        --rate) number "$1" 1 1000; rate=$1 ;;
        --repeat) number "$1" 1 999999999; repeat=$1 ;;
      esac
      shift ;;
    *) usage >&2; die "Unknown flag: $opt" ;;
  esac
done

mkdir -p results
out=$(mktemp -d "results/$(date -u +%Y%m%dT%H%M%SZ)-XXXXXX")
echo "Results: $out"
tmp=$(mktemp -d)
trap 'rm -f "$tmp/mevless"; rmdir "$tmp"' EXIT
go build -o "$tmp/mevless" .
cpus=$(getconf _NPROCESSORS_ONLN 2>/dev/null || sysctl -n hw.logicalcpu || echo null)
revision=$(git rev-parse --verify HEAD 2>/dev/null || echo unknown)
json_string() {
  printf '%s' "$1" | awk 'BEGIN{printf "\""} NR>1{printf "\\n"}
    {for(i=1;i<=length;i++){c=substr($0,i,1);if(c=="\\"||c=="\"")printf "\\";if(c!~/[[:cntrl:]]/)printf "%s",c}}
    END{print "\""}'
}
cat > "$out/run.json" <<META
{
  "nodes": [${nodes// /,}], "delay_ms": [${delays// /,}],
  "blocks": $blocks, "warmup": $warmup, "rate": $rate, "repeat": $repeat,
  "go": $(json_string "$(go version)"), "revision": "$revision",
  "os": "$(uname -s)", "arch": "$(uname -m)", "cpu_count": $cpus,
  "gomaxprocs": $(json_string "${GOMAXPROCS:-Go default}")
}
META
echo 'nodes,peer_ms,seed,executed,harness_tps,mean_round_ms,json_bytes,mean_ms,p50_ms,p95_ms,p99_ms' > "$out/summary.csv"

summarize() {
  local dir=$1 stats latency
  stats=$(awk -F, -v w="$warmup" -v b="$blocks" '
    NR==1 {if ($16!="wall_ns" || $13!="round_ns") exit 1; next}
    $1==w {start=$16}
    $1>w && $1<=w+b {n++; tx+=$7; duration+=$13; bytes+=$14; stop=$16}
    END {if(n!=b || !start || stop<=start) exit 1
      printf "%.0f,%.2f,%.3f,%.0f",tx,tx*1e9/(stop-start),duration/n/1e6,bytes}
  ' "$dir/blocks.csv") || die "Invalid block log in $dir"
  # Include drain outcomes for transactions submitted during measurement.
  latency=$(awk -F, -v w="$warmup" -v b="$blocks" -v r="$rate" '
    NR==1 {if($11!="latency_ns") exit 1; next}
    $10!="executed" || $11!~/^[0-9]+$/ {exit 1}
    $3>w && $3<=w+b {print $11}
    END {if(NR-1!=(w+b)*r) exit 1}
  ' "$dir/tx.csv" | sort -n | awk -v n="$((blocks*rate))" '
    {sum+=$1}
    NR==int((50*n+99)/100){p50=$1}
    NR==int((95*n+99)/100){p95=$1}
    NR==int((99*n+99)/100){p99=$1}
    END {if(NR!=n) exit 1
      printf "%.3f,%.3f,%.3f,%.3f",sum/n/1e6,p50/1e6,p95/1e6,p99/1e6}
  ') || die "Invalid or incomplete transaction log in $dir"
  echo "$n,$d,$seed,$stats,$latency" | tee -a "$out/summary.csv"
}

cases=()
for n in $nodes; do
  for d in $delays; do cases+=("$n $d"); done
done
for ((seed=1;seed<=repeat;seed++)); do
  for ((i=0;i<${#cases[@]};i++)); do
    j=$i
    if ((seed%2==0)); then j=$((${#cases[@]}-1-i)); fi
    read -r n d <<< "${cases[$j]}"
    dir="$out/n$n-delay$d-seed$seed"
    mkdir "$dir"
    echo "nodes=$n peer_delay=${d}ms seed=$seed"
    "$tmp/mevless" cluster -nodes "$n" -peer-delay "${d}ms" -blocks "$((warmup+blocks))" \
      -rate "$rate" -seed "$seed" -csv > "$dir/blocks.csv" 2> "$dir/tx.csv" ||
      die "Cluster failed. Inspect $dir/tx.csv"
    summarize "$dir"
  done
done
echo "Summary: $out/summary.csv"
