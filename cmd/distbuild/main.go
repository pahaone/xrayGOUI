// distbuild assembles a portable distribution of xrayGOUI: the compiled
// executable, the web interface, the Xray runtime files and the stop scripts
// are collected into a single folder that can be copied anywhere and run
// as-is. The result is optionally packed into a zip archive.
package main

import (
	"archive/zip"
	"flag"
	"fmt"
	"io"
	"log"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
)

func main() {
	var (
		distDir string
		skipZip bool
	)
	flag.StringVar(&distDir, "dist", "dist", "Папка для дистрибутива")
	flag.BoolVar(&skipZip, "skip-zip", false, "Не создавать zip-архив")
	flag.Parse()

	root, err := findModuleRoot()
	if err != nil {
		log.Fatal(err)
	}
	if !filepath.IsAbs(distDir) {
		distDir = filepath.Join(root, distDir)
	}
	appDir := filepath.Join(distDir, "xraygoui")

	if err := os.RemoveAll(appDir); err != nil {
		log.Fatalf("не удалось очистить %s: %v", appDir, err)
	}
	if err := os.MkdirAll(appDir, 0o755); err != nil {
		log.Fatal(err)
	}

	exeName := "xraygoui"
	if runtime.GOOS == "windows" {
		exeName += ".exe"
	}
	if err := buildApp(root, filepath.Join(appDir, exeName)); err != nil {
		log.Fatal(err)
	}
	log.Printf("собран %s", exeName)

	if err := copyDir(filepath.Join(root, "web"), filepath.Join(appDir, "web")); err != nil {
		log.Fatalf("не удалось скопировать web/: %v", err)
	}
	log.Print("скопирована папка web/")

	if err := copyDir(filepath.Join(root, "Xray"), filepath.Join(appDir, "Xray")); err != nil {
		log.Fatalf("не удалось скопировать Xray/: %v", err)
	}
	log.Print("скопирована папка Xray/")

	for _, name := range []string{"stop.cmd", "stop.ps1"} {
		if err := copyFile(filepath.Join(root, name), filepath.Join(appDir, name)); err != nil {
			log.Fatalf("не удалось скопировать %s: %v", name, err)
		}
	}
	log.Print("скопированы stop.cmd, stop.ps1")

	if err := os.MkdirAll(filepath.Join(appDir, "data"), 0o755); err != nil {
		log.Fatal(err)
	}
	log.Print("создана папка data/")

	if !skipZip {
		zipPath := filepath.Join(distDir, "xraygoui-dist.zip")
		if err := zipDir(appDir, zipPath); err != nil {
			log.Fatalf("не удалось создать архив: %v", err)
		}
		size, _ := fileSize(zipPath)
		log.Printf("архив создан: %s (%s)", zipPath, humanSize(size))
	}

	total, err := dirSize(appDir)
	if err == nil {
		log.Printf("дистрибутив готов: %s (%s)", appDir, humanSize(total))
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
			return "", fmt.Errorf("go.mod не найден выше %s", dir)
		}
		dir = parent
	}
}

// buildApp compiles the application with stripped debug information.
func buildApp(root, outPath string) error {
	cmd := exec.Command("go", "build", "-ldflags", "-s -w", "-o", outPath, "./cmd/xraygoui")
	cmd.Dir = root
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

// zipDir packs the folder into a zip archive; entries are stored with the
// folder name as the top-level prefix (xraygoui/...).
func zipDir(src, zipPath string) error {
	prefix := filepath.Base(src)
	out, err := os.Create(zipPath)
	if err != nil {
		return err
	}
	defer out.Close()
	w := zip.NewWriter(out)
	defer w.Close()
	return filepath.WalkDir(src, func(path string, d os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		name := prefix + "/" + filepath.ToSlash(rel(path, src))
		if d.IsDir() {
			if _, err := w.Create(name + "/"); err != nil {
				return err
			}
			return nil
		}
		fw, err := w.Create(name)
		if err != nil {
			return err
		}
		in, err := os.Open(path)
		if err != nil {
			return err
		}
		defer in.Close()
		_, err = io.Copy(fw, in)
		return err
	})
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
		return fmt.Sprintf("%d Б", n)
	}
	units := []string{"КБ", "МБ", "ГБ"}
	value := float64(n)
	for _, u := range units {
		value /= unit
		if value < unit {
			return fmt.Sprintf("%.1f %s", value, u)
		}
	}
	return fmt.Sprintf("%.1f ТБ", value/unit)
}
