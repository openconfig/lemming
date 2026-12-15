// Copyright 2023 Google LLC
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

package saiserver

import (
	"context"
	"encoding/binary"
	"fmt"
	"net"
	"slices"
	"testing"
	"time"

	"github.com/google/go-cmp/cmp"
	"github.com/google/gopacket"
	"github.com/google/gopacket/layers"
	"github.com/openconfig/gnmi/errdiff"
	statuspb "google.golang.org/genproto/googleapis/rpc/status"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/credentials/insecure"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/reflect/protoreflect"
	"google.golang.org/protobuf/testing/protocmp"

	"github.com/openconfig/lemming/dataplane/dplaneopts"
	"github.com/openconfig/lemming/dataplane/forwarding/fwdconfig"
	"github.com/openconfig/lemming/dataplane/forwarding/fwdport"
	"github.com/openconfig/lemming/dataplane/forwarding/infra/fwdcontext"
	"github.com/openconfig/lemming/dataplane/forwarding/infra/fwdpacket"
	"github.com/openconfig/lemming/dataplane/saiserver/attrmgr"

	pktiopb "github.com/openconfig/lemming/dataplane/proto/packetio"
	saipb "github.com/openconfig/lemming/dataplane/proto/sai"

	fwdpb "github.com/openconfig/lemming/proto/forwarding"
)

