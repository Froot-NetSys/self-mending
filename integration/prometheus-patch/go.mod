// This directory is a version-controlled staging tree, not buildable Go
// source: restore_prometheus_patches.sh copies its files onto the prometheus
// submodule's working tree before building. This throwaway module keeps
// `go build ./...` / `go vet ./...` from the repo root out of it.
module github.com/froot-netsys/self-mending/integration/prometheus-patch

go 1.25.6
