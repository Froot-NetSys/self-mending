package main

import (
	"bufio"
	"compress/gzip"
	"encoding/binary"
	"errors"
	"flag"
	"fmt"
	"io"
	"net"
	"os"
	"path/filepath"
	"strconv"
	"strings"
)

const maxCapturedPacket = 64 << 20

type packetFields struct {
	srcIP, dstIP     net.IP
	srcPort, dstPort uint16
	protocol         uint8
	hasPorts         bool
}

func main() {
	input := flag.String("in", "", "input .pcap or .pcap.gz file (required)")
	output := flag.String("out", "", "output text file (default: <input>.keys.txt)")
	fieldsFlag := flag.String("fields", "five_tuple", "comma-separated key fields, or ip_pair/five_tuple")
	separator := flag.String("separator", ",", "separator between key fields")
	limit := flag.Uint64("limit", 0, "maximum keys to write; 0 writes all keys")
	flag.Parse()

	if *input == "" {
		flag.Usage()
		os.Exit(2)
	}

	fields, err := parseFieldList(*fieldsFlag)
	if err != nil {
		fatal(err)
	}
	if *output == "" {
		*output = defaultOutputPath(*input)
	}
	if samePath(*input, *output) {
		fatal(errors.New("input and output paths must be different"))
	}

	read, closeInput, err := openCapture(*input)
	if err != nil {
		fatal(err)
	}
	defer closeInput()

	out, err := os.Create(*output)
	if err != nil {
		fatal(fmt.Errorf("create output: %w", err))
	}
	writer := bufio.NewWriterSize(out, 1<<20)

	readPackets, written, unique, skipped, err := extractKeys(read, writer, fields, *separator, *limit)
	if flushErr := writer.Flush(); err == nil {
		err = flushErr
	}
	if closeErr := out.Close(); err == nil {
		err = closeErr
	}
	if err != nil {
		fatal(err)
	}

	fmt.Fprintf(
		os.Stderr,
		"unique keys: %d\ntotal stream length: %d\nread packets: %d\nskipped packets: %d\n",
		unique,
		written,
		readPackets,
		skipped,
	)
}

func parseFieldList(value string) ([]string, error) {
	switch strings.ToLower(strings.TrimSpace(value)) {
	case "ip_pair":
		return []string{"src_ip", "dst_ip"}, nil
	case "five_tuple":
		return []string{"src_ip", "dst_ip", "src_port", "dst_port", "protocol"}, nil
	}

	parts := strings.Split(value, ",")
	fields := make([]string, 0, len(parts))
	for _, part := range parts {
		field := strings.ToLower(strings.TrimSpace(part))
		switch field {
		case "src_ip", "dst_ip", "src_port", "dst_port", "protocol":
			fields = append(fields, field)
		default:
			return nil, fmt.Errorf("unsupported key field %q", field)
		}
	}
	if len(fields) == 0 {
		return nil, errors.New("at least one key field is required")
	}
	return fields, nil
}

func defaultOutputPath(input string) string {
	path := strings.TrimSuffix(input, ".gz")
	path = strings.TrimSuffix(path, ".pcap")
	return path + ".keys.txt"
}

func samePath(a, b string) bool {
	absA, errA := filepath.Abs(a)
	absB, errB := filepath.Abs(b)
	return errA == nil && errB == nil && strings.EqualFold(filepath.Clean(absA), filepath.Clean(absB))
}

func openCapture(path string) (io.Reader, func(), error) {
	file, err := os.Open(path)
	if err != nil {
		return nil, func() {}, fmt.Errorf("open capture: %w", err)
	}

	buffered := bufio.NewReaderSize(file, 1<<20)
	magic, err := buffered.Peek(2)
	if err != nil {
		file.Close()
		return nil, func() {}, fmt.Errorf("read capture: %w", err)
	}
	if magic[0] != 0x1f || magic[1] != 0x8b {
		return buffered, func() { _ = file.Close() }, nil
	}

	gz, err := gzip.NewReader(buffered)
	if err != nil {
		file.Close()
		return nil, func() {}, fmt.Errorf("open gzip stream: %w", err)
	}
	return gz, func() {
		_ = gz.Close()
		_ = file.Close()
	}, nil
}

func extractKeys(r io.Reader, w *bufio.Writer, fields []string, separator string, limit uint64) (readPackets, written, unique, skipped uint64, resultErr error) {
	order, linkType, err := readPCAPHeader(r)
	if err != nil {
		return 0, 0, 0, 0, err
	}
	if linkType != 1 {
		return 0, 0, 0, 0, fmt.Errorf("unsupported PCAP link type %d; only Ethernet (1) is supported", linkType)
	}

	header := make([]byte, 16)
	var packet []byte
	uniqueKeys := make(map[string]struct{})
	for limit == 0 || written < limit {
		_, err := io.ReadFull(r, header)
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return readPackets, written, uint64(len(uniqueKeys)), skipped, fmt.Errorf("read packet header: %w", err)
		}

		capturedLength := order.Uint32(header[8:12])
		if capturedLength > maxCapturedPacket {
			return readPackets, written, uint64(len(uniqueKeys)), skipped, fmt.Errorf("invalid captured packet length %d", capturedLength)
		}
		if cap(packet) < int(capturedLength) {
			packet = make([]byte, capturedLength)
		} else {
			packet = packet[:capturedLength]
		}
		if _, err := io.ReadFull(r, packet); err != nil {
			return readPackets, written, uint64(len(uniqueKeys)), skipped, fmt.Errorf("read packet data: %w", err)
		}
		readPackets++

		decoded, ok := decodeEthernetPacket(packet)
		if !ok {
			skipped++
			continue
		}
		key, ok := makeKey(decoded, fields, separator)
		if !ok {
			skipped++
			continue
		}
		if _, err := w.WriteString(key + "\n"); err != nil {
			return readPackets, written, uint64(len(uniqueKeys)), skipped, fmt.Errorf("write key: %w", err)
		}
		uniqueKeys[key] = struct{}{}
		written++
	}
	return readPackets, written, uint64(len(uniqueKeys)), skipped, nil
}

