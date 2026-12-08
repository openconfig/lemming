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
	"errors"
	"fmt"
	"net"
	"testing"

	"github.com/google/go-cmp/cmp"
	"google.golang.org/grpc"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/testing/protocmp"

	"github.com/openconfig/lemming/dataplane/dplaneopts"
	"github.com/openconfig/lemming/dataplane/forwarding/fwdconfig"
	"github.com/openconfig/lemming/dataplane/saiserver/attrmgr"

	saipb "github.com/openconfig/lemming/dataplane/proto/sai"
	fwdpb "github.com/openconfig/lemming/proto/forwarding"
)

type portTestDataplane struct {
	*fakeSwitchDataplane
	gotObjectCountersReqs []*fwdpb.ObjectCountersRequest
}

func newPortTestDataplane() *portTestDataplane {
	return &portTestDataplane{
		fakeSwitchDataplane: &fakeSwitchDataplane{},
	}
}

func (p *portTestDataplane) ObjectCounters(ctx context.Context, req *fwdpb.ObjectCountersRequest) (*fwdpb.ObjectCountersReply, error) {
	p.gotObjectCountersReqs = append(p.gotObjectCountersReqs, req)
	if p.counterRepliesIdx >= len(p.counterReplies) {
		return &fwdpb.ObjectCountersReply{}, nil
	}
	return p.fakeSwitchDataplane.ObjectCounters(ctx, req)
}

func stubGetInterface(t testing.TB, fn func(string) (*net.Interface, error)) {
	t.Helper()
	orig := getInterface
	getInterface = fn
	t.Cleanup(func() {
		getInterface = orig
	})
}

func newDirectTestPort(t testing.TB, api switchDataplaneAPI, opts *dplaneopts.Options) (*port, *attrmgr.AttrMgr) {
	t.Helper()
	if opts == nil {
		opts = dplaneopts.ResolveOpts()
	}
	if opts.HardwareProfile == nil {
		opts.HardwareProfile = &dplaneopts.HardwareProfile{}
	}
	mgr := attrmgr.New()
	srv := grpc.NewServer()
	v := newVlan(mgr, api, srv)
	q := newQueue(mgr, api, srv)
	sg := newSchedulerGroup(mgr, api, srv)
	p, err := newPort(mgr, api, srv, v, q, sg, opts)
	if err != nil {
		t.Fatalf("newPort() unexpected error: %v", err)
	}
	return p, mgr
}

func newTestPort(t testing.TB, api switchDataplaneAPI, opts *dplaneopts.Options) (saipb.PortClient, *attrmgr.AttrMgr, func()) {
	t.Helper()
	if opts == nil {
		opts = dplaneopts.ResolveOpts()
	}
	if opts.HardwareProfile == nil {
		opts.HardwareProfile = &dplaneopts.HardwareProfile{}
	}
	conn, mgr, stopFn := newTestServer(t, func(mgr *attrmgr.AttrMgr, srv *grpc.Server) {
		v := newVlan(mgr, api, srv)
		q := newQueue(mgr, api, srv)
		sg := newSchedulerGroup(mgr, api, srv)
		if _, err := newPort(mgr, api, srv, v, q, sg, opts); err != nil {
			t.Fatalf("newPort() unexpected error: %v", err)
		}
	})
	return saipb.NewPortClient(conn), mgr, stopFn
}

func newTestLAG(t testing.TB, api switchDataplaneAPI) (saipb.LagClient, *lag, *attrmgr.AttrMgr, func()) {
	t.Helper()
	var l *lag
	conn, mgr, stopFn := newTestServer(t, func(mgr *attrmgr.AttrMgr, srv *grpc.Server) {
		l = newLAG(mgr, api, srv)
	})
	return saipb.NewLagClient(conn), l, mgr, stopFn
}

func initTestSwitch(mgr *attrmgr.AttrMgr, portList []uint64) uint64 {
	swID := mgr.NextID()
	mgr.SetType(fmt.Sprint(swID), saipb.ObjectType_OBJECT_TYPE_SWITCH)
	ports := []uint64{}
	ports = append(ports, portList...)
	mgr.StoreAttributes(swID, &saipb.SwitchAttribute{
		PortList:            ports,
		NumberOfActivePorts: proto.Uint32(uint32(len(ports))),
	})
	return swID
}

func seqOIDs(start uint64, count int) []uint64 {
	out := make([]uint64, count)
	for i := 0; i < count; i++ {
		out[i] = start + uint64(i)
	}
	return out
}

func wantPortAttr(portID uint64, lanes []uint32, adminState, autoNeg bool, vlanID uint32, operStatus saipb.PortOperStatus) *saipb.PortAttribute {
	queues := seqOIDs(portID+1, numQueues)
	sgs := seqOIDs(portID+1+numQueues, numQueues)
	return &saipb.PortAttribute{
		QosNumberOfQueues:                proto.Uint32(numQueues),
		QosQueueList:                     queues,
		QosNumberOfSchedulerGroups:       proto.Uint32(numQueues),
		QosSchedulerGroupList:            sgs,
		FloodStormControlPolicerId:       proto.Uint64(0),
		BroadcastStormControlPolicerId:   proto.Uint64(0),
		MulticastStormControlPolicerId:   proto.Uint64(0),
		IngressAcl:                       proto.Uint64(0),
		EgressAcl:                        proto.Uint64(0),
		IngressMacsecAcl:                 proto.Uint64(0),
		EgressMacsecAcl:                  proto.Uint64(0),
		IngressSamplepacketEnable:        proto.Uint64(0),
		EgressSamplepacketEnable:         proto.Uint64(0),
		PolicerId:                        proto.Uint64(0),
		QosDot1PToTcMap:                  proto.Uint64(0),
		QosDot1PToColorMap:               proto.Uint64(0),
		QosDscpToTcMap:                   proto.Uint64(0),
		QosDscpToColorMap:                proto.Uint64(0),
		QosTcToQueueMap:                  proto.Uint64(0),
		QosTcAndColorToDot1PMap:          proto.Uint64(0),
		QosTcAndColorToDscpMap:           proto.Uint64(0),
		QosTcToPriorityGroupMap:          proto.Uint64(0),
		QosPfcPriorityToPriorityGroupMap: proto.Uint64(0),
		QosPfcPriorityToQueueMap:         proto.Uint64(0),
		QosSchedulerProfileId:            proto.Uint64(0),
		IsolationGroup:                   proto.Uint64(0),
		PortSerdesId:                     proto.Uint64(0),
		QosMplsExpToTcMap:                proto.Uint64(0),
		QosMplsExpToColorMap:             proto.Uint64(0),
		QosTcAndColorToMplsExpMap:        proto.Uint64(0),
		SystemPort:                       proto.Uint64(0),
		QosDscpToForwardingClassMap:      proto.Uint64(0),
		QosMplsExpToForwardingClassMap:   proto.Uint64(0),
		IpsecPort:                        proto.Uint64(0),
		SupportedSpeed:                   []uint32{1000, 10000, 40000, 50000, 100000, 200000, 400000, 800000},
		OperSpeed:                        proto.Uint32(40000),
		SupportedFecMode:                 []saipb.PortFecMode{saipb.PortFecMode_PORT_FEC_MODE_NONE},
		NumberOfIngressPriorityGroups:    proto.Uint32(0),
		QosMaximumHeadroomSize:           proto.Uint32(0),
		AdminState:                       proto.Bool(adminState),
		AutoNegMode:                      proto.Bool(autoNeg),
		Mtu:                              proto.Uint32(1514),
		HwLaneList:                       lanes,
		PortVlanId:                       proto.Uint32(vlanID),
		OperStatus:                       operStatus.Enum(),
	}
}

func wantPortVlanEntryReq(nid uint64, vlanID uint32) *fwdpb.TableEntryAddRequest {
	req := fwdconfig.TableEntryAddRequest("foo", VlanTable).AppendEntry(
		fwdconfig.EntryDesc(fwdconfig.ExactEntry(
			fwdconfig.PacketFieldBytes(fwdpb.PacketFieldNum_PACKET_FIELD_NUM_PACKET_PORT_INPUT).WithUint64(nid),
		)),
	).Build()
	req.Entries[0].Actions = []*fwdpb.ActionDesc{
		fwdconfig.Action(fwdconfig.EncapAction(fwdpb.PacketHeaderId_PACKET_HEADER_ID_ETHERNET_VLAN)).Build(),
		fwdconfig.Action(fwdconfig.UpdateAction(fwdpb.UpdateType_UPDATE_TYPE_SET, fwdpb.PacketFieldNum_PACKET_FIELD_NUM_VLAN_TAG).WithUint64Value(uint64(vlanID))).Build(),
	}
	return req
}

