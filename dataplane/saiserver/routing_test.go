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
	"bytes"
	"context"
	"encoding/binary"
	"fmt"
	"net"
	"slices"
	"testing"

	"github.com/google/go-cmp/cmp"
	"github.com/google/gopacket"
	"github.com/google/gopacket/layers"
	"github.com/openconfig/gnmi/errdiff"
	"google.golang.org/grpc"
	"google.golang.org/grpc/credentials/insecure"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/testing/protocmp"

	"github.com/openconfig/lemming/dataplane/dplaneopts"
	"github.com/openconfig/lemming/dataplane/forwarding/fwdconfig"
	"github.com/openconfig/lemming/dataplane/forwarding/infra/fwdcontext"
	"github.com/openconfig/lemming/dataplane/forwarding/infra/fwdobject"
	"github.com/openconfig/lemming/dataplane/saiserver/attrmgr"

	saipb "github.com/openconfig/lemming/dataplane/proto/sai"
	fwdpb "github.com/openconfig/lemming/proto/forwarding"
)

func TestCreateNeighborEntry(t *testing.T) {
	tests := []struct {
		desc     string
		req      *saipb.CreateNeighborEntryRequest
		want     *saipb.CreateNeighborEntryResponse
		wantAttr *saipb.NeighborEntryAttribute
		wantErr  string
	}{{
		desc:     "existing interface",
		req:      &saipb.CreateNeighborEntryRequest{},
		want:     &saipb.CreateNeighborEntryResponse{},
		wantAttr: &saipb.NeighborEntryAttribute{},
	}}
	for _, tt := range tests {
		t.Run(tt.desc, func(t *testing.T) {
			dplane := &fakeSwitchDataplane{}
			c, mgr, stopFn := newTestNeighbor(t, dplane)
			defer stopFn()
			got, gotErr := c.CreateNeighborEntry(context.TODO(), tt.req)
			if diff := errdiff.Check(gotErr, tt.wantErr); diff != "" {
				t.Fatalf("CreateNeighborEntry() unexpected err: %s", diff)
			}
			if gotErr != nil {
				return
			}
			if d := cmp.Diff(got, tt.want, protocmp.Transform()); d != "" {
				t.Errorf("CreateNeighborEntry() failed: diff(-got,+want)\n:%s", d)
			}
			attr := &saipb.NeighborEntryAttribute{}
			if err := mgr.PopulateAllAttributes("1", attr); err != nil {
				t.Fatal(err)
			}
			if d := cmp.Diff(attr, tt.wantAttr, protocmp.Transform()); d != "" {
				t.Errorf("CreateNeighborEntry() failed: diff(-got,+want)\n:%s", d)
			}
		})
	}
}

func TestCreateNextHopGroup(t *testing.T) {
	tests := []struct {
		desc     string
		req      *saipb.CreateNextHopGroupRequest
		wantAttr *saipb.NextHopGroupAttribute
		wantErr  string
	}{{
		desc:    "unspecified type",
		req:     &saipb.CreateNextHopGroupRequest{},
		wantErr: "InvalidArgument",
	}, {
		desc: "dynamic unordered",
		req: &saipb.CreateNextHopGroupRequest{
			Type: saipb.NextHopGroupType_NEXT_HOP_GROUP_TYPE_DYNAMIC_UNORDERED_ECMP.Enum(),
		},
		wantAttr: &saipb.NextHopGroupAttribute{
			Type:         saipb.NextHopGroupType_NEXT_HOP_GROUP_TYPE_DYNAMIC_UNORDERED_ECMP.Enum(),
			NextHopCount: proto.Uint32(0),
		},
	}, {
		desc: "ecmp with members",
		req: &saipb.CreateNextHopGroupRequest{
			Type:                    saipb.NextHopGroupType_NEXT_HOP_GROUP_TYPE_ECMP_WITH_MEMBERS.Enum(),
			NextHopList:             []uint64{10},
			NextHopMemberWeightList: []uint32{1},
		},
		wantAttr: &saipb.NextHopGroupAttribute{
			Type:                    saipb.NextHopGroupType_NEXT_HOP_GROUP_TYPE_ECMP_WITH_MEMBERS.Enum(),
			NextHopCount:            proto.Uint32(1),
			NextHopMemberList:       []uint64{3},
			NextHopList:             []uint64{10},
			NextHopMemberWeightList: []uint32{1},
		},
	}}
	for _, tt := range tests {
		t.Run(tt.desc, func(t *testing.T) {
			dplane := &fakeSwitchDataplane{}
			c, mgr, stopFn := newTestNextHopGroup(t, dplane)
			defer stopFn()
			swID := mgr.NextID()
			mgr.StoreAttributes(swID, &saipb.SwitchAttribute{
				EcmpHashIpv4: proto.Uint64(5),
				EcmpHashIpv6: proto.Uint64(5),
			})
			mgr.SetType(fmt.Sprint(swID), saipb.ObjectType_OBJECT_TYPE_SWITCH)
			mgr.StoreAttributes(5, &saipb.HashAttribute{
				NativeHashFieldList: []saipb.NativeHashField{saipb.NativeHashField_NATIVE_HASH_FIELD_DST_IP},
			})
			mgr.StoreAttributes(10, &saipb.NextHopAttribute{
				Ip: []byte{127, 0, 0, 1},
			})

			got, gotErr := c.CreateNextHopGroup(context.TODO(), tt.req)
			if diff := errdiff.Check(gotErr, tt.wantErr); diff != "" {
				t.Fatalf("CreateNextHopGroup() unexpected err: %s", diff)
			}
			if gotErr != nil {
				return
			}
			attr := &saipb.NextHopGroupAttribute{}
			if err := mgr.PopulateAllAttributes(fmt.Sprint(got.GetOid()), attr); err != nil {
				t.Fatal(err)
			}
			if d := cmp.Diff(attr, tt.wantAttr, protocmp.Transform()); d != "" {
				t.Errorf("CreateNextHopGroup() failed: diff(-got,+want)\n:%s", d)
			}
		})
	}
}

func TestRemoveNextHopGroup(t *testing.T) {
	tests := []struct {
		desc      string
		memberReq *saipb.CreateNextHopGroupMemberRequest
		oid       uint64 // specify this if you want an arbitrary OID to remove.
		wantErr   string
	}{{
		desc: "success",
	}, {
		desc:    "fail: group not found",
		oid:     15, // a non-existing OID.
		wantErr: "group 15 does not exist",
	}}
	nhgReq := &saipb.CreateNextHopGroupRequest{
		Type: saipb.NextHopGroupType_NEXT_HOP_GROUP_TYPE_DYNAMIC_UNORDERED_ECMP.Enum(),
	}
	for _, tt := range tests {
		t.Run(tt.desc, func(t *testing.T) {
			dplane := &fakeSwitchDataplane{}
			c, _, stopFn := newTestNextHopGroup(t, dplane)
			defer stopFn()
			ctx := context.Background()
			resp, err := c.CreateNextHopGroup(ctx, nhgReq)
			if err != nil {
				t.Fatalf("unexpected err: %s", err)
			}
			oid := tt.oid
			if oid == 0 {
				oid = resp.Oid
			}
			if tt.memberReq != nil {
				tt.memberReq.NextHopGroupId = proto.Uint64(oid)
				if _, err := c.CreateNextHopGroupMember(ctx, tt.memberReq); err != nil {
					t.Fatalf("unexpected err: %s", err)
				}
			}
			_, gotErr := c.RemoveNextHopGroup(context.TODO(), &saipb.RemoveNextHopGroupRequest{Oid: oid})
			if diff := errdiff.Check(gotErr, tt.wantErr); diff != "" {
				t.Fatalf("RemoveNextHopGroup() unexpected err: %s", diff)
			}
		})
	}
}

func TestSetNextHopGroupAttribute(t *testing.T) {
	tests := []struct {
		desc     string
		req      *saipb.SetNextHopGroupAttributeRequest
		wantAttr *saipb.NextHopGroupAttribute
		wantErr  string
	}{{
		desc: "replace members",
		req: &saipb.SetNextHopGroupAttributeRequest{
			NextHopList: []uint64{3},
		},
		wantAttr: &saipb.NextHopGroupAttribute{
			NextHopCount:            proto.Uint32(1),
			NextHopMemberList:       []uint64{4},
			NextHopList:             []uint64{3},
			NextHopMemberWeightList: []uint32{1},
			Type:                    saipb.NextHopGroupType_NEXT_HOP_GROUP_TYPE_DYNAMIC_UNORDERED_ECMP.Enum(),
		},
	}}
	for _, tt := range tests {
		t.Run(tt.desc, func(t *testing.T) {
			dplane := &fakeSwitchDataplane{}
			c, mgr, stopFn := newTestNextHopGroup(t, dplane)
			defer stopFn()

			swID := mgr.NextID()
			mgr.StoreAttributes(swID, &saipb.SwitchAttribute{EcmpHashIpv4: proto.Uint64(10), EcmpHashIpv6: proto.Uint64(9)})
			mgr.SetType(fmt.Sprint(swID), saipb.ObjectType_OBJECT_TYPE_SWITCH)
			mgr.StoreAttributes(3, &saipb.CreateNextHopRequest{Ip: []byte{127, 0, 0, 1}})
			mgr.StoreAttributes(4, &saipb.CreateNextHopRequest{Ip: []byte{127, 0, 0, 2}})
			mgr.StoreAttributes(10, &saipb.CreateHashRequest{
				NativeHashFieldList: []saipb.NativeHashField{saipb.NativeHashField_NATIVE_HASH_FIELD_DST_IP},
			})

			ctx := context.Background()
			resp, err := c.CreateNextHopGroup(ctx, &saipb.CreateNextHopGroupRequest{Type: saipb.NextHopGroupType_NEXT_HOP_GROUP_TYPE_DYNAMIC_UNORDERED_ECMP.Enum()})
			if err != nil {
				t.Fatal(err)
			}
			tt.req.Oid = resp.Oid

			_, err = c.CreateNextHopGroupMember(ctx, &saipb.CreateNextHopGroupMemberRequest{
				NextHopGroupId: proto.Uint64(resp.Oid),
				NextHopId:      proto.Uint64(4),
				Weight:         proto.Uint32(1),
			})
			if err != nil {
				t.Fatal(err)
			}

			_, gotErr := c.SetNextHopGroupAttribute(ctx, tt.req)
			if diff := errdiff.Check(gotErr, tt.wantErr); diff != "" {
				t.Fatalf("SetNextHopGroupAttribute() unexpected err: %s", diff)
			}
			if gotErr != nil {
				return
			}

			attr := &saipb.NextHopGroupAttribute{}
			if err := mgr.PopulateAllAttributes(fmt.Sprint(resp.Oid), attr); err != nil {
				t.Fatal(err)
			}
			if d := cmp.Diff(attr, tt.wantAttr, protocmp.Transform()); d != "" {
				t.Errorf("SetNextHopGroupAttribute() failed: diff(-got,+want)\n:%s", d)
			}
		})
	}
}

func TestNextHopGroupMemberCountAndList(t *testing.T) {
	ctx := context.Background()
	dplane := &fakeSwitchDataplane{}
	c, mgr, stopFn := newTestNextHopGroup(t, dplane)
	defer stopFn()

	swID := mgr.NextID()
	mgr.SetType(fmt.Sprint(swID), saipb.ObjectType_OBJECT_TYPE_SWITCH)
	mgr.StoreAttributes(swID, &saipb.SwitchAttribute{EcmpHashIpv4: proto.Uint64(10), EcmpHashIpv6: proto.Uint64(10)})
	mgr.StoreAttributes(10, &saipb.CreateHashRequest{
		NativeHashFieldList: []saipb.NativeHashField{saipb.NativeHashField_NATIVE_HASH_FIELD_DST_IP},
	})
	mgr.StoreAttributes(20, &saipb.CreateNextHopRequest{Ip: []byte{10, 0, 0, 1}})
	mgr.StoreAttributes(21, &saipb.CreateNextHopRequest{Ip: []byte{10, 0, 0, 2}})

	checkCountAndMembers := func(nhgID uint64, wantCount uint32, wantMembers []uint64) {
		t.Helper()
		got, err := c.GetNextHopGroupAttribute(ctx, &saipb.GetNextHopGroupAttributeRequest{
			Oid: nhgID,
			AttrType: []saipb.NextHopGroupAttr{
				saipb.NextHopGroupAttr_NEXT_HOP_GROUP_ATTR_NEXT_HOP_COUNT,
				saipb.NextHopGroupAttr_NEXT_HOP_GROUP_ATTR_NEXT_HOP_MEMBER_LIST,
			},
		})
		if err != nil {
			t.Fatalf("GetNextHopGroupAttribute() failed: %v", err)
		}
		want := &saipb.NextHopGroupAttribute{
			NextHopCount:      proto.Uint32(wantCount),
			NextHopMemberList: wantMembers,
		}
		if d := cmp.Diff(got.GetAttr(), want, protocmp.Transform()); d != "" {
			t.Errorf("GetNextHopGroupAttribute() diff (-got,+want):\n%s", d)
		}
	}

	nhgResp, err := c.CreateNextHopGroup(ctx, &saipb.CreateNextHopGroupRequest{
		Type: saipb.NextHopGroupType_NEXT_HOP_GROUP_TYPE_DYNAMIC_UNORDERED_ECMP.Enum(),
	})
	if err != nil {
		t.Fatalf("CreateNextHopGroup() failed: %v", err)
	}
	nhgID := nhgResp.GetOid()
	checkCountAndMembers(nhgID, 0, nil)

	addMemberReq := func(nhID uint64) *saipb.CreateNextHopGroupMemberRequest {
		return &saipb.CreateNextHopGroupMemberRequest{
			NextHopGroupId: proto.Uint64(nhgID),
			NextHopId:      proto.Uint64(nhID),
			Weight:         proto.Uint32(1),
		}
	}

	// Failed add on empty group must roll back both group member and groupIsV4.
	dplane.addErrOnCall = dplane.addErrCount + 1
	if _, err := c.CreateNextHopGroupMember(ctx, addMemberReq(20)); err == nil {
		t.Fatalf("expected error on injected TableEntryAdd failure during add")
	}
	dplane.addErrOnCall = 0
	checkCountAndMembers(nhgID, 0, nil)

	m1, err := c.CreateNextHopGroupMember(ctx, addMemberReq(20))
	if err != nil {
		t.Fatalf("CreateNextHopGroupMember(1) failed: %v", err)
	}
	checkCountAndMembers(nhgID, 1, []uint64{m1.GetOid()})

	m2, err := c.CreateNextHopGroupMember(ctx, addMemberReq(21))
	if err != nil {
		t.Fatalf("CreateNextHopGroupMember(2) failed: %v", err)
	}
	checkCountAndMembers(nhgID, 2, []uint64{m1.GetOid(), m2.GetOid()})

	// Failed remove must roll back m1; removing m2 next proves m1 survived rollback.
	dplane.addErrOnCall = dplane.addErrCount + 1
	if _, err := c.RemoveNextHopGroupMember(ctx, &saipb.RemoveNextHopGroupMemberRequest{Oid: m1.GetOid()}); err == nil {
		t.Fatalf("expected error on injected TableEntryAdd failure during remove")
	}
	dplane.addErrOnCall = 0
	checkCountAndMembers(nhgID, 2, []uint64{m1.GetOid(), m2.GetOid()})

	if _, err := c.RemoveNextHopGroupMember(ctx, &saipb.RemoveNextHopGroupMemberRequest{Oid: m2.GetOid()}); err != nil {
		t.Fatalf("RemoveNextHopGroupMember(2) failed: %v", err)
	}
	checkCountAndMembers(nhgID, 1, []uint64{m1.GetOid()})

	if _, err := c.RemoveNextHopGroupMember(ctx, &saipb.RemoveNextHopGroupMemberRequest{Oid: m1.GetOid()}); err != nil {
		t.Fatalf("RemoveNextHopGroupMember(1) failed: %v", err)
	}
	checkCountAndMembers(nhgID, 0, nil)

	// Empty ECMP_WITH_MEMBERS must also initialize NextHopCount=0 and queryable NextHopMemberList.
	emptyECMP, err := c.CreateNextHopGroup(ctx, &saipb.CreateNextHopGroupRequest{
		Type: saipb.NextHopGroupType_NEXT_HOP_GROUP_TYPE_ECMP_WITH_MEMBERS.Enum(),
	})
	if err != nil {
		t.Fatalf("CreateNextHopGroup(empty ECMP_WITH_MEMBERS) failed: %v", err)
	}
	checkCountAndMembers(emptyECMP.GetOid(), 0, nil)
}

func TestCreateNextHopGroupMember(t *testing.T) {
	tests := []struct {
		desc     string
		req      *saipb.CreateNextHopGroupMemberRequest
		wantAttr *saipb.NextHopGroupMemberAttribute
		wantReq  *fwdpb.TableEntryAddRequest
		wantErr  string
	}{{
		desc: "success",
		req: &saipb.CreateNextHopGroupMemberRequest{
			NextHopGroupId: proto.Uint64(2),
			NextHopId:      proto.Uint64(3),
			Weight:         proto.Uint32(3),
		},
		wantReq: &fwdpb.TableEntryAddRequest{
			ContextId: &fwdpb.ContextId{Id: "foo"},
			TableId:   &fwdpb.TableId{ObjectId: &fwdpb.ObjectId{Id: NHGTable}},
			Entries: []*fwdpb.TableEntryAddRequest_Entry{{
				EntryDesc: &fwdpb.EntryDesc{
					Entry: &fwdpb.EntryDesc_Exact{
						Exact: &fwdpb.ExactEntryDesc{
							Fields: []*fwdpb.PacketFieldBytes{{
								FieldId: &fwdpb.PacketFieldId{Field: &fwdpb.PacketField{
									FieldNum: fwdpb.PacketFieldNum_PACKET_FIELD_NUM_NEXT_HOP_GROUP_ID,
								}},
								Bytes: []byte{0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0x02},
							}},
						},
					},
				},
				Actions: []*fwdpb.ActionDesc{{
					ActionType: fwdpb.ActionType_ACTION_TYPE_SELECT_ACTION_LIST,
					Action: &fwdpb.ActionDesc_Select{
						Select: &fwdpb.SelectActionListActionDesc{
							SelectAlgorithm: fwdpb.SelectActionListActionDesc_SELECT_ALGORITHM_CRC32,
							FieldIds: []*fwdpb.PacketFieldId{
								{Field: &fwdpb.PacketField{FieldNum: fwdpb.PacketFieldNum_PACKET_FIELD_NUM_IP_ADDR_DST}},
							},
							ActionLists: []*fwdpb.ActionList{{
								Weight: 3,
								Actions: []*fwdpb.ActionDesc{{
									ActionType: fwdpb.ActionType_ACTION_TYPE_UPDATE,
									Action: &fwdpb.ActionDesc_Update{
										Update: &fwdpb.UpdateActionDesc{
											FieldId: &fwdpb.PacketFieldId{Field: &fwdpb.PacketField{FieldNum: fwdpb.PacketFieldNum_PACKET_FIELD_NUM_NEXT_HOP_ID}},
											Type:    fwdpb.UpdateType_UPDATE_TYPE_SET,
											Field:   &fwdpb.PacketFieldId{Field: &fwdpb.PacketField{}},
											Value:   []byte{0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0x03},
										},
									},
								}},
							}},
						},
					},
				}, {
					ActionType: fwdpb.ActionType_ACTION_TYPE_LOOKUP,
					Action: &fwdpb.ActionDesc_Lookup{
						Lookup: &fwdpb.LookupActionDesc{
							TableId: &fwdpb.TableId{ObjectId: &fwdpb.ObjectId{Id: NHTable}},
						},
					},
				}},
			}},
		},
		wantAttr: &saipb.NextHopGroupMemberAttribute{
			NextHopGroupId: proto.Uint64(2),
			NextHopId:      proto.Uint64(3),
			Weight:         proto.Uint32(3),
		},
	}}
	for _, tt := range tests {
		t.Run(tt.desc, func(t *testing.T) {
			dplane := &fakeSwitchDataplane{}
			c, mgr, stopFn := newTestNextHopGroup(t, dplane)

			swID := mgr.NextID()
			mgr.StoreAttributes(swID, &saipb.SwitchAttribute{EcmpHashIpv4: proto.Uint64(10), EcmpHashIpv6: proto.Uint64(9)})
			mgr.SetType(fmt.Sprint(swID), saipb.ObjectType_OBJECT_TYPE_SWITCH)
			mgr.StoreAttributes(3, &saipb.CreateNextHopRequest{Ip: []byte{127, 0, 0, 1}})
			mgr.StoreAttributes(10, &saipb.CreateHashRequest{
				NativeHashFieldList: []saipb.NativeHashField{saipb.NativeHashField_NATIVE_HASH_FIELD_DST_IP},
			})

			_, err := c.CreateNextHopGroup(context.Background(), &saipb.CreateNextHopGroupRequest{Type: saipb.NextHopGroupType_NEXT_HOP_GROUP_TYPE_DYNAMIC_UNORDERED_ECMP.Enum()})
			if err != nil {
				t.Fatal(err)
			}
			defer stopFn()
			_, gotErr := c.CreateNextHopGroupMember(context.TODO(), tt.req)
			if diff := errdiff.Check(gotErr, tt.wantErr); diff != "" {
				t.Fatalf("CreateNextHopGroupMember() unexpected err: %s", diff)
			}
			if gotErr != nil {
				return
			}
			if d := cmp.Diff(dplane.gotEntryAddReqs[1], tt.wantReq, protocmp.Transform()); d != "" {
				t.Errorf("CreateNextHopGroupMember() failed: diff(-got,+want)\n:%s", d)
			}
			attr := &saipb.NextHopGroupMemberAttribute{}
			if err := mgr.PopulateAllAttributes("3", attr); err != nil {
				t.Fatal(err)
			}
			if d := cmp.Diff(attr, tt.wantAttr, protocmp.Transform()); d != "" {
				t.Errorf("CreateNextHopGroupMember() failed: diff(-got,+want)\n:%s", d)
			}
		})
	}
}

