package peer

import (
	"context"
	"fmt"
	"io"
	"net"
	"net/netip"
	"os"
	"testing"
	"time"

	log "github.com/sirupsen/logrus"
	"github.com/stretchr/testify/assert"
	"golang.zx2c4.com/wireguard/wgctrl/wgtypes"

	"github.com/netbirdio/netbird/client/iface"
	"github.com/netbirdio/netbird/client/iface/configurer"
	"github.com/netbirdio/netbird/client/iface/wgproxy"
	"github.com/netbirdio/netbird/client/internal/metrics"
	"github.com/netbirdio/netbird/client/internal/peer/conntype"
	"github.com/netbirdio/netbird/client/internal/peer/dispatcher"
	"github.com/netbirdio/netbird/client/internal/peer/guard"
	"github.com/netbirdio/netbird/client/internal/peer/ice"
	"github.com/netbirdio/netbird/client/internal/peer/worker"
	"github.com/netbirdio/netbird/client/internal/stdnet"
	"github.com/netbirdio/netbird/util"
)

var testDispatcher = dispatcher.NewConnectionDispatcher()

var connConf = ConnConfig{
	Key:         "LLHf3Ma6z6mdLbriAJbqhX7+nM/B71lgw2+91q3LfhU=",
	LocalKey:    "RRHf3Ma6z6mdLbriAJbqhX7+nM/B71lgw2+91q3LfhU=",
	Timeout:     time.Second,
	LocalWgPort: 51820,
	ICEConfig: ice.Config{
		InterfaceBlackList: nil,
	},
}

func TestMain(m *testing.M) {
	_ = util.InitLog("trace", util.LogConsole)
	code := m.Run()
	os.Exit(code)
}

func TestNewConn_interfaceFilter(t *testing.T) {
	ignore := []string{iface.WgInterfaceDefault, "tun0", "zt", "ZeroTier", "utun", "wg", "ts",
		"Tailscale", "tailscale"}

	filter := stdnet.InterfaceFilter(ignore)

	for _, s := range ignore {
		assert.Equal(t, filter(s), false)
	}

}

func TestConn_GetKey(t *testing.T) {
	swWatcher := guard.NewSRWatcher(nil, nil, nil, connConf.ICEConfig)

	sd := ServiceDependencies{
		SrWatcher:          swWatcher,
		PeerConnDispatcher: testDispatcher,
	}
	conn, err := NewConn(connConf, sd)
	if err != nil {
		return
	}

	got := conn.GetKey()

	assert.Equal(t, got, connConf.Key, "they should be equal")
}

func TestConn_OnRemoteOffer(t *testing.T) {
	swWatcher := guard.NewSRWatcher(nil, nil, nil, connConf.ICEConfig)
	sd := ServiceDependencies{
		StatusRecorder:     NewRecorder("https://mgm"),
		SrWatcher:          swWatcher,
		PeerConnDispatcher: testDispatcher,
	}
	conn, err := NewConn(connConf, sd)
	if err != nil {
		return
	}

	onNewOfferChan := make(chan struct{})

	conn.handshaker.AddRelayListener(func(remoteOfferAnswer *OfferAnswer) {
		onNewOfferChan <- struct{}{}
	})

	conn.OnRemoteOffer(OfferAnswer{
		IceCredentials: IceCredentials{
			UFrag: "test",
			Pwd:   "test",
		},
		WgListenPort: 0,
		Version:      "",
	})

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	select {
	case <-onNewOfferChan:
		// success
	case <-ctx.Done():
		t.Error("expected to receive a new offer notification, but timed out")
	}
}

func TestConn_OnRemoteAnswer(t *testing.T) {
	swWatcher := guard.NewSRWatcher(nil, nil, nil, connConf.ICEConfig)
	sd := ServiceDependencies{
		StatusRecorder:     NewRecorder("https://mgm"),
		SrWatcher:          swWatcher,
		PeerConnDispatcher: testDispatcher,
	}
	conn, err := NewConn(connConf, sd)
	if err != nil {
		return
	}

	onNewOfferChan := make(chan struct{})

	conn.handshaker.AddRelayListener(func(remoteOfferAnswer *OfferAnswer) {
		onNewOfferChan <- struct{}{}
	})

	conn.OnRemoteAnswer(OfferAnswer{
		IceCredentials: IceCredentials{
			UFrag: "test",
			Pwd:   "test",
		},
		WgListenPort: 0,
		Version:      "",
	})
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	select {
	case <-onNewOfferChan:
		// success
	case <-ctx.Done():
		t.Error("expected to receive a new offer notification, but timed out")
	}
}