func TestPipelines(t *testing.T) {
	tests := []struct {
		desc string
		got  []*fwdpb.ActionDesc
		want []*fwdpb.ActionDesc
	}{{
		desc: "pre-ingress pipeline",
		got:  getPreIngressPipeline(),
		want: []*fwdpb.ActionDesc{
			fwdconfig.Action(fwdconfig.LookupAction(inputIfaceTable)).Build(),
			fwdconfig.Action(fwdconfig.LookupAction(IngressVRFTable)).Build(),
			fwdconfig.Action(fwdconfig.LookupAction(tunTermTable)).Build(),
			fwdconfig.Action(fwdconfig.LookupAction(PreIngressActionTable)).Build(),
			fwdconfig.Action(fwdconfig.LookupAction(MyMacTable)).Build(),
		},
	}, {
		desc: "l3 pipeline with ip validation",
		got:  getL3Pipeline(false),
		want: []*fwdpb.ActionDesc{
			fwdconfig.Action(fwdconfig.LookupAction(FIBSelectorTable)).Build(),
			fwdconfig.Action(fwdconfig.LookupAction(IngressActionTable)).Build(),
			fwdconfig.Action(fwdconfig.LookupAction(outputIfaceTable)).Build(),
			fwdconfig.Action(fwdconfig.LookupAction(EgressActionTable)).Build(),
			fwdconfig.Action(fwdconfig.LookupAction(invalidIngress)).Build(),
			fwdconfig.Action(fwdconfig.LookupAction(outputTable)).Build(),
			{ActionType: fwdpb.ActionType_ACTION_TYPE_OUTPUT},
		},
	}, {
		desc: "l3 pipeline skip ip validation",
		got:  getL3Pipeline(true),
		want: []*fwdpb.ActionDesc{
			fwdconfig.Action(fwdconfig.LookupAction(FIBSelectorTable)).Build(),
			fwdconfig.Action(fwdconfig.LookupAction(IngressActionTable)).Build(),
			fwdconfig.Action(fwdconfig.LookupAction(outputIfaceTable)).Build(),
			fwdconfig.Action(fwdconfig.LookupAction(EgressActionTable)).Build(),
			fwdconfig.Action(fwdconfig.LookupAction(outputTable)).Build(),
			{ActionType: fwdpb.ActionType_ACTION_TYPE_OUTPUT},
		},
	}, {
		desc: "l2 pipeline",
		got:  getL2Pipeline(),
		want: []*fwdpb.ActionDesc{
			fwdconfig.Action(fwdconfig.LookupAction(IngressActionTable)).Build(),
			fwdconfig.Action(fwdconfig.LookupAction(outputTable)).Build(),
			{ActionType: fwdpb.ActionType_ACTION_TYPE_OUTPUT},
		},
	}}
	for _, tt := range tests {
		t.Run(tt.desc, func(t *testing.T) {
			if d := cmp.Diff(tt.got, tt.want, protocmp.Transform()); d != "" {
				t.Errorf("pipeline mismatch (-got,+want):\n%s", d)
			}
		})
	}
}

