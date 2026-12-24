#!/bin/sh
# Builds recorder-bridge.jar from java/ (run after any change there; the jar is kept in the repository so that a build needs
# only Go and the APK builder). After . ./goenv.sh and . droid/env.sh.
set -e
here=$(cd "$(dirname "$0")" && pwd)
out=$(mktemp -d)
stub=$(mktemp -d)
# org.gioui.Gio is the window toolkit's own class (the APK builder compiles the real one): only its shape is needed here
mkdir -p "$stub/org/gioui"
printf 'package org.gioui;\npublic final class Gio { public static void init(android.content.Context c) {} }\n' > "$stub/org/gioui/Gio.java"
"$JAVA_HOME/bin/javac" -encoding UTF-8 -source 8 -target 8 -Xlint:-options -classpath "$(cygpath -w "$ANDROID_HOME/platforms/android-35/android.jar")" \
	-d "$(cygpath -w "$out")" "$(cygpath -m "$stub/org/gioui/Gio.java")" $(find "$here/java" -name '*.java' | while read -r f; do cygpath -m "$f"; done)
# the sources' print: the test fails on a jar older than java/
(cd "$here" && find java -name '*.java' | LC_ALL=C sort | while read -r f; do printf '%s\n' "$f"; cat "$f"; done) | sha256sum | cut -c1-64 > "$out/recorder-bridge.sources"
rm -f "$here/recorder-bridge.jar"
rm -r "$out/org"
(cd "$out" && "$JAVA_HOME/bin/jar" --create --file "$(cygpath -w "$here/recorder-bridge.jar")" --date=2026-01-01T00:00:00Z .)
rm -r "$out" "$stub"
echo built "$here/recorder-bridge.jar"
