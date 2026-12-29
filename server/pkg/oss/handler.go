package oss

import (
	"context"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"regexp"
	"strconv"
	"time"

	kratoshttp "github.com/go-kratos/kratos/v3/transport/http"
	"github.com/langgenius/dify-enterprise/pkg/data"
)

const (
	// AWS4 signature constants
	aws4Algorithm = "AWS4-HMAC-SHA256"
	aws4Request   = "aws4_request"
)

type Handler struct {
	repo                  ObjectRepo
	secretKey             string // Secret Access Key
	logger                *slog.Logger
	maxObjectSize         int
	maxConcurrentRequests int
}

func NewHandler(
	repo ObjectRepo,
	secretKey string,
	maxObjectSizeMB int,
	maxConcurrentRequests int,
	logger *slog.Logger,
) *Handler {
	return &Handler{
		repo:                  repo,
		secretKey:             secretKey,
		maxObjectSize:         maxObjectSizeMB * 1024 * 1024,
		maxConcurrentRequests: maxConcurrentRequests,
		logger:                logger,
	}
}

func (h *Handler) RegisterRoutes(srv *kratoshttp.Server) {
	r := srv.Route("/oss/",
		NewAuthFilter(h.secretKey),
		NewVersioningRejectFilter(),
		NewBulkheadFilter(h.maxConcurrentRequests),
	)

	// see https://docs.aws.amazon.com/AmazonS3/latest/API/API_Operations_Amazon_Simple_Storage_Service.html
	r.PUT("/{bucket}", h.CreateBucket)
	r.HEAD("/{bucket}", h.HeadBucket)
	r.PUT("/{bucket}/{key:.*}", h.PutObject)
	r.GET("/{bucket}/{key:.*}", h.GetObject)
	r.DELETE("/{bucket}/{key:.*}", h.DeleteObject)
	r.HEAD("/{bucket}/{key:.*}", h.HeadObject)

	admin := srv.Route("/oss-admin/", NewAuthFilter(h.secretKey))
	admin.POST("/{bucket}/cleanup", h.CleanUpBucket)
}

func bucketAndKey(ctx kratoshttp.Context) (string, string) {
	bucket := ctx.Vars().Get("bucket")
	key := ctx.Vars().Get("key")
	return bucket, key
}

func (h *Handler) CreateBucket(ctx kratoshttp.Context) error {
	bucket, _ := bucketAndKey(ctx)
	if !isValidBucketName(bucket) {
		return ErrorInvalidBucketName
	}

	if err := data.WithTx(ctx.Request().Context(), h.repo, func(c context.Context, tx ObjectRepo) error {
		return tx.EnsureBucket(c, bucket)
	}); err != nil {
		h.logger.Error("failed to create bucket", "bucket", bucket, "error", err)
		return ErrorInternal(err)
	}

	ctx.Response().Header().Set("Location", fmt.Sprintf("/oss/%s", bucket))
	ctx.Result(http.StatusOK, nil)
	return nil
}

func (h *Handler) HeadBucket(ctx kratoshttp.Context) error {
	bucket, _ := bucketAndKey(ctx)
	if !isValidBucketName(bucket) {
		return ErrorInvalidBucketName
	}

	exists, err := h.repo.BucketExists(ctx.Request().Context(), bucket)
	if err != nil {
		h.logger.Error("failed to check bucket existence", "bucket", bucket, "error", err)
		return ErrorInternal(err)
	}
	if !exists {
		return ErrorBucketNotFound
	}

	ctx.Result(http.StatusOK, nil)
	return nil
}

func (h *Handler) PutObject(ctx kratoshttp.Context) error {
	bucket, key := bucketAndKey(ctx)
	if !isValidBucketName(bucket) {
		return ErrorInvalidBucketName
	}

	contentLength := ctx.Request().Header.Get("Content-Length")
	if contentLength == "" {
		h.logger.Error("Content-Length header is required")
		return ErrorContentLengthRequired
	}
	contentLengthInt, err := strconv.Atoi(contentLength)
	if err != nil {
		h.logger.Error("failed to convert Content-Length to int", "error", err)
		return ErrorInternal(err)
	}
	if contentLengthInt > h.maxObjectSize {
		h.logger.Error("object too large", "contentLength", contentLengthInt, "maxObjectSize", h.maxObjectSize)
		return ErrorObjectTooLarge
	}

	content, err := io.ReadAll(io.LimitReader(ctx.Request().Body, int64(contentLengthInt)))
	if err != nil {
		h.logger.Error("failed to read request body", "error", err)
		return ErrorInternal(err)
	}
	var hash string

	if err := data.WithTx(ctx.Request().Context(), h.repo, func(ctx context.Context, tx ObjectRepo) error {
		if err := tx.EnsureBucket(ctx, bucket); err != nil {
			return err
		}
		err := tx.Save(ctx, bucket, key, content)
		if err != nil {
			return err
		}
		meta, err := tx.Meta(ctx, bucket, key)
		if err != nil {
			return err
		}
		hash = meta.Sha256
		return nil
	}); err != nil {
		h.logger.Error("failed to save object", "bucket", bucket, "key", key, "error", err)
		return ErrorInternal(err)
	}

	// Return ETag header (SHA256 hash of content for S3 compatibility)
	etag := fmt.Sprintf("\"%s\"", hash)
	ctx.Response().Header().Set("ETag", etag)
	ctx.Result(http.StatusOK, nil)
	return nil
}

