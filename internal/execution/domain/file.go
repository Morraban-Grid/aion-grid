package domain

import (
	"io"
	"strings"
	"uuid"

	"github.com/Morraban-Grid/aion-grid/internal/shared/kernel"
)

// maxNameLength is the longest name of a file.
const maxNameLength = 255

const referenceScheme = "s3://"

// File is a file of a task to be stored (FR-009).
type File struct {
	TaskID      kernel.ID
	Name        string
	ContentType string
	// Size is the exact number of bytes of Content.
	Size    int64
	Content io.Reader
}

// Object is a stored file. The caller closes the content.
type Object struct {
	ContentType string
	Size        int64
	Content     io.ReadCloser
}

// Reference says where a file of a task is: s3://<bucket>/<task_id>/<name>.
type Reference struct {
	Bucket string
	TaskID kernel.ID
	Name   string
}

// Key is the name of the object inside the bucket.
func (r Reference) Key() string { return r.TaskID.String() + "/" + r.Name }

// String returns the text that results carry.
func (r Reference) String() string { return referenceScheme + r.Bucket + "/" + r.Key() }

// CheckFileName allows 1 to 255 letters, digits, dots, underscores and hyphens, except "." and "..".
func CheckFileName(name string) error {
	valid := name != "" && len(name) <= maxNameLength && name != "." && name != ".."
	for _, char := range name {
		switch {
		case char >= 'a' && char <= 'z', char >= 'A' && char <= 'Z', char >= '0' && char <= '9',
			char == '.', char == '_', char == '-':
		default:
			valid = false
		}
	}
	if !valid {
		return kernel.InvalidInput("the file cannot be used", kernel.FieldError{
			Field: "name", Message: "must be 1 to 255 letters, digits, '.', '_' or '-', and not '.' or '..'",
		})
	}
	return nil
}

// ParseReference reads a reference to a file of the bucket.
func ParseReference(text, bucket string) (Reference, error) {
	invalid := kernel.InvalidInput("the reference of the file is not valid", kernel.FieldError{
		Field: "reference", Message: "must be s3://" + bucket + "/<task_id>/<name>",
	})
	rest, found := strings.CutPrefix(text, referenceScheme+bucket+"/")
	if !found {
		return Reference{}, invalid
	}
	task, name, found := strings.Cut(rest, "/")
	if !found {
		return Reference{}, invalid
	}
	id, err := uuid.Parse(task)
	if err != nil || id.String() != task || CheckFileName(name) != nil {
		return Reference{}, invalid
	}
	return Reference{Bucket: bucket, TaskID: id, Name: name}, nil
}
