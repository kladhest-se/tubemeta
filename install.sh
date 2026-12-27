#!/usr/bin/env bash
# Install or upgrade from a trusted checkout. No downloaded binaries.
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
settings=/etc/tubemeta.json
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

if [[ ! -e $settings ]]; then
  root=${TUBEMETA_MEDIA:-}
  online=${TUBEMETA_YOUTUBE:-false}
  if [[ -t 0 && ${1:-} != --non-interactive ]]; then
    if [[ -z $root ]]; then
      read -r -p "YouTube library root on this host (e.g. /mnt/media/YouTube): " root
    fi
    read -r -p "Look up missing metadata on YouTube with yt-dlp? [y/N] " answer
    case "$answer" in y|Y|yes|YES) online=true ;; *) online=false ;; esac
  fi
  [[ $root == /* && -d $root ]] || fail "Set TUBEMETA_MEDIA to an existing absolute library directory."
  root=$(realpath "$root")
  [[ $root != / && ! $root =~ [[:cntrl:]] ]] || fail "Choose a dedicated media directory."
  case "$online" in true|false) ;; *) fail "TUBEMETA_YOUTUBE must be true or false." ;; esac
  if [[ $online == true ]] && ! command -v yt-dlp >/dev/null; then
    if ! command -v zypper >/dev/null || ! zypper --non-interactive install --no-recommends yt-dlp; then
      echo "Install yt-dlp for online metadata. Local indexing still works." >&2
    fi
  fi
  root=${root//\\/\\\\}
  root=${root//\"/\\\"}
  printf '{"Roots":["%s"],"YouTube":%s}\n' "$root" "$online" >"$work/settings"
  install -m 0644 "$work/settings" "$settings"
else
  echo "Preserving $settings."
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
    echo "Check library sync after the first refresh: curl $base/health"
    exit 0
  fi
  sleep 1
done
fail "Provider did not respond. Run journalctl -u tubemeta -n 50."
