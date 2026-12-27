# TubeMeta

A standalone, request-driven Plex TV metadata provider for public YouTube videos, channels and playlists. Plex scans the library. TubeMeta reads match requests and returns metadata over HTTP. It needs no media mount, Plex login, system-wide yt-dlp, Python runtime or connection to a library manager.

Choose one deployment on the Plex host. All use port 18476 by default. For an existing native install, stay with systemd to preserve your cache and configuration.

## Native Linux with systemd (openSUSE Leap 16)

For a fresh checkout run

```sh
git clone https://github.com/kladhest-se/tubemeta.git
cd tubemeta
```

From a trusted checkout on the host running Plex, run

```sh
sudo ./install.sh
curl http://127.0.0.1:18476/health
```

The installer builds from source, installs missing Go and curl dependencies using zypper, and enables and starts tubemeta.service. It does not prompt for configuration. On updates, run `git pull --ff-only` and repeat the install command. Existing keys are preserved. Older /etc/tubemeta.json, app credentials, media scans and cache.json are no longer used. Files from earlier installs are left in place.

Check the service and logs with `sudo systemctl status tubemeta` and `sudo journalctl -u tubemeta -f`. On other systemd distributions install the build and runtime dependencies below before running the installer.

## Manual Linux installation without systemd

Use a regular unprivileged user on glibc Linux. Install Git, Go 1.23+, curl and CA certificates. Clone the repository as above. From the checkout run

```sh
mkdir -p "$HOME/.local/bin" "$HOME/.local/share/tubemeta"
CGO_ENABLED=0 go build -trimpath -o "$HOME/.local/bin/tubemeta" .
TUBEMETA_YTDLP=auto "$HOME/.local/bin/tubemeta" -data "$HOME/.local/share/tubemeta" -listen 127.0.0.1:18476
```

This runs in the foreground. Stop with Ctrl+C. To upgrade, pull the latest source and repeat the build and launch commands. The optional key is read from the process environment. For offline fixtures, put examples/catalog.json in the data directory as catalog.json before launch.

## Docker Compose

Install Docker Engine and the Compose v2 plugin, then clone the repository as above. Docker builds TubeMeta from source. No Go installation or media mount is needed on the host.

**Upgrading an existing Compose deployment?** Earlier releases used ./data. Set `TUBE_DATA=./data` in the checkout's .env file before starting to keep that cache. For a bind mount, the directory must be writable by the container user. Set TUBE_UID and TUBE_GID to match its owner if needed. Fresh installs use a Docker-managed volume with UID and GID 10001.

Optionally create a private .env file with `touch .env && chmod 600 .env` and edit it to add `YOUTUBE_API_KEY=your_key_here`. Keep it out of Git. From the checkout run

```sh
docker compose config -q
docker compose up -d --build
docker compose ps
docker compose logs --tail=50 tubemeta
curl -fsS http://127.0.0.1:18476/health
```

For Plex on the host use `http://127.0.0.1:18476/tv`. For Plex in another container, attach both services to the same private Docker network and register `http://tubemeta:18476/tv` instead. Loopback inside a separate Plex container points to Plex itself.

To upgrade TubeMeta, run `git pull --ff-only` and `docker compose up -d --build`. Use `docker compose down` to stop and remove the container while retaining the volume. Avoid the -v option if you want to keep matches and yt-dlp. The health check tests the HTTP server independently of YouTube availability.

## Managed yt-dlp

