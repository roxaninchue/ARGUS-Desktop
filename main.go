// Argus Desktop: Argus, the Android assistant, as an app for Windows, macOS and Linux.
package main

import (
	"context"
	"embed"
	"fmt"
	"github.com/lacksonkapapahue/argus-desktop/internal/brand"
	"io/fs"
	"os"
	"runtime"
	"strings"
	"time"

	"github.com/wailsapp/wails/v2"
	"github.com/wailsapp/wails/v2/pkg/options"
	"github.com/wailsapp/wails/v2/pkg/options/assetserver"
	"github.com/wailsapp/wails/v2/pkg/options/linux"
	"github.com/wailsapp/wails/v2/pkg/options/mac"
	"github.com/wailsapp/wails/v2/pkg/options/windows"

	"github.com/lacksonkapapahue/argus-desktop/internal/config"
	"github.com/lacksonkapapahue/argus-desktop/internal/inlineassets"
	"github.com/lacksonkapapahue/argus-desktop/internal/llm"
	"github.com/lacksonkapapahue/argus-desktop/internal/oswin"
	"github.com/lacksonkapapahue/argus-desktop/internal/sched"
	"github.com/lacksonkapapahue/argus-desktop/internal/screen"
	"github.com/lacksonkapapahue/argus-desktop/internal/sysinfo"
	"github.com/lacksonkapapahue/argus-desktop/internal/tools"
)

//go:embed all:frontend/dist
var assets embed.FS

//go:embed build/appicon.png
var icon []byte

var version = "dev"

func main() {
	traceMark("main_enter")
	loopbackNoProxy() // before the webview starts: it reads the proxy settings once
	if len(os.Args) > 2 && os.Args[1] == "run-job" {
		code := runJob(os.Args[2])
		jobNotify(os.Args[2], code)
		os.Exit(code)
	}
	if len(os.Args) > 1 && os.Args[1] == "__screen" {
		os.Exit(screen.HelperMain(os.Args[2:])) // the screen-reading helper (internal/screen)
	}
	if parseFlags(os.Args[1:]).version {
		fmt.Println(brand.NAME + " Desktop " + version) // no window, no second-launch hand-over (shell.go secondShows)
		return
	}
	if os.Getenv(brand.UPPER) == "1" {
		// Argus's own shells set ARGUS=1 (internal/tools/shell.go). A launch from one is marked, so the running
		// Argus doesn't jump over the app the user is in (2026-12-09; shell.go secondShows).
		os.Args = append(os.Args, "--from-argus")
	}
	flags := parseFlags(os.Args[1:])
	chooseHome(flags)                          // the user picker: which user's home this launch opens (users_app.go), before anything reads config.Dir()
	launchDesktop = desktopModeAtLaunch(flags) // read before the window exists: fullscreen and frameless are fixed at start
	app := NewApp()
	app.flags = flags
	if app.flags.relaunch {
		// An update or a user switch restarted us: let the old copy quit and free the single-instance lock. With
		// --after, wait for that process itself (a shutdown can take longer than any fixed pause); else the old pause.
		waitForExit(app.flags.after, 2500*time.Millisecond, 20*time.Second)
	}
	traceMark("wails_run")
	pages := appAssets()
	minW, minH := oswin.MinSize(runtime.GOOS, os.Getenv) // smaller on tiling desktops, which force windows into tiles (internal/oswin)
	err := wails.Run(&options.App{
		Title:            brand.NAME,
		Width:            1180,
		Height:           780,
		MinWidth:         minW,
		MinHeight:        minH,
		BackgroundColour: launchBackground(),
		AssetServer:      &assetserver.Options{Assets: pages, Handler: browserFrameHandler(viewHandler(replyFileHandler(imageHandler(csvChartHandler(mediaHandler())))))}, // /argus/browser/frame/*: live browser frames (browser_app.go); /argus/view/*: files in the in-app viewer (viewer_app.go); /argus/file/*: files attached to replies (reply_files.go); /argus/img/*: images shown in the chat (imgshow.go); /media/*: Music + Video files (media_app.go); /csvkit/chart/*: CSV report charts (csv_app.go)
		OnStartup:        app.startup,
		OnShutdown:       app.shutdown,
		OnDomReady:       func(ctx context.Context) { traceMark("dom_ready"); hostTune(ctx) },
		OnBeforeClose:    func(ctx context.Context) bool { return app.beforeClose(ctx) },
		StartHidden:      app.flags.background,
		Frameless:        launchFrameless(),   // Windows always (custom title-bar buttons in #top); every OS in Desktop mode
		WindowStartState: launchWindowState(), // Desktop mode: fullscreen over the whole screen (desktopmode.go)
		SingleInstanceLock: &options.SingleInstanceLock{
			UniqueId:               "com.argus.desktop",
			OnSecondInstanceLaunch: func(d options.SecondInstanceData) { go app.secondInstance(d.Args) },
		},
		DragAndDrop: &options.DragAndDrop{EnableFileDrop: true}, // files dropped on the window attach to the message
		Bind:        []interface{}{app},
		Windows:     &windows.Options{Theme: windows.SystemDefault},
		Mac: &mac.Options{
			TitleBar: mac.TitleBarHiddenInset(),
			About:    &mac.AboutInfo{Title: brand.NAME, Message: brand.NAME + " " + version, Icon: icon},
			OnUrlOpen: func(u string) {
				go func() { app.waitReady(); app.routeURL(u) }()
			},
		},
		Linux: &linux.Options{Icon: icon, ProgramName: "argus"},
	})
	if err != nil {
		fmt.Println("Error:", err)
	}
}

