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
	"fmt"
	"log/slog"
	"sync"

	"google.golang.org/grpc"
	"google.golang.org/protobuf/proto"

	"github.com/openconfig/lemming/dataplane/forwarding/fwdconfig"
	"github.com/openconfig/lemming/dataplane/saiserver/attrmgr"

	saipb "github.com/openconfig/lemming/dataplane/proto/sai"
	fwdpb "github.com/openconfig/lemming/proto/forwarding"
)

// vlanMember contains the info of a VLAN member.
type vlanMember struct {
	Oid          uint64
	PortID       uint64
	Vid          uint32
	Mode         saipb.VlanTaggingMode
	BridgePortID uint64
}

type vlan struct {
	mu sync.Mutex
	saipb.UnimplementedVlanServer
	mgr       *attrmgr.AttrMgr
	dataplane switchDataplaneAPI
	oidByVId  map[uint32]uint64                 // VID -> VLAN_OID
	vlans     map[uint64]map[uint64]*vlanMember // VLAN_OID -> VLAN_Member_OID (port)
}

func newVlan(mgr *attrmgr.AttrMgr, dataplane switchDataplaneAPI, s *grpc.Server) *vlan {
	v := &vlan{
		mgr:       mgr,
		dataplane: dataplane,
		oidByVId:  map[uint32]uint64{},
		vlans:     map[uint64]map[uint64]*vlanMember{},
	}
	saipb.RegisterVlanServer(s, v)
	return v
}

func (vlan *vlan) vidByOid(oid uint64) (uint32, error) {
	for v, o := range vlan.oidByVId {
		if o == oid {
			return v, nil
		}
	}
	return 0, fmt.Errorf("cannot find VLAN with OID %d", oid)
}

func (vlan *vlan) memberByOid(oid uint64) *vlanMember {
	for _, v := range vlan.vlans {
		for mOid, member := range v {
			if mOid == oid {
				return member
			}
		}
	}
	return nil
}

func (vlan *vlan) memberByPortId(oid uint64) *vlanMember {
	vlan.mu.Lock()
	defer vlan.mu.Unlock()
	for _, v := range vlan.vlans {
		for _, member := range v {
			if member.PortID == oid {
				return member
			}
		}
	}
	return nil
}

func (vlan *vlan) oidByVid(vid uint32) (uint64, bool) {
	vlan.mu.Lock()
	defer vlan.mu.Unlock()
	oid, ok := vlan.oidByVId[vid]
	return oid, ok
}

func (vlan *vlan) CreateVlan(ctx context.Context, r *saipb.CreateVlanRequest) (*saipb.CreateVlanResponse, error) {
	if _, ok := vlan.oidByVid(r.GetVlanId()); ok {
		return nil, fmt.Errorf("found existing VLAN %d", r.GetVlanId())
	}
	id := vlan.mgr.NextID()
	vlan.mgr.SetType(fmt.Sprint(id), saipb.ObjectType_OBJECT_TYPE_VLAN)
	req := &saipb.GetSwitchAttributeRequest{Oid: r.GetSwitch(), AttrType: []saipb.SwitchAttr{saipb.SwitchAttr_SWITCH_ATTR_DEFAULT_STP_INST_ID}}
	resp := &saipb.GetSwitchAttributeResponse{}

	if err := vlan.mgr.PopulateAttributes(req, resp); err != nil {
		return nil, err
	}

	attrs := &saipb.VlanAttribute{
		MemberList:                         []uint64{},
		StpInstance:                        resp.Attr.DefaultStpInstId,
		VlanId:                             r.VlanId,
		UnknownNonIpMcastOutputGroupId:     proto.Uint64(0),
		UnknownIpv4McastOutputGroupId:      proto.Uint64(0),
		UnknownIpv6McastOutputGroupId:      proto.Uint64(0),
		UnknownLinklocalMcastOutputGroupId: proto.Uint64(0),
		IngressAcl:                         proto.Uint64(0),
		EgressAcl:                          proto.Uint64(0),
		UnknownUnicastFloodGroup:           proto.Uint64(0),
		UnknownMulticastFloodGroup:         proto.Uint64(0),
		BroadcastFloodGroup:                proto.Uint64(0),
		TamObject:                          []uint64{},
	}
	vlan.mgr.StoreAttributes(id, attrs)
	vlan.vlans[id] = map[uint64]*vlanMember{}
	vlan.oidByVId[r.GetVlanId()] = id
	return &saipb.CreateVlanResponse{
		Oid: id,
	}, nil
}

