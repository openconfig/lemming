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
	"log/slog"
	"slices"
	"sync"

	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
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
	ri        *routerInterface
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
	vlan.mu.Lock()
	defer vlan.mu.Unlock()
	for v, o := range vlan.oidByVId {
		if o == oid {
			return v, nil
		}
	}
	return 0, fmt.Errorf("cannot find VLAN with OID %d", oid)
}

func (vlan *vlan) membersForVlanLocked(vlanOID uint64) []*vlanMember {
	membersMap := vlan.vlans[vlanOID]
	members := make([]*vlanMember, 0, len(membersMap))
	for _, m := range membersMap {
		cp := *m
		members = append(members, &cp)
	}
	slices.SortFunc(members, func(a, b *vlanMember) int {
		if a.Oid < b.Oid {
			return -1
		}
		if a.Oid > b.Oid {
			return 1
		}
		return 0
	})
	return members
}

func (vlan *vlan) membersForVlan(vlanOID uint64) []*vlanMember {
	vlan.mu.Lock()
	defer vlan.mu.Unlock()
	return vlan.membersForVlanLocked(vlanOID)
}

func (vlan *vlan) untaggedMemberByPortId(oid uint64) *vlanMember {
	vlan.mu.Lock()
	defer vlan.mu.Unlock()
	for _, v := range vlan.vlans {
		for _, member := range v {
			if member.PortID == oid && member.Mode != saipb.VlanTaggingMode_VLAN_TAGGING_MODE_TAGGED {
				return member
			}
		}
	}
	return nil
}