func TestCreateHostif(t *testing.T) {
	switchMAC := []byte{0x52, 0x54, 0x00, 0x12, 0x34, 0x56}
	tests := []struct {
		desc       string
		switchMAC  []byte
		req        *saipb.CreateHostifRequest
		want       *saipb.CreateHostifResponse
		wantAttr   *saipb.HostifAttribute
		wantCtlMsg *pktiopb.HostPortControlMessage
		wantErr    string
		wantCode   codes.Code
	}{{
		desc: "unknown type",
		req:  &saipb.CreateHostifRequest{},
		want: &saipb.CreateHostifResponse{
			Oid: 1,
		},
		wantErr:  "unknown type",
		wantCode: codes.InvalidArgument,
	}, {
		desc: "success netdev",
		req: &saipb.CreateHostifRequest{
			Switch: 1,
			Type:   saipb.HostifType_HOSTIF_TYPE_NETDEV.Enum(),
			ObjId:  proto.Uint64(2),
		},
		want: &saipb.CreateHostifResponse{
			Oid: 3,
		},
		wantAttr: &saipb.HostifAttribute{
			Type:  saipb.HostifType_HOSTIF_TYPE_NETDEV.Enum(),
			ObjId: proto.Uint64(2),
		},
		wantCtlMsg: &pktiopb.HostPortControlMessage{
			DataplanePort: 2,
			PortId:        3,
			Op:            pktiopb.PortOperation_PORT_OPERATION_CREATE,
			Port: &pktiopb.HostPortControlMessage_Netdev{
				Netdev: &pktiopb.NetdevPort{},
			},
		},
	}, {
		desc:      "success netdev with switch src mac",
		switchMAC: switchMAC,
		req: &saipb.CreateHostifRequest{
			Switch: 1,
			Type:   saipb.HostifType_HOSTIF_TYPE_NETDEV.Enum(),
			ObjId:  proto.Uint64(2),
			Name:   []byte("Ethernet1_1_1"),
		},
		want: &saipb.CreateHostifResponse{
			Oid: 3,
		},
		wantAttr: &saipb.HostifAttribute{
			Type:  saipb.HostifType_HOSTIF_TYPE_NETDEV.Enum(),
			ObjId: proto.Uint64(2),
			Name:  []byte("Ethernet1_1_1"),
		},
		wantCtlMsg: &pktiopb.HostPortControlMessage{
			DataplanePort: 2,
			PortId:        3,
			Op:            pktiopb.PortOperation_PORT_OPERATION_CREATE,
			Port: &pktiopb.HostPortControlMessage_Netdev{
				Netdev: &pktiopb.NetdevPort{
					Name:       "Ethernet1_1_1",
					MacAddress: switchMAC,
				},
			},
		},
	}, {
		desc:      "success netdev with zero switch src mac treated as unset",
		switchMAC: []byte{0, 0, 0, 0, 0, 0},
		req: &saipb.CreateHostifRequest{
			Switch: 1,
			Type:   saipb.HostifType_HOSTIF_TYPE_NETDEV.Enum(),
			ObjId:  proto.Uint64(2),
			Name:   []byte("Ethernet1_1_1"),
		},
		want: &saipb.CreateHostifResponse{
			Oid: 3,
		},
		wantAttr: &saipb.HostifAttribute{
			Type:  saipb.HostifType_HOSTIF_TYPE_NETDEV.Enum(),
			ObjId: proto.Uint64(2),
			Name:  []byte("Ethernet1_1_1"),
		},
		wantCtlMsg: &pktiopb.HostPortControlMessage{
			DataplanePort: 2,
			PortId:        3,
			Op:            pktiopb.PortOperation_PORT_OPERATION_CREATE,
			Port: &pktiopb.HostPortControlMessage_Netdev{
				Netdev: &pktiopb.NetdevPort{
					Name: "Ethernet1_1_1",
				},
			},
		},
	}, {
		desc: "success cpu port",
		req: &saipb.CreateHostifRequest{
			Switch: 1,
			Type:   saipb.HostifType_HOSTIF_TYPE_NETDEV.Enum(),
			ObjId:  proto.Uint64(10),
		},
		want: &saipb.CreateHostifResponse{
			Oid: 3,
		},
		wantAttr: &saipb.HostifAttribute{
			Type:  saipb.HostifType_HOSTIF_TYPE_NETDEV.Enum(),
			ObjId: proto.Uint64(10),
		},
		wantCtlMsg: &pktiopb.HostPortControlMessage{
			DataplanePort: 10,
			PortId:        3,
			Op:            pktiopb.PortOperation_PORT_OPERATION_CREATE,
			Port: &pktiopb.HostPortControlMessage_Netdev{
				Netdev: &pktiopb.NetdevPort{},
			},
		},
	}, {
		desc:      "success cpu port with switch src mac",
		switchMAC: switchMAC,
		req: &saipb.CreateHostifRequest{
			Switch: 1,
			Type:   saipb.HostifType_HOSTIF_TYPE_NETDEV.Enum(),
			ObjId:  proto.Uint64(10),
			Name:   []byte("send_to_ingress"),
		},
		want: &saipb.CreateHostifResponse{
			Oid: 3,
		},
		wantAttr: &saipb.HostifAttribute{
			Type:  saipb.HostifType_HOSTIF_TYPE_NETDEV.Enum(),
			ObjId: proto.Uint64(10),
			Name:  []byte("send_to_ingress"),
		},
		wantCtlMsg: &pktiopb.HostPortControlMessage{
			DataplanePort: 10,
			PortId:        3,
			Op:            pktiopb.PortOperation_PORT_OPERATION_CREATE,
			Port: &pktiopb.HostPortControlMessage_Netdev{
				Netdev: &pktiopb.NetdevPort{
					Name:       "send_to_ingress",
					MacAddress: switchMAC,
				},
			},
		},
	}, {
		desc:      "invalid switch src mac length",
		switchMAC: []byte{0x52, 0x54, 0x00},
		req: &saipb.CreateHostifRequest{
			Switch: 1,
			Type:   saipb.HostifType_HOSTIF_TYPE_NETDEV.Enum(),
			ObjId:  proto.Uint64(2),
			Name:   []byte("Ethernet1_1_1"),
		},
		wantErr:  "invalid switch source MAC address",
		wantCode: codes.InvalidArgument,
	}, {
		desc:      "invalid multicast switch src mac",
		switchMAC: []byte{0x01, 0x00, 0x5e, 0x00, 0x00, 0x01},
		req: &saipb.CreateHostifRequest{
			Switch: 1,
			Type:   saipb.HostifType_HOSTIF_TYPE_NETDEV.Enum(),
			ObjId:  proto.Uint64(2),
			Name:   []byte("Ethernet1_1_1"),
		},
		wantErr:  "invalid switch source MAC address",
		wantCode: codes.InvalidArgument,
	}}
	for _, tt := range tests {
		t.Run(tt.desc, func(t *testing.T) {
			dplane := &fakeSwitchDataplane{
				ctx: fwdcontext.New("foo", "foo"),
			}
			dplane.ctx.SetCPUPortSink(func(po *pktiopb.PacketOut) error { return nil }, func() {})
			c, mgr, stopFn := newTestHostif(t, dplane)
			// Create switch and ports
			swID := mgr.NextID()
			swAttr := &saipb.SwitchAttribute{
				CpuPort: proto.Uint64(10),
			}
			if tt.switchMAC != nil {
				swAttr.SrcMacAddress = tt.switchMAC
			}
			mgr.StoreAttributes(swID, swAttr)
			mgr.StoreAttributes(10, &saipb.PortAttribute{
				OperStatus: saipb.PortOperStatus_PORT_OPER_STATUS_UP.Enum(),
			})
			mgr.StoreAttributes(mgr.NextID(), &saipb.PortAttribute{
				OperStatus: saipb.PortOperStatus_PORT_OPER_STATUS_DOWN.Enum(),
			})

			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			msgCh := make(chan *pktiopb.HostPortControlMessage, 2)
			pc, err := c.HostPortControl(ctx)
			if err != nil {
				t.Fatal(err)
			}
			if err := pc.Send(&pktiopb.HostPortControlRequest{Msg: &pktiopb.HostPortControlRequest_Init{}}); err != nil {
				t.Fatal(err)
			}
			go func() {
				for {
					msg, err := pc.Recv()
					if err != nil {
						return
					}
					msgCh <- msg
					if err := pc.Send(&pktiopb.HostPortControlRequest{
						Msg: &pktiopb.HostPortControlRequest_Status{
							Status: &statuspb.Status{
								Code:    int32(codes.OK),
								Message: "",
							},
						},
					}); err != nil {
						return
					}
				}
			}()

			defer stopFn()
			var got *saipb.CreateHostifResponse
			var gotErr error
			for i := 0; i < 50; i++ {
				got, gotErr = c.CreateHostif(context.TODO(), tt.req)
				if gotErr == nil || status.Code(gotErr) != codes.FailedPrecondition {
					break
				}
				time.Sleep(10 * time.Millisecond)
			}
			if diff := errdiff.Check(gotErr, tt.wantErr); diff != "" {
				t.Fatalf("CreateHostif() unexpected err: %s", diff)
			}
			if gotErr != nil {
				if tt.wantCode != codes.OK && status.Code(gotErr) != tt.wantCode {
					t.Errorf("CreateHostif() status code = %v, want %v", status.Code(gotErr), tt.wantCode)
				}
				if len(dplane.gotEntryAddReqs) != 0 {
					t.Errorf("CreateHostif() unexpectedly added %d table entries on error", len(dplane.gotEntryAddReqs))
				}
				return
			}
			if d := cmp.Diff(got, tt.want, protocmp.Transform()); d != "" {
				t.Errorf("CreateHostif() failed: diff(-got,+want)\n:%s", d)
			}

			gotCtlMsg := <-msgCh
			if tt.wantCtlMsg != nil {
				if d := cmp.Diff(gotCtlMsg, tt.wantCtlMsg, protocmp.Transform(), protocmp.IgnoreFields(&pktiopb.HostPortControlMessage{}, "create")); d != "" {
					t.Errorf("CreateHostif() control message diff(-got,+want):\n%s", d)
				}
			}
			_ = <-msgCh

			attr := &saipb.HostifAttribute{}
			if err := mgr.PopulateAllAttributes("3", attr); err != nil {
				t.Fatal(err)
			}
			if d := cmp.Diff(attr, tt.wantAttr, protocmp.Transform()); d != "" {
				t.Errorf("CreateHostif() failed: diff(-got,+want)\n:%s", d)
			}
		})
	}
}

