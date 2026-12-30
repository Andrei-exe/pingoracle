# PingOracle

A command-line tool, written in Go, that finds out why Counter-Strike 2 is lagging. It is being built to measure the route from your PC to Valve's relays and tell you where the problem is: your home network, your ISP, or the route beyond it.

> **Work in progress.** Today it can list Valve's relays, ping them, show the route to one of them and measure every hop on that route over time. The verdict is not built yet, so you still have to read the numbers yourself. It targets Windows only for now, with Linux support planned for later.

## Why PingOracle

Traceroute tools show loss and ping for every router on the way to a server, but leave the interpretation to you. That is easy to get wrong. Many routers limit how often they answer probes while still forwarding traffic normally, so a router that shows 40% loss may have no problem at all.

PingOracle is meant to do the interpretation: one clear verdict, a confidence level, and the measurements behind it.

## How it works

On Valve's official servers, game traffic passes through a Valve relay before it reaches the game server. PingOracle analyzes the route up to that relay.

| Step | Description | Status |
| --- | --- | --- |
| 1. Find the relays | Download Valve's public list of relay locations | Done |
| 2. Ping | Measure packet loss, ping and jitter (how much the ping varies) | Done |
| 3. Trace | Find the routers on the way to a relay | Done |
| 4. Watch | Measure each of those routers once per second | Done |
| 5. Split into zones | Separate the home network, the ISP and the networks beyond it | Next |
| 6. Verdict | Decide where the problem starts | Planned |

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

To ping the relays in some of these locations, 10 times each:

```bash
go run ./cmd/pingoracle ping -pop vie,waw
```

Shortened output:

```text
POP  IP               LOSS  MIN   MAX   AVG     JITTER
vie  146.66.155.66    0.0%  26ms  28ms  26.7ms  600µs
waw  155.133.230.100  0.0%  43ms  44ms  43.5ms  400µs
```

Without `-pop`, it pings Vienna, Warsaw and Frankfurt.

To see the route to a relay in one location:

```bash
go run ./cmd/pingoracle trace -pop vie
```

Sample output, with the addresses of the routers replaced:

```text
Tracing the route to 146.66.155.66 (Vienna (Austria))
HOP  IP             PING
1    192.168.1.1    <1ms
2    10.0.0.1       2ms
3    198.51.100.7   16ms
4    *              *
5    146.66.155.66  27ms
```

A `*` means that the router did not answer in three tries. That is common and is not a problem by itself: here the relay behind it still answers. Each silent router adds a few seconds to the trace.

Without `-pop`, it traces the route to Vienna.

To measure every hop on that route over time:

```bash
go run ./cmd/pingoracle watch -pop vie
```

It probes each hop once per second until you press Ctrl+C, then prints the statistics. To make it stop by itself, add a duration, for example `-for 10m`. Sample output after about 11 minutes, shortened and with the addresses of the routers replaced:

```text
Tracing the route to 146.66.155.66 (Vienna (Austria))
Measurements for Vienna (Austria) relay started, stop with Ctrl+C
HOP  IP             SENT  UNSENT  LOSS    MIN   MAX   AVG     JITTER
1    192.168.1.1    686   0       0.0%    <1ms  1ms   <1ms    0s
2    10.0.0.1       686   0       1.3%    1ms   3ms   2ms     100µs
3    198.51.100.7   686   0       0.0%    16ms  37ms  16.6ms  800µs
4    *              686   0       100.0%  -     -     -       -
5    146.66.155.66  686   0       0.0%    26ms  28ms  27.2ms  200µs
Loss at a middle hop matters only if every hop after it has loss too
```

This route is healthy. Hops 2 and 4 did not answer every probe, but the relay behind them did, so no traffic was lost on the way. The same goes for the 37ms at hop 3: the relay never took longer than 28ms.

`UNSENT` counts the probes that could not leave your PC, for example because the Wi-Fi was down. They are not part of `LOSS`.

## Safety and privacy

- **No contact with the game.** It does not read CS2's memory, inject code or capture game traffic.
- **No administrator rights.** Probes use the ICMP API built into Windows.
- **Low traffic.** At most one probe per second to each relay or router, except in short tests you start yourself.
- **Local by default.** Measurements leave your PC only if you opt in.

## Roadmap

1. **Reality check (done).** Confirm that Valve's relays answer probes. They do.
2. **v0.1 (current).** A single command that gives a verdict in about 60 seconds, including Wi-Fi checks, released as a Windows `.exe`.
3. **Background monitoring.** Measure while you play and keep a local history, so a lag spike can be explained later.
4. **Shared measurements.** Anonymous, opt-in data that shows which ISPs have problems, where and when.

The detailed plan is in [ROADMAP.md](ROADMAP.md).

## Development

```bash
go test ./...                                      # run the tests, no internet needed
go vet ./...                                       # static checks
go build -o bin/pingoracle.exe ./cmd/pingoracle    # build the .exe
```

Some tests are written before the code they check, so a failing test can mean a feature that is not written yet.

```text
cmd/pingoracle/       command line: arguments and printing
internal/steam/       downloads and parses Valve's relay list
internal/probe/       sends probes, computes loss, ping and jitter
internal/diagnose/    turns measurements into a verdict (planned)
```

The project uses only the Go standard library.
