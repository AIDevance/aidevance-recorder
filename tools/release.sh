#!/bin/sh
# What a release is made of -> dist/release-<version>/: the program under its lasting name, latest.json for the updates of
# the programs that are out (update/), the notes of the release. The news are NEWS.md's: one line each, ru and en.
# usage: sh tools/release.sh <version>   (build.sh does it)
set -eu
cd "$(dirname "$0")/.."
V=$1; D=dist/release-$V; F=$D/AIDevance-Recorder.exe
mkdir -p "$D"
cp "dist/AIDevance-Recorder-$V.exe" "$F"
cp THIRD-PARTY.txt "$D/"
S=$(sha256sum "$F" | cut -d' ' -f1 | tr -d '\\'); N=$(wc -c < "$F" | tr -d ' ')
news() { sed -n "s/^$1: //p" NEWS.md | tr -d '\r' | head -1; }
RU=$(news ru); EN=$(news en)
case "$RU$EN" in *\"*|*\\*) echo "release: no quotes in NEWS.md" >&2; exit 1;; esac
[ -n "$RU" ] && [ -n "$EN" ] || { echo "release: NEWS.md has no ru or en" >&2; exit 1; }
printf '{"version":"%s","file":"AIDevance-Recorder.exe","size":%s,"sha256":"%s","ru":"%s","en":"%s"}\n' "$V" "$N" "$S" "$RU" "$EN" > "$D/latest.json"
printf '## AIDevance Recorder %s\n\n%s\n\n---\n\n%s\n\nSHA-256: `%s`\n' "$V" "$EN" "$RU" "$S" > "$D/notes.md"
cat "$D/latest.json"
