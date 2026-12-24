# The Android toolchain of this computer, shared with Pulsar Direct (source it after goenv.sh: . droid/env.sh).
T="$(cygpath -m "${ANDROID_TOOLCHAIN:-C:/Users/gravi/AIDevance/android-toolchain}")"
export JAVA_HOME="$T/jdk" ANDROID_HOME="$T/sdk" ANDROID_SDK_ROOT="$T/sdk" ANDROID_NDK_ROOT="$T/sdk/ndk/27.3.13750724"
export SHERPA="$T/sherpa-onnx-1.13.8" # libonnxruntime.so and libsherpa-onnx-c-api.so of the authors' v1.13.8 android archive
export PATH="$(cygpath -u "$T/jdk/bin"):$PATH"
ADB="$T/sdk/platform-tools/adb.exe"
NDKBIN="$ANDROID_NDK_ROOT/toolchains/llvm/prebuilt/windows-x86_64/bin"
# android go build ./... : one command for this system
android() { GOOS=android GOARCH=arm64 CGO_ENABLED=1 CC="$NDKBIN/aarch64-linux-android26-clang.cmd" CXX="$NDKBIN/aarch64-linux-android26-clang++.cmd" "$@"; }