func TestCreatePort(t *testing.T) {
	tests := []struct {
		desc          string
		portType      fwdpb.PortType
		ifaceErr      error
		existingPorts []uint64
		req           *saipb.CreatePortRequest
		wantOID       uint64
		wantCreateReq *fwdpb.PortCreateRequest
		wantUpdateReq *fwdpb.PortUpdateRequest
		wantVlanReq   *fwdpb.TableEntryAddRequest
		wantAttr      *saipb.PortAttribute
		wantPortList  []uint64
	}{{
		desc:          "kernel port admin up default vlan",
		portType:      fwdpb.PortType_PORT_TYPE_KERNEL,
		existingPorts: []uint64{99},
		req: &saipb.CreatePortRequest{
			HwLaneList:  []uint32{1},
			AdminState:  proto.Bool(true),
			AutoNegMode: proto.Bool(true),
		},
		wantOID: 2,
		wantCreateReq: &fwdpb.PortCreateRequest{
			ContextId: &fwdpb.ContextId{Id: "foo"},
			Port: &fwdpb.PortDesc{
				PortId:   &fwdpb.PortId{ObjectId: &fwdpb.ObjectId{Id: "2"}},
				PortType: fwdpb.PortType_PORT_TYPE_KERNEL,
				Port: &fwdpb.PortDesc_Kernel{
					Kernel: &fwdpb.KernelPortDesc{
						DeviceName: "eth1",
						AdminState: true,
					},
				},
			},
		},
		wantUpdateReq: &fwdpb.PortUpdateRequest{
			ContextId: &fwdpb.ContextId{Id: "foo"},
			PortId:    &fwdpb.PortId{ObjectId: &fwdpb.ObjectId{Id: "2"}},
			Update: &fwdpb.PortUpdateDesc{
				Port: &fwdpb.PortUpdateDesc_Kernel{
					Kernel: &fwdpb.KernelPortUpdateDesc{
						Inputs: getPreIngressPipeline(),
					},
				},
			},
		},
		wantVlanReq:  wantPortVlanEntryReq(2, DefaultVlanId),
		wantAttr:     wantPortAttr(2, []uint32{1}, true, true, DefaultVlanId, saipb.PortOperStatus_PORT_OPER_STATUS_UP),
		wantPortList: []uint64{99, 2},
	}, {
		desc:     "kernel port admin down custom vlan multi-lane",
		portType: fwdpb.PortType_PORT_TYPE_KERNEL,
		req: &saipb.CreatePortRequest{
			HwLaneList: []uint32{4, 5, 6, 7},
			AdminState: proto.Bool(false),
			PortVlanId: proto.Uint32(100),
		},
		wantOID: 2,
		wantCreateReq: &fwdpb.PortCreateRequest{
			ContextId: &fwdpb.ContextId{Id: "foo"},
			Port: &fwdpb.PortDesc{
				PortId:   &fwdpb.PortId{ObjectId: &fwdpb.ObjectId{Id: "2"}},
				PortType: fwdpb.PortType_PORT_TYPE_KERNEL,
				Port: &fwdpb.PortDesc_Kernel{
					Kernel: &fwdpb.KernelPortDesc{
						DeviceName: "eth4",
						AdminState: false,
					},
				},
			},
		},
		wantUpdateReq: &fwdpb.PortUpdateRequest{
			ContextId: &fwdpb.ContextId{Id: "foo"},
			PortId:    &fwdpb.PortId{ObjectId: &fwdpb.ObjectId{Id: "2"}},
			Update: &fwdpb.PortUpdateDesc{
				Port: &fwdpb.PortUpdateDesc_Kernel{
					Kernel: &fwdpb.KernelPortUpdateDesc{
						Inputs: getPreIngressPipeline(),
					},
				},
			},
		},
		wantVlanReq:  wantPortVlanEntryReq(2, 100),
		wantAttr:     wantPortAttr(2, []uint32{4, 5, 6, 7}, false, false, 100, saipb.PortOperStatus_PORT_OPER_STATUS_DOWN),
		wantPortList: []uint64{2},
	}, {
		desc:     "kernel port falls back to dummy when interface missing",
		portType: fwdpb.PortType_PORT_TYPE_KERNEL,
		ifaceErr: errors.New("no such network interface"),
		req: &saipb.CreatePortRequest{
			HwLaneList: []uint32{3},
			AdminState: proto.Bool(true),
		},
		wantOID: 2,
		wantCreateReq: &fwdpb.PortCreateRequest{
			ContextId: &fwdpb.ContextId{Id: "foo"},
			Port: &fwdpb.PortDesc{
				PortId:   &fwdpb.PortId{ObjectId: &fwdpb.ObjectId{Id: "2"}},
				PortType: fwdpb.PortType_PORT_TYPE_DUMMY,
				Port: &fwdpb.PortDesc_Dummy{
					Dummy: &fwdpb.DummyPortDesc{
						DeviceName: "eth3",
						AdminState: true,
					},
				},
			},
		},
		wantAttr:     wantPortAttr(2, []uint32{3}, true, false, DefaultVlanId, saipb.PortOperStatus_PORT_OPER_STATUS_DOWN),
		wantPortList: []uint64{2},
	}, {
		desc:     "fake port admin up explicit vlan 0",
		portType: fwdpb.PortType_PORT_TYPE_FAKE,
		req: &saipb.CreatePortRequest{
			HwLaneList: []uint32{2},
			AdminState: proto.Bool(true),
			PortVlanId: proto.Uint32(0),
		},
		wantOID: 2,
		wantCreateReq: &fwdpb.PortCreateRequest{
			ContextId: &fwdpb.ContextId{Id: "foo"},
			Port: &fwdpb.PortDesc{
				PortId:   &fwdpb.PortId{ObjectId: &fwdpb.ObjectId{Id: "2"}},
				PortType: fwdpb.PortType_PORT_TYPE_FAKE,
				Port: &fwdpb.PortDesc_Fake{
					Fake: &fwdpb.FakePortDesc{
						HwLane: 2,
					},
				},
			},
		},
		wantUpdateReq: &fwdpb.PortUpdateRequest{
			ContextId: &fwdpb.ContextId{Id: "foo"},
			PortId:    &fwdpb.PortId{ObjectId: &fwdpb.ObjectId{Id: "2"}},
			Update: &fwdpb.PortUpdateDesc{
				Port: &fwdpb.PortUpdateDesc_Kernel{
					Kernel: &fwdpb.KernelPortUpdateDesc{
						Inputs: getPreIngressPipeline(),
					},
				},
			},
		},
		wantVlanReq:  wantPortVlanEntryReq(2, 0),
		wantAttr:     wantPortAttr(2, []uint32{2}, true, false, 0, saipb.PortOperStatus_PORT_OPER_STATUS_UP),
		wantPortList: []uint64{2},
	}}

	for _, tt := range tests {
		t.Run(tt.desc, func(t *testing.T) {
			stubGetInterface(t, func(name string) (*net.Interface, error) {
				if tt.ifaceErr != nil {
					return nil, tt.ifaceErr
				}
				return &net.Interface{Name: name}, nil
			})

			dplane := newPortTestDataplane()
			c, mgr, stopFn := newTestPort(t, dplane, &dplaneopts.Options{
				PortType: tt.portType,
			})
			defer stopFn()

			swID := initTestSwitch(mgr, tt.existingPorts)

			got, err := c.CreatePort(context.Background(), tt.req)
			if err != nil {
				t.Fatalf("CreatePort() unexpected error: %v", err)
			}

			if got.GetOid() != tt.wantOID {
				t.Errorf("CreatePort() OID = %d, want %d", got.GetOid(), tt.wantOID)
			}
			if gotType := mgr.GetType(fmt.Sprint(got.GetOid())); gotType != saipb.ObjectType_OBJECT_TYPE_PORT {
				t.Errorf("object type = %v, want OBJECT_TYPE_PORT", gotType)
			}

			if len(dplane.gotPortCreateReqs) != 1 {
				t.Fatalf("got %d PortCreate calls, want 1", len(dplane.gotPortCreateReqs))
			}
			if d := cmp.Diff(dplane.gotPortCreateReqs[0], tt.wantCreateReq, protocmp.Transform()); d != "" {
				t.Errorf("PortCreateRequest diff (-got,+want):\n%s", d)
			}

			if tt.wantUpdateReq == nil {
				if len(dplane.gotPortUpdateReqs) != 0 {
					t.Errorf("expected no PortUpdate calls, got %d", len(dplane.gotPortUpdateReqs))
				}
			} else {
				if len(dplane.gotPortUpdateReqs) != 1 {
					t.Fatalf("got %d PortUpdate calls, want 1", len(dplane.gotPortUpdateReqs))
				}
				if d := cmp.Diff(dplane.gotPortUpdateReqs[0], tt.wantUpdateReq, protocmp.Transform()); d != "" {
					t.Errorf("PortUpdateRequest diff (-got,+want):\n%s", d)
				}
			}

			if tt.wantVlanReq == nil {
				if len(dplane.gotEntryAddReqs) != 0 {
					t.Errorf("expected no TableEntryAdd calls, got %d", len(dplane.gotEntryAddReqs))
				}
			} else {
				if len(dplane.gotEntryAddReqs) != 1 {
					t.Fatalf("got %d TableEntryAdd calls, want 1", len(dplane.gotEntryAddReqs))
				}
				if d := cmp.Diff(dplane.gotEntryAddReqs[0], tt.wantVlanReq, protocmp.Transform()); d != "" {
					t.Errorf("TableEntryAddRequest diff (-got,+want):\n%s", d)
				}
			}

			attr := &saipb.PortAttribute{}
			if err := mgr.PopulateAllAttributes(fmt.Sprint(got.GetOid()), attr); err != nil {
				t.Fatalf("PopulateAllAttributes(port) error: %v", err)
			}
			if d := cmp.Diff(attr, tt.wantAttr, protocmp.Transform()); d != "" {
				t.Errorf("PortAttribute diff (-got,+want):\n%s", d)
			}

			// Verify empty-list attributes are recorded as set in attrmgr.
			if _, err := c.GetPortAttribute(context.Background(), &saipb.GetPortAttributeRequest{
				Oid: got.GetOid(),
				AttrType: []saipb.PortAttr{
					saipb.PortAttr_PORT_ATTR_INGRESS_PRIORITY_GROUP_LIST,
					saipb.PortAttr_PORT_ATTR_TAM_OBJECT,
				},
			}); err != nil {
				t.Errorf("GetPortAttribute() for empty list attrs failed: %v", err)
			}

			// Verify created queues and scheduler groups.
			queues := attr.GetQosQueueList()
			sgs := attr.GetQosSchedulerGroupList()
			for i, qOID := range queues {
				qAttr := &saipb.QueueAttribute{}
				if err := mgr.PopulateAllAttributes(fmt.Sprint(qOID), qAttr); err != nil {
					t.Fatalf("PopulateAllAttributes(queue %d) error: %v", qOID, err)
				}
				wantQ := &saipb.QueueAttribute{
					Type:                saipb.QueueType_QUEUE_TYPE_ALL.Enum(),
					Port:                proto.Uint64(got.GetOid()),
					Index:               proto.Uint32(uint32(i)),
					ParentSchedulerNode: proto.Uint64(got.GetOid()),
					WredProfileId:       proto.Uint64(0),
					BufferProfileId:     proto.Uint64(0),
					SchedulerProfileId:  proto.Uint64(0),
				}
				if d := cmp.Diff(qAttr, wantQ, protocmp.Transform()); d != "" {
					t.Errorf("queue[%d] attr diff (-got,+want):\n%s", i, d)
				}

				sgAttr := &saipb.SchedulerGroupAttribute{}
				if err := mgr.PopulateAllAttributes(fmt.Sprint(sgs[i]), sgAttr); err != nil {
					t.Fatalf("PopulateAllAttributes(sg %d) error: %v", sgs[i], err)
				}
				wantSG := &saipb.SchedulerGroupAttribute{
					PortId:             proto.Uint64(got.GetOid()),
					SchedulerProfileId: proto.Uint64(0),
					ParentNode:         proto.Uint64(got.GetOid()),
					ChildCount:         proto.Uint32(1),
					ChildList:          []uint64{qOID},
				}
				if d := cmp.Diff(sgAttr, wantSG, protocmp.Transform()); d != "" {
					t.Errorf("schedulerGroup[%d] attr diff (-got,+want):\n%s", i, d)
				}
			}

			swResp := &saipb.GetSwitchAttributeResponse{}
			if err := mgr.PopulateAttributes(&saipb.GetSwitchAttributeRequest{
				Oid: swID,
				AttrType: []saipb.SwitchAttr{
					saipb.SwitchAttr_SWITCH_ATTR_PORT_LIST,
					saipb.SwitchAttr_SWITCH_ATTR_NUMBER_OF_ACTIVE_PORTS,
				},
			}, swResp); err != nil {
				t.Fatalf("PopulateAttributes(switch) error: %v", err)
			}
			if d := cmp.Diff(swResp.GetAttr().GetPortList(), tt.wantPortList); d != "" {
				t.Errorf("switch PortList diff (-got,+want):\n%s", d)
			}
			if gotCount, wantCount := swResp.GetAttr().GetNumberOfActivePorts(), uint32(len(tt.wantPortList)); gotCount != wantCount {
				t.Errorf("switch NumberOfActivePorts = %d, want %d", gotCount, wantCount)
			}
		})
	}
}

