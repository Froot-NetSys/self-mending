module github.com/froot-netsys/self-mending/integration

go 1.25.6

require (
	github.com/froot-netsys/self-mending/integration/sketchcache v0.0.0-00010101000000-000000000000
	github.com/golang/snappy v1.0.0
	github.com/google/gopacket v1.1.19
	github.com/prometheus/prometheus v0.312.0
)

// Local, patched checkout that adds native topk_over_time support; see
// prometheus-patch/ and restore_prometheus_patches.sh.
replace github.com/prometheus/prometheus => ./prometheus

replace github.com/froot-netsys/self-mending/integration/sketchcache => ./sketchcache

require (
	github.com/cespare/xxhash/v2 v2.3.0 // indirect
	github.com/colega/zeropool v0.0.0-20230505084239-6fb4a4f75381 // indirect
	github.com/froot-netsys/self-mending v0.0.0-20261124164507-4ba9fb941651 // indirect
	github.com/gogo/protobuf v1.3.2 // indirect
	github.com/grafana/regexp v0.0.0-20250905093917-f7b3be9d1853 // indirect
	github.com/prometheus/client_model v0.6.2 // indirect
	github.com/prometheus/common v0.67.5 // indirect
	go.yaml.in/yaml/v2 v2.4.4 // indirect
	golang.org/x/net v0.55.0 // indirect
	golang.org/x/sys v0.45.0 // indirect
	golang.org/x/text v0.37.0 // indirect
	google.golang.org/protobuf v1.36.11 // indirect
)

replace github.com/froot-netsys/self-mending => ../