func TestRemoveHostif(t *testing.T) {
	tests := []struct {
		desc    string
		req     *saipb.RemoveHostifRequest
		want    *pktiopb.HostPortControlMessage
		wantErr string
	}{{
		desc: "success",
		req: &saipb.RemoveHostifRequest{
			Oid: 1,
		},
		want: &pktiopb.HostPortControlMessage{
			PortId: 1,
			Op:     pktiopb.PortOperation_PORT_OPERATION_DELETE,
		},
	}}
	for _, tt := range tests {
		t.Run(tt.desc, func(t *testing.T) {
			dplane := &fakeSwitchDataplane{
				portIDToNID: map[string]uint64{
					"1": 10,
				},
			}
			c, mgr, stopFn := newTestHostif(t, dplane)
			defer stopFn()
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()

			mgr.StoreAttributes(1, &saipb.CreateHostifRequest{Name: []byte("eth1")})

			msgCh := make(chan *pktiopb.HostPortControlMessage, 1)
			pc, err := c.HostPortControl(ctx)
			if err != nil {
				t.Fatal(err)
			}
			if err := pc.Send(&pktiopb.HostPortControlRequest{Msg: &pktiopb.HostPortControlRequest_Init{}}); err != nil {
				t.Fatal(err)
			}
			go func() {
				for {
					msg, err := pc.Recv()
					if err != nil {
						return
					}
					msgCh <- msg
					if err := pc.Send(&pktiopb.HostPortControlRequest{
						Msg: &pktiopb.HostPortControlRequest_Status{
							Status: &statuspb.Status{
								Code:    int32(codes.OK),
								Message: "",
							},
						},
					}); err != nil {
						return
					}
				}
			}()

			var gotErr error
			for i := 0; i < 50; i++ {
				_, gotErr = c.RemoveHostif(context.TODO(), tt.req)
				if gotErr == nil || status.Code(gotErr) != codes.FailedPrecondition {
					break
				}
				time.Sleep(10 * time.Millisecond)
			}
			if diff := errdiff.Check(gotErr, tt.wantErr); diff != "" {
				t.Fatalf("RemoveHostif() unexpected err: %s", diff)
			}
			if gotErr != nil {
				return
			}
			got := <-msgCh
			if d := cmp.Diff(got, tt.want, protocmp.Transform()); d != "" {
				t.Errorf("RemoveHostif() failed: diff(-got,+want)\n:%s", d)
			}
		})
	}
}

