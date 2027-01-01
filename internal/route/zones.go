package route

import (
	"net/netip"
	"strings"

	"github.com/Andrei-exe/pingoracle/internal/probe"
)

// Zone is the part of the route that a hop belongs to.
type Zone int

const (
	ZoneUnknown Zone = iota // we cannot tell, so nobody must be blamed for it
	ZoneHome                // the user's own router
	ZoneISP                 // the user's internet provider
	ZoneBeyond              // the networks between the ISP and Valve
	ZoneValve               // Valve's network, including the relay
)

func (z Zone) String() string {
	switch z {
	case ZoneHome:
		return "Home"
	case ZoneISP:
		return "ISP"
	case ZoneBeyond:
		return "Beyond"
	case ZoneValve:
		return "Valve"
	}
	return "Unknown"
}

// valveASN is the number of Valve's own network.
const valveASN = 32590

var (
	// sharedRange is used by ISPs inside their own network (CGNAT). IsPrivate does not cover it.
	sharedRange = netip.MustParsePrefix("100.64.0.0/10")

	// homeRange is what most home routers use.
	homeRange = netip.MustParsePrefix("192.168.0.0/16")
)

// Label says where a hop is and who owns it.
type Label struct {
	Zone Zone
	AS   AS // zero if the hop is silent or its address has no known owner
}

// organization returns the org name from the AS name field
func organization(name string) string {
	_, after, found := strings.Cut(name, " - ")
	if found {
		if len(after) > 0 {
			return after
		}
	}

	_, after, found = strings.Cut(name, " ")
	if found {
		if len(after) > 0 {
			return after
		}
	}

	return ""
}

// sameOwner tells if two networks belong to the same organization. Big ISPs have more
// than one and a route can cross both.
//
// They match if they have the same number or the same organization name. In the table,
// a short name comes first, and then the organization
//
// Some networks have only the short name. Those match only by number.
func (a AS) sameOwner(b AS) bool {
	if a.Number == b.Number {
		return true
	}
	org := organization(a.Name)
	return org != "" && org == organization(b.Name)
}

// LabelHops returns one Label for each hop, in the same order. The hops must come
// from probe.Trace.
//
// The gateway comes from Gateway, and is not valid if there is none. The isp is the
// network of the user's public address, or the zero AS if we do not know it. The table
// is nil if we could not download it.
//
// The first rule that fits a hop decides its zone:
//
//  1. The hop that answers as the destination (StatusReply) is Valve, whoever owns
//     its address. Some relays are hosted in other networks.
//  2. The hop with TTL 1 is Home if the gateway is in 10.0.0.0/8, 172.16.0.0/12 or
//     192.168.0.0/16, even if the hop is silent. Any other gateway is not a home
//     router: the PC is connected directly to the ISP.
//  3. An address with a known owner is Valve, ISP or Beyond, depending on who owns
//     it. Use sameOwner to recognize the ISP. If we do not know the ISP, we cannot
//     tell it from Beyond, so the hop is Unknown.
//  4. An address in 10.0.0.0/8, 172.16.0.0/12 or 100.64.0.0/10 is ISP, if there is no
//     public address before it. ISPs use these inside their own network. We leave out
//     192.168.0.0/16, because it is often a second router in the user's home.
//  5. Everything else is Unknown.
//
// At the end, Unknown hops between two hops of the same zone get that zone too.
func LabelHops(hops []probe.Hop, gateway netip.Addr, isp AS, table *ASTable) []Label {
	labels := make([]Label, len(hops))
	seenPublic := false
	for i, hop := range hops {
		ip := hop.Result.From
		internal := ip.IsPrivate() || sharedRange.Contains(ip)

		var owner AS
		var known bool
		var zone Zone
		if table != nil {
			owner, known = table.Lookup(ip)
		}

		switch {
		case hop.Result.Status == probe.StatusReply:
			zone = ZoneValve
		case hop.TTL == 1 && gateway.IsPrivate():
			zone = ZoneHome
		case owner.Number == valveASN:
			zone = ZoneValve
		case known && isp.Number == 0:
			zone = ZoneUnknown
		case known && owner.sameOwner(isp):
			zone = ZoneISP
		case known:
			zone = ZoneBeyond
		case internal && !homeRange.Contains(ip) && !seenPublic:
			zone = ZoneISP
		}

		// A silent hop has no address, so it does not count as public.
		if ip.IsValid() && !internal {
			seenPublic = true
		}
		labels[i] = Label{Zone: zone, AS: owner}
	}

	last := -1
	for i, label := range labels {
		if label.Zone == ZoneUnknown {
			continue
		}
		if last != -1 && labels[last].Zone == label.Zone {
			for j := last + 1; j < i; j++ {
				labels[j].Zone = labels[i].Zone
			}
		}
		last = i
	}

	return labels
}
