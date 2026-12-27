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

TubeMeta runs independently. Enter the absolute path to the parent directory containing your series folders on the Linux host. Mount NAS shares first. Choose whether to fetch missing titles and descriptions directly from YouTube with yt-dlp. Online lookup is off by default. No app URLs or API keys are needed. The installer uses zypper to install missing dependencies.

Register `http://127.0.0.1:18476/tv` in Plex when Plex runs directly on this host. The service listens only on loopback. A container with a separate network namespace cannot reach the host through this address.

```sh
sudo systemctl status tubemeta
curl http://127.0.0.1:18476/health
sudo journalctl -u tubemeta -n 50
```

Check the series count and warnings after startup. For updates run `git pull --ff-only` and `sudo ./install.sh`. The systemd service reads `/etc/tubemeta.json` and stores its private cache in `/var/lib/tubemeta`. The older app settings and /etc/tubemeta.env are ignored and left untouched. If upgrading from that version, supply the media root at the first new prompt.

Use `sudoedit /etc/tubemeta.json` to change roots, then `sudo systemctl restart tubemeta`. The dynamic service user must be able to traverse and list directories and read sidecars. Use a read-only mount under /mnt or /srv. Home directories are hidden by the unit. If your media requires a dedicated group, add `SupplementaryGroups=media` under [Service] with `sudo systemctl edit tubemeta`, substituting your actual media group. Restart after editing. The installer never changes media permissions.

For unattended first installs run `sudo TUBEMETA_MEDIA=/mnt/media/YouTube TUBEMETA_YOUTUBE=false ./install.sh --non-interactive`.

## Try it locally

With Go 1.23 or newer, run the following from the repository directory. Use a fresh demo directory to keep the example separate from real data.

```sh
mkdir -p dist/demo
cp examples/catalog.json dist/demo/
go run . -data dist/demo
```

Open http://127.0.0.1:18476/ for the read-only dashboard. The provider is at http://127.0.0.1:18476/tv and the status endpoint is /health. Stop with Ctrl+C. Use loopback when Plex and TubeMeta share the same host. For separate hosts use -listen :18476 and the server’s reachable LAN address. The endpoints expose titles and metadata over unauthenticated HTTP. Limit access to trusted machines with firewall rules. Never expose the port to the internet.

## Scan local media

For manual runs copy examples/settings.json into the data directory as settings.json or use -config. Example configuration

```json
{"Roots":["/mnt/media/YouTube","/mnt/media/Video Podcasts"],"YouTube":false}
```

Each direct child directory is a series. Nested season directories are supported. Put the 11-character YouTube ID in square brackets or supply a neighboring yt-dlp .info.json with an id.

```text
/mnt/media/YouTube/
  Pivot (2018)/
    Season 2025/
      Pivot - S2025E01 - Studio tour [AbCdEf12345].mkv
      Pivot - S2025E01 - Studio tour [AbCdEf12345].info.json
```

An optional folder suffix such as ` [PLexample]` pins the series identity across renames. Otherwise the absolute folder path determines it. Use distinct folders for different playlists. Sidecars take precedence over cached YouTube metadata. Conflicting IDs, unidentified videos and loose files at the root are skipped. Symlinks are not followed. Removed files disappear from results while cached positions remain reserved.

Setting YouTube to true lets TubeMeta send IDs missing local titles to yt-dlp in the background. Only metadata is requested. Successful results are cached and failures retried after six hours. Local files work without yt-dlp. Plex can still fetch remote artwork. Scans run every five minutes and after lookup batches. Optional catalog.json entries can supplement local data using examples/catalog.json as the format.

## Plex validation

Use a separate test TV Shows library and a server with custom provider support. Register the /tv URL in Plex’s metadata provider settings, create a TV agent with TubeMeta and select it for the test library. Plex must be able to reach the URL from its own network namespace. The URL above assumes the same host.

Use one series folder per subscription. For example, with the supplied demo metadata, place a test video you own at `Example Podcast (2025)/Season 2025/Example Podcast (2025) - S2025E01 - Studio tour.mkv`. Check the matched title, episode, thumbnail and a metadata refresh before using a larger library. The sample IDs are synthetic, so use real IDs to validate artwork. Plex must recognize the file as an episode before the provider can supply metadata. Existing date-only filenames may require a separate naming change. TubeMeta never moves, renames or downloads media.

A playlist is a separate series from its channel. Matches use a provider GUID or normalized series title and episode coordinates or date. Ambiguous automatic matches are withheld. A shared episode keeps separate identities in different series. The dashboard shows assigned positions for all listed videos, including undownloaded entries.

Back up cache.json. It preserves previously assigned positions and removed entries across refreshes. Initial positions use SxxExx in the filename, then publication year and the next free number in source order. Undated videos default to season 1. Later backfills append without renumbering. To correct initial positions, stop the service, back up the cache and seed corrected records in a fresh data directory before connecting the sources. Changing positions may affect Plex watch history.

## Run on the Plex Media Server host

Build on the server with Go 1.23 or newer. From this repository, after configuring the data directory, run

```sh
go build -o dist/tubemeta .
./dist/tubemeta -data ./data -listen 127.0.0.1:18476
```

Keep TubeMeta running as a separate process alongside Plex. Register `http://127.0.0.1:18476/tv` in Plex when both processes share the same network namespace. The executable does not belong in the Plex Plug-ins directory. For automatic startup, use the host service manager with absolute paths and a readable config path.

## Optional Docker deployment and checks

- **Docker**. Create ./data with write access for UID and GID 10001, or set TUBE_UID and TUBE_GID to the directory owner. Set TUBEMETA_MEDIA to the host library path, use /media in data/settings.json and run `docker compose up -d --build`. The published port defaults to loopback.
- **Checks**. Run `go vet ./...`, `go test -race ./...` and `docker compose config -q`. Test with a disposable Plex library before production use. Real Plex and container compatibility have not yet been validated.

## Embedded deployment

PlayArr and PodArr include independent providers under Settings → Media Servers. Use the private URL shown by the app. No standalone instance or separate API keys are needed in this mode. With the three repositories checked out as siblings, run `python3 export.py` from TubeMeta to regenerate the two internal/tubemeta packages after changes, then run `go test ./...` in each repository. The embedded service uses the in-memory app library and stores a separate local numbering cache. The standalone JSON settings, dashboard and offline sidecars apply only to the standalone executable.
