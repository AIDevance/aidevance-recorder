# The Go + llvm-mingw environment for builds and tests (source it: . ./goenv.sh) - this computer's, shared with
# Pulsar Direct and Waykey. cgo is used for WASAPI (wasapi/) and libopus (opus/).
S="$(cygpath -m "${PULSAR_STAND:-$LOCALAPPDATA/AI-DEVELOPMENT/direct-stand}")"
L=$(ls -d "$S"/llvm-mingw-* | tail -1)
export GOROOT="$S/go" GOPATH="$S/gopath" GOCACHE="$S/gocache" GOTOOLCHAIN=local GOFLAGS=-mod=mod GOPROXY=off GOSUMDB=off CGO_ENABLED=1
export CC="$L/bin/x86_64-w64-mingw32-clang.exe" CXX="$L/bin/x86_64-w64-mingw32-clang++.exe"
export PATH="$(cygpath -u "$S/go/bin"):$(cygpath -u "$L/bin"):$PATH"
