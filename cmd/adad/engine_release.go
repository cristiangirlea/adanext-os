//go:build !fakeengine

package main

import "net/http"

// testEngineFlag is false in every build but the fakeengine test build: only the embedded pin
// names the engine's hash.
const testEngineFlag = false

func testControl(h http.Handler) http.Handler { return h }