func readPCAPHeader(r io.Reader) (binary.ByteOrder, uint32, error) {
	header := make([]byte, 24)
	if _, err := io.ReadFull(r, header); err != nil {
		return nil, 0, fmt.Errorf("read PCAP header: %w", err)
	}

	var order binary.ByteOrder
	switch string(header[:4]) {
	case "\xd4\xc3\xb2\xa1", "\x4d\x3c\xb2\xa1":
		order = binary.LittleEndian
	case "\xa1\xb2\xc3\xd4", "\xa1\xb2\x3c\x4d":
		order = binary.BigEndian
	default:
		return nil, 0, errors.New("input is not a classic PCAP file")
	}
	return order, order.Uint32(header[20:24]), nil
}

func decodeEthernetPacket(packet []byte) (packetFields, bool) {
	if len(packet) < 14 {
		return packetFields{}, false
	}
	offset := 14
	etherType := binary.BigEndian.Uint16(packet[12:14])
	for etherType == 0x8100 || etherType == 0x88a8 || etherType == 0x9100 {
		if len(packet) < offset+4 {
			return packetFields{}, false
		}
		etherType = binary.BigEndian.Uint16(packet[offset+2 : offset+4])
		offset += 4
	}

	switch etherType {
	case 0x0800:
		return decodeIPv4(packet[offset:])
	case 0x86dd:
		return decodeIPv6(packet[offset:])
	default:
		return packetFields{}, false
	}
}

func decodeIPv4(packet []byte) (packetFields, bool) {
	if len(packet) < 20 || packet[0]>>4 != 4 {
		return packetFields{}, false
	}
	headerLength := int(packet[0]&0x0f) * 4
	if headerLength < 20 || len(packet) < headerLength {
		return packetFields{}, false
	}

	decoded := packetFields{
		srcIP:    net.IP(packet[12:16]),
		dstIP:    net.IP(packet[16:20]),
		protocol: packet[9],
	}
	fragmentOffset := binary.BigEndian.Uint16(packet[6:8]) & 0x1fff
	if fragmentOffset == 0 {
		decodePorts(packet[headerLength:], &decoded)
	}
	return decoded, true
}

func decodeIPv6(packet []byte) (packetFields, bool) {
	if len(packet) < 40 || packet[0]>>4 != 6 {
		return packetFields{}, false
	}
	decoded := packetFields{
		srcIP: net.IP(packet[8:24]),
		dstIP: net.IP(packet[24:40]),
	}

	nextHeader, offset, firstFragment := packet[6], 40, true
	for {
		switch nextHeader {
		case 0, 43, 60:
			if len(packet) < offset+2 {
				return packetFields{}, false
			}
			extensionLength := (int(packet[offset+1]) + 1) * 8
			if len(packet) < offset+extensionLength {
				return packetFields{}, false
			}
			nextHeader, offset = packet[offset], offset+extensionLength
		case 44:
			if len(packet) < offset+8 {
				return packetFields{}, false
			}
			firstFragment = binary.BigEndian.Uint16(packet[offset+2:offset+4])&0xfff8 == 0
			nextHeader, offset = packet[offset], offset+8
		case 51:
			if len(packet) < offset+2 {
				return packetFields{}, false
			}
			extensionLength := (int(packet[offset+1]) + 2) * 4
			if len(packet) < offset+extensionLength {
				return packetFields{}, false
			}
			nextHeader, offset = packet[offset], offset+extensionLength
		default:
			decoded.protocol = nextHeader
			if firstFragment && offset <= len(packet) {
				decodePorts(packet[offset:], &decoded)
			}
			return decoded, true
		}
	}
}

func decodePorts(payload []byte, decoded *packetFields) {
	if decoded.protocol != 6 && decoded.protocol != 17 && decoded.protocol != 132 {
		return
	}
	if len(payload) < 4 {
		return
	}
	decoded.srcPort = binary.BigEndian.Uint16(payload[0:2])
	decoded.dstPort = binary.BigEndian.Uint16(payload[2:4])
	decoded.hasPorts = true
}

func makeKey(packet packetFields, fields []string, separator string) (string, bool) {
	parts := make([]string, 0, len(fields))
	for _, field := range fields {
		switch field {
		case "src_ip":
			parts = append(parts, packet.srcIP.String())
		case "dst_ip":
			parts = append(parts, packet.dstIP.String())
		case "src_port":
			if !packet.hasPorts {
				return "", false
			}
			parts = append(parts, strconv.FormatUint(uint64(packet.srcPort), 10))
		case "dst_port":
			if !packet.hasPorts {
				return "", false
			}
			parts = append(parts, strconv.FormatUint(uint64(packet.dstPort), 10))
		case "protocol":
			parts = append(parts, strconv.FormatUint(uint64(packet.protocol), 10))
		}
	}
	return strings.Join(parts, separator), true
}

func fatal(err error) {
	fmt.Fprintln(os.Stderr, "pcapkeys:", err)
	os.Exit(1)
}
