#!/usr/bin/env bash
# Stage prometheus-patch/ onto the prometheus submodule's working tree, and
# point its own go.mod at the sibling sketchcache module.
#
# The patch tree under prometheus-patch/ is the source-of-truth for files we
# add topk_over_time's native engine support to in upstream Prometheus at
# v0.312.0 (promql/parser/functions.go, promql/functions.go, promql/engine.go,
# util/annotations/annotations.go), and, separately, the in-engine
# self-mending sketch cache (promql/sketchcache.go, further edits to
# promql/engine.go). Those files are committed in this repo; the submodule is
# at a clean upstream tag and should NOT carry committed patches (we don't
# push them to the upstream repo). This script copies patch-tree files into
# the submodule's working tree at build time so go.mod's
# `replace github.com/prometheus/prometheus => ./prometheus` directive
# resolves to a prometheus that understands both.
#
# Idempotent: re-running overwrites destination files in place and re-applies
# the go.mod replace (a no-op if already present).
set -euo pipefail

ROOT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
SRC_ROOT="${ROOT_DIR}/prometheus-patch"
DEST_ROOT="${ROOT_DIR}/prometheus"

restore_repo() {
	local patch_dir="$1"
	local repo_dir="$2"

	if [[ ! -d "${patch_dir}" ]]; then
		echo "Source directory ${patch_dir} does not exist" >&2
		exit 1
	fi

	if [[ ! -d "${repo_dir}" ]]; then
		echo "Destination repo ${repo_dir} does not exist" >&2
		exit 1
	fi

	local restored=0
	while IFS= read -r -d '' file; do
		local rel_path="${file#"${patch_dir}/"}"

		# go.mod/go.sum directly under the patch tree's own root belong to the
		# throwaway module that keeps `go build ./...` from the parent repo
		# out of prometheus-patch/ itself -- they are tooling metadata, not
		# part of the overlay, and must never be copied onto the submodule.
		if [[ "${rel_path}" == "go.mod" || "${rel_path}" == "go.sum" ]]; then
			continue
		fi

		local dest_path="${repo_dir}/${rel_path}"

		mkdir -p "$(dirname "${dest_path}")"
		cp "${file}" "${dest_path}"
		restored=$((restored + 1))
	done < <(find "${patch_dir}" -type f -print0)

	if (( restored == 0 )); then
		echo "No files to restore from ${patch_dir}"
	else
		echo "Restored ${restored} file(s) into ${repo_dir}"
	fi
}

restore_repo "${SRC_ROOT}" "${DEST_ROOT}"

# The prometheus submodule's own go.mod has no knowledge of sketchcache;
# point it at the sibling sketchcache module, and at the self-mending library
# in the parent directory, so promql/sketchcache.go's import resolves to this
# checkout.
(cd "${DEST_ROOT}" && go mod edit \
	-require=github.com/froot-netsys/self-mending/integration/sketchcache@v0.0.0-00010101000000-000000000000 \
	-replace github.com/froot-netsys/self-mending/integration/sketchcache="${ROOT_DIR}/sketchcache" \
	-replace github.com/froot-netsys/self-mending="${ROOT_DIR}/..")