func TestConn_presharedKey(t *testing.T) {
	conn1 := Conn{
		config: ConnConfig{
			Key:             "LLHf3Ma6z6mdLbriAJbqhX7+nM/B71lgw2+91q3LfhU=",
			LocalKey:        "RRHf3Ma6z6mdLbriAJbqhX7+nM/B71lgw2+91q3LfhU=",
			RosenpassConfig: RosenpassConfig{},
		},
	}
	conn2 := Conn{
		config: ConnConfig{
			Key:             "RRHf3Ma6z6mdLbriAJbqhX7+nM/B71lgw2+91q3LfhU=",
			LocalKey:        "LLHf3Ma6z6mdLbriAJbqhX7+nM/B71lgw2+91q3LfhU=",
			RosenpassConfig: RosenpassConfig{},
		},
	}

	tests := []struct {
		conn1Permissive         bool
		conn1RosenpassEnabled   bool
		conn2Permissive         bool
		conn2RosenpassEnabled   bool
		conn1ExpectedInitialKey bool
		conn2ExpectedInitialKey bool
	}{
		{
			conn1Permissive:         false,
			conn1RosenpassEnabled:   false,
			conn2Permissive:         false,
			conn2RosenpassEnabled:   false,
			conn1ExpectedInitialKey: false,
			conn2ExpectedInitialKey: false,
		},
		{
			conn1Permissive:         false,
			conn1RosenpassEnabled:   true,
			conn2Permissive:         false,
			conn2RosenpassEnabled:   true,
			conn1ExpectedInitialKey: true,
			conn2ExpectedInitialKey: true,
		},
		{
			conn1Permissive:         false,
			conn1RosenpassEnabled:   true,
			conn2Permissive:         false,
			conn2RosenpassEnabled:   false,
			conn1ExpectedInitialKey: true,
			conn2ExpectedInitialKey: false,
		},
		{
			conn1Permissive:         false,
			conn1RosenpassEnabled:   false,
			conn2Permissive:         false,
			conn2RosenpassEnabled:   true,
			conn1ExpectedInitialKey: false,
			conn2ExpectedInitialKey: true,
		},
		{
			conn1Permissive:         true,
			conn1RosenpassEnabled:   true,
			conn2Permissive:         false,
			conn2RosenpassEnabled:   false,
			conn1ExpectedInitialKey: false,
			conn2ExpectedInitialKey: false,
		},
		{
			conn1Permissive:         false,
			conn1RosenpassEnabled:   false,
			conn2Permissive:         true,
			conn2RosenpassEnabled:   true,
			conn1ExpectedInitialKey: false,
			conn2ExpectedInitialKey: false,
		},
		{
			conn1Permissive:         true,
			conn1RosenpassEnabled:   true,
			conn2Permissive:         true,
			conn2RosenpassEnabled:   true,
			conn1ExpectedInitialKey: true,
			conn2ExpectedInitialKey: true,
		},
		{
			conn1Permissive:         false,
			conn1RosenpassEnabled:   false,
			conn2Permissive:         false,
			conn2RosenpassEnabled:   true,
			conn1ExpectedInitialKey: false,
			conn2ExpectedInitialKey: true,
		},
		{
			conn1Permissive:         false,
			conn1RosenpassEnabled:   true,
			conn2Permissive:         true,
			conn2RosenpassEnabled:   true,
			conn1ExpectedInitialKey: true,
			conn2ExpectedInitialKey: true,
		},
	}

	conn1.config.RosenpassConfig.PermissiveMode = true
	for i, test := range tests {
		tcase := i + 1
		t.Run(fmt.Sprintf("Rosenpass test case %d", tcase), func(t *testing.T) {
			conn1.config.RosenpassConfig = RosenpassConfig{}
			conn2.config.RosenpassConfig = RosenpassConfig{}

			if test.conn1RosenpassEnabled {
				conn1.config.RosenpassConfig.PubKey = []byte("dummykey")
			}
			conn1.config.RosenpassConfig.PermissiveMode = test.conn1Permissive

			if test.conn2RosenpassEnabled {
				conn2.config.RosenpassConfig.PubKey = []byte("dummykey")
			}
			conn2.config.RosenpassConfig.PermissiveMode = test.conn2Permissive

			conn1PresharedKey := conn1.presharedKey(conn2.config.RosenpassConfig.PubKey)
			conn2PresharedKey := conn2.presharedKey(conn1.config.RosenpassConfig.PubKey)

			if test.conn1ExpectedInitialKey {
				if conn1PresharedKey == nil {
					t.Errorf("Case %d: Expected conn1 to have a non-nil key, but got nil", tcase)
				}
			} else {
				if conn1PresharedKey != nil {
					t.Errorf("Case %d: Expected conn1 to have a nil key, but got %v", tcase, conn1PresharedKey)
				}
			}

			// Assert conn2's key expectation
			if test.conn2ExpectedInitialKey {
				if conn2PresharedKey == nil {
					t.Errorf("Case %d: Expected conn2 to have a non-nil key, but got nil", tcase)
				}
			} else {
				if conn2PresharedKey != nil {
					t.Errorf("Case %d: Expected conn2 to have a nil key, but got %v", tcase, conn2PresharedKey)
				}
			}
		})
	}
}

