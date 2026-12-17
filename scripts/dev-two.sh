#!/bin/bash

set -e

# Launches two tranceport instances on this machine for local testing.
# Instance A uses the normal data directory and port; instance B uses its own
# data directory and port, so it has a separate identity and paired-device list.
# Usage: scripts/dev-two.sh [path-to-binary]

root_dir="$(dirname "$(dirname "$(readlink -f "$0")")")"
binary="${1:-$root_dir/build/bin/tranceport}"
data_dir_b="${TRANCEPORT_DEV_DIR:-/tmp/tranceport-dev-b}"
port_b="${TRANCEPORT_DEV_PORT:-48201}"
pids=()

function stop_all() {
  local pid

  for pid in "${pids[@]}"; do
    kill "$pid" 2> /dev/null || true
  done
}

function main() {
  if [[ ! -x "$binary" ]]; then
    echo "Error: binary not found at $binary (run 'task build:linux' first)"
    exit 1
  fi

  mkdir -p "$data_dir_b"
  trap stop_all EXIT INT TERM

  echo "Instance A: default data dir, port ${TRANCEPORT_PORT:-48200}"
  "$binary" &
  pids+=("$!")

  echo "Instance B: $data_dir_b, port $port_b"
  TRANCEPORT_DATA_DIR="$data_dir_b" TRANCEPORT_PORT="$port_b" "$binary" &
  pids+=("$!")

  wait
}

main
