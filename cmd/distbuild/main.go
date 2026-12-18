// distbuild assembles a portable distribution of xrayGOUI: the compiled
// executable, the web interface and the Xray runtime files are collected
// into a single folder that can be copied anywhere and run as-is. The result
// is optionally packed into a zip archive named after the release asset
// (xraygoui-<version>-<os>-<arch>.zip) together with its SHA256 checksum
// file. The target platform is selected with -goos/-goarch, so a Linux
// distribution can be assembled from Windows and vice versa.
package main

import (
	"archive/zip"
	"crypto/sha256"
	"encoding/hex"
	"flag"
	"fmt"
	"io"
	"log"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"

	"xraygoui/internal/version"
)

func main() {
	var (
		distDir string
		skipZip bool
		goos    string
		goarch  string
		xrayDir string
	)
	flag.StringVar(&distDir, "dist", "dist", "Папка для дистрибутива")
	flag.BoolVar(&skipZip, "skip-zip", false, "Не создавать zip-архив и файл .sha256")
	flag.StringVar(&goos, "goos", runtime.GOOS, "Целевая ОС сборки (windows, linux)")
	flag.StringVar(&goarch, "goarch", runtime.GOARCH, "Целевая архитектура сборки (amd64, arm64, 386)")
	flag.StringVar(&xrayDir, "xray-dir", "", "Папка с ядром Xray (по умолчанию <корень проекта>/Xray)")
	flag.Parse()

	root, err := findModuleRoot()
	if err != nil {
		log.Fatal(err)
	}
	if !filepath.IsAbs(distDir) {
		distDir = filepath.Join(root, distDir)
	}
	if xrayDir == "" {
		xrayDir = filepath.Join(root, "Xray")
	} else if !filepath.IsAbs(xrayDir) {
		xrayDir = filepath.Join(root, xrayDir)
	}
	if info, err := os.Stat(xrayDir); err != nil || !info.IsDir() {
		log.Fatalf("Xray core folder not found: %s — download the release archive from https://github.com/XTLS/Xray-core/releases, unpack it there (or pass -xray-dir)", xrayDir)
	}
	xrayBin := "xray"
	if goos == "windows" {
		xrayBin += ".exe"
	}
	if _, err := os.Stat(filepath.Join(xrayDir, xrayBin)); err != nil {
		log.Fatalf("Xray core for %s (%s) not found in %s — download Xray-%s from https://github.com/XTLS/Xray-core/releases and unpack it there", goos, xrayBin, xrayDir, xrayReleaseHint(goos, goarch))
	}

	ver := version.Current()
	archiveName, err := assetName(ver, goos, goarch)
	if err != nil {
		log.Fatal(err)
	}

	appDir := filepath.Join(distDir, "xraygoui")
	if err := os.RemoveAll(appDir); err != nil {
		log.Fatalf("failed to clean %s: %v", appDir, err)
	}
	if err := os.MkdirAll(appDir, 0o755); err != nil {
		log.Fatal(err)
	}

	exeName := "xraygoui"
	if goos == "windows" {
		exeName += ".exe"
	}
	if err := buildApp(root, filepath.Join(appDir, exeName), goos, goarch); err != nil {
		log.Fatal(err)
	}
	log.Printf("built %s (%s/%s)", exeName, goos, goarch)

	if err := copyDir(filepath.Join(root, "web"), filepath.Join(appDir, "web")); err != nil {
		log.Fatalf("failed to copy web/: %v", err)
	}
	log.Print("copied web/")

	if err := copyDir(xrayDir, filepath.Join(appDir, "Xray")); err != nil {
		log.Fatalf("failed to copy Xray/: %v", err)
	}
	log.Print("copied Xray/")

	if err := os.MkdirAll(filepath.Join(appDir, "data"), 0o755); err != nil {
		log.Fatal(err)
	}
	log.Print("created data/")

	if !skipZip {
		zipPath := filepath.Join(distDir, archiveName)
		if err := zipDir(appDir, zipPath); err != nil {
			log.Fatalf("failed to create archive: %v", err)
		}
		size, _ := fileSize(zipPath)
		log.Printf("archive created: %s (%s)", zipPath, humanSize(size))

		sum, err := writeSha256(zipPath)
		if err != nil {
			log.Fatalf("failed to write checksum: %v", err)
		}
		log.Printf("checksum: %s  %s", sum, archiveName)
	}

	total, err := dirSize(appDir)
	if err == nil {
		log.Printf("distribution ready: %s (%s)", appDir, humanSize(total))
	}
}