func TestConn_presharedKey_RosenpassManaged(t *testing.T) {
	conn := Conn{
		config: ConnConfig{
			Key:             "LLHf3Ma6z6mdLbriAJbqhX7+nM/B71lgw2+91q3LfhU=",
			LocalKey:        "RRHf3Ma6z6mdLbriAJbqhX7+nM/B71lgw2+91q3LfhU=",
			RosenpassConfig: RosenpassConfig{PubKey: []byte("dummykey")},
		},
	}

	// When Rosenpass has already initialized the PSK for this peer,
	// presharedKey must return nil to avoid UpdatePeer overwriting it.
	conn.rosenpassInitializedPresharedKeyValidator = func(peerKey string) bool { return true }
	if k := conn.presharedKey([]byte("remote")); k != nil {
		t.Fatalf("expected nil presharedKey when Rosenpass manages PSK, got %v", k)
	}

	// When Rosenpass hasn't taken over yet, presharedKey should provide
	// a non-nil initial key (deterministic or from NetBird PSK).
	conn.rosenpassInitializedPresharedKeyValidator = func(peerKey string) bool { return false }
	if k := conn.presharedKey([]byte("remote")); k == nil {
		t.Fatalf("expected non-nil presharedKey before Rosenpass manages PSK")
	}
}

func newWGTimeoutTestConn(rosenpassEnabled bool, disconnected *[]string) *Conn {
	cfg := ConnConfig{
		Key:      "LLHf3Ma6z6mdLbriAJbqhX7+nM/B71lgw2+91q3LfhU=",
		LocalKey: "RRHf3Ma6z6mdLbriAJbqhX7+nM/B71lgw2+91q3LfhU=",
		WgConfig: WgConfig{RemoteKey: "LLHf3Ma6z6mdLbriAJbqhX7+nM/B71lgw2+91q3LfhU="},
	}
	if rosenpassEnabled {
		cfg.RosenpassConfig = RosenpassConfig{PubKey: []byte("dummykey")}
	}

	conn := &Conn{
		ctx:           context.Background(),
		config:        cfg,
		Log:           log.WithField("peer", cfg.Key),
		metricsStages: &MetricsStages{},
	}
	conn.SetOnDisconnected(func(remotePeer string) {
		*disconnected = append(*disconnected, remotePeer)
	})
	return conn
}

