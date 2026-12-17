// Copyright 2026 Google LLC
//
// Licensed under the Apache License, Version 2.0 (the "License");
// you may not use this file except in compliance with the License.
// You may obtain a copy of the License at
//
//      http://www.apache.org/licenses/LICENSE-2.0
//
// Unless required by applicable law or agreed to in writing, software
// distributed under the License is distributed on an "AS IS" BASIS,
// WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either express or implied.
// See the License for the specific language governing permissions and
// limitations under the License.

package packet_test

import (
	"testing"

	"github.com/google/go-cmp/cmp"
	"github.com/openconfig/lemming/dataplane/forwarding/infra/fwdpacket"
	"github.com/openconfig/lemming/dataplane/forwarding/protocol"
	_ "github.com/openconfig/lemming/dataplane/forwarding/protocol/arp"
	_ "github.com/openconfig/lemming/dataplane/forwarding/protocol/ethernet"
	_ "github.com/openconfig/lemming/dataplane/forwarding/protocol/icmp"
	_ "github.com/openconfig/lemming/dataplane/forwarding/protocol/ip"
	_ "github.com/openconfig/lemming/dataplane/forwarding/protocol/metadata"
	_ "github.com/openconfig/lemming/dataplane/forwarding/protocol/mpls"
	_ "github.com/openconfig/lemming/dataplane/forwarding/protocol/opaque"
	_ "github.com/openconfig/lemming/dataplane/forwarding/protocol/tcp"
	_ "github.com/openconfig/lemming/dataplane/forwarding/protocol/udp"
	_ "github.com/openconfig/lemming/dataplane/forwarding/protocol/vxlan"
	"github.com/openconfig/lemming/dataplane/forwarding/util/frame"
	fwdpb "github.com/openconfig/lemming/proto/forwarding"
)

func buildTestUDPFrame(totalLen int) []byte {
	f := make([]byte, totalLen)
	// Ethernet header (14B): dst MAC, src MAC, EtherType IPv4 (0x0800).
	copy(f[0:6], []byte{0x00, 0x11, 0x22, 0x33, 0x44, 0x55})
	copy(f[6:12], []byte{0x00, 0xaa, 0xbb, 0xcc, 0xdd, 0xee})
	f[12], f[13] = 0x08, 0x00

	// IPv4 header (20B): proto=17 (UDP), TTL=64.
	ip := f[14:34]
	ip[0] = 0x45
	ipLen := totalLen - 14
	ip[2], ip[3] = byte(ipLen>>8), byte(ipLen)
	ip[8] = 64
	ip[9] = 17
	copy(ip[12:16], []byte{192, 0, 2, 1})
	copy(ip[16:20], []byte{198, 51, 100, 1})

	// UDP header (8B).
	udp := f[34:42]
	udp[0], udp[1] = 0x04, 0xd2
	udp[2], udp[3] = 0x15, 0xb3
	udpLen := ipLen - 20
	udp[4], udp[5] = byte(udpLen>>8), byte(udpLen)
	return f
}