func TestCPUPacketStream(t *testing.T) {
	dplane := &fakeSwitchDataplane{
		ctx: fwdcontext.New("test", "test"),
	}
	p, err := fwdport.New(&fwdpb.PortDesc{
		PortType: fwdpb.PortType_PORT_TYPE_CPU_PORT,
		PortId:   &fwdpb.PortId{ObjectId: &fwdpb.ObjectId{Id: "2"}},
		Port:     &fwdpb.PortDesc_Cpu{},
	}, dplane.ctx)
	if err != nil {
		t.Fatal(err)
	}

	c, mgr, stopFn := newTestHostif(t, dplane)
	swID := mgr.NextID()
	mgr.StoreAttributes(swID, &saipb.SwitchAttribute{
		CpuPort: proto.Uint64(2),
	})
	mgr.SetType(fmt.Sprint(swID), saipb.ObjectType_OBJECT_TYPE_SWITCH)

	defer stopFn()

	s, err := c.PacketIOClient.CPUPacketStream(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if err := s.Send(&pktiopb.PacketIn{}); err != nil {
		t.Fatal(err)
	}

	t.Run("send", func(t *testing.T) {
		if err := s.Send(&pktiopb.PacketIn{
			Msg: &pktiopb.PacketIn_Packet{
				Packet: &pktiopb.Packet{
					Frame: []byte("hello"),
				},
			},
		}); err != nil {
			t.Fatal(err)
		}
		time.Sleep(10 * time.Millisecond)
		want := [][]byte{[]byte("hello")}
		if d := cmp.Diff(dplane.gotPackets, want); d != "" {
			t.Errorf("PacketStream() failed: diff(-got,+want)\n:%s", d)
		}
	})
	t.Run("recv", func(t *testing.T) {
		if _, err := p.Write(createPacket(t, uint64(p.NID()))); err != nil {
			t.Fatal(err)
		}
		got, err := s.Recv()
		if err != nil {
			t.Fatal(err)
		}
		want := &pktiopb.PacketOut{
			Packet: &pktiopb.Packet{
				HostPort:  1,
				InputPort: 2,
			},
		}
		if d := cmp.Diff(got, want, protocmp.Transform(), protocmp.IgnoreFields(&pktiopb.Packet{}, protoreflect.Name("frame"))); d != "" {
			t.Errorf("PacketStream() failed: diff(-got,+want)\n:%s", d)
		}
	})
}

func wantDHCPTrapReq(trapID uint64, ports ...uint16) *fwdpb.TableEntryAddRequest {
	fwdReq := fwdconfig.TableEntryAddRequest("foo", trapTableID)
	for _, port := range ports {
		fwdReq.AppendEntry(fwdconfig.EntryDesc(fwdconfig.FlowEntry(
			fwdconfig.PacketFieldMaskedBytes(fwdpb.PacketFieldNum_PACKET_FIELD_NUM_IP_PROTO).
				WithBytes([]byte{ipProtoUDP}, []byte{0xFF}),
			fwdconfig.PacketFieldMaskedBytes(fwdpb.PacketFieldNum_PACKET_FIELD_NUM_L4_PORT_DST).
				WithUint16(port),
		)))
	}
	req := fwdReq.Build()
	act := computePacketAction(saipb.PacketAction_PACKET_ACTION_TRAP)
	trapIDAct := fwdconfig.Action(fwdconfig.UpdateAction(fwdpb.UpdateType_UPDATE_TYPE_SET, fwdpb.PacketFieldNum_PACKET_FIELD_NUM_TRAP_ID).WithUint64Value(trapID)).Build()
	for i := range req.Entries {
		req.Entries[i].Actions = append(req.Entries[i].Actions, act, trapIDAct)
		req.Entries[i].Actions = append(req.Entries[i].Actions, getL2Pipeline()...)
		req.Entries[i].Actions = append(req.Entries[i].Actions, fwdconfig.Action(fwdconfig.DropAction()).Build())
	}
	return req
}

func wantNDv6TrapReq(trapID uint64, packetAction saipb.PacketAction) *fwdpb.TableEntryAddRequest {
	fwdReq := fwdconfig.TableEntryAddRequest("foo", trapTableID)
	for _, icmpType := range icmpv6NDTypes {
		fwdReq.AppendEntry(fwdconfig.EntryDesc(fwdconfig.FlowEntry(
			fwdconfig.PacketFieldMaskedBytes(fwdpb.PacketFieldNum_PACKET_FIELD_NUM_IP_VERSION).
				WithBytes([]byte{ipVersion6}, []byte{0xFF}),
			fwdconfig.PacketFieldMaskedBytes(fwdpb.PacketFieldNum_PACKET_FIELD_NUM_IP_PROTO).
				WithBytes([]byte{ipProtoICMPv6}, []byte{0xFF}),
			fwdconfig.PacketFieldMaskedBytes(fwdpb.PacketFieldNum_PACKET_FIELD_NUM_ICMP_TYPE).
				WithBytes([]byte{icmpType}, []byte{0xFF}),
		)))
	}
	req := fwdReq.Build()
	act := computePacketAction(packetAction)
	trapIDAct := fwdconfig.Action(fwdconfig.UpdateAction(fwdpb.UpdateType_UPDATE_TYPE_SET, fwdpb.PacketFieldNum_PACKET_FIELD_NUM_TRAP_ID).WithUint64Value(trapID)).Build()
	for i := range req.Entries {
		req.Entries[i].Actions = append(req.Entries[i].Actions, act, trapIDAct)
		if packetAction == saipb.PacketAction_PACKET_ACTION_TRAP {
			req.Entries[i].Actions = append(req.Entries[i].Actions, getL2Pipeline()...)
			req.Entries[i].Actions = append(req.Entries[i].Actions, fwdconfig.Action(fwdconfig.DropAction()).Build())
		}
	}
	return req
}

func TestCreateHostifTrap(t *testing.T) {
	tests := []struct {
		desc    string
		req     *saipb.CreateHostifTrapRequest
		want    *saipb.CreateHostifTrapResponse
		wantReq *fwdpb.TableEntryAddRequest
		wantErr string
	}{{
		desc: "p4rt trap",
		req: &saipb.CreateHostifTrapRequest{
			Switch:       1,
			TrapType:     saipb.HostifTrapType_HOSTIF_TRAP_TYPE_P4RT.Enum(),
			PacketAction: saipb.PacketAction_PACKET_ACTION_TRAP.Enum(),
		},
		want: &saipb.CreateHostifTrapResponse{
			Oid: 1,
		},
	}, {
		desc: "neighbor miss trap",
		req: &saipb.CreateHostifTrapRequest{
			Switch:       1,
			TrapType:     saipb.HostifTrapType_HOSTIF_TRAP_TYPE_NEIGHBOR_MISS.Enum(),
			PacketAction: saipb.PacketAction_PACKET_ACTION_TRAP.Enum(),
		},
		want: &saipb.CreateHostifTrapResponse{
			Oid: 1,
		},
	}, {
		desc: "arp trap",
		req: &saipb.CreateHostifTrapRequest{
			Switch:       1,
			TrapType:     saipb.HostifTrapType_HOSTIF_TRAP_TYPE_ARP_REQUEST.Enum(),
			PacketAction: saipb.PacketAction_PACKET_ACTION_TRAP.Enum(),
		},
		want: &saipb.CreateHostifTrapResponse{
			Oid: 1,
		},
	}, {
		desc: "dhcp trap",
		req: &saipb.CreateHostifTrapRequest{
			Switch:       1,
			TrapType:     saipb.HostifTrapType_HOSTIF_TRAP_TYPE_DHCP.Enum(),
			PacketAction: saipb.PacketAction_PACKET_ACTION_TRAP.Enum(),
		},
		want: &saipb.CreateHostifTrapResponse{
			Oid: 1,
		},
		wantReq: wantDHCPTrapReq(1, dhcpServerPort, dhcpClientPort),
	}, {
		desc: "dhcp l2 trap",
		req: &saipb.CreateHostifTrapRequest{
			Switch:       1,
			TrapType:     saipb.HostifTrapType_HOSTIF_TRAP_TYPE_DHCP_L2.Enum(),
			PacketAction: saipb.PacketAction_PACKET_ACTION_TRAP.Enum(),
		},
		want: &saipb.CreateHostifTrapResponse{
			Oid: 1,
		},
		wantReq: wantDHCPTrapReq(1, dhcpServerPort, dhcpClientPort),
	}, {
		desc: "dhcpv6 trap",
		req: &saipb.CreateHostifTrapRequest{
			Switch:       1,
			TrapType:     saipb.HostifTrapType_HOSTIF_TRAP_TYPE_DHCPV6.Enum(),
			PacketAction: saipb.PacketAction_PACKET_ACTION_TRAP.Enum(),
		},
		want: &saipb.CreateHostifTrapResponse{
			Oid: 1,
		},
		wantReq: wantDHCPTrapReq(1, dhcpv6ServerPort, dhcpv6ClientPort),
	}, {
		desc: "dhcpv6 l2 trap",
		req: &saipb.CreateHostifTrapRequest{
			Switch:       1,
			TrapType:     saipb.HostifTrapType_HOSTIF_TRAP_TYPE_DHCPV6_L2.Enum(),
			PacketAction: saipb.PacketAction_PACKET_ACTION_TRAP.Enum(),
		},
		want: &saipb.CreateHostifTrapResponse{
			Oid: 1,
		},
		wantReq: wantDHCPTrapReq(1, dhcpv6ServerPort, dhcpv6ClientPort),
	}, {
		desc: "ipv6 neighbor discovery trap",
		req: &saipb.CreateHostifTrapRequest{
			Switch:       1,
			TrapType:     saipb.HostifTrapType_HOSTIF_TRAP_TYPE_IPV6_NEIGHBOR_DISCOVERY.Enum(),
			PacketAction: saipb.PacketAction_PACKET_ACTION_TRAP.Enum(),
		},
		want: &saipb.CreateHostifTrapResponse{
			Oid: 1,
		},
		wantReq: wantNDv6TrapReq(1, saipb.PacketAction_PACKET_ACTION_TRAP),
	}, {
		desc: "ipv6 neighbor discovery copy",
		req: &saipb.CreateHostifTrapRequest{
			Switch:       1,
			TrapType:     saipb.HostifTrapType_HOSTIF_TRAP_TYPE_IPV6_NEIGHBOR_DISCOVERY.Enum(),
			PacketAction: saipb.PacketAction_PACKET_ACTION_COPY.Enum(),
		},
		want: &saipb.CreateHostifTrapResponse{
			Oid: 1,
		},
		wantReq: wantNDv6TrapReq(1, saipb.PacketAction_PACKET_ACTION_COPY),
	}}
	for _, tt := range tests {
		t.Run(tt.desc, func(t *testing.T) {
			dplane := &fakeSwitchDataplane{
				ctx: fwdcontext.New("foo", "foo"),
			}
			c, mgr, stopFn := newTestHostif(t, dplane)
			defer stopFn()

			// CPU Port is required for CreateHostifTrap
			mgr.StoreAttributes(1, &saipb.SwitchAttribute{
				CpuPort: proto.Uint64(10),
			})

			got, gotErr := c.CreateHostifTrap(context.TODO(), tt.req)
			if diff := errdiff.Check(gotErr, tt.wantErr); diff != "" {
				t.Fatalf("CreateHostifTrap() unexpected err: %s", diff)
			}
			if gotErr != nil {
				return
			}
			if d := cmp.Diff(got, tt.want, protocmp.Transform()); d != "" {
				t.Errorf("CreateHostifTrap() failed: diff(-got,+want)\n:%s", d)
			}
			if tt.wantReq != nil {
				if len(dplane.gotEntryAddReqs) == 0 {
					t.Fatalf("CreateHostifTrap() expected TableEntryAddRequest, got none")
				}
				if d := cmp.Diff(dplane.gotEntryAddReqs[0], tt.wantReq, protocmp.Transform()); d != "" {
					t.Errorf("CreateHostifTrap() TableEntryAdd diff (-got,+want):\n%s", d)
				}
			}
		})
	}
}

func createPacket(t testing.TB, nid uint64) fwdpacket.Packet {
	t.Helper()
	eth := &layers.Ethernet{
		SrcMAC:       parseMac(t, "00:00:00:00:00:01"),
		DstMAC:       parseMac(t, "00:00:00:00:00:02"),
		EthernetType: layers.EthernetTypeIPv6,
	}
	ip := &layers.IPv6{
		Version:    6,
		SrcIP:      net.ParseIP("2003::9"),
		DstIP:      net.ParseIP("2003::10"),
		HopLimit:   255,
		NextHeader: layers.IPProtocolUDP,
	}
	payload := gopacket.Payload([]byte("hello world"))
	buf := gopacket.NewSerializeBuffer()
	if err := gopacket.SerializeLayers(buf, gopacket.SerializeOptions{FixLengths: true}, eth, ip, payload); err != nil {
		t.Fatalf("failed to serialize headers: %v", err)
	}

	p, err := fwdpacket.New(fwdpb.PacketHeaderId_PACKET_HEADER_ID_ETHERNET, buf.Bytes())
	if err != nil {
		t.Fatal(err)
	}
	err = p.Update(fwdpacket.NewFieldIDFromNum(fwdpb.PacketFieldNum_PACKET_FIELD_NUM_HOST_PORT_ID, 0), fwdpacket.OpSet, binary.BigEndian.AppendUint64(nil, 1))
	if err != nil {
		t.Fatal(err)
	}
	err = p.Update(fwdpacket.NewFieldIDFromNum(fwdpb.PacketFieldNum_PACKET_FIELD_NUM_PACKET_PORT_INPUT, 0), fwdpacket.OpSet, binary.BigEndian.AppendUint64(nil, nid))
	if err != nil {
		t.Fatal(err)
	}

	return p
}

func parseMac(t testing.TB, mac string) net.HardwareAddr {
	addr, err := net.ParseMAC(mac)
	if err != nil {
		t.Fatal(err)
	}
	return addr
}

type hostifClient struct {
	saipb.HostifClient
	pktiopb.PacketIOClient
}

func newTestHostif(t testing.TB, api switchDataplaneAPI) (*hostifClient, *attrmgr.AttrMgr, func()) {
	conn, mgr, stopFn := newTestServer(t, func(mgr *attrmgr.AttrMgr, srv *grpc.Server) {
		newHostif(mgr, api, srv, &dplaneopts.Options{
			HostifNetDevType: fwdpb.PortType_PORT_TYPE_KERNEL,
		})
	})
	return &hostifClient{
		HostifClient:   saipb.NewHostifClient(conn),
		PacketIOClient: pktiopb.NewPacketIOClient(conn),
	}, mgr, stopFn
}

type hostifE2EEnv struct {
	t                               *testing.T
	ctx                             context.Context
	conn                            *grpc.ClientConn
	srv                             *Server
	swID, vrID, p1ID, p2ID, p2RIFID uint64
	p1HostifID                      uint64
	routerMAC, srcMAC               net.HardwareAddr
	p2Port                          *capturingFakePort
	cpuCh                           chan *pktiopb.PacketOut
	swClient                        saipb.SwitchClient
	hostifClient                    saipb.HostifClient
}

func (e *hostifE2EEnv) must(err error, msg string) {
	e.t.Helper()
	if err != nil {
		e.t.Fatalf("%s: %v", msg, err)
	}
}

func (e *hostifE2EEnv) mustOK(_ any, err error) {
	e.t.Helper()
	if err != nil {
		e.t.Fatal(err)
	}
}

func (e *hostifE2EEnv) mustOID(resp interface{ GetOid() uint64 }, err error) uint64 {
	e.t.Helper()
	if err != nil {
		e.t.Fatal(err)
	}
	return resp.GetOid()
}

func newHostifE2EEnv(t *testing.T) *hostifE2EEnv {
	t.Helper()
	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)

	e := &hostifE2EEnv{
		t:         t,
		ctx:       ctx,
		routerMAC: net.HardwareAddr{0x02, 0x00, 0x00, 0x00, 0x00, 0x01},
		srcMAC:    net.HardwareAddr{0x02, 0x00, 0xaa, 0x00, 0x00, 0x01},
		cpuCh:     make(chan *pktiopb.PacketOut, 16),
	}

	mgr := attrmgr.New()
	grpcSrv := grpc.NewServer(grpc.UnaryInterceptor(mgr.Interceptor))
	var err error
	e.srv, err = New(ctx, mgr, grpcSrv, &dplaneopts.Options{PortType: fwdpb.PortType_PORT_TYPE_FAKE})
	e.must(err, "saiserver.New")

	fwdCtx, err := e.srv.FindContext(&fwdpb.ContextId{Id: e.srv.ID()})
	e.must(err, "FindContext")
	portMgr := &capturingFakePortMgr{}
	fwdCtx.FakePortManager = portMgr
	t.Cleanup(portMgr.Close)

	fwdCtx.Lock()
	err = fwdCtx.SetCPUPortSink(func(po *pktiopb.PacketOut) error {
		e.cpuCh <- proto.Clone(po).(*pktiopb.PacketOut)
		return nil
	}, func() {})
	fwdCtx.Unlock()
	e.must(err, "SetCPUPortSink")

	lis, err := net.Listen("tcp", "127.0.0.1:0")
	e.must(err, "net.Listen")
	go func() { _ = grpcSrv.Serve(lis) }()
	t.Cleanup(grpcSrv.Stop)

	e.conn, err = grpc.NewClient(lis.Addr().String(), grpc.WithTransportCredentials(insecure.NewCredentials()))
	e.must(err, "grpc.NewClient")
	t.Cleanup(func() { _ = e.conn.Close() })

	e.swClient = saipb.NewSwitchClient(e.conn)
	e.hostifClient = saipb.NewHostifClient(e.conn)
	portClient := saipb.NewPortClient(e.conn)
	rifClient := saipb.NewRouterInterfaceClient(e.conn)

	// Start HostPortControl stream so CreateHostif succeeds.
	pc, err := pktiopb.NewPacketIOClient(e.conn).HostPortControl(ctx)
	e.must(err, "HostPortControl")
	e.must(pc.Send(&pktiopb.HostPortControlRequest{Msg: &pktiopb.HostPortControlRequest_Init{}}), "HostPortControl init")
	go func() {
		for {
			if _, err := pc.Recv(); err != nil {
				return
			}
			_ = pc.Send(&pktiopb.HostPortControlRequest{
				Msg: &pktiopb.HostPortControlRequest_Status{Status: &statuspb.Status{Code: int32(codes.OK)}},
			})
		}
	}()

	e.swID = e.mustOID(e.swClient.CreateSwitch(ctx, &saipb.CreateSwitchRequest{InitSwitch: proto.Bool(true), SrcMacAddress: e.routerMAC}))
	e.vrID = e.mustOID(saipb.NewVirtualRouterClient(e.conn).CreateVirtualRouter(ctx, &saipb.CreateVirtualRouterRequest{Switch: e.swID}))

	for i, mac := range []net.HardwareAddr{e.routerMAC, {0x02, 0x00, 0x00, 0x00, 0x00, 0x02}} {
		pID := e.mustOID(portClient.CreatePort(ctx, &saipb.CreatePortRequest{Switch: e.swID, HwLaneList: []uint32{uint32(i + 1)}, AdminState: proto.Bool(true)}))
		rID := e.mustOID(rifClient.CreateRouterInterface(ctx, &saipb.CreateRouterInterfaceRequest{
			Switch: e.swID, Type: saipb.RouterInterfaceType_ROUTER_INTERFACE_TYPE_PORT.Enum(),
			PortId: proto.Uint64(pID), VirtualRouterId: proto.Uint64(e.vrID), SrcMacAddress: mac,
		}))
		if i == 0 {
			e.p1ID = pID
		} else {
			e.p2ID, e.p2RIFID = pID, rID
		}
	}

	portMgr.mu.Lock()
	e.p2Port = portMgr.ports["2"]
	portMgr.mu.Unlock()
	e.p1HostifID = e.createNetdevHostif(e.p1ID, "eth1")
	return e
}

