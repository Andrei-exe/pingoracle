# PingOracle

A command-line tool, written in Go, that finds out why Counter-Strike 2 is lagging. It is being built to measure the route from your PC to Valve's relays and tell you where the problem is: your home network, your ISP, or the route beyond it.

> **Work in progress.** Today it can list Valve's relays. Ping and route analysis are not finished yet. It targets Windows only for now, with Linux support planned for later.

## Why PingOracle

Traceroute tools show loss and ping for every router on the way to a server, but leave the interpretation to you. That is easy to get wrong. Many routers limit how often they answer probes while still forwarding traffic normally, so a router that shows 40% loss may have no problem at all.

PingOracle is meant to do the interpretation: one clear verdict, a confidence level, and the measurements behind it.

## How it works

On Valve's official servers, game traffic passes through a Valve relay before it reaches the game server. PingOracle analyzes the route up to that relay.

| Step | Description | Status |
| --- | --- | --- |
| 1. Find the relays | Download Valve's public list of relay locations | Done |
| 2. Ping | Measure packet loss, ping and jitter (how much the ping varies) | In progress |
| 3. Trace | Find the routers on the way and measure each one over time | Planned |
| 4. Split into zones | Separate the home network, the ISP and the networks beyond it | Planned |
| 5. Verdict | Decide where the problem starts | Planned |

The verdict will be one of these:

| Verdict | Meaning |
| --- | --- |
| Home network | The problem starts between your PC and your router |
| ISP | The problem starts inside your ISP's network |
| Beyond the ISP | The problem starts after your ISP, on the way to the relay |
| All good | No problem found up to the relay |
| Not sure | The measurements do not point clearly to one place |

Loss or high ping at one router counts only if it continues on every later router, up to the relay.

### Limitations

- The path from the relay to the game server is hidden, so it cannot be measured.
- A trace shows the route to the relay, not the way back, which can be different. A verdict can point to an area of the route, not to one broken router.

## Quick start

There is no release yet. To run it from source you need [Go](https://go.dev/dl/) 1.25 or newer.

```bash
git clone https://github.com/Andrei-exe/pingoracle.git
cd pingoracle
go run ./cmd/pingoracle relays
```

The command lists every location where Valve has CS2 relays. Shortened output:

```text
POP   LOCATION                                  RELAYS
ams   Amsterdam (Netherlands)                   4
fra   Frankfurt (Germany)                       16
vie   Vienna (Austria)                          6
waw   Warsaw (Poland)                           6
```

## Safety and privacy

- **No contact with the game.** It does not read CS2's memory, inject code or capture game traffic.
- **No administrator rights.** Probes use the ICMP API built into Windows.
- **Low traffic.** At most one probe per second to each relay or router, except in short tests you start yourself.
- **Local by default.** Measurements leave your PC only if you opt in.

## Roadmap

1. **Reality check (current).** Finish the `ping` command and confirm that Valve's relays answer probes. If they do not, measure the last router before them that does.
2. **v0.1.** A single command that gives a verdict in about 60 seconds, including Wi-Fi checks, released as a Windows `.exe`.
3. **Background monitoring.** Measure while you play and keep a local history, so a lag spike can be explained later.
4. **Shared measurements.** Anonymous, opt-in data that shows which ISPs have problems, where and when.

The detailed plan is in [ROADMAP.md](ROADMAP.md).

## Development

```bash
go test ./...                                      # run the tests, no internet needed
go vet ./...                                       # static checks
go build -o bin/pingoracle.exe ./cmd/pingoracle    # build the .exe
```

Some tests are written before the code they check. `TestProbeLoopback` fails until step 2 is finished.

```text
cmd/pingoracle/       command line: arguments and printing
internal/steam/       downloads and parses Valve's relay list
internal/probe/       sends probes, computes loss, ping and jitter
internal/diagnose/    turns measurements into a verdict (planned)
```

The project uses only the Go standard library.