// TestConn_onWGDisconnected_EscalatesToRosenpassReset: repeated handshake
// timeouts with rosenpass enabled mean the preshared keys have desynced. The
// renewal exchange runs over the dead tunnel and cannot resync them, so after
// wgTimeoutEscalationThreshold consecutive timeouts the conn must report the
// peer disconnected, dropping its rosenpass state so the next configuration
// programs the rendezvous key.
func TestConn_onWGDisconnected_EscalatesToRosenpassReset(t *testing.T) {
	var disconnected []string
	conn := newWGTimeoutTestConn(true, &disconnected)

	for i := 0; i < wgTimeoutEscalationThreshold-1; i++ {
		conn.onWGDisconnected(conn.ctx)
	}
	assert.Empty(t, disconnected, "escalation must not fire below the threshold")

	conn.onWGDisconnected(conn.ctx)
	assert.Equal(t, []string{conn.config.WgConfig.RemoteKey}, disconnected,
		"reaching the threshold must report the peer disconnected once")

	for i := 0; i < wgTimeoutEscalationThreshold-1; i++ {
		conn.onWGDisconnected(conn.ctx)
	}
	assert.Len(t, disconnected, 1, "escalation must restart counting after firing")

	conn.onWGDisconnected(conn.ctx)
	assert.Len(t, disconnected, 2, "continued timeouts must escalate again")
}

// TestConn_onWGDisconnected_CheckSuccessResetsEscalation: a successful
// handshake between timeouts means the tunnel recovered; the counter must
// start over.
func TestConn_onWGDisconnected_CheckSuccessResetsEscalation(t *testing.T) {
	var disconnected []string
	conn := newWGTimeoutTestConn(true, &disconnected)

	for i := 0; i < wgTimeoutEscalationThreshold-1; i++ {
		conn.onWGDisconnected(conn.ctx)
	}
	conn.onWGCheckSuccess(conn.ctx)

	for i := 0; i < wgTimeoutEscalationThreshold-1; i++ {
		conn.onWGDisconnected(conn.ctx)
	}
	assert.Empty(t, disconnected, "handshake success must reset the timeout count")
}

// TestConn_onWGDisconnected_NoEscalationWithoutRosenpass: without rosenpass
// there is no per-peer key state to reset; repeated timeouts must not report
// disconnects.
func TestConn_onWGDisconnected_NoEscalationWithoutRosenpass(t *testing.T) {
	var disconnected []string
	conn := newWGTimeoutTestConn(false, &disconnected)

	for i := 0; i < wgTimeoutEscalationThreshold*3; i++ {
		conn.onWGDisconnected(conn.ctx)
	}
	assert.Empty(t, disconnected, "escalation must be limited to rosenpass connections")
}

// A watchdog exits after its timeout callback, so the reference must be
// retired even when another transport will immediately take over.
func TestAheadscaleWGTimeoutRetiresWatcher(t *testing.T) {
	var disconnected []string
	conn := newWGTimeoutTestConn(false, &disconnected)
	ctx, cancel := context.WithCancel(conn.ctx)
	defer cancel()
	conn.wgWatcher = &WGWatcher{}
	conn.wgWatcherCancel = cancel

	conn.onWGDisconnected(ctx)

	assert.Nil(t, conn.wgWatcher)
	assert.Nil(t, conn.wgWatcherCancel)
	assert.ErrorIs(t, ctx.Err(), context.Canceled)
}

// Obsolete timeout callbacks must not retire a newer watcher.
func TestAheadscaleWGTimeoutIgnoresRetiredGeneration(t *testing.T) {
	var disconnected []string
	conn := newWGTimeoutTestConn(false, &disconnected)
	oldCtx, oldCancel := context.WithCancel(conn.ctx)
	oldCancel()
	newCtx, newCancel := context.WithCancel(conn.ctx)
	defer newCancel()
	current := &WGWatcher{}
	conn.wgWatcher = current
	conn.wgWatcherCancel = newCancel

	conn.onWGDisconnected(oldCtx)

	assert.Same(t, current, conn.wgWatcher)
	assert.NoError(t, newCtx.Err())
	conn.wgTimeouts = 2
	conn.onWGCheckSuccess(oldCtx)
	assert.Equal(t, 2, conn.wgTimeouts)
	conn.onWGCheckSuccess(newCtx)
	assert.Zero(t, conn.wgTimeouts)
}

