package worker

import (
	"bytes"
	"context"
	"encoding/binary"
	"fmt"
	"image"
	"image/color"
	"image/jpeg"
	_ "image/png"
	"log/slog"
	"math"
	"path/filepath"
	"strings"
	"time"

	"bsip-backend/internal/domain"
	"bsip-backend/internal/repository"
	"bsip-backend/internal/storage"

	"golang.org/x/image/draw"
	_ "golang.org/x/image/webp"
)

const (
	PhotoBatchSize     = 5
	PhotoIdleSleep     = 2 * time.Second
	PhotoMaxAttempts   = 3
	PhotoLeaseTimeout  = 5 * time.Minute
	PhotoMaxBytes      = 1_000_000
	PhotoMaxDimension  = 1600
)

type PhotoWorker struct {
	repo    repository.PhotoQueueRepository
	storage storage.Service
}

func NewPhotoWorker(repo repository.PhotoQueueRepository, store storage.Service) *PhotoWorker {
	return &PhotoWorker{repo: repo, storage: store}
}

func (w *PhotoWorker) Run(ctx context.Context) {
	slog.Info("photo compression worker started")
	lastRecover := time.Time{}

	for {
		select {
		case <-ctx.Done():
			slog.Info("photo compression worker stopped")
			return
		default:
		}

		if time.Since(lastRecover) >= time.Minute {
			if n, err := w.repo.RecoverStaleProcessing(ctx, PhotoLeaseTimeout); err == nil && n > 0 {
				slog.Warn("recovered stale photo jobs", "count", n)
			}
			lastRecover = time.Now()
		}

		processed := w.ProcessBatch(ctx)
		if processed == 0 {
			select {
			case <-ctx.Done():
				return
			case <-time.After(PhotoIdleSleep):
			}
		}
	}
}

func (w *PhotoWorker) ProcessBatch(ctx context.Context) int {
	jobs, err := w.repo.FetchPending(ctx, PhotoBatchSize)
	if err != nil {
		slog.Error("fetch pending photo jobs failed", "error", err)
		return 0
	}
	claimed := 0
	for _, job := range jobs {
		ok, err := w.repo.ClaimJob(ctx, job.ID)
		if err != nil || !ok {
			continue
		}
		claimed++
		w.ProcessOne(ctx, job)
	}
	return claimed
}

func (w *PhotoWorker) ProcessOne(ctx context.Context, job domain.PhotoCompressJob) {
	rawKey := "bukti/pending/" + job.RawFilename
	rawBytes, err := w.storage.DownloadObject(ctx, rawKey)
	if err != nil {
		w.fail(ctx, job, fmt.Errorf("download raw photo: %w", err))
		return
	}

	compressed, err := CompressImageToJPEG(rawBytes, PhotoMaxBytes, PhotoMaxDimension)
	if err != nil {
		w.fail(ctx, job, fmt.Errorf("compress image: %w", err))
		return
	}

	baseNoExt := strings.TrimSuffix(job.RawFilename, filepath.Ext(job.RawFilename))
	finalName := baseNoExt + ".jpg"

	if err := w.storage.SavePublicImage(ctx, "bukti", finalName, compressed, "image/jpeg"); err != nil {
		w.fail(ctx, job, fmt.Errorf("upload compressed photo: %w", err))
		return
	}

	if err := w.repo.CompleteJob(ctx, job.ID, job.IDPenimbangan, finalName); err != nil {
		w.fail(ctx, job, fmt.Errorf("mark job done: %w", err))
		return
	}

	_ = w.storage.DeleteObject(ctx, rawKey)
	slog.Info("photo job completed", "job_id", job.ID, "file", finalName, "bytes", len(compressed))
}

func (w *PhotoWorker) fail(ctx context.Context, job domain.PhotoCompressJob, err error) {
	attempts := job.Attempts + 1
	permanent := attempts >= PhotoMaxAttempts
	_ = w.repo.RecordFailure(ctx, job.ID, attempts, permanent, err.Error())
	slog.Error("photo job failed", "job_id", job.ID, "attempts", attempts, "permanent", permanent, "error", err)
}

