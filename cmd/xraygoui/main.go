// xrayGOUI is a portable web interface for configuring and running Xray.
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"log"
	"net"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"runtime"
	"sync"
	"syscall"
	"time"

	"xraygoui/internal/appupdate"
	"xraygoui/internal/browser"
	"xraygoui/internal/config"
	"xraygoui/internal/geodata"
	"xraygoui/internal/runner"
	"xraygoui/internal/server"
	"xraygoui/internal/tray"
	"xraygoui/internal/version"
	"xraygoui/internal/xrayupdate"
)

// appendWriter appends log lines to a file, opening it only for the duration
// of each write: a permanently held handle would block readers on Windows.
type appendWriter struct{ path string }

func (w appendWriter) Write(p []byte) (int, error) {
	f, err := os.OpenFile(w.path, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o644)
	if err != nil {
		return len(p), nil // logging must never break the application
	}
	n, err := f.Write(p)
	_ = f.Close()
	return n, err
}

func main() {
	var (
		rootFlag  string
		dataFlag  string
		portFlag  int
		noBrowser bool
		showVer   bool
	)
	flag.StringVar(&rootFlag, "root", "", "Корневая папка приложения (по умолчанию — папка исполняемого файла)")
	flag.StringVar(&dataFlag, "data-dir", "", "Папка данных (по умолчанию <root>/data)")
	flag.IntVar(&portFlag, "port", 0, "Порт веб-интерфейса (перекрывает settings.json)")
	flag.BoolVar(&noBrowser, "no-browser", false, "Не открывать браузер автоматически")
	flag.BoolVar(&showVer, "version", false, "Показать версию и выйти")
	flag.Parse()

	if showVer {
		fmt.Printf("xrayGOUI %s\n", version.Current())
		return
	}

	root := rootFlag
	if root == "" {
		exe, err := os.Executable()
		if err != nil {
			log.Fatalf("failed to determine executable path: %v", err)
		}
		root = filepath.Dir(exe)
	}
	root, err := filepath.Abs(root)
	if err != nil {
		log.Fatal(err)
	}

	dataDir := dataFlag
	if dataDir == "" {
		dataDir = filepath.Join(root, "data")
	}
	store, err := config.NewStore(dataDir)
	if err != nil {
		log.Fatalf("failed to create data folder: %v", err)
	}
	// The application runs without a console (-H=windowsgui), so os.Stderr
	// is an invalid handle and writing to it fails — which would abort an
	// io.MultiWriter before the file is reached. Log to data/xraygoui.log
	// only; the file is opened and closed per write so it can be read (or
	// tailed) while the application is running.
	log.SetOutput(appendWriter{path: filepath.Join(dataDir, "xraygoui.log")})
	settings, err := store.LoadSettings()
	if err != nil {
		log.Fatalf("failed to load settings: %v", err)
	}
	if portFlag > 0 {
		if portFlag < 1 || portFlag > 65535 {
			log.Fatalf("-port must be between 1 and 65535")
		}
		settings.WebPort = portFlag
	}
	if err := store.SaveSettings(settings); err != nil {
		log.Fatalf("failed to save settings: %v", err)
	}

	xrayExe := filepath.Join(root, "Xray", "xray.exe")
	if runtime.GOOS != "windows" {
		xrayExe = filepath.Join(root, "Xray", "xray")
	}
	if _, err := os.Stat(xrayExe); err != nil {
		// Xray may be missing on a fresh install: the web interface still
		// starts and the core can be downloaded from the Xray update dialog
		// (click the Xray version badge in the header; see internal/xrayupdate).
		log.Printf("xrayGOUI: Xray not found (%s) — install it from the Xray update dialog", xrayExe)
	}
	webDir := filepath.Join(root, "web")
	if _, err := os.Stat(filepath.Join(webDir, "index.html")); err != nil {
		log.Fatalf("web interface not found: %s", webDir)
	}

	rn := runner.New(xrayExe)

	// Dedicated folder for geoip.dat / geosite.dat (downloaded and
	// refreshed by the geodata manager; existing files are migrated from
	// the Xray folder).
	geoDir := filepath.Join(root, "geodata")
	geo, err := geodata.NewManager(dataDir, geoDir, filepath.Dir(xrayExe))
	if err != nil {
		log.Fatalf("failed to create geo-data folder: %v", err)
	}
	rn.SetAssetDir(geoDir)
	geo.Start()

	// Xray core updater: checks GitHub for fresh releases in the background
	// (once a day and at startup) and can install/update Xray\xray.exe on demand.
	xrayUpd := xrayupdate.New(xrayExe)
	xrayUpd.SetVersionFn(rn.XrayVersion)
	xrayUpd.Start()

	// xrayGOUI update checker: only checks GitHub for a fresh application
	// release in the background (once a day and at startup). Downloading and
	// installing happen only on an explicit user command from the web UI
	// (see internal/appupdate).
	appExe, err := os.Executable()
	if err != nil {
		appExe = filepath.Join(root, "xraygoui.exe")
	}
	appUpd := appupdate.New(appExe)
	appUpd.Start()

	srv := server.New(store, rn, xrayExe, webDir, geo, xrayUpd, appUpd)
	// The self-update helper needs the process to exit; the tray loop owns
	// the main goroutine, so it is asked to quit via this channel.
	quitCh := make(chan struct{})
	var closeOnce sync.Once
	requestQuit := func() {
		closeOnce.Do(func() { close(quitCh) })
	}
	srv.SetAppQuit(requestQuit)

	// Graceful shutdown on Ctrl+C / SIGTERM (systemd, launchd, docker stop,
	// a terminal window): the same path as «Завершить» in the tray — stop
	// Xray, remember the running profile and shut the web server down.
	// Without it a signalled process would leave an orphaned Xray behind.
	sigCh := make(chan os.Signal, 2)
	signal.Notify(sigCh, os.Interrupt, syscall.SIGTERM)
	go func() {
		sig := <-sigCh
		log.Printf("xrayGOUI: received %s — shutting down", sig)
		requestQuit()
	}()

	addr := fmt.Sprintf("127.0.0.1:%d", settings.WebPort)
	url := fmt.Sprintf("http://%s/", addr)

	ln, err := net.Listen("tcp", addr)
	if err != nil {
		log.Fatal(err)
	}
	httpSrv := &http.Server{Handler: srv.Router()}
	go func() {
		if err := httpSrv.Serve(ln); err != nil && !errors.Is(err, http.ErrServerClosed) {
			log.Fatal(err)
		}
	}()
	if !noBrowser {
		go func() {
			time.Sleep(400 * time.Millisecond)
			browser.Open(url)
		}()
	}
	log.Printf("xrayGOUI %s: web interface available at %s", version.Current(), url)
	log.Printf("xrayGOUI: data stored in %s", dataDir)
	// Resume the profile that was running when the application was last shut
	// down, after cleaning up the leftovers of a previous instance. The work
	// runs in the background: the orphan scan queries Win32_Process and may
	// take a second, which the web interface should not wait for.
	go func() {
		// A previous instance may have been killed without stopping Xray
		// (e.g. via the Task Manager), leaving an orphan xray.exe that keeps
		// holding the ports and makes a new Xray fail to start. Terminate the
		// leftovers and remember the profiles they served. Runner.Start
		// waits for CleanupDone, so a manual start cannot race this scan.
		scan, err := runner.KillOrphanXray(xrayExe, dataDir, settings.MixedPort)
		rn.CleanupDone()
		if err != nil {
			log.Printf("xrayGOUI: failed to check for orphaned Xray processes: %v", err)
		}
		srv.SetForeignXray(scan.Foreign)
		// The marker remembers the profile running at the previous shutdown
		// (see SaveLastProfile in the OnExit callback below). It is consumed
		// on start: if the profile is stopped manually later, the next
		// launch stays idle instead of resurrecting it.
		resume := ""
		if name := store.LoadLastProfile(); name != "" {
			store.ClearLastProfile()
			if store.ProfileExists(name) {
				resume = name
			}
		}
		// Without a marker, fall back to the profile an orphan process was
		// serving: its generated config.json path reveals the profile folder.
		if resume == "" {
			for _, cfg := range scan.Configs {
				if name := config.ProfileNameOfConfig(cfg); name != "" && store.ProfileExists(name) {
					resume = name
					break
				}
			}
		}
		if resume != "" {
			srv.AutoStartProfile(resume)
		}
	}()
	// The tray blocks the main goroutine until «Завершить» is picked (or a
	// signal asks the application to quit); the OnExit callback then stops
	// Xray and shuts the web server down. On Linux without a reachable
	// session DBus the tray is skipped and Run only waits for quitCh.
	tray.Run(tray.Options{
		Tooltip: fmt.Sprintf("xrayGOUI %s", version.Current()),
		OpenURL: url,
		Quit:    quitCh,
		OnExit: func() {
			// Remember the running profile so the next start resumes it
			// automatically.
			if name := rn.CurrentProfile(); name != "" {
				_ = store.SaveLastProfile(name)
			}
			_ = rn.Stop()    // kill Xray if it is running
			srv.StopTunnel() // stop the in-process tunnel (AmneziaWG / SSH), if any
			ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
			defer cancel()
			_ = httpSrv.Shutdown(ctx)
		},
	})
}