func TestPacketFieldLookupAndMissingErrors(t *testing.T) {
	udpPkt, err := protocol.NewPacket(fwdpb.PacketHeaderId_PACKET_HEADER_ID_ETHERNET, frame.NewFrame(buildTestUDPFrame(512)))
	if err != nil {
		t.Fatalf("protocol.NewPacket(UDP 512B) failed: %v", err)
	}

	udpTests := []struct {
		name    string
		id      fwdpacket.FieldID
		want    []byte
		wantErr bool
	}{
		{
			name: "ether_mac_dst",
			id:   fwdpacket.NewFieldIDFromNum(fwdpb.PacketFieldNum_PACKET_FIELD_NUM_ETHER_MAC_DST, 0),
			want: []byte{0x00, 0x11, 0x22, 0x33, 0x44, 0x55},
		},
		{
			name: "ip_version",
			id:   fwdpacket.NewFieldIDFromNum(fwdpb.PacketFieldNum_PACKET_FIELD_NUM_IP_VERSION, 0),
			want: []byte{4},
		},
		{
			name: "ip_proto",
			id:   fwdpacket.NewFieldIDFromNum(fwdpb.PacketFieldNum_PACKET_FIELD_NUM_IP_PROTO, 0),
			want: []byte{17},
		},
		{
			name: "l4_port_dst",
			id:   fwdpacket.NewFieldIDFromNum(fwdpb.PacketFieldNum_PACKET_FIELD_NUM_L4_PORT_DST, 0),
			want: []byte{0x15, 0xb3},
		},
		{
			name:    "missing_icmp_type",
			id:      fwdpacket.NewFieldIDFromNum(fwdpb.PacketFieldNum_PACKET_FIELD_NUM_ICMP_TYPE, 0),
			wantErr: true,
		},
		{
			name:    "missing_icmp_type_last",
			id:      fwdpacket.NewFieldIDFromNum(fwdpb.PacketFieldNum_PACKET_FIELD_NUM_ICMP_TYPE, fwdpacket.LastField),
			wantErr: true,
		},
		{
			name:    "missing_vlan_tag",
			id:      fwdpacket.NewFieldIDFromNum(fwdpb.PacketFieldNum_PACKET_FIELD_NUM_VLAN_TAG, 0),
			wantErr: true,
		},
		{
			name:    "missing_mpls_label",
			id:      fwdpacket.NewFieldIDFromNum(fwdpb.PacketFieldNum_PACKET_FIELD_NUM_MPLS_LABEL, 0),
			wantErr: true,
		},
		{
			name:    "missing_ip_instance_1",
			id:      fwdpacket.NewFieldIDFromNum(fwdpb.PacketFieldNum_PACKET_FIELD_NUM_IP_ADDR_SRC, 1),
			wantErr: true,
		},
		{
			name: "udf_l2_dst_mac",
			id: fwdpacket.NewFieldID(&fwdpb.PacketFieldId{
				Bytes: &fwdpb.PacketBytes{
					HeaderGroup: fwdpb.PacketHeaderGroup_PACKET_HEADER_GROUP_L2,
					Instance:    0,
					Offset:      0,
					Size:        6,
				},
			}),
			want: []byte{0x00, 0x11, 0x22, 0x33, 0x44, 0x55},
		},
		{
			name: "udf_l2_header_bounds_error",
			id: fwdpacket.NewFieldID(&fwdpb.PacketFieldId{
				Bytes: &fwdpb.PacketBytes{
					HeaderGroup: fwdpb.PacketHeaderGroup_PACKET_HEADER_GROUP_L2,
					Instance:    0,
					Offset:      10,
					Size:        6,
				},
			}),
			wantErr: true,
		},
		{
			name: "udf_missing_l3_instance_1",
			id: fwdpacket.NewFieldID(&fwdpb.PacketFieldId{
				Bytes: &fwdpb.PacketBytes{
					HeaderGroup: fwdpb.PacketHeaderGroup_PACKET_HEADER_GROUP_L3,
					Instance:    1,
					Offset:      0,
					Size:        4,
				},
			}),
			wantErr: true,
		},
	}

	for _, tc := range udpTests {
		t.Run(tc.name, func(t *testing.T) {
			got, err := udpPkt.Field(tc.id)
			if (err != nil) != tc.wantErr {
				t.Fatalf("udpPkt.Field(%v) error = %v, wantErr %v", tc.id, err, tc.wantErr)
			}
			if !tc.wantErr {
				if diff := cmp.Diff(tc.want, got); diff != "" {
					t.Errorf("udpPkt.Field(%v) diff (-want +got):\n%s", tc.id, diff)
				}
			}
		})
	}

	smallPkt, err := protocol.NewPacket(fwdpb.PacketHeaderId_PACKET_HEADER_ID_ETHERNET, frame.NewFrame(buildTestUDPFrame(64)))
	if err != nil {
		t.Fatalf("protocol.NewPacket(UDP 64B) failed: %v", err)
	}
	pastEndID := fwdpacket.NewFieldID(&fwdpb.PacketFieldId{
		Bytes: &fwdpb.PacketBytes{
			HeaderGroup: fwdpb.PacketHeaderGroup_PACKET_HEADER_GROUP_L2,
			Offset:      200,
			Size:        4,
		},
	})
	if _, err := smallPkt.Field(pastEndID); err == nil { // if NO error
		t.Errorf("smallPkt.Field(%v) error = nil, want header does not exist error", pastEndID)
	}
}

