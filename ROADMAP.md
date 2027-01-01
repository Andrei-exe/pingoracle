# Roadmap

Each phase ends with something that works. Phases 0 and 1 are detailed. Phases 2 and 3 are only a direction: plan them properly once Phase 1 is in people's hands.

**Now:** Phase 1, step 1.3.

## Phase 0: Reality check (one weekend)

Question to answer: do Valve's relays respond to our probes?

- [x] **0.1 Parse the relay list.** `steam.Parse` in `internal/steam/relays.go`.
  - Learn: JSON decoding, maps, sorting, errors in Go.
  - Done when: `go test ./internal/steam -run Parse` passes.
- [x] **0.2 Download it.** `steam.Fetch` in the same file.
  - Learn: `net/http`, `context`, wrapping errors.
  - Done when: `go test ./internal/steam` passes and `go run ./cmd/pingoracle relays` prints the real list.
- [x] **0.3 Compute loss and jitter.** `probe.Summarize` in `internal/probe/stats.go`.
  - Learn: slices, `time.Duration`, table-driven tests.
  - Done when: `go test ./internal/probe -run Summarize` passes.
- [x] **0.4 Send the first ping.** `ICMP.Probe` in `internal/probe/icmp_windows.go`. The hardest step of this phase.
  - Learn: ICMP echo, byte order, calling a Windows DLL from Go.
  - Done when: `go test ./internal/probe` passes on Windows.
- [x] **0.5 The `ping` command.** `runPing` in `cmd/pingoracle/main.go`.
  - Learn: flags, then goroutines and channels.
  - Done when: it prints a table for Vienna, Warsaw and Frankfurt, and the numbers roughly match `ping.exe`.

**Checkpoint.** Passed on 2026-12-27: all 28 relays in Vienna, Warsaw and Frankfurt answered with 0% loss (10 probes each), and `ping.exe` gave the same numbers on one relay per city. This was tested on one connection only.

- Most relays answer: go to Phase 1.
- Few or none answer: trace towards the relay and measure the last hop that does answer. Agree on this approach and update CLAUDE.md before Phase 1.

## Phase 1: A verdict you can trust (v0.1)

Goal: a friend runs one command and learns whose fault the lag is.

- [x] **1.1 Trace the route.** Send probes with TTL 1, 2, 3... until the relay answers.
  - Learn: TTL, how traceroute works, why some hops stay silent.
  - Done when: the hops roughly match `tracert`.
- [x] **1.2 Watch every hop over time.** Probe all hops once per second and keep statistics for each.
  - Learn: worker goroutines, `sync`, clean shutdown with `context`.
  - Done when: it runs for 10 minutes, stops cleanly on Ctrl+C, and `go test -race ./...` is clean. (On Windows, `-race` needs a C compiler such as MinGW-w64.)
- [ ] **1.3 Split the route into zones.** Home (up to the router), ISP, beyond the ISP, Valve.
  - Four parts: `Gateway` (written), the IP to ASN table (written), `LabelHops` (written), and finding out who the ISP is.
  - The ISP is the network that owns the user's public address. We cannot take it from the route: on 2027-01-01, the first public hop towards Warsaw, Stockholm and Virginia was already a carrier.
    - Ask for the public address with STUN, once per run and before measuring. Use Cloudflare's server, because Cloudflare already sees the address when we download the table.
    - Show a notice before sending the request, and add a way to turn it off. The README lists every server we contact and what it can see.
    - Accept an answer only if it has our random transaction ID. Reject broken packets with an error.
    - If it is turned off or fails, the ISP is unknown. Measure anyway, with a more careful verdict.
  - The table comes from iptoasn.com. It is public domain and about 9 MB zipped.
    - Download it on the first run, before measuring, and keep it in `os.UserCacheDir()`.
    - Use it for 30 days without asking the server. After that, send a conditional request. A 304 answer means it did not change, so use it for another 30 days. (Checked on 2026-12-31: the server answers 304 to both `If-None-Match` and `If-Modified-Since`.)
    - Save a new table under another name, check it with `ParseASTable`, then rename it over the old one. If any of this fails, keep using the old one.
    - If the first download fails, measure anyway and try once more after measuring. If that fails too, wait for the next run. Every download has a timeout.
    - Without a table we still know where the home ends, but not where the ISP ends. Tell the user that the ISP part is less certain.
  - Learn: default gateway, private ranges, CGNAT, ASN lookup.
  - Done when: the zones are right on at least two different ISPs.