// A failed ICE path must not immediately replace an available relay, and
// closing that rejected ICE candidate must not remove the relay endpoint.
func TestAheadscaleWGTimeoutKeepsRelay(t *testing.T) {
	var disconnected []string
	conn := newWGTimeoutTestConn(false, &disconnected)
	conn.workerICE = &WorkerICE{}
	conn.statusICE = worker.NewAtomicStatus()
	conn.statusRelay = worker.NewAtomicStatus()
	conn.statusRecorder = NewRecorder("https://mgm")
	conn.currentConnPriority = conntype.ICEP2P
	conn.statusRelay.SetConnected()

	conn.onWGDisconnected(conn.ctx)
	conn.currentConnPriority = conntype.Relay
	assert.Equal(t, guard.ConnStatusConnected, conn.isConnectedOnAllWay())

	candidate, remote := net.Pipe()
	defer candidate.Close()
	defer remote.Close()
	assert.NoError(t, remote.SetReadDeadline(time.Now().Add(time.Second)))
	conn.onICEConnectionIsReady(conntype.ICEP2P, ICEConnInfo{RemoteConn: candidate})
	assert.Equal(t, conntype.Relay, conn.currentConnPriority)
	assert.Equal(t, worker.StatusDisconnected, conn.statusICE.Get())
	_, err := remote.Read(make([]byte, 1))
	assert.ErrorIs(t, err, io.EOF, "the rejected direct candidate must be closed")

	conn.onICEStateDisconnected(false)
	assert.Equal(t, conntype.Relay, conn.currentConnPriority)
	assert.Equal(t, worker.StatusConnected, conn.statusRelay.Get())

	conn.statusRelay.SetDisconnected()
	assert.False(t, conn.shouldKeepRelay(), "a missing relay must not prevent a direct recovery")
}

type watchdogTestInterface struct {
	WGIface
	endpoint *net.UDPAddr
}

func (w *watchdogTestInterface) GetStats() (map[string]configurer.WGStats, error) {
	return map[string]configurer.WGStats{}, nil
}

func (w *watchdogTestInterface) UpdatePeer(_ string, _ []netip.Prefix, _ time.Duration, endpoint *net.UDPAddr, _ *wgtypes.Key) error {
	w.endpoint = endpoint
	return nil
}

func (w *watchdogTestInterface) RemoveEndpointAddress(_ string) error {
	w.endpoint = nil
	return nil
}

type watchdogTestRelay struct {
	wgproxy.Proxy
	active bool
}

func (r *watchdogTestRelay) Work() { r.active = true }
func (r *watchdogTestRelay) EndpointAddr() *net.UDPAddr {
	return &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1), Port: 51830}
}
func (r *watchdogTestRelay) CloseConn() error { r.active = false; return nil }

// Exercise the transition itself rather than only checking the reference.
// The relay must have a fresh live generation after the old ICE watcher exits.
func TestAheadscaleWGTimeoutRearmsRelayWatcher(t *testing.T) {
	t.Run("local watchdog timeout", func(t *testing.T) {
		checkRelayAfterDirectFailure(t, false, true)
	})
	t.Run("remote ICE disconnect during direct trial", func(t *testing.T) {
		checkRelayAfterDirectFailure(t, true, true)
	})
	t.Run("remote ICE disconnect after direct trial", func(t *testing.T) {
		checkRelayAfterDirectFailure(t, true, false)
	})
}

