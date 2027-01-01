#!/usr/bin/env bash
# Reverse direction of restore_prometheus_patches.sh -- folds
# `git status`-modified files in the prometheus submodule back into
# prometheus-patch/. Use after editing files directly in the submodule
# (e.g. while debugging) to capture the changes into the canonical patch
# tree.
#
# Skips deletions; uses `git status --porcelain` so unrelated untracked
# files in the submodule (e.g. build artifacts) are NOT copied unless the
# submodule actually tracks them.
set -euo pipefail

ROOT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
SRC_PROMETHEUS="${ROOT_DIR}/prometheus"
DEST_DIR="${ROOT_DIR}/prometheus-patch"

copy_path() {
	local src="$1"
	local dest="$2"

	if [[ -d "${src}" ]]; then
		mkdir -p "${dest}"
		cp -R "${src}/." "${dest}/"
		echo "Copied directory: ${dest}"
	elif [[ -f "${src}" ]]; then
		mkdir -p "$(dirname "${dest}")"
		cp "${src}" "${dest}"
		echo "Copied file: ${dest}"
	else
		echo "Skipping ${src} (not found)"
	fi
}

ensure_git_repo() {
	local repo_dir="$1"

	if [[ ! -d "${repo_dir}" ]]; then
		echo "Source repo not found at ${repo_dir}" >&2
		exit 1
	fi

	if ! git -C "${repo_dir}" -c safe.directory="${repo_dir}" rev-parse --is-inside-work-tree >/dev/null 2>&1; then
		echo "Directory ${repo_dir} is not a git repository (did you check out the prometheus source?)" >&2
		exit 1
	fi
}

backup_repo() {
	local repo_dir="$1"
	local dest_dir="$2"

	ensure_git_repo "${repo_dir}"

	mapfile -t CHANGED < <(git -C "${repo_dir}" -c safe.directory="${repo_dir}" status --porcelain)

	if [[ ${#CHANGED[@]} -eq 0 ]]; then
		echo "No modified files detected in ${repo_dir}"
		return
	fi

	for entry in "${CHANGED[@]}"; do
		local status="${entry:0:2}"
		local path="${entry:3}"

		if [[ "${status}" =~ ^D ]]; then
			continue
		fi

		if [[ "${path}" == *" -> "* ]]; then
			path="${path##* -> }"
		fi

		# go.mod/go.sum at the submodule root are real Prometheus module
		# files (e.g. touched by `go mod tidy` while testing), never part of
		# the topk_over_time overlay -- backing them up would later have
		# restore_prometheus_patches.sh clobber the real submodule go.mod
		# with a stale copy of its own dependency list.
		if [[ "${path}" == "go.mod" || "${path}" == "go.sum" ]]; then
			continue
		fi

		local src_path="${repo_dir}/${path}"
		local dest_path="${dest_dir}/${path}"
		copy_path "${src_path}" "${dest_path}"
	done

	echo "Copied ${#CHANGED[@]} changed paths into ${dest_dir}"
}

backup_repo "${SRC_PROMETHEUS}" "${DEST_DIR}"
