//go:build linux && !android

package dns

import (
	"context"
	"net/netip"
	"testing"

	"github.com/godbus/dbus/v5"
	"github.com/stretchr/testify/require"
	"golang.org/x/sys/unix"
)

func TestNativeDNSUsesResolvedAndCleansOwnLink(t *testing.T) {
	if NativeNetworkManagerEnabled(context.Background()) {
		t.Fatal("standalone became native")
	}
	if !NativeNetworkManagerEnabled(WithNativeNetworkManager(context.Background())) {
		t.Fatal("lost installed native mode")
	}
	for _, tc := range []struct{ resolved, nss, stub, allowed bool }{{true, true, false, true}, {true, false, true, true}, {false, true, true, false}, {true, false, false, false}} {
		manager, err := nativeDNSManager(tc.resolved, tc.nss, tc.stub)
		if tc.allowed {
			if err != nil || manager != systemdManager {
				t.Fatal("native DNS must use resolved")
			}
		} else if err == nil {
			t.Fatal("silently accepted unsupported global resolver")
		}
	}
}

func TestNativeDNSChecksResolvedLinkSettings(t *testing.T) {
	address := netip.MustParseAddr("100.88.19.208")
	config := HostDNSConfig{
		ServerIP: address,
		Domains: []DomainConfig{
			{Domain: "Aheadscale.Internal."},
			{Domain: "88.100.in-addr.arpa", MatchOnly: true},
			{Domain: "disabled.internal", Disabled: true},
		},
	}
	var servers []systemdDbusDNSInput
	var domains []systemdDbusLinkDomainsInput
	var defaultRoute bool
	require.NoError(t, dbus.Store([]any{
		dbus.MakeVariantWithSignature([][]any{{int32(unix.AF_INET), address.AsSlice()}}, dbus.ParseSignatureMust("a(iay)")),
		dbus.MakeVariantWithSignature([][]any{{"88.100.in-addr.arpa", true}, {"aheadscale.internal", false}}, dbus.ParseSignatureMust("a(sb)")),
		dbus.MakeVariant(false),
	}, &servers, &domains, &defaultRoute))
	require.True(t, matchesSystemdLink(config, servers, domains, defaultRoute))
	require.False(t, matchesSystemdLink(config, nil, domains, defaultRoute), "DNS server was cleared")
	require.False(t, matchesSystemdLink(config, servers, nil, defaultRoute), "domains were cleared")
	require.False(t, matchesSystemdLink(config, servers, domains, true), "private DNS must not be the default route")
	domains[1].MatchOnly = true
	require.False(t, matchesSystemdLink(config, servers, domains, defaultRoute), "short names need the search domain")
}
