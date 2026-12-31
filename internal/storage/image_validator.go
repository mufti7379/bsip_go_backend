package storage

import (
	"bytes"
	"fmt"
	"image"
	_ "image/jpeg"
	_ "image/png"
	"net/http"

	_ "golang.org/x/image/webp"
)

// ImageInfo contains server-verified image metadata from magic bytes & header decode.
type ImageInfo struct {
	Ext    string
	MIME   string
	Width  int
	Height int
}

const (
	MaxUserPhotoBytes   = 2 * 1024 * 1024
	MaxBannerBytes      = 5 * 1024 * 1024
	MaxBuktiFotoBytes   = 20 * 1024 * 1024
	MaxBuktiFotoPixels  = 24_000_000
)

// InspectImageBytes validates uploaded image content strictly via magic bytes and
// image.DecodeConfig (never trusting client filename extension or Content-Type).
func InspectImageBytes(data []byte, maxBytes int64, maxPixels int64) (*ImageInfo, error) {
	if len(data) == 0 {
		return nil, fmt.Errorf("File gambar kosong atau tidak valid.")
	}
	if maxBytes > 0 && int64(len(data)) > maxBytes {
		maxMB := float64(maxBytes) / (1024 * 1024)
		return nil, fmt.Errorf("Ukuran gambar maksimal %.1fMB.", maxMB)
	}

	detectedMIME := http.DetectContentType(data)
	var ext, mime string
	switch detectedMIME {
	case "image/jpeg":
		ext, mime = "jpg", "image/jpeg"
	case "image/png":
		ext, mime = "png", "image/png"
	case "image/webp":
		ext, mime = "webp", "image/webp"
	default:
		return nil, fmt.Errorf("Format gambar harus jpg, jpeg, png, atau webp.")
	}

	cfg, _, err := image.DecodeConfig(bytes.NewReader(data))
	if err != nil || cfg.Width <= 0 || cfg.Height <= 0 {
		return nil, fmt.Errorf("File yang diunggah bukan gambar valid.")
	}

	if maxPixels > 0 && int64(cfg.Width)*int64(cfg.Height) > maxPixels {
		return nil, fmt.Errorf("Resolusi foto terlalu besar. Gunakan mode kamera normal (bukan mode resolusi tinggi/high-res).")
	}

	return &ImageInfo{
		Ext:    ext,
		MIME:   mime,
		Width:  cfg.Width,
		Height: cfg.Height,
	}, nil
}
