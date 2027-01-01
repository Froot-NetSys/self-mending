// Package anomaly contains the MAWI traffic workload used by the anomaly
// detection evaluation.  It deliberately models the PromQL query's input as
// byte deltas keyed by source IP; packet counts are not a substitute.
package pcapanomaly

import (
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"time"

	"github.com/google/gopacket"
	"github.com/google/gopacket/layers"
	"github.com/google/gopacket/pcapgo"
)

// Event is one network_bytes_total delta. Bytes is the original wire length,
// not the truncated capture length.
type Event struct {
	Timestamp            time.Time
	SourceIP, DestIP     string
	SourcePort, DestPort uint16
	Protocol             string
	Bytes                uint64
}

// ReadMAWI streams IPv4 and IPv6 packets from a classic pcap. start and end
// are capture timestamps; zero values leave that bound open. Returning
// io.EOF from visit stops successfully, which lets experiments sample a large
// trace without reading the full file.
func ReadMAWI(path string, start, end time.Time, visit func(Event) error) error {
	f, err := os.Open(path)
	if err != nil {
		return err
	}
	defer f.Close()
	r, err := pcapgo.NewReader(f)
	if err != nil {
		return fmt.Errorf("read pcap header: %w", err)
	}
	for {
		data, ci, err := r.ReadPacketData()
		if errors.Is(err, io.EOF) {
			return nil
		}
		if err != nil {
			return fmt.Errorf("read packet: %w", err)
		}
		if !start.IsZero() && ci.Timestamp.Before(start) {
			continue
		}
		if !end.IsZero() && !ci.Timestamp.Before(end) {
			return nil
		}
		event, ok := packetFlow(data, r.LinkType())
		if !ok {
			continue
		}
		wireLen := ci.Length
		if wireLen <= 0 {
			wireLen = len(data)
		}
		event.Timestamp, event.Bytes = ci.Timestamp, uint64(wireLen)
		if err := visit(event); err != nil {
			if errors.Is(err, io.EOF) {
				return nil
			}
			return err
		}
	}
}

func sourceIP(data []byte, link layers.LinkType) net.IP {
	e, ok := packetFlow(data, link)
	if !ok {
		return nil
	}
	return net.ParseIP(e.SourceIP)
}

func packetFlow(data []byte, link layers.LinkType) (Event, bool) {
	// MAWI samplepoint-F is truncated Ethernet. Avoid constructing a full lazy
	// packet: large IP total-length fields with only a 96-byte snaplen make the
	// generic decoder needlessly expensive. Only the network header is needed.
	if link == layers.LinkTypeEthernet && len(data) >= 14 {
		off := 14
		etherType := uint16(data[12])<<8 | uint16(data[13])
		for (etherType == 0x8100 || etherType == 0x88a8) && len(data) >= off+4 {
			etherType = uint16(data[off+2])<<8 | uint16(data[off+3])
			off += 4
		}
		var src, dst net.IP
		var proto byte
		var l4 int
		fragmented := false
		switch etherType {
		case 0x0800:
			if len(data) < off+20 {
				return Event{}, false
			}
			hlen := int(data[off]&0x0f) * 4
			if hlen < 20 || len(data) < off+hlen {
				return Event{}, false
			}
			src, dst, proto, l4 = net.IP(data[off+12:off+16]), net.IP(data[off+16:off+20]), data[off+9], off+hlen
			fragment := uint16(data[off+6])<<8 | uint16(data[off+7])
			fragmented = fragment&0x3fff != 0 // More-fragments flag or non-zero offset.
		case 0x86dd:
			if len(data) < off+40 {
				return Event{}, false
			}
			src, dst = net.IP(data[off+8:off+24]), net.IP(data[off+24:off+40])
			proto, l4, fragmented = ipv6Transport(data, off+40, data[off+6])
		default:
			return Event{}, false
		}
		protocol := protocolName(proto)
		if fragmented {
			protocol += "-fragment"
		}
		e := Event{SourceIP: src.String(), DestIP: dst.String(), Protocol: protocol}
		if !fragmented && (proto == 6 || proto == 17) && len(data) >= l4+4 {
			e.SourcePort = uint16(data[l4])<<8 | uint16(data[l4+1])
			e.DestPort = uint16(data[l4+2])<<8 | uint16(data[l4+3])
		}
		return e, true
	}
	packet := gopacket.NewPacket(data, link.LayerType(), gopacket.NoCopy)
	if layer := packet.Layer(layers.LayerTypeIPv4); layer != nil {
		ip := layer.(*layers.IPv4)
		return Event{SourceIP: ip.SrcIP.String(), DestIP: ip.DstIP.String(), Protocol: protocolName(byte(ip.Protocol))}, true
	}
	if layer := packet.Layer(layers.LayerTypeIPv6); layer != nil {
		ip := layer.(*layers.IPv6)
		return Event{SourceIP: ip.SrcIP.String(), DestIP: ip.DstIP.String(), Protocol: protocolName(byte(ip.NextHeader))}, true
	}
	return Event{}, false
}

// ipv6Transport walks extension headers present in the captured prefix. A
// fragmented packet is intentionally assigned zero ports and a fragment
// protocol label: without IP reassembly, payload bytes in non-initial
// fragments must never be interpreted as TCP/UDP ports.
func ipv6Transport(data []byte, pos int, next byte) (proto byte, l4 int, fragmented bool) {
	for steps := 0; steps < 8; steps++ {
		switch next {
		case 0, 43, 60: // Hop-by-hop, routing, destination options.
			if len(data) < pos+2 {
				return next, pos, fragmented
			}
			size := (int(data[pos+1]) + 1) * 8
			if size < 8 || len(data) < pos+size {
				return next, pos, fragmented
			}
			next, pos = data[pos], pos+size
		case 44: // Fragment header.
			if len(data) < pos+8 {
				return next, pos, true
			}
			fragmented = true
			next, pos = data[pos], pos+8
		case 51: // Authentication header; length is in 32-bit words minus two.
			if len(data) < pos+2 {
				return next, pos, fragmented
			}
			size := (int(data[pos+1]) + 2) * 4
			if size < 8 || len(data) < pos+size {
				return next, pos, fragmented
			}
			next, pos = data[pos], pos+size
		default:
			return next, pos, fragmented
		}
	}
	return next, pos, fragmented
}

func protocolName(p byte) string {
	switch p {
	case 6:
		return "tcp"
	case 17:
		return "udp"
	case 1:
		return "icmp"
	case 58:
		return "icmpv6"
	default:
		return fmt.Sprintf("ip_%d", p)
	}
}
