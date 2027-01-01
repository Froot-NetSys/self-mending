package pcapanomaly

import (
	"bufio"
	"bytes"
	"errors"
	"fmt"
	"io"
	"os"
	"strconv"
	"strings"
	"time"
)

// IsCacheTrace reports whether path is a cache request trace (ReadCacheTrace)
// rather than a pcap: the .csv extension.
func IsCacheTrace(path string) bool { return strings.HasSuffix(path, ".csv") }

// ReadCacheTrace streams a key-value cache request trace in the open-source
// Twitter cache trace format, one request per line:
//
//	timestamp,key,key_size,value_size,client_id,operation,TTL
//
// with timestamp in whole seconds. Each request is one Event at that second
// whose SourceIP is the cache key (the key mode keys series by it) and whose
// Bytes is key_size + value_size, the bytes the request touches. Returning
// io.EOF from visit stops successfully.
func ReadCacheTrace(path string, visit func(Event) error) error {
	f, err := os.Open(path)
	if err != nil {
		return err
	}
	defer f.Close()
	r := bufio.NewReaderSize(f, 1<<20)
	for line := 1; ; line++ {
		raw, err := r.ReadSlice('\n')
		if errors.Is(err, io.EOF) && len(raw) == 0 {
			return nil
		}
		if err != nil && !errors.Is(err, io.EOF) {
			return fmt.Errorf("line %d: %w", line, err)
		}
		e, perr := parseCacheRequest(bytes.TrimRight(raw, "\r\n"))
		if perr != nil {
			return fmt.Errorf("line %d: %w", line, perr)
		}
		if verr := visit(e); verr != nil {
			if errors.Is(verr, io.EOF) {
				return nil
			}
			return verr
		}
		if errors.Is(err, io.EOF) {
			return nil
		}
	}
}

func parseCacheRequest(line []byte) (Event, error) {
	var f [4][]byte
	rest := line
	for i := range f {
		j := bytes.IndexByte(rest, ',')
		if j < 0 {
			if i < 3 {
				return Event{}, fmt.Errorf("want at least 4 comma-separated fields: %q", line)
			}
			j = len(rest)
		}
		f[i], rest = rest[:j], rest[min(j+1, len(rest)):]
	}
	ts, err := strconv.ParseInt(string(f[0]), 10, 64)
	if err != nil {
		return Event{}, fmt.Errorf("timestamp: %w", err)
	}
	ks, err := strconv.ParseUint(string(f[2]), 10, 64)
	if err != nil {
		return Event{}, fmt.Errorf("key_size: %w", err)
	}
	vs, err := strconv.ParseUint(string(f[3]), 10, 64)
	if err != nil {
		return Event{}, fmt.Errorf("value_size: %w", err)
	}
	return Event{Timestamp: time.Unix(ts, 0).UTC(), SourceIP: string(f[1]), Protocol: "cache", Bytes: ks + vs}, nil
}
