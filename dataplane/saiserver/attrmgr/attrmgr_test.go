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

package attrmgr

import (
	"context"
	"fmt"
	"slices"
	"testing"

	"github.com/google/go-cmp/cmp"
	"github.com/openconfig/gnmi/errdiff"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/reflect/protoreflect"
	"google.golang.org/protobuf/testing/protocmp"

	saipb "github.com/openconfig/lemming/dataplane/proto/sai"
)

func ptrToValue(v protoreflect.Value) *protoreflect.Value {
	return &v
}

func TestInterceptor(t *testing.T) {
	tests := []struct {
		desc        string
		req         any
		attrs       map[string]map[int32]*protoreflect.Value
		handlerResp any
		handlerErr  error
		info        *grpc.UnaryServerInfo
		want        any
		wantErr     string
	}{{
		desc:  "not sai",
		info:  &grpc.UnaryServerInfo{FullMethod: "foo"},
		attrs: map[string]map[int32]*protoreflect.Value{},
	}, {
		desc:       "handler error",
		info:       &grpc.UnaryServerInfo{FullMethod: "/lemming.dataplane.sai.Switch/CreateSwitch"},
		attrs:      map[string]map[int32]*protoreflect.Value{},
		handlerErr: fmt.Errorf("foo"),
		wantErr:    "foo",
	}, {
		desc:  "create request",
		info:  &grpc.UnaryServerInfo{FullMethod: "/lemming.dataplane.sai.Switch/CreateSwitch"},
		attrs: map[string]map[int32]*protoreflect.Value{},
		req: &saipb.CreateSwitchRequest{
			RestartWarm: proto.Bool(true),
		},
		handlerResp: &saipb.CreateSwitchResponse{},
		want: &saipb.CreateSwitchResponse{
			Oid: 1,
		},
	}, {
		desc:  "create request unimplemented",
		info:  &grpc.UnaryServerInfo{FullMethod: "/lemming.dataplane.sai.Switch/CreateSwitch"},
		attrs: map[string]map[int32]*protoreflect.Value{},
		req: &saipb.CreateSwitchRequest{
			RestartWarm: proto.Bool(true),
		},
		handlerErr: status.Error(codes.Unimplemented, "foo"),
		wantErr:    "Unimplemented",
	}, {
		desc:  "create request unimplemented typed nil",
		info:  &grpc.UnaryServerInfo{FullMethod: "/lemming.dataplane.sai.Switch/CreateSwitch"},
		attrs: map[string]map[int32]*protoreflect.Value{},
		req: &saipb.CreateSwitchRequest{
			RestartWarm: proto.Bool(true),
		},
		handlerResp: (*saipb.CreateSwitchResponse)(nil),
		handlerErr:  status.Error(codes.Unimplemented, "foo"),
		wantErr:     "Unimplemented",
	}, {
		desc:  "create request entry",
		info:  &grpc.UnaryServerInfo{FullMethod: "/lemming.dataplane.sai.Route/CreateRoute"},
		attrs: map[string]map[int32]*protoreflect.Value{},
		req: &saipb.CreateRouteEntryRequest{
			Entry: &saipb.RouteEntry{
				SwitchId: 12,
			},
		},
		handlerResp: &saipb.CreateRouteEntryResponse{},
		want:        &saipb.CreateRouteEntryResponse{},
	}, {
		desc: "get request",
		info: &grpc.UnaryServerInfo{FullMethod: "/lemming.dataplane.sai.Switch/GetSwitchAttribute"},
		attrs: map[string]map[int32]*protoreflect.Value{
			"10": {
				int32(saipb.SwitchAttr_SWITCH_ATTR_CPU_PORT):        ptrToValue(protoreflect.ValueOfUint64(100)),
				int32(saipb.SwitchAttr_SWITCH_ATTR_PRE_INGRESS_ACL): ptrToValue(protoreflect.ValueOfUint64(300)),
			},
		},
		req: &saipb.GetSwitchAttributeRequest{
			Oid: 10,
			AttrType: []saipb.SwitchAttr{
				saipb.SwitchAttr_SWITCH_ATTR_CPU_PORT,
				saipb.SwitchAttr_SWITCH_ATTR_PRE_INGRESS_ACL,
			},
		},
		want: &saipb.GetSwitchAttributeResponse{
			Attr: &saipb.SwitchAttribute{
				CpuPort:       proto.Uint64(100),
				PreIngressAcl: proto.Uint64(300),
			},
		},
	}, {
		desc: "stats request",
		info: &grpc.UnaryServerInfo{FullMethod: "/lemming.dataplane.sai.Port/GetPortStats"},
		attrs: map[string]map[int32]*protoreflect.Value{
			"10": {
				int32(saipb.SwitchAttr_SWITCH_ATTR_CPU_PORT): ptrToValue(protoreflect.ValueOfUint64(100)),
			},
		},
		req: &saipb.GetPortStatsRequest{
			Oid: 10,
		},
		want: &saipb.GetPortStatsResponse{},
	}}
	for _, tt := range tests {
		t.Run(tt.desc, func(t *testing.T) {
			mgr := New()
			mgr.attrs = tt.attrs
			got, gotErr := mgr.Interceptor(context.TODO(), tt.req, tt.info, func(context.Context, any) (any, error) {
				return tt.handlerResp, tt.handlerErr
			})
			if diff := errdiff.Check(gotErr, tt.wantErr); diff != "" {
				t.Fatalf("Interceptor() unexpected err: %s", diff)
			}
			if gotErr != nil {
				return
			}
			if d := cmp.Diff(got, tt.want, protocmp.Transform()); d != "" {
				t.Fatalf("Interceptor() failed: diff(-got,+want)\n:%s", d)
			}
		})
	}
}

