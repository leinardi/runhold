/*
 * This file is part of Runhold.
 *
 * Copyright (c) 2026 Roberto Leinardi
 *
 * Runhold is free software: you can redistribute it and/or modify
 * it under the terms of the GNU General Public License as published by
 * the Free Software Foundation, either version 3 of the License, or
 * (at your option) any later version.
 *
 * Runhold is distributed in the hope that it will be useful,
 * but WITHOUT ANY WARRANTY; without even the implied warranty of
 * MERCHANTABILITY or FITNESS FOR A PARTICULAR PURPOSE.  See the
 * GNU General Public License for more details.
 *
 * You should have received a copy of the GNU General Public License
 * along with Runhold.  If not, see <http://www.gnu.org/licenses/>.
 */

package dockerclient

import (
	"net/netip"
	"reflect"
	"slices"
	"testing"

	"github.com/moby/moby/api/types/container"
	"github.com/moby/moby/api/types/network"
)

// The SDK's addresses and prefixes are netip values now, and a zero one prints as "invalid IP" or
// "invalid Prefix". Where the daemon sent nothing, the inventory has always carried an empty
// string, and a zero value has to keep meaning that.

func TestZeroAddresses_StayEmpty_Ports(t *testing.T) {
	t.Parallel()

	got := formatContainerPorts([]container.PortSummary{
		// Published, but with no host address reported.
		{PrivatePort: 80, PublicPort: 8080, Type: "tcp"},
		{PrivatePort: 443, Type: "tcp"},
		{IP: netip.MustParseAddr("0.0.0.0"), PrivatePort: 80, PublicPort: 8080, Type: "tcp"},
		{IP: netip.MustParseAddr("::"), PrivatePort: 80, PublicPort: 8080, Type: "tcp"},
	})

	want := []string{"80/tcp", "443/tcp", "0.0.0.0:8080->80/tcp", ":::8080->80/tcp"}
	if !slices.Equal(got, want) {
		t.Errorf("ports = %q, want %q", got, want)
	}
}

func TestZeroAddresses_StayEmpty_IPAM(t *testing.T) {
	t.Parallel()

	got := buildIPAMMap(&network.IPAM{
		Driver: "default",
		Config: []network.IPAMConfig{
			{},
			{Subnet: netip.MustParsePrefix("10.20.0.0/16")},
			{
				Subnet:  netip.MustParsePrefix("fd00::/64"),
				Gateway: netip.MustParseAddr("fd00::1"),
			},
		},
	})

	want := map[string]any{
		"driver": "default",
		"configs": []map[string]string{
			{"subnet": "", "gateway": ""},
			{"subnet": "10.20.0.0/16", "gateway": ""},
			{"subnet": "fd00::/64", "gateway": "fd00::1"},
		},
	}

	if !reflect.DeepEqual(got, want) {
		t.Errorf("IPAM = %+v, want %+v", got, want)
	}
}

func TestZeroAddresses_StayEmpty_InsecureRegistryCIDRs(t *testing.T) {
	t.Parallel()

	// engineInfoFixture carries a zero prefix next to 10.0.0.0/8.
	projected := projectEngineInfo(engineInfoFixture(t))

	want := []string{"10.0.0.0/8"}
	if got := projected.RegistryConfig.InsecureRegistryCIDRs; !slices.Equal(got, want) {
		t.Errorf("insecure registry CIDRs = %q, want %q", got, want)
	}
}
