#!/usr/bin/env bash
set -euo pipefail
umask 077
# Embedded in TubeMeta. Read the bundled signing key on stdin.
platform=linux
if [[ ${YTDLP_LIBC:-} == musl ]]; then platform=musllinux; fi
case $(uname -m) in
  x86_64) asset=yt-dlp_${platform} ;;
  aarch64|arm64) asset=yt-dlp_${platform}_aarch64 ;;
  *) echo "Unsupported yt-dlp architecture" >&2; exit 1 ;;
esac
stage=$(mktemp -d .update.XXXXXXXX)
trap 'rm -rf -- "$stage"' EXIT
export GNUPGHOME="$PWD/$stage"
fetch() {
  curl -q --proto '=https' -fsSL --retry 2 --connect-timeout 10 --max-time 120 \
    "https://github.com/yt-dlp/yt-dlp/releases/latest/download/$1" -o "$stage/$1"
}
fetch SHA2-256SUMS
fetch SHA2-256SUMS.sig
gpg --batch --dearmor -o "$GNUPGHOME/release.gpg"
gpg --batch --no-default-keyring --keyring "$GNUPGHOME/release.gpg" --no-auto-key-retrieve --verify "$stage/SHA2-256SUMS.sig" "$stage/SHA2-256SUMS"
digest=$(awk -v name="$asset" '$2 == name {print $1}' "$stage/SHA2-256SUMS")
[[ $digest =~ ^[0-9a-f]{64}$ ]] || exit 1
if [[ -x yt-dlp ]] && printf '%s  yt-dlp\n' "$digest" | sha256sum --status -c -; then
  echo "yt-dlp is current"
  exit 0
fi
fetch "$asset"
printf '%s  %s\n' "$digest" "$stage/$asset" | sha256sum -c -
chmod 0755 "$stage/$asset"
"$stage/$asset" --ignore-config --version
mv -fT "$stage/$asset" yt-dlp
echo "Installed verified $asset ($digest)"