func checkRelayAfterDirectFailure(t *testing.T, remoteDisconnect, wantPinned bool) {
	t.Helper()
	var disconnected []string
	conn := newWGTimeoutTestConn(false, &disconnected)
	conn.statusICE = worker.NewAtomicStatus()
	conn.statusRelay = worker.NewAtomicStatus()
	conn.statusICE.SetConnected()
	conn.statusRelay.SetConnected()
	conn.statusRecorder = NewRecorder("https://mgm")
	conn.guard = guard.NewGuard(conn.Log, nil, time.Second, nil, nil)
	conn.dumpState = newStateDump(conn.config.Key, conn.Log, conn.statusRecorder)
	conn.workerICE = &WorkerICE{}
	conn.currentConnPriority = conntype.ICEP2P

	wg := &watchdogTestInterface{}
	relay := &watchdogTestRelay{}
	conn.config.WgConfig.WgInterface = wg
	conn.endpointUpdater = NewEndpointUpdater(conn.Log, conn.config.WgConfig, true)
	conn.wgProxyRelay = relay

	ctx, cancel := context.WithCancel(conn.ctx)
	defer cancel()
	old := &WGWatcher{}
	conn.wgWatcher = old
	conn.wgWatcherCancel = cancel
	defer func() {
		conn.mu.Lock()
		conn.stopWgWatcher()
		conn.mu.Unlock()
		conn.wgWatcherWg.Wait()
	}()

	if !remoteDisconnect {
		conn.onWGDisconnected(ctx)
	} else if wantPinned {
		conn.directWatchUntil = time.Now().Add(time.Minute)
	} else {
		conn.directWatchUntil = time.Now().Add(-time.Minute)
	}
	conn.onICEStateDisconnected(false)
	assert.Equal(t, wantPinned, conn.relayFallbackPinned.Load())
	assert.Equal(t, conntype.Relay, conn.currentConnPriority)
	assert.True(t, relay.active)
	assert.Equal(t, relay.EndpointAddr(), wg.endpoint)
	assert.NotNil(t, conn.wgWatcher)
	if !remoteDisconnect {
		assert.NotSame(t, old, conn.wgWatcher)
	}

	conn.mu.Lock()
	conn.handleRelayDisconnectedLocked()
	conn.mu.Unlock()
	assert.Equal(t, conntype.None, conn.currentConnPriority)
	assert.False(t, conn.relayFallbackPinned.Load())
	assert.Nil(t, conn.wgWatcher)
	assert.Nil(t, wg.endpoint)

	// A closed/reopened Conn is a new attempt, even when the same
	// Conn object is reused by the lazy connection controller.
	conn.relayFallbackPinned.Store(true)
	conn.setStatusToDisconnected()
	assert.False(t, conn.relayFallbackPinned.Load())
}

func TestAheadscaleWGTimeoutDirectStallRequiresCurrentFallback(t *testing.T) {
	var disconnected []string
	conn := newWGTimeoutTestConn(false, &disconnected)
	conn.workerICE = &WorkerICE{}
	conn.statusRelay = worker.NewAtomicStatus()
	conn.currentConnPriority = conntype.ICEP2P
	conn.wgProxyRelay = &watchdogTestRelay{}

	conn.onDirectStall(conn.ctx)
	assert.False(t, conn.relayFallbackPinned.Load(), "keep Direct when Relay is down")

	conn.statusRelay.SetConnected()
	staleCtx, cancel := context.WithCancel(conn.ctx)
	cancel()
	conn.onDirectStall(staleCtx)
	assert.False(t, conn.relayFallbackPinned.Load(), "ignore a stale monitor")

	conn.onDirectStall(conn.ctx)
	assert.True(t, conn.relayFallbackPinned.Load())
	assert.Equal(t, 0, conn.wgTimeouts, "a data stall is not a handshake failure")
}

func TestMetricsConnType(t *testing.T) {
	tests := []struct {
		name     string
		priority conntype.ConnPriority
		expected metrics.ConnectionType
	}{
		{"relay", conntype.Relay, metrics.ConnectionTypeRelay},
		{"ice over turn is relayed, not p2p", conntype.ICETurn, metrics.ConnectionTypeICETurn},
		{"direct p2p", conntype.ICEP2P, metrics.ConnectionTypeICEP2P},
		{"unset priority is unknown, not p2p", conntype.None, metrics.ConnectionTypeUnknown},
		{"unrecognised priority is unknown", conntype.ConnPriority(99), metrics.ConnectionTypeUnknown},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			assert.Equal(t, tc.expected, metricsConnType(tc.priority))
		})
	}
}

func TestMetricsConnType_RelayedMatchesIsRelayed(t *testing.T) {
	for _, priority := range []conntype.ConnPriority{conntype.None, conntype.Relay, conntype.ICETurn, conntype.ICEP2P} {
		conn := &Conn{currentConnPriority: priority}
		tag := metricsConnType(priority)
		relayedTag := tag == metrics.ConnectionTypeRelay || tag == metrics.ConnectionTypeICETurn
		assert.Equal(t, conn.isRelayed(), relayedTag,
			"priority %s: isRelayed and the %q metric tag must agree", priority, tag)
	}
}
