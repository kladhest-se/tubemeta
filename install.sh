#!/usr/bin/env bash
# Install or upgrade from a trusted checkout. Verify yt-dlp separately.
set -euo pipefail
set +x
umask 077
fail() { echo "TubeMeta: $*" >&2; exit 1; }
case "${1:-}" in
  -h|--help) echo "Usage: sudo ./install.sh [--non-interactive]"; exit 0 ;;
  ""|--non-interactive) ;;
  *) fail "Unknown option. See --help." ;;
esac
[[ $(uname -s) == Linux && -d /run/systemd/system ]] || fail "Requires Linux running systemd."
(( EUID == 0 )) || fail "Run sudo ./install.sh"
cd -- "$(dirname -- "$0")"
[[ -f go.mod && -f tubemeta.service ]] || fail "Run from a complete TubeMeta checkout."
binary=/usr/local/bin/tubemeta
unit=/etc/systemd/system/tubemeta.service
settings=/etc/tubemeta-youtube.env
work=$(mktemp -d)
trap 'rm -rf -- "$work"' EXIT

find_go() {
  local candidate version
  for candidate in go go1.25 /usr/lib64/go/1.25/bin/go /usr/lib/go/1.25/bin/go; do
    version=$(GOTOOLCHAIN=local "$candidate" env GOVERSION 2>/dev/null) || continue
    if [[ $version =~ ^go1\.([0-9]+) ]] && (( BASH_REMATCH[1] >= 23 )); then
      compiler=$candidate
      return 0
    fi
  done
  return 1
}
packages=()
find_go || packages+=(go1.25)
command -v curl >/dev/null || packages+=(curl)
if (( ${#packages[@]} )); then
  command -v zypper >/dev/null || fail "Install Go 1.23+ and curl first."
  zypper --non-interactive install --no-recommends "${packages[@]}"
  find_go || fail "Go 1.23+ is required."
fi
echo "Building TubeMeta from source..."
export CGO_ENABLED=0 GOTOOLCHAIN=local GOWORK=off
"$compiler" build -buildvcs=false -trimpath -o "$work/tubemeta" .

# A stable group keeps the helper accessible across DynamicUser UID changes.
tools=/opt/tubemeta/tools
[[ ! -L /opt/tubemeta && ! -L "$tools" ]] || fail "Refusing symlinked tools directory or parent."
if [[ ! -d /opt/tubemeta ]]; then
  install -d -m 0755 /opt/tubemeta
fi
getent group tubemeta-tools >/dev/null || groupadd --system tubemeta-tools
install -d -o root -g tubemeta-tools -m 2770 "$tools"
if command -v findmnt >/dev/null && findmnt -no OPTIONS -T "$tools" | grep -qw noexec; then
  echo "WARNING: $tools is on a noexec mount. yt-dlp will be unavailable." >&2
fi
echo "Managed yt-dlp: $tools/yt-dlp"

# Optional API key. Never put credentials on the command line.
if [[ ! -e $settings ]]; then
  printf 'YOUTUBE_API_KEY=\n' >"$work/env"
  install -m 0600 "$work/env" "$settings"
fi
[[ -d /usr/local/bin ]] || install -d -m 0755 /usr/local/bin
install -m 0755 "$work/tubemeta" "$binary.new"
mv -fT "$binary.new" "$binary"
install -m 0644 tubemeta.service "$unit"
systemctl daemon-reload
systemctl enable tubemeta.service
systemctl restart tubemeta.service
base=http://127.0.0.1:18476
for attempt in {1..15}; do
  if systemctl is-active --quiet tubemeta.service &&
     curl --noproxy '*' -fs --max-time 2 "$base/tv" | grep -q 'tv.plex.agents.custom.kladhest.tubemeta'; then
    echo "TubeMeta is running. Plex provider URL: $base/tv"
    echo "Optional YouTube key: sudoedit /etc/tubemeta-youtube.env then restart tubemeta"
    echo "Check provider mode: curl $base/health"
    exit 0
  fi
  sleep 1
done
fail "Provider did not respond. Run journalctl -u tubemeta -n 50."