func (e *hostifE2EEnv) createNetdevHostif(objID uint64, name string) uint64 {
	e.t.Helper()
	for i := 0; i < 50; i++ {
		resp, err := e.hostifClient.CreateHostif(e.ctx, &saipb.CreateHostifRequest{
			Switch: e.swID, Type: saipb.HostifType_HOSTIF_TYPE_NETDEV.Enum(),
			ObjId: proto.Uint64(objID), Name: []byte(name), OperStatus: proto.Bool(true),
		})
		if err == nil {
			return resp.Oid
		}
		if status.Code(err) != codes.FailedPrecondition {
			e.t.Fatalf("CreateHostif(%s): %v", name, err)
		}
		time.Sleep(10 * time.Millisecond)
	}
	e.t.Fatalf("CreateHostif(%s) timed out", name)
	return 0
}

func (e *hostifE2EEnv) installDefaultIPv6Route() {
	e.t.Helper()
	nhIP := net.ParseIP("2001:db8:2::2").To16()
	e.mustOK(saipb.NewNeighborClient(e.conn).CreateNeighborEntry(e.ctx, &saipb.CreateNeighborEntryRequest{
		Entry:         &saipb.NeighborEntry{SwitchId: e.swID, RifId: e.p2RIFID, IpAddress: nhIP},
		DstMacAddress: net.HardwareAddr{0x02, 0x00, 0xbb, 0x00, 0x00, 0x02},
	}))
	nhID := e.mustOID(saipb.NewNextHopClient(e.conn).CreateNextHop(e.ctx, &saipb.CreateNextHopRequest{
		Switch: e.swID, Type: saipb.NextHopType_NEXT_HOP_TYPE_IP.Enum(),
		RouterInterfaceId: proto.Uint64(e.p2RIFID), Ip: nhIP,
	}))
	e.mustOK(saipb.NewRouteClient(e.conn).CreateRouteEntry(e.ctx, &saipb.CreateRouteEntryRequest{
		Entry:        &saipb.RouteEntry{SwitchId: e.swID, VrId: e.vrID, Destination: &saipb.IpPrefix{Addr: net.IPv6zero.To16(), Mask: make([]byte, 16)}},
		PacketAction: saipb.PacketAction_PACKET_ACTION_FORWARD.Enum(),
		NextHopId:    proto.Uint64(nhID),
	}))
}

