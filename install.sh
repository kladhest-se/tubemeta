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
envfile=/etc/tubemeta.env
settings=/var/lib/tubemeta/settings.json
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

if [[ ! -e $settings && ! -e $envfile ]]; then
  play=${PLAYARR_URL:-}
  pod=${PODARR_URL:-}
  pk=${PLAYARR_API_KEY:-}
  dk=${PODARR_API_KEY:-}
  interactive=no
  if [[ -t 0 && ${1:-} != --non-interactive ]]; then interactive=yes; fi
  configure_source() {
    local name=$1 url=$2 key=$3
    if [[ $interactive == yes && -z $url ]]; then
      read -r -p "$name base URL (Enter to skip): " url
    fi
    if [[ -n $url ]]; then
      [[ $url =~ ^https?://[a-zA-Z0-9._:-]+(/[a-zA-Z0-9._~/-]*)?$ ]] || fail "Use an HTTP(S) hostname, optional port and path for $name."
      if [[ $interactive == yes && -z $key ]]; then
        read -r -s -p "$name API key: " key
        echo
      fi
      [[ $key =~ ^[a-zA-Z0-9._~+/=-]+$ ]] || fail "Missing or invalid $name API key."
      printf "%s_API_KEY='%s'\n" "$5" "$key" >>"$work/env"
    fi
    printf -v "$4" '%s' "$url"
  }
  : >"$work/env"
  configure_source PlayArr "$play" "$pk" play PLAYARR
  configure_source PodArr "$pod" "$dk" pod PODARR
  printf '{"PlayArr":{"URL":"%s","KeyEnv":"PLAYARR_API_KEY"},"PodArr":{"URL":"%s","KeyEnv":"PODARR_API_KEY"}}\n' "$play" "$pod" >"$work/settings"
  if [[ -z $play && -z $pod ]]; then echo "No sources configured. The catalog will start empty."; fi
else
  echo "Preserving existing configuration."
fi
[[ -d /usr/local/bin ]] || install -d -m 0755 /usr/local/bin
install -m 0755 "$work/tubemeta" "$binary.new"
mv -fT "$binary.new" "$binary"
install -m 0644 tubemeta.service "$unit"
if [[ ! -e $envfile ]]; then
  install -m 0600 /dev/null "$envfile"
  if [[ -f $work/env ]]; then install -m 0600 "$work/env" "$envfile"; fi
fi
systemctl daemon-reload
systemctl enable tubemeta.service
# Let systemd create the private StateDirectory for its dynamic user.
systemctl restart tubemeta.service
if [[ ! -e $settings ]]; then
  for attempt in {1..10}; do
    [[ -d /var/lib/tubemeta ]] && break
    sleep 1
  done
  [[ -f $work/settings ]] || echo '{}' >"$work/settings"
  install -m 0644 "$work/settings" "$settings"
  systemctl restart tubemeta.service
fi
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