func TestVXLANFieldCountsAcrossEncapAndDecap(t *testing.T) {
	innerFrame := buildTestUDPFrame(128)
	p, err := protocol.NewPacket(fwdpb.PacketHeaderId_PACKET_HEADER_ID_ETHERNET, frame.NewFrame(innerFrame))
	if err != nil {
		t.Fatalf("protocol.NewPacket(inner) failed: %v", err)
	}

	for _, hid := range []fwdpb.PacketHeaderId{
		fwdpb.PacketHeaderId_PACKET_HEADER_ID_VXLAN,
		fwdpb.PacketHeaderId_PACKET_HEADER_ID_UDP,
		fwdpb.PacketHeaderId_PACKET_HEADER_ID_IP4,
		fwdpb.PacketHeaderId_PACKET_HEADER_ID_ETHERNET,
	} {
		if err := p.Encap(hid); err != nil {
			t.Fatalf("p.Encap(%v) failed: %v", hid, err)
		}
	}
	if err := p.Update(fwdpacket.NewFieldIDFromNum(fwdpb.PacketFieldNum_PACKET_FIELD_NUM_VXLAN_VNI, 0), fwdpacket.OpSet, []byte{0x00, 0x12, 0x34}); err != nil {
		t.Fatalf("p.Update(VXLAN_VNI) failed: %v", err)
	}
	outerMAC := []byte{0xaa, 0xbb, 0xcc, 0x00, 0x00, 0x01}
	if err := p.Update(fwdpacket.NewFieldIDFromNum(fwdpb.PacketFieldNum_PACKET_FIELD_NUM_ETHER_MAC_DST, 0), fwdpacket.OpSet, outerMAC); err != nil {
		t.Fatalf("p.Update(outer ETHER_MAC_DST) failed: %v", err)
	}

	// Verify multi-header lookups across outer and inner headers, plus LastField on VXLAN_VNI
	// (where p.headers[PAYLOAD] points to inner OPAQUE).
	gotOuterMAC, err := p.Field(fwdpacket.NewFieldIDFromNum(fwdpb.PacketFieldNum_PACKET_FIELD_NUM_ETHER_MAC_DST, 0))
	if err != nil {
		t.Fatalf("outer MAC p.Field(ETHER_MAC_DST, 0) failed: %v", err)
	}
	if diff := cmp.Diff(outerMAC, gotOuterMAC); diff != "" {
		t.Errorf("p.Field(ETHER_MAC_DST, 0) diff (-want +got):\n%s", diff)
	}
	gotInnerMAC, err := p.Field(fwdpacket.NewFieldIDFromNum(fwdpb.PacketFieldNum_PACKET_FIELD_NUM_ETHER_MAC_DST, 1))
	if err != nil {
		t.Fatalf("inner MAC p.Field(ETHER_MAC_DST, 1) failed: %v", err)
	}
	if diff := cmp.Diff([]byte{0x00, 0x11, 0x22, 0x33, 0x44, 0x55}, gotInnerMAC); diff != "" {
		t.Errorf("p.Field(ETHER_MAC_DST, 1) diff (-want +got):\n%s", diff)
	}
	gotInnerIP, err := p.Field(fwdpacket.NewFieldIDFromNum(fwdpb.PacketFieldNum_PACKET_FIELD_NUM_IP_ADDR_SRC, 1))
	if err != nil {
		t.Fatalf("inner IP p.Field(IP_ADDR_SRC, 1) failed: %v", err)
	}
	if diff := cmp.Diff([]byte{192, 0, 2, 1}, gotInnerIP); diff != "" {
		t.Errorf("p.Field(IP_ADDR_SRC, 1) diff (-want +got):\n%s", diff)
	}
	vni, err := p.Field(fwdpacket.NewFieldIDFromNum(fwdpb.PacketFieldNum_PACKET_FIELD_NUM_VXLAN_VNI, fwdpacket.LastField))
	if err != nil {
		t.Fatalf("p.Field(VXLAN_VNI, LastField) failed: %v", err)
	}
	if diff := cmp.Diff([]byte{0x00, 0x12, 0x34}, vni); diff != "" {
		t.Errorf("p.Field(VXLAN_VNI, LastField) diff (-want +got):\n%s", diff)
	}
	if _, err := p.Field(fwdpacket.NewFieldIDFromNum(fwdpb.PacketFieldNum_PACKET_FIELD_NUM_ICMP_TYPE, 0)); err == nil { // if NO error
		t.Errorf("p.Field(ICMP_TYPE, 0) on VXLAN/UDP packet = nil, want error")
	}

	// Decap outer headers and verify single-header state and instance-1 out-of-bounds rejection.
	for _, hid := range []fwdpb.PacketHeaderId{
		fwdpb.PacketHeaderId_PACKET_HEADER_ID_ETHERNET,
		fwdpb.PacketHeaderId_PACKET_HEADER_ID_IP4,
		fwdpb.PacketHeaderId_PACKET_HEADER_ID_UDP,
		fwdpb.PacketHeaderId_PACKET_HEADER_ID_VXLAN,
	} {
		if err := p.Decap(hid); err != nil {
			t.Fatalf("p.Decap(%v) failed: %v", hid, err)
		}
	}
	gotAfterDecapMAC, err := p.Field(fwdpacket.NewFieldIDFromNum(fwdpb.PacketFieldNum_PACKET_FIELD_NUM_ETHER_MAC_DST, 0))
	if err != nil {
		t.Fatalf("post-decap p.Field(ETHER_MAC_DST, 0) failed: %v", err)
	}
	if diff := cmp.Diff([]byte{0x00, 0x11, 0x22, 0x33, 0x44, 0x55}, gotAfterDecapMAC); diff != "" {
		t.Errorf("post-decap p.Field(ETHER_MAC_DST, 0) diff (-want +got):\n%s", diff)
	}
	gotAfterDecapIP, err := p.Field(fwdpacket.NewFieldIDFromNum(fwdpb.PacketFieldNum_PACKET_FIELD_NUM_IP_ADDR_SRC, 0))
	if err != nil {
		t.Fatalf("post-decap p.Field(IP_ADDR_SRC, 0) failed: %v", err)
	}
	if diff := cmp.Diff([]byte{192, 0, 2, 1}, gotAfterDecapIP); diff != "" {
		t.Errorf("post-decap p.Field(IP_ADDR_SRC, 0) diff (-want +got):\n%s", diff)
	}
	if _, err := p.Field(fwdpacket.NewFieldIDFromNum(fwdpb.PacketFieldNum_PACKET_FIELD_NUM_IP_ADDR_SRC, 1)); err == nil { // if NO error
		t.Errorf("post-decap p.Field(IP_ADDR_SRC, 1) = nil, want error")
	}
	if _, err := p.Field(fwdpacket.NewFieldIDFromNum(fwdpb.PacketFieldNum_PACKET_FIELD_NUM_VXLAN_VNI, 0)); err == nil { // if NO error
		t.Errorf("post-decap p.Field(VXLAN_VNI, 0) = nil, want error")
	}
}

