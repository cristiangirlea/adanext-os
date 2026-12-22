#!/usr/bin/env bash
# The Kotlin client and headful IDE tests against a real coordinator and fake engine.
set -euo pipefail
cd "$(dirname "$0")/.."
export GOFLAGS="${GOFLAGS:-} -p=4"
if [ "${ADANEXT_SKIP_E2E:-}" = "1" ]; then
  if [ "${CI:-}" = "true" ]; then
    echo "ADANEXT_SKIP_E2E=1 is only for local runs; CI must run the JetBrains tests"
    exit 1
  fi
  echo "JetBrains tests explicitly skipped: ADANEXT_SKIP_E2E=1"
  exit 0
fi
mkdir -p .hrn
root=$(pwd -P)
build=$(mktemp -d "$root/.hrn/jetbrains-bin.XXXXXX")
# The Unix socket needs a short path independent of the checkout path.
scratch=$(mktemp -d "${TMPDIR:-/tmp}/ada-jb.XXXXXX")
case "$build" in "$root"/.hrn/jetbrains-bin.*) ;; *) echo "unexpected build directory"; exit 1;; esac
case "$scratch" in "${TMPDIR:-/tmp}"/ada-jb.*) ;; *) echo "unexpected state directory"; exit 1;; esac
suffix=""
case "$(uname -s)" in MINGW*|MSYS*|CYGWIN*) suffix=".exe";; esac
cleanup() {
  local status=$?
  if [ -n "${fixture_ready:-}" ] && ! "$build/launcher$suffix" stop; then
    echo "JetBrains coordinator cleanup failed. Preserving $build and $scratch." >&2
    exit 1
  fi
  rm -rf -- "$build" "$scratch" || exit 1
  exit "$status"
}
trap cleanup EXIT
go build -tags=fakeengine -o "$build/adad$suffix" ./cmd/adad
go build -tags=fakeengine -o "$build/fakeengine$suffix" ./internal/executor/testdata/fakeengine
go build -tags=fakeengine -o "$build/editengine$suffix" ./desktop/e2e/editengine
go build -tags=fakeengine -o "$build/testseed$suffix" ./internal/store/testseed
go build -tags=fakeengine -o "$build/fakeendpoint$suffix" ./jetbrains/testdata/fakeendpoint
go build -o "$build/launcher$suffix" ./jetbrains/testdata/launcher
ADANEXT_JETBRAINS_BIN="$build"
if [ -n "$suffix" ]; then
  ADANEXT_JETBRAINS_BIN=$(cygpath -m "$build")
fi
export ADANEXT_JETBRAINS_BIN
cd jetbrains
./gradlew --no-daemon --dependency-verification strict check :plugin:checkPluginZip :plugin:verifyPlugin

export ADANEXT_NAME="jt-$$-$RANDOM"
export ADANEXT_STATE_DIR="$scratch/s"
if [ -n "$suffix" ]; then
  ADANEXT_STATE_DIR=$(cygpath -m "$ADANEXT_STATE_DIR")
fi
export ADANEXT_ENGINE="$ADANEXT_JETBRAINS_BIN/fakeengine$suffix"
hash=$(sha256sum "$build/fakeengine$suffix")
export ADANEXT_ENGINE_SHA256="${hash%% *}"
fixture_ready=1
unset ADANEXT_ADAD
if [ "${ADANEXT_JETBRAINS_REMOTE:-}" != "1" ]; then
  echo "Remote development IDE tests skipped: they need a JetBrains licence on this machine (ADANEXT_JETBRAINS_REMOTE=1 runs them)"
fi
if [ "$(uname -s)" = "Linux" ] && { [ "${CI:-}" = "true" ] || [ -z "${DISPLAY:-}" ]; }; then
  xvfb-run -a ./gradlew --no-daemon --dependency-verification strict :plugin:testUi
else
  ./gradlew --no-daemon --dependency-verification strict :plugin:testUi
fi
