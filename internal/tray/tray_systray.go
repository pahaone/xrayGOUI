//go:build windows || linux || freebsd || openbsd || netbsd

package tray

import (
	"log"
	"runtime"

	"fyne.io/systray"

	"xraygoui/internal/browser"
)

// runTray runs the fyne.io/systray loop. exit is the once-wrapped cleanup
// hook prepared by run.
func runTray(opts Options, exit func()) {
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
