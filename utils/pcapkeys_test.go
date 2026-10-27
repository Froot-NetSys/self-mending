package main

import (
	"bufio"
	"bytes"
	"encoding/binary"
	"fmt"
	"strings"
	"testing"
	"time"
)

func TestExtractKeysTimestampCutoff(t *testing.T) {
	for _, format := range []struct {
		name  string
		order binary.ByteOrder
		unit  time.Duration
	}{
		{"little-endian microseconds", binary.LittleEndian, time.Microsecond},
		{"big-endian microseconds", binary.BigEndian, time.Microsecond},
		{"little-endian nanoseconds", binary.LittleEndian, time.Nanosecond},
		{"big-endian nanoseconds", binary.BigEndian, time.Nanosecond},
	} {
		t.Run(format.name, func(t *testing.T) {
			// Nanosecond captures also exercise a cutoff not representable in
			// microseconds. A packet exactly at the cutoff must be included.
			cutoff := time.Date(2020, 1, 1, 0, 0, 0, 500_000_000, time.UTC)
			if format.unit == time.Nanosecond {
				cutoff = cutoff.Add(time.Nanosecond)
			}
			var capture bytes.Buffer
			magic := uint32(0xa1b2c3d4)
			if format.unit == time.Nanosecond {
				magic = 0xa1b23c4d
			}
			for _, value := range []any{magic, uint16(2), uint16(4), uint32(0), uint32(0), uint32(65535), uint32(1)} {
				if err := binary.Write(&capture, format.order, value); err != nil {
					t.Fatal(err)
				}
			}
			for i := 0; i < 3; i++ {
				packet := make([]byte, 42) // Ethernet, IPv4, UDP.
				binary.BigEndian.PutUint16(packet[12:14], 0x0800)
				packet[14], packet[23] = 0x45, 17
				binary.BigEndian.PutUint16(packet[16:18], 28)
				copy(packet[26:30], []byte{10, 0, 0, 1})
				copy(packet[30:34], []byte{10, 0, 0, 2})
				binary.BigEndian.PutUint16(packet[34:36], uint16(1000+i))
				binary.BigEndian.PutUint16(packet[36:38], 2000)
				binary.BigEndian.PutUint16(packet[38:40], 8)
				timestamp := cutoff.Add(time.Duration(i-1) * format.unit)
				for _, value := range []uint32{uint32(timestamp.Unix()), uint32(time.Duration(timestamp.Nanosecond()) / format.unit), uint32(len(packet)), uint32(len(packet))} {
					if err := binary.Write(&capture, format.order, value); err != nil {
						t.Fatal(err)
					}
				}
				capture.Write(packet)
			}
			fields, err := parseFieldList("five_tuple")
			if err != nil {
				t.Fatal(err)
			}
			for _, filtered := range []bool{false, true} {
				t.Run(fmt.Sprintf("filtered=%v", filtered), func(t *testing.T) {
					var start time.Time
					wantWritten, wantSkipped := uint64(3), uint64(0)
					if filtered {
						start, err = time.Parse(time.RFC3339Nano, cutoff.Format(time.RFC3339Nano))
						if err != nil {
							t.Fatal(err)
						}
						wantWritten, wantSkipped = 2, 1
					}
					var output bytes.Buffer
					writer := bufio.NewWriter(&output)
					read, written, unique, skipped, err := extractKeys(bytes.NewReader(capture.Bytes()), writer, fields, ",", 0, start, 0)
					if err != nil {
						t.Fatal(err)
					}
					if err := writer.Flush(); err != nil {
						t.Fatal(err)
					}
					if read != 3 || written != wantWritten || unique != wantWritten || skipped != wantSkipped {
						t.Fatalf("read=%d written=%d unique=%d skipped=%d; want 3/%d/%d/%d", read, written, unique, skipped, wantWritten, wantWritten, wantSkipped)
					}
					if filtered && output.String() != "10.0.0.1,10.0.0.2,1001,2000,17\n10.0.0.1,10.0.0.2,1002,2000,17\n" {
						t.Fatalf("cutoff retained incorrect keys: %q", output.String())
					}
					if uint64(len(strings.Fields(output.String()))) != wantWritten {
						t.Fatal("output key count differs from extraction count")
					}
				})
			}
		})
	}
}
