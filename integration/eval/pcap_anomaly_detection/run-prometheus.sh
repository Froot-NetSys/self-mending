#!/usr/bin/env bash
set -euo pipefail

script_dir=$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)
prom_data_dir=${PROM_DATA_DIR:-"$script_dir/.prometheus-data/$(date -u +%Y%m%dT%H%M%SZ)"}
mkdir -p "$prom_data_dir"
chmod 0777 "$prom_data_dir"
docker rm -f smi-mawi-prometheus >/dev/null 2>&1 || true
docker run -d --name smi-mawi-prometheus \
  -p 9090:9090 \
  -v "$script_dir/prometheus.yml:/etc/prometheus/prometheus.yml:ro" \
  -v "$prom_data_dir:/prometheus" \
  prom/prometheus:v3.14.0 \
  --config.file=/etc/prometheus/prometheus.yml \
  --storage.tsdb.path=/prometheus \
  --web.enable-remote-write-receiver
echo "PROM_DATA_DIR=$prom_data_dir"