func TestCreatePorts(t *testing.T) {
	t.Run("multiple ports success", func(t *testing.T) {
		dplane := newPortTestDataplane()
		c, mgr, stopFn := newTestPort(t, dplane, &dplaneopts.Options{
			PortType: fwdpb.PortType_PORT_TYPE_FAKE,
		})
		defer stopFn()
		swID := initTestSwitch(mgr, []uint64{})

		resp, err := c.CreatePorts(context.Background(), &saipb.CreatePortsRequest{
			Reqs: []*saipb.CreatePortRequest{
				{HwLaneList: []uint32{1}, AdminState: proto.Bool(true), Speed: proto.Uint32(100000)},
				{HwLaneList: []uint32{2}, AdminState: proto.Bool(false), Speed: proto.Uint32(40000), PortVlanId: proto.Uint32(20)},
			},
		})
		if err != nil {
			t.Fatalf("CreatePorts() unexpected error: %v", err)
		}
		wantOIDs := []uint64{2, 27}
		gotOIDs := make([]uint64, 0, len(resp.GetResps()))
		for _, r := range resp.GetResps() {
			gotOIDs = append(gotOIDs, r.GetOid())
		}
		if d := cmp.Diff(gotOIDs, wantOIDs); d != "" {
			t.Errorf("CreatePorts() OIDs diff (-got,+want):\n%s", d)
		}

		// Verify InvokeAndSave persisted request-only attributes (e.g. Speed).
		for i, wantSpeed := range []uint32{100000, 40000} {
			attrResp, err := c.GetPortAttribute(context.Background(), &saipb.GetPortAttributeRequest{
				Oid:      wantOIDs[i],
				AttrType: []saipb.PortAttr{saipb.PortAttr_PORT_ATTR_SPEED},
			})
			if err != nil {
				t.Fatalf("GetPortAttribute(%d) unexpected error: %v", wantOIDs[i], err)
			}
			if attrResp.GetAttr().GetSpeed() != wantSpeed {
				t.Errorf("port %d Speed = %d, want %d", wantOIDs[i], attrResp.GetAttr().GetSpeed(), wantSpeed)
			}
		}

		swResp := &saipb.GetSwitchAttributeResponse{}
		if err := mgr.PopulateAttributes(&saipb.GetSwitchAttributeRequest{
			Oid: swID,
			AttrType: []saipb.SwitchAttr{
				saipb.SwitchAttr_SWITCH_ATTR_PORT_LIST,
				saipb.SwitchAttr_SWITCH_ATTR_NUMBER_OF_ACTIVE_PORTS,
			},
		}, swResp); err != nil {
			t.Fatalf("PopulateAttributes(switch) error: %v", err)
		}
		if d := cmp.Diff(swResp.GetAttr().GetPortList(), wantOIDs); d != "" {
			t.Errorf("switch PortList diff (-got,+want):\n%s", d)
		}
		if swResp.GetAttr().GetNumberOfActivePorts() != 2 {
			t.Errorf("switch NumberOfActivePorts = %d, want 2", swResp.GetAttr().GetNumberOfActivePorts())
		}
	})

	t.Run("empty request list", func(t *testing.T) {
		dplane := newPortTestDataplane()
		c, mgr, stopFn := newTestPort(t, dplane, &dplaneopts.Options{
			PortType: fwdpb.PortType_PORT_TYPE_FAKE,
		})
		defer stopFn()
		swID := initTestSwitch(mgr, []uint64{7})

		resp, err := c.CreatePorts(context.Background(), &saipb.CreatePortsRequest{})
		if err != nil {
			t.Fatalf("CreatePorts() unexpected error: %v", err)
		}
		if len(resp.GetResps()) != 0 {
			t.Errorf("got %d responses, want 0", len(resp.GetResps()))
		}
		swResp := &saipb.GetSwitchAttributeResponse{}
		if err := mgr.PopulateAttributes(&saipb.GetSwitchAttributeRequest{
			Oid:      swID,
			AttrType: []saipb.SwitchAttr{saipb.SwitchAttr_SWITCH_ATTR_PORT_LIST},
		}, swResp); err != nil {
			t.Fatalf("PopulateAttributes(switch) error: %v", err)
		}
		if d := cmp.Diff(swResp.GetAttr().GetPortList(), []uint64{7}); d != "" {
			t.Errorf("switch PortList diff (-got,+want):\n%s", d)
		}
	})
}

func TestCreateCPUPort(t *testing.T) {
	dplane := newPortTestDataplane()
	p, mgr := newDirectTestPort(t, dplane, nil)

	id, err := p.createCPUPort(context.Background())
	if err != nil {
		t.Fatalf("createCPUPort() unexpected error: %v", err)
	}
	if id != 1 {
		t.Fatalf("createCPUPort() id = %d, want 1", id)
	}
	if gotType := mgr.GetType("1"); gotType != saipb.ObjectType_OBJECT_TYPE_PORT {
		t.Errorf("object type = %v, want OBJECT_TYPE_PORT", gotType)
	}

	wantCreate := &fwdpb.PortCreateRequest{
		ContextId: &fwdpb.ContextId{Id: "foo"},
		Port: &fwdpb.PortDesc{
			PortType: fwdpb.PortType_PORT_TYPE_CPU_PORT,
			PortId:   &fwdpb.PortId{ObjectId: &fwdpb.ObjectId{Id: "1"}},
			Port: &fwdpb.PortDesc_Cpu{
				Cpu: &fwdpb.CPUPortDesc{RemotePort: true},
			},
		},
	}
	if len(dplane.gotPortCreateReqs) != 1 {
		t.Fatalf("got %d PortCreate calls, want 1", len(dplane.gotPortCreateReqs))
	}
	if d := cmp.Diff(dplane.gotPortCreateReqs[0], wantCreate, protocmp.Transform()); d != "" {
		t.Errorf("PortCreateRequest diff (-got,+want):\n%s", d)
	}

	wantUpdate := &fwdpb.PortUpdateRequest{
		ContextId: &fwdpb.ContextId{Id: "foo"},
		PortId:    &fwdpb.PortId{ObjectId: &fwdpb.ObjectId{Id: "1"}},
		Update: &fwdpb.PortUpdateDesc{
			Port: &fwdpb.PortUpdateDesc_Cpu{
				Cpu: &fwdpb.CPUPortUpdateDesc{
					Inputs: []*fwdpb.ActionDesc{
						fwdconfig.Action(fwdconfig.LookupAction(L2MCGroupTable)).Build(),
						fwdconfig.Action(fwdconfig.LookupAction(hostifToPortTable)).Build(),
					},
					Outputs: []*fwdpb.ActionDesc{
						fwdconfig.Action(fwdconfig.LookupAction(trapIDToHostifTable)).Build(),
					},
				},
			},
		},
	}
	if len(dplane.gotPortUpdateReqs) != 1 {
		t.Fatalf("got %d PortUpdate calls, want 1", len(dplane.gotPortUpdateReqs))
	}
	if d := cmp.Diff(dplane.gotPortUpdateReqs[0], wantUpdate, protocmp.Transform()); d != "" {
		t.Errorf("PortUpdateRequest diff (-got,+want):\n%s", d)
	}

	gotAttr := &saipb.PortAttribute{}
	if err := mgr.PopulateAllAttributes("1", gotAttr); err != nil {
		t.Fatalf("PopulateAllAttributes() error: %v", err)
	}
	queues := seqOIDs(2, numCpuQueues)
	sgs := seqOIDs(2+numCpuQueues, numCpuQueues)
	wantAttr := &saipb.PortAttribute{
		Type:                             saipb.PortType_PORT_TYPE_CPU.Enum(),
		QosNumberOfQueues:                proto.Uint32(numCpuQueues),
		QosQueueList:                     queues,
		QosNumberOfSchedulerGroups:       proto.Uint32(numCpuQueues),
		QosSchedulerGroupList:            sgs,
		FloodStormControlPolicerId:       proto.Uint64(0),
		BroadcastStormControlPolicerId:   proto.Uint64(0),
		MulticastStormControlPolicerId:   proto.Uint64(0),
		IngressAcl:                       proto.Uint64(0),
		EgressAcl:                        proto.Uint64(0),
		IngressMacsecAcl:                 proto.Uint64(0),
		EgressMacsecAcl:                  proto.Uint64(0),
		IngressSamplepacketEnable:        proto.Uint64(0),
		EgressSamplepacketEnable:         proto.Uint64(0),
		PolicerId:                        proto.Uint64(0),
		QosDot1PToTcMap:                  proto.Uint64(0),
		QosDot1PToColorMap:               proto.Uint64(0),
		QosDscpToTcMap:                   proto.Uint64(0),
		QosDscpToColorMap:                proto.Uint64(0),
		QosTcToQueueMap:                  proto.Uint64(0),
		QosTcAndColorToDot1PMap:          proto.Uint64(0),
		QosTcAndColorToDscpMap:           proto.Uint64(0),
		QosTcToPriorityGroupMap:          proto.Uint64(0),
		QosPfcPriorityToPriorityGroupMap: proto.Uint64(0),
		QosPfcPriorityToQueueMap:         proto.Uint64(0),
		QosSchedulerProfileId:            proto.Uint64(0),
		IsolationGroup:                   proto.Uint64(0),
		PortSerdesId:                     proto.Uint64(0),
		QosMplsExpToTcMap:                proto.Uint64(0),
		QosMplsExpToColorMap:             proto.Uint64(0),
		QosTcAndColorToMplsExpMap:        proto.Uint64(0),
		SystemPort:                       proto.Uint64(0),
		QosDscpToForwardingClassMap:      proto.Uint64(0),
		QosMplsExpToForwardingClassMap:   proto.Uint64(0),
		IpsecPort:                        proto.Uint64(0),
		SupportedSpeed:                   []uint32{1024},
		OperSpeed:                        proto.Uint32(1024),
		SupportedFecMode:                 []saipb.PortFecMode{saipb.PortFecMode_PORT_FEC_MODE_NONE},
		NumberOfIngressPriorityGroups:    proto.Uint32(0),
		QosMaximumHeadroomSize:           proto.Uint32(0),
		AdminState:                       proto.Bool(true),
		AutoNegMode:                      proto.Bool(false),
		Mtu:                              proto.Uint32(1514),
		OperStatus:                       saipb.PortOperStatus_PORT_OPER_STATUS_UP.Enum(),
	}
	if d := cmp.Diff(gotAttr, wantAttr, protocmp.Transform()); d != "" {
		t.Errorf("CPU PortAttribute diff (-got,+want):\n%s", d)
	}
}