func waitChan[T any](t *testing.T, ch <-chan T, want bool, name, target string) (T, bool) {
	t.Helper()
	timeout := 50 * time.Millisecond
	if want {
		timeout = 500 * time.Millisecond
	}
	select {
	case v := <-ch:
		if !want {
			t.Fatalf("%s: unexpected packet on %s", name, target)
		}
		return v, true
	case <-time.After(timeout):
		if want {
			t.Fatalf("%s: expected packet on %s, timed out", name, target)
		}
		var zero T
		return zero, false
	}
}

func (e *hostifE2EEnv) check(name string, pkt []byte, wantHostPort uint64, wantP2 bool) {
	e.t.Helper()
	e.must(e.srv.InjectPacket(
		&fwdpb.ContextId{Id: e.srv.ID()},
		&fwdpb.PortId{ObjectId: &fwdpb.ObjectId{Id: fmt.Sprint(e.p1ID)}},
		fwdpb.PacketHeaderId_PACKET_HEADER_ID_ETHERNET,
		slices.Clone(pkt), nil, false, fwdpb.PortAction_PORT_ACTION_INPUT,
	), "InjectPacket")
	if po, ok := waitChan(e.t, e.cpuCh, wantHostPort != 0, name, "CPU"); ok && po.GetPacket().GetHostPort() != wantHostPort {
		e.t.Fatalf("%s: CPU HostPort = %d, want %d", name, po.GetPacket().GetHostPort(), wantHostPort)
	}
	waitChan(e.t, e.p2Port.txCh, wantP2, name, "p2")
}