func (vlan *vlan) RemoveVlan(ctx context.Context, r *saipb.RemoveVlanRequest) (*saipb.RemoveVlanResponse, error) {
	vId, err := vlan.vidByOid(r.GetOid())
	if err != nil {
		return nil, fmt.Errorf("cannot find VLAN ID for OID %d", r.GetOid())
	}
	if vId == DefaultVlanId {
		return nil, fmt.Errorf("cannot remove default VLAN")
	}

	vlan.mu.Lock()
	var memberOids []uint64
	for mOid := range vlan.vlans[r.GetOid()] {
		memberOids = append(memberOids, mOid)
	}
	vlan.mu.Unlock()

	for _, mOid := range memberOids {
		_, err := attrmgr.InvokeAndSave(ctx, vlan.mgr, vlan.RemoveVlanMember, &saipb.RemoveVlanMemberRequest{
			Oid: mOid,
		})
		if err != nil {
			return nil, err
		}
	}
	// Update the internal map.
	vlan.mu.Lock()
	delete(vlan.vlans, r.GetOid())
	delete(vlan.oidByVId, vId)
	vlan.mu.Unlock()
	return &saipb.RemoveVlanResponse{}, nil
}

func (vlan *vlan) SetVlanAttribute(ctx context.Context, req *saipb.SetVlanAttributeRequest) (*saipb.SetVlanAttributeResponse, error) {
	return &saipb.SetVlanAttributeResponse{}, nil
}

func (vlan *vlan) GetVlanAttribute(ctx context.Context, req *saipb.GetVlanAttributeRequest) (*saipb.GetVlanAttributeResponse, error) {
	return &saipb.GetVlanAttributeResponse{}, nil
}

func (vlan *vlan) CreateVlanMember(ctx context.Context, r *saipb.CreateVlanMemberRequest) (*saipb.CreateVlanMemberResponse, error) {
	vOid := r.GetVlanId()
	vId, err := vlan.vidByOid(vOid)
	if err != nil {
		return nil, err
	}

	// Get the port ID from the bridge port.
	bpAttrReq := &saipb.GetBridgePortAttributeRequest{
		Oid:      r.GetBridgePortId(),
		AttrType: []saipb.BridgePortAttr{saipb.BridgePortAttr_BRIDGE_PORT_ATTR_PORT_ID},
	}
	bpAttrResp := &saipb.GetBridgePortAttributeResponse{}
	if err := vlan.mgr.PopulateAttributes(bpAttrReq, bpAttrResp); err != nil {
		return nil, err
	}

	portID := bpAttrResp.GetAttr().GetPortId()

	// For the case where this port was assigned to a prior vlan, store the
	// vlan member to remove it from cache later.
	member := vlan.memberByPortId(portID)

	mOid := vlan.mgr.NextID()
	vlan.mgr.SetType(fmt.Sprint(mOid), saipb.ObjectType_OBJECT_TYPE_VLAN_MEMBER)
	nid, err := vlan.dataplane.ObjectNID(ctx, &fwdpb.ObjectNIDRequest{
		ContextId: &fwdpb.ContextId{Id: vlan.dataplane.ID()},
		ObjectId:  &fwdpb.ObjectId{Id: fmt.Sprint(portID)},
	})
	if err != nil {
		slog.InfoContext(ctx, "Failed to find NID for port", "port_id", portID, "err", err)
		return nil, err
	}
	vlanReq := fwdconfig.TableEntryAddRequest(vlan.dataplane.ID(), VlanTable).AppendEntry(
		fwdconfig.EntryDesc(fwdconfig.ExactEntry(fwdconfig.PacketFieldBytes(fwdpb.PacketFieldNum_PACKET_FIELD_NUM_PACKET_PORT_INPUT).WithUint64(nid.GetNid())))).Build()
	if r.GetVlanTaggingMode() != saipb.VlanTaggingMode_VLAN_TAGGING_MODE_TAGGED {
		vlanReq.Entries[0].Actions = []*fwdpb.ActionDesc{
			fwdconfig.Action(fwdconfig.EncapAction(fwdpb.PacketHeaderId_PACKET_HEADER_ID_ETHERNET_VLAN)).Build(),
			fwdconfig.Action(fwdconfig.UpdateAction(fwdpb.UpdateType_UPDATE_TYPE_SET, fwdpb.PacketFieldNum_PACKET_FIELD_NUM_VLAN_TAG).WithUint64Value(uint64(vId))).Build(),
		}
	}
	if _, err := vlan.dataplane.TableEntryAdd(ctx, vlanReq); err != nil {
		return nil, err
	}
	// Update the attributes and internal data.
	vlanAttrReq := &saipb.GetVlanAttributeRequest{Oid: vOid, AttrType: []saipb.VlanAttr{saipb.VlanAttr_VLAN_ATTR_MEMBER_LIST}}
	vlanAttrResp := &saipb.GetVlanAttributeResponse{}
	if err := vlan.mgr.PopulateAttributes(vlanAttrReq, vlanAttrResp); err != nil {
		return nil, err
	}
	vlanAttrResp.GetAttr().MemberList = append(vlanAttrResp.GetAttr().MemberList, mOid)
	vlan.mgr.StoreAttributes(vOid, vlanAttrResp.GetAttr())
	vlan.mu.Lock()
	vlan.vlans[vOid][mOid] = &vlanMember{
		Oid:          mOid,
		PortID:       portID,
		Vid:          vId,
		Mode:         r.GetVlanTaggingMode(),
		BridgePortID: r.GetBridgePortId(),
	}
	vlan.mu.Unlock()

	// Fetch the original vlan from the old vlan member and remove the member from that vlan
	if member != nil {
		preVlanOid, _ := vlan.oidByVid(member.Vid)
		vlanAttrReq = &saipb.GetVlanAttributeRequest{Oid: preVlanOid, AttrType: []saipb.VlanAttr{saipb.VlanAttr_VLAN_ATTR_MEMBER_LIST}}
		vlanAttrResp = &saipb.GetVlanAttributeResponse{}
		if err := vlan.mgr.PopulateAttributes(vlanAttrReq, vlanAttrResp); err != nil {
			return nil, err
		}
		newMemList := []uint64{}
		for _, i := range vlanAttrResp.Attr.GetMemberList() {
			if i != member.Oid {
				newMemList = append(newMemList, i)
			}
		}
		vlanAttrResp.GetAttr().MemberList = newMemList
		vlan.mgr.StoreAttributes(preVlanOid, vlanAttrResp.GetAttr())
		// Update internal map.
		vlan.mu.Lock()
		delete(vlan.vlans[preVlanOid], member.Oid)
		vlan.mu.Unlock()
	}
	return &saipb.CreateVlanMemberResponse{Oid: mOid}, nil
}

