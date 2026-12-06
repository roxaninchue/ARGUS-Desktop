package main

import "sync/atomic"

// hostRender is what the app window renders with, filled by hostTune on Linux (WebKitGTK version, smooth scrolling,
// DMA-BUF renderer). Empty elsewhere.
var hostRender atomic.Value

// RenderInfo reports how the app window renders (Linux only; empty elsewhere), for bug reports about smoothness.
func (a *App) RenderInfo() string { s, _ := hostRender.Load().(string); return s }
