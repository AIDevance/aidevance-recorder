#!/bin/sh
# AIDevance Recorder: the build (sh build.sh) -> dist/AIDevance-Recorder-<version>.exe. The version is the VERSION file's:
# every build given to anyone gets a new number there first. The tests run before the build; a red one stops it.
set -e
cd "$(dirname "$0")"
. ./goenv.sh
# other work goes on at this computer: no more than two of its cores, and after the others; RECORDER_CORES=3 RECORDER_NICE=1 - in a hurry
[ -n "${RECORDER_NICE:-}" ] || { export RECORDER_NICE=1; exec nice -n 10 sh build.sh; }
C=${RECORDER_CORES:-2}; export GOMAXPROCS=$C GOFLAGS="$GOFLAGS -p=1"
V=$(tr -d ' \r\n' < VERSION)
go vet -p=$C ./...
go test -p=$C -count=1 -run="^$" ./... >/dev/null # built several at a time, run one by one: some of the tests are about time
go test -count=1 ./...
mkdir -p dist
N=$(echo "$V" | tr . ,),0
sed "s/@V@/$V/g; s/@N@/$N/g" cmd/recorder/recorder.rc > dist/recorder.rc
llvm-windres -c 65001 -O coff -I . -i dist/recorder.rc -o cmd/recorder/rsrc_windows_amd64.syso
go build -trimpath -ldflags="-s -w -H=windowsgui -extldflags=-static -X main.version=$V" -o "dist/AIDevance-Recorder-$V.exe" ./cmd/recorder
sh tools/release.sh "$V"