func TestRemoveNextHopGroupMember(t *testing.T) {
	tests := []struct {
		desc     string
		memberID uint64
		wantAttr *saipb.NextHopGroupMemberAttribute
		wantReq  *fwdpb.TableEntryAddRequest
		wantErr  string
	}{{
		desc:     "success",
		memberID: 0,
		wantReq: &fwdpb.TableEntryAddRequest{
			ContextId: &fwdpb.ContextId{Id: "foo"},
			TableId:   &fwdpb.TableId{ObjectId: &fwdpb.ObjectId{Id: NHGTable}},
			Entries: []*fwdpb.TableEntryAddRequest_Entry{{
				EntryDesc: &fwdpb.EntryDesc{
					Entry: &fwdpb.EntryDesc_Exact{
						Exact: &fwdpb.ExactEntryDesc{
							Fields: []*fwdpb.PacketFieldBytes{{
								FieldId: &fwdpb.PacketFieldId{Field: &fwdpb.PacketField{
									FieldNum: fwdpb.PacketFieldNum_PACKET_FIELD_NUM_NEXT_HOP_GROUP_ID,
								}},
								Bytes: []byte{0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0x02},
							}},
						},
					},
				},
				Actions: []*fwdpb.ActionDesc{{
					ActionType: fwdpb.ActionType_ACTION_TYPE_SELECT_ACTION_LIST,
					Action: &fwdpb.ActionDesc_Select{
						Select: &fwdpb.SelectActionListActionDesc{
							SelectAlgorithm: fwdpb.SelectActionListActionDesc_SELECT_ALGORITHM_CRC32,
							FieldIds: []*fwdpb.PacketFieldId{
								{Field: &fwdpb.PacketField{FieldNum: fwdpb.PacketFieldNum_PACKET_FIELD_NUM_IP_ADDR_DST}},
							},
							ActionLists: []*fwdpb.ActionList{{
								Weight: 66,
								Actions: []*fwdpb.ActionDesc{{
									ActionType: fwdpb.ActionType_ACTION_TYPE_UPDATE,
									Action: &fwdpb.ActionDesc_Update{
										Update: &fwdpb.UpdateActionDesc{
											FieldId: &fwdpb.PacketFieldId{Field: &fwdpb.PacketField{FieldNum: fwdpb.PacketFieldNum_PACKET_FIELD_NUM_NEXT_HOP_ID}},
											Type:    fwdpb.UpdateType_UPDATE_TYPE_SET,
											Field:   &fwdpb.PacketFieldId{Field: &fwdpb.PacketField{}},
											Value:   []byte{0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0x0c},
										},
									},
								}},
							}},
						},
					},
				}, {
					ActionType: fwdpb.ActionType_ACTION_TYPE_LOOKUP,
					Action: &fwdpb.ActionDesc_Lookup{
						Lookup: &fwdpb.LookupActionDesc{
							TableId: &fwdpb.TableId{ObjectId: &fwdpb.ObjectId{Id: NHTable}},
						},
					},
				}},
			}},
		},
		wantAttr: &saipb.NextHopGroupMemberAttribute{
			NextHopGroupId: proto.Uint64(2),
			NextHopId:      proto.Uint64(12),
			Weight:         proto.Uint32(66),
		},
	}, {
		desc:     "fail: member not found",
		memberID: 100,
		wantErr:  "cannot find member with id",
	}}
	// Creates two members.
	createReqs := []*saipb.CreateNextHopGroupMemberRequest{{
		NextHopId: proto.Uint64(11),
		Weight:    proto.Uint32(33),
	}, {
		NextHopId: proto.Uint64(12),
		Weight:    proto.Uint32(66),
	}}
	for _, tt := range tests {
		t.Run(tt.desc, func(t *testing.T) {
			dplane := &fakeSwitchDataplane{}
			c, mgr, stopFn := newTestNextHopGroup(t, dplane)
			swID := mgr.NextID()
			mgr.StoreAttributes(swID, &saipb.SwitchAttribute{EcmpHashIpv4: proto.Uint64(9), EcmpHashIpv6: proto.Uint64(10)})
			mgr.SetType(fmt.Sprint(swID), saipb.ObjectType_OBJECT_TYPE_SWITCH)
			mgr.StoreAttributes(10, &saipb.CreateNextHopRequest{Ip: []byte{127, 0, 0, 1}})
			mgr.StoreAttributes(11, &saipb.CreateNextHopRequest{Ip: []byte{127, 0, 0, 2}})
			mgr.StoreAttributes(9, &saipb.CreateHashRequest{
				NativeHashFieldList: []saipb.NativeHashField{saipb.NativeHashField_NATIVE_HASH_FIELD_DST_IP},
			})

			ctx := context.Background()
			r, err := c.CreateNextHopGroup(ctx, &saipb.CreateNextHopGroupRequest{Type: saipb.NextHopGroupType_NEXT_HOP_GROUP_TYPE_DYNAMIC_UNORDERED_ECMP.Enum()})
			if err != nil {
				t.Fatal(err)
			}
			defer stopFn()
			memberID := tt.memberID // memberID is either the memberID specified in test case, or the memberID of the first added member.
			if memberID == 0 {
				for _, req := range createReqs {
					req.NextHopGroupId = &r.Oid
					resp, err := c.CreateNextHopGroupMember(ctx, req)
					if err != nil {
						t.Fatalf("unexpected error: %v", err)
					}
					// Stores the first member ID.
					if memberID == 0 {
						memberID = resp.GetOid()
					}
				}
			}

			_, err = c.RemoveNextHopGroupMember(ctx, &saipb.RemoveNextHopGroupMemberRequest{Oid: memberID})
			if diff := errdiff.Check(err, tt.wantErr); diff != "" {
				t.Fatalf("RemoveNextHopGroupMember() unexpected err: %s", diff)
			}
			if tt.wantErr != "" {
				return
			}

			if d := cmp.Diff(dplane.gotEntryAddReqs[3], tt.wantReq, protocmp.Transform()); d != "" {
				t.Errorf("RemoveNextHopGroupMember() failed: diff(-got,+want)\n:%s", d)
			}
			attr := &saipb.NextHopGroupMemberAttribute{}
			if err := mgr.PopulateAllAttributes("4", attr); err != nil {
				t.Fatal(err)
			}
			if d := cmp.Diff(attr, tt.wantAttr, protocmp.Transform()); d != "" {
				t.Errorf("RemoveNextHopGroupMember() failed: diff(-got,+want)\n:%s", d)
			}
		})
	}
}

func TestCreateNextHop(t *testing.T) {
	tests := []struct {
		desc       string
		req        *saipb.CreateNextHopRequest
		tunnelType saipb.TunnelType
		wantAttr   *saipb.NextHopAttribute
		wantReq    *fwdpb.TableEntryAddRequest
		wantErr    string
	}{{
		desc:    "unknown type",
		req:     &saipb.CreateNextHopRequest{},
		wantErr: "InvalidArgument",
	}, {
		desc: "success ip next hop",
		req: &saipb.CreateNextHopRequest{
			Type:              saipb.NextHopType_NEXT_HOP_TYPE_IP.Enum(),
			RouterInterfaceId: proto.Uint64(10),
			Ip:                []byte{127, 0, 0, 1},
		},
		wantAttr: &saipb.NextHopAttribute{
			Type:              saipb.NextHopType_NEXT_HOP_TYPE_IP.Enum(),
			RouterInterfaceId: proto.Uint64(10),
			Ip:                []byte{127, 0, 0, 1},
		},
		wantReq: &fwdpb.TableEntryAddRequest{
			ContextId: &fwdpb.ContextId{Id: "foo"},
			TableId:   &fwdpb.TableId{ObjectId: &fwdpb.ObjectId{Id: NHTable}},
			Entries: []*fwdpb.TableEntryAddRequest_Entry{{
				Actions: []*fwdpb.ActionDesc{{
					ActionType: fwdpb.ActionType_ACTION_TYPE_UPDATE,
					Action: &fwdpb.ActionDesc_Update{
						Update: &fwdpb.UpdateActionDesc{
							Type: fwdpb.UpdateType_UPDATE_TYPE_SET,
							FieldId: &fwdpb.PacketFieldId{
								Field: &fwdpb.PacketField{
									FieldNum: fwdpb.PacketFieldNum_PACKET_FIELD_NUM_OUTPUT_IFACE,
								},
							},
							Field: &fwdpb.PacketFieldId{Field: &fwdpb.PacketField{}},
							Value: []byte{0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0x0a},
						},
					},
				}, {
					ActionType: fwdpb.ActionType_ACTION_TYPE_UPDATE,
					Action: &fwdpb.ActionDesc_Update{
						Update: &fwdpb.UpdateActionDesc{
							Type: fwdpb.UpdateType_UPDATE_TYPE_SET,
							FieldId: &fwdpb.PacketFieldId{
								Field: &fwdpb.PacketField{
									FieldNum: fwdpb.PacketFieldNum_PACKET_FIELD_NUM_NEXT_HOP_IP,
								},
							},
							Field: &fwdpb.PacketFieldId{Field: &fwdpb.PacketField{}},
							Value: []byte{0x7f, 0x00, 0x00, 0x01},
						},
					},
				}},
				EntryDesc: &fwdpb.EntryDesc{
					Entry: &fwdpb.EntryDesc_Exact{
						Exact: &fwdpb.ExactEntryDesc{
							Fields: []*fwdpb.PacketFieldBytes{{
								Bytes: []byte{0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0x01},
								FieldId: &fwdpb.PacketFieldId{
									Field: &fwdpb.PacketField{
										FieldNum: fwdpb.PacketFieldNum_PACKET_FIELD_NUM_NEXT_HOP_ID,
									},
								},
							}},
						},
					},
				},
			}},
		},
	}, {
		desc: "success tunnel next hop",
		req: &saipb.CreateNextHopRequest{
			Type:     saipb.NextHopType_NEXT_HOP_TYPE_TUNNEL_ENCAP.Enum(),
			TunnelId: proto.Uint64(15),
			Ip:       []byte{127, 0, 0, 1},
		},
		wantAttr: &saipb.NextHopAttribute{
			Type:     saipb.NextHopType_NEXT_HOP_TYPE_TUNNEL_ENCAP.Enum(),
			TunnelId: proto.Uint64(15),
			Ip:       []byte{127, 0, 0, 1},
		},
		wantReq: &fwdpb.TableEntryAddRequest{
			ContextId: &fwdpb.ContextId{Id: "foo"},
			TableId:   &fwdpb.TableId{ObjectId: &fwdpb.ObjectId{Id: NHTable}},
			Entries: []*fwdpb.TableEntryAddRequest_Entry{{
				Actions: []*fwdpb.ActionDesc{{
					ActionType: fwdpb.ActionType_ACTION_TYPE_LOOKUP,
					Action: &fwdpb.ActionDesc_Lookup{
						Lookup: &fwdpb.LookupActionDesc{
							TableId: &fwdpb.TableId{ObjectId: &fwdpb.ObjectId{Id: innerTTLCheckTable}},
						},
					},
				}, {
					ActionType: fwdpb.ActionType_ACTION_TYPE_UPDATE,
					Action: &fwdpb.ActionDesc_Update{
						Update: &fwdpb.UpdateActionDesc{
							Type: fwdpb.UpdateType_UPDATE_TYPE_SET,
							FieldId: &fwdpb.PacketFieldId{
								Field: &fwdpb.PacketField{
									FieldNum: fwdpb.PacketFieldNum_PACKET_FIELD_NUM_PACKET_ATTRIBUTE_8,
									Instance: skipOuterTTLDecAttr,
								},
							},
							Field: &fwdpb.PacketFieldId{Field: &fwdpb.PacketField{}},
							Value: []byte{0x01},
						},
					},
				}, {
					ActionType: fwdpb.ActionType_ACTION_TYPE_ENCAP,
					Action: &fwdpb.ActionDesc_Encap{
						Encap: &fwdpb.EncapActionDesc{
							HeaderId: fwdpb.PacketHeaderId_PACKET_HEADER_ID_IP4,
						},
					},
				}, {
					ActionType: fwdpb.ActionType_ACTION_TYPE_UPDATE,
					Action: &fwdpb.ActionDesc_Update{
						Update: &fwdpb.UpdateActionDesc{
							Type: fwdpb.UpdateType_UPDATE_TYPE_SET,
							FieldId: &fwdpb.PacketFieldId{
								Field: &fwdpb.PacketField{
									FieldNum: fwdpb.PacketFieldNum_PACKET_FIELD_NUM_IP_ADDR_DST,
								},
							},
							Field: &fwdpb.PacketFieldId{Field: &fwdpb.PacketField{}},
							Value: []byte{0x7f, 0x00, 0x00, 0x01},
						},
					},
				}, {
					ActionType: fwdpb.ActionType_ACTION_TYPE_UPDATE,
					Action: &fwdpb.ActionDesc_Update{
						Update: &fwdpb.UpdateActionDesc{
							Type: fwdpb.UpdateType_UPDATE_TYPE_SET,
							FieldId: &fwdpb.PacketFieldId{
								Field: &fwdpb.PacketField{
									FieldNum: fwdpb.PacketFieldNum_PACKET_FIELD_NUM_NEXT_HOP_IP,
								},
							},
							Field: &fwdpb.PacketFieldId{Field: &fwdpb.PacketField{}},
							Value: []byte{0x7f, 0x00, 0x00, 0x01},
						},
					},
				}, {
					ActionType: fwdpb.ActionType_ACTION_TYPE_UPDATE,
					Action: &fwdpb.ActionDesc_Update{
						Update: &fwdpb.UpdateActionDesc{
							Type: fwdpb.UpdateType_UPDATE_TYPE_SET,
							FieldId: &fwdpb.PacketFieldId{
								Field: &fwdpb.PacketField{
									FieldNum: fwdpb.PacketFieldNum_PACKET_FIELD_NUM_TUNNEL_ID,
								},
							},
							Field: &fwdpb.PacketFieldId{Field: &fwdpb.PacketField{}},
							Value: []byte{0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0x0f},
						},
					},
				}, {
					ActionType: fwdpb.ActionType_ACTION_TYPE_LOOKUP,
					Action: &fwdpb.ActionDesc_Lookup{
						Lookup: &fwdpb.LookupActionDesc{
							TableId: &fwdpb.TableId{ObjectId: &fwdpb.ObjectId{Id: NHActionTable}},
						},
					},
				}, {
					ActionType: fwdpb.ActionType_ACTION_TYPE_LOOKUP,
					Action: &fwdpb.ActionDesc_Lookup{
						Lookup: &fwdpb.LookupActionDesc{
							TableId: &fwdpb.TableId{ObjectId: &fwdpb.ObjectId{Id: TunnelEncap}},
						},
					},
				}},
				EntryDesc: &fwdpb.EntryDesc{
					Entry: &fwdpb.EntryDesc_Exact{
						Exact: &fwdpb.ExactEntryDesc{
							Fields: []*fwdpb.PacketFieldBytes{{
								Bytes: []byte{0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0x01},
								FieldId: &fwdpb.PacketFieldId{
									Field: &fwdpb.PacketField{
										FieldNum: fwdpb.PacketFieldNum_PACKET_FIELD_NUM_NEXT_HOP_ID,
									},
								},
							}},
						},
					},
				},
			}},
		},
	}, {
		desc: "success tunnel next hop with vni and mac",
		req: &saipb.CreateNextHopRequest{
			Type:      saipb.NextHopType_NEXT_HOP_TYPE_TUNNEL_ENCAP.Enum(),
			TunnelId:  proto.Uint64(15),
			Ip:        []byte{127, 0, 0, 1},
			TunnelVni: proto.Uint32(0x123456),
			TunnelMac: []byte{0x00, 0x11, 0x22, 0x33, 0x44, 0x55},
		},
		tunnelType: saipb.TunnelType_TUNNEL_TYPE_VXLAN,
		wantAttr: &saipb.NextHopAttribute{
			Type:      saipb.NextHopType_NEXT_HOP_TYPE_TUNNEL_ENCAP.Enum(),
			TunnelId:  proto.Uint64(15),
			Ip:        []byte{127, 0, 0, 1},
			TunnelVni: proto.Uint32(0x123456),
			TunnelMac: []byte{0x00, 0x11, 0x22, 0x33, 0x44, 0x55},
		},
		wantReq: &fwdpb.TableEntryAddRequest{
			ContextId: &fwdpb.ContextId{Id: "foo"},
			TableId:   &fwdpb.TableId{ObjectId: &fwdpb.ObjectId{Id: NHTable}},
			Entries: []*fwdpb.TableEntryAddRequest_Entry{{
				Actions: []*fwdpb.ActionDesc{{
					ActionType: fwdpb.ActionType_ACTION_TYPE_LOOKUP,
					Action: &fwdpb.ActionDesc_Lookup{
						Lookup: &fwdpb.LookupActionDesc{
							TableId: &fwdpb.TableId{ObjectId: &fwdpb.ObjectId{Id: innerTTLCheckTable}},
						},
					},
				}, {
					ActionType: fwdpb.ActionType_ACTION_TYPE_UPDATE,
					Action: &fwdpb.ActionDesc_Update{
						Update: &fwdpb.UpdateActionDesc{
							Type: fwdpb.UpdateType_UPDATE_TYPE_SET,
							FieldId: &fwdpb.PacketFieldId{
								Field: &fwdpb.PacketField{
									FieldNum: fwdpb.PacketFieldNum_PACKET_FIELD_NUM_PACKET_ATTRIBUTE_8,
									Instance: skipOuterTTLDecAttr,
								},
							},
							Field: &fwdpb.PacketFieldId{Field: &fwdpb.PacketField{}},
							Value: []byte{0x01},
						},
					},
				}, {
					ActionType: fwdpb.ActionType_ACTION_TYPE_UPDATE,
					Action: &fwdpb.ActionDesc_Update{
						Update: &fwdpb.UpdateActionDesc{
							Type: fwdpb.UpdateType_UPDATE_TYPE_COPY,
							FieldId: &fwdpb.PacketFieldId{
								Field: &fwdpb.PacketField{
									FieldNum: fwdpb.PacketFieldNum_PACKET_FIELD_NUM_ETHER_MAC_SRC,
								},
							},
							Field: &fwdpb.PacketFieldId{
								Field: &fwdpb.PacketField{
									FieldNum: fwdpb.PacketFieldNum_PACKET_FIELD_NUM_ETHER_MAC_DST,
								},
							},
						},
					},
				}, {
					ActionType: fwdpb.ActionType_ACTION_TYPE_UPDATE,
					Action: &fwdpb.ActionDesc_Update{
						Update: &fwdpb.UpdateActionDesc{
							Type: fwdpb.UpdateType_UPDATE_TYPE_SET,
							FieldId: &fwdpb.PacketFieldId{
								Field: &fwdpb.PacketField{
									FieldNum: fwdpb.PacketFieldNum_PACKET_FIELD_NUM_ETHER_MAC_DST,
								},
							},
							Field: &fwdpb.PacketFieldId{Field: &fwdpb.PacketField{}},
							Value: []byte{0x00, 0x11, 0x22, 0x33, 0x44, 0x55},
						},
					},
				}, {
					ActionType: fwdpb.ActionType_ACTION_TYPE_ENCAP,
					Action: &fwdpb.ActionDesc_Encap{
						Encap: &fwdpb.EncapActionDesc{
							HeaderId: fwdpb.PacketHeaderId_PACKET_HEADER_ID_VXLAN,
						},
					},
				}, {
					ActionType: fwdpb.ActionType_ACTION_TYPE_ENCAP,
					Action: &fwdpb.ActionDesc_Encap{
						Encap: &fwdpb.EncapActionDesc{
							HeaderId: fwdpb.PacketHeaderId_PACKET_HEADER_ID_UDP,
						},
					},
				}, {
					ActionType: fwdpb.ActionType_ACTION_TYPE_ENCAP,
					Action: &fwdpb.ActionDesc_Encap{
						Encap: &fwdpb.EncapActionDesc{
							HeaderId: fwdpb.PacketHeaderId_PACKET_HEADER_ID_IP4,
						},
					},
				}, {
					ActionType: fwdpb.ActionType_ACTION_TYPE_UPDATE,
					Action: &fwdpb.ActionDesc_Update{
						Update: &fwdpb.UpdateActionDesc{
							Type: fwdpb.UpdateType_UPDATE_TYPE_SET,
							FieldId: &fwdpb.PacketFieldId{
								Field: &fwdpb.PacketField{
									FieldNum: fwdpb.PacketFieldNum_PACKET_FIELD_NUM_VXLAN_VNI,
								},
							},
							Field: &fwdpb.PacketFieldId{Field: &fwdpb.PacketField{}},
							Value: []byte{0x12, 0x34, 0x56},
						},
					},
				}, {
					ActionType: fwdpb.ActionType_ACTION_TYPE_UPDATE,
					Action: &fwdpb.ActionDesc_Update{
						Update: &fwdpb.UpdateActionDesc{
							Type: fwdpb.UpdateType_UPDATE_TYPE_SET,
							FieldId: &fwdpb.PacketFieldId{
								Field: &fwdpb.PacketField{
									FieldNum: fwdpb.PacketFieldNum_PACKET_FIELD_NUM_IP_ADDR_DST,
								},
							},
							Field: &fwdpb.PacketFieldId{Field: &fwdpb.PacketField{}},
							Value: []byte{0x7f, 0x00, 0x00, 0x01},
						},
					},
				}, {
					ActionType: fwdpb.ActionType_ACTION_TYPE_UPDATE,
					Action: &fwdpb.ActionDesc_Update{
						Update: &fwdpb.UpdateActionDesc{
							Type: fwdpb.UpdateType_UPDATE_TYPE_SET,
							FieldId: &fwdpb.PacketFieldId{
								Field: &fwdpb.PacketField{
									FieldNum: fwdpb.PacketFieldNum_PACKET_FIELD_NUM_NEXT_HOP_IP,
								},
							},
							Field: &fwdpb.PacketFieldId{Field: &fwdpb.PacketField{}},
							Value: []byte{0x7f, 0x00, 0x00, 0x01},
						},
					},
				}, {
					ActionType: fwdpb.ActionType_ACTION_TYPE_UPDATE,
					Action: &fwdpb.ActionDesc_Update{
						Update: &fwdpb.UpdateActionDesc{
							Type: fwdpb.UpdateType_UPDATE_TYPE_SET,
							FieldId: &fwdpb.PacketFieldId{
								Field: &fwdpb.PacketField{
									FieldNum: fwdpb.PacketFieldNum_PACKET_FIELD_NUM_TUNNEL_ID,
								},
							},
							Field: &fwdpb.PacketFieldId{Field: &fwdpb.PacketField{}},
							Value: []byte{0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0x0f},
						},
					},
				}, {
					ActionType: fwdpb.ActionType_ACTION_TYPE_LOOKUP,
					Action: &fwdpb.ActionDesc_Lookup{
						Lookup: &fwdpb.LookupActionDesc{
							TableId: &fwdpb.TableId{ObjectId: &fwdpb.ObjectId{Id: NHActionTable}},
						},
					},
				}, {
					ActionType: fwdpb.ActionType_ACTION_TYPE_LOOKUP,
					Action: &fwdpb.ActionDesc_Lookup{
						Lookup: &fwdpb.LookupActionDesc{
							TableId: &fwdpb.TableId{ObjectId: &fwdpb.ObjectId{Id: TunnelEncap}},
						},
					},
				}},
				EntryDesc: &fwdpb.EntryDesc{
					Entry: &fwdpb.EntryDesc_Exact{
						Exact: &fwdpb.ExactEntryDesc{
							Fields: []*fwdpb.PacketFieldBytes{{
								Bytes: []byte{0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0x01},
								FieldId: &fwdpb.PacketFieldId{
									Field: &fwdpb.PacketField{
										FieldNum: fwdpb.PacketFieldNum_PACKET_FIELD_NUM_NEXT_HOP_ID,
									},
								},
							}},
						},
					},
				},
			}},
		},
	}}
	for _, tt := range tests {
		t.Run(tt.desc, func(t *testing.T) {
			dplane := &fakeSwitchDataplane{}
			c, mgr, stopFn := newTestNextHop(t, dplane)
			tType := tt.tunnelType
			if tType == saipb.TunnelType_TUNNEL_TYPE_UNSPECIFIED {
				tType = saipb.TunnelType_TUNNEL_TYPE_IPINIP
			}
			mgr.StoreAttributes(15, &saipb.TunnelAttribute{Type: tType.Enum()})
			defer stopFn()
			_, gotErr := c.CreateNextHop(context.TODO(), tt.req)
			if diff := errdiff.Check(gotErr, tt.wantErr); diff != "" {
				t.Fatalf("CreateNextHop() unexpected err: %s", diff)
			}
			if gotErr != nil {
				return
			}
			if d := cmp.Diff(dplane.gotEntryAddReqs[0], tt.wantReq, protocmp.Transform()); d != "" {
				t.Errorf("CreateNextHop() failed: diff(-got,+want)\n:%s", d)
			}
			attr := &saipb.NextHopAttribute{}
			if err := mgr.PopulateAllAttributes("1", attr); err != nil {
				t.Fatal(err)
			}
			if d := cmp.Diff(attr, tt.wantAttr, protocmp.Transform()); d != "" {
				t.Errorf("CreateNextHop() failed: diff(-got,+want)\n:%s", d)
			}
		})
	}
}

