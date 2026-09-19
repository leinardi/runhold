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

// Package clientip decides which network peers are trusted proxies and resolves the effective
// client address of a request from that answer. It is the one place that reads X-Forwarded-For:
// every consumer that needs "who is this client" or "may I believe this proxy header" asks here,
// so the answer is the same whatever the auth mode.
package clientip

import (
	"net/http"
	"net/netip"
	"slices"
	"strings"
)

// ForwardedForHeader is the header a trusted proxy appends the address of its own peer to.
const ForwardedForHeader = "X-Forwarded-For"

// Resolver answers peer-trust and client-address questions for a fixed set of trusted proxy
// networks. The zero value, and a Resolver built from no prefixes, trusts nobody: every request's
// client address is its immediate peer and no forwarded header is believed.
type Resolver struct {
	trusted []netip.Prefix
}

// New returns a Resolver that trusts peers inside any of the given prefixes.
func New(trusted []netip.Prefix) *Resolver {
	masked := make([]netip.Prefix, 0, len(trusted))
	for _, prefix := range trusted {
		masked = append(masked, prefix.Masked())
	}

	return &Resolver{trusted: masked}
}

// ParsePrefixes parses a list of CIDR strings. A bare address is not accepted: the operator
// states the width of the network they trust.
func ParsePrefixes(cidrs []string) ([]netip.Prefix, error) {
	prefixes := make([]netip.Prefix, 0, len(cidrs))

	for _, cidr := range cidrs {
		prefix, err := netip.ParsePrefix(strings.TrimSpace(cidr))
		if err != nil {
			return nil, err //nolint:wrapcheck // the caller names the config key; the parse error names the value
		}

		prefixes = append(prefixes, prefix)
	}

	return prefixes, nil
}

// PeerTrusted reports whether the request's immediate peer (RemoteAddr) is a trusted proxy. An
// unparseable RemoteAddr is never trusted.
func (r *Resolver) PeerTrusted(req *http.Request) bool {
	peer, ok := PeerAddr(req)

	return ok && r.isTrusted(peer)
}

// ClientAddr returns the effective client address of the request.
//
// It is the immediate peer unless that peer is a trusted proxy. Behind a trusted peer the
// X-Forwarded-For chain is walked from the right — the end the trusted proxy wrote — skipping
// every address that is itself a trusted proxy; the first address that is not is the client. The
// hops to its left were written by that untrusted client and are never read. If every hop is
// trusted, the leftmost one is the client, and if a hop cannot be parsed the walk stops at the
// last address it could vouch for. ok is false only when RemoteAddr itself cannot be parsed.
func (r *Resolver) ClientAddr(req *http.Request) (netip.Addr, bool) {
	current, ok := PeerAddr(req)
	if !ok {
		return netip.Addr{}, false
	}

	if !r.isTrusted(current) {
		return current, true
	}

	hops := forwardedHops(req)
	for _, hop := range slices.Backward(hops) {
		hop, err := netip.ParseAddr(hop)
		if err != nil {
			return current, true
		}

		current = hop.Unmap()
		if !r.isTrusted(current) {
			return current, true
		}
	}

	return current, true
}

// LimitKey returns the key a per-client rate limit should count the request under: the effective
// client address, with IPv6 widened to its /64. A single IPv6 host is routinely handed a whole /64
// and can pick a fresh address for every request, so counting per address would let it through
// unthrottled. ok is false when the client address cannot be determined.
func (r *Resolver) LimitKey(req *http.Request) (string, bool) {
	addr, ok := r.ClientAddr(req)
	if !ok {
		return "", false
	}

	if addr.Is4() {
		return addr.String(), true
	}

	return netip.PrefixFrom(addr.WithZone(""), ipv6LimitPrefixBits).Masked().String(), true
}

// ipv6LimitPrefixBits is the IPv6 prefix a rate-limit key covers: the standard subnet size handed
// to a single site or host.
const ipv6LimitPrefixBits = 64

// PeerAddr parses the request's immediate peer address from RemoteAddr.
func PeerAddr(req *http.Request) (netip.Addr, bool) {
	addrPort, err := netip.ParseAddrPort(req.RemoteAddr)
	if err == nil {
		return addrPort.Addr().Unmap(), true
	}

	addr, err := netip.ParseAddr(req.RemoteAddr)
	if err != nil {
		return netip.Addr{}, false
	}

	return addr.Unmap(), true
}

func (r *Resolver) isTrusted(addr netip.Addr) bool {
	if r == nil {
		return false
	}

	for _, prefix := range r.trusted {
		if prefix.Contains(addr) {
			return true
		}
	}

	return false
}

// forwardedHops returns every X-Forwarded-For entry in order, across repeated header lines.
func forwardedHops(req *http.Request) []string {
	var hops []string

	for _, line := range req.Header.Values(ForwardedForHeader) {
		for hop := range strings.SplitSeq(line, ",") {
			hop = strings.TrimSpace(hop)
			if hop != "" {
				hops = append(hops, hop)
			}
		}
	}

	return hops
}
