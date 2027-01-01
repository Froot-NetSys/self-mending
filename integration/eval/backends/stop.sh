#!/usr/bin/env bash
# Tear down the two containers eval/backends/run.sh started. Their data is
# ephemeral (no volumes), so this removes the measurement's TSDBs with them.
set -euo pipefail
DOCKER="${DOCKER:-docker}"
$DOCKER rm -f smi-eval-prom smi-eval-vm >/dev/null 2>&1 || true
echo ">> stopped smi-eval-prom and smi-eval-vm"