func (e *hostifE2EEnv) buildIPv6(dstMAC net.HardwareAddr, srcIP, dstIP string, proto layers.IPProtocol, hop uint8, l4 ...gopacket.SerializableLayer) []byte {
	e.t.Helper()
	eth := &layers.Ethernet{SrcMAC: e.srcMAC, DstMAC: dstMAC, EthernetType: layers.EthernetTypeIPv6}
	ip6 := &layers.IPv6{Version: 6, NextHeader: proto, HopLimit: hop, SrcIP: net.ParseIP(srcIP), DstIP: net.ParseIP(dstIP)}
	if c, ok := l4[0].(interface {
		SetNetworkLayerForChecksum(gopacket.NetworkLayer) error
	}); ok {
		e.must(c.SetNetworkLayerForChecksum(ip6), "SetNetworkLayerForChecksum")
	}
	buf := gopacket.NewSerializeBuffer()
	ls := append([]gopacket.SerializableLayer{eth, ip6}, l4...)
	e.must(gopacket.SerializeLayers(buf, gopacket.SerializeOptions{FixLengths: true, ComputeChecksums: true}, ls...), "SerializeLayers")
	return buf.Bytes()
}

func (e *hostifE2EEnv) buildND(dstMAC net.HardwareAddr, dstIP string, icmpType uint8, targetIP string) []byte {
	icmp := &layers.ICMPv6{TypeCode: layers.CreateICMPv6TypeCode(icmpType, 0)}
	var nd gopacket.SerializableLayer = &layers.ICMPv6NeighborSolicitation{TargetAddress: net.ParseIP(targetIP)}
	if icmpType == icmpv6NeighborAdvertisement {
		nd = &layers.ICMPv6NeighborAdvertisement{Flags: 0x60, TargetAddress: net.ParseIP(targetIP)}
	}
	return e.buildIPv6(dstMAC, "fe80::2", dstIP, layers.IPProtocolICMPv6, 255, icmp, nd)
}

