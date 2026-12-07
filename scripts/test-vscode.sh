#!/usr/bin/env bash
# The VS Code extension in VS Code's own test host -> real coordinator -> fake engine. No model
# calls. Needs vscode/ built (npm run build); downloads the pinned VS Code into vscode/.vscode-test.
set -euo pipefail
cd "$(dirname "$0")/.."
export GOFLAGS="${GOFLAGS:-} -p=4"
if [ "${ADANEXT_SKIP_E2E:-}" = "1" ]; then
  if [ "${CI:-}" = "true" ]; then
    echo "ADANEXT_SKIP_E2E=1 is only for local runs; CI must run the extension's host tests"
    exit 1
  fi
  echo "extension host tests explicitly skipped: ADANEXT_SKIP_E2E=1"
  exit 0
fi
mkdir -p .hrn
root=$(pwd -P)
build=$(mktemp -d "$root/.hrn/vscode-bin.XXXXXX")
# Only this mktemp directory inside this checkout can be removed by the trap.
case "$build" in "$root"/.hrn/vscode-bin.*) ;; *) echo "unexpected build directory"; exit 1;; esac
trap 'rm -rf -- "$build"' EXIT
suffix=""
case "$(uname -s)" in MINGW*|MSYS*|CYGWIN*) suffix=".exe";; esac
go build -tags=fakeengine -o "$build/adad$suffix" ./cmd/adad
go build -tags=fakeengine -o "$build/fakeengine$suffix" ./internal/executor/testdata/fakeengine
go build -tags=fakeengine -o "$build/editengine$suffix" ./desktop/e2e/editengine
go build -tags=fakeengine -o "$build/testseed$suffix" ./internal/store/testseed
if [ -n "$suffix" ]; then
  export ADANEXT_E2E_BIN
  ADANEXT_E2E_BIN=$(cygpath -m "$build")
else
  export ADANEXT_E2E_BIN="$build"
fi
cd vscode
ADA_BUILD=test npx vite build --logLevel warn
if [ "$(uname -s)" = "Linux" ] && [ -z "${DISPLAY:-}" ]; then
  xvfb-run -a node dist-test/run.cjs
else
  node dist-test/run.cjs
fi
