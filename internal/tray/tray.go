// Package tray places the application icon in the system notification
// area (system tray) with a context menu: «Открыть интерфейс» opens the
// web UI in the browser, «Завершить» shuts the application down.
//
// On Linux the tray is implemented by fyne.io/systray through the
// StatusNotifier/DBus protocol. When no session bus is available (headless
// server, SSH session, container) the tray is skipped: the application
// still runs and serves the web UI, and Run waits for Quit so the process
// can be shut down gracefully by a signal.
package tray

import (
	_ "embed"
	"log"
	"runtime"
	"sync"

	"fyne.io/systray"

	"xraygoui/internal/browser"
)

// iconData is the tray icon (32×32 ICO, embedded into the binary). Windows
// uses this file.
//
//go:embed icon.ico
var iconData []byte

// iconPNG is the same icon in PNG format: the Linux implementation of
// fyne.io/systray decodes the icon with image.Decode (PNG/JPEG only), so
// the ICO file is not accepted there.
//
//go:embed icon.png
var iconPNG []byte

// iconFor returns the embedded icon in the format expected by the given
// platform.
func iconFor(goos string) []byte {
	switch goos {
	case "linux", "freebsd", "openbsd", "netbsd":
		return iconPNG
	}
	return iconData
}

// Options configures the tray icon and the shutdown behaviour.
type Options struct {
	// Tooltip is shown when the mouse hovers over the icon.
	Tooltip string
	// OpenURL is the web interface address opened by «Открыть интерфейс».
	OpenURL string
	// OnExit is called after the user chose «Завершить», before Run
	// returns — perform the cleanup there (stop Xray, shut the server).
	OnExit func()
	// Quit requests a graceful shutdown (e.g. the self-update helper needs
	// the process to exit before it can replace the executable, or a
	// SIGTERM/SIGINT was received). Closing the channel behaves like
	// «Завершить»: OnExit runs and Run returns.
	Quit <-chan struct{}
}

// Run shows the tray icon and blocks until the user chooses «Завершить»
// (or Quit is closed). On Windows the message loop lives on the calling
// (main) goroutine, so Run must be called from main.
//
// On Linux the tray requires a reachable session DBus; without it the
// application runs headless and Run only waits for Quit.
func Run(opts Options) {
	run(opts, trayAvailable())
}

// run is the testable core of Run: withTray selects between the system
// tray loop and the headless mode.
func run(opts Options, withTray bool) {
	// OnExit runs at most once, no matter how the loop is terminated.
	onExit := opts.OnExit
	var once sync.Once
	exit := func() {
		once.Do(func() {
			if onExit != nil {
				onExit()
			}
		})
	}
	opts.OnExit = exit

	if !withTray {
		runHeadless(opts)
		return
	}

	// A broken tray environment must not prevent the application from
	// shutting down cleanly: if fyne.io/systray panics (e.g. its DBus
	// connection disappears before the loop stops), the exit hook still
	// runs and Run returns normally.
	defer func() {
		if r := recover(); r != nil {
			log.Printf("xrayGOUI: tray loop stopped unexpectedly: %v", r)
			exit()
		}
	}()

	systray.Run(onReady(opts), exit)
}

// runHeadless waits for Quit and performs the cleanup without a tray icon.
func runHeadless(opts Options) {
	log.Printf("xrayGOUI: system tray is unavailable (no desktop session bus) — running headless; stop the process (Ctrl+C / SIGTERM) to exit")
	if opts.Quit == nil {
		log.Printf("xrayGOUI: no quit channel provided — exiting")
		return
	}
	<-opts.Quit
	if opts.OnExit != nil {
		opts.OnExit()
	}
}

func onReady(opts Options) func() {
	icon := iconFor(runtime.GOOS)
	return func() {
		systray.SetIcon(icon)
		systray.SetTitle("xrayGOUI")
		systray.SetTooltip(opts.Tooltip)
		mOpen := systray.AddMenuItem("Открыть интерфейс", "Открыть веб-интерфейс в браузере")
		systray.AddSeparator()
		mQuit := systray.AddMenuItem("Завершить", "Остановить Xray и закрыть приложение")
		go func() {
			for {
				select {
				case <-mOpen.ClickedCh:
					browser.Open(opts.OpenURL)
				case <-mQuit.ClickedCh:
					systray.Quit()
					return
				case <-opts.Quit:
					systray.Quit()
					return
				}
			}
		}()
	}
}
