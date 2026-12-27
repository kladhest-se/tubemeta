# TubeMeta

A standalone, request-driven Plex TV metadata provider for public YouTube videos, channels and playlists. Plex scans the library. TubeMeta reads match requests and returns metadata over HTTP. It needs no media mount, Plex login, downloader, Python runtime or connection to a library manager.

## Install on openSUSE Leap 16

From a trusted checkout on the host running Plex, run

```sh
sudo ./install.sh
curl http://127.0.0.1:18476/health
```

The installer builds from source, installs missing Go and curl dependencies using zypper, and enables and starts tubemeta.service. It does not prompt for configuration. On updates, run `git pull --ff-only` and repeat the install command. Existing keys are preserved. Older /etc/tubemeta.json, app credentials, media scans and cache.json are no longer used. Files from earlier installs are left in place.

## Optional YouTube Data API key

Enable YouTube Data API v3 in your own Google Cloud project. Restrict the key to that API. On the Plex server run

```sh
sudoedit /etc/tubemeta-youtube.env
```

Set `YOUTUBE_API_KEY=your_key_here` in that root-only file, save and run

```sh
sudo systemctl restart tubemeta
curl http://127.0.0.1:18476/health
sudo journalctl -u tubemeta -n 50
```

Health reports the configured mode, not key validity. Do not put keys in URLs, Git, screenshots or shell history. The key goes only to Google's API endpoint. With no key, TubeMeta starts in oEmbed and RSS mode.

## Plex setup

Register `http://127.0.0.1:18476/tv` under Settings → Metadata Agents → Add Provider, create an agent with TubeMeta as primary, and select it for a test TV Shows library. Plex must run in the same network namespace for loopback to work. The dashboard at `http://127.0.0.1:18476/` starts empty and fills on successful matches. The HTTP service is unauthenticated. Keep it private and do not expose it to the internet.

For reliable identification include a bracketed YouTube video ID in the filename and, when possible, a channel or playlist ID in the series folder. Example with a synthetic video ID

```text
Pivot (2018) [UCBHGZpDF2fsqPIPi0pNyuTg]/
  Season 2025/
    Pivot - S2025E01 - Studio tour [AbCdEf12345].mkv
```

Plex must first recognize the episode. The filename hint is optional in the Plex API. It is parsed as text only. If absent, TubeMeta uses cached series, episode numbers, dates and provider GUIDs. With a key, unmatched titles can also trigger a YouTube channel and playlist search. Ambiguous automatic title searches are withheld. A playlist ID distinguishes it from the channel. Arbitrary local episode numbers cannot always be inferred without a video ID.

- With a key, TubeMeta requests video details, channel or playlist metadata and available artwork. A series lookup by title or source ID can load the first page of up to 50 entries using batched video requests. It does not crawl entire channel histories.
- Without a key, or when API lookup fails, oEmbed supplies a public video's title, uploader and thumbnail. Recent RSS entries can provide descriptions and dates when a channel or playlist ID is known. Unknown titles alone cannot be searched in keyless mode.
- YouTube receives identifiers and, for keyed title searches, the series name. TubeMeta sends no media files. Plex may request artwork from external hosts.
- Successful requests populate matches.json under /var/lib/tubemeta. Repeat lookups use cached data and failed searches back off for five minutes. The cache preserves assigned positions. Keep a backup before changing identifiers. Explicit filenames with SxxExx are preferred on initial identification. Otherwise generated positions use publication year or season 1. Plex matching still needs validation with your own library.

### Smoke test

This sends a public video ID to the provider and can populate its cache.

```sh
curl -fsS http://127.0.0.1:18476/tv/library/metadata/matches \
  -H 'Content-Type: application/json' \
  -d '{"type":4,"grandparentTitle":"Rick Astley","parentIndex":1,"index":1,"filename":"Rick Astley/S01E01 [dQw4w9WgXcQ].mp4"}'
```

## Manual and Docker deployment

With Go 1.23 or newer run `go run . -data ./data`. Optionally provide YOUTUBE_API_KEY in the process environment. For offline fixtures, copy examples/catalog.json into the data directory before starting. The service reads only its own configuration and cached metadata.

For Docker create ./data writable by UID and GID 10001, or set TUBE_UID and TUBE_GID to the directory owner. Run `docker compose up -d --build`. The only mount is the private data directory.

Run `go vet ./...`, `go test -race ./...` and `docker compose config -q`. See [Plex provider documentation](https://developer.plex.tv/pms/#section/API-Info/Metadata-Providers).

## Embedded integrations

The separate PlayArr and PodArr integrations use their own in-memory catalogs. Developers with all three repositories checked out as siblings can run `python3 export.py` to regenerate the internal packages. Standalone operation does not require either application.
