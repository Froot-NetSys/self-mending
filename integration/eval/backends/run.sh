#!/usr/bin/env bash
# Stand up the two real backends Figure 2d measures exact evaluation against:
#
#   figure2 -backends ... --remote_write--> Prometheus (:9090)
#                         --remote_write--> VictoriaMetrics (:8428)
#                                                 |
#                         <---- /api/v1/query -----+
#
# Both speak the SAME two endpoints -- Prometheus remote_write on
# /api/v1/write and the Prometheus query API on /api/v1/query -- which is the
# whole reason one harness serves both. Nothing
# VictoriaMetrics-specific is configured beyond a different port.
#
# Prometheus runs as prom/prometheus:latest on host networking with
# --web.enable-remote-write-receiver, and scrapes nothing -- the harness is
# the sole writer.
#
# Requires: docker. Set DOCKER=sudo\ docker if your daemon needs it.
set -euo pipefail
DIR="$(cd "$(dirname "$0")" && pwd)"
DOCKER="${DOCKER:-docker}"

PROM_PORT="${PROM_PORT:-9090}"
VM_PORT="${VM_PORT:-8428}"

echo ">> removing any previous containers"
$DOCKER rm -f smi-eval-prom smi-eval-vm >/dev/null 2>&1 || true

echo ">> starting Prometheus (:$PROM_PORT, remote-write receiver enabled, no scrape targets)"
$DOCKER run -d --name smi-eval-prom --network host \
  -v "$DIR/prometheus.yml:/etc/prometheus/prometheus.yml:ro" \
  prom/prometheus:latest \
  --config.file=/etc/prometheus/prometheus.yml \
  --web.listen-address="0.0.0.0:$PROM_PORT" \
  --web.enable-remote-write-receiver >/dev/null

echo ">> starting VictoriaMetrics (:$VM_PORT, stock single-node image)"
$DOCKER run -d --name smi-eval-vm --network host \
  victoriametrics/victoria-metrics:latest \
  -httpListenAddr=":$VM_PORT" \
  -retentionPeriod=1d >/dev/null

echo -n ">> waiting for both to answer /api/v1/query"
for _ in $(seq 1 60); do
  if curl -sf "http://localhost:$PROM_PORT/api/v1/query?query=1" >/dev/null 2>&1 &&
     curl -sf "http://localhost:$VM_PORT/api/v1/query?query=1" >/dev/null 2>&1; then
    echo " ok"
    echo ">> up. Now run, from the repo root:"
    echo "   go run ./eval/cmd/figure2 -in-process=false \\"
    echo "     -backends prometheus,victoriametrics \\"
    echo "     -backends-out eval/results/figure2/figure2_backends.csv"
    echo ">> tear down with eval/backends/stop.sh"
    exit 0
  fi
  echo -n .
  sleep 1
done
echo
echo "!! one of the backends never came up; check '$DOCKER logs smi-eval-prom' / '$DOCKER logs smi-eval-vm'" >&2
exit 1
