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
	"testing"
	"time"

	"github.com/google/go-cmp/cmp"
	"github.com/google/gopacket"
	"github.com/google/gopacket/layers"
	"github.com/openconfig/gnmi/errdiff"
	statuspb "google.golang.org/genproto/googleapis/rpc/status"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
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
