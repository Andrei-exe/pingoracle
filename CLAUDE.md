# PingOracle

A Windows tool, written in Go, that tells a gamer *why* they are lagging. It probes the route to Valve's CS2 relays and gives a verdict in plain words: your Wi-Fi, your ISP, or the route beyond it.

Similar tools exist: LnLMTR (per-hop stats) and Netcheck (CS2 pre-queue check that names the bad hop). What makes PingOracle different:

1. A verdict a non-technical player understands, instead of a table of hops.
2. It catches lag while you play, and explains it afterwards.
3. It checks Wi-Fi and bufferbloat, and can say "not sure".
4. Later: shared measurements that show which ISP has problems, where, and when.

The plan and our current step (read it before suggesting what to do next):

@ROADMAP.md

## How we work

**I write the Go code. You help me write it.** This is a learning project: I know C, I am newer to Go, and I want to learn networking properly.

- Do not fill in `TODO(andrei)` or write a Go feature for me unless I ask for it ("write it", "scrie-l tu").
- When I am stuck, start with a hint or the concept I am missing. Then a snippet of a few lines. The full solution comes last, when I ask.
- When I ask a direct question, answer it directly. Do not quiz me.
- When I ask for a review, look for real bugs first, then for un-idiomatic Go. Point to the line, say why it matters, and let me fix it.
- Tell me plainly when my idea is wrong or a simpler way exists.
- When a networking concept comes up (TTL, NAT, peering, bufferbloat), explain it briefly using our own code or output.

**You write all the tests.** This applies everywhere in the project, without asking. I write the code they check.

You may also write these without asking: test data, CI and release config, docs, and small mechanical edits such as renames.

**Frontend is all yours.** I do not enjoy it and will not write it. Build it end to end, including the design. Default stack: Vue and Tailwind, dark theme. Ask me only about what it should show or do, not how to code it.

### Language

- Talk to me in casual Romanian, friendly and funny.
- Everything in the repo is in English: code, comments, docs, commit messages, CLI output and UI text.
- Write comments that explain why, in short and simple sentences.

### Subagents

For big work, you may spawn subagents without asking. Good cases: a frontend build, research across several sources, or a review of the whole codebase.

- Split the work into independent parts, so two agents never edit the same file.
- Tell each agent the rules it needs from this file. The rule about who writes Go applies to them too.
- Check and combine the results yourself, then run the build and tests.
- For a small fix, a question or a single-file change, just do it yourself.

## Commands

```sh
go run ./cmd/pingoracle relays   # list relay locations
go run ./cmd/pingoracle ping     # ping the closest ones
go test ./...                    # red tests = functions I still have to write
go vet ./...
gofmt -l .                       # must print nothing
```

I develop on Windows. The `*_windows.go` files and their tests are only compiled there.

## Layout

| Path | What it does |
| --- | --- |
| `cmd/pingoracle` | CLI: arguments and printing, no logic |
| `internal/steam` | Downloads and parses Valve's relay list |
| `internal/probe` | Sends ICMP probes, computes loss and jitter |
| `internal/route` | Works out who owns each hop: home, ISP, beyond it, Valve |
| `internal/diagnose` | Turns measurements into a verdict (Phase 1, does not exist yet) |

Keep `diagnose` free of network calls. It takes measurements and returns a verdict, so it can be tested with made-up data.

Use the standard library unless a dependency clearly pays for itself.

## Networking rules

The verdict is only worth something if it is right. These rules come before nice output.

- **Loss at a middle hop is usually not real.** Many routers limit how often they answer probes but forward traffic fine. Count loss at a hop only if it continues on every later hop up to the destination.
- **The same goes for latency.** A spike on one hop that disappears on the next is a slow answer, not a slow route.
- **We only see as far as the Valve relay.** The path from the relay to the game server is hidden. Never claim to know what happens there.
- **Traceroute shows the way there, not the way back.** The return path can differ, so say "near this hop", not "this router is broken".
- **A private IP does not mean the user's home.** ISPs use private and 100.64.0.0/10 addresses inside their own network.
- **The first public network on a route is not always the ISP.** It can be the carrier behind it. An ISP can also have several AS numbers, so compare the organization names too.
- **"Not sure" is a valid verdict.** Every verdict has a confidence level and shows the numbers behind it.
- **A probe that cannot be sent is data too.** During long measurements, record it and keep going: it may be the user's Wi-Fi dropping.
- **Routes share their first hops.** Trace one relay per location, and never probe a shared hop more than once per second in total.
- **Never download anything while measuring.** We would cause the lag ourselves and blame the ISP for it. The only exception is the bufferbloat test, which does it on purpose.

About Valve's relay list (checked in December 2026):

- Some POPs have no `relays` field at all, for example `fsn` and `hel`. Skip them.
- `geo` is normally `[longitude, latitude]`, but it is swapped for some POPs (`dfra`, `dvie`, `dlhr`) and wrong for others (`dsto`). Do not trust it for a map.
- `typical_pings` holds the usual ping between POPs. It can help estimate the total ping to a server region.
- The endpoint is not officially documented. Handle format changes with a clear error.
- Some relays are not in Valve's own network (AS32590), for example the ones in China and `dfra`. Do not recognize a relay by who owns its address.

## Decisions already made

Ask me before changing any of these.

- **No administrator rights.** We use the Windows ICMP API (`IcmpSendEcho`), not raw sockets.
- **Never touch the game.** No reading CS2's memory, no injection, no hooks, no packet capture of game traffic. At most, check whether the `cs2.exe` process is running. We must not give anti-cheat a reason to flag a user.
- **Be gentle.** At most one probe per second to each relay or hop, unless I start a short test on purpose.
- **Privacy.** Nothing leaves the PC without a clear opt-in, except the STUN request below. The server stores ISP, city and measurements, never the user's IP. Anything shared must hide the user's public IP and local network details.
- **IP to ASN lookup is offline.** We download the iptoasn.com table on the first run and search it on the user's PC. An online lookup would send their hops to a third party.
- **We find the ISP with STUN, on by default.** We ask Cloudflare's server for the user's public IP. Every time, in the CLI and the GUI, tell the user before we send the request, in plain words: who sees their IP, why, and how to turn it off. Never save, print or share the address. Keep only the network that owns it.
- **No blaming an ISP on thin data.** Public pages need a minimum number of users before they name one.
- **The GUI is a desktop app, not a page in the browser.** We use Wails v3 with Vue and Tailwind, starting in Phase 2. It calls the same `internal/` packages as the CLI.

## Keeping the docs true

- Tick a ROADMAP step only when its "Done when" is met. Ask me if you cannot check it yourself.
- Each time we finish a feature, update README.md without being asked: status, commands and sample output.
- When we make a decision that lasts, add it here in one line. Remove lines that stop being true.
- Keep this file short. Details of the plan belong in ROADMAP.md.
