# PingOracle

Tells you *why* your game is lagging, in plain words: your Wi-Fi, your ISP, or the route to Valve.

> Early development. Windows first, CS2 first.

## Run it

```sh
go run ./cmd/pingoracle relays
go run ./cmd/pingoracle ping
```

## Test it

```sh
go test ./...
```

Failing tests are expected at the start. They describe the functions that still have to be written. See [ROADMAP.md](ROADMAP.md).
