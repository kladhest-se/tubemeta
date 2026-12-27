# TubeMeta

Experimental read-only Plex TV metadata provider for YouTube channels and playlists. Inspired by VocalisMeta’s durable identities, local overrides and offline-first design. This is a new Go implementation using the [Plex HTTP provider interface](https://developer.plex.tv/pms/#section/API-Info/Metadata-Providers) and the [official TV example](https://github.com/plexinc/tmdb-example-provider). No legacy bundle or Plex credentials are needed.

## Install on openSUSE Leap 16

On the Linux host running Plex, install Git if needed and run the installer from a trusted checkout.

```sh
sudo zypper install git
git clone https://github.com/kladhest-se/tubemeta.git
cd tubemeta
sudo ./install.sh
```

The installer uses zypper for missing Go and curl dependencies, builds the checked-out source, and enables and starts tubemeta.service. On first install enter the PlayArr and PodArr base URLs and API keys. Keys are hidden as you type. Press Enter at a URL prompt to skip that app. Prefer HTTPS with a trusted certificate. Skipping both starts an empty catalog.

Register `http://127.0.0.1:18476/tv` in Plex when Plex runs directly on this host. The service listens only on loopback. A container with a separate network namespace cannot reach the host through this address.

```sh
sudo systemctl status tubemeta
curl http://127.0.0.1:18476/health
sudo journalctl -u tubemeta -n 50
```

The installer checks provider availability. Check the health response after the first refresh for source errors. To change the configuration, edit `/var/lib/tubemeta/settings.json` and the root-only `/etc/tubemeta.env` with sudoedit, then run `sudo systemctl restart tubemeta`. The environment file uses PLAYARR_API_KEY and PODARR_API_KEY. Keep keys out of Git.

To upgrade, run `git pull --ff-only` and `sudo ./install.sh`. This replaces the executable and unit, preserving existing credentials, settings and library state. Put custom systemd changes in a drop-in via `sudo systemctl edit tubemeta`.

For unattended first installs run `./install.sh --non-interactive` as root with optional PLAYARR_URL and PODARR_URL and corresponding API key variables supplied through a protected environment. Existing configuration takes precedence.

## Try it locally

With Go 1.23 or newer, run the following from the repository directory. Use a fresh demo directory to keep the example separate from real data.

```sh
mkdir -p dist/demo
cp examples/catalog.json dist/demo/
go run . -data dist/demo
```

Open http://127.0.0.1:18476/ for the read-only dashboard. The provider is at http://127.0.0.1:18476/tv and the status endpoint is /health. Stop with Ctrl+C. Use loopback when Plex and TubeMeta share the same host. For separate hosts use -listen :18476 and the server’s reachable LAN address. The endpoints expose titles and metadata over unauthenticated HTTP. Limit access to trusted machines with firewall rules. Never expose the port to the internet.

## Connect the apps

1. Create a private data directory. Copy examples/settings.json into it as settings.json. Replace each URL with the base URL of the corresponding app. Remove unused app entries. Use trusted HTTPS certificates for remote connections.
2. Set PLAYARR_API_KEY and/or PODARR_API_KEY in the process environment using the apps’ API keys. Treat keys as secrets. TubeMeta only issues GET /api/v1/library and refuses redirects.
3. Run with `go run . -data data`. Sources refresh on startup and every five minutes. Check the dashboard for connection problems. Settings are read from files. The dashboard cannot change them.
4. Optionally add data/catalog.json using examples/catalog.json as the format. Use the actual YouTube channel ID or playlist ID, plus the 11-character video ID. Local records take priority over imported text. Optional data/info/VIDEO_ID.info.json files from yt-dlp can fill missing descriptions, durations, dates and thumbnails. TubeMeta does not scrape YouTube directly. Artwork URLs are limited to known Google and YouTube image domains.

## Plex validation

Use a separate test TV Shows library and a server with custom provider support. Register the /tv URL in Plex’s metadata provider settings, create a TV agent with TubeMeta and select it for the test library. Plex must be able to reach the URL from its own network namespace. The URL above assumes the same host.

Use one series folder per subscription. For example, with the supplied demo metadata, place a test video you own at `Example Podcast (2025)/Season 2025/Example Podcast (2025) - S2025E01 - Studio tour.mkv`. Check the matched title, episode, thumbnail and a metadata refresh before using a larger library. The sample IDs are synthetic, so use real IDs to validate artwork. Plex must recognize the file as an episode before the provider can supply metadata. Existing date-only filenames may require a separate naming change. TubeMeta never moves, renames or downloads media.

A playlist is a separate series from its channel. Matches use a provider GUID or normalized series title and episode coordinates or date. Ambiguous automatic matches are withheld. A shared episode keeps separate identities in different series. The dashboard shows assigned positions for all listed videos, including undownloaded entries.

Back up cache.json. It preserves previously assigned positions and removed entries across refreshes. Initial positions use SxxExx in the app file path, then app episode fields, then publication year and the next free number in source order. Undated videos default to season 1. Later backfills append without renumbering. To correct initial positions, stop the service, back up the cache and seed corrected records in a fresh data directory before connecting the sources. Changing positions may affect Plex watch history.

## Run on the Plex Media Server host

Build on the server with Go 1.23 or newer. From this repository, after configuring the data directory and API keys, run

```sh
go build -o dist/tubemeta .
./dist/tubemeta -data ./data -listen 127.0.0.1:18476
```

Keep TubeMeta running as a separate process alongside Plex. Register `http://127.0.0.1:18476/tv` in Plex when both processes share the same network namespace. The executable does not belong in the Plex Plug-ins directory. For automatic startup, use the host service manager with absolute paths and the same environment variables.

## Optional Docker deployment and checks

- **Docker**. Create ./data with write access for UID and GID 10001, or set TUBE_UID and TUBE_GID to the directory owner. Export keys and run `docker compose up -d --build`. The published port defaults to loopback.
- **Checks**. Run `go vet ./...`, `go test -race ./...` and `docker compose config -q`. Test with a disposable Plex library before production use. Real Plex and container compatibility have not yet been validated.

## Embedded deployment

PlayArr and PodArr include independent providers under Settings → Media Servers. Use the private URL shown by the app. No standalone instance or separate API keys are needed in this mode. With the three repositories checked out as siblings, run `python3 export.py` from TubeMeta to regenerate the two internal/tubemeta packages after changes, then run `go test ./...` in each repository. The embedded service uses the in-memory app library and stores a separate local numbering cache. The standalone JSON settings, dashboard and offline sidecars apply only to the standalone executable.