func TestRemoveNextHop(t *testing.T) {
	// Add, remove, and then check.
	tests := []struct {
		desc      string
		reqCreate *saipb.CreateNextHopRequest
		oid       uint64 // specify this if you want an arbitrary OID to remove.
		wantErr   string
	}{{
		desc: "pass",
		reqCreate: &saipb.CreateNextHopRequest{
			Type:              saipb.NextHopType_NEXT_HOP_TYPE_IP.Enum(),
			RouterInterfaceId: proto.Uint64(10),
			Ip:                []byte{127, 0, 0, 1},
		},
	}, {
		desc: "fail: non-existing next hop",
		reqCreate: &saipb.CreateNextHopRequest{
			Type:              saipb.NextHopType_NEXT_HOP_TYPE_IP.Enum(),
			RouterInterfaceId: proto.Uint64(10),
			Ip:                []byte{127, 0, 0, 1},
		},
		oid:     15, // a non-existing OID.
		wantErr: "OID not found: 15",
	}}
	for _, tt := range tests {
		t.Run(tt.desc, func(t *testing.T) {
			dplane := &fakeSwitchDataplane{}
			c, _, stopFn := newTestNextHop(t, dplane)
			defer stopFn()

			resp, err := c.CreateNextHop(context.TODO(), tt.reqCreate)
			if err != nil {
				t.Fatalf("Unexpected error: %v", err)
			}
			oid := tt.oid
			if oid == 0 {
				oid = resp.Oid
			}
			_, gotErr := c.RemoveNextHop(context.TODO(), &saipb.RemoveNextHopRequest{Oid: oid})
			if diff := errdiff.Check(gotErr, tt.wantErr); diff != "" {
				t.Fatalf("RemoveNextHop() unexpected err: %s", diff)
			}
		})
	}
}

func TestCreateRouteEntry(t *testing.T) {
	tests := []struct {
		desc    string
		req     *saipb.CreateRouteEntryRequest
		wantReq *fwdpb.TableEntryAddRequest
		types   map[string]saipb.ObjectType
		wantErr string
	}{{
		desc:    "unknown action",
		req:     &saipb.CreateRouteEntryRequest{},
		wantErr: "InvalidArgument",
	}, {
		desc: "drop action",
		req: &saipb.CreateRouteEntryRequest{
			Entry: &saipb.RouteEntry{
				Destination: &saipb.IpPrefix{
					Addr: []byte{127, 0, 0, 1},
					Mask: []byte{255, 255, 255, 255},
				},
				SwitchId: 1,
			},
			PacketAction: saipb.PacketAction_PACKET_ACTION_DROP.Enum(),
		},
		wantReq: &fwdpb.TableEntryAddRequest{
			ContextId: &fwdpb.ContextId{Id: "foo"},
			TableId:   &fwdpb.TableId{ObjectId: &fwdpb.ObjectId{Id: FIBV4Table}},
			Entries: []*fwdpb.TableEntryAddRequest_Entry{{
				Actions: []*fwdpb.ActionDesc{{
					ActionType: fwdpb.ActionType_ACTION_TYPE_UPDATE,
					Action: &fwdpb.ActionDesc_Update{
						Update: &fwdpb.UpdateActionDesc{
							FieldId:  &fwdpb.PacketFieldId{Field: &fwdpb.PacketField{FieldNum: fwdpb.PacketFieldNum_PACKET_FIELD_NUM_PACKET_ACTION}},
							Field:    &fwdpb.PacketFieldId{Field: &fwdpb.PacketField{}},
							Type:     fwdpb.UpdateType_UPDATE_TYPE_BIT_WRITE,
							Value:    []byte{0},
							BitCount: 1,
						},
					},
				}},
				EntryDesc: &fwdpb.EntryDesc{
					Entry: &fwdpb.EntryDesc_Prefix{
						Prefix: &fwdpb.PrefixEntryDesc{
							Fields: []*fwdpb.PacketFieldMaskedBytes{{
								FieldId: &fwdpb.PacketFieldId{
									Field: &fwdpb.PacketField{FieldNum: fwdpb.PacketFieldNum_PACKET_FIELD_NUM_PACKET_VRF},
								},
								Bytes: []byte{0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00},
								Masks: []byte{0xff, 0xff, 0xff, 0xff, 0xff, 0xff, 0xff, 0xff},
							}, {
								FieldId: &fwdpb.PacketFieldId{
									Field: &fwdpb.PacketField{FieldNum: fwdpb.PacketFieldNum_PACKET_FIELD_NUM_IP_ADDR_DST},
								},
								Bytes: []byte{0x7f, 0x00, 0x00, 0x01},
								Masks: []byte{0xff, 0xff, 0xff, 0xff},
							}},
						},
					},
				},
			}},
		},
	}, {
		desc:  "forward port action",
		types: map[string]saipb.ObjectType{"100": saipb.ObjectType_OBJECT_TYPE_PORT},
		req: &saipb.CreateRouteEntryRequest{
			Entry: &saipb.RouteEntry{
				Destination: &saipb.IpPrefix{
					Addr: []byte{127, 0, 0, 1},
					Mask: []byte{255, 255, 255, 255},
				},
				SwitchId: 1,
			},
			PacketAction: saipb.PacketAction_PACKET_ACTION_TRANSIT.Enum(),
			MetaData:     proto.Uint32(10),
			NextHopId:    proto.Uint64(100),
		},
		wantReq: &fwdpb.TableEntryAddRequest{
			ContextId: &fwdpb.ContextId{Id: "foo"},
			TableId:   &fwdpb.TableId{ObjectId: &fwdpb.ObjectId{Id: FIBV4Table}},
			Entries: []*fwdpb.TableEntryAddRequest_Entry{{
				Actions: []*fwdpb.ActionDesc{{
					ActionType: fwdpb.ActionType_ACTION_TYPE_UPDATE,
					Action: &fwdpb.ActionDesc_Update{
						Update: &fwdpb.UpdateActionDesc{
							FieldId:  &fwdpb.PacketFieldId{Field: &fwdpb.PacketField{FieldNum: fwdpb.PacketFieldNum_PACKET_FIELD_NUM_PACKET_ACTION}},
							Field:    &fwdpb.PacketFieldId{Field: &fwdpb.PacketField{}},
							Type:     fwdpb.UpdateType_UPDATE_TYPE_BIT_WRITE,
							Value:    []byte{1},
							BitCount: 2,
						},
					},
				}, {
					ActionType: fwdpb.ActionType_ACTION_TYPE_UPDATE,
					Action: &fwdpb.ActionDesc_Update{
						Update: &fwdpb.UpdateActionDesc{
							Type: fwdpb.UpdateType_UPDATE_TYPE_COPY,
							FieldId: &fwdpb.PacketFieldId{Field: &fwdpb.PacketField{
								FieldNum: fwdpb.PacketFieldNum_PACKET_FIELD_NUM_NEXT_HOP_IP,
							}},
							Field: &fwdpb.PacketFieldId{Field: &fwdpb.PacketField{
								FieldNum: fwdpb.PacketFieldNum_PACKET_FIELD_NUM_IP_ADDR_DST,
							}},
						},
					},
				}, {
					ActionType: fwdpb.ActionType_ACTION_TYPE_TRANSMIT,
					Action: &fwdpb.ActionDesc_Transmit{
						Transmit: &fwdpb.TransmitActionDesc{
							PortId: &fwdpb.PortId{ObjectId: &fwdpb.ObjectId{Id: "100"}},
						},
					},
				}, {
					ActionType: fwdpb.ActionType_ACTION_TYPE_UPDATE,
					Action: &fwdpb.ActionDesc_Update{
						Update: &fwdpb.UpdateActionDesc{
							Type:  fwdpb.UpdateType_UPDATE_TYPE_SET,
							Field: &fwdpb.PacketFieldId{Field: &fwdpb.PacketField{}},
							FieldId: &fwdpb.PacketFieldId{Field: &fwdpb.PacketField{
								FieldNum: fwdpb.PacketFieldNum_PACKET_FIELD_NUM_PACKET_ATTRIBUTE_32,
								Instance: routeDstMeta,
							}},
							Value: []uint8{0x00, 0x00, 0x00, 0x0a},
						},
					},
				}},
				EntryDesc: &fwdpb.EntryDesc{
					Entry: &fwdpb.EntryDesc_Prefix{
						Prefix: &fwdpb.PrefixEntryDesc{
							Fields: []*fwdpb.PacketFieldMaskedBytes{{
								FieldId: &fwdpb.PacketFieldId{
									Field: &fwdpb.PacketField{FieldNum: fwdpb.PacketFieldNum_PACKET_FIELD_NUM_PACKET_VRF},
								},
								Bytes: []byte{0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00},
								Masks: []byte{0xff, 0xff, 0xff, 0xff, 0xff, 0xff, 0xff, 0xff},
							}, {
								FieldId: &fwdpb.PacketFieldId{
									Field: &fwdpb.PacketField{FieldNum: fwdpb.PacketFieldNum_PACKET_FIELD_NUM_IP_ADDR_DST},
								},
								Bytes: []byte{0x7f, 0x00, 0x00, 0x01},
								Masks: []byte{0xff, 0xff, 0xff, 0xff},
							}},
						},
					},
				},
			}},
		},
	}}
	for _, tt := range tests {
		t.Run(tt.desc, func(t *testing.T) {
			dplane := &fakeSwitchDataplane{}
			c, mgr, stopFn := newTestRoute(t, dplane)
			defer stopFn()
			for k, v := range tt.types {
				mgr.SetType(k, v)
			}
			mgr.StoreAttributes(1, &saipb.SwitchAttribute{
				CpuPort: proto.Uint64(10),
			})
			_, gotErr := c.CreateRouteEntry(context.TODO(), tt.req)
			if diff := errdiff.Check(gotErr, tt.wantErr); diff != "" {
				t.Fatalf("CreateRouteEntry() unexpected err: %s", diff)
			}
			if gotErr != nil {
				return
			}
			if d := cmp.Diff(dplane.gotEntryAddReqs[0], tt.wantReq, protocmp.Transform()); d != "" {
				t.Errorf("CreateRouteEntry() failed: diff(-got,+want)\n:%s", d)
			}
		})
	}
}

func TestRemoveRouteEntry(t *testing.T) {
	tests := []struct {
		desc      string
		types     map[string]saipb.ObjectType
		reqCreate *saipb.CreateRouteEntryRequest
		reqRemove *saipb.RemoveRouteEntryRequest
		wantReq   *fwdpb.TableEntryRemoveRequest
		wantErr   string
	}{{
		desc:      "missing entry",
		reqRemove: &saipb.RemoveRouteEntryRequest{},
		wantErr:   "InvalidArgument",
	}, {
		desc:  "standard IPv4 FIB route",
		types: map[string]saipb.ObjectType{"100": saipb.ObjectType_OBJECT_TYPE_PORT},
		reqCreate: &saipb.CreateRouteEntryRequest{
			Entry: &saipb.RouteEntry{
				SwitchId: 1,
				VrId:     0,
				Destination: &saipb.IpPrefix{
					Addr: []byte{10, 0, 0, 0},
					Mask: []byte{255, 255, 255, 0},
				},
			},
			PacketAction: saipb.PacketAction_PACKET_ACTION_FORWARD.Enum(),
			NextHopId:    proto.Uint64(100),
		},
		reqRemove: &saipb.RemoveRouteEntryRequest{
			Entry: &saipb.RouteEntry{
				SwitchId: 1,
				VrId:     0,
				Destination: &saipb.IpPrefix{
					Addr: []byte{10, 0, 0, 0},
					Mask: []byte{255, 255, 255, 0},
				},
			},
		},
		wantReq: &fwdpb.TableEntryRemoveRequest{
			ContextId: &fwdpb.ContextId{Id: "foo"},
			TableId:   &fwdpb.TableId{ObjectId: &fwdpb.ObjectId{Id: FIBV4Table}},
			EntryDesc: fwdconfig.EntryDesc(
				fwdconfig.PrefixEntry(
					fwdconfig.PacketFieldMaskedBytes(fwdpb.PacketFieldNum_PACKET_FIELD_NUM_PACKET_VRF).WithUint64(0),
					fwdconfig.PacketFieldMaskedBytes(fwdpb.PacketFieldNum_PACKET_FIELD_NUM_IP_ADDR_DST).WithBytes(
						[]byte{10, 0, 0, 0},
						[]byte{255, 255, 255, 0},
					),
				),
			).Build(),
		},
	}, {
		desc:  "standard IPv6 FIB route",
		types: map[string]saipb.ObjectType{"100": saipb.ObjectType_OBJECT_TYPE_PORT},
		reqCreate: &saipb.CreateRouteEntryRequest{
			Entry: &saipb.RouteEntry{
				SwitchId: 1,
				VrId:     0,
				Destination: &saipb.IpPrefix{
					Addr: []byte{0x20, 0x01, 0x0d, 0xb8, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0},
					Mask: []byte{0xff, 0xff, 0xff, 0xff, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0},
				},
			},
			PacketAction: saipb.PacketAction_PACKET_ACTION_FORWARD.Enum(),
			NextHopId:    proto.Uint64(100),
		},
		reqRemove: &saipb.RemoveRouteEntryRequest{
			Entry: &saipb.RouteEntry{
				SwitchId: 1,
				VrId:     0,
				Destination: &saipb.IpPrefix{
					Addr: []byte{0x20, 0x01, 0x0d, 0xb8, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0},
					Mask: []byte{0xff, 0xff, 0xff, 0xff, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0},
				},
			},
		},
		wantReq: &fwdpb.TableEntryRemoveRequest{
			ContextId: &fwdpb.ContextId{Id: "foo"},
			TableId:   &fwdpb.TableId{ObjectId: &fwdpb.ObjectId{Id: FIBV6Table}},
			EntryDesc: fwdconfig.EntryDesc(
				fwdconfig.PrefixEntry(
					fwdconfig.PacketFieldMaskedBytes(fwdpb.PacketFieldNum_PACKET_FIELD_NUM_PACKET_VRF).WithUint64(0),
					fwdconfig.PacketFieldMaskedBytes(fwdpb.PacketFieldNum_PACKET_FIELD_NUM_IP_ADDR_DST).WithBytes(
						[]byte{0x20, 0x01, 0x0d, 0xb8, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0},
						[]byte{0xff, 0xff, 0xff, 0xff, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0},
					),
				),
			).Build(),
		},
	}, {
		desc:  "CPU-port trap route",
		types: map[string]saipb.ObjectType{"10": saipb.ObjectType_OBJECT_TYPE_PORT},
		reqCreate: &saipb.CreateRouteEntryRequest{
			Entry: &saipb.RouteEntry{
				SwitchId: 1,
				VrId:     0,
				Destination: &saipb.IpPrefix{
					Addr: []byte{10, 0, 0, 1},
					Mask: []byte{255, 255, 255, 255},
				},
			},
			PacketAction: saipb.PacketAction_PACKET_ACTION_FORWARD.Enum(),
			NextHopId:    proto.Uint64(10),
		},
		reqRemove: &saipb.RemoveRouteEntryRequest{
			Entry: &saipb.RouteEntry{
				SwitchId: 1,
				VrId:     0,
				Destination: &saipb.IpPrefix{
					Addr: []byte{10, 0, 0, 1},
					Mask: []byte{255, 255, 255, 255},
				},
			},
		},
		wantReq: &fwdpb.TableEntryRemoveRequest{
			ContextId: &fwdpb.ContextId{Id: "foo"},
			TableId:   &fwdpb.TableId{ObjectId: &fwdpb.ObjectId{Id: trapTableID}},
			EntryDesc: fwdconfig.EntryDesc(fwdconfig.FlowEntry(
				fwdconfig.PacketFieldMaskedBytes(fwdpb.PacketFieldNum_PACKET_FIELD_NUM_IP_ADDR_DST).WithBytes(
					[]byte{10, 0, 0, 1},
					[]byte{255, 255, 255, 255},
				),
				fwdconfig.PacketFieldMaskedBytes(fwdpb.PacketFieldNum_PACKET_FIELD_NUM_PACKET_VRF).WithUint64(0),
			)).Build(),
		},
	}}
	for _, tt := range tests {
		t.Run(tt.desc, func(t *testing.T) {
			dplane := &fakeSwitchDataplane{}
			c, mgr, stopFn := newTestRoute(t, dplane)
			defer stopFn()
			for k, v := range tt.types {
				mgr.SetType(k, v)
			}
			mgr.StoreAttributes(1, &saipb.SwitchAttribute{
				CpuPort: proto.Uint64(10),
			})
			if tt.reqCreate != nil {
				if _, err := c.CreateRouteEntry(context.TODO(), tt.reqCreate); err != nil {
					t.Fatalf("CreateRouteEntry() unexpected err: %v", err)
				}
			}
			_, gotErr := c.RemoveRouteEntry(context.TODO(), tt.reqRemove)
			if diff := errdiff.Check(gotErr, tt.wantErr); diff != "" {
				t.Fatalf("RemoveRouteEntry() unexpected err: %s", diff)
			}
			if gotErr != nil {
				return
			}
			if d := cmp.Diff(dplane.gotEntryRemoveReqs[0], tt.wantReq, protocmp.Transform()); d != "" {
				t.Errorf("RemoveRouteEntry() failed: diff(-got,+want)\n:%s", d)
			}
		})
	}
}

