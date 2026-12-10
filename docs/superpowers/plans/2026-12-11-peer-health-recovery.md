# AHEAD-41 — Peer health recovery Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

Approved by owner 11.12.2026 after AHEAD-43 confirmed stale Connected in .46. No ACL, key, identity, protocol or privilege changes. The exact baseline d435b2c is retained; deployment requires new candidate evidence.

## Design and scope

- A finished watchdog is not a live watchdog. Its terminal callback must retire the current reference and cancel its generation before closing the failed active transport.
- When ICE fails while relay is available, restore the relay endpoint and start a fresh watchdog before reconfiguring the endpoint; late callbacks from failed attempts cannot affect a replacement.
- For that peer connection, a direct path which has timed out must not immediately displace an available relay. Prefer the relay until it is lost or the peer connection is recreated; a new session can negotiate direct normally. Do not globally disable P2P. This conservative fallback avoids sacrificing a working data path to repeated speculative direct promotion; a later incremental feature may validate a parallel direct path without interrupting relay. The relay itself remains watched.
- A fresh successful handshake (not ICE signaling by itself) must be observed for the replacement path. Do not claim all traffic is healthy based on the transport label.

## Task

- [x] Add regression for retiring an expired watcher; [RED run 48651844696](https://github.com/pomozoff/aheadscale-client/actions/runs/48651844696) failed on stale non-nil reference and uncancelled context, while obsolete-generation guard passed. Added relay-retention regression for GREEN.
- [x] Implement lifecycle and scoped failover, including generation cancellation and recovery after relay loss.
- [ ] Run targeted race-tested regressions and format check in Actions; preserve exact result.
- [ ] Build new Linux candidate and repeat positive native traffic tests for own Ubuntu/Fedora; only then decide repeat soak. Never relabel .46 soak as PASS.
