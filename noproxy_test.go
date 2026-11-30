package main

import (
	"os"
	"testing"
)

func TestLoopbackNeverGoesThroughAProxy(t *testing.T) {
	if got := withLoopback(""); got != "localhost,127.0.0.1,::1" {
		t.Fatalf("empty: %q", got)
	}
	if got := withLoopback("corp.local, localhost"); got != "corp.local,localhost,127.0.0.1,::1" {
		t.Fatalf("kept: %q", got)
	}
	if got := withLoopback("*"); got != "*" {
		t.Fatalf("star: %q", got)
	}
	t.Setenv("HTTP_PROXY", "http://proxy:8003")
	t.Setenv("no_proxy", "")
	t.Setenv("NO_PROXY", "")
	loopbackNoProxy()
	if os.Getenv("no_proxy") != "localhost,127.0.0.1,::1" || os.Getenv("NO_PROXY") != "localhost,127.0.0.1,::1" {
		t.Fatalf("env: %q %q", os.Getenv("no_proxy"), os.Getenv("NO_PROXY"))
	}
}