func TestRemoveRouteEntries(t *testing.T) {
	tests := []struct {
		desc       string
		types      map[string]saipb.ObjectType
		createReqs []*saipb.CreateRouteEntryRequest
		removeReqs []*saipb.RemoveRouteEntryRequest
		wantReqs   []*fwdpb.TableEntryRemoveRequest
		wantErr    string
	}{{
		desc: "success bulk remove",
		types: map[string]saipb.ObjectType{
			"10":  saipb.ObjectType_OBJECT_TYPE_PORT,
			"100": saipb.ObjectType_OBJECT_TYPE_PORT,
		},
		createReqs: []*saipb.CreateRouteEntryRequest{{
			Entry: &saipb.RouteEntry{
				SwitchId: 1,
				VrId:     0,
				Destination: &saipb.IpPrefix{
					Addr: []byte{10, 0, 0, 0},
					Mask: []byte{255, 255, 255, 0},
				},
			},
			PacketAction: saipb.PacketAction_PACKET_ACTION_FORWARD.Enum(),
			NextHopId:    proto.Uint64(100),
		}, {
			Entry: &saipb.RouteEntry{
				SwitchId: 1,
				VrId:     0,
				Destination: &saipb.IpPrefix{
					Addr: []byte{0x20, 0x01, 0x0d, 0xb8, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0},
					Mask: []byte{0xff, 0xff, 0xff, 0xff, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0},
				},
			},
			PacketAction: saipb.PacketAction_PACKET_ACTION_FORWARD.Enum(),
			NextHopId:    proto.Uint64(100),
		}, {
			Entry: &saipb.RouteEntry{
				SwitchId: 1,
				VrId:     0,
				Destination: &saipb.IpPrefix{
					Addr: []byte{10, 0, 0, 1},
					Mask: []byte{255, 255, 255, 255},
				},
			},
			PacketAction: saipb.PacketAction_PACKET_ACTION_FORWARD.Enum(),
			NextHopId:    proto.Uint64(10),
		}},
		removeReqs: []*saipb.RemoveRouteEntryRequest{{
			Entry: &saipb.RouteEntry{
				SwitchId: 1,
				VrId:     0,
				Destination: &saipb.IpPrefix{
					Addr: []byte{10, 0, 0, 0},
					Mask: []byte{255, 255, 255, 0},
				},
			},
		}, {
			Entry: &saipb.RouteEntry{
				SwitchId: 1,
				VrId:     0,
				Destination: &saipb.IpPrefix{
					Addr: []byte{0x20, 0x01, 0x0d, 0xb8, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0},
					Mask: []byte{0xff, 0xff, 0xff, 0xff, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0},
				},
			},
		}, {
			Entry: &saipb.RouteEntry{
				SwitchId: 1,
				VrId:     0,
				Destination: &saipb.IpPrefix{
					Addr: []byte{10, 0, 0, 1},
					Mask: []byte{255, 255, 255, 255},
				},
			},
		}},
		wantReqs: []*fwdpb.TableEntryRemoveRequest{{
			ContextId: &fwdpb.ContextId{Id: "foo"},
			TableId:   &fwdpb.TableId{ObjectId: &fwdpb.ObjectId{Id: FIBV4Table}},
			EntryDesc: fwdconfig.EntryDesc(
				fwdconfig.PrefixEntry(
					fwdconfig.PacketFieldMaskedBytes(fwdpb.PacketFieldNum_PACKET_FIELD_NUM_PACKET_VRF).WithUint64(0),
					fwdconfig.PacketFieldMaskedBytes(fwdpb.PacketFieldNum_PACKET_FIELD_NUM_IP_ADDR_DST).WithBytes(
						[]byte{10, 0, 0, 0},
						[]byte{255, 255, 255, 0},
					),
				),
			).Build(),
		}, {
			ContextId: &fwdpb.ContextId{Id: "foo"},
			TableId:   &fwdpb.TableId{ObjectId: &fwdpb.ObjectId{Id: FIBV6Table}},
			EntryDesc: fwdconfig.EntryDesc(
				fwdconfig.PrefixEntry(
					fwdconfig.PacketFieldMaskedBytes(fwdpb.PacketFieldNum_PACKET_FIELD_NUM_PACKET_VRF).WithUint64(0),
					fwdconfig.PacketFieldMaskedBytes(fwdpb.PacketFieldNum_PACKET_FIELD_NUM_IP_ADDR_DST).WithBytes(
						[]byte{0x20, 0x01, 0x0d, 0xb8, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0},
						[]byte{0xff, 0xff, 0xff, 0xff, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0},
					),
				),
			).Build(),
		}, {
			ContextId: &fwdpb.ContextId{Id: "foo"},
			TableId:   &fwdpb.TableId{ObjectId: &fwdpb.ObjectId{Id: trapTableID}},
			EntryDesc: fwdconfig.EntryDesc(fwdconfig.FlowEntry(
				fwdconfig.PacketFieldMaskedBytes(fwdpb.PacketFieldNum_PACKET_FIELD_NUM_IP_ADDR_DST).WithBytes(
					[]byte{10, 0, 0, 1},
					[]byte{255, 255, 255, 255},
				),
				fwdconfig.PacketFieldMaskedBytes(fwdpb.PacketFieldNum_PACKET_FIELD_NUM_PACKET_VRF).WithUint64(0),
			)).Build(),
		}},
	}}
	for _, tt := range tests {
		t.Run(tt.desc, func(t *testing.T) {
			dplane := &fakeSwitchDataplane{}
			c, mgr, stopFn := newTestRoute(t, dplane)
			defer stopFn()
			for k, v := range tt.types {
				mgr.SetType(k, v)
			}
			mgr.StoreAttributes(1, &saipb.SwitchAttribute{
				CpuPort: proto.Uint64(10),
			})
			for _, req := range tt.createReqs {
				if _, err := c.CreateRouteEntry(context.TODO(), req); err != nil {
					t.Fatalf("CreateRouteEntry() unexpected err: %v", err)
				}
			}
			resp, gotErr := c.RemoveRouteEntries(context.TODO(), &saipb.RemoveRouteEntriesRequest{
				Reqs: tt.removeReqs,
			})
			if diff := errdiff.Check(gotErr, tt.wantErr); diff != "" {
				t.Fatalf("RemoveRouteEntries() unexpected err: %s", diff)
			}
			if gotErr != nil {
				return
			}
			if len(resp.GetResps()) != len(tt.removeReqs) {
				t.Fatalf("RemoveRouteEntries() unexpected num responses: got %d, want %d", len(resp.GetResps()), len(tt.removeReqs))
			}
			if d := cmp.Diff(dplane.gotEntryRemoveReqs, tt.wantReqs, protocmp.Transform()); d != "" {
				t.Errorf("RemoveRouteEntries() failed: diff(-got,+want)\n:%s", d)
			}
		})
	}
}

func TestCreateRouterInterface(t *testing.T) {
	tests := []struct {
		desc    string
		req     *saipb.CreateRouterInterfaceRequest
		wantReq *fwdpb.TableEntryAddRequest
		wantErr string
	}{{
		desc:    "unknown type",
		req:     &saipb.CreateRouterInterfaceRequest{},
		wantErr: "InvalidArgument",
	}, {
		desc: "success port - port",
		req: &saipb.CreateRouterInterfaceRequest{
			PortId: proto.Uint64(10),
			Type:   saipb.RouterInterfaceType_ROUTER_INTERFACE_TYPE_PORT.Enum(),
		},
		wantReq: &fwdpb.TableEntryAddRequest{
			ContextId: &fwdpb.ContextId{Id: "foo"},
			TableId:   &fwdpb.TableId{ObjectId: &fwdpb.ObjectId{Id: inputIfaceTable}},
			Entries: []*fwdpb.TableEntryAddRequest_Entry{{
				EntryDesc: &fwdpb.EntryDesc{Entry: &fwdpb.EntryDesc_Exact{
					Exact: &fwdpb.ExactEntryDesc{
						Fields: []*fwdpb.PacketFieldBytes{{
							FieldId: &fwdpb.PacketFieldId{Field: &fwdpb.PacketField{
								FieldNum: fwdpb.PacketFieldNum_PACKET_FIELD_NUM_PACKET_PORT_INPUT,
							}},
							Bytes: []byte{0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0x01},
						}, {
							FieldId: &fwdpb.PacketFieldId{Field: &fwdpb.PacketField{
								FieldNum: fwdpb.PacketFieldNum_PACKET_FIELD_NUM_VLAN_TAG,
							}},
							Bytes: binary.BigEndian.AppendUint16(nil, 0),
						}},
					},
				}},
				Actions: []*fwdpb.ActionDesc{{
					ActionType: fwdpb.ActionType_ACTION_TYPE_UPDATE,
					Action: &fwdpb.ActionDesc_Update{
						Update: &fwdpb.UpdateActionDesc{
							Type: fwdpb.UpdateType_UPDATE_TYPE_SET,
							FieldId: &fwdpb.PacketFieldId{Field: &fwdpb.PacketField{
								FieldNum: fwdpb.PacketFieldNum_PACKET_FIELD_NUM_INPUT_IFACE,
							}},
							Field: &fwdpb.PacketFieldId{Field: &fwdpb.PacketField{}},
							Value: []byte{0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0x01},
						},
					},
				}, {
					ActionType: fwdpb.ActionType_ACTION_TYPE_FLOW_COUNTER,
					Action: &fwdpb.ActionDesc_Flow{
						Flow: &fwdpb.FlowCounterActionDesc{
							CounterId: &fwdpb.FlowCounterId{
								ObjectId: &fwdpb.ObjectId{Id: "1-in-counter"},
							},
						},
					},
				}},
			}},
		},
	}, {
		desc: "success port - subport",
		req: &saipb.CreateRouterInterfaceRequest{
			PortId:      proto.Uint64(10),
			Type:        saipb.RouterInterfaceType_ROUTER_INTERFACE_TYPE_SUB_PORT.Enum(),
			OuterVlanId: proto.Uint32(100),
		},
		wantReq: &fwdpb.TableEntryAddRequest{
			ContextId: &fwdpb.ContextId{Id: "foo"},
			TableId:   &fwdpb.TableId{ObjectId: &fwdpb.ObjectId{Id: inputIfaceTable}},
			Entries: []*fwdpb.TableEntryAddRequest_Entry{{
				EntryDesc: &fwdpb.EntryDesc{Entry: &fwdpb.EntryDesc_Exact{
					Exact: &fwdpb.ExactEntryDesc{
						Fields: []*fwdpb.PacketFieldBytes{{
							FieldId: &fwdpb.PacketFieldId{Field: &fwdpb.PacketField{
								FieldNum: fwdpb.PacketFieldNum_PACKET_FIELD_NUM_PACKET_PORT_INPUT,
							}},
							Bytes: []byte{0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0x01},
						}, {
							FieldId: &fwdpb.PacketFieldId{Field: &fwdpb.PacketField{
								FieldNum: fwdpb.PacketFieldNum_PACKET_FIELD_NUM_VLAN_TAG,
							}},
							Bytes: binary.BigEndian.AppendUint16(nil, 100),
						}},
					},
				}},
				Actions: []*fwdpb.ActionDesc{{
					ActionType: fwdpb.ActionType_ACTION_TYPE_UPDATE,
					Action: &fwdpb.ActionDesc_Update{
						Update: &fwdpb.UpdateActionDesc{
							Type: fwdpb.UpdateType_UPDATE_TYPE_SET,
							FieldId: &fwdpb.PacketFieldId{Field: &fwdpb.PacketField{
								FieldNum: fwdpb.PacketFieldNum_PACKET_FIELD_NUM_INPUT_IFACE,
							}},
							Field: &fwdpb.PacketFieldId{Field: &fwdpb.PacketField{}},
							Value: []byte{0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0x01},
						},
					},
				}, {
					ActionType: fwdpb.ActionType_ACTION_TYPE_FLOW_COUNTER,
					Action: &fwdpb.ActionDesc_Flow{
						Flow: &fwdpb.FlowCounterActionDesc{
							CounterId: &fwdpb.FlowCounterId{
								ObjectId: &fwdpb.ObjectId{Id: "1-in-counter"},
							},
						},
					},
				}, {
					ActionType: fwdpb.ActionType_ACTION_TYPE_DECAP,
					Action: &fwdpb.ActionDesc_Decap{
						Decap: &fwdpb.DecapActionDesc{
							HeaderId: fwdpb.PacketHeaderId_PACKET_HEADER_ID_ETHERNET_VLAN,
						},
					},
				}},
			}},
		},
	}}
	for _, tt := range tests {
		t.Run(tt.desc, func(t *testing.T) {
			dplane := &fakeSwitchDataplane{
				ctx: fwdcontext.New("foo", "foo"),
			}
			if err := dplane.ctx.Objects.Insert(&fwdobject.Base{}, &fwdpb.ObjectId{Id: "10"}); err != nil {
		t.Fatalf("Objects.Insert failed: %v", err)
	}
			c, _, stopFn := newTestRouterInterface(t, dplane)
			defer stopFn()
			_, gotErr := c.CreateRouterInterface(context.TODO(), tt.req)
			if diff := errdiff.Check(gotErr, tt.wantErr); diff != "" {
				t.Fatalf("CreateRouterInterface() unexpected err: %s", diff)
			}
			if gotErr != nil {
				return
			}
			if d := cmp.Diff(dplane.gotEntryAddReqs[0], tt.wantReq, protocmp.Transform()); d != "" {
				t.Errorf("CreateRouterInterface() failed: diff(-got,+want)\n:%s", d)
			}
		})
	}
}

func TestRemoveRouterInterface(t *testing.T) {
	tests := []struct {
		desc    string
		req     *saipb.RemoveRouterInterfaceRequest
		wantReq *fwdpb.TableEntryRemoveRequest
		wantErr string
	}{{
		desc:    "unknown type",
		req:     &saipb.RemoveRouterInterfaceRequest{},
		wantErr: "attribute not set",
	}, {
		desc: "success port - port",
		req: &saipb.RemoveRouterInterfaceRequest{
			Oid: 10,
		},
		wantReq: &fwdpb.TableEntryRemoveRequest{
			ContextId: &fwdpb.ContextId{Id: "foo"},
			TableId:   &fwdpb.TableId{ObjectId: &fwdpb.ObjectId{Id: inputIfaceTable}},
			Entries: []*fwdpb.EntryDesc{{
				Entry: &fwdpb.EntryDesc_Exact{
					Exact: &fwdpb.ExactEntryDesc{
						Fields: []*fwdpb.PacketFieldBytes{{
							FieldId: &fwdpb.PacketFieldId{Field: &fwdpb.PacketField{
								FieldNum: fwdpb.PacketFieldNum_PACKET_FIELD_NUM_PACKET_PORT_INPUT,
							}},
							Bytes: []byte{0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0x05},
						}, {
							FieldId: &fwdpb.PacketFieldId{Field: &fwdpb.PacketField{
								FieldNum: fwdpb.PacketFieldNum_PACKET_FIELD_NUM_VLAN_TAG,
							}},
							Bytes: binary.BigEndian.AppendUint16(nil, 0),
						}},
					},
				},
			}},
		},
	}, {
		desc: "success port - subport",
		req: &saipb.RemoveRouterInterfaceRequest{
			Oid: 11,
		},
		wantReq: &fwdpb.TableEntryRemoveRequest{
			ContextId: &fwdpb.ContextId{Id: "foo"},
			TableId:   &fwdpb.TableId{ObjectId: &fwdpb.ObjectId{Id: inputIfaceTable}},
			Entries: []*fwdpb.EntryDesc{{
				Entry: &fwdpb.EntryDesc_Exact{
					Exact: &fwdpb.ExactEntryDesc{
						Fields: []*fwdpb.PacketFieldBytes{{
							FieldId: &fwdpb.PacketFieldId{Field: &fwdpb.PacketField{
								FieldNum: fwdpb.PacketFieldNum_PACKET_FIELD_NUM_PACKET_PORT_INPUT,
							}},
							Bytes: []byte{0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0x05},
						}, {
							FieldId: &fwdpb.PacketFieldId{Field: &fwdpb.PacketField{
								FieldNum: fwdpb.PacketFieldNum_PACKET_FIELD_NUM_VLAN_TAG,
							}},
							Bytes: binary.BigEndian.AppendUint16(nil, 100),
						}},
					},
				},
			}},
		},
	}}
	for _, tt := range tests {
		t.Run(tt.desc, func(t *testing.T) {
			dplane := &fakeSwitchDataplane{
				ctx: fwdcontext.New("foo", "foo"),
			}
			c, mgr, stopFn := newTestRouterInterface(t, dplane)
			mgr.StoreAttributes(10, &saipb.RouterInterfaceAttribute{
				Type:   saipb.RouterInterfaceType_ROUTER_INTERFACE_TYPE_PORT.Enum(),
				PortId: proto.Uint64(5),
			})
			mgr.StoreAttributes(11, &saipb.RouterInterfaceAttribute{
				Type:        saipb.RouterInterfaceType_ROUTER_INTERFACE_TYPE_SUB_PORT.Enum(),
				OuterVlanId: proto.Uint32(100),
				PortId:      proto.Uint64(5),
			})
			defer stopFn()
			_, gotErr := c.RemoveRouterInterface(context.TODO(), tt.req)
			if diff := errdiff.Check(gotErr, tt.wantErr); diff != "" {
				t.Fatalf("CreateRouterInterface() unexpected err: %s", diff)
			}
			if gotErr != nil {
				return
			}
			if d := cmp.Diff(dplane.gotEntryRemoveReqs[0], tt.wantReq, protocmp.Transform()); d != "" {
				t.Errorf("CreateRouterInterface() failed: diff(-got,+want)\n:%s", d)
			}
		})
	}
}

func TestCreateHash(t *testing.T) {
	tests := []struct {
		desc    string
		req     *saipb.CreateHashRequest
		wantErr string
	}{{
		desc: "unknown type",
		req: &saipb.CreateHashRequest{
			NativeHashFieldList: []saipb.NativeHashField{saipb.NativeHashField_NATIVE_HASH_FIELD_UNSPECIFIED},
		},
		wantErr: "InvalidArgument",
	}, {
		desc: "success",
		req: &saipb.CreateHashRequest{
			NativeHashFieldList: []saipb.NativeHashField{
				saipb.NativeHashField_NATIVE_HASH_FIELD_SRC_IP,
				saipb.NativeHashField_NATIVE_HASH_FIELD_DST_IP,
				saipb.NativeHashField_NATIVE_HASH_FIELD_L4_SRC_PORT,
				saipb.NativeHashField_NATIVE_HASH_FIELD_L4_DST_PORT,
				saipb.NativeHashField_NATIVE_HASH_FIELD_IPV6_FLOW_LABEL,
			},
		},
	}}
	for _, tt := range tests {
		t.Run(tt.desc, func(t *testing.T) {
			dplane := &fakeSwitchDataplane{}
			c, _, stopFn := newTestHash(t, dplane)
			defer stopFn()
			_, gotErr := c.CreateHash(context.TODO(), tt.req)
			if diff := errdiff.Check(gotErr, tt.wantErr); diff != "" {
				t.Fatalf("CreateHash() unexpected err: %s", diff)
			}
			if gotErr != nil {
				return
			}
		})
	}
}

func newTestNeighbor(t testing.TB, api switchDataplaneAPI) (saipb.NeighborClient, *attrmgr.AttrMgr, func()) {
	conn, mgr, stopFn := newTestServer(t, func(mgr *attrmgr.AttrMgr, srv *grpc.Server) {
		newNeighbor(mgr, api, srv)
	})
	return saipb.NewNeighborClient(conn), mgr, stopFn
}

func newTestNextHopGroup(t testing.TB, api switchDataplaneAPI) (saipb.NextHopGroupClient, *attrmgr.AttrMgr, func()) {
	conn, mgr, stopFn := newTestServer(t, func(mgr *attrmgr.AttrMgr, srv *grpc.Server) {
		newNextHopGroup(mgr, api, srv)
	})
	return saipb.NewNextHopGroupClient(conn), mgr, stopFn
}

func newTestNextHop(t testing.TB, api switchDataplaneAPI) (saipb.NextHopClient, *attrmgr.AttrMgr, func()) {
	conn, mgr, stopFn := newTestServer(t, func(mgr *attrmgr.AttrMgr, srv *grpc.Server) {
		newNextHop(mgr, api, srv)
	})
	return saipb.NewNextHopClient(conn), mgr, stopFn
}

