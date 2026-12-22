package remote

import (
	"errors"
	"net"
	"net/netip"
)

// Port is where the Mac listens, on its private address only.
const Port = 8717

var (
	// tailnet is what Tailscale gives its devices.
	tailnet = netip.MustParsePrefix("100.64.0.0/10")

	errNoNetwork = errors.New("waiting for Tailscale. Open it on this Mac and sign in")
)

// place is one network of the Mac's.
type place struct {
	address netip.Addr
	// tunnel is whether it's a VPN's. Some providers use Tailscale's numbers for
	// ordinary networks.
	tunnel bool
}

func places() (found []place) {
	interfaces, _ := net.Interfaces()
	for _, one := range interfaces {
		if one.Flags&net.FlagUp == 0 {
			continue
		}
		addresses, _ := one.Addrs()
		for _, address := range addresses {
			if prefix, err := netip.ParsePrefix(address.String()); err == nil {
				found = append(found, place{prefix.Addr().Unmap(), one.Flags&net.FlagPointToPoint != 0})
			}
		}
	}
	return found
}

// private is whether an address can't be reached from the internet by itself.
func private(address netip.Addr) bool {
	address = address.Unmap()
	return address.IsValid() && (address.IsPrivate() || address.IsLoopback() || tailnet.Contains(address))
}

// ParseListen checks an address the person chose instead of Tailscale's.
func ParseListen(text string) (netip.Addr, error) {
	address, err := netip.ParseAddr(text)
	if err != nil {
		return address, errors.New("that isn't an IP address")
	}
	if address = address.Unmap(); !private(address) {
		return address, errors.New("remote access only listens on a private address, such as a VPN's, and never on one the internet can reach")
	}
	return address, nil
}

// listenOn picks the one address to listen on.
func listenOn(chosen string, have []place) (netip.Addr, error) {
	if chosen == "" {
		for _, one := range have {
			if one.tunnel && tailnet.Contains(one.address) {
				return one.address, nil
			}
		}
		return netip.Addr{}, errNoNetwork
	}
	address, err := ParseListen(chosen)
	if err != nil {
		return address, err
	}
	for _, one := range have {
		if one.address == address {
			return address, nil
		}
	}
	return address, errors.New("waiting for the network with the address " + chosen)
}

// near is whether someone who connected can be on the network we listen on. macOS also
// takes packets for one network's address that came in through another.
func near(listening, from netip.Addr) bool {
	listening, from = listening.Unmap(), from.Unmap()
	switch {
	case from == listening, listening.IsLoopback():
		return from.IsLoopback() || from == listening
	case tailnet.Contains(listening):
		return tailnet.Contains(from)
	}
	return private(from) && !from.IsLoopback()
}