func TestSetPortAttribute(t *testing.T) {
	fecModes := []*dplaneopts.FECMode{{
		Speed: 100000,
		Lanes: 4,
		Modes: []string{
			saipb.PortFecModeExtended_PORT_FEC_MODE_EXTENDED_RS528.String(),
			saipb.PortFecModeExtended_PORT_FEC_MODE_EXTENDED_RS544.String(),
		},
	}}

	tests := []struct {
		desc          string
		fecModes      []*dplaneopts.FECMode
		storedAttr    *saipb.PortAttribute
		ifaceErr      error
		req           *saipb.SetPortAttributeRequest
		wantStateReqs []*fwdpb.PortStateRequest
	}{{
		desc: "admin state up",
		req: &saipb.SetPortAttributeRequest{
			Oid:        10,
			AdminState: proto.Bool(true),
		},
		wantStateReqs: []*fwdpb.PortStateRequest{{
			ContextId: &fwdpb.ContextId{Id: "foo"},
			PortId:    &fwdpb.PortId{ObjectId: &fwdpb.ObjectId{Id: "10"}},
			Operation: &fwdpb.PortInfo{AdminStatus: fwdpb.PortState_PORT_STATE_ENABLED_UP},
		}},
	}, {
		desc: "admin state down",
		req: &saipb.SetPortAttributeRequest{
			Oid:        10,
			AdminState: proto.Bool(false),
		},
		wantStateReqs: []*fwdpb.PortStateRequest{{
			ContextId: &fwdpb.ContextId{Id: "foo"},
			PortId:    &fwdpb.PortId{ObjectId: &fwdpb.ObjectId{Id: "10"}},
			Operation: &fwdpb.PortInfo{AdminStatus: fwdpb.PortState_PORT_STATE_DISABLED_DOWN},
		}},
	}, {
		desc: "no admin state does not call PortState",
		req: &saipb.SetPortAttributeRequest{
			Oid:         10,
			AutoNegMode: proto.Bool(true),
		},
	}, {
		desc: "fec mode allowed when hardware profile has no rules",
		req: &saipb.SetPortAttributeRequest{
			Oid:             10,
			FecModeExtended: saipb.PortFecModeExtended_PORT_FEC_MODE_EXTENDED_FC.Enum(),
		},
	}, {
		desc:     "fec mode supported by hardware profile",
		fecModes: fecModes,
		storedAttr: &saipb.PortAttribute{
			Speed:      proto.Uint32(100000),
			HwLaneList: []uint32{1, 2, 3, 4},
		},
		req: &saipb.SetPortAttributeRequest{
			Oid:             10,
			FecModeExtended: saipb.PortFecModeExtended_PORT_FEC_MODE_EXTENDED_RS528.Enum(),
		},
	}, {
		desc:     "fec mode NONE always supported",
		fecModes: fecModes,
		storedAttr: &saipb.PortAttribute{
			Speed:      proto.Uint32(10000),
			HwLaneList: []uint32{1},
		},
		req: &saipb.SetPortAttributeRequest{
			Oid:             10,
			FecModeExtended: saipb.PortFecModeExtended_PORT_FEC_MODE_EXTENDED_NONE.Enum(),
		},
	}, {
		desc: "mtu skipped when interface does not exist",
		storedAttr: &saipb.PortAttribute{
			Speed:      proto.Uint32(100000),
			HwLaneList: []uint32{999999},
		},
		ifaceErr: errors.New("no such interface"),
		req: &saipb.SetPortAttributeRequest{
			Oid: 10,
			Mtu: proto.Uint32(9000),
		},
	}}

	for _, tt := range tests {
		t.Run(tt.desc, func(t *testing.T) {
			stubGetInterface(t, func(name string) (*net.Interface, error) {
				if tt.ifaceErr != nil {
					return nil, tt.ifaceErr
				}
				return &net.Interface{Name: name}, nil
			})

			dplane := newPortTestDataplane()
			c, mgr, stopFn := newTestPort(t, dplane, &dplaneopts.Options{
				HardwareProfile: &dplaneopts.HardwareProfile{
					FECModes: tt.fecModes,
				},
			})
			defer stopFn()

			if tt.storedAttr != nil {
				mgr.StoreAttributes(tt.req.GetOid(), tt.storedAttr)
			}

			if _, err := c.SetPortAttribute(context.Background(), tt.req); err != nil {
				t.Fatalf("SetPortAttribute() unexpected error: %v", err)
			}
			if d := cmp.Diff(dplane.gotPortStateReq, tt.wantStateReqs, protocmp.Transform()); d != "" {
				t.Errorf("PortStateRequests diff (-got,+want):\n%s", d)
			}
		})
	}
}

func TestCheckFECMode(t *testing.T) {
	modes := []*dplaneopts.FECMode{
		{
			Speed: 100000,
			Lanes: 4,
			Modes: []string{saipb.PortFecModeExtended_PORT_FEC_MODE_EXTENDED_RS528.String()},
		},
		{
			Speed: 400000,
			Lanes: 8,
			Modes: []string{
				saipb.PortFecModeExtended_PORT_FEC_MODE_EXTENDED_RS544.String(),
				saipb.PortFecModeExtended_PORT_FEC_MODE_EXTENDED_RS544_INTERLEAVED.String(),
			},
		},
	}

	tests := []struct {
		desc    string
		newMode saipb.PortFecModeExtended
		speed   int
		lanes   int
		modes   []*dplaneopts.FECMode
		want    bool
	}{{
		desc:    "matching first entry",
		newMode: saipb.PortFecModeExtended_PORT_FEC_MODE_EXTENDED_RS528,
		speed:   100000,
		lanes:   4,
		modes:   modes,
		want:    true,
	}, {
		desc:    "matching second entry",
		newMode: saipb.PortFecModeExtended_PORT_FEC_MODE_EXTENDED_RS544_INTERLEAVED,
		speed:   400000,
		lanes:   8,
		modes:   modes,
		want:    true,
	}, {
		desc:    "unsupported mode for matching speed and lanes",
		newMode: saipb.PortFecModeExtended_PORT_FEC_MODE_EXTENDED_FC,
		speed:   100000,
		lanes:   4,
		modes:   modes,
		want:    false,
	}, {
		desc:    "mismatched speed",
		newMode: saipb.PortFecModeExtended_PORT_FEC_MODE_EXTENDED_RS528,
		speed:   50000,
		lanes:   4,
		modes:   modes,
		want:    false,
	}, {
		desc:    "mismatched lanes",
		newMode: saipb.PortFecModeExtended_PORT_FEC_MODE_EXTENDED_RS528,
		speed:   100000,
		lanes:   2,
		modes:   modes,
		want:    false,
	}, {
		desc:    "NONE allowed even with empty modes",
		newMode: saipb.PortFecModeExtended_PORT_FEC_MODE_EXTENDED_NONE,
		speed:   25000,
		lanes:   1,
		modes:   nil,
		want:    true,
	}}
	for _, tt := range tests {
		t.Run(tt.desc, func(t *testing.T) {
			if got := checkFECMode(tt.newMode, tt.speed, tt.lanes, tt.modes); got != tt.want {
				t.Errorf("checkFECMode(%v, %d, %d) = %v, want %v", tt.newMode, tt.speed, tt.lanes, got, tt.want)
			}
		})
	}
}