func (vlan *vlan) RemoveVlanMember(ctx context.Context, r *saipb.RemoveVlanMemberRequest) (*saipb.RemoveVlanMemberResponse, error) {
	vlan.mu.Lock()
	defer vlan.mu.Unlock()

	var member *vlanMember
	var targetVlanOid uint64
	found := false

	for vlanOid, members := range vlan.vlans {
		if m, ok := members[r.GetOid()]; ok {
			member = m
			targetVlanOid = vlanOid
			found = true
			break
		}
	}

	if !found {
		return nil, fmt.Errorf("cannot find member with OID %d", r.GetOid())
	}
	nid, err := vlan.dataplane.ObjectNID(ctx, &fwdpb.ObjectNIDRequest{
		ContextId: &fwdpb.ContextId{Id: vlan.dataplane.ID()},
		ObjectId:  &fwdpb.ObjectId{Id: fmt.Sprint(member.PortID)},
	})
	if err != nil {
		slog.InfoContext(ctx, "Failed to find NID for port", "bridge_port", member.PortID, "err", err)
		return nil, err
	}
	if _, err := vlan.dataplane.TableEntryRemove(ctx, fwdconfig.TableEntryRemoveRequest(vlan.dataplane.ID(), VlanTable).AppendEntry(
		fwdconfig.EntryDesc(fwdconfig.ExactEntry(fwdconfig.PacketFieldBytes(fwdpb.PacketFieldNum_PACKET_FIELD_NUM_PACKET_PORT_INPUT).WithUint64(nid.GetNid())))).Build()); err != nil {
		return nil, err
	}

	delete(vlan.vlans[targetVlanOid], r.GetOid())

	return &saipb.RemoveVlanMemberResponse{}, nil
}

func (vlan *vlan) CreateVlanMembers(ctx context.Context, r *saipb.CreateVlanMembersRequest) (*saipb.CreateVlanMembersResponse, error) {
	resp := &saipb.CreateVlanMembersResponse{}
	for _, req := range r.GetReqs() {
		res, err := attrmgr.InvokeAndSave(ctx, vlan.mgr, vlan.CreateVlanMember, req)
		if err != nil {
			return nil, err
		}
		resp.Resps = append(resp.Resps, res)
	}
	return resp, nil
}

func (vlan *vlan) Reset() {
	slog.Info("resetting vlan")
	vlan.oidByVId = map[uint32]uint64{}
	vlan.vlans = map[uint64]map[uint64]*vlanMember{}
}