func newTestRoute(t testing.TB, api switchDataplaneAPI) (saipb.RouteClient, *attrmgr.AttrMgr, func()) {
	conn, mgr, stopFn := newTestServer(t, func(mgr *attrmgr.AttrMgr, srv *grpc.Server) {
		newRoute(mgr, api, srv)
	})
	return saipb.NewRouteClient(conn), mgr, stopFn
}

func newTestRouterInterface(t testing.TB, api switchDataplaneAPI) (saipb.RouterInterfaceClient, *attrmgr.AttrMgr, func()) {
	conn, mgr, stopFn := newTestServer(t, func(mgr *attrmgr.AttrMgr, srv *grpc.Server) {
		newRouterInterface(mgr, api, srv, nil, nil)
	})
	return saipb.NewRouterInterfaceClient(conn), mgr, stopFn
}

func newTestHash(t testing.TB, api switchDataplaneAPI) (saipb.HashClient, *attrmgr.AttrMgr, func()) {
	conn, mgr, stopFn := newTestServer(t, func(mgr *attrmgr.AttrMgr, srv *grpc.Server) {
		newHash(mgr, api, srv)
	})
	return saipb.NewHashClient(conn), mgr, stopFn
}

func TestLoopbackRouterInterfaceAndMyMacRefCount(t *testing.T) {
	dplane := &fakeSwitchDataplane{
		ctx: fwdcontext.New("foo", "foo"),
	}
	if err := dplane.ctx.Objects.Insert(&fwdobject.Base{}, &fwdpb.ObjectId{Id: "10"}); err != nil {
		t.Fatalf("Objects.Insert failed: %v", err)
	}

	var swCli saipb.SwitchClient
	var vrCli saipb.VirtualRouterClient
	var riCli saipb.RouterInterfaceClient
	conn, mgr, stopFn := newTestServer(t, func(mgr *attrmgr.AttrMgr, srv *grpc.Server) {
		sw, err := newSwitch(mgr, dplane, srv, &dplaneopts.Options{})
		if err != nil {
			t.Fatalf("newSwitch failed: %v", err)
		}
		_ = sw
	})
	defer stopFn()
	swCli = saipb.NewSwitchClient(conn)
	vrCli = saipb.NewVirtualRouterClient(conn)
	riCli = saipb.NewRouterInterfaceClient(conn)

	ctx := context.Background()
	macA := []byte{0x02, 0x00, 0x11, 0x22, 0x33, 0x44}
	macB := []byte{0x02, 0x00, 0x55, 0x66, 0x77, 0x88}

	swResp, err := swCli.CreateSwitch(ctx, &saipb.CreateSwitchRequest{SrcMacAddress: macA})
	if err != nil {
		t.Fatalf("CreateSwitch failed: %v", err)
	}
	countMyMacAdds := func(mac []byte) int {
		cnt := 0
		for _, r := range dplane.gotEntryAddReqs {
			if r.GetTableId().GetObjectId().GetId() == MyMacTable {
				fields := r.GetEntryDesc().GetFlow().GetFields()
				if len(fields) > 0 && cmp.Equal(fields[0].GetBytes(), mac) {
					cnt++
				}
			}
		}
		return cnt
	}
	countMyMacRemoves := func(mac []byte) int {
		cnt := 0
		for _, r := range dplane.gotEntryRemoveReqs {
			if r.GetTableId().GetObjectId().GetId() == MyMacTable {
				fields := r.GetEntryDesc().GetFlow().GetFields()
				if len(fields) > 0 && cmp.Equal(fields[0].GetBytes(), mac) {
					cnt++
				}
			}
		}
		return cnt
	}

	if got := countMyMacAdds(macA); got != 1 {
		t.Fatalf("after CreateSwitch(macA): got %d MyMacTable adds, want 1", got)
	}

	// Create VR with same macA -> ref count 2, no second TableEntryAdd.
	vrResp, err := vrCli.CreateVirtualRouter(ctx, &saipb.CreateVirtualRouterRequest{
		Switch:        swResp.Oid,
		SrcMacAddress: macA,
	})
	if err != nil {
		t.Fatalf("CreateVirtualRouter failed: %v", err)
	}
	if got := countMyMacAdds(macA); got != 1 {
		t.Fatalf("after CreateVirtualRouter(macA): got %d MyMacTable adds, want 1", got)
	}

	// Create loopback RIF with same macA -> ref count 3, no ObjectNID call.
	nidBefore := len(dplane.gotObjectNIDReqs)
	loResp, err := riCli.CreateRouterInterface(ctx, &saipb.CreateRouterInterfaceRequest{
		Switch:          swResp.Oid,
		VirtualRouterId: proto.Uint64(vrResp.Oid),
		Type:            saipb.RouterInterfaceType_ROUTER_INTERFACE_TYPE_LOOPBACK.Enum(),
		SrcMacAddress:   macA,
	})
	if err != nil {
		t.Fatalf("CreateRouterInterface(LOOPBACK) failed: %v", err)
	}
	if got := len(dplane.gotObjectNIDReqs); got != nidBefore {
		t.Fatalf("CreateRouterInterface(LOOPBACK) made unexpected ObjectNID calls: %d", got-nidBefore)
	}

	// Create port RIF with macA -> ref count 4.
	portRifResp, err := riCli.CreateRouterInterface(ctx, &saipb.CreateRouterInterfaceRequest{
		Switch:          swResp.Oid,
		VirtualRouterId: proto.Uint64(vrResp.Oid),
		Type:            saipb.RouterInterfaceType_ROUTER_INTERFACE_TYPE_PORT.Enum(),
		PortId:          proto.Uint64(10),
		SrcMacAddress:   macA,
	})
	if err != nil {
		t.Fatalf("CreateRouterInterface(PORT) failed: %v", err)
	}

	// SetRouterInterfaceAttribute on port RIF from macA -> macB:
	// macA still has refs (3), so not removed; macB transitions 0->1 -> added!
	if _, err := riCli.SetRouterInterfaceAttribute(ctx, &saipb.SetRouterInterfaceAttributeRequest{
		Oid:           portRifResp.Oid,
		SrcMacAddress: macB,
	}); err != nil {
		t.Fatalf("SetRouterInterfaceAttribute failed: %v", err)
	}
	if got := countMyMacAdds(macB); got != 1 {
		t.Fatalf("after SetRouterInterfaceAttribute(macB): got %d adds for macB, want 1", got)
	}
	if got := countMyMacRemoves(macA); got != 0 {
		t.Fatalf("after SetRouterInterfaceAttribute(macB): macA prematurely removed (%d)", got)
	}
	// Verify SRCMACTable updated for port RIF.
	var lastSrcMac []byte
	for _, r := range dplane.gotEntryAddReqs {
		if r.GetTableId().GetObjectId().GetId() == SRCMACTable {
			lastSrcMac = r.GetEntries()[0].GetActions()[0].GetUpdate().GetValue()
		}
	}
	if !cmp.Equal(lastSrcMac, macB) {
		t.Fatalf("SRCMACTable not updated to macB: got %x, want %x", lastSrcMac, macB)
	}
	// Verify persisted attribute in mgr.
	riAttr := &saipb.RouterInterfaceAttribute{}
	if err := mgr.PopulateAllAttributes(fmt.Sprint(portRifResp.Oid), riAttr); err != nil {
		t.Fatal(err)
	}
	if !cmp.Equal(riAttr.GetSrcMacAddress(), macB) {
		t.Fatalf("persisted RIF SrcMacAddress = %x, want %x", riAttr.GetSrcMacAddress(), macB)
	}

	// Remove port RIF -> macB transitions 1->0 -> removed!
	if _, err := riCli.RemoveRouterInterface(ctx, &saipb.RemoveRouterInterfaceRequest{Oid: portRifResp.Oid}); err != nil {
		t.Fatalf("RemoveRouterInterface(PORT) failed: %v", err)
	}
	if got := countMyMacRemoves(macB); got != 1 {
		t.Fatalf("after RemoveRouterInterface(PORT): got %d removes for macB, want 1", got)
	}

	// Remove loopback RIF -> no ObjectNID call on PortId=0, ref count 3->2, macA NOT removed.
	nidBefore = len(dplane.gotObjectNIDReqs)
	if _, err := riCli.RemoveRouterInterface(ctx, &saipb.RemoveRouterInterfaceRequest{Oid: loResp.Oid}); err != nil {
		t.Fatalf("RemoveRouterInterface(LOOPBACK) failed: %v", err)
	}
	if got := len(dplane.gotObjectNIDReqs); got != nidBefore {
		t.Fatalf("RemoveRouterInterface(LOOPBACK) made unexpected ObjectNID calls")
	}
	if got := countMyMacRemoves(macA); got != 0 {
		t.Fatalf("macA prematurely removed after loopback RIF removal")
	}

	// SetSwitchAttribute to macB and RemoveVirtualRouter -> macA transitions 2->1->0 -> removed!
	if _, err := swCli.SetSwitchAttribute(ctx, &saipb.SetSwitchAttributeRequest{
		Oid:           swResp.Oid,
		SrcMacAddress: macB,
	}); err != nil {
		t.Fatalf("SetSwitchAttribute failed: %v", err)
	}
	if got := countMyMacRemoves(macA); got != 0 {
		t.Fatalf("macA prematurely removed while VR still holds it")
	}
	if _, err := vrCli.RemoveVirtualRouter(ctx, &saipb.RemoveVirtualRouterRequest{Oid: vrResp.Oid}); err != nil {
		t.Fatalf("RemoveVirtualRouter failed: %v", err)
	}
	if got := countMyMacRemoves(macA); got != 1 {
		t.Fatalf("after RemoveVirtualRouter: got %d removes for macA, want 1", got)
	}

	// I-2: Set*Attribute on removed/missing OIDs must return NotFound and NOT leak MyMac refs.
	addsBefore := len(dplane.gotEntryAddReqs)
	if _, err := riCli.SetRouterInterfaceAttribute(ctx, &saipb.SetRouterInterfaceAttributeRequest{
		Oid:           loResp.Oid,
		SrcMacAddress: []byte{0x02, 0x00, 0x00, 0x00, 0x00, 0x99},
	}); errdiff.Check(err, "NotFound") != "" {
		t.Fatalf("SetRouterInterfaceAttribute(removed) got err %v, want NotFound", err)
	}
	if _, err := vrCli.SetVirtualRouterAttribute(ctx, &saipb.SetVirtualRouterAttributeRequest{
		Oid:           vrResp.Oid,
		SrcMacAddress: []byte{0x02, 0x00, 0x00, 0x00, 0x00, 0x99},
	}); errdiff.Check(err, "NotFound") != "" {
		t.Fatalf("SetVirtualRouterAttribute(removed) got err %v, want NotFound", err)
	}
	if _, err := swCli.SetSwitchAttribute(ctx, &saipb.SetSwitchAttributeRequest{
		Oid:           99999,
		SrcMacAddress: []byte{0x02, 0x00, 0x00, 0x00, 0x00, 0x99},
	}); errdiff.Check(err, "NotFound") != "" {
		t.Fatalf("SetSwitchAttribute(missing) got err %v, want NotFound", err)
	}
	if len(dplane.gotEntryAddReqs) != addsBefore {
		t.Fatalf("dead OID Set*Attribute mutated dataplane entries: got %d adds, want 0", len(dplane.gotEntryAddReqs)-addsBefore)
	}

	// I-3: Failed RemoveRouterInterface must NOT release MyMac prematurely.
	if err := dplane.ctx.Objects.Insert(&fwdobject.Base{}, &fwdpb.ObjectId{Id: "11"}); err != nil {
		t.Fatalf("Objects.Insert(11) failed: %v", err)
	}
	macC := []byte{0x02, 0x00, 0x99, 0xaa, 0xbb, 0xcc}
	vrC, err := vrCli.CreateVirtualRouter(ctx, &saipb.CreateVirtualRouterRequest{Switch: swResp.Oid, SrcMacAddress: macC})
	if err != nil {
		t.Fatalf("CreateVirtualRouter(macC) failed: %v", err)
	}
	portRif, err := riCli.CreateRouterInterface(ctx, &saipb.CreateRouterInterfaceRequest{
		Switch:          swResp.Oid,
		Type:            saipb.RouterInterfaceType_ROUTER_INTERFACE_TYPE_PORT.Enum(),
		PortId:          proto.Uint64(11),
		VirtualRouterId: proto.Uint64(vrC.Oid),
		SrcMacAddress:   macC,
	})
	if err != nil {
		t.Fatalf("CreateRouterInterface(port) failed: %v", err)
	}
	// Simulate ObjectNID failure on RemoveRouterInterface: macC must NOT be released prematurely.
	dplane.objectNIDErr = fmt.Errorf("injected ObjectNID error")
	removesBefore := countMyMacRemoves(macC)
	if _, err := riCli.RemoveRouterInterface(ctx, &saipb.RemoveRouterInterfaceRequest{Oid: portRif.Oid}); err == nil {
		t.Fatalf("expected RemoveRouterInterface to fail on injected ObjectNID error")
	}
	if got := countMyMacRemoves(macC); got != removesBefore {
		t.Fatalf("failed RemoveRouterInterface released macC prematurely: got %d, want %d", got, removesBefore)
	}
	// Clear error and retry RemoveRouterInterface: macC must still be held by vrC until vrC is removed.
	dplane.objectNIDErr = nil
	if _, err := riCli.RemoveRouterInterface(ctx, &saipb.RemoveRouterInterfaceRequest{Oid: portRif.Oid}); err != nil {
		t.Fatalf("retry RemoveRouterInterface failed: %v", err)
	}
	if got := countMyMacRemoves(macC); got != removesBefore {
		t.Fatalf("macC still held by vrC, expected 0 new removes, got %d", got-removesBefore)
	}
	if _, err := vrCli.RemoveVirtualRouter(ctx, &saipb.RemoveVirtualRouterRequest{Oid: vrC.Oid}); err != nil {
		t.Fatalf("RemoveVirtualRouter(vrC) failed: %v", err)
	}
	if got := countMyMacRemoves(macC); got != removesBefore+1 {
		t.Fatalf("expected macC final release after vrC removed, got %d removes", got)
	}
}

func TestVlanRouterInterface(t *testing.T) {
	dplane := &fakeSwitchDataplane{
		ctx: fwdcontext.New("foo", "foo"),
	}
	conn, mgr, stopFn := newTestServer(t, func(mgr *attrmgr.AttrMgr, srv *grpc.Server) {
		if _, err := newSwitch(mgr, dplane, srv, &dplaneopts.Options{}); err != nil {
			t.Fatalf("newSwitch failed: %v", err)
		}
	})
	defer stopFn()
	vlanCli := saipb.NewVlanClient(conn)
	brCli := saipb.NewBridgeClient(conn)
	riCli := saipb.NewRouterInterfaceClient(conn)

	ctx := context.Background()
	mgr.StoreAttributes(1, &saipb.SwitchAttribute{DefaultStpInstId: proto.Uint64(99)})

	bp1, err := brCli.CreateBridgePort(ctx, &saipb.CreateBridgePortRequest{PortId: proto.Uint64(11)})
	if err != nil {
		t.Fatal(err)
	}
	bp2, err := brCli.CreateBridgePort(ctx, &saipb.CreateBridgePortRequest{PortId: proto.Uint64(12)})
	if err != nil {
		t.Fatal(err)
	}

	vlanResp, err := vlanCli.CreateVlan(ctx, &saipb.CreateVlanRequest{Switch: 1, VlanId: proto.Uint32(100)})
	if err != nil {
		t.Fatal(err)
	}

	// Case 1: CreateVlanMember (untagged) BEFORE CreateRouterInterface(VLAN).
	if _, err := vlanCli.CreateVlanMember(ctx, &saipb.CreateVlanMemberRequest{
		Switch:          1,
		VlanId:          proto.Uint64(vlanResp.Oid),
		BridgePortId:    proto.Uint64(bp1.Oid),
		VlanTaggingMode: saipb.VlanTaggingMode_VLAN_TAGGING_MODE_UNTAGGED.Enum(),
	}); err != nil {
		t.Fatal(err)
	}

	smac := []byte{0x02, 0x00, 0xaa, 0xbb, 0xcc, 0x01}
	rifResp, err := riCli.CreateRouterInterface(ctx, &saipb.CreateRouterInterfaceRequest{
		Switch:          1,
		VirtualRouterId: proto.Uint64(5),
		Type:            saipb.RouterInterfaceType_ROUTER_INTERFACE_TYPE_VLAN.Enum(),
		VlanId:          proto.Uint64(vlanResp.Oid),
		SrcMacAddress:   smac,
	})
	if err != nil {
		t.Fatalf("CreateRouterInterface(VLAN) failed: %v", err)
	}

	// Case 2: CreateVlanMember (tagged) AFTER CreateRouterInterface(VLAN).
	m2Resp, err := vlanCli.CreateVlanMember(ctx, &saipb.CreateVlanMemberRequest{
		Switch:          1,
		VlanId:          proto.Uint64(vlanResp.Oid),
		BridgePortId:    proto.Uint64(bp2.Oid),
		VlanTaggingMode: saipb.VlanTaggingMode_VLAN_TAGGING_MODE_TAGGED.Enum(),
	})
	if err != nil {
		t.Fatal(err)
	}

	// Verify inputIfaceTable received entries for port 11 (tag 0) and port 12 (tag 100).
	var gotPort11Tag0, gotPort12Tag100 bool
	for _, r := range dplane.gotEntryAddReqs {
		if r.GetTableId().GetObjectId().GetId() == inputIfaceTable {
			fields := r.GetEntries()[0].GetEntryDesc().GetExact().GetFields()
			portNID := binary.BigEndian.Uint64(fields[0].GetBytes())
			vlanTag := binary.BigEndian.Uint16(fields[1].GetBytes())
			if portNID == 11 && vlanTag == 0 {
				gotPort11Tag0 = true
			}
			if portNID == 12 && vlanTag == 100 {
				gotPort12Tag100 = true
			}
		}
	}
	if !gotPort11Tag0 || !gotPort12Tag100 {
		t.Fatalf("missing VLAN RIF table entries: port11Tag0=%v port12Tag100=%v", gotPort11Tag0, gotPort12Tag100)
	}

	// I-7: Trunk port bp2 can belong to multiple TAGGED VLANs simultaneously.
	vlan200Resp, err := vlanCli.CreateVlan(ctx, &saipb.CreateVlanRequest{Switch: 1, VlanId: proto.Uint32(200)})
	if err != nil {
		t.Fatal(err)
	}
	m2Vlan200Resp, err := vlanCli.CreateVlanMember(ctx, &saipb.CreateVlanMemberRequest{
		Switch:          1,
		VlanId:          proto.Uint64(vlan200Resp.Oid),
		BridgePortId:    proto.Uint64(bp2.Oid),
		VlanTaggingMode: saipb.VlanTaggingMode_VLAN_TAGGING_MODE_TAGGED.Enum(),
	})
	if err != nil {
		t.Fatalf("CreateVlanMember(tagged bp2 on vlan 200) failed: %v", err)
	}
	v100Attr := &saipb.VlanAttribute{}
	if err := mgr.PopulateAllAttributes(fmt.Sprint(vlanResp.Oid), v100Attr); err != nil {
		t.Fatal(err)
	}
	if len(v100Attr.GetMemberList()) != 2 {
		t.Fatalf("VLAN 100 lost member when bp2 added as TAGGED to VLAN 200: got %v", v100Attr.GetMemberList())
	}
	if _, err := vlanCli.RemoveVlanMember(ctx, &saipb.RemoveVlanMemberRequest{Oid: m2Vlan200Resp.Oid}); err != nil {
		t.Fatalf("RemoveVlanMember(m2Vlan200) failed: %v", err)
	}

	// Remove tagged member, then remove VLAN RIF and check clean teardown.
	if _, err := vlanCli.RemoveVlanMember(ctx, &saipb.RemoveVlanMemberRequest{Oid: m2Resp.Oid}); err != nil {
		t.Fatalf("RemoveVlanMember failed: %v", err)
	}
	if _, err := riCli.RemoveRouterInterface(ctx, &saipb.RemoveRouterInterfaceRequest{Oid: rifResp.Oid}); err != nil {
		t.Fatalf("RemoveRouterInterface(VLAN) failed: %v", err)
	}
	removedTables := map[string]bool{}
	for _, r := range dplane.gotEntryRemoveReqs {
		removedTables[r.GetTableId().GetObjectId().GetId()] = true
	}
	for _, tbl := range []string{inputIfaceTable, outputIfaceTable, IngressVRFTable, SRCMACTable, MyMacTable} {
		if !removedTables[tbl] {
			t.Errorf("expected removal in table %s", tbl)
		}
	}
}