func TestGetPortStats(t *testing.T) {
	allCounters := &fwdpb.ObjectCountersReply{
		Counters: []*fwdpb.Counter{
			{Id: fwdpb.CounterId_COUNTER_ID_RX_UCAST_PACKETS, Value: 1},
			{Id: fwdpb.CounterId_COUNTER_ID_RX_NON_UCAST_PACKETS, Value: 2},
			{Id: fwdpb.CounterId_COUNTER_ID_RX_ERROR_PACKETS, Value: 3},
			{Id: fwdpb.CounterId_COUNTER_ID_TX_UCAST_PACKETS, Value: 4},
			{Id: fwdpb.CounterId_COUNTER_ID_TX_NON_UCAST_PACKETS, Value: 5},
			{Id: fwdpb.CounterId_COUNTER_ID_TX_MULTICAST_PACKETS, Value: 6},
			{Id: fwdpb.CounterId_COUNTER_ID_TX_BROADCAST_PACKETS, Value: 7},
			{Id: fwdpb.CounterId_COUNTER_ID_RX_BROADCAST_PACKETS, Value: 8},
			{Id: fwdpb.CounterId_COUNTER_ID_RX_MULTICAST_PACKETS, Value: 9},
			{Id: fwdpb.CounterId_COUNTER_ID_TX_ERROR_PACKETS, Value: 10},
			{Id: fwdpb.CounterId_COUNTER_ID_RX_OCTETS, Value: 11},
			{Id: fwdpb.CounterId_COUNTER_ID_TX_OCTETS, Value: 12},
			{Id: fwdpb.CounterId_COUNTER_ID_RX_DROP_PACKETS, Value: 13},
			{Id: fwdpb.CounterId_COUNTER_ID_TX_DROP_PACKETS, Value: 14},
			{Id: fwdpb.CounterId_COUNTER_ID_RX_IPV6_PACKETS, Value: 15},
			{Id: fwdpb.CounterId_COUNTER_ID_RX_IPV6_DROP_PACKETS, Value: 16},
			{Id: fwdpb.CounterId_COUNTER_ID_TX_IPV6_PACKETS, Value: 17},
		},
	}

	tests := []struct {
		desc       string
		lanes      []uint32
		reply      *fwdpb.ObjectCountersReply
		counterIDs []saipb.PortStat
		wantValues []uint64
	}{{
		desc:  "all mapped counters plus default",
		lanes: []uint32{999999}, // Nonexistent netdev ensures kernelRxDropped is 0.
		reply: allCounters,
		counterIDs: []saipb.PortStat{
			saipb.PortStat_PORT_STAT_IF_IN_UCAST_PKTS,
			saipb.PortStat_PORT_STAT_IF_IN_NON_UCAST_PKTS,
			saipb.PortStat_PORT_STAT_IF_IN_ERRORS,
			saipb.PortStat_PORT_STAT_IF_OUT_UCAST_PKTS,
			saipb.PortStat_PORT_STAT_IF_OUT_NON_UCAST_PKTS,
			saipb.PortStat_PORT_STAT_IF_OUT_MULTICAST_PKTS,
			saipb.PortStat_PORT_STAT_IF_OUT_BROADCAST_PKTS,
			saipb.PortStat_PORT_STAT_IF_IN_BROADCAST_PKTS,
			saipb.PortStat_PORT_STAT_IF_IN_MULTICAST_PKTS,
			saipb.PortStat_PORT_STAT_IF_OUT_ERRORS,
			saipb.PortStat_PORT_STAT_IF_IN_OCTETS,
			saipb.PortStat_PORT_STAT_IF_OUT_OCTETS,
			saipb.PortStat_PORT_STAT_IF_IN_DISCARDS,
			saipb.PortStat_PORT_STAT_IF_OUT_DISCARDS,
			saipb.PortStat_PORT_STAT_IPV6_IN_RECEIVES,
			saipb.PortStat_PORT_STAT_IPV6_IN_DISCARDS,
			saipb.PortStat_PORT_STAT_IPV6_OUT_UCAST_PKTS,
			saipb.PortStat_PORT_STAT_IPV6_OUT_NON_UCAST_PKTS,
			saipb.PortStat_PORT_STAT_IPV6_OUT_MCAST_PKTS,
			saipb.PortStat_PORT_STAT_ETHER_RX_OVERSIZE_PKTS,
			saipb.PortStat_PORT_STAT_ETHER_STATS_UNDERSIZE_PKTS,
		},
		wantValues: []uint64{1, 2, 3, 4, 5, 6, 7, 8, 9, 10, 11, 12, 13, 14, 15, 16, 17, 17, 17, 0, 0},
	}, {
		desc:  "in errors without stored port lanes",
		reply: allCounters,
		counterIDs: []saipb.PortStat{
			saipb.PortStat_PORT_STAT_IF_IN_ERRORS,
			saipb.PortStat_PORT_STAT_ETHER_RX_OVERSIZE_PKTS,
		},
		wantValues: []uint64{3, 0},
	}, {
		desc:       "missing counters return zero",
		reply:      &fwdpb.ObjectCountersReply{},
		counterIDs: []saipb.PortStat{saipb.PortStat_PORT_STAT_IF_IN_OCTETS, saipb.PortStat_PORT_STAT_IF_OUT_OCTETS},
		wantValues: []uint64{0, 0},
	}, {
		desc:       "empty counter list",
		reply:      allCounters,
		counterIDs: nil,
		wantValues: nil,
	}}

	for _, tt := range tests {
		t.Run(tt.desc, func(t *testing.T) {
			dplane := newPortTestDataplane()
			if tt.reply != nil {
				dplane.counterReplies = []*fwdpb.ObjectCountersReply{tt.reply}
			}
			c, mgr, stopFn := newTestPort(t, dplane, nil)
			defer stopFn()

			if tt.lanes != nil {
				mgr.StoreAttributes(42, &saipb.PortAttribute{HwLaneList: tt.lanes})
			}

			got, err := c.GetPortStats(context.Background(), &saipb.GetPortStatsRequest{
				Oid:        42,
				CounterIds: tt.counterIDs,
			})
			if err != nil {
				t.Fatalf("GetPortStats() unexpected error: %v", err)
			}
			wantReq := &fwdpb.ObjectCountersRequest{
				ContextId: &fwdpb.ContextId{Id: "foo"},
				ObjectId:  &fwdpb.ObjectId{Id: "42"},
			}
			if len(dplane.gotObjectCountersReqs) != 1 {
				t.Fatalf("got %d ObjectCounters calls, want 1", len(dplane.gotObjectCountersReqs))
			}
			if d := cmp.Diff(dplane.gotObjectCountersReqs[0], wantReq, protocmp.Transform()); d != "" {
				t.Errorf("ObjectCountersRequest diff (-got,+want):\n%s", d)
			}
			if d := cmp.Diff(got.GetValues(), tt.wantValues); d != "" {
				t.Errorf("GetPortStats() values diff (-got,+want):\n%s", d)
			}
		})
	}
}

