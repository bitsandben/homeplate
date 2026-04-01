# Homeplate for MLB.TV

Homeplate is a self-hosted MLB.TV companion server written in Go.
It lets you watch MLB streams in your own player, generate IPTV/EPG outputs, keep spoiler controls local and add features that the official MLB.TV experience either does not offer or does not expose well.

## Project status

Homeplate is usable today but still in active development. Features are moving quickly, which means docs and polish can lag behind the latest code.

See `docs/FEATURE_STATUS.md` for the current state of supported features.

## Why use this

Homeplate is for people who already pay for MLB.TV and want more control over how they watch.

- Watch streams in your browser or player instead of the official MLB.TV web app
- Proxy streams to your IPTV clients, Chromecasts and custom setups
- Hide spoilers and game length hints
- VPN-aware playback for blackout situations
- XMLTV, M3U, and iCal outputs for personal media setups
- Everything self-hosted and easy-to-manage

## How it compares

### vs. `tonywagner/mlbserver`

Homeplate is a Go rewrite of the ideas behind [tonywagner/mlbserver](https://github.com/tonywagner/mlbserver), not a line-by-line port. I'm a long time user myself, but needed a more performant solution.

What is better in Homeplate:

- single Go binary instead of a Node.js runtime stack with small footprint
- cleaner and easier setup for streaming, MLB API access, VPN and config
- server-rendered responsive UI with HTMX/Tailwind
- native HLS key proxying and playlist rewriting in Go
- built-in VPN manager integration
- XMLTV, M3U, and iCal outputs for IPTV workflows

If you are migrating from the project, see `docs/MIGRATION.md`.

## Install

### Docker (recommended)

```sh
docker run --rm \
  -p 8080:8080 \
  -e MLB_DATA_DIR=/data \
  -e MLB_PORT=8080 \
  -v "$HOME/.homeplate:/data" \
  ghcr.io/bitsandben/homeplate:latest
```

Then open `http://localhost:8080` and go to **Settings → Credentials**.

#### Docker Compose

```yaml
services:
  homeplate:
    image: ghcr.io/bitsandben/homeplate:latest
    ports:
      - "8080:8080"
    environment:
      MLB_DATA_DIR: /data
      MLB_PORT: "8080"
    volumes:
      - ./data:/data
    cap_add:
      - NET_ADMIN
    devices:
      - /dev/net/tun:/dev/net/tun
    restart: unless-stopped
```

#### VPN support in Docker

The built-in VPN workflow requires the `NET_ADMIN` capability and the `/dev/net/tun` device — both are included in the compose file. If you are running with plain `docker run`, add these flags:

```sh
--cap-add NET_ADMIN --device /dev/net/tun:/dev/net/tun
```

### Build from source

```sh
go build -o homeplate ./cmd/homeplate
./homeplate
```

Requires Go 1.22+. For CSS changes, run `make css` first (requires Node).

### Release binaries

Tagged releases publish build artifacts for common platforms via GitHub Releases. Download and run the binary directly — no Go or Node needed.

### Requirements

- an MLB.TV account for authenticated streams
- `ffmpeg` for multiview and preview-stream features
- OpenVPN for the built-in VPN workflow

## Development

```sh
# One-time setup
cd internal/web && npm install && cd ../..

# Watch and rebuild CSS during development (keep running in a separate terminal)
make css-watch

# Run the server
go run ./cmd/homeplate
```

## What you get

- Schedule browser for MLB and selected other leagues
- Proxied HLS playback via `/master.m3u8`, `/playlist.m3u8`, `/segment.ts`, and `/key`
- Audio track selection
- Force VOD mode for deeper seeking on live streams
- Inning seek
- Comskip marker export and in-player skip behavior
- Gamechanger and Big Inning channel access
- Stream finder with auto-advance
- XMLTV, M3U, and iCal outputs
- Kodi `.strm` output
- Watch history and resume support
- Spoiler, blackout, and VPN-aware playback settings

## Docs

- `docs/FEATURE_STATUS.md` — current feature snapshot
- `docs/MIGRATION.md` — moving from `tonywagner/mlbserver`
- `docs/TROUBLESHOOTING.md` — common setup and playback problems
- `docs/ROADMAP.md` — what is likely next

## CLI flags

```text
-data-dir  string   data directory (default ~/.homeplate)
-port      int      HTTP port (overrides config, default 8080)
-debug              enable debug logging
-protect   string   password-protect all pages
```

## Environment variables

```text
MLB_PORT        HTTP port
MLB_DEBUG       true/false
MLB_PROTECT     protection key
MLB_DATA_DIR    data directory
```

## Credits

- [tonywagner/mlbserver](https://github.com/tonywagner/mlbserver)

## License

MIT