func TestHeaderCountsAbove255(t *testing.T) {
	p, err := protocol.NewPacket(fwdpb.PacketHeaderId_PACKET_HEADER_ID_ETHERNET, frame.NewFrame(buildTestUDPFrame(64)))
	if err != nil {
		t.Fatalf("protocol.NewPacket() failed: %v", err)
	}
	// The UDP frame already has 1 PAYLOAD descriptor (OPAQUE); adding 255 VXLAN
	// descriptors reaches 256 total in PAYLOAD (which would wrap a uint8 count to 0).
	for i := 0; i < 255; i++ {
		if err := p.Encap(fwdpb.PacketHeaderId_PACKET_HEADER_ID_VXLAN); err != nil {
			t.Fatalf("p.Encap(VXLAN) iteration %d failed: %v", i, err)
		}
	}
	wantVNI := []byte{0x00, 0xab, 0xcd}
	vniID := fwdpacket.NewFieldIDFromNum(fwdpb.PacketFieldNum_PACKET_FIELD_NUM_VXLAN_VNI, 0)
	if err := p.Update(vniID, fwdpacket.OpSet, wantVNI); err != nil {
		t.Fatalf("p.Update(VXLAN_VNI, 0) failed: %v", err)
	}
	gotVNI, err := p.Field(vniID)
	if err != nil {
		t.Fatalf("p.Field(VXLAN_VNI, 0) failed at 256 payload descriptors: %v", err)
	}
	if diff := cmp.Diff(wantVNI, gotVNI); diff != "" {
		t.Errorf("p.Field(VXLAN_VNI, 0) diff (-want +got):\n%s", diff)
	}
	if err := p.Decap(fwdpb.PacketHeaderId_PACKET_HEADER_ID_VXLAN); err != nil {
		t.Fatalf("p.Decap(VXLAN) failed: %v", err)
	}
	if _, err := p.Field(vniID); err != nil {
		t.Fatalf("p.Field(VXLAN_VNI, 0) failed after decap to 255 payload descriptors: %v", err)
	}
}