func TestRemovePort(t *testing.T) {
	tests := []struct {
		desc         string
		initialPorts []uint64
		removeOID    uint64
		wantPorts    []uint64
	}{{
		desc:         "remove middle port swaps with last",
		initialPorts: []uint64{10, 20, 30},
		removeOID:    20,
		wantPorts:    []uint64{10, 30},
	}, {
		desc:         "remove last port",
		initialPorts: []uint64{10, 20},
		removeOID:    20,
		wantPorts:    []uint64{10},
	}, {
		desc:         "remove only port",
		initialPorts: []uint64{10},
		removeOID:    10,
		wantPorts:    nil,
	}, {
		desc:         "remove port absent from switch list",
		initialPorts: []uint64{10, 20},
		removeOID:    99,
		wantPorts:    []uint64{10, 20},
	}}

	for _, tt := range tests {
		t.Run(tt.desc, func(t *testing.T) {
			dplane := newPortTestDataplane()
			c, mgr, stopFn := newTestPort(t, dplane, nil)
			defer stopFn()

			swID := initTestSwitch(mgr, tt.initialPorts)
			// Store a port attribute so attrmgr.Interceptor deleteOID succeeds on removal.
			mgr.StoreAttributes(tt.removeOID, &saipb.PortAttribute{AdminState: proto.Bool(true)})

			if _, err := c.RemovePort(context.Background(), &saipb.RemovePortRequest{Oid: tt.removeOID}); err != nil {
				t.Fatalf("RemovePort() unexpected error: %v", err)
			}
			wantDel := &fwdpb.ObjectDeleteRequest{
				ContextId: &fwdpb.ContextId{Id: "foo"},
				ObjectId:  &fwdpb.ObjectId{Id: fmt.Sprint(tt.removeOID)},
			}
			if len(dplane.gotObjectDeleteReqs) != 1 {
				t.Fatalf("got %d ObjectDelete calls, want 1", len(dplane.gotObjectDeleteReqs))
			}
			if d := cmp.Diff(dplane.gotObjectDeleteReqs[0], wantDel, protocmp.Transform()); d != "" {
				t.Errorf("ObjectDeleteRequest diff (-got,+want):\n%s", d)
			}
			swResp := &saipb.GetSwitchAttributeResponse{}
			if err := mgr.PopulateAttributes(&saipb.GetSwitchAttributeRequest{
				Oid: swID,
				AttrType: []saipb.SwitchAttr{
					saipb.SwitchAttr_SWITCH_ATTR_PORT_LIST,
					saipb.SwitchAttr_SWITCH_ATTR_NUMBER_OF_ACTIVE_PORTS,
				},
			}, swResp); err != nil {
				t.Fatalf("PopulateAttributes(switch) error: %v", err)
			}
			if d := cmp.Diff(swResp.GetAttr().GetPortList(), tt.wantPorts); d != "" {
				t.Errorf("switch PortList diff (-got,+want):\n%s", d)
			}
			if gotCount, wantCount := swResp.GetAttr().GetNumberOfActivePorts(), uint32(len(tt.wantPorts)); gotCount != wantCount {
				t.Errorf("switch NumberOfActivePorts = %d, want %d", gotCount, wantCount)
			}
		})
	}
}

func TestPortReset(t *testing.T) {
	p, _ := newDirectTestPort(t, newPortTestDataplane(), nil)
	p.Reset()
}

func TestLAG(t *testing.T) {
	dplane := newPortTestDataplane()
	c, l, _, stopFn := newTestLAG(t, dplane)
	defer stopFn()

	lagResp, err := c.CreateLag(context.Background(), &saipb.CreateLagRequest{
		PortVlanId: proto.Uint32(10),
	})
	if err != nil {
		t.Fatalf("CreateLag() unexpected error: %v", err)
	}
	if lagResp.GetOid() != 1 {
		t.Fatalf("CreateLag() OID = %d, want 1", lagResp.GetOid())
	}

	wantCreate := &fwdpb.PortCreateRequest{
		ContextId: &fwdpb.ContextId{Id: "foo"},
		Port: &fwdpb.PortDesc{
			PortType: fwdpb.PortType_PORT_TYPE_AGGREGATE_PORT,
			PortId:   &fwdpb.PortId{ObjectId: &fwdpb.ObjectId{Id: "1"}},
		},
	}
	if d := cmp.Diff(dplane.gotPortCreateReqs, []*fwdpb.PortCreateRequest{wantCreate}, protocmp.Transform()); d != "" {
		t.Errorf("CreateLag() PortCreate diff (-got,+want):\n%s", d)
	}

	wantAlgo := &fwdpb.PortUpdateRequest{
		ContextId: &fwdpb.ContextId{Id: "foo"},
		PortId:    &fwdpb.PortId{ObjectId: &fwdpb.ObjectId{Id: "1"}},
		Update: &fwdpb.PortUpdateDesc{
			Port: &fwdpb.PortUpdateDesc_AggregateAlgo{
				AggregateAlgo: &fwdpb.AggregatePortAlgorithmUpdateDesc{
					Hash: fwdpb.AggregateHashAlgorithm_AGGREGATE_HASH_ALGORITHM_CRC32,
					FieldIds: []*fwdpb.PacketFieldId{
						{Field: &fwdpb.PacketField{FieldNum: fwdpb.PacketFieldNum_PACKET_FIELD_NUM_ETHER_MAC_SRC}},
						{Field: &fwdpb.PacketField{FieldNum: fwdpb.PacketFieldNum_PACKET_FIELD_NUM_ETHER_MAC_DST}},
						{Field: &fwdpb.PacketField{FieldNum: fwdpb.PacketFieldNum_PACKET_FIELD_NUM_IP_ADDR_SRC}},
						{Field: &fwdpb.PacketField{FieldNum: fwdpb.PacketFieldNum_PACKET_FIELD_NUM_IP_ADDR_DST}},
						{Field: &fwdpb.PacketField{FieldNum: fwdpb.PacketFieldNum_PACKET_FIELD_NUM_L4_PORT_SRC}},
						{Field: &fwdpb.PacketField{FieldNum: fwdpb.PacketFieldNum_PACKET_FIELD_NUM_L4_PORT_DST}},
					},
				},
			},
		},
	}
	if len(dplane.gotPortUpdateReqs) != 1 {
		t.Fatalf("got %d PortUpdate calls after CreateLag, want 1", len(dplane.gotPortUpdateReqs))
	}
	if d := cmp.Diff(dplane.gotPortUpdateReqs[0], wantAlgo, protocmp.Transform()); d != "" {
		t.Errorf("CreateLag() PortUpdate diff (-got,+want):\n%s", d)
	}

	memResp, err := c.CreateLagMember(context.Background(), &saipb.CreateLagMemberRequest{
		LagId:  proto.Uint64(lagResp.GetOid()),
		PortId: proto.Uint64(42),
	})
	if err != nil {
		t.Fatalf("CreateLagMember() unexpected error: %v", err)
	}
	if memResp.GetOid() != 2 {
		t.Fatalf("CreateLagMember() OID = %d, want 2", memResp.GetOid())
	}
	wantAdd := &fwdpb.PortUpdateRequest{
		ContextId: &fwdpb.ContextId{Id: "foo"},
		PortId:    &fwdpb.PortId{ObjectId: &fwdpb.ObjectId{Id: "1"}},
		Update: &fwdpb.PortUpdateDesc{
			Port: &fwdpb.PortUpdateDesc_AggregateAdd{
				AggregateAdd: &fwdpb.AggregatePortAddMemberUpdateDesc{
					InstanceCount: 1,
					PortId:        &fwdpb.PortId{ObjectId: &fwdpb.ObjectId{Id: "42"}},
				},
			},
		},
	}
	if d := cmp.Diff(dplane.gotPortUpdateReqs[1], wantAdd, protocmp.Transform()); d != "" {
		t.Errorf("CreateLagMember() PortUpdate diff (-got,+want):\n%s", d)
	}

	if _, err := c.SetLagAttribute(context.Background(), &saipb.SetLagAttributeRequest{
		Oid:        lagResp.GetOid(),
		PortVlanId: proto.Uint32(20),
	}); err != nil {
		t.Fatalf("SetLagAttribute() unexpected error: %v", err)
	}
	if _, err := c.SetLagMemberAttribute(context.Background(), &saipb.SetLagMemberAttributeRequest{
		Oid:           memResp.GetOid(),
		EgressDisable: proto.Bool(true),
	}); err != nil {
		t.Fatalf("SetLagMemberAttribute() unexpected error: %v", err)
	}

	if _, err := c.RemoveLagMember(context.Background(), &saipb.RemoveLagMemberRequest{
		Oid: memResp.GetOid(),
	}); err != nil {
		t.Fatalf("RemoveLagMember() unexpected error: %v", err)
	}
	wantDel := &fwdpb.PortUpdateRequest{
		ContextId: &fwdpb.ContextId{Id: "foo"},
		PortId:    &fwdpb.PortId{ObjectId: &fwdpb.ObjectId{Id: "1"}},
		Update: &fwdpb.PortUpdateDesc{
			Port: &fwdpb.PortUpdateDesc_AggregateDel{
				AggregateDel: &fwdpb.AggregatePortRemoveMemberUpdateDesc{
					PortId: &fwdpb.PortId{ObjectId: &fwdpb.ObjectId{Id: "42"}},
				},
			},
		},
	}
	if d := cmp.Diff(dplane.gotPortUpdateReqs[2], wantDel, protocmp.Transform()); d != "" {
		t.Errorf("RemoveLagMember() PortUpdate diff (-got,+want):\n%s", d)
	}

	// Reset clears membership map so RemoveLagMember becomes a no-op.
	l.Reset()
	if len(l.memberships) != 0 {
		t.Errorf("Reset() left %d memberships, want 0", len(l.memberships))
	}
	if _, err := l.RemoveLagMember(context.Background(), &saipb.RemoveLagMemberRequest{Oid: memResp.GetOid()}); err != nil {
		t.Fatalf("RemoveLagMember(unknown) unexpected error: %v", err)
	}
	if len(dplane.gotPortUpdateReqs) != 3 {
		t.Errorf("expected no PortUpdate on unknown member removal, got %d total", len(dplane.gotPortUpdateReqs))
	}

	if _, err := c.RemoveLagMembers(context.Background(), &saipb.RemoveLagMembersRequest{}); err != nil {
		t.Fatalf("RemoveLagMembers() unexpected error: %v", err)
	}
	if _, err := c.RemoveLag(context.Background(), &saipb.RemoveLagRequest{Oid: lagResp.GetOid()}); err != nil {
		t.Fatalf("RemoveLag() unexpected error: %v", err)
	}
}

