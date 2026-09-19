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

package clientip_test

import (
	"context"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"testing"

	"github.com/leinardi/runhold/internal/clientip"
)

func newResolver(t *testing.T, cidrs ...string) *clientip.Resolver {
	t.Helper()

	prefixes, err := clientip.ParsePrefixes(cidrs)
	if err != nil {
		t.Fatalf("ParsePrefixes(%v): %v", cidrs, err)
	}

	return clientip.New(prefixes)
}

func request(remoteAddr string, forwardedFor ...string) *http.Request {
	req := httptest.NewRequestWithContext(context.Background(), http.MethodGet, "/", http.NoBody)
	req.RemoteAddr = remoteAddr

	for _, value := range forwardedFor {
		req.Header.Add(clientip.ForwardedForHeader, value)
	}

	return req
}

func TestClientAddr(t *testing.T) {
	t.Parallel()

	resolver := newResolver(t, "10.0.0.0/24", "fd00::/64")

	cases := []struct {
		name         string
		resolver     *clientip.Resolver
		remoteAddr   string
		forwardedFor []string
		want         string
	}{
		{
			"untrusted_peer_ignores_header",
			resolver,
			"198.51.100.7:4000",
			[]string{"203.0.113.9"},
			"198.51.100.7",
		},
		{
			"no_trust_configured",
			clientip.New(nil),
			"10.0.0.2:4000",
			[]string{"203.0.113.9"},
			"10.0.0.2",
		},
		{"nil_resolver_trusts_nobody", nil, "10.0.0.2:4000", []string{"203.0.113.9"}, "10.0.0.2"},
		{"trusted_peer_no_header", resolver, "10.0.0.2:4000", nil, "10.0.0.2"},
		{"trusted_peer_one_hop", resolver, "10.0.0.2:4000", []string{"203.0.113.9"}, "203.0.113.9"},
		{
			// The client wrote 1.2.3.4 itself; the proxy appended the address it actually saw.
			"spoofed_left_entries_ignored", resolver, "10.0.0.2:4000",
			[]string{"1.2.3.4, 203.0.113.9"},
			"203.0.113.9",
		},
		{
			"chained_trusted_proxies", resolver, "10.0.0.2:4000",
			[]string{"203.0.113.9, 10.0.0.3"},
			"203.0.113.9",
		},
		{
			"repeated_header_lines", resolver, "10.0.0.2:4000",
			[]string{"1.2.3.4", "203.0.113.9, 10.0.0.3"},
			"203.0.113.9",
		},
		{"all_hops_trusted", resolver, "10.0.0.2:4000", []string{"10.0.0.4, 10.0.0.3"}, "10.0.0.4"},
		{
			"unparseable_hop_stops_walk",
			resolver,
			"10.0.0.2:4000",
			[]string{"garbage, 10.0.0.3"},
			"10.0.0.3",
		},
		{"ipv6_peer_trusted", resolver, "[fd00::1]:4000", []string{"2001:db8::5"}, "2001:db8::5"},
		{
			"ipv4_mapped_peer",
			resolver,
			"[::ffff:10.0.0.2]:4000",
			[]string{"203.0.113.9"},
			"203.0.113.9",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			got, ok := tc.resolver.ClientAddr(request(tc.remoteAddr, tc.forwardedFor...))
			if !ok {
				t.Fatalf("ClientAddr ok = false")
			}

			if got != netip.MustParseAddr(tc.want) {
				t.Errorf("ClientAddr = %s, want %s", got, tc.want)
			}
		})
	}
}

func TestClientAddr_UnparseableRemoteAddr(t *testing.T) {
	t.Parallel()

	_, ok := newResolver(t, "0.0.0.0/0").ClientAddr(request("not-an-address", "203.0.113.9"))
	if ok {
		t.Error("ClientAddr ok = true for an unparseable RemoteAddr")
	}
}

func TestPeerTrusted(t *testing.T) {
	t.Parallel()

	resolver := newResolver(t, "10.0.0.0/24")

	cases := map[string]bool{
		"10.0.0.2:4000":          true,
		"10.0.1.2:4000":          false,
		"[::ffff:10.0.0.2]:4000": true,
		"not-an-address":         false,
	}

	for remoteAddr, want := range cases {
		if got := resolver.PeerTrusted(request(remoteAddr)); got != want {
			t.Errorf("PeerTrusted(%q) = %v, want %v", remoteAddr, got, want)
		}
	}
}

func TestParsePrefixes_RejectsBareAddress(t *testing.T) {
	t.Parallel()

	_, err := clientip.ParsePrefixes([]string{"10.0.0.1"})
	if err == nil {
		t.Error("ParsePrefixes accepted a bare address, want an error")
	}
}

func TestLimitKey(t *testing.T) {
	t.Parallel()

	resolver := newResolver(t, "10.0.0.0/24")

	cases := map[string]struct {
		remoteAddr, forwardedFor, want string
	}{
		"ipv4_peer":           {"198.51.100.7:4000", "", "198.51.100.7"},
		"ipv4_behind_proxy":   {"10.0.0.2:4000", "203.0.113.9", "203.0.113.9"},
		"ipv6_widened_to_64":  {"[2001:db8:1:2:3:4:5:6]:4000", "", "2001:db8:1:2::/64"},
		"ipv6_with_zone":      {"[fe80::1%eth0]:4000", "", "fe80::/64"},
		"ipv4_mapped_is_ipv4": {"[::ffff:198.51.100.7]:4000", "", "198.51.100.7"},
	}

	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			var forwarded []string
			if tc.forwardedFor != "" {
				forwarded = []string{tc.forwardedFor}
			}

			got, ok := resolver.LimitKey(request(tc.remoteAddr, forwarded...))
			if !ok || got != tc.want {
				t.Errorf("LimitKey = (%q, %v), want (%q, true)", got, ok, tc.want)
			}
		})
	}
}
