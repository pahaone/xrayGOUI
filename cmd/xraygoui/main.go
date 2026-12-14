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
	"path/filepath"
	"runtime"
	"time"

	"xraygoui/internal/browser"
	"xraygoui/internal/config"
	"xraygoui/internal/geodata"
	"xraygoui/internal/runner"
	"xraygoui/internal/server"
	"xraygoui/internal/tray"
	"xraygoui/internal/version"
)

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
			log.Fatalf("не удалось определить путь к исполняемому файлу: %v", err)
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
		log.Fatalf("не удалось создать папку данных: %v", err)
	}
	settings, err := store.LoadSettings()
	if err != nil {
		log.Fatalf("не удалось загрузить настройки: %v", err)
	}
	if portFlag > 0 {
		if portFlag < 1 || portFlag > 65535 {
			log.Fatalf("порт -port должен быть от 1 до 65535")
		}
		settings.WebPort = portFlag
	}
	if err := store.SaveSettings(settings); err != nil {
		log.Fatalf("не удалось сохранить настройки: %v", err)
	}

	xrayExe := filepath.Join(root, "Xray", "xray.exe")
	if runtime.GOOS != "windows" {
		xrayExe = filepath.Join(root, "Xray", "xray")
	}
	if _, err := os.Stat(xrayExe); err != nil {
		log.Fatalf("Xray не найден: %s", xrayExe)
	}
	webDir := filepath.Join(root, "web")
	if _, err := os.Stat(filepath.Join(webDir, "index.html")); err != nil {
		log.Fatalf("веб-интерфейс не найден: %s", webDir)
	}

	rn := runner.New(xrayExe)

	// Dedicated folder for geoip.dat / geosite.dat (downloaded and
	// refreshed by the geodata manager; existing files are migrated from
	// the Xray folder).
	geoDir := filepath.Join(root, "geodata")
	geo, err := geodata.NewManager(dataDir, geoDir, filepath.Dir(xrayExe))
	if err != nil {
		log.Fatalf("не удалось создать папку geo-данных: %v", err)
	}
	rn.SetAssetDir(geoDir)
	geo.Start()

	srv := server.New(store, rn, xrayExe, webDir, geo)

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
	log.Printf("xrayGOUI %s: веб-интерфейс доступен по адресу %s", version.Current(), url)
	log.Printf("xrayGOUI: данные хранятся в %s", dataDir)
	// Resume the profile that was running when the application was last shut
	// down, after cleaning up the leftovers of a previous instance. The work
	// runs in the background: the orphan scan queries Win32_Process and may
	// take a second, which the web interface should not wait for.
	go func() {
		// A previous instance may have been killed without stopping Xray
		// (e.g. via the Task Manager), leaving an orphan xray.exe that keeps
		// holding the ports and makes a new Xray fail to start. Terminate the
		// leftovers and remember the profiles they served.
		orphanConfigs, err := runner.KillOrphanXray(xrayExe)
		if err != nil {
			log.Printf("xrayGOUI: проверка осиротевших процессов Xray не удалась: %v", err)
		}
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
			for _, cfg := range orphanConfigs {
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
	// The tray blocks the main goroutine until «Завершить» is picked; the
	// OnExit callback then stops Xray and shuts the web server down.
	tray.Run(tray.Options{
		Tooltip: fmt.Sprintf("xrayGOUI %s", version.Current()),
		OpenURL: url,
		OnExit: func() {
			// Remember the running profile so the next start resumes it
			// automatically.
			if name := rn.CurrentProfile(); name != "" {
				_ = store.SaveLastProfile(name)
			}
			_ = rn.Stop() // kill Xray if it is running
			ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
			defer cancel()
			_ = httpSrv.Shutdown(ctx)
		},
	})
}
