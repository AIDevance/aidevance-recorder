#!/bin/sh
# The version's backup in Google Drive, as File Manager's (the owner's rule of 10.11.2026): the program and the source (a git
# bundle - the whole history up to the version's commit) go to the product's Drive folder; only the two newest stay there.
# usage: sh tools/drive-backup.sh <exe> <version> [commit]
# env: AIDEVANCE_DRIVE - the root of the local Google Drive mirror (default C:/Users/gravi/Google Drive Mirror)
set -eu
exe=$1 ver=$2 commit=${3:-HEAD}
here=$(cd "$(dirname "$0")/.." && pwd)
dir="${AIDEVANCE_DRIVE:-C:/Users/gravi/Google Drive Mirror}/AIDevance Recorder"
[ -f "$exe" ] || { echo "drive-backup: no $exe" >&2; exit 1; }
mkdir -p "$dir"
cp "$exe" "$dir/AIDevance-Recorder-$ver.exe"
[ "$(sha256sum < "$exe")" = "$(sha256sum < "$dir/AIDevance-Recorder-$ver.exe")" ] || { echo "drive-backup: the copy differs" >&2; exit 1; }
git -C "$here" branch -f "backup-v$ver" "$commit" >/dev/null
git -C "$here" bundle create "$dir/aidevance-recorder-$ver.bundle" "backup-v$ver" 2>/dev/null
git -C "$here" branch -D "backup-v$ver" >/dev/null
git -C "$here" bundle verify "$dir/aidevance-recorder-$ver.bundle" >/dev/null 2>&1 || { echo "drive-backup: the bundle does not verify" >&2; exit 1; }
for kind in "AIDevance-Recorder-" "aidevance-recorder-"; do
  ls -1 "$dir" | grep "^$kind[0-9]" | sed "s/^$kind\([0-9.]*[0-9]\)\..*/\1 &/" | sort -V -k1,1 | head -n -2 | cut -d' ' -f2- |
    while IFS= read -r old; do rm -f "$dir/$old"; echo "drive-backup: removed $old"; done
done
ls -l "$dir"
