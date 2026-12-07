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

package tap

import (
	"bytes"
	"errors"
	"net"
	"os"
	"strings"
	"testing"

	"github.com/vishvananda/netlink"

	pktiopb "github.com/openconfig/lemming/dataplane/proto/packetio"
)

type fakeLink struct {
	attrs netlink.LinkAttrs
}

func (f *fakeLink) Attrs() *netlink.LinkAttrs { return &f.attrs }
func (f *fakeLink) Type() string              { return "tuntap" }

func TestNew(t *testing.T) {
	validMAC := []byte{0x52, 0x54, 0x00, 0x12, 0x34, 0x56}
	tests := []struct {
		desc             string
		msg              *pktiopb.HostPortControlMessage
		resolvedName     string
		tapIndexOnAdd    int
		linkAddErr       error
		noQueueFds       bool
		nilFirstFd       bool
		linkByNameErr    error
		setHWAddrErr     error
		wantErrSubstr    string
		wantLinkAddCalls int
		wantSetMACCalls  int
		wantMAC          net.HardwareAddr
		wantName         string
		wantIfIndex      int
		wantFdClosed     bool
	}{{
		desc: "success without mac",
		msg: &pktiopb.HostPortControlMessage{
			Port: &pktiopb.HostPortControlMessage_Netdev{
				Netdev: &pktiopb.NetdevPort{
					Name: "Ethernet1_1_1",
				},
			},
		},
		tapIndexOnAdd:    42,
		wantLinkAddCalls: 1,
		wantSetMACCalls:  0,
		wantIfIndex:      42,
	}, {
		desc: "success with valid mac and fallback ifindex",
		msg: &pktiopb.HostPortControlMessage{
			Port: &pktiopb.HostPortControlMessage_Netdev{
				Netdev: &pktiopb.NetdevPort{
					Name:       "Ethernet1_1_1",
					MacAddress: validMAC,
				},
			},
		},
		wantLinkAddCalls: 1,
		wantSetMACCalls:  1,
		wantMAC:          net.HardwareAddr(validMAC),
		wantIfIndex:      42,
	}, {
		desc: "success with template name resolved by LinkAdd",
		msg: &pktiopb.HostPortControlMessage{
			Port: &pktiopb.HostPortControlMessage_Netdev{
				Netdev: &pktiopb.NetdevPort{
					Name:       "tap%d",
					MacAddress: validMAC,
				},
			},
		},
		resolvedName:     "tap0",
		tapIndexOnAdd:    42,
		wantLinkAddCalls: 1,
		wantSetMACCalls:  1,
		wantMAC:          net.HardwareAddr(validMAC),
		wantName:         "tap0",
		wantIfIndex:      42,
	}, {
		desc: "invalid mac length rejected before LinkAdd",
		msg: &pktiopb.HostPortControlMessage{
			Port: &pktiopb.HostPortControlMessage_Netdev{
				Netdev: &pktiopb.NetdevPort{
					Name:       "Ethernet1_1_1",
					MacAddress: []byte{0x52, 0x54, 0x00},
				},
			},
		},
		wantErrSubstr:    "invalid MAC address",
		wantLinkAddCalls: 0,
	}, {
		desc: "multicast mac rejected before LinkAdd",
		msg: &pktiopb.HostPortControlMessage{
			Port: &pktiopb.HostPortControlMessage_Netdev{
				Netdev: &pktiopb.NetdevPort{
					Name:       "Ethernet1_1_1",
					MacAddress: []byte{0x01, 0x00, 0x5e, 0x00, 0x00, 0x01},
				},
			},
		},
		wantErrSubstr:    "invalid MAC address",
		wantLinkAddCalls: 0,
	}, {
		desc: "broadcast mac rejected before LinkAdd",
		msg: &pktiopb.HostPortControlMessage{
			Port: &pktiopb.HostPortControlMessage_Netdev{
				Netdev: &pktiopb.NetdevPort{
					Name:       "Ethernet1_1_1",
					MacAddress: []byte{0xff, 0xff, 0xff, 0xff, 0xff, 0xff},
				},
			},
		},
		wantErrSubstr:    "invalid MAC address",
		wantLinkAddCalls: 0,
	}, {
		desc: "zero mac rejected before LinkAdd",
		msg: &pktiopb.HostPortControlMessage{
			Port: &pktiopb.HostPortControlMessage_Netdev{
				Netdev: &pktiopb.NetdevPort{
					Name:       "Ethernet1_1_1",
					MacAddress: []byte{0, 0, 0, 0, 0, 0},
				},
			},
		},
		wantErrSubstr:    "invalid MAC address",
		wantLinkAddCalls: 0,
	}, {
		desc: "LinkAdd failure",
		msg: &pktiopb.HostPortControlMessage{
			Port: &pktiopb.HostPortControlMessage_Netdev{
				Netdev: &pktiopb.NetdevPort{
					Name:       "Ethernet1_1_1",
					MacAddress: validMAC,
				},
			},
		},
		linkAddErr:       errors.New("add failed"),
		wantErrSubstr:    "add failed",
		wantLinkAddCalls: 1,
	}, {
		desc: "LinkAdd produces no queue fds",
		msg: &pktiopb.HostPortControlMessage{
			Port: &pktiopb.HostPortControlMessage_Netdev{
				Netdev: &pktiopb.NetdevPort{
					Name: "Ethernet1_1_1",
				},
			},
		},
		noQueueFds:       true,
		wantErrSubstr:    "no queue fds",
		wantLinkAddCalls: 1,
	}, {
		desc: "LinkAdd produces nil first queue fd",
		msg: &pktiopb.HostPortControlMessage{
			Port: &pktiopb.HostPortControlMessage_Netdev{
				Netdev: &pktiopb.NetdevPort{
					Name: "Ethernet1_1_1",
				},
			},
		},
		nilFirstFd:       true,
		wantErrSubstr:    "no queue fds",
		wantLinkAddCalls: 1,
	}, {
		desc: "LinkByName failure closes tap fd",
		msg: &pktiopb.HostPortControlMessage{
			Port: &pktiopb.HostPortControlMessage_Netdev{
				Netdev: &pktiopb.NetdevPort{
					Name:       "Ethernet1_1_1",
					MacAddress: validMAC,
				},
			},
		},
		linkByNameErr:    errors.New("not found"),
		wantErrSubstr:    "failed to look up tap interface",
		wantLinkAddCalls: 1,
		wantFdClosed:     true,
	}, {
		desc: "LinkSetHardwareAddr failure closes tap fd",
		msg: &pktiopb.HostPortControlMessage{
			Port: &pktiopb.HostPortControlMessage_Netdev{
				Netdev: &pktiopb.NetdevPort{
					Name:       "Ethernet1_1_1",
					MacAddress: validMAC,
				},
			},
		},
		setHWAddrErr:     errors.New("permission denied"),
		wantErrSubstr:    "failed to set MAC address",
		wantLinkAddCalls: 1,
		wantSetMACCalls:  1,
		wantMAC:          net.HardwareAddr(validMAC),
		wantFdClosed:     true,
	}}

	for _, tt := range tests {
		t.Run(tt.desc, func(t *testing.T) {
			origAdd, origByName, origSetHW := linkAdd, linkByName, linkSetHardwareAddr
			t.Cleanup(func() {
				linkAdd = origAdd
				linkByName = origByName
				linkSetHardwareAddr = origSetHW
			})

			var (
				addCalls    int
				setMACCalls int
				gotMAC      net.HardwareAddr
				gotLinkName string
				createdFd   *os.File
			)

			linkAdd = func(l netlink.Link) error {
				addCalls++
				if tt.linkAddErr != nil {
					return tt.linkAddErr
				}
				tun, ok := l.(*netlink.Tuntap)
				if !ok {
					t.Fatalf("expected *netlink.Tuntap, got %T", l)
				}
				if tt.resolvedName != "" {
					tun.Name = tt.resolvedName
				}
				tun.Index = tt.tapIndexOnAdd
				if tt.nilFirstFd {
					tun.Fds = []*os.File{nil}
				} else if !tt.noQueueFds {
					r, w, err := os.Pipe()
					if err != nil {
						t.Fatalf("os.Pipe() failed: %v", err)
					}
					t.Cleanup(func() {
						_ = r.Close()
						_ = w.Close()
					})
					createdFd = r
					tun.Fds = []*os.File{r}
				}
				return nil
			}
			linkByName = func(name string) (netlink.Link, error) {
				gotLinkName = name
				if tt.linkByNameErr != nil {
					return nil, tt.linkByNameErr
				}
				return &fakeLink{attrs: netlink.LinkAttrs{Name: name, Index: 42}}, nil
			}
			linkSetHardwareAddr = func(l netlink.Link, hwaddr net.HardwareAddr) error {
				setMACCalls++
				gotMAC = hwaddr
				if l.Attrs().Index != 42 {
					t.Errorf("LinkSetHardwareAddr link index = %d, want 42", l.Attrs().Index)
				}
				return tt.setHWAddrErr
			}

			wantName := tt.wantName
			if wantName == "" {
				wantName = tt.msg.GetNetdev().GetName()
			}
			got, err := New(tt.msg)
			if tt.wantErrSubstr != "" {
				if err == nil {
					t.Fatalf("New() succeeded, want error containing %q", tt.wantErrSubstr)
				}
				if !strings.Contains(err.Error(), tt.wantErrSubstr) {
					t.Fatalf("New() error = %q, want substring %q", err.Error(), tt.wantErrSubstr)
				}
			} else {
				if err != nil {
					t.Fatalf("New() unexpected error: %v", err)
				}
				ti, ok := got.(*TapInterface)
				if !ok {
					t.Fatalf("New() returned %T, want *TapInterface", got)
				}
				if ti.IfIndex() != tt.wantIfIndex {
					t.Errorf("IfIndex() = %d, want %d", ti.IfIndex(), tt.wantIfIndex)
				}
				if ti.name != wantName {
					t.Errorf("name = %q, want %q", ti.name, wantName)
				}
			}

			if addCalls != tt.wantLinkAddCalls {
				t.Errorf("linkAdd calls = %d, want %d", addCalls, tt.wantLinkAddCalls)
			}
			if setMACCalls != tt.wantSetMACCalls {
				t.Errorf("linkSetHardwareAddr calls = %d, want %d", setMACCalls, tt.wantSetMACCalls)
			}
			if tt.wantMAC != nil {
				if !bytes.Equal(gotMAC, tt.wantMAC) {
					t.Errorf("MAC = %s, want %s", gotMAC, tt.wantMAC)
				}
				if gotLinkName != wantName {
					t.Errorf("linkByName called with %q, want %q", gotLinkName, wantName)
				}
			}
			if tt.wantFdClosed {
				if createdFd == nil {
					t.Fatal("expected tap fd to have been created")
				}
				if closeErr := createdFd.Close(); !errors.Is(closeErr, os.ErrClosed) {
					t.Errorf("expected tap fd to be closed on error, got Close() err = %v", closeErr)
				}
			}
		})
	}
}