// findModuleRoot walks up from the working directory until go.mod is found.
func findModuleRoot() (string, error) {
	dir, err := os.Getwd()
	if err != nil {
		return "", err
	}
	for {
		if _, err := os.Stat(filepath.Join(dir, "go.mod")); err == nil {
			return dir, nil
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			return "", fmt.Errorf("go.mod not found above %s", dir)
		}
		dir = parent
	}
}

// assetName returns the release archive name for the target platform, e.g.
// "xraygoui-1.25.0-windows-x64.zip" (the same naming scheme the built-in
// updater and install.ps1 expect).
func assetName(ver, goos, goarch string) (string, error) {
	var arch string
	switch goarch {
	case "amd64":
		arch = "x64"
	case "arm64":
		arch = "arm64"
	case "386":
		arch = "x86"
	default:
		return "", fmt.Errorf("unsupported architecture %q", goarch)
	}
	switch goos {
	case "windows", "linux":
	default:
		return "", fmt.Errorf("unsupported OS %q", goos)
	}
	return fmt.Sprintf("xraygoui-%s-%s-%s.zip", ver, goos, arch), nil
}

// xrayReleaseHint returns the Xray-core release asset name for the target
// platform (a hint shown when the core is missing).
func xrayReleaseHint(goos, goarch string) string {
	switch goos + "/" + goarch {
	case "windows/amd64":
		return "windows-64"
	case "linux/amd64":
		return "linux-64"
	case "linux/arm64":
		return "linux-arm64-v8a"
	case "windows/arm64":
		return "windows-arm64-v8a"
	}
	return goos + "-" + goarch
}

// buildApp compiles the application with stripped debug information for the
// target platform. On Windows the console window is suppressed
// (-H=windowsgui): the app runs in the system tray instead. Cross-compiling
// is done via GOOS/GOARCH; CGO is disabled so the build does not depend on a
// C toolchain.
func buildApp(root, outPath, goos, goarch string) error {
	ldflags := "-s -w"
	if goos == "windows" {
		ldflags += " -H=windowsgui"
	}
	cmd := exec.Command("go", "build", "-ldflags", ldflags, "-o", outPath, "./cmd/xraygoui")
	cmd.Dir = root
	cmd.Env = append(os.Environ(),
		"GOOS="+goos,
		"GOARCH="+goarch,
		"CGO_ENABLED=0",
	)
	cmd.Stdout = os.Stdout
	cmd.Stderr = os.Stderr
	return cmd.Run()
}

// copyDir copies a directory tree, skipping VCS metadata.
func copyDir(src, dst string) error {
	return filepath.WalkDir(src, func(path string, d os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			if d.Name() == ".git" {
				return filepath.SkipDir
			}
			return os.MkdirAll(filepath.Join(dst, rel(path, src)), 0o755)
		}
		return copyFile(path, filepath.Join(dst, rel(path, src)))
	})
}

func copyFile(src, dst string) error {
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()
	if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
		return err
	}
	out, err := os.Create(dst)
	if err != nil {
		return err
	}
	if _, err := io.Copy(out, in); err != nil {
		out.Close()
		return err
	}
	info, err := os.Stat(src)
	if err != nil {
		out.Close()
		return err
	}
	return out.Chmod(info.Mode())
}