func TestInvokeAndSave(t *testing.T) {
	tests := []struct {
		desc      string
		req       proto.Message
		rpc       func(context.Context, proto.Message) (proto.Message, error)
		wantAttrs map[string]map[int32]*protoreflect.Value
		wantErr   string
	}{{
		desc: "rpc error",
		rpc: func(context.Context, proto.Message) (proto.Message, error) {
			return nil, fmt.Errorf("foo")
		},
		wantErr: "foo",
	}, {
		desc: "success",
		rpc: func(context.Context, proto.Message) (proto.Message, error) {
			return nil, nil
		},
		req: &saipb.SetPortAttributeRequest{
			Oid:             1,
			AdminState:      proto.Bool(true),
			AdvertisedSpeed: []uint32{},
		},
		wantAttrs: map[string]map[int32]*protoreflect.Value{
			"1": {
				int32(saipb.PortAttr_PORT_ATTR_ADMIN_STATE):      ptrToValue(protoreflect.ValueOfBool(true)),
				int32(saipb.PortAttr_PORT_ATTR_ADVERTISED_SPEED): nil,
			},
		},
	}}
	for _, tt := range tests {
		t.Run(tt.desc, func(t *testing.T) {
			mgr := New()
			_, gotErr := InvokeAndSave(context.Background(), mgr, tt.rpc, tt.req)
			if diff := errdiff.Check(gotErr, tt.wantErr); diff != "" {
				t.Fatalf("InvokeAndSave() unexpected err: %s", diff)
			}
			if gotErr != nil {
				return
			}
			if d := cmp.Diff(mgr.attrs, tt.wantAttrs, protocmp.Transform()); d != "" {
				t.Fatalf("InvokeAndSave() failed: diff(-got,+want)\n:%s", d)
			}
		})
	}
}

func TestGetType(t *testing.T) {
	tests := []struct {
		desc  string
		types map[string]saipb.ObjectType
		id    string
		want  saipb.ObjectType
	}{{
		desc:  "unknown val",
		types: make(map[string]saipb.ObjectType),
		want:  saipb.ObjectType_OBJECT_TYPE_NULL,
	}, {
		desc:  "existing val",
		id:    "1",
		types: map[string]saipb.ObjectType{"1": saipb.ObjectType_OBJECT_TYPE_SWITCH},
		want:  saipb.ObjectType_OBJECT_TYPE_SWITCH,
	}}
	for _, tt := range tests {
		t.Run(tt.desc, func(t *testing.T) {
			mgr := New()
			mgr.idToType = tt.types
			got := mgr.GetType(tt.id)
			if d := cmp.Diff(got, tt.want, protocmp.Transform()); d != "" {
				t.Fatalf("Interceptor() failed: diff(-got,+want)\n:%s", d)
			}
		})
	}
}

func TestGetOIDsByType(t *testing.T) {
	mgr := New()
	mgr.SetType("1", saipb.ObjectType_OBJECT_TYPE_VLAN)
	mgr.SetType("2", saipb.ObjectType_OBJECT_TYPE_BRIDGE_PORT)
	mgr.SetType("3", saipb.ObjectType_OBJECT_TYPE_VLAN)
	mgr.SetType("non-numeric", saipb.ObjectType_OBJECT_TYPE_VLAN)

	got := mgr.GetOIDsByType(saipb.ObjectType_OBJECT_TYPE_VLAN)
	slices.Sort(got)
	want := []uint64{1, 3}
	if d := cmp.Diff(got, want); d != "" {
		t.Fatalf("GetOIDsByType() unexpected diff (-got,+want):\n%s", d)
	}
}