func (vlan *vlan) hasMember(vlanOID, portID uint64) bool {
	vlan.mu.Lock()
	defer vlan.mu.Unlock()
	for _, m := range vlan.vlans[vlanOID] {
		if m.PortID == portID {
			return true
		}
	}
	return false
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
	vlan.mu.Lock()
	vlan.vlans[id] = map[uint64]*vlanMember{}
	vlan.oidByVId[r.GetVlanId()] = id
	vlan.mu.Unlock()
	floodID := fmt.Sprintf("vlan_flood_%d", r.GetVlanId())
	if _, err := vlan.dataplane.PortCreate(ctx, &fwdpb.PortCreateRequest{
		ContextId: &fwdpb.ContextId{Id: vlan.dataplane.ID()},
		Port:      &fwdpb.PortDesc{PortType: fwdpb.PortType_PORT_TYPE_AGGREGATE_PORT, PortId: &fwdpb.PortId{ObjectId: &fwdpb.ObjectId{Id: floodID}}},
	}); err != nil {
		return nil, err
	}
	if _, err := vlan.dataplane.PortUpdate(ctx, &fwdpb.PortUpdateRequest{
		ContextId: &fwdpb.ContextId{Id: vlan.dataplane.ID()},
		PortId:    &fwdpb.PortId{ObjectId: &fwdpb.ObjectId{Id: floodID}},
		Update:    &fwdpb.PortUpdateDesc{Port: &fwdpb.PortUpdateDesc_AggregateAlgo{AggregateAlgo: &fwdpb.AggregatePortAlgorithmUpdateDesc{Hash: fwdpb.AggregateHashAlgorithm_AGGREGATE_HASH_ALGORITHM_FLOOD}}},
	}); err != nil {
		return nil, err
	}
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
	if _, err := vlan.dataplane.ObjectDelete(ctx, &fwdpb.ObjectDeleteRequest{
		ContextId: &fwdpb.ContextId{Id: vlan.dataplane.ID()},
		ObjectId:  &fwdpb.ObjectId{Id: fmt.Sprintf("vlan_flood_%d", vId)},
	}); err != nil {
		return nil, err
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
	if vlan.hasMember(vOid, portID) {
		return nil, status.Errorf(codes.AlreadyExists, "port %d is already a member of vlan %d", portID, vOid)
	}

	// Only untagged ports have a single default/native VLAN and migrate between VLANs.
	var prevUntagged *vlanMember
	if r.GetVlanTaggingMode() != saipb.VlanTaggingMode_VLAN_TAGGING_MODE_TAGGED {
		prevUntagged = vlan.untaggedMemberByPortId(portID)
	}

	mOid := vlan.mgr.NextID()
	nid, err := vlan.dataplane.ObjectNID(ctx, &fwdpb.ObjectNIDRequest{
		ContextId: &fwdpb.ContextId{Id: vlan.dataplane.ID()},
		ObjectId:  &fwdpb.ObjectId{Id: fmt.Sprint(portID)},
	})
	if err != nil {
		slog.InfoContext(ctx, "Failed to find NID for port", "port_id", portID, "err", err)
		return nil, err
	}

	vlanAttrReq := &saipb.GetVlanAttributeRequest{Oid: vOid, AttrType: []saipb.VlanAttr{saipb.VlanAttr_VLAN_ATTR_MEMBER_LIST}}
	vlanAttrResp := &saipb.GetVlanAttributeResponse{}
	if err := vlan.mgr.PopulateAttributes(vlanAttrReq, vlanAttrResp); err != nil {
		return nil, err
	}
	oldMemberList := slices.Clone(vlanAttrResp.GetAttr().GetMemberList())

	// Evict prior untagged membership BEFORE programming/adding the new VLAN member so
	// onVlanMemberRemoved on prevUntagged never removes the inputIfaceTable binding for the new VLAN's RIF.
	var preVlanOid uint64
	var oldPreMemberList []uint64
	if prevUntagged != nil {
		preVlanOid, _ = vlan.oidByVid(prevUntagged.Vid)
		preAttrReq := &saipb.GetVlanAttributeRequest{Oid: preVlanOid, AttrType: []saipb.VlanAttr{saipb.VlanAttr_VLAN_ATTR_MEMBER_LIST}}
		preAttrResp := &saipb.GetVlanAttributeResponse{}
		if err := vlan.mgr.PopulateAttributes(preAttrReq, preAttrResp); err != nil {
			return nil, err
		}
		oldPreMemberList = slices.Clone(preAttrResp.GetAttr().GetMemberList())
		newMemList := make([]uint64, 0, len(oldPreMemberList))
		for _, i := range oldPreMemberList {
			if i != prevUntagged.Oid {
				newMemList = append(newMemList, i)
			}
		}
		preAttrResp.GetAttr().MemberList = newMemList
		vlan.mgr.StoreAttributes(preVlanOid, preAttrResp.GetAttr())
		vlan.mu.Lock()
		delete(vlan.vlans[preVlanOid], prevUntagged.Oid)
		oldRemaining := vlan.membersForVlanLocked(preVlanOid)
		vlan.mu.Unlock()
		if vlan.ri != nil {
			vlan.ri.onVlanMemberRemoved(ctx, preVlanOid, prevUntagged, oldRemaining)
		}
		if err := vlan.updateFloodMember(ctx, prevUntagged.Vid, portID, false); err != nil {
			return nil, err
		}
	}

	restorePrevUntagged := func(restoreVlanTable bool) {
		if prevUntagged == nil {
			return
		}
		if restoreVlanTable {
			restoreReq := fwdconfig.TableEntryAddRequest(vlan.dataplane.ID(), VlanTable).AppendEntry(
				fwdconfig.EntryDesc(fwdconfig.ExactEntry(fwdconfig.PacketFieldBytes(fwdpb.PacketFieldNum_PACKET_FIELD_NUM_PACKET_PORT_INPUT).WithUint64(nid.GetNid())))).Build()
			restoreReq.Entries[0].Actions = []*fwdpb.ActionDesc{
				fwdconfig.Action(fwdconfig.EncapAction(fwdpb.PacketHeaderId_PACKET_HEADER_ID_ETHERNET_VLAN)).Build(),
				fwdconfig.Action(fwdconfig.UpdateAction(fwdpb.UpdateType_UPDATE_TYPE_SET, fwdpb.PacketFieldNum_PACKET_FIELD_NUM_VLAN_TAG).WithValue(binary.BigEndian.AppendUint16(nil, uint16(prevUntagged.Vid)))).Build(),
			}
			_, _ = vlan.dataplane.TableEntryAdd(ctx, restoreReq)
		}
		vlan.mgr.StoreAttributes(preVlanOid, &saipb.VlanAttribute{MemberList: oldPreMemberList})
		vlan.mu.Lock()
		vlan.vlans[preVlanOid][prevUntagged.Oid] = prevUntagged
		restoredMembers := vlan.membersForVlanLocked(preVlanOid)
		vlan.mu.Unlock()
		if vlan.ri != nil {
			_ = vlan.ri.onVlanMemberAdded(ctx, preVlanOid, prevUntagged, restoredMembers)
		}
		_ = vlan.updateFloodMember(ctx, prevUntagged.Vid, portID, true)
	}

	// Program VlanTable when adding an untagged member or the first tagged membership
	// (so an untagged native VLAN entry is not overwritten by subsequent tagged memberships).
	programVlanTable := r.GetVlanTaggingMode() != saipb.VlanTaggingMode_VLAN_TAGGING_MODE_TAGGED || vlan.untaggedMemberByPortId(portID) == nil
	if programVlanTable {
		vlanReq := fwdconfig.TableEntryAddRequest(vlan.dataplane.ID(), VlanTable).AppendEntry(
			fwdconfig.EntryDesc(fwdconfig.ExactEntry(fwdconfig.PacketFieldBytes(fwdpb.PacketFieldNum_PACKET_FIELD_NUM_PACKET_PORT_INPUT).WithUint64(nid.GetNid())))).Build()
		if r.GetVlanTaggingMode() != saipb.VlanTaggingMode_VLAN_TAGGING_MODE_TAGGED {
			vlanReq.Entries[0].Actions = []*fwdpb.ActionDesc{
				fwdconfig.Action(fwdconfig.EncapAction(fwdpb.PacketHeaderId_PACKET_HEADER_ID_ETHERNET_VLAN)).Build(),
				fwdconfig.Action(fwdconfig.UpdateAction(fwdpb.UpdateType_UPDATE_TYPE_SET, fwdpb.PacketFieldNum_PACKET_FIELD_NUM_VLAN_TAG).WithValue(binary.BigEndian.AppendUint16(nil, uint16(vId)))).Build(),
			}
		}
		if _, err := vlan.dataplane.TableEntryAdd(ctx, vlanReq); err != nil {
			restorePrevUntagged(false)
			return nil, err
		}
	}
	// Update the attributes and internal data.
	vlanAttrResp.GetAttr().MemberList = append(vlanAttrResp.GetAttr().MemberList, mOid)
	vlan.mgr.StoreAttributes(vOid, vlanAttrResp.GetAttr())
	newMember := &vlanMember{
		Oid:          mOid,
		PortID:       portID,
		Vid:          vId,
		Mode:         r.GetVlanTaggingMode(),
		BridgePortID: r.GetBridgePortId(),
	}
	vlan.mu.Lock()
	vlan.vlans[vOid][mOid] = newMember
	newMembers := vlan.membersForVlanLocked(vOid)
	vlan.mu.Unlock()

	if vlan.ri != nil {
		if err := vlan.ri.onVlanMemberAdded(ctx, vOid, newMember, newMembers); err != nil {
			vlan.mu.Lock()
			delete(vlan.vlans[vOid], mOid)
			vlan.mu.Unlock()
			vlan.mgr.StoreAttributes(vOid, &saipb.VlanAttribute{MemberList: oldMemberList})
			if prevUntagged != nil {
				restorePrevUntagged(programVlanTable)
			} else if programVlanTable {
				_, _ = vlan.dataplane.TableEntryRemove(ctx, fwdconfig.TableEntryRemoveRequest(vlan.dataplane.ID(), VlanTable).AppendEntry(
					fwdconfig.EntryDesc(fwdconfig.ExactEntry(fwdconfig.PacketFieldBytes(fwdpb.PacketFieldNum_PACKET_FIELD_NUM_PACKET_PORT_INPUT).WithUint64(nid.GetNid())))).Build())
			}
			return nil, err
		}
	}

	if programVlanTable {
		var outputs []*fwdpb.ActionDesc
		if r.GetVlanTaggingMode() == saipb.VlanTaggingMode_VLAN_TAGGING_MODE_UNTAGGED || r.GetVlanTaggingMode() == saipb.VlanTaggingMode_VLAN_TAGGING_MODE_PRIORITY_TAGGED {
			outputs = []*fwdpb.ActionDesc{fwdconfig.Action(fwdconfig.DecapAction(fwdpb.PacketHeaderId_PACKET_HEADER_ID_ETHERNET_VLAN)).Build()}
		}
		if _, err := vlan.dataplane.PortUpdate(ctx, &fwdpb.PortUpdateRequest{
			ContextId: &fwdpb.ContextId{Id: vlan.dataplane.ID()},
			PortId:    &fwdpb.PortId{ObjectId: &fwdpb.ObjectId{Id: fmt.Sprint(portID)}},
			Update:    &fwdpb.PortUpdateDesc{Port: &fwdpb.PortUpdateDesc_Kernel{Kernel: &fwdpb.KernelPortUpdateDesc{Inputs: getPreIngressPipeline(), Outputs: outputs}}},
		}); err != nil {
			return nil, err
		}
	}
	if err := vlan.updateFloodMember(ctx, vId, portID, true); err != nil {
		return nil, err
	}
	floodReq := fwdconfig.TableEntryAddRequest(vlan.dataplane.ID(), FloodTable).AppendEntry(
		fwdconfig.EntryDesc(fwdconfig.ExactEntry(
			fwdconfig.PacketFieldBytes(fwdpb.PacketFieldNum_PACKET_FIELD_NUM_VLAN_TAG).WithBytes(binary.BigEndian.AppendUint16(nil, uint16(vId))),
			fwdconfig.PacketFieldBytes(fwdpb.PacketFieldNum_PACKET_FIELD_NUM_PACKET_ACTION).WithBytes([]byte{1}),
		)),
		fwdconfig.TransmitAction(fmt.Sprintf("vlan_flood_%d", vId)),
		fwdconfig.BridgeLearnAction(FDBTable),
		fwdconfig.LookupAction(FDBTable),
	).Build()
	if _, err := vlan.dataplane.TableEntryAdd(ctx, floodReq); err != nil {
		return nil, err
	}

	vlan.mgr.SetType(fmt.Sprint(mOid), saipb.ObjectType_OBJECT_TYPE_VLAN_MEMBER)
	return &saipb.CreateVlanMemberResponse{Oid: mOid}, nil
}

func (vlan *vlan) RemoveVlanMember(ctx context.Context, r *saipb.RemoveVlanMemberRequest) (*saipb.RemoveVlanMemberResponse, error) {
	vlan.mu.Lock()

	var member *vlanMember
	var targetVlanOid uint64
	found := false

	for vlanOid, members := range vlan.vlans {
		if m, ok := members[r.GetOid()]; ok {
			cp := *m
			member = &cp
			targetVlanOid = vlanOid
			found = true
			break
		}
	}

	if !found {
		vlan.mu.Unlock()
		return nil, fmt.Errorf("cannot find member with OID %d", r.GetOid())
	}
	vlan.mu.Unlock()

	if member.Mode != saipb.VlanTaggingMode_VLAN_TAGGING_MODE_TAGGED {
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
	}

	if err := vlan.updateFloodMember(ctx, member.Vid, member.PortID, false); err != nil {
		return nil, err
	}

	vlan.mu.Lock()
	delete(vlan.vlans[targetVlanOid], r.GetOid())
	remaining := vlan.membersForVlanLocked(targetVlanOid)
	vlan.mu.Unlock()

	if vlan.ri != nil {
		vlan.ri.onVlanMemberRemoved(ctx, targetVlanOid, member, remaining)
	}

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

func (vlan *vlan) updateFloodMember(ctx context.Context, vid uint32, portID uint64, add bool) error {
	pid := &fwdpb.PortId{ObjectId: &fwdpb.ObjectId{Id: fmt.Sprint(portID)}}
	upd := &fwdpb.PortUpdateDesc{Port: &fwdpb.PortUpdateDesc_AggregateDel{AggregateDel: &fwdpb.AggregatePortRemoveMemberUpdateDesc{PortId: pid}}}
	if add {
		upd = &fwdpb.PortUpdateDesc{Port: &fwdpb.PortUpdateDesc_AggregateAdd{AggregateAdd: &fwdpb.AggregatePortAddMemberUpdateDesc{PortId: pid, InstanceCount: 1}}}
	}
	_, err := vlan.dataplane.PortUpdate(ctx, &fwdpb.PortUpdateRequest{
		ContextId: &fwdpb.ContextId{Id: vlan.dataplane.ID()},
		PortId:    &fwdpb.PortId{ObjectId: &fwdpb.ObjectId{Id: fmt.Sprintf("vlan_flood_%d", vid)}},
		Update:    upd,
	})
	return err
}

func (vlan *vlan) Reset() {
	slog.Info("resetting vlan")
	vlan.oidByVId = map[uint32]uint64{}
	vlan.vlans = map[uint64]map[uint64]*vlanMember{}
}