// archiveMode returns the file mode stored in the archive. The executable
// files (the app itself and the Xray core) are always stored as 0755 so the
// Linux distribution stays runnable after unpacking, regardless of the file
// mode on the build host.
func archiveMode(info os.FileInfo, name string) os.FileMode {
	if info.IsDir() {
		return os.ModeDir | 0o755
	}
	switch strings.ToLower(name) {
	case "xraygoui", "xraygoui.exe", "xray", "xray.exe":
		return 0o755
	}
	if info.Mode()&0o111 != 0 {
		return 0o755
	}
	return 0o644
}

// zipDir packs the folder into a zip archive; entries are stored with the
// folder name as the top-level prefix (xraygoui/...) and keep their
// executable bits.
func zipDir(src, zipPath string) error {
	prefix := filepath.Base(src)
	out, err := os.Create(zipPath)
	if err != nil {
		return err
	}
	w := zip.NewWriter(out)
	walkErr := filepath.WalkDir(src, func(path string, d os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		relPath, err := filepath.Rel(src, path)
		if err != nil {
			return err
		}
		if relPath == "." {
			return nil
		}
		name := prefix + "/" + filepath.ToSlash(relPath)
		info, err := d.Info()
		if err != nil {
			return err
		}
		h := &zip.FileHeader{
			Name:     name,
			Modified: info.ModTime(),
		}
		if d.IsDir() {
			h.Name += "/"
			h.Method = zip.Store
			h.SetMode(archiveMode(info, d.Name()))
			_, err := w.CreateHeader(h)
			return err
		}
		h.Method = zip.Deflate
		h.SetMode(archiveMode(info, d.Name()))
		fw, err := w.CreateHeader(h)
		if err != nil {
			return err
		}
		in, err := os.Open(path)
		if err != nil {
			return err
		}
		_, copyErr := io.Copy(fw, in)
		if closeErr := in.Close(); copyErr == nil {
			copyErr = closeErr
		}
		return copyErr
	})
	closeErr := w.Close()
	if walkErr != nil {
		_ = out.Close()
		return walkErr
	}
	if closeErr != nil {
		_ = out.Close()
		return closeErr
	}
	return out.Close()
}

// writeSha256 writes "<archive>.sha256" next to the archive in the format
// accepted by sha256sum -c: "<hex>  <archive name>\n".
func writeSha256(zipPath string) (string, error) {
	in, err := os.Open(zipPath)
	if err != nil {
		return "", err
	}
	defer in.Close()
	h := sha256.New()
	if _, err := io.Copy(h, in); err != nil {
		return "", err
	}
	sum := hex.EncodeToString(h.Sum(nil))
	line := sum + "  " + filepath.Base(zipPath) + "\n"
	if err := os.WriteFile(zipPath+".sha256", []byte(line), 0o644); err != nil {
		return "", err
	}
	return sum, nil
}

func rel(path, base string) string {
	r, err := filepath.Rel(base, path)
	if err != nil {
		r = path
	}
	return r
}

func fileSize(path string) (int64, error) {
	info, err := os.Stat(path)
	if err != nil {
		return 0, err
	}
	return info.Size(), nil
}

func dirSize(dir string) (int64, error) {
	var total int64
	err := filepath.WalkDir(dir, func(_ string, d os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if !d.IsDir() {
			info, err := d.Info()
			if err != nil {
				return err
			}
			total += info.Size()
		}
		return nil
	})
	return total, err
}

func humanSize(n int64) string {
	const unit = 1024
	if n < unit {
		return fmt.Sprintf("%d B", n)
	}
	units := []string{"KB", "MB", "GB"}
	value := float64(n)
	for _, u := range units {
		value /= unit
		if value < unit {
			return fmt.Sprintf("%.1f %s", value, u)
		}
	}
	return fmt.Sprintf("%.1f TB", value/unit)
}