func TestGetUint64SwitchID(t *testing.T) {
	tests := []struct {
		desc     string
		switchID string
		want     uint64
		wantErr  string
	}{{
		desc:    "unset switch ID",
		wantErr: "invalid syntax",
	}, {
		desc:     "non-numeric switch ID",
		switchID: "invalid",
		wantErr:  "invalid syntax",
	}, {
		desc:     "valid switch ID",
		switchID: "42",
		want:     42,
	}}
	for _, tt := range tests {
		t.Run(tt.desc, func(t *testing.T) {
			mgr := New()
			mgr.SetType(tt.switchID, saipb.ObjectType_OBJECT_TYPE_SWITCH)
			got, gotErr := mgr.GetUint64SwitchID()
			if diff := errdiff.Check(gotErr, tt.wantErr); diff != "" {
				t.Fatalf("GetUint64SwitchID() unexpected err: %s", diff)
			}
			if gotErr != nil {
				return
			}
			if got != tt.want {
				t.Errorf("GetUint64SwitchID() = %d, want %d", got, tt.want)
			}
		})
	}
}

func TestInterceptorWarmRestartRemove(t *testing.T) {
	noop := func(context.Context, any) (any, error) { return nil, nil }

	mgr := New()
	// Create switch with RESTART_WARM=true.
	swResp, err := mgr.Interceptor(context.Background(), &saipb.CreateSwitchRequest{
		RestartWarm: proto.Bool(true),
	}, &grpc.UnaryServerInfo{FullMethod: saipb.Switch_CreateSwitch_FullMethodName}, func(context.Context, any) (any, error) {
		return &saipb.CreateSwitchResponse{Oid: 1}, nil
	})
	if err != nil {
		t.Fatalf("CreateSwitch() failed: %v", err)
	}
	swID := swResp.(*saipb.CreateSwitchResponse).GetOid()

	// Create a non-switch object (port) while RESTART_WARM=true.
	portResp, err := mgr.Interceptor(context.Background(), &saipb.CreatePortRequest{
		Switch:     swID,
		AdminState: proto.Bool(true),
	}, &grpc.UnaryServerInfo{FullMethod: saipb.Port_CreatePort_FullMethodName}, func(context.Context, any) (any, error) {
		return &saipb.CreatePortResponse{Oid: 2}, nil
	})
	if err != nil {
		t.Fatalf("CreatePort() failed: %v", err)
	}
	portID := portResp.(*saipb.CreatePortResponse).GetOid()
	if !mgr.Exists(fmt.Sprint(portID)) {
		t.Fatalf("port %d not stored in attrmgr", portID)
	}

	// Non-switch Remove* RPC MUST still delete attributes when RESTART_WARM=true.
	if _, err := mgr.Interceptor(context.Background(), &saipb.RemovePortRequest{
		Oid: portID,
	}, &grpc.UnaryServerInfo{FullMethod: saipb.Port_RemovePort_FullMethodName}, noop); err != nil {
		t.Fatalf("RemovePort() failed: %v", err)
	}
	if mgr.Exists(fmt.Sprint(portID)) {
		t.Errorf("RemovePort() leaked port %d attributes while SWITCH_ATTR_RESTART_WARM=true", portID)
	}

	// RemoveSwitch MUST skip attribute deletion when SWITCH_ATTR_RESTART_WARM=true.
	if _, err := mgr.Interceptor(context.Background(), &saipb.RemoveSwitchRequest{
		Oid: swID,
	}, &grpc.UnaryServerInfo{FullMethod: saipb.Switch_RemoveSwitch_FullMethodName}, noop); err != nil {
		t.Fatalf("RemoveSwitch(warm=true) failed: %v", err)
	}
	if !mgr.Exists(fmt.Sprint(swID)) {
		t.Errorf("RemoveSwitch() deleted switch %d attributes while SWITCH_ATTR_RESTART_WARM=true", swID)
	}

	// Clear RESTART_WARM and verify RemoveSwitch deletes attributes normally.
	if _, err := mgr.Interceptor(context.Background(), &saipb.SetSwitchAttributeRequest{
		Oid:         swID,
		RestartWarm: proto.Bool(false),
	}, &grpc.UnaryServerInfo{FullMethod: saipb.Switch_SetSwitchAttribute_FullMethodName}, noop); err != nil {
		t.Fatalf("SetSwitchAttribute(warm=false) failed: %v", err)
	}
	if _, err := mgr.Interceptor(context.Background(), &saipb.RemoveSwitchRequest{
		Oid: swID,
	}, &grpc.UnaryServerInfo{FullMethod: saipb.Switch_RemoveSwitch_FullMethodName}, noop); err != nil {
		t.Fatalf("RemoveSwitch(warm=false) failed: %v", err)
	}
	if mgr.Exists(fmt.Sprint(swID)) {
		t.Errorf("RemoveSwitch() failed to delete switch %d attributes when SWITCH_ATTR_RESTART_WARM=false", swID)
	}
}
