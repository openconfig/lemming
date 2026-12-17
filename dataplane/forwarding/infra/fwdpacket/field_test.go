// Copyright 2022 Google LLC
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

package fwdpacket

import (
	"slices"
	"testing"

	fwdpb "github.com/openconfig/lemming/proto/forwarding"
)

// TestFieldID tests the packet FieldID
func TestFieldID(t *testing.T) {
	tests := []struct {
		fieldID *fwdpb.PacketFieldId
		want    FieldID
	}{
		// FieldID using a packet field number.
		{
			fieldID: &fwdpb.PacketFieldId{
				Field: &fwdpb.PacketField{
					FieldNum: fwdpb.PacketFieldNum_PACKET_FIELD_NUM_IP_PROTO,
					Instance: 10,
				}},
			want: FieldID{
				Instance: 10,
				Num:      fwdpb.PacketFieldNum_PACKET_FIELD_NUM_IP_PROTO,
			},
		},
		// FieldID using a UDF with a non-zero offset.
		{
			fieldID: &fwdpb.PacketFieldId{
				Bytes: &fwdpb.PacketBytes{
					HeaderGroup: fwdpb.PacketHeaderGroup_PACKET_HEADER_GROUP_L2,
					Instance:    10,
					Offset:      5,
					Size:        1,
				}},
			want: FieldID{
				IsUDF:    true,
				Instance: 10,
				Header:   fwdpb.PacketHeaderGroup_PACKET_HEADER_GROUP_L2,
				Size:     1,
				Offset:   5,
			},
		},
		// FieldID using a UDF with a zero offset.
		{
			fieldID: &fwdpb.PacketFieldId{
				Bytes: &fwdpb.PacketBytes{
					HeaderGroup: fwdpb.PacketHeaderGroup_PACKET_HEADER_GROUP_L2,
					Instance:    10,
					Offset:      0,
					Size:        1,
				}},
			want: FieldID{
				IsUDF:    true,
				Instance: 10,
				Header:   fwdpb.PacketHeaderGroup_PACKET_HEADER_GROUP_L2,
				Size:     1,
			},
		},
	}

	for _, test := range tests {
		if got := NewFieldID(test.fieldID); got != test.want {
			t.Errorf("NewFieldID(%v) = %+v; want %+v.", test.fieldID, got, test.want)
		}
	}
}

type stubParser struct {
	maxSizes map[FieldID]int
}

func (s stubParser) New(fwdpb.PacketHeaderId, []byte) (Packet, error) { return nil, nil }
func (s stubParser) Validate(FieldID, int) error                      { return nil }
func (s stubParser) MaxSize(id FieldID) int                           { return s.maxSizes[id] }

func TestAppendPad(t *testing.T) {
	prev := parser
	t.Cleanup(func() { parser = prev })

	id4 := NewFieldIDFromNum(fwdpb.PacketFieldNum_PACKET_FIELD_NUM_IP_PROTO, 0)
	id2 := NewFieldIDFromNum(fwdpb.PacketFieldNum_PACKET_FIELD_NUM_ETHER_TYPE, 0)
	Register(stubParser{
		maxSizes: map[FieldID]int{
			id4: 4,
			id2: 2,
		},
	})

	tests := []struct {
		name  string
		dst   []byte
		id    FieldID
		field []byte
		want  []byte
	}{
		{
			name:  "short_field_left_padded",
			dst:   []byte{0xaa},
			id:    id4,
			field: []byte{0x01, 0x02},
			want:  []byte{0xaa, 0x00, 0x00, 0x01, 0x02},
		},
		{
			name:  "exact_size_field",
			dst:   []byte{0xaa},
			id:    id2,
			field: []byte{0x08, 0x00},
			want:  []byte{0xaa, 0x08, 0x00},
		},
		{
			name:  "empty_field_full_zero_pad",
			dst:   nil,
			id:    id4,
			field: nil,
			want:  []byte{0x00, 0x00, 0x00, 0x00},
		},
		{
			name:  "oversized_field_appended_raw",
			dst:   []byte{0xbb},
			id:    id2,
			field: []byte{0x01, 0x02, 0x03},
			want:  []byte{0xbb, 0x01, 0x02, 0x03},
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			// Ensure preallocated capacity with non-zero trailing bytes is zeroed by clear().
			dst := make([]byte, len(tc.dst), len(tc.dst)+8)
			copy(dst, tc.dst)
			for i := len(tc.dst); i < cap(dst); i++ {
				dst[:cap(dst)][i] = 0xff
			}
			got := AppendPad(dst, tc.id, tc.field)
			if !slices.Equal(got, tc.want) {
				t.Errorf("AppendPad(%x, %v, %x) = %x, want %x", tc.dst, tc.id, tc.field, got, tc.want)
			}
		})
	}

	t.Run("nil_dst_short_field", func(t *testing.T) {
		got := AppendPad(nil, id4, []byte{0x01, 0x02})
		want := []byte{0x00, 0x00, 0x01, 0x02}
		if !slices.Equal(got, want) {
			t.Errorf("AppendPad(nil, %v, 0102) = %x, want %x", id4, got, want)
		}
	})
}
