package pcapanomaly

import (
	"testing"

	"github.com/google/gopacket/layers"
)

func TestPacketFlowDoesNotReadIPv4FragmentPayloadAsPorts(t *testing.T) {
	packet := make([]byte, 14+20+4)
	packet[12], packet[13] = 0x08, 0x00
	packet[14] = 0x45
	packet[20], packet[21] = 0x20, 0x00 // More-fragments flag.
	packet[23] = 6
	copy(packet[26:30], []byte{192, 0, 2, 1})
	copy(packet[30:34], []byte{198, 51, 100, 2})
	packet[34], packet[35], packet[36], packet[37] = 0x04, 0xd2, 0x00, 0x50

	got, ok := packetFlow(packet, layers.LinkTypeEthernet)
	if !ok || got.Protocol != "tcp-fragment" || got.SourcePort != 0 || got.DestPort != 0 {
		t.Fatalf("fragment = %+v, %v", got, ok)
	}
}

func TestPacketFlowWalksIPv6ExtensionHeaders(t *testing.T) {
	packet := make([]byte, 14+40+8+4)
	packet[12], packet[13] = 0x86, 0xdd
	packet[14] = 0x60
	packet[20] = 0 // Hop-by-hop options.
	copy(packet[22:38], []byte{0x20, 1, 0xdb, 8, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 1})
	copy(packet[38:54], []byte{0x20, 1, 0xdb, 8, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 2})
	packet[54], packet[55] = 6, 0 // TCP follows an eight-byte extension header.
	packet[62], packet[63], packet[64], packet[65] = 0x04, 0xd2, 0x00, 0x50

	got, ok := packetFlow(packet, layers.LinkTypeEthernet)
	if !ok || got.Protocol != "tcp" || got.SourcePort != 1234 || got.DestPort != 80 {
		t.Fatalf("IPv6 extension packet = %+v, %v", got, ok)
	}
}
