# Restore private DNS during Linux network changes

> **For agentic workers:** Use superpowers:executing-plans for this inline fix and its acceptance checks.

**Goal** — Ubuntu resolves full and short private names after returning to Wi-Fi while the same VPN activation stays up.

**Architecture** — The native Linux DNS server periodically checks the DNS server, search and routing domains, and DNS default route registered for its own interface in systemd-resolved. It reapplies the current configuration when the link settings drift. The repair shares the DNS server's lock and stops with its context before teardown.

**Spec** — The agreed design and reproduction are in AHEAD-41, comment `ivb76tm1qsaclt8luklilolr`.

- [ ] Cover reset, healthy, cancelled, and failed-read cases in `client/internal/dns/server_test.go`. The pre-fix Ubuntu `.43` probe already reproduced the reset with the VPN active.
- [ ] Implement a context-bound read of the link properties in `client/internal/dns/systemd_linux.go` and call it from the native DNS server while configured. Reuse normal DNS writes only on detected drift.
- [ ] Verify the DNS tests in GitHub Actions and build the Ubuntu ARM64 DEB. Install it on the existing test guest.
- [ ] Check the full and short private names before switching from Wi-Fi to a phone hotspot and after returning to Wi-Fi. Record the active NetworkManager object and interface across the switch. Check forced resolver reset and recovery separately.
