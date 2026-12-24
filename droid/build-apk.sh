#!/bin/sh
# Builds the phone's program: sh droid/build-apk.sh <output.apk>. The number is VERSION's, as of the Windows build; droid/BUILD is
# Android's own counter - it only grows, a build is installed only over a smaller one. RELEASES=<address> - a trial build that looks
# for new versions there.
# Needs the toolchain of droid/env.sh and the permanent signing key, outside the repository: SIGNKEY, SIGNPASS_FILE.
set -e
cd "$(dirname "$0")/.."
. ./goenv.sh; . droid/env.sh
export GOMAXPROCS=2 GOFLAGS="$GOFLAGS -p=1"
out=$(cygpath -m "${1:?output file}")
V=$(tr -d ' \r\n' < VERSION); N=$(tr -d ' \r\n' < droid/BUILD)
K="C:/Users/gravi/AIDevance/keys"; : "${SIGNKEY:=$K/recorder-android.jks}" "${SIGNPASS_FILE:=$K/recorder-android.pass}"
sh droid/build-jar.sh
# the APK builder (tools/gogio), once
W="$(cygpath -m "${TMP:-/tmp}")/recorder-apk"; mkdir -p "$W"
if [ ! -x "$W/gogio.exe" ] || [ -n "$(find tools/gogio -name '*.go' -newer "$W/gogio.exe")" ]; then
	(cd tools/gogio && GOMODCACHE="$T/gotools/mod" CGO_ENABLED=0 GOFLAGS="-mod=mod -p=1" go build -o "$W/gogio.exe" ./gogio)
fi
# the window toolkit with one file replaced (giopatch/, Pulsar's fix of a white screen), for this build only
G="$W/gio"; [ -d "$G" ] || { mkdir -p "$G"; cp -r "$(go list -m -f '{{.Dir}}' gioui.org)/." "$G/"; chmod -R u+w "$G"; }
cp droid/giopatch/os_android.go.txt "$G/app/os_android.go"
cp go.mod "$W/go.android.mod"; cp go.sum "$W/go.android.sum"
printf '\nreplace gioui.org => %s\n' "$G" >> "$W/go.android.mod"
GOGIO_SIGNPASS="$(cat "$SIGNPASS_FILE")" GOFLAGS="$GOFLAGS -modfile=$W/go.android.mod" "$W/gogio.exe" -target android -arch arm64 -minsdk 26 -appid com.aidevance.recorder \
	-name "AIDevance Recorder" -version "$V.$N" -icon brand/recorder-512.png -manifestextra droid/manifest-extra.txt -libs "$SHERPA" \
	-signkey "$SIGNKEY" -ldflags "-X main.version=$V${RELEASES:+ -X main.releases=$RELEASES}" -o "$out" ./cmd/recorder
ls -l "$out"
