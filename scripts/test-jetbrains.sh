#!/usr/bin/env bash
# The Kotlin client against a real coordinator, a fake engine and a fault-injecting local peer.
set -euo pipefail
cd "$(dirname "$0")/.."
export GOFLAGS="${GOFLAGS:-} -p=4"
if [ "${ADANEXT_SKIP_E2E:-}" = "1" ]; then
  if [ "${CI:-}" = "true" ]; then
    echo "ADANEXT_SKIP_E2E=1 is only for local runs; CI must run the JetBrains client tests"
    exit 1
  fi
  echo "JetBrains client tests explicitly skipped: ADANEXT_SKIP_E2E=1"
  exit 0
fi
mkdir -p .hrn
root=$(pwd -P)
build=$(mktemp -d "$root/.hrn/jetbrains-bin.XXXXXX")
# Only this mktemp directory inside this checkout can be removed by the trap.
case "$build" in "$root"/.hrn/jetbrains-bin.*) ;; *) echo "unexpected build directory"; exit 1;; esac
trap 'rm -rf -- "$build"' EXIT
suffix=""
case "$(uname -s)" in MINGW*|MSYS*|CYGWIN*) suffix=".exe";; esac
go build -tags=fakeengine -o "$build/adad$suffix" ./cmd/adad
go build -tags=fakeengine -o "$build/fakeengine$suffix" ./internal/executor/testdata/fakeengine
go build -tags=fakeengine -o "$build/testseed$suffix" ./internal/store/testseed
go build -tags=fakeengine -o "$build/fakeendpoint$suffix" ./jetbrains/testdata/fakeendpoint
if [ -n "$suffix" ]; then
  export ADANEXT_JETBRAINS_BIN
  ADANEXT_JETBRAINS_BIN=$(cygpath -m "$build")
else
  export ADANEXT_JETBRAINS_BIN="$build"
fi
cd jetbrains
./gradlew --no-daemon check