// runJob is what the OS scheduler calls for jobs made in the app.
func runJob(name string) int {
	j, ok := sched.Get(name)
	if !ok {
		return 2
	}
	if j.Once() {
		defer sched.Remove(name) // one-time reminders don't come back next year
	}
	log, err := sched.LogWriter(name)
	if err != nil {
		return 1
	}
	defer log.Close()
	fmt.Fprintf(log, "\n=== %s ===\n", time.Now().Format("2006-01-02 15:04:05"))
	info := sysinfo.Detect()
	dir := j.Dir
	if st, err := os.Stat(dir); err != nil || !st.IsDir() {
		dir = info.Home
	}
	if j.Command != "" {
		r := tools.NewShell(info.Shell, info.ShellPath, dir).Run(j.Command, 2*time.Hour)
		fmt.Fprintln(log, r)
		if strings.HasPrefix(r, "exit 0") {
			return 0
		}
		return 1
	}
	cfg := config.Load()
	box := &sysinfo.Box{}
	box.Set(info)
	env := &tools.Env{Info: box, Root: dir, Shell: tools.NewShell(info.Shell, info.ShellPath, dir), Jobs: &tools.Jobs{}}
	env.Confirm = func(t, d string) bool { fmt.Fprintf(log, "[declined, nobody to ask] %s %s\n", t, d); return false }
	defer env.Jobs.StopAll()
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Minute)
	defer cancel()
	hist := []llm.Message{{Role: "system", Content: "You are " + brand.NAME + " running a scheduled job unattended on the user's PC. Do the task with your tools, then report the result briefly." + nowLine(time.Now()) + "\n\nPC PROFILE\n" + info.Summary()}, {Role: "user", Content: j.Prompt}}
	for step := 0; step < 30; step++ {
		r, err := llm.Complete(ctx, cfg, hist, tools.All(), nil)
		if err != nil {
			fmt.Fprintln(log, "Error:", err)
			return 1
		}
		n := llm.NormalizeCalls(r.ToolCalls, tools.Names())
		hist = append(hist, llm.Message{Role: "assistant", Content: r.Text, ToolCalls: n.Calls})
		if len(n.Dropped) > 0 {
			fmt.Fprintln(log, "[skipped malformed tool calls]", strings.Join(n.Dropped, "; "))
		}
		if len(n.Calls) == 0 {
			fmt.Fprintln(log, r.Text)
			return 0
		}
		for _, tc := range n.Calls {
			hist = append(hist, llm.Message{Role: "tool", ToolCallID: tc.ID, Name: tc.Function.Name, Content: tools.Run(env, tc.Function.Name, tc.Function.Arguments)})
		}
	}
	return 1
}

// appAssets is the embedded frontend with index.html's scripts and stylesheets written into the page, so the
// webview makes about 15 requests at startup instead of about 150 (internal/inlineassets says why and how).
// ARGUS_INLINE_ASSETS=0 serves the files one by one, as they are written.
func appAssets() fs.FS {
	dist, err := fs.Sub(assets, "frontend/dist")
	if err != nil {
		return assets
	}
	pages, st := inlineassets.Wrap(dist)
	traceMark(fmt.Sprintf("inline_assets scripts=%d styles=%d kept=%d", st.Scripts, st.Styles, st.Kept))
	return pages
}