The Linux service and Docker image enable `TUBEMETA_YTDLP=auto`. TubeMeta checks [stable releases](https://github.com/yt-dlp/yt-dlp/releases) in the background on startup and every four hours after success, retrying failures after an hour. On first start TubeMeta downloads yt-dlp automatically. The updater runs entirely in Go, with no external script, GnuPG, cron or separate timer. Plex requests can use the fallback providers during the initial download. The systemd installer puts the executable at `/opt/tubemeta/tools/yt-dlp` and keeps the cache in `/var/lib/tubemeta`. The Git-ignored tools directory uses the tubemeta-tools group and setgid so the service can update it across restarts. Allow the service to traverse /opt/tubemeta. Docker uses /data/tools/yt-dlp. Manual runs default to tools/yt-dlp under the data directory and can set TUBEMETA_TOOLS_DIR to an absolute path. Only the updater and [public signing key](https://github.com/yt-dlp/yt-dlp/blob/master/public.key) are compiled into TubeMeta. Review and replace yt-dlp.asc if upstream rotates signing keys.

The updater checks the signed SHA-256 manifest, skips unchanged downloads, and checks the new executable with --version before an atomic replacement. It runs under the service account. A failed check leaves the previous binary in place. The tools directory must allow execution. For permission errors inspect `findmnt -T /opt/tubemeta/tools` and the system security logs. Supported builds are Linux x86_64 and aarch64. The Docker image uses glibc.

For uncached video IDs, TubeMeta tries metadata-only extraction for up to five seconds before falling back to the existing providers. Channel and playlist searches still use the API. No JavaScript runtime is bundled, so some videos may require fallback. The health mode lists yt-dlp once the executable is present. To disable extraction and updates, set `TUBEMETA_YTDLP=off` in /etc/tubemeta-youtube.env and restart the service, or override the container environment. Manual Linux builds also default to automatic updates.

```sh
sudo journalctl -u tubemeta -n 50
curl -fsS http://127.0.0.1:18476/health
```

## Optional YouTube Data API key

Enable YouTube Data API v3 in your own Google Cloud project. Restrict the key to that API. For the systemd installation run

```sh
sudoedit /etc/tubemeta-youtube.env
```

Set `YOUTUBE_API_KEY=your_key_here` in that root-only file, save and run

```sh
sudo systemctl restart tubemeta
curl http://127.0.0.1:18476/health
sudo journalctl -u tubemeta -n 50
```

Health reports the configured mode, not key validity. Do not put keys in URLs, Git, screenshots or shell history. The key goes only to Google's API endpoint. Without a key, TubeMeta can still use its managed yt-dlp, oEmbed and RSS.

## Plex setup

Register `http://127.0.0.1:18476/tv` under Settings → Metadata Agents → Add Provider, create an agent with TubeMeta as primary, and select it for a test TV Shows library. For container networking see the Compose instructions above. The dashboard at `http://127.0.0.1:18476/` starts empty and fills on successful matches. The HTTP service is unauthenticated. Keep it private and do not expose it to the internet.

For reliable identification include a bracketed YouTube video ID in the filename and, when possible, a channel or playlist ID in the series folder. Example with a synthetic video ID

```text
Pivot (2018) [UCBHGZpDF2fsqPIPi0pNyuTg]/
  Season 2025/
    Pivot - S2025E01 - Studio tour [AbCdEf12345].mkv
```

Plex must first recognize the episode. The filename hint is optional in the Plex API. It is parsed as text only. If absent, TubeMeta uses cached series, episode numbers, dates and provider GUIDs. With a key, unmatched titles can also trigger a YouTube channel and playlist search. Ambiguous automatic title searches are withheld. A playlist ID distinguishes it from the channel. Arbitrary local episode numbers cannot always be inferred without a video ID.

- With a key, TubeMeta requests video details, channel or playlist metadata and available artwork. A series lookup by title or source ID can load the first page of up to 50 entries using batched video requests. It does not crawl entire channel histories.
- If both yt-dlp and API lookup are unavailable or fail, oEmbed supplies a public video's title, uploader and thumbnail. Recent RSS entries can provide descriptions and dates when a channel or playlist ID is known. Unknown titles alone cannot be searched in keyless mode.
- YouTube receives identifiers and, for keyed title searches, the series name. TubeMeta sends no media files. Plex may request artwork from external hosts.
- Successful requests populate matches.json in the data directory (/var/lib/tubemeta for systemd, /data in Docker). Repeat lookups use cached data and failed searches back off for five minutes. The cache preserves assigned positions. Keep a backup before changing identifiers. Explicit filenames with SxxExx are preferred on initial identification. Otherwise generated positions use publication year or season 1. Plex matching still needs validation with your own library.

### Smoke test

This sends a public video ID to the provider and can populate its cache.

```sh
curl -fsS http://127.0.0.1:18476/tv/library/metadata/matches \
  -H 'Content-Type: application/json' \
  -d '{"type":4,"grandparentTitle":"Rick Astley","parentIndex":1,"index":1,"filename":"Rick Astley/S01E01 [dQw4w9WgXcQ].mp4"}'
```

## Development

Run `go vet ./...`, `go test -race ./...` and `docker compose config -q`. See [Plex provider documentation](https://developer.plex.tv/pms/#section/API-Info/Metadata-Providers).

## Embedded integrations

The separate PlayArr and PodArr integrations use their own in-memory catalogs. Developers with all three repositories checked out as siblings can run `python3 export.py` to regenerate the internal packages. Standalone operation does not require either application.
