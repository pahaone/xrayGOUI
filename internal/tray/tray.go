// Package tray places the application icon in the system notification
// area (system tray) with a context menu: «Открыть интерфейс» opens the
// web UI in the browser, «Завершить» shuts the application down.
package tray

import (
	_ "embed"

	"fyne.io/systray"

	"xraygoui/internal/browser"
)

// iconData is the tray icon (32×32 ICO, embedded into the binary).
//
//go:embed icon.ico
var iconData []byte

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
	// the process to exit before it can replace the executable). Closing
	// the channel behaves like «Завершить»: OnExit runs and Run returns.
	Quit <-chan struct{}
}

// Run shows the tray icon and blocks until the user chooses «Завершить».
// On Windows the message loop lives on the calling (main) goroutine, so
// Run must be called from main.
func Run(opts Options) {
	onReady := func() {
		systray.SetIcon(iconData)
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
	systray.Run(onReady, func() {
		if opts.OnExit != nil {
			opts.OnExit()
		}
	})
}
