//go:build !(linux && webkit2_41)

package main

import "context"

// hostTune is Linux WebKitGTK only (see browser_native_linux.go): WebView2 and WKWebView scroll smoothly already.
func hostTune(context.Context) {}
