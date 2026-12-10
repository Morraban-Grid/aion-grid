// Package s3adapter is the ObjectStorage of the execution module on the S3 API of SeaweedFS.
package s3adapter

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/url"

	"github.com/minio/minio-go/v7"
	"github.com/minio/minio-go/v7/pkg/credentials"

	"github.com/Morraban-Grid/aion-grid/internal/execution/domain"
	"github.com/Morraban-Grid/aion-grid/internal/shared/kernel"
)

const (
	maxTries = 3
	// region is fixed so that the client does not ask the server for it; SeaweedFS ignores it.
	region      = "us-east-1"
	defaultType = "application/octet-stream"
	noSuchKey   = "NoSuchKey"
)

// Options configure the storage.
type Options struct {
	Endpoint             string // http or https URL without path
	AccessKey, SecretKey string
	Bucket               string
	MaxFile              int64 // bytes
}

// Storage keeps files in one bucket.
type Storage struct {
	client  *minio.Client
	bucket  string
	maxFile int64
}

// New returns a storage. It does not connect until it is used.
func New(options Options) (*Storage, error) {
	endpoint, err := url.Parse(options.Endpoint)
	if err != nil {
		return nil, errors.New("the endpoint of the storage is not a URL")
	}
	client, err := minio.New(endpoint.Host, &minio.Options{
		Creds:        credentials.NewStaticV4(options.AccessKey, options.SecretKey, ""),
		Secure:       endpoint.Scheme == "https",
		Region:       region,
		BucketLookup: minio.BucketLookupPath,
		MaxRetries:   maxTries,
	})
	if err != nil {
		return nil, fmt.Errorf("create the storage client: %w", err)
	}
	return &Storage{client: client, bucket: options.Bucket, maxFile: options.MaxFile}, nil
}

// Put stores a file under <task_id>/<name>.
func (s *Storage) Put(ctx context.Context, file domain.File) (string, error) {
	if err := domain.CheckFileName(file.Name); err != nil {
		return "", err
	}
	switch {
	case file.Content == nil:
		return "", wrongContent("is required")
	case file.Size < 0:
		return "", wrongContent("has a negative size")
	case file.Size > s.maxFile:
		return "", wrongContent(fmt.Sprintf("must be at most %d bytes", s.maxFile))
	}
	content := &exact{source: file.Content, left: file.Size}
	if file.Size == 0 { // the client does not read an empty content
		switch err := content.end(); {
		case content.wrong:
			return "", wrongContent("is longer than declared")
		case err != nil:
			return "", fmt.Errorf("read the content: %w", err)
		}
	}
	reference := domain.Reference{Bucket: s.bucket, TaskID: file.TaskID, Name: file.Name}
	contentType := file.ContentType
	if contentType == "" {
		contentType = defaultType
	}
	// SeaweedFS creates a missing bucket on the first write, so a wrong name has to be noticed here.
	if err := s.checkBucket(ctx); err != nil {
		return "", err
	}
	_, err := s.client.PutObject(ctx, s.bucket, reference.Key(), content, file.Size,
		minio.PutObjectOptions{ContentType: contentType})
	switch {
	case content.wrong:
		return "", wrongContent("does not have the declared size")
	case err != nil:
		return "", unavailable(err)
	}
	return reference.String(), nil
}

// Get returns a stored file.
func (s *Storage) Get(ctx context.Context, text string) (domain.Object, error) {
	reference, err := domain.ParseReference(text, s.bucket)
	if err != nil {
		return domain.Object{}, err
	}
	object, err := s.client.GetObject(ctx, s.bucket, reference.Key(), minio.GetObjectOptions{})
	if err != nil {
		return domain.Object{}, s.failure(ctx, err)
	}
	info, err := object.Stat() // the request is only sent now
	if err != nil {
		_ = object.Close()
		return domain.Object{}, s.failure(ctx, err)
	}
	return domain.Object{ContentType: info.ContentType, Size: info.Size, Content: object}, nil
}

// Delete removes a file.
func (s *Storage) Delete(ctx context.Context, text string) error {
	reference, err := domain.ParseReference(text, s.bucket)
	if err != nil {
		return err
	}
	if err := s.checkBucket(ctx); err != nil {
		return err
	}
	err = s.client.RemoveObject(ctx, s.bucket, reference.Key(), minio.RemoveObjectOptions{})
	if err != nil && minio.ToErrorResponse(err).Code != noSuchKey {
		return unavailable(err)
	}
	return nil
}

func (s *Storage) checkBucket(ctx context.Context) error {
	found, err := s.client.BucketExists(ctx, s.bucket)
	switch {
	case err != nil:
		return unavailable(err)
	case !found:
		return unavailable(fmt.Errorf("the bucket %q does not exist", s.bucket))
	}
	return nil
}

// failure tells a missing file from a storage that does not work. A missing bucket looks like a
// missing file to a read, so it is checked.
func (s *Storage) failure(ctx context.Context, err error) error {
	if minio.ToErrorResponse(err).Code == noSuchKey {
		if err := s.checkBucket(ctx); err != nil {
			return err
		}
		return kernel.NewError(kernel.KindNotFound, "the file does not exist")
	}
	return unavailable(err)
}

// unavailable keeps the cause, with its address, for the logs only.
func unavailable(cause error) error {
	return kernel.WrapError(kernel.KindUnavailable, "the file storage is not available", cause)
}

func wrongContent(message string) error {
	return kernel.InvalidInput("the file cannot be used", kernel.FieldError{Field: "content", Message: message})
}

// exact gives the declared number of bytes of a content, and fails if it has fewer or more, before
// the last ones are sent.
type exact struct {
	source io.Reader
	left   int64
	wrong  bool
}

var errSize = errors.New("the content does not have the declared size")

func (e *exact) Read(p []byte) (int, error) {
	if e.left == 0 {
		return 0, io.EOF
	}
	if int64(len(p)) > e.left {
		p = p[:e.left]
	}
	n, err := e.source.Read(p)
	e.left -= int64(n)
	switch {
	case e.left == 0:
		if end := e.end(); end != nil {
			return 0, end
		}
		return n, nil
	case errors.Is(err, io.EOF):
		e.wrong = true
		return 0, errSize
	}
	return n, err
}

// end checks that nothing follows.
func (e *exact) end() error {
	var one [1]byte
	n, err := io.ReadFull(e.source, one[:])
	if n > 0 {
		e.wrong = true
		return errSize
	}
	if errors.Is(err, io.EOF) {
		return nil
	}
	return err
}