func TestSetVirtualRouterAttributeDefaultAndAttrless(t *testing.T) {
	ctx := context.Background()
	rmgr := attrmgr.New()
	grpcSrv := grpc.NewServer(grpc.UnaryInterceptor(rmgr.Interceptor))
	if _, err := New(ctx, rmgr, grpcSrv, &dplaneopts.Options{}); err != nil {
		t.Fatalf("saiserver.New() failed: %v", err)
	}
	lis, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	go func() { _ = grpcSrv.Serve(lis) }()
	t.Cleanup(grpcSrv.Stop)

	conn, err := grpc.NewClient(lis.Addr().String(), grpc.WithTransportCredentials(insecure.NewCredentials()))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = conn.Close() })

	swCli := saipb.NewSwitchClient(conn)
	vrCli := saipb.NewVirtualRouterClient(conn)
	swResp, err := swCli.CreateSwitch(ctx, &saipb.CreateSwitchRequest{InitSwitch: proto.Bool(true)})
	if err != nil {
		t.Fatal(err)
	}
	swAttr, err := swCli.GetSwitchAttribute(ctx, &saipb.GetSwitchAttributeRequest{
		Oid:      swResp.Oid,
		AttrType: []saipb.SwitchAttr{saipb.SwitchAttr_SWITCH_ATTR_DEFAULT_VIRTUAL_ROUTER_ID},
	})
	if err != nil {
		t.Fatal(err)
	}
	defaultVR := swAttr.GetAttr().GetDefaultVirtualRouterId()

	// Default VR is created without attribute fields; SetVirtualRouterAttribute must succeed.
	if _, err := vrCli.SetVirtualRouterAttribute(ctx, &saipb.SetVirtualRouterAttributeRequest{
		Oid:           defaultVR,
		SrcMacAddress: []byte{0x02, 0xaa, 0xbb, 0xcc, 0xdd, 0x01},
	}); err != nil {
		t.Fatalf("SetVirtualRouterAttribute(defaultVR) failed: %v", err)
	}

	// Attr-less user VR must also accept SetVirtualRouterAttribute, and return NotFound after removal.
	attrlessVR1, err := vrCli.CreateVirtualRouter(ctx, &saipb.CreateVirtualRouterRequest{Switch: swResp.Oid})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := vrCli.SetVirtualRouterAttribute(ctx, &saipb.SetVirtualRouterAttributeRequest{
		Oid:           attrlessVR1.Oid,
		SrcMacAddress: []byte{0x02, 0xaa, 0xbb, 0xcc, 0xdd, 0x02},
	}); err != nil {
		t.Fatalf("SetVirtualRouterAttribute(attrlessVR1) failed: %v", err)
	}
	if _, err := vrCli.RemoveVirtualRouter(ctx, &saipb.RemoveVirtualRouterRequest{Oid: attrlessVR1.Oid}); err != nil {
		t.Fatal(err)
	}
	if _, err := vrCli.SetVirtualRouterAttribute(ctx, &saipb.SetVirtualRouterAttributeRequest{
		Oid:           attrlessVR1.Oid,
		SrcMacAddress: []byte{0x02, 0xaa, 0xbb, 0xcc, 0xdd, 0x03},
	}); errdiff.Check(err, "NotFound") != "" {
		t.Fatalf("SetVirtualRouterAttribute(removed VR1) got %v, want NotFound", err)
	}

	// Removing an attr-less VR that never had attributes stored must also delete its idToType so Set returns NotFound.
	attrlessVR2, err := vrCli.CreateVirtualRouter(ctx, &saipb.CreateVirtualRouterRequest{Switch: swResp.Oid})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := vrCli.RemoveVirtualRouter(ctx, &saipb.RemoveVirtualRouterRequest{Oid: attrlessVR2.Oid}); err != nil {
		t.Fatal(err)
	}
	if _, err := vrCli.SetVirtualRouterAttribute(ctx, &saipb.SetVirtualRouterAttributeRequest{
		Oid:           attrlessVR2.Oid,
		SrcMacAddress: []byte{0x02, 0xaa, 0xbb, 0xcc, 0xdd, 0x04},
	}); errdiff.Check(err, "NotFound") != "" {
		t.Fatalf("SetVirtualRouterAttribute(removed attrless VR2) got %v, want NotFound", err)
	}
}

func TestRouteGleanAndTrapActions(t *testing.T) {
	ctx := context.Background()

	t.Run("direct-RIF glean actions and explicit TRAP", func(t *testing.T) {
		tests := []struct {
			desc         string
			rifMiss      *saipb.PacketAction
			req          *saipb.CreateRouteEntryRequest
			wantTable    string
			wantActions  []*fwdpb.ActionDesc
		}{{
			desc: "IPv4 direct-RIF default (unset) neighbor miss -> TRAP",
			req: &saipb.CreateRouteEntryRequest{
				Entry: &saipb.RouteEntry{
					SwitchId: 1,
					VrId:     7,
					Destination: &saipb.IpPrefix{
						Addr: []byte{192, 0, 2, 0},
						Mask: []byte{255, 255, 255, 0},
					},
				},
				PacketAction: saipb.PacketAction_PACKET_ACTION_FORWARD.Enum(),
				NextHopId:    proto.Uint64(20),
			},
			wantTable:   FIBV4Table,
			wantActions: []*fwdpb.ActionDesc{computePacketAction(saipb.PacketAction_PACKET_ACTION_TRAP)},
		}, {
			desc: "IPv6 direct-RIF default (unset) neighbor miss -> TRAP",
			req: &saipb.CreateRouteEntryRequest{
				Entry: &saipb.RouteEntry{
					SwitchId: 1,
					VrId:     7,
					Destination: &saipb.IpPrefix{
						Addr: net.ParseIP("2001:db8:2::").To16(),
						Mask: net.CIDRMask(64, 128),
					},
				},
				PacketAction: saipb.PacketAction_PACKET_ACTION_FORWARD.Enum(),
				NextHopId:    proto.Uint64(20),
			},
			wantTable:   FIBV6Table,
			wantActions: []*fwdpb.ActionDesc{computePacketAction(saipb.PacketAction_PACKET_ACTION_TRAP)},
		}, {
			desc:    "direct-RIF neighbor miss DROP",
			rifMiss: saipb.PacketAction_PACKET_ACTION_DROP.Enum(),
			req: &saipb.CreateRouteEntryRequest{
				Entry: &saipb.RouteEntry{
					SwitchId: 1,
					VrId:     7,
					Destination: &saipb.IpPrefix{
						Addr: []byte{192, 0, 2, 0},
						Mask: []byte{255, 255, 255, 0},
					},
				},
				PacketAction: saipb.PacketAction_PACKET_ACTION_FORWARD.Enum(),
				NextHopId:    proto.Uint64(20),
			},
			wantTable:   FIBV4Table,
			wantActions: []*fwdpb.ActionDesc{computePacketAction(saipb.PacketAction_PACKET_ACTION_DROP)},
		}, {
			desc:    "direct-RIF neighbor miss DENY",
			rifMiss: saipb.PacketAction_PACKET_ACTION_DENY.Enum(),
			req: &saipb.CreateRouteEntryRequest{
				Entry: &saipb.RouteEntry{
					SwitchId: 1,
					VrId:     7,
					Destination: &saipb.IpPrefix{
						Addr: []byte{192, 0, 2, 0},
						Mask: []byte{255, 255, 255, 0},
					},
				},
				PacketAction: saipb.PacketAction_PACKET_ACTION_FORWARD.Enum(),
				NextHopId:    proto.Uint64(20),
			},
			wantTable:   FIBV4Table,
			wantActions: []*fwdpb.ActionDesc{computePacketAction(saipb.PacketAction_PACKET_ACTION_DENY)},
		}, {
			desc:    "direct-RIF neighbor miss FORWARD",
			rifMiss: saipb.PacketAction_PACKET_ACTION_FORWARD.Enum(),
			req: &saipb.CreateRouteEntryRequest{
				Entry: &saipb.RouteEntry{
					SwitchId: 1,
					VrId:     7,
					Destination: &saipb.IpPrefix{
						Addr: []byte{192, 0, 2, 0},
						Mask: []byte{255, 255, 255, 0},
					},
				},
				PacketAction: saipb.PacketAction_PACKET_ACTION_FORWARD.Enum(),
				NextHopId:    proto.Uint64(20),
			},
			wantTable: FIBV4Table,
			wantActions: []*fwdpb.ActionDesc{
				computePacketAction(saipb.PacketAction_PACKET_ACTION_FORWARD),
				fwdconfig.Action(fwdconfig.UpdateAction(fwdpb.UpdateType_UPDATE_TYPE_COPY, fwdpb.PacketFieldNum_PACKET_FIELD_NUM_NEXT_HOP_IP).WithFieldSrc(fwdpb.PacketFieldNum_PACKET_FIELD_NUM_IP_ADDR_DST)).Build(),
				fwdconfig.Action(fwdconfig.UpdateAction(fwdpb.UpdateType_UPDATE_TYPE_SET, fwdpb.PacketFieldNum_PACKET_FIELD_NUM_OUTPUT_IFACE).WithUint64Value(20)).Build(),
			},
		}, {
			desc: "explicit TRAP on 0.0.0.0/0 does not attach LPM4_MISS_COUNTER",
			req: &saipb.CreateRouteEntryRequest{
				Entry: &saipb.RouteEntry{
					SwitchId: 1,
					VrId:     0,
					Destination: &saipb.IpPrefix{
						Addr: []byte{0, 0, 0, 0},
						Mask: []byte{0, 0, 0, 0},
					},
				},
				PacketAction: saipb.PacketAction_PACKET_ACTION_TRAP.Enum(),
			},
			wantTable:   FIBV4Table,
			wantActions: []*fwdpb.ActionDesc{computePacketAction(saipb.PacketAction_PACKET_ACTION_TRAP)},
		}, {
			desc: "explicit TRAP on ::/0 does not attach LPM6_MISS_COUNTER",
			req: &saipb.CreateRouteEntryRequest{
				Entry: &saipb.RouteEntry{
					SwitchId: 1,
					VrId:     0,
					Destination: &saipb.IpPrefix{
						Addr: net.IPv6zero.To16(),
						Mask: make([]byte, 16),
					},
				},
				PacketAction: saipb.PacketAction_PACKET_ACTION_TRAP.Enum(),
			},
			wantTable:   FIBV6Table,
			wantActions: []*fwdpb.ActionDesc{computePacketAction(saipb.PacketAction_PACKET_ACTION_TRAP)},
		}, {
			desc: "route PACKET_ACTION_TRANSIT clears copy bit (BitCount=2)",
			req: &saipb.CreateRouteEntryRequest{
				Entry: &saipb.RouteEntry{
					SwitchId: 1,
					VrId:     7,
					Destination: &saipb.IpPrefix{
						Addr: []byte{192, 0, 2, 0},
						Mask: []byte{255, 255, 255, 0},
					},
				},
				PacketAction: saipb.PacketAction_PACKET_ACTION_TRANSIT.Enum(),
				NextHopId:    proto.Uint64(30),
			},
			wantTable: FIBV4Table,
			wantActions: []*fwdpb.ActionDesc{
				computePacketAction(saipb.PacketAction_PACKET_ACTION_TRANSIT),
				fwdconfig.Action(fwdconfig.UpdateAction(fwdpb.UpdateType_UPDATE_TYPE_SET, fwdpb.PacketFieldNum_PACKET_FIELD_NUM_NEXT_HOP_ID).WithUint64Value(30)).Build(),
				fwdconfig.Action(fwdconfig.LookupAction(NHTable)).Build(),
			},
		}, {
			desc: "route PACKET_ACTION_COPY maps to TRAP",
			req: &saipb.CreateRouteEntryRequest{
				Entry: &saipb.RouteEntry{
					SwitchId: 1,
					VrId:     7,
					Destination: &saipb.IpPrefix{
						Addr: []byte{192, 0, 2, 0},
						Mask: []byte{255, 255, 255, 0},
					},
				},
				PacketAction: saipb.PacketAction_PACKET_ACTION_COPY.Enum(),
			},
			wantTable:   FIBV4Table,
			wantActions: []*fwdpb.ActionDesc{computePacketAction(saipb.PacketAction_PACKET_ACTION_TRAP)},
		}, {
			desc: "route PACKET_ACTION_COPY_CANCEL maps to DENY",
			req: &saipb.CreateRouteEntryRequest{
				Entry: &saipb.RouteEntry{
					SwitchId: 1,
					VrId:     7,
					Destination: &saipb.IpPrefix{
						Addr: []byte{192, 0, 2, 0},
						Mask: []byte{255, 255, 255, 0},
					},
				},
				PacketAction: saipb.PacketAction_PACKET_ACTION_COPY_CANCEL.Enum(),
			},
			wantTable:   FIBV4Table,
			wantActions: []*fwdpb.ActionDesc{computePacketAction(saipb.PacketAction_PACKET_ACTION_DENY)},
		}, {
			desc:    "direct-RIF neighbor miss COPY_CANCEL maps to DENY",
			rifMiss: saipb.PacketAction_PACKET_ACTION_COPY_CANCEL.Enum(),
			req: &saipb.CreateRouteEntryRequest{
				Entry: &saipb.RouteEntry{
					SwitchId: 1,
					VrId:     7,
					Destination: &saipb.IpPrefix{
						Addr: []byte{192, 0, 2, 0},
						Mask: []byte{255, 255, 255, 0},
					},
				},
				PacketAction: saipb.PacketAction_PACKET_ACTION_FORWARD.Enum(),
				NextHopId:    proto.Uint64(20),
			},
			wantTable:   FIBV4Table,
			wantActions: []*fwdpb.ActionDesc{computePacketAction(saipb.PacketAction_PACKET_ACTION_DENY)},
		}}

		for _, tt := range tests {
			t.Run(tt.desc, func(t *testing.T) {
				dplane := &fakeSwitchDataplane{}
				c, mgr, stopFn := newTestRoute(t, dplane)
				defer stopFn()

				mgr.SetType("20", saipb.ObjectType_OBJECT_TYPE_ROUTER_INTERFACE)
				mgr.SetType("30", saipb.ObjectType_OBJECT_TYPE_NEXT_HOP)
				if tt.rifMiss != nil {
					mgr.StoreAttributes(20, &saipb.RouterInterfaceAttribute{
						NeighborMissPacketAction: tt.rifMiss,
					})
				}

				if _, err := c.CreateRouteEntry(ctx, tt.req); err != nil {
					t.Fatalf("CreateRouteEntry() unexpected err: %v", err)
				}
				if len(dplane.gotEntryAddReqs) != 1 {
					t.Fatalf("got %d TableEntryAdd requests, want 1", len(dplane.gotEntryAddReqs))
				}
				got := dplane.gotEntryAddReqs[0]
				if got.GetTableId().GetObjectId().GetId() != tt.wantTable {
					t.Fatalf("table = %s, want %s", got.GetTableId().GetObjectId().GetId(), tt.wantTable)
				}
				if d := cmp.Diff(got.GetEntries()[0].GetActions(), tt.wantActions, protocmp.Transform()); d != "" {
					t.Errorf("actions diff (-got,+want):\n%s", d)
				}
			})
		}
	})

	t.Run("SetRouteEntryAttribute switching to RIF glean TRAP and explicit TRAP", func(t *testing.T) {
		dplane := &fakeSwitchDataplane{}
		c, mgr, stopFn := newTestRoute(t, dplane)
		defer stopFn()

		mgr.SetType("20", saipb.ObjectType_OBJECT_TYPE_ROUTER_INTERFACE)
		entry := &saipb.RouteEntry{
			SwitchId: 1,
			VrId:     3,
			Destination: &saipb.IpPrefix{
				Addr: []byte{198, 51, 100, 0},
				Mask: []byte{255, 255, 255, 0},
			},
		}
		if _, err := c.CreateRouteEntry(ctx, &saipb.CreateRouteEntryRequest{
			Entry:        entry,
			PacketAction: saipb.PacketAction_PACKET_ACTION_DROP.Enum(),
		}); err != nil {
			t.Fatalf("CreateRouteEntry() failed: %v", err)
		}

		// Switch to RIF (glean TRAP): set NextHopId first, then PacketAction=FORWARD.
		if _, err := c.SetRouteEntryAttribute(ctx, &saipb.SetRouteEntryAttributeRequest{
			Entry:     entry,
			NextHopId: proto.Uint64(20),
		}); err != nil {
			t.Fatalf("SetRouteEntryAttribute(NextHopId=rif) failed: %v", err)
		}
		if _, err := c.SetRouteEntryAttribute(ctx, &saipb.SetRouteEntryAttributeRequest{
			Entry:        entry,
			PacketAction: saipb.PacketAction_PACKET_ACTION_FORWARD.Enum(),
		}); err != nil {
			t.Fatalf("SetRouteEntryAttribute(FORWARD) failed: %v", err)
		}
		last := dplane.gotEntryAddReqs[len(dplane.gotEntryAddReqs)-1]
		wantTrap := []*fwdpb.ActionDesc{computePacketAction(saipb.PacketAction_PACKET_ACTION_TRAP)}
		if d := cmp.Diff(last.GetEntries()[0].GetActions(), wantTrap, protocmp.Transform()); d != "" {
			t.Errorf("SetRouteEntryAttribute(RIF) actions diff (-got,+want):\n%s", d)
		}

		// Switch to explicit TRAP.
		if _, err := c.SetRouteEntryAttribute(ctx, &saipb.SetRouteEntryAttributeRequest{
			Entry:        entry,
			PacketAction: saipb.PacketAction_PACKET_ACTION_TRAP.Enum(),
		}); err != nil {
			t.Fatalf("SetRouteEntryAttribute(TRAP) failed: %v", err)
		}
		last = dplane.gotEntryAddReqs[len(dplane.gotEntryAddReqs)-1]
		if d := cmp.Diff(last.GetEntries()[0].GetActions(), wantTrap, protocmp.Transform()); d != "" {
			t.Errorf("SetRouteEntryAttribute(TRAP) actions diff (-got,+want):\n%s", d)
		}
	})
}

