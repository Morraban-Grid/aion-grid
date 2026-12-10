package config

import (
	"errors"
	"fmt"
	"net/url"
)

// Storage is the connection with the file storage and the largest file it takes.
type Storage struct {
	Endpoint  string
	AccessKey string
	SecretKey string
	Bucket    string
	MaxFile   int64 // bytes
}

// LoadStorage reads the settings of the file storage. The error names every wrong variable and
// never repeats a value.
func LoadStorage(lookup func(string) (string, bool)) (Storage, error) {
	l := &loader{lookup: lookup}
	storage := Storage{
		Endpoint:  read(l, "AION_S3_ENDPOINT", "", parseEndpoint),
		AccessKey: read(l, "AION_S3_ACCESS_KEY", "", parseRequired),
		SecretKey: read(l, "AION_S3_SECRET_KEY", "", parseRequired),
		Bucket:    read(l, "AION_S3_BUCKET", "aion-files", parseRequired),
		MaxFile:   read(l, "AION_MAX_FILE", "32MiB", parseSize),
	}
	if err := errors.Join(l.errs...); err != nil {
		return Storage{}, fmt.Errorf("invalid configuration:\n%w", err)
	}
	return storage, nil
}

func parseRequired(value string) (string, error) {
	if value == "" {
		return "", errors.New("is required")
	}
	return value, nil
}

func parseEndpoint(value string) (string, error) {
	parsed, err := url.Parse(value)
	if err != nil || (parsed.Scheme != "http" && parsed.Scheme != "https") || parsed.Host == "" ||
		parsed.User != nil || (parsed.Path != "" && parsed.Path != "/") || parsed.RawQuery != "" || parsed.Fragment != "" {
		return "", errors.New("expected an http or https URL without path")
	}
	return value, nil
}