func (h *Handler) GetObject(ctx kratoshttp.Context) error {
	bucket, key := bucketAndKey(ctx)

	content, err := h.repo.Load(ctx.Request().Context(), bucket, key)
	if err != nil {
		if data.IsNotFound(err) {
			return ErrorObjectNotFound
		}
		h.logger.Error("failed to load object", "bucket", bucket, "key", key, "error", err)
		return ErrorInternal(err)
	}

	size := int64(len(content.Content))
	rng, err := parseRange(ctx.Request().Header.Get("Range"), size)
	if err != nil {
		ctx.Response().Header().Set("Content-Range", fmt.Sprintf("bytes */%d", size))
		return ErrorInvalidRange
	}

	header := ctx.Response().Header()
	header.Set("ETag", fmt.Sprintf("\"%s\"", content.Sha256))
	header.Set("Last-Modified", content.UpdatedAt.UTC().Format(http.TimeFormat))
	header.Set("Accept-Ranges", "bytes")

	if rng != nil {
		// no x-amz-checksum-* here: they describe the whole object, not the partial body
		header.Set("Content-Range", fmt.Sprintf("bytes %d-%d/%d", rng.start, rng.start+rng.length-1, size))
		header.Set("Content-Length", strconv.FormatInt(rng.length, 10))
		ctx.Blob(http.StatusPartialContent, "application/octet-stream", content.Content[rng.start:rng.start+rng.length])
		return nil
	}

	header.Set("Content-Length", strconv.FormatInt(size, 10))
	header.Set("x-amz-checksum-crc32", content.Crc32)
	header.Set("x-amz-checksum-sha256", content.Sha256)
	ctx.Blob(http.StatusOK, "application/octet-stream", content.Content)
	return nil
}

func (h *Handler) DeleteObject(ctx kratoshttp.Context) error {
	bucket, key := bucketAndKey(ctx)

	if err := data.WithTx(ctx.Request().Context(), h.repo, func(ctx context.Context, tx ObjectRepo) error {
		err := tx.Delete(ctx, bucket, key)
		if err != nil {
			return err
		}
		return nil
	}); err != nil {
		h.logger.Error("failed to delete object", "bucket", bucket, "key", key, "error", err)
		return ErrorInternal(err)
	}

	ctx.Result(http.StatusNoContent, nil)
	return nil
}

func (h *Handler) HeadObject(ctx kratoshttp.Context) error {
	bucket, key := bucketAndKey(ctx)

	meta, err := h.repo.Meta(ctx.Request().Context(), bucket, key)
	if err != nil {
		if data.IsNotFound(err) {
			return ErrorObjectNotFound
		}
		return ErrorInternal(err)
	}

	// Set S3-compatible headers
	etag := fmt.Sprintf("\"%s\"", meta.Sha256)
	ctx.Response().Header().Set("ETag", etag)
	ctx.Response().Header().Set("Content-Type", "application/octet-stream")
	ctx.Response().Header().Set("Content-Length", fmt.Sprintf("%d", meta.ContentLength))
	ctx.Response().Header().Set("Last-Modified", meta.UpdatedAt.UTC().Format(http.TimeFormat))
	ctx.Response().Header().Set("Accept-Ranges", "bytes")
	ctx.Response().Header().Set("x-amz-checksum-crc32", meta.Crc32)
	ctx.Response().Header().Set("x-amz-checksum-sha256", meta.Sha256)
	ctx.Result(http.StatusOK, nil)
	return nil
}

func (h *Handler) CleanUpBucket(ctx kratoshttp.Context) error {
	bucket, _ := bucketAndKey(ctx)

	type body struct {
		Since string `json:"since"`
	}
	var req body
	if err := ctx.Bind(&req); err != nil {
		return ErrorInternal(err)
	}
	var err error
	var sincePeriod time.Duration
	if req.Since == "" {
		sincePeriod = time.Hour * 24 * 30
	} else {
		sincePeriod, err = time.ParseDuration(req.Since)
		if err != nil {
			h.logger.Error("failed to parse since period", "error", err)
			return ErrorInternal(err)
		}
	}
	if err := data.WithTx(ctx.Request().Context(), h.repo, func(ctx context.Context, tx ObjectRepo) error {
		err := tx.CleanUp(ctx, bucket, time.Now().Add(-sincePeriod))
		if err != nil {
			return err
		}
		return nil
	}); err != nil {
		h.logger.Error("failed to clean up bucket", "bucket", bucket, "error", err)
		return ErrorInternal(err)
	}
	return nil
}

var (
	// bucketNameRegex validates bucket name according to S3 rules:
	// - Must be between 3 and 63 characters
	// - Can contain lowercase letters, numbers, dots, and hyphens
	// - Must start and end with a letter or number
	bucketNameRegex = regexp.MustCompile(`^[a-z0-9][a-z0-9.-]{1,61}[a-z0-9]$`)
)

// isValidBucketName validates bucket name according to S3 rules
func isValidBucketName(bucket string) bool {
	return bucketNameRegex.MatchString(bucket)
}