func TestNeighborHostRouteManagement(t *testing.T) {
	ctx := context.Background()
	dplane := &fakeSwitchDataplane{}
	c, mgr, stopFn := newTestNeighbor(t, dplane)
	defer stopFn()

	const (
		rif1 = uint64(10)
		rif2 = uint64(20)
		vrID = uint64(5)
	)
	mgr.SetType(fmt.Sprint(rif1), saipb.ObjectType_OBJECT_TYPE_ROUTER_INTERFACE)
	mgr.StoreAttributes(rif1, &saipb.RouterInterfaceAttribute{VirtualRouterId: proto.Uint64(vrID)})
	mgr.SetType(fmt.Sprint(rif2), saipb.ObjectType_OBJECT_TYPE_ROUTER_INTERFACE)
	mgr.StoreAttributes(rif2, &saipb.RouterInterfaceAttribute{VirtualRouterId: proto.Uint64(vrID)})

	mac1 := []byte{0x02, 0x00, 0x00, 0x00, 0x00, 0x11}
	mac2 := []byte{0x02, 0x00, 0x00, 0x00, 0x00, 0x22}

	checkHostAdd := func(req *fwdpb.TableEntryAddRequest, wantTable string, wantVR uint64, wantIP []byte, wantActions []*fwdpb.ActionDesc) {
		t.Helper()
		if req.GetTableId().GetObjectId().GetId() != wantTable {
			t.Fatalf("host add table = %s, want %s", req.GetTableId().GetObjectId().GetId(), wantTable)
		}
		wantEntry := fwdconfig.EntryDesc(fwdconfig.ExactEntry(
			fwdconfig.PacketFieldBytes(fwdpb.PacketFieldNum_PACKET_FIELD_NUM_PACKET_VRF).WithUint64(wantVR),
			fwdconfig.PacketFieldBytes(fwdpb.PacketFieldNum_PACKET_FIELD_NUM_IP_ADDR_DST).WithBytes(wantIP),
		)).Build()
		if d := cmp.Diff(req.GetEntries()[0].GetEntryDesc(), wantEntry, protocmp.Transform()); d != "" {
			t.Errorf("host add entry diff (-got,+want):\n%s", d)
		}
		if d := cmp.Diff(req.GetEntries()[0].GetActions(), wantActions, protocmp.Transform()); d != "" {
			t.Errorf("host add actions diff (-got,+want):\n%s", d)
		}
	}

	// 1. IPv4 neighbor installs NeighborTable + HostV4Table.
	v4IP := []byte{192, 0, 2, 10}
	v4Entry := &saipb.NeighborEntry{SwitchId: 1, RifId: rif1, IpAddress: v4IP}
	if _, err := c.CreateNeighborEntry(ctx, &saipb.CreateNeighborEntryRequest{
		Entry:         v4Entry,
		DstMacAddress: mac1,
	}); err != nil {
		t.Fatalf("CreateNeighborEntry(v4) failed: %v", err)
	}
	if len(dplane.gotEntryAddReqs) != 2 {
		t.Fatalf("v4 add count = %d, want 2", len(dplane.gotEntryAddReqs))
	}
	if got := dplane.gotEntryAddReqs[0].GetTableId().GetObjectId().GetId(); got != NeighborTable {
		t.Fatalf("first add table = %s, want %s", got, NeighborTable)
	}
	checkHostAdd(dplane.gotEntryAddReqs[1], HostV4Table, vrID, v4IP, []*fwdpb.ActionDesc{
		computePacketAction(saipb.PacketAction_PACKET_ACTION_FORWARD),
		fwdconfig.Action(fwdconfig.UpdateAction(fwdpb.UpdateType_UPDATE_TYPE_SET, fwdpb.PacketFieldNum_PACKET_FIELD_NUM_OUTPUT_IFACE).WithUint64Value(rif1)).Build(),
		fwdconfig.Action(fwdconfig.UpdateAction(fwdpb.UpdateType_UPDATE_TYPE_SET, fwdpb.PacketFieldNum_PACKET_FIELD_NUM_NEXT_HOP_IP).WithValue(v4IP)).Build(),
	})

	// 2. IPv6 global neighbor installs NeighborTable + HostV6Table.
	v6IP := net.ParseIP("2001:db8::10").To16()
	v6Entry := &saipb.NeighborEntry{SwitchId: 1, RifId: rif1, IpAddress: v6IP}
	addsBefore := len(dplane.gotEntryAddReqs)
	if _, err := c.CreateNeighborEntry(ctx, &saipb.CreateNeighborEntryRequest{
		Entry:         v6Entry,
		DstMacAddress: mac1,
	}); err != nil {
		t.Fatalf("CreateNeighborEntry(v6) failed: %v", err)
	}
	if len(dplane.gotEntryAddReqs)-addsBefore != 2 {
		t.Fatalf("v6 add count = %d, want 2", len(dplane.gotEntryAddReqs)-addsBefore)
	}
	checkHostAdd(dplane.gotEntryAddReqs[addsBefore+1], HostV6Table, vrID, v6IP, []*fwdpb.ActionDesc{
		computePacketAction(saipb.PacketAction_PACKET_ACTION_FORWARD),
		fwdconfig.Action(fwdconfig.UpdateAction(fwdpb.UpdateType_UPDATE_TYPE_SET, fwdpb.PacketFieldNum_PACKET_FIELD_NUM_OUTPUT_IFACE).WithUint64Value(rif1)).Build(),
		fwdconfig.Action(fwdconfig.UpdateAction(fwdpb.UpdateType_UPDATE_TYPE_SET, fwdpb.PacketFieldNum_PACKET_FIELD_NUM_NEXT_HOP_IP).WithValue(v6IP)).Build(),
	})

	// 3. IPv6 link-local neighbor (fe80::2) installs NeighborTable ONLY.
	llV6IP := net.ParseIP("fe80::2").To16()
	addsBefore = len(dplane.gotEntryAddReqs)
	if _, err := c.CreateNeighborEntry(ctx, &saipb.CreateNeighborEntryRequest{
		Entry:         &saipb.NeighborEntry{SwitchId: 1, RifId: rif1, IpAddress: llV6IP},
		DstMacAddress: mac1,
	}); err != nil {
		t.Fatalf("CreateNeighborEntry(fe80::2) failed: %v", err)
	}
	if len(dplane.gotEntryAddReqs)-addsBefore != 1 {
		t.Fatalf("fe80::2 add count = %d, want 1 (NeighborTable only)", len(dplane.gotEntryAddReqs)-addsBefore)
	}

	// 4. IPv4 link-local neighbor (169.254.1.2) with NoHostRoute=false DOES install HostV4Table.
	llV4IP := []byte{169, 254, 1, 2}
	llV4Entry := &saipb.NeighborEntry{SwitchId: 1, RifId: rif1, IpAddress: llV4IP}
	addsBefore = len(dplane.gotEntryAddReqs)
	if _, err := c.CreateNeighborEntry(ctx, &saipb.CreateNeighborEntryRequest{
		Entry:         llV4Entry,
		DstMacAddress: mac1,
		NoHostRoute:   proto.Bool(false),
	}); err != nil {
		t.Fatalf("CreateNeighborEntry(169.254.1.2) failed: %v", err)
	}
	if len(dplane.gotEntryAddReqs)-addsBefore != 2 {
		t.Fatalf("169.254.1.2 add count = %d, want 2", len(dplane.gotEntryAddReqs)-addsBefore)
	}
	checkHostAdd(dplane.gotEntryAddReqs[addsBefore+1], HostV4Table, vrID, llV4IP, []*fwdpb.ActionDesc{
		computePacketAction(saipb.PacketAction_PACKET_ACTION_FORWARD),
		fwdconfig.Action(fwdconfig.UpdateAction(fwdpb.UpdateType_UPDATE_TYPE_SET, fwdpb.PacketFieldNum_PACKET_FIELD_NUM_OUTPUT_IFACE).WithUint64Value(rif1)).Build(),
		fwdconfig.Action(fwdconfig.UpdateAction(fwdpb.UpdateType_UPDATE_TYPE_SET, fwdpb.PacketFieldNum_PACKET_FIELD_NUM_NEXT_HOP_IP).WithValue(llV4IP)).Build(),
	})

	// 5. NoHostRoute=true skips HostV4Table.
	addsBefore = len(dplane.gotEntryAddReqs)
	if _, err := c.CreateNeighborEntry(ctx, &saipb.CreateNeighborEntryRequest{
		Entry:         &saipb.NeighborEntry{SwitchId: 1, RifId: rif1, IpAddress: []byte{192, 0, 2, 20}},
		DstMacAddress: mac1,
		NoHostRoute:   proto.Bool(true),
	}); err != nil {
		t.Fatalf("CreateNeighborEntry(NoHostRoute=true) failed: %v", err)
	}
	if len(dplane.gotEntryAddReqs)-addsBefore != 1 {
		t.Fatalf("NoHostRoute=true add count = %d, want 1", len(dplane.gotEntryAddReqs)-addsBefore)
	}

	// 6. RemoveNeighborEntry removes from NeighborTable first, then HostV4Table.
	remsBefore := len(dplane.gotEntryRemoveReqs)
	if _, err := c.RemoveNeighborEntry(ctx, &saipb.RemoveNeighborEntryRequest{Entry: v4Entry}); err != nil {
		t.Fatalf("RemoveNeighborEntry(v4) failed: %v", err)
	}
	if len(dplane.gotEntryRemoveReqs)-remsBefore != 2 {
		t.Fatalf("RemoveNeighborEntry(v4) remove count = %d, want 2", len(dplane.gotEntryRemoveReqs)-remsBefore)
	}
	if got := dplane.gotEntryRemoveReqs[remsBefore].GetTableId().GetObjectId().GetId(); got != NeighborTable {
		t.Fatalf("first remove table = %s, want %s", got, NeighborTable)
	}
	if got := dplane.gotEntryRemoveReqs[remsBefore+1].GetTableId().GetObjectId().GetId(); got != HostV4Table {
		t.Fatalf("second remove table = %s, want %s", got, HostV4Table)
	}

	// 7. SetNeighborEntryAttribute tests on llV4Entry.
	// 7a. Toggle NoHostRoute false -> true: removes HostV4Table WITHOUT touching NeighborTable.
	addsBefore = len(dplane.gotEntryAddReqs)
	remsBefore = len(dplane.gotEntryRemoveReqs)
	if _, err := c.SetNeighborEntryAttribute(ctx, &saipb.SetNeighborEntryAttributeRequest{
		Entry:       llV4Entry,
		NoHostRoute: proto.Bool(true),
	}); err != nil {
		t.Fatalf("SetNeighborEntryAttribute(NoHostRoute=true) failed: %v", err)
	}
	if len(dplane.gotEntryAddReqs) != addsBefore {
		t.Fatalf("SetNeighborEntryAttribute(NoHostRoute=true) unexpectedly modified NeighborTable (%d adds)", len(dplane.gotEntryAddReqs)-addsBefore)
	}
	if len(dplane.gotEntryRemoveReqs)-remsBefore != 1 || dplane.gotEntryRemoveReqs[remsBefore].GetTableId().GetObjectId().GetId() != HostV4Table {
		t.Fatalf("SetNeighborEntryAttribute(NoHostRoute=true) did not remove HostV4Table entry cleanly")
	}

	// 7b. Toggle NoHostRoute true -> false: installs HostV4Table WITHOUT touching NeighborTable.
	addsBefore = len(dplane.gotEntryAddReqs)
	if _, err := c.SetNeighborEntryAttribute(ctx, &saipb.SetNeighborEntryAttributeRequest{
		Entry:       llV4Entry,
		NoHostRoute: proto.Bool(false),
	}); err != nil {
		t.Fatalf("SetNeighborEntryAttribute(NoHostRoute=false) failed: %v", err)
	}
	if len(dplane.gotEntryAddReqs)-addsBefore != 1 {
		t.Fatalf("SetNeighborEntryAttribute(NoHostRoute=false) add count = %d, want 1", len(dplane.gotEntryAddReqs)-addsBefore)
	}
	checkHostAdd(dplane.gotEntryAddReqs[addsBefore], HostV4Table, vrID, llV4IP, []*fwdpb.ActionDesc{
		computePacketAction(saipb.PacketAction_PACKET_ACTION_FORWARD),
		fwdconfig.Action(fwdconfig.UpdateAction(fwdpb.UpdateType_UPDATE_TYPE_SET, fwdpb.PacketFieldNum_PACKET_FIELD_NUM_OUTPUT_IFACE).WithUint64Value(rif1)).Build(),
		fwdconfig.Action(fwdconfig.UpdateAction(fwdpb.UpdateType_UPDATE_TYPE_SET, fwdpb.PacketFieldNum_PACKET_FIELD_NUM_NEXT_HOP_IP).WithValue(llV4IP)).Build(),
	})

	// 7c. Update PacketAction & MetaData: updates HostV4Table WITHOUT touching NeighborTable.
	addsBefore = len(dplane.gotEntryAddReqs)
	if _, err := c.SetNeighborEntryAttribute(ctx, &saipb.SetNeighborEntryAttributeRequest{
		Entry:        llV4Entry,
		PacketAction: saipb.PacketAction_PACKET_ACTION_DROP.Enum(),
		MetaData:     proto.Uint32(42),
	}); err != nil {
		t.Fatalf("SetNeighborEntryAttribute(DROP+MetaData) failed: %v", err)
	}
	if len(dplane.gotEntryAddReqs)-addsBefore != 1 {
		t.Fatalf("SetNeighborEntryAttribute(DROP+MetaData) add count = %d, want 1", len(dplane.gotEntryAddReqs)-addsBefore)
	}
	checkHostAdd(dplane.gotEntryAddReqs[addsBefore], HostV4Table, vrID, llV4IP, []*fwdpb.ActionDesc{
		computePacketAction(saipb.PacketAction_PACKET_ACTION_DROP),
		fwdconfig.Action(fwdconfig.UpdateAction(fwdpb.UpdateType_UPDATE_TYPE_SET, fwdpb.PacketFieldNum_PACKET_FIELD_NUM_PACKET_ATTRIBUTE_32).
			WithFieldIDInstance(routeDstMeta).WithValue(binary.BigEndian.AppendUint32(nil, 42))).Build(),
	})

	// 7d. Update DstMacAddress updates NeighborTable only and preserves persisted attr.
	addsBefore = len(dplane.gotEntryAddReqs)
	if _, err := c.SetNeighborEntryAttribute(ctx, &saipb.SetNeighborEntryAttributeRequest{
		Entry:         llV4Entry,
		DstMacAddress: mac2,
	}); err != nil {
		t.Fatalf("SetNeighborEntryAttribute(DstMacAddress) failed: %v", err)
	}
	if len(dplane.gotEntryAddReqs)-addsBefore != 1 || dplane.gotEntryAddReqs[addsBefore].GetTableId().GetObjectId().GetId() != NeighborTable {
		t.Fatalf("SetNeighborEntryAttribute(DstMacAddress) did not update NeighborTable only")
	}

	// 8. Multi-RIF ownership safety.
	sharedIP := []byte{192, 0, 2, 50}
	sharedR1 := &saipb.NeighborEntry{SwitchId: 1, RifId: rif1, IpAddress: sharedIP}
	sharedR2 := &saipb.NeighborEntry{SwitchId: 1, RifId: rif2, IpAddress: sharedIP}
	if _, err := c.CreateNeighborEntry(ctx, &saipb.CreateNeighborEntryRequest{
		Entry: sharedR1, DstMacAddress: mac1,
	}); err != nil {
		t.Fatalf("CreateNeighborEntry(sharedR1) failed: %v", err)
	}
	if _, err := c.CreateNeighborEntry(ctx, &saipb.CreateNeighborEntryRequest{
		Entry: sharedR2, DstMacAddress: mac2,
	}); err != nil {
		t.Fatalf("CreateNeighborEntry(sharedR2) failed: %v", err)
	}
	// Removing RIF1 neighbor must NOT remove RIF2's HostV4Table entry.
	remsBefore = len(dplane.gotEntryRemoveReqs)
	if _, err := c.RemoveNeighborEntry(ctx, &saipb.RemoveNeighborEntryRequest{Entry: sharedR1}); err != nil {
		t.Fatalf("RemoveNeighborEntry(sharedR1) failed: %v", err)
	}
	if len(dplane.gotEntryRemoveReqs)-remsBefore != 1 || dplane.gotEntryRemoveReqs[remsBefore].GetTableId().GetObjectId().GetId() != NeighborTable {
		t.Fatalf("RemoveNeighborEntry(sharedR1) removed wrong tables: got %d removes", len(dplane.gotEntryRemoveReqs)-remsBefore)
	}
	// Removing RIF2 neighbor DOES remove NeighborTable + HostV4Table.
	remsBefore = len(dplane.gotEntryRemoveReqs)
	if _, err := c.RemoveNeighborEntry(ctx, &saipb.RemoveNeighborEntryRequest{Entry: sharedR2}); err != nil {
		t.Fatalf("RemoveNeighborEntry(sharedR2) failed: %v", err)
	}
	if len(dplane.gotEntryRemoveReqs)-remsBefore != 2 ||
		dplane.gotEntryRemoveReqs[remsBefore].GetTableId().GetObjectId().GetId() != NeighborTable ||
		dplane.gotEntryRemoveReqs[remsBefore+1].GetTableId().GetObjectId().GetId() != HostV4Table {
		t.Fatalf("RemoveNeighborEntry(sharedR2) did not remove both NeighborTable and HostV4Table")
	}

	// 9. Rollback, validation, loopback RIF, and packet action coverage.
	t.Run("rollback on host add error and Reset", func(t *testing.T) {
		rbDplane := &fakeSwitchDataplane{
			addErrOnCall: 2, // 1st call = NeighborTable, 2nd call = HostV4Table
		}
		rbClient, rbMgr, rbStop := newTestNeighbor(t, rbDplane)
		defer rbStop()
		rbMgr.SetType(fmt.Sprint(rif1), saipb.ObjectType_OBJECT_TYPE_ROUTER_INTERFACE)
		rbMgr.StoreAttributes(rif1, &saipb.RouterInterfaceAttribute{VirtualRouterId: proto.Uint64(vrID)})

		rbEntry := &saipb.NeighborEntry{SwitchId: 1, RifId: rif1, IpAddress: []byte{192, 0, 2, 77}}
		if _, err := rbClient.CreateNeighborEntry(ctx, &saipb.CreateNeighborEntryRequest{
			Entry: rbEntry, DstMacAddress: mac1,
		}); err == nil {
			t.Fatalf("expected CreateNeighborEntry to fail when HostV4Table add fails")
		}
		if len(rbDplane.gotEntryRemoveReqs) != 1 || rbDplane.gotEntryRemoveReqs[0].GetTableId().GetObjectId().GetId() != NeighborTable {
			t.Fatalf("expected NeighborTable rollback remove, got %v", rbDplane.gotEntryRemoveReqs)
		}

		// Overwrite rollback restores old DstMacAddress when Host Table add fails.
		rbDplane.addErrOnCall = 0
		if _, err := rbClient.CreateNeighborEntry(ctx, &saipb.CreateNeighborEntryRequest{
			Entry: rbEntry, DstMacAddress: mac1,
		}); err != nil {
			t.Fatalf("CreateNeighborEntry after clearing error failed: %v", err)
		}
		rbDplane.addErrCount = 0
		rbDplane.addErrOnCall = 2 // 1st call = NeighborTable(mac2), 2nd call = HostV4Table fails
		addsBeforeRB := len(rbDplane.gotEntryAddReqs)
		if _, err := rbClient.CreateNeighborEntry(ctx, &saipb.CreateNeighborEntryRequest{
			Entry: rbEntry, DstMacAddress: mac2,
		}); err == nil {
			t.Fatalf("expected overwrite CreateNeighborEntry to fail when HostV4Table add fails")
		}
		if len(rbDplane.gotEntryAddReqs)-addsBeforeRB != 2 {
			t.Fatalf("expected NeighborTable(mac2) + rollback NeighborTable(mac1), got %d adds", len(rbDplane.gotEntryAddReqs)-addsBeforeRB)
		}
		restored := rbDplane.gotEntryAddReqs[len(rbDplane.gotEntryAddReqs)-1]
		if restored.GetTableId().GetObjectId().GetId() != NeighborTable ||
			!bytes.Equal(restored.GetEntries()[0].GetActions()[0].GetUpdate().GetValue(), mac1) {
			t.Fatalf("expected NeighborTable rollback to restore mac1, got %v", restored)
		}

		sw := &saiSwitch{
			vlan:            &vlan{},
			port:            &port{},
			hostif:          &hostif{},
			macTracker:      newMacTracker(rbDplane, &dplaneopts.Options{}),
			neighbor:        &neighbor{hostRoutes: map[neighborHostKey]hostTableKey{{rifID: rif1, ip: "x"}: {table: HostV4Table}}, hostOwners: map[hostTableKey]uint64{{table: HostV4Table}: rif1}},
			routerInterface: &routerInterface{},
			tunnel:          &tunnel{},
		}
		sw.Reset()
		if len(sw.neighbor.hostRoutes) != 0 || len(sw.neighbor.hostOwners) != 0 {
			t.Fatalf("saiSwitch.Reset() did not clear neighbor hostRoutes/hostOwners")
		}
	})

	t.Run("SetNeighborEntryAttribute validation and packet actions", func(t *testing.T) {
		if _, err := c.SetNeighborEntryAttribute(ctx, &saipb.SetNeighborEntryAttributeRequest{}); errdiff.Check(err, "InvalidArgument") != "" {
			t.Fatalf("SetNeighborEntryAttribute(nil entry) got %v, want InvalidArgument", err)
		}
		missingEntry := &saipb.NeighborEntry{SwitchId: 1, RifId: rif1, IpAddress: []byte{192, 0, 2, 250}}
		addsBeforeMissing := len(dplane.gotEntryAddReqs)
		if _, err := c.SetNeighborEntryAttribute(ctx, &saipb.SetNeighborEntryAttributeRequest{
			Entry:         missingEntry,
			DstMacAddress: mac1,
		}); errdiff.Check(err, "NotFound") != "" {
			t.Fatalf("SetNeighborEntryAttribute(missing) got %v, want NotFound", err)
		}
		if len(dplane.gotEntryAddReqs) != addsBeforeMissing {
			t.Fatalf("SetNeighborEntryAttribute(missing) unexpectedly mutated dataplane")
		}

		// TRANSIT (BitCount=2, val=1), COPY (TRAP), and COPY_CANCEL (DENY) on neighbor host routes.
		paEntry := &saipb.NeighborEntry{SwitchId: 1, RifId: rif1, IpAddress: []byte{192, 0, 2, 88}}
		if _, err := c.CreateNeighborEntry(ctx, &saipb.CreateNeighborEntryRequest{
			Entry: paEntry, DstMacAddress: mac1, PacketAction: saipb.PacketAction_PACKET_ACTION_TRANSIT.Enum(),
		}); err != nil {
			t.Fatalf("CreateNeighborEntry(TRANSIT) failed: %v", err)
		}
		checkHostAdd(dplane.gotEntryAddReqs[len(dplane.gotEntryAddReqs)-1], HostV4Table, vrID, []byte{192, 0, 2, 88}, []*fwdpb.ActionDesc{
			computePacketAction(saipb.PacketAction_PACKET_ACTION_TRANSIT),
			fwdconfig.Action(fwdconfig.UpdateAction(fwdpb.UpdateType_UPDATE_TYPE_SET, fwdpb.PacketFieldNum_PACKET_FIELD_NUM_OUTPUT_IFACE).WithUint64Value(rif1)).Build(),
			fwdconfig.Action(fwdconfig.UpdateAction(fwdpb.UpdateType_UPDATE_TYPE_SET, fwdpb.PacketFieldNum_PACKET_FIELD_NUM_NEXT_HOP_IP).WithValue([]byte{192, 0, 2, 88})).Build(),
		})

		if _, err := c.SetNeighborEntryAttribute(ctx, &saipb.SetNeighborEntryAttributeRequest{
			Entry: paEntry, PacketAction: saipb.PacketAction_PACKET_ACTION_COPY.Enum(),
		}); err != nil {
			t.Fatalf("SetNeighborEntryAttribute(COPY) failed: %v", err)
		}
		checkHostAdd(dplane.gotEntryAddReqs[len(dplane.gotEntryAddReqs)-1], HostV4Table, vrID, []byte{192, 0, 2, 88}, []*fwdpb.ActionDesc{
			computePacketAction(saipb.PacketAction_PACKET_ACTION_TRAP),
		})

		if _, err := c.SetNeighborEntryAttribute(ctx, &saipb.SetNeighborEntryAttributeRequest{
			Entry: paEntry, PacketAction: saipb.PacketAction_PACKET_ACTION_COPY_CANCEL.Enum(),
		}); err != nil {
			t.Fatalf("SetNeighborEntryAttribute(COPY_CANCEL) failed: %v", err)
		}
		checkHostAdd(dplane.gotEntryAddReqs[len(dplane.gotEntryAddReqs)-1], HostV4Table, vrID, []byte{192, 0, 2, 88}, []*fwdpb.ActionDesc{
			computePacketAction(saipb.PacketAction_PACKET_ACTION_DENY),
		})
	})

	t.Run("loopback RIF skips Host Table", func(t *testing.T) {
		const loRIF = uint64(30)
		mgr.SetType(fmt.Sprint(loRIF), saipb.ObjectType_OBJECT_TYPE_ROUTER_INTERFACE)
		mgr.StoreAttributes(loRIF, &saipb.RouterInterfaceAttribute{
			Type:            saipb.RouterInterfaceType_ROUTER_INTERFACE_TYPE_LOOPBACK.Enum(),
			VirtualRouterId: proto.Uint64(vrID),
		})
		addsBeforeLo := len(dplane.gotEntryAddReqs)
		if _, err := c.CreateNeighborEntry(ctx, &saipb.CreateNeighborEntryRequest{
			Entry:         &saipb.NeighborEntry{SwitchId: 1, RifId: loRIF, IpAddress: []byte{192, 0, 2, 99}},
			DstMacAddress: mac1,
		}); err != nil {
			t.Fatalf("CreateNeighborEntry(loopback RIF) failed: %v", err)
		}
		if len(dplane.gotEntryAddReqs)-addsBeforeLo != 1 || dplane.gotEntryAddReqs[addsBeforeLo].GetTableId().GetObjectId().GetId() != NeighborTable {
			t.Fatalf("loopback RIF neighbor should only add NeighborTable entry, got %d adds", len(dplane.gotEntryAddReqs)-addsBeforeLo)
		}
	})

	t.Run("RemoveNeighborEntry atomicity", func(t *testing.T) {
		rmDplane := &removeErrDataplane{fakeSwitchDataplane: &fakeSwitchDataplane{}}
		rmClient, rmMgr, rmStop := newTestNeighbor(t, rmDplane)
		defer rmStop()
		rmMgr.SetType(fmt.Sprint(rif1), saipb.ObjectType_OBJECT_TYPE_ROUTER_INTERFACE)
		rmMgr.StoreAttributes(rif1, &saipb.RouterInterfaceAttribute{VirtualRouterId: proto.Uint64(vrID)})

		rmEntry := &saipb.NeighborEntry{SwitchId: 1, RifId: rif1, IpAddress: []byte{192, 0, 2, 66}}
		if _, err := rmClient.CreateNeighborEntry(ctx, &saipb.CreateNeighborEntryRequest{
			Entry: rmEntry, DstMacAddress: mac1,
		}); err != nil {
			t.Fatalf("CreateNeighborEntry failed: %v", err)
		}

		// Failure on NeighborTable remove must NOT touch HostV4Table or maps.
		rmDplane.removeErrOnCall = 1
		if _, err := rmClient.RemoveNeighborEntry(ctx, &saipb.RemoveNeighborEntryRequest{Entry: rmEntry}); err == nil {
			t.Fatalf("expected RemoveNeighborEntry to fail on NeighborTable error")
		}
		if len(rmDplane.gotEntryRemoveReqs) != 0 {
			t.Fatalf("expected 0 successful removes on NeighborTable failure, got %d", len(rmDplane.gotEntryRemoveReqs))
		}

		// Failure on HostV4Table remove (2nd remove call) must restore NeighborTable to mac1.
		rmDplane.removeErrCount = 0
		rmDplane.removeErrOnCall = 2
		addsBeforeRM := len(rmDplane.gotEntryAddReqs)
		if _, err := rmClient.RemoveNeighborEntry(ctx, &saipb.RemoveNeighborEntryRequest{Entry: rmEntry}); err == nil {
			t.Fatalf("expected RemoveNeighborEntry to fail on HostV4Table error")
		}
		if len(rmDplane.gotEntryAddReqs)-addsBeforeRM != 1 ||
			rmDplane.gotEntryAddReqs[addsBeforeRM].GetTableId().GetObjectId().GetId() != NeighborTable {
			t.Fatalf("expected NeighborTable restore on HostV4Table remove error, got %v", rmDplane.gotEntryAddReqs[addsBeforeRM:])
		}
		// Maps must remain intact so a subsequent clean RemoveNeighborEntry removes both tables.
		rmDplane.removeErrOnCall = 0
		rmDplane.gotEntryRemoveReqs = nil
		if _, err := rmClient.RemoveNeighborEntry(ctx, &saipb.RemoveNeighborEntryRequest{Entry: rmEntry}); err != nil {
			t.Fatalf("retry RemoveNeighborEntry failed: %v", err)
		}
		if len(rmDplane.gotEntryRemoveReqs) != 2 ||
			rmDplane.gotEntryRemoveReqs[0].GetTableId().GetObjectId().GetId() != NeighborTable ||
			rmDplane.gotEntryRemoveReqs[1].GetTableId().GetObjectId().GetId() != HostV4Table {
			t.Fatalf("retry RemoveNeighborEntry did not remove [NeighborTable, HostV4Table], got %v", rmDplane.gotEntryRemoveReqs)
		}
	})
}