func TestQoSServers(t *testing.T) {
	dplane := newPortTestDataplane()
	conn, mgr, stopFn := newTestServer(t, func(mgr *attrmgr.AttrMgr, srv *grpc.Server) {
		newQueue(mgr, dplane, srv)
		newSchedulerGroup(mgr, dplane, srv)
		newScheduler(mgr, dplane, srv)
		newQOSMap(mgr, dplane, srv)
		newBuffer(mgr, dplane, srv)
		newWRED(mgr, dplane, srv)
	})
	defer stopFn()

	ctx := context.Background()

	t.Run("queue", func(t *testing.T) {
		qc := saipb.NewQueueClient(conn)
		resp, err := qc.CreateQueue(ctx, &saipb.CreateQueueRequest{Index: proto.Uint32(0)})
		if err != nil || resp.GetOid() == 0 {
			t.Fatalf("CreateQueue() = (%v, %v), want non-zero OID and nil error", resp, err)
		}
		if _, err := qc.SetQueueAttribute(ctx, &saipb.SetQueueAttributeRequest{
			Oid:           resp.GetOid(),
			WredProfileId: proto.Uint64(5),
		}); err != nil {
			t.Fatalf("SetQueueAttribute() unexpected error: %v", err)
		}
		if _, err := qc.RemoveQueue(ctx, &saipb.RemoveQueueRequest{Oid: resp.GetOid()}); err != nil {
			t.Fatalf("RemoveQueue() unexpected error: %v", err)
		}
	})

	t.Run("scheduler group", func(t *testing.T) {
		sgc := saipb.NewSchedulerGroupClient(conn)
		resp, err := sgc.CreateSchedulerGroup(ctx, &saipb.CreateSchedulerGroupRequest{PortId: proto.Uint64(1)})
		if err != nil || resp.GetOid() == 0 {
			t.Fatalf("CreateSchedulerGroup() = (%v, %v), want non-zero OID and nil error", resp, err)
		}
		if _, err := sgc.SetSchedulerGroupAttribute(ctx, &saipb.SetSchedulerGroupAttributeRequest{
			Oid:                resp.GetOid(),
			SchedulerProfileId: proto.Uint64(9),
		}); err != nil {
			t.Fatalf("SetSchedulerGroupAttribute() unexpected error: %v", err)
		}
	})

	t.Run("scheduler", func(t *testing.T) {
		sc := saipb.NewSchedulerClient(conn)
		resp, err := sc.CreateScheduler(ctx, &saipb.CreateSchedulerRequest{})
		if err != nil || resp.GetOid() == 0 {
			t.Fatalf("CreateScheduler() = (%v, %v), want non-zero OID and nil error", resp, err)
		}
		gotAttr := &saipb.SchedulerAttribute{}
		if err := mgr.PopulateAllAttributes(fmt.Sprint(resp.GetOid()), gotAttr); err != nil {
			t.Fatalf("PopulateAllAttributes(scheduler) error: %v", err)
		}
		if gotAttr.MinBandwidthRate == nil || gotAttr.GetMinBandwidthRate() != 0 {
			t.Errorf("scheduler MinBandwidthRate = %v, want 0", gotAttr.MinBandwidthRate)
		}
		if _, err := sc.SetSchedulerAttribute(ctx, &saipb.SetSchedulerAttributeRequest{
			Oid:              resp.GetOid(),
			MinBandwidthRate: proto.Uint64(1000),
		}); err != nil {
			t.Fatalf("SetSchedulerAttribute() unexpected error: %v", err)
		}
		if err := mgr.PopulateAllAttributes(fmt.Sprint(resp.GetOid()), gotAttr); err != nil {
			t.Fatalf("PopulateAllAttributes(scheduler) error: %v", err)
		}
		if gotAttr.GetMinBandwidthRate() != 1000 {
			t.Errorf("scheduler MinBandwidthRate after set = %d, want 1000", gotAttr.GetMinBandwidthRate())
		}
	})

	t.Run("qos map", func(t *testing.T) {
		qmc := saipb.NewQosMapClient(conn)
		resp, err := qmc.CreateQosMap(ctx, &saipb.CreateQosMapRequest{})
		if err != nil || resp.GetOid() == 0 {
			t.Fatalf("CreateQosMap() = (%v, %v), want non-zero OID and nil error", resp, err)
		}
		if _, err := qmc.SetQosMapAttribute(ctx, &saipb.SetQosMapAttributeRequest{Oid: resp.GetOid()}); err != nil {
			t.Fatalf("SetQosMapAttribute() unexpected error: %v", err)
		}
	})

	t.Run("buffer", func(t *testing.T) {
		bc := saipb.NewBufferClient(conn)
		poolResp, err := bc.CreateBufferPool(ctx, &saipb.CreateBufferPoolRequest{Size: proto.Uint64(1024)})
		if err != nil || poolResp.GetOid() == 0 {
			t.Fatalf("CreateBufferPool() = (%v, %v), want non-zero OID and nil error", poolResp, err)
		}
		if _, err := bc.SetBufferPoolAttribute(ctx, &saipb.SetBufferPoolAttributeRequest{
			Oid:  poolResp.GetOid(),
			Size: proto.Uint64(2048),
		}); err != nil {
			t.Fatalf("SetBufferPoolAttribute() unexpected error: %v", err)
		}
		profResp, err := bc.CreateBufferProfile(ctx, &saipb.CreateBufferProfileRequest{PoolId: proto.Uint64(poolResp.GetOid())})
		if err != nil || profResp.GetOid() == 0 {
			t.Fatalf("CreateBufferProfile() = (%v, %v), want non-zero OID and nil error", profResp, err)
		}
		if _, err := bc.SetBufferProfileAttribute(ctx, &saipb.SetBufferProfileAttributeRequest{
			Oid:                profResp.GetOid(),
			ReservedBufferSize: proto.Uint64(512),
		}); err != nil {
			t.Fatalf("SetBufferProfileAttribute() unexpected error: %v", err)
		}
		if _, err := bc.RemoveBufferProfile(ctx, &saipb.RemoveBufferProfileRequest{Oid: profResp.GetOid()}); err != nil {
			t.Fatalf("RemoveBufferProfile() unexpected error: %v", err)
		}
		if _, err := bc.RemoveBufferPool(ctx, &saipb.RemoveBufferPoolRequest{Oid: poolResp.GetOid()}); err != nil {
			t.Fatalf("RemoveBufferPool() unexpected error: %v", err)
		}
	})

	t.Run("wred", func(t *testing.T) {
		wc := saipb.NewWredClient(conn)
		resp, err := wc.CreateWred(ctx, &saipb.CreateWredRequest{GreenEnable: proto.Bool(true)})
		if err != nil || resp.GetOid() == 0 {
			t.Fatalf("CreateWred() = (%v, %v), want non-zero OID and nil error", resp, err)
		}
		if _, err := wc.SetWredAttribute(ctx, &saipb.SetWredAttributeRequest{
			Oid:         resp.GetOid(),
			GreenEnable: proto.Bool(false),
		}); err != nil {
			t.Fatalf("SetWredAttribute() unexpected error: %v", err)
		}
		if _, err := wc.RemoveWred(ctx, &saipb.RemoveWredRequest{Oid: resp.GetOid()}); err != nil {
			t.Fatalf("RemoveWred() unexpected error: %v", err)
		}
	})
}