func TestHostifTrapNDv6(t *testing.T) {
	e := newHostifE2EEnv(t)

	e.mustOK(e.hostifClient.CreateHostifTrap(e.ctx, &saipb.CreateHostifTrapRequest{
		Switch: e.swID, TrapType: saipb.HostifTrapType_HOSTIF_TRAP_TYPE_IPV6_NEIGHBOR_DISCOVERY.Enum(),
		PacketAction: saipb.PacketAction_PACKET_ACTION_TRAP.Enum(),
	}))

	unicastNA := e.buildND(e.routerMAC, "fe80::1", icmpv6NeighborAdvertisement, "fe80::2")
	unicastNS := e.buildND(e.routerMAC, "fe80::1", icmpv6NeighborSolicitation, "fe80::1")
	multicastNS := e.buildND(net.HardwareAddr{0x33, 0x33, 0xff, 0x00, 0x00, 0x01}, "ff02::1:ff00:1", icmpv6NeighborSolicitation, "fe80::1")

	// Non-default VR with no route -> punted to CPU and LPM6_MISS_COUNTER stays 0.
	e.check("no-route unicast NA", unicastNA, e.p1HostifID, false)
	stats, err := e.swClient.GetSwitchStats(e.ctx, &saipb.GetSwitchStatsRequest{
		Oid: e.swID, CounterIds: []saipb.SwitchStat{saipb.SwitchStat_SWITCH_STAT_IN_CONFIGURED_DROP_REASONS_1_DROPPED_PKTS},
	})
	e.must(err, "GetSwitchStats")
	if len(stats.GetValues()) != 1 || stats.GetValues()[0] != 0 {
		t.Fatalf("LPM6_MISS_COUNTER = %v, want [0]", stats.GetValues())
	}

	// Install ::/0 -> next-hop in non-default VR.
	e.installDefaultIPv6Route()

	// Non-ND ICMPv6 Echo Request (type 128) forwards via ::/0 out p2; ND packets punt to CPU; non-ND multicast DHCPv6 is dropped.
	echoReq := e.buildIPv6(e.routerMAC, "2001:db8:1::2", "2001:db8:99::1", layers.IPProtocolICMPv6, 64,
		&layers.ICMPv6{TypeCode: layers.CreateICMPv6TypeCode(layers.ICMPv6TypeEchoRequest, 0)},
		&layers.ICMPv6Echo{Identifier: 1, SeqNumber: 1}, gopacket.Payload([]byte("ping")))
	e.check("non-ND ICMPv6 Echo Request ::/0 forward", echoReq, 0, true)
	e.check("::/0 unicast NA", unicastNA, e.p1HostifID, false)
	e.check("multicast NS", multicastNS, e.p1HostifID, false)

	dhcpv6Pkt := e.buildIPv6(net.HardwareAddr{0x33, 0x33, 0x00, 0x01, 0x00, 0x02}, "fe80::2", "ff02::1:2", layers.IPProtocolUDP, 1,
		&layers.UDP{SrcPort: dhcpv6ClientPort, DstPort: dhcpv6ServerPort}, gopacket.Payload([]byte("dhcpv6")))
	e.check("non-ND multicast DHCPv6", dhcpv6Pkt, 0, false)

	// Ingress ACL interaction: verify IngressActionTable still evaluates trapped ND packets.
	aclHostifID := e.createNetdevHostif(e.p2ID, "eth2")
	userTrapID := e.mustOID(e.hostifClient.CreateHostifUserDefinedTrap(e.ctx, &saipb.CreateHostifUserDefinedTrapRequest{
		Switch: e.swID, Type: saipb.HostifUserDefinedTrapType_HOSTIF_USER_DEFINED_TRAP_TYPE_ACL.Enum(),
	}))
	e.mustOK(e.hostifClient.CreateHostifTableEntry(e.ctx, &saipb.CreateHostifTableEntryRequest{
		Switch: e.swID, Type: saipb.HostifTableEntryType_HOSTIF_TABLE_ENTRY_TYPE_TRAP_ID.Enum(),
		TrapId: proto.Uint64(userTrapID), HostIf: proto.Uint64(aclHostifID),
	}))

	acl := saipb.NewAclClient(e.conn)
	aclGroupID := e.mustOID(acl.CreateAclTableGroup(e.ctx, &saipb.CreateAclTableGroupRequest{
		Switch: e.swID, AclStage: saipb.AclStage_ACL_STAGE_INGRESS.Enum(), Type: saipb.AclTableGroupType_ACL_TABLE_GROUP_TYPE_PARALLEL.Enum(),
	}))
	aclTableID := e.mustOID(acl.CreateAclTable(e.ctx, &saipb.CreateAclTableRequest{
		Switch: e.swID, AclStage: saipb.AclStage_ACL_STAGE_INGRESS.Enum(),
	}))
	e.mustOK(acl.CreateAclTableGroupMember(e.ctx, &saipb.CreateAclTableGroupMemberRequest{
		Switch: e.swID, AclTableGroupId: proto.Uint64(aclGroupID), AclTableId: proto.Uint64(aclTableID),
	}))
	e.mustOK(e.swClient.SetSwitchAttribute(e.ctx, &saipb.SetSwitchAttributeRequest{Oid: e.swID, IngressAcl: proto.Uint64(aclGroupID)}))

	e.mustOK(acl.CreateAclEntry(e.ctx, &saipb.CreateAclEntryRequest{
		Switch: e.swID, TableId: proto.Uint64(aclTableID), Priority: proto.Uint32(10),
		FieldIcmpv6Type:     &saipb.AclFieldData{Enable: true, Data: &saipb.AclFieldData_DataUint{DataUint: icmpv6NeighborAdvertisement}, Mask: &saipb.AclFieldData_MaskUint{MaskUint: 0xFF}},
		ActionSetUserTrapId: &saipb.AclActionData{Enable: true, Parameter: &saipb.AclActionData_Oid{Oid: userTrapID}},
	}))
	e.mustOK(acl.CreateAclEntry(e.ctx, &saipb.CreateAclEntryRequest{
		Switch: e.swID, TableId: proto.Uint64(aclTableID), Priority: proto.Uint32(10),
		FieldIcmpv6Type:    &saipb.AclFieldData{Enable: true, Data: &saipb.AclFieldData_DataUint{DataUint: icmpv6NeighborSolicitation}, Mask: &saipb.AclFieldData_MaskUint{MaskUint: 0xFF}},
		ActionPacketAction: &saipb.AclActionData{Enable: true, Parameter: &saipb.AclActionData_PacketAction{PacketAction: saipb.PacketAction_PACKET_ACTION_DENY}},
	}))

	e.check("Ingress ACL override NA", unicastNA, aclHostifID, false)
	e.check("Ingress ACL DENY NS", unicastNS, 0, false)
}
