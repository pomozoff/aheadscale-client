package peer

import (
	"context"
	"time"

	"github.com/netbirdio/netbird/client/iface/configurer"
	"github.com/netbirdio/netbird/client/internal/peer/conntype"
	"github.com/netbirdio/netbird/client/internal/peer/worker"
)

const (
	directWatchInterval = 5 * time.Second
	directWatchWindow   = 45 * time.Second
	directResponseGrace = 15 * time.Second
	minDirectTxBytes    = 64
)

type directTrial struct {
	initialized  bool
	last         configurer.WGStats
	txSinceRx    int64
	pendingSince time.Time
}

// stalled checks for a one-way data path during the initial Direct trial.
// A quiet peer or a small WireGuard keepalive does not count as a stall.
func (t *directTrial) stalled(now time.Time, stats configurer.WGStats) bool {
	if !t.initialized || stats.RxBytes != t.last.RxBytes || stats.TxBytes < t.last.TxBytes {
		*t = directTrial{initialized: true, last: stats}
		return false
	}

	t.txSinceRx += stats.TxBytes - t.last.TxBytes
	t.last = stats
	if t.txSinceRx <= minDirectTxBytes {
		return false
	}
	if t.pendingSince.IsZero() {
		t.pendingSince = now
	}
	return now.Sub(t.pendingSince) >= directResponseGrace
}

// startDirectWatch gives a newly selected P2P path a bounded trial when Relay
// is available. The regular handshake watcher still handles idle peers and rekeys.
// Caller holds conn.mu.
func (conn *Conn) startDirectWatch() {
	conn.stopDirectWatch()
	if !conn.canWatchDirect() {
		return
	}

	ctx, cancel := context.WithCancel(conn.ctx)
	conn.directWatchCancel = cancel
	conn.directWatchUntil = time.Now().Add(directWatchWindow)
	conn.wgWatcherWg.Add(1)
	go func() {
		defer conn.wgWatcherWg.Done()
		ticker := time.NewTicker(directWatchInterval)
		defer ticker.Stop()
		deadline := time.NewTimer(directWatchWindow)
		defer deadline.Stop()
		var trial directTrial
		for {
			select {
			case <-ctx.Done():
				return
			case <-deadline.C:
				return
			case now := <-ticker.C:
				stats, err := conn.config.WgConfig.WgInterface.GetStats()
				stat, ok := stats[conn.config.Key]
				if err != nil || !ok {
					// A gap is not evidence that the peer stopped receiving.
					trial = directTrial{}
					continue
				}
				if trial.stalled(now, stat) {
					conn.onDirectStall(ctx)
					return
				}
			}
		}
	}()
}

func (conn *Conn) canWatchDirect() bool {
	return conn.currentConnPriority == conntype.ICEP2P &&
		conn.wgProxyRelay != nil && conn.statusRelay.Get() == worker.StatusConnected
}

// Caller holds conn.mu.
func (conn *Conn) stopDirectWatch() {
	conn.directWatchUntil = time.Time{}
	if conn.directWatchCancel != nil {
		conn.directWatchCancel()
		conn.directWatchCancel = nil
	}
}

func (conn *Conn) onDirectStall(ctx context.Context) {
	conn.mu.Lock()
	defer conn.mu.Unlock()

	if ctx.Err() != nil || !conn.canWatchDirect() {
		return
	}
	conn.Log.Warnf("WireGuard Direct stopped receiving with outgoing traffic; switching to Relay")
	conn.stopDirectWatch()
	conn.stopWgWatcher()
	conn.relayFallbackPinned.Store(true)
	conn.workerICE.Close()
}
