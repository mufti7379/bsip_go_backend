package storage

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"strings"

	"bsip-backend/internal/config"

	"github.com/aws/aws-sdk-go-v2/aws"
	awsconfig "github.com/aws/aws-sdk-go-v2/config"
	"github.com/aws/aws-sdk-go-v2/credentials"
	"github.com/aws/aws-sdk-go-v2/service/s3"
)

// Service provides hybrid object storage (S3 / Cloudflare R2 with local disk fallback),
// matching the behavior of CI4's image_storage_helper.php & ObjectStorage library.
type Service interface {
	IsCloudConfigured() bool
	UploadObject(ctx context.Context, key string, data []byte, contentType string) error
	DownloadObject(ctx context.Context, key string) ([]byte, error)
	DeleteObject(ctx context.Context, key string) error
	GetSignedURL(ctx context.Context, key string) (string, error)
	ResolveImageURL(ctx context.Context, category string, filename string) string
	ReadPublicImage(ctx context.Context, category string, filename string) ([]byte, error)
	DeleteStoredImage(ctx context.Context, category string, filename string)
	SavePublicImage(ctx context.Context, category string, filename string, data []byte, contentType string) error
}

type HybridStorage struct {
	cfg           *config.Config
	s3Client      *s3.Client
	presignClient *s3.PresignClient
}

func NewHybridStorage(cfg *config.Config) (*HybridStorage, error) {
	hs := &HybridStorage{cfg: cfg}
	if !cfg.IsObjectStorageConfigured() {
		return hs, nil
	}

	awsCfg, err := awsconfig.LoadDefaultConfig(
		context.Background(),
		awsconfig.WithRegion(cfg.OSCRegion),
		awsconfig.WithCredentialsProvider(credentials.NewStaticCredentialsProvider(
			cfg.OSCAccessKey,
			cfg.OSCSecretKey,
			"",
		)),
	)
	if err != nil {
		return nil, fmt.Errorf("init s3 config: %w", err)
	}

	client := s3.NewFromConfig(awsCfg, func(o *s3.Options) {
		o.BaseEndpoint = aws.String(cfg.OSCEndpoint)
		o.UsePathStyle = true
	})

	hs.s3Client = client
	hs.presignClient = s3.NewPresignClient(client)
	return hs, nil
}

func (h *HybridStorage) IsCloudConfigured() bool {
	return h.s3Client != nil && h.cfg.IsObjectStorageConfigured()
}

func (h *HybridStorage) UploadObject(ctx context.Context, key string, data []byte, contentType string) error {
	if h.IsCloudConfigured() {
		_, err := h.s3Client.PutObject(ctx, &s3.PutObjectInput{
			Bucket:      aws.String(h.cfg.OSCBucket),
			Key:         aws.String(key),
			Body:        bytes.NewReader(data),
			ContentType: aws.String(contentType),
		})
		return err
	}

	localPath := filepath.Join(h.cfg.WritableDir, filepath.FromSlash(key))
	if err := os.MkdirAll(filepath.Dir(localPath), 0o755); err != nil {
		return err
	}
	return os.WriteFile(localPath, data, 0o644)
}

func (h *HybridStorage) DownloadObject(ctx context.Context, key string) ([]byte, error) {
	if h.IsCloudConfigured() {
		out, err := h.s3Client.GetObject(ctx, &s3.GetObjectInput{
			Bucket: aws.String(h.cfg.OSCBucket),
			Key:    aws.String(key),
		})
		if err != nil {
			return nil, err
		}
		defer out.Body.Close()
		return io.ReadAll(out.Body)
	}

	localPath := filepath.Join(h.cfg.WritableDir, filepath.FromSlash(key))
	return os.ReadFile(localPath)
}

func (h *HybridStorage) DeleteObject(ctx context.Context, key string) error {
	if h.IsCloudConfigured() {
		_, err := h.s3Client.DeleteObject(ctx, &s3.DeleteObjectInput{
			Bucket: aws.String(h.cfg.OSCBucket),
			Key:    aws.String(key),
		})
		return err
	}
	localPath := filepath.Join(h.cfg.WritableDir, filepath.FromSlash(key))
	if err := os.Remove(localPath); err != nil && !os.IsNotExist(err) {
		return err
	}
	return nil
}

func (h *HybridStorage) GetSignedURL(ctx context.Context, key string) (string, error) {
	if !h.IsCloudConfigured() {
		return "", fmt.Errorf("object storage not configured")
	}
	res, err := h.presignClient.PresignGetObject(ctx, &s3.GetObjectInput{
		Bucket: aws.String(h.cfg.OSCBucket),
		Key:    aws.String(key),
	}, func(opts *s3.PresignOptions) {
		opts.Expires = h.cfg.OSCSignedURLTTL
	})
	if err != nil {
		return "", err
	}
	return res.URL, nil
}

func (h *HybridStorage) SavePublicImage(ctx context.Context, category, filename string, data []byte, contentType string) error {
	if h.IsCloudConfigured() {
		return h.UploadObject(ctx, category+"/"+filename, data, contentType)
	}
	dir := filepath.Join(h.cfg.PublicUploadsDir, category)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	return os.WriteFile(filepath.Join(dir, filepath.Base(filename)), data, 0o644)
}

func (h *HybridStorage) ResolveImageURL(ctx context.Context, category, filename string) string {
	filename = strings.TrimSpace(filename)
	if filename == "" {
		return ""
	}
	base := filepath.Base(filename)
	localPath := filepath.Join(h.cfg.PublicUploadsDir, category, base)
	if info, err := os.Stat(localPath); err == nil && !info.IsDir() {
		return fmt.Sprintf("%s/uploads/%s/%s", h.cfg.BaseURL, category, base)
	}

	if h.IsCloudConfigured() {
		url, err := h.GetSignedURL(ctx, category+"/"+base)
		if err != nil {
			slog.Error("failed generating signed image url", "category", category, "file", base, "error", err)
			return ""
		}
		return url
	}
	return ""
}

func (h *HybridStorage) ReadPublicImage(ctx context.Context, category, filename string) ([]byte, error) {
	filename = strings.TrimSpace(filename)
	if filename == "" {
		return nil, os.ErrNotExist
	}
	base := filepath.Base(filename)
	localPath := filepath.Join(h.cfg.PublicUploadsDir, category, base)
	if data, err := os.ReadFile(localPath); err == nil {
		return data, nil
	}
	if h.IsCloudConfigured() {
		return h.DownloadObject(ctx, category+"/"+base)
	}
	return nil, os.ErrNotExist
}

func (h *HybridStorage) DeleteStoredImage(ctx context.Context, category, filename string) {
	filename = strings.TrimSpace(filename)
	if filename == "" {
		return
	}
	base := filepath.Base(filename)
	localPath := filepath.Join(h.cfg.PublicUploadsDir, category, base)
	if _, err := os.Stat(localPath); err == nil {
		_ = os.Remove(localPath)
		return
	}
	if h.IsCloudConfigured() {
		if err := h.DeleteObject(ctx, category+"/"+base); err != nil {
			slog.Error("failed deleting cloud image", "category", category, "file", base, "error", err)
		}
	}
}
