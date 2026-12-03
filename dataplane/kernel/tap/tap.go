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

package tap

import (
	"bytes"
	"fmt"
	"net"
	"os"

	"github.com/vishvananda/netlink"

	"github.com/openconfig/lemming/dataplane/kernel"
	pktiopb "github.com/openconfig/lemming/dataplane/proto/packetio"
	"github.com/openconfig/lemming/dataplane/standalone/pkthandler/pktiohandler"
)

var (
	linkAdd             = netlink.LinkAdd
	linkByName          = netlink.LinkByName
	linkSetHardwareAddr = netlink.LinkSetHardwareAddr
)

func closeTapFds(fds []*os.File) {
	for _, fd := range fds {
		if fd != nil {
			_ = fd.Close()
		}
	}
}

// New creates a new tap interface.
func New(msg *pktiopb.HostPortControlMessage) (pktiohandler.PortIO, error) {
	name := msg.GetNetdev().GetName()
	var mac net.HardwareAddr
	if rawMAC := msg.GetNetdev().GetMacAddress(); len(rawMAC) > 0 {
		var zeroMAC [6]byte
		if len(rawMAC) != len(zeroMAC) || rawMAC[0]&0x01 != 0 || bytes.Equal(rawMAC, zeroMAC[:]) {
			return nil, fmt.Errorf("invalid MAC address %x for tap interface %q", rawMAC, name)
		}
		mac = net.HardwareAddr(bytes.Clone(rawMAC))
	}

	tap := &netlink.Tuntap{
		LinkAttrs: netlink.LinkAttrs{
			Name: name,
		},
		Mode:       netlink.TUNTAP_MODE_TAP,
		Flags:      netlink.TUNTAP_MULTI_QUEUE_DEFAULTS,
		NonPersist: true,
		Queues:     1,
	}
	if err := linkAdd(tap); err != nil {
		return nil, err
	}
	if len(tap.Fds) == 0 || tap.Fds[0] == nil {
		closeTapFds(tap.Fds)
		return nil, fmt.Errorf("tap interface %q created with no queue fds", tap.Name)
	}
	ifIndex := tap.Index
	if len(mac) > 0 {
		l, err := linkByName(tap.Name)
		if err != nil {
			closeTapFds(tap.Fds)
			return nil, fmt.Errorf("failed to look up tap interface %q: %w", tap.Name, err)
		}
		if err := linkSetHardwareAddr(l, mac); err != nil {
			closeTapFds(tap.Fds)
			return nil, fmt.Errorf("failed to set MAC address %s on tap interface %q: %w", mac, tap.Name, err)
		}
		if ifIndex == 0 {
			ifIndex = l.Attrs().Index
		}
	}
	return &TapInterface{
		name:    tap.Name,
		File:    tap.Fds[0],
		ifIndex: ifIndex,
	}, nil
}

// TapInterface is Linux tap interface.
type TapInterface struct {
	name string
	*os.File
	ifIndex int
}

// Delete deletes the tap interface.
func (t *TapInterface) Delete() error {
	l, err := netlink.LinkByName(t.name)
	if err != nil {
		return err
	}
	return netlink.LinkDel(l)
}

func (t *TapInterface) Write(frame []byte, _ *kernel.PacketMetadata) (int, error) {
	return t.File.Write(frame)
}

func (t *TapInterface) IfIndex() int {
	return t.ifIndex
}

func (t *TapInterface) SetAdminState(up bool) error {
	l, err := netlink.LinkByName(t.name)
	if err != nil {
		return err
	}
	if up {
		return netlink.LinkSetUp(l)
	}
	return netlink.LinkSetDown(l)
}

func init() {
	pktiohandler.Register(pktiopb.PortType_PORT_TYPE_NETDEV, New)
}