func BenchmarkPacketField(b *testing.B) {
	pkt, err := protocol.NewPacket(fwdpb.PacketHeaderId_PACKET_HEADER_ID_ETHERNET, frame.NewFrame(buildTestUDPFrame(512)))
	if err != nil {
		b.Fatalf("protocol.NewPacket() failed: %v", err)
	}
	benches := []struct {
		name string
		id   fwdpacket.FieldID
	}{
		{name: "hit_ether_mac_dst", id: fwdpacket.NewFieldIDFromNum(fwdpb.PacketFieldNum_PACKET_FIELD_NUM_ETHER_MAC_DST, 0)},
		{name: "hit_ip_version", id: fwdpacket.NewFieldIDFromNum(fwdpb.PacketFieldNum_PACKET_FIELD_NUM_IP_VERSION, 0)},
		{name: "hit_ip_proto", id: fwdpacket.NewFieldIDFromNum(fwdpb.PacketFieldNum_PACKET_FIELD_NUM_IP_PROTO, 0)},
		{name: "miss_icmp_type", id: fwdpacket.NewFieldIDFromNum(fwdpb.PacketFieldNum_PACKET_FIELD_NUM_ICMP_TYPE, 0)},
		{name: "miss_vlan_tag", id: fwdpacket.NewFieldIDFromNum(fwdpb.PacketFieldNum_PACKET_FIELD_NUM_VLAN_TAG, 0)},
		{name: "miss_mpls_label", id: fwdpacket.NewFieldIDFromNum(fwdpb.PacketFieldNum_PACKET_FIELD_NUM_MPLS_LABEL, 0)},
	}
	for _, tc := range benches {
		b.Run(tc.name, func(b *testing.B) {
			b.ReportAllocs()
			for i := 0; i < b.N; i++ {
				_, _ = pkt.Field(tc.id)
			}
		})
	}
}