// CompressImageToJPEG decodes JPEG/PNG/WEBP, applies JPEG EXIF orientation (3/6/8),
// flattens alpha onto white background, scales within maxDim, and iteratively encodes
// JPEG until <= maxBytes (matching CI4 image_storage_helper::compressImageToJpeg).
func CompressImageToJPEG(srcBytes []byte, maxBytes int, maxDim int) ([]byte, error) {
	img, format, err := image.Decode(bytes.NewReader(srcBytes))
	if err != nil {
		return nil, err
	}

	if format == "jpeg" {
		if orient := readJPEGExifOrientation(srcBytes); orient == 3 || orient == 6 || orient == 8 {
			img = applyExifOrientation(img, orient)
		}
	}

	b := img.Bounds()
	origW, origH := b.Dx(), b.Dy()
	if origW <= 0 || origH <= 0 {
		return nil, fmt.Errorf("invalid image dimensions")
	}

	dimCap := maxDim
	qualities := []int{85, 70, 55, 40, 25}
	var lastEncoded []byte

	for round := 0; round < 4; round++ {
		scale := 1.0
		maxSide := origW
		if origH > maxSide {
			maxSide = origH
		}
		if maxSide > dimCap {
			scale = float64(dimCap) / float64(maxSide)
		}
		w := int(math.Max(1, math.Round(float64(origW)*scale)))
		h := int(math.Max(1, math.Round(float64(origH)*scale)))

		dst := image.NewRGBA(image.Rect(0, 0, w, h))
		draw.Draw(dst, dst.Bounds(), &image.Uniform{C: color.White}, image.Point{}, draw.Src)
		draw.CatmullRom.Scale(dst, dst.Bounds(), img, b, draw.Over, nil)

		for _, q := range qualities {
			var out bytes.Buffer
			if err := jpeg.Encode(&out, dst, &jpeg.Options{Quality: q}); err != nil {
				return nil, err
			}
			encoded := out.Bytes()
			if len(encoded) <= maxBytes {
				return encoded, nil
			}
			lastEncoded = encoded
		}
		dimCap = int(float64(dimCap) * 0.7)
		if dimCap < 200 {
			dimCap = 200
		}
	}

	if lastEncoded == nil {
		return nil, fmt.Errorf("failed encoding jpeg")
	}
	return lastEncoded, nil
}

// readJPEGExifOrientation parses the EXIF APP1 TIFF IFD0 Orientation tag (0x0112).
func readJPEGExifOrientation(data []byte) int {
	if len(data) < 12 || data[0] != 0xFF || data[1] != 0xD8 {
		return 1
	}
	pos := 2
	for pos+4 <= len(data) {
		if data[pos] != 0xFF {
			return 1
		}
		marker := data[pos+1]
		if marker == 0xDA || marker == 0xD9 {
			return 1
		}
		segLen := int(binary.BigEndian.Uint16(data[pos+2 : pos+4]))
		if segLen < 2 || pos+2+segLen > len(data) {
			return 1
		}
		if marker == 0xE1 && segLen >= 16 && string(data[pos+4:pos+10]) == "Exif\x00\x00" {
			tiff := data[pos+10 : pos+2+segLen]
			return parseTIFFOrientation(tiff)
		}
		pos += 2 + segLen
	}
	return 1
}

func parseTIFFOrientation(tiff []byte) int {
	if len(tiff) < 8 {
		return 1
	}
	var order binary.ByteOrder
	switch string(tiff[0:2]) {
	case "II":
		order = binary.LittleEndian
	case "MM":
		order = binary.BigEndian
	default:
		return 1
	}
	ifdOffset := int(order.Uint32(tiff[4:8]))
	if ifdOffset < 0 || ifdOffset+2 > len(tiff) {
		return 1
	}
	count := int(order.Uint16(tiff[ifdOffset : ifdOffset+2]))
	entryPos := ifdOffset + 2
	for i := 0; i < count && entryPos+12 <= len(tiff); i++ {
		tag := order.Uint16(tiff[entryPos : entryPos+2])
		if tag == 0x0112 {
			return int(order.Uint16(tiff[entryPos+8 : entryPos+10]))
		}
		entryPos += 12
	}
	return 1
}

func applyExifOrientation(src image.Image, orient int) image.Image {
	b := src.Bounds()
	w, h := b.Dx(), b.Dy()
	switch orient {
	case 3: // 180°
		dst := image.NewRGBA(image.Rect(0, 0, w, h))
		for y := 0; y < h; y++ {
			for x := 0; x < w; x++ {
				dst.Set(w-1-x, h-1-y, src.At(b.Min.X+x, b.Min.Y+y))
			}
		}
		return dst
	case 6: // 90° CW
		dst := image.NewRGBA(image.Rect(0, 0, h, w))
		for y := 0; y < h; y++ {
			for x := 0; x < w; x++ {
				dst.Set(h-1-y, x, src.At(b.Min.X+x, b.Min.Y+y))
			}
		}
		return dst
	case 8: // 90° CCW
		dst := image.NewRGBA(image.Rect(0, 0, h, w))
		for y := 0; y < h; y++ {
			for x := 0; x < w; x++ {
				dst.Set(y, w-1-x, src.At(b.Min.X+x, b.Min.Y+y))
			}
		}
		return dst
	default:
		return src
	}
}
