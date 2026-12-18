package tray

import (
	"bytes"
	"image"
	_ "image/png"
	"testing"
)

// TestIconForPicksPlatformFormat verifies that Linux gets the PNG icon
// (fyne.io/systray decodes it with image.Decode) while Windows keeps the
// ICO icon.
func TestIconForPicksPlatformFormat(t *testing.T) {
	pngSig := []byte{0x89, 'P', 'N', 'G', '\r', '\n', 0x1a, '\n'}
	icoSig := []byte{0x00, 0x00, 0x01, 0x00}

	if got := iconFor("linux"); len(got) < len(pngSig) || !bytes.Equal(got[:len(pngSig)], pngSig) {
		t.Errorf("iconFor(linux) is not a PNG (signature % x)", got[:min(len(got), len(pngSig))])
	}
	if got := iconFor("windows"); len(got) < len(icoSig) || !bytes.Equal(got[:len(icoSig)], icoSig) {
		t.Errorf("iconFor(windows) is not an ICO (signature % x)", got[:min(len(got), len(icoSig))])
	}
}

// TestIconPNGDecodes verifies that the embedded PNG is a valid 32×32 image,
// so the Linux tray receives a usable icon.
func TestIconPNGDecodes(t *testing.T) {
	img, format, err := image.Decode(bytes.NewReader(iconPNG))
	if err != nil {
		t.Fatalf("image.Decode(iconPNG): %v", err)
	}
	if format != "png" {
		t.Errorf("format = %q, want png", format)
	}
	if b := img.Bounds(); b.Dx() != 32 || b.Dy() != 32 {
		t.Errorf("icon size = %dx%d, want 32x32", b.Dx(), b.Dy())
	}
}

// TestRunHeadlessExitsOnQuit verifies that without a tray Run waits for the
// quit channel and runs the exit hook exactly once.
func TestRunHeadlessExitsOnQuit(t *testing.T) {
	quit := make(chan struct{})
	exits := 0
	done := make(chan struct{})
	go func() {
		run(Options{
			Quit: quit,
			OnExit: func() {
				exits++
			},
		}, false)
		close(done)
	}()
	close(quit)
	<-done
	if exits != 1 {
		t.Errorf("OnExit called %d times, want 1", exits)
	}
}

// TestRunHeadlessWithoutQuitChannel verifies that the headless mode does
// not block forever when no quit channel was supplied.
func TestRunHeadlessWithoutQuitChannel(t *testing.T) {
	done := make(chan struct{})
	go func() {
		run(Options{}, false)
		close(done)
	}()
	<-done
}