type removeErrDataplane struct {
	*fakeSwitchDataplane
	removeErrOnCall int
	removeErrCount  int
}

func (r *removeErrDataplane) TableEntryRemove(ctx context.Context, req *fwdpb.TableEntryRemoveRequest) (*fwdpb.TableEntryRemoveReply, error) {
	r.removeErrCount++
	if r.removeErrOnCall != 0 && r.removeErrCount == r.removeErrOnCall {
		return nil, fmt.Errorf("injected TableEntryRemove error")
	}
	return r.fakeSwitchDataplane.TableEntryRemove(ctx, req)
}

func TestNeighborGleaningE2E(t *testing.T) {
	e := newHostifE2EEnv(t)

	routeClient := saipb.NewRouteClient(e.conn)
	neighClient := saipb.NewNeighborClient(e.conn)
	portClient := saipb.NewPortClient(e.conn)
	rifClient := saipb.NewRouterInterfaceClient(e.conn)

	p2MAC := net.HardwareAddr{0x02, 0x00, 0x00, 0x00, 0x00, 0x02}
	hostMAC := net.HardwareAddr{0x02, 0x00, 0xbb, 0x00, 0x00, 0x99}

	// Connected IPv6 and IPv4 subnets -> p2RIF (default NeighborMissPacketAction = TRAP).
	e.mustOK(routeClient.CreateRouteEntry(e.ctx, &saipb.CreateRouteEntryRequest{
		Entry: &saipb.RouteEntry{
			SwitchId: e.swID, VrId: e.vrID,
			Destination: &saipb.IpPrefix{Addr: net.ParseIP("2001:db8:2::").To16(), Mask: net.CIDRMask(64, 128)},
		},
		PacketAction: saipb.PacketAction_PACKET_ACTION_FORWARD.Enum(),
		NextHopId:    proto.Uint64(e.p2RIFID),
	}))
	e.mustOK(routeClient.CreateRouteEntry(e.ctx, &saipb.CreateRouteEntryRequest{
		Entry: &saipb.RouteEntry{
			SwitchId: e.swID, VrId: e.vrID,
			Destination: &saipb.IpPrefix{Addr: net.ParseIP("192.0.2.0").To4(), Mask: net.CIDRMask(24, 32)},
		},
		PacketAction: saipb.PacketAction_PACKET_ACTION_FORWARD.Enum(),
		NextHopId:    proto.Uint64(e.p2RIFID),
	}))

	buildIPv4 := func(dstMAC net.HardwareAddr, srcIP, dstIP string, ttl uint8) []byte {
		eth := &layers.Ethernet{SrcMAC: e.srcMAC, DstMAC: dstMAC, EthernetType: layers.EthernetTypeIPv4}
		ip4 := &layers.IPv4{Version: 4, IHL: 5, TTL: ttl, Protocol: layers.IPProtocolUDP, SrcIP: net.ParseIP(srcIP).To4(), DstIP: net.ParseIP(dstIP).To4()}
		udp := &layers.UDP{SrcPort: 1234, DstPort: 5678}
		e.must(udp.SetNetworkLayerForChecksum(ip4), "SetNetworkLayerForChecksum(v4)")
		buf := gopacket.NewSerializeBuffer()
		e.must(gopacket.SerializeLayers(buf, gopacket.SerializeOptions{FixLengths: true, ComputeChecksums: true}, eth, ip4, udp, gopacket.Payload([]byte("hello-v4"))), "SerializeLayers(v4)")
		return buf.Bytes()
	}

	pktV6 := e.buildIPv6(e.routerMAC, "2001:db8:1::2", "2001:db8:2::99", layers.IPProtocolUDP, 64,
		&layers.UDP{SrcPort: 1234, DstPort: 5678}, gopacket.Payload([]byte("hello-v6")))
	pktV4 := buildIPv4(e.routerMAC, "198.51.100.2", "192.0.2.99", 64)

	inject := func(pkt []byte) {
		e.must(e.srv.InjectPacket(
			&fwdpb.ContextId{Id: e.srv.ID()},
			&fwdpb.PortId{ObjectId: &fwdpb.ObjectId{Id: fmt.Sprint(e.p1ID)}},
			fwdpb.PacketHeaderId_PACKET_HEADER_ID_ETHERNET,
			slices.Clone(pkt), nil, false, fwdpb.PortAction_PORT_ACTION_INPUT,
		), "InjectPacket")
	}

	expectPuntedUnmodified := func(name string, pkt []byte, isV6 bool) {
		t.Helper()
		inject(pkt)
		po, _ := waitChan(t, e.cpuCh, true, name, "CPU")
		if po.GetPacket().GetHostPort() != e.p1HostifID {
			t.Fatalf("%s: CPU HostPort = %d, want %d", name, po.GetPacket().GetHostPort(), e.p1HostifID)
		}
		waitChan(t, e.p2Port.txCh, false, name, "p2")

		parsed := gopacket.NewPacket(po.GetPacket().GetFrame(), layers.LayerTypeEthernet, gopacket.Default)
		ethLayer, ok := parsed.Layer(layers.LayerTypeEthernet).(*layers.Ethernet)
		if !ok {
			t.Fatalf("%s: missing Ethernet layer in punted frame", name)
		}
		if !bytes.Equal(ethLayer.SrcMAC, e.srcMAC) || !bytes.Equal(ethLayer.DstMAC, e.routerMAC) {
			t.Fatalf("%s: punted MACs modified: src=%v dst=%v, want src=%v dst=%v", name, ethLayer.SrcMAC, ethLayer.DstMAC, e.srcMAC, e.routerMAC)
		}
		if isV6 {
			ip6, ok := parsed.Layer(layers.LayerTypeIPv6).(*layers.IPv6)
			if !ok {
				t.Fatalf("%s: missing IPv6 layer in punted frame", name)
			}
			if ip6.HopLimit != 64 {
				t.Fatalf("%s: punted IPv6 HopLimit = %d, want 64 (unmodified)", name, ip6.HopLimit)
			}
		} else {
			ip4, ok := parsed.Layer(layers.LayerTypeIPv4).(*layers.IPv4)
			if !ok {
				t.Fatalf("%s: missing IPv4 layer in punted frame", name)
			}
			if ip4.TTL != 64 {
				t.Fatalf("%s: punted IPv4 TTL = %d, want 64 (unmodified)", name, ip4.TTL)
			}
		}
	}

	expectForwarded := func(name string, pkt []byte, isV6 bool) {
		t.Helper()
		inject(pkt)
		waitChan(t, e.cpuCh, false, name, "CPU")
		txFrame, _ := waitChan(t, e.p2Port.txCh, true, name, "p2")

		parsed := gopacket.NewPacket(txFrame, layers.LayerTypeEthernet, gopacket.Default)
		ethLayer, ok := parsed.Layer(layers.LayerTypeEthernet).(*layers.Ethernet)
		if !ok {
			t.Fatalf("%s: missing Ethernet layer in forwarded frame", name)
		}
		if !bytes.Equal(ethLayer.SrcMAC, p2MAC) || !bytes.Equal(ethLayer.DstMAC, hostMAC) {
			t.Fatalf("%s: forwarded MACs = src=%v dst=%v, want src=%v dst=%v", name, ethLayer.SrcMAC, ethLayer.DstMAC, p2MAC, hostMAC)
		}
		if isV6 {
			ip6, ok := parsed.Layer(layers.LayerTypeIPv6).(*layers.IPv6)
			if !ok {
				t.Fatalf("%s: missing IPv6 layer in forwarded frame", name)
			}
			if ip6.HopLimit != 63 {
				t.Fatalf("%s: forwarded IPv6 HopLimit = %d, want 63", name, ip6.HopLimit)
			}
		} else {
			ip4, ok := parsed.Layer(layers.LayerTypeIPv4).(*layers.IPv4)
			if !ok {
				t.Fatalf("%s: missing IPv4 layer in forwarded frame", name)
			}
			if ip4.TTL != 63 {
				t.Fatalf("%s: forwarded IPv4 TTL = %d, want 63", name, ip4.TTL)
			}
		}
	}

	// Test 1: Unresolved IPv6 & IPv4 hit glean route and punt unmodified to CPU.
	expectPuntedUnmodified("unresolved IPv6", pktV6, true)
	expectPuntedUnmodified("unresolved IPv4", pktV4, false)

	// Test 2: Neighbor resolved -> forwarded via Host Table out p2 with rewritten MACs & TTL/HopLimit=63.
	nV6 := &saipb.NeighborEntry{SwitchId: e.swID, RifId: e.p2RIFID, IpAddress: net.ParseIP("2001:db8:2::99").To16()}
	nV4 := &saipb.NeighborEntry{SwitchId: e.swID, RifId: e.p2RIFID, IpAddress: net.ParseIP("192.0.2.99").To4()}
	e.mustOK(neighClient.CreateNeighborEntry(e.ctx, &saipb.CreateNeighborEntryRequest{Entry: nV6, DstMacAddress: hostMAC}))
	e.mustOK(neighClient.CreateNeighborEntry(e.ctx, &saipb.CreateNeighborEntryRequest{Entry: nV4, DstMacAddress: hostMAC}))

	expectForwarded("resolved IPv6", pktV6, true)
	expectForwarded("resolved IPv4", pktV4, false)

	// Test 3: Neighbor removed -> reverts to glean punt unmodified.
	e.mustOK(neighClient.RemoveNeighborEntry(e.ctx, &saipb.RemoveNeighborEntryRequest{Entry: nV6}))
	e.mustOK(neighClient.RemoveNeighborEntry(e.ctx, &saipb.RemoveNeighborEntryRequest{Entry: nV4}))
	expectPuntedUnmodified("removed IPv6", pktV6, true)
	expectPuntedUnmodified("removed IPv4", pktV4, false)

	// Test 4: NoHostRoute=true skips Host Table so packet still hits glean route and punts to CPU.
	e.mustOK(neighClient.CreateNeighborEntry(e.ctx, &saipb.CreateNeighborEntryRequest{
		Entry: nV6, DstMacAddress: hostMAC, NoHostRoute: proto.Bool(true),
	}))
	e.mustOK(neighClient.CreateNeighborEntry(e.ctx, &saipb.CreateNeighborEntryRequest{
		Entry: nV4, DstMacAddress: hostMAC, NoHostRoute: proto.Bool(true),
	}))
	expectPuntedUnmodified("NoHostRoute IPv6", pktV6, true)
	expectPuntedUnmodified("NoHostRoute IPv4", pktV4, false)
	e.mustOK(neighClient.RemoveNeighborEntry(e.ctx, &saipb.RemoveNeighborEntryRequest{Entry: nV6}))
	e.mustOK(neighClient.RemoveNeighborEntry(e.ctx, &saipb.RemoveNeighborEntryRequest{Entry: nV4}))

	// Test 4b: SetNeighborEntryAttribute toggling NoHostRoute false -> true -> false preserves MAC and routes cleanly.
	e.mustOK(neighClient.CreateNeighborEntry(e.ctx, &saipb.CreateNeighborEntryRequest{Entry: nV6, DstMacAddress: hostMAC}))
	e.mustOK(neighClient.CreateNeighborEntry(e.ctx, &saipb.CreateNeighborEntryRequest{Entry: nV4, DstMacAddress: hostMAC}))
	expectForwarded("SetAttr NoHostRoute initial forward IPv6", pktV6, true)
	expectForwarded("SetAttr NoHostRoute initial forward IPv4", pktV4, false)
	e.mustOK(neighClient.SetNeighborEntryAttribute(e.ctx, &saipb.SetNeighborEntryAttributeRequest{Entry: nV6, NoHostRoute: proto.Bool(true)}))
	e.mustOK(neighClient.SetNeighborEntryAttribute(e.ctx, &saipb.SetNeighborEntryAttributeRequest{Entry: nV4, NoHostRoute: proto.Bool(true)}))
	expectPuntedUnmodified("SetAttr NoHostRoute=true IPv6", pktV6, true)
	expectPuntedUnmodified("SetAttr NoHostRoute=true IPv4", pktV4, false)
	e.mustOK(neighClient.SetNeighborEntryAttribute(e.ctx, &saipb.SetNeighborEntryAttributeRequest{Entry: nV6, NoHostRoute: proto.Bool(false)}))
	e.mustOK(neighClient.SetNeighborEntryAttribute(e.ctx, &saipb.SetNeighborEntryAttributeRequest{Entry: nV4, NoHostRoute: proto.Bool(false)}))
	expectForwarded("SetAttr NoHostRoute=false restored forward IPv6", pktV6, true)
	expectForwarded("SetAttr NoHostRoute=false restored forward IPv4", pktV4, false)
	e.mustOK(neighClient.RemoveNeighborEntry(e.ctx, &saipb.RemoveNeighborEntryRequest{Entry: nV6}))
	e.mustOK(neighClient.RemoveNeighborEntry(e.ctx, &saipb.RemoveNeighborEntryRequest{Entry: nV4}))

	// Test 5: RIF NeighborMissPacketAction = DROP drops unresolved packets.
	p3ID := e.mustOID(portClient.CreatePort(e.ctx, &saipb.CreatePortRequest{Switch: e.swID, HwLaneList: []uint32{3}, AdminState: proto.Bool(true)}))
	p3RIFID := e.mustOID(rifClient.CreateRouterInterface(e.ctx, &saipb.CreateRouterInterfaceRequest{
		Switch: e.swID, Type: saipb.RouterInterfaceType_ROUTER_INTERFACE_TYPE_PORT.Enum(),
		PortId: proto.Uint64(p3ID), VirtualRouterId: proto.Uint64(e.vrID),
		SrcMacAddress:            net.HardwareAddr{0x02, 0x00, 0x00, 0x00, 0x00, 0x03},
		NeighborMissPacketAction: saipb.PacketAction_PACKET_ACTION_DROP.Enum(),
	}))
	fwdCtx, err := e.srv.FindContext(&fwdpb.ContextId{Id: e.srv.ID()})
	e.must(err, "FindContext")
	pm := fwdCtx.FakePortManager.(*capturingFakePortMgr)
	pm.mu.Lock()
	p3Port := pm.ports["3"]
	pm.mu.Unlock()

	e.mustOK(routeClient.CreateRouteEntry(e.ctx, &saipb.CreateRouteEntryRequest{
		Entry: &saipb.RouteEntry{
			SwitchId: e.swID, VrId: e.vrID,
			Destination: &saipb.IpPrefix{Addr: net.ParseIP("2001:db8:3::").To16(), Mask: net.CIDRMask(64, 128)},
		},
		PacketAction: saipb.PacketAction_PACKET_ACTION_FORWARD.Enum(),
		NextHopId:    proto.Uint64(p3RIFID),
	}))
	e.mustOK(routeClient.CreateRouteEntry(e.ctx, &saipb.CreateRouteEntryRequest{
		Entry: &saipb.RouteEntry{
			SwitchId: e.swID, VrId: e.vrID,
			Destination: &saipb.IpPrefix{Addr: net.ParseIP("198.51.100.0").To4(), Mask: net.CIDRMask(24, 32)},
		},
		PacketAction: saipb.PacketAction_PACKET_ACTION_FORWARD.Enum(),
		NextHopId:    proto.Uint64(p3RIFID),
	}))

	dropPktV6 := e.buildIPv6(e.routerMAC, "2001:db8:1::2", "2001:db8:3::99", layers.IPProtocolUDP, 64,
		&layers.UDP{SrcPort: 1234, DstPort: 5678}, gopacket.Payload([]byte("drop-v6")))
	dropPktV4 := buildIPv4(e.routerMAC, "198.51.100.2", "198.51.100.99", 64)

	inject(dropPktV6)
	waitChan(t, e.cpuCh, false, "RIF miss DROP IPv6", "CPU")
	waitChan(t, p3Port.txCh, false, "RIF miss DROP IPv6", "p3")

	inject(dropPktV4)
	waitChan(t, e.cpuCh, false, "RIF miss DROP IPv4", "CPU")
	waitChan(t, p3Port.txCh, false, "RIF miss DROP IPv4", "p3")

	// Test 6: CreateHostifTrap with HOSTIF_TRAP_TYPE_NEIGHBOR_MISS succeeds.
	e.mustOK(e.hostifClient.CreateHostifTrap(e.ctx, &saipb.CreateHostifTrapRequest{
		Switch:       e.swID,
		TrapType:     saipb.HostifTrapType_HOSTIF_TRAP_TYPE_NEIGHBOR_MISS.Enum(),
		PacketAction: saipb.PacketAction_PACKET_ACTION_TRAP.Enum(),
	}))
}