- [ ] **1.4 The verdict.** New package `internal/diagnose`, with no network calls.
  - Follow the networking rules in CLAUDE.md. Start with four verdicts: home network, ISP, beyond the ISP, all good. Add "not sure".
  - Claude writes the test scenarios, including false alarms. Andrei writes the logic.
  - Done when: all scenarios pass, including a middle hop with 40% loss and a clean destination, which must not be blamed.
- [ ] **1.5 Wi-Fi and bufferbloat.** Detect Wi-Fi or cable. Compare the ping when idle with the ping during a download.
  - Learn: queues in routers, why a download ruins the ping.
  - Done when: starting a big download during the test changes the verdict.
- [ ] **1.6 Pick the closest relays.** Replace the fixed default `vie,waw,fra`: probe one relay in every location and keep the 3 locations with the lowest ping. `-pop` still overrides it.
  - Do not use `geo` from the relay list. It is wrong for some locations.
  - Send a few probes to each location, because a single one can get lost.
  - Then watch one relay in each of the 3 locations at the same time, and let the verdict compare them. Loss on all 3 points to the part they share: home or ISP. Loss on only one points to the way to that location.
  - The 3 routes share their first hops. Do not start 3 separate `Watch` calls, because a shared hop would get 3 probes per second. Find the shared hops in the traces (same TTL and same IP) and probe them once. Silent hops have no IP to compare, so decide how to treat them.
  - Learn: collecting results from many goroutines, sorting by measurements.
  - Done when: `ping` without `-pop` picks the 3 locations with the lowest measured ping, and it still works when some locations do not answer. Watching all 3 sends at most one probe per second to a shared hop.
- [ ] **1.7 The `check` command.** One command, about 60 seconds, one clear answer, with the numbers below it.
  - Done when: someone who is not technical understands the output without help.
- [ ] **1.8 Release v0.1.** GitHub Actions, a Windows `.exe`, a README with a screenshot. (Claude)
  - Note: Windows may warn about unsigned programs. Explain this in the README.
  - Done when: 3 to 5 friends on different ISPs have run it and sent their results.
  - Add Dependabot for GitHub Actions (monthly) and run `govulncheck` in CI. Add `gomod` and `npm` to Dependabot only once we have such dependencies.
  - Turn on CodeQL (default setup) and private vulnerability reporting on GitHub.

**Checkpoint.** Were the verdicts right for those friends? Fix that before adding features.

## Phase 2: Catch the lag while playing (direction)

- A background agent that starts measuring when `cs2.exe` runs.
  - If the IP to ASN table is missing, the agent tries again by itself, with longer and longer pauses (1, 2, then 4 hours). It never downloads while the game runs.
- Local history, so a spike at 21:14 can still be explained at 23:00.
- A light effect on the PC: measure our own CPU use and extra ping, and keep both close to zero.
- A report to share on Discord or send to the ISP, with private details removed.
- A small desktop app with a tray icon, built with Wails v3. (Claude builds all of the frontend.)
  - While the game runs, keep only the Go part in the tray. Create the window when the user opens it, because WebView2 uses extra memory.

## Phase 3: Which ISP is having a bad night? (direction)

- An API that receives anonymous measurements, opt-in only.
- A public page with route quality per ISP and city, starting with Romania. (Claude builds all of the frontend.)
- Discord alerts when a route goes bad.
- Protection against fake data and wrong conclusions: rate limits, and a minimum number of users per ISP.
- Written privacy rules before the first real user sends data.

## Ideas for later

Put new ideas here instead of starting them right away.

- Other games
- Linux support
- Estimated ping to each server region, using Valve's `typical_pings`
