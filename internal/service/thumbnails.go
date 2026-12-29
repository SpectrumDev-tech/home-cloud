package service

import (
	"fmt"
	"image"
	"path/filepath"

	"image/jpeg"
	_ "image/png"
	"os"

	"golang.org/x/image/draw"
)

func generateThumbnail(srcPath, dstPath string, maxSize int) error {
	in, err := os.Open(srcPath)
	if err != nil {
		return fmt.Errorf("open source image: %w", err)
	}
	defer in.Close()

	src, _, err := image.Decode(in)
	if err != nil {
		return fmt.Errorf("decoding source image: %w", err)
	}

	bounds := src.Bounds()
	w, h := bounds.Dx(), bounds.Dy()
	if w == 0 || h == 0 {
		return fmt.Errorf("empty image")
	}

	newW, newH := w, h
	if w > maxSize || h > maxSize {
		if w >= h {
			newW = maxSize
			newH = h * maxSize / w
		} else {
			newH = maxSize
			newW = w * maxSize / h
		}
	}

	if newW < 1 {
		newW = 1
	}
	if newH < 1 {
		newH = 1
	}

	dst := image.NewRGBA(image.Rect(0, 0, newW, newH))
	draw.CatmullRom.Scale(dst, dst.Bounds(), src, bounds, draw.Over, nil)

	if err := os.MkdirAll(filepath.Dir(dstPath), 0o755); err != nil {
		return fmt.Errorf("create thumbnail dir: %w", err)
	}

	out, err := os.Create(dstPath)
	if err != nil {
		return fmt.Errorf("create thumbnail file: %w", err)
	}
	defer out.Close()

	if err := jpeg.Encode(out, dst, &jpeg.Options{Quality: 80}); err != nil {
		_ = os.Remove(dstPath)
		return fmt.Errorf("encod thumbnail jpeg: %w", err)
	}
	return nil
}
