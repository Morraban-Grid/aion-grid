//go:build integration

package main

import (
	"bytes"
	"context"
	"encoding/binary"
	"image"
	"image/jpeg"
	"io"
	"testing"
	"uuid"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/Morraban-Grid/aion-grid/internal/execution"
	s3adapter "github.com/Morraban-Grid/aion-grid/internal/execution/adapters/s3"
)

// photo is a 200x100 JPEG that a phone would hold upright (EXIF orientation 6), with a comment.
func photo(t *testing.T) []byte {
	t.Helper()
	var plain bytes.Buffer
	require.NoError(t, jpeg.Encode(&plain, image.NewRGBA(image.Rect(0, 0, 200, 100)), nil))
	segment := func(marker byte, data []byte) []byte {
		out := binary.BigEndian.AppendUint16([]byte{0xFF, marker}, uint16(len(data)+2))
		return append(out, data...)
	}
	// A TIFF header and a directory with one entry: orientation, a SHORT, one value, 6.
	exif := []byte("Exif\x00\x00II*\x00\x08\x00\x00\x00\x01\x00\x12\x01\x03\x00\x01\x00\x00\x00\x06\x00\x00\x00\x00\x00\x00\x00")
	out := append([]byte{0xFF, 0xD8}, segment(0xE1, exif)...)
	out = append(out, segment(0xFE, []byte("secret-location"))...)
	return append(out, plain.Bytes()[2:]...)
}

// AC-039-01, AC-039-13, AC-039-14
func TestAC_039_14_APhotoIsResizedFromTheAPIToTheStorage(t *testing.T) {
	endpoint := seaweed(t)
	rig := newRelayRig(t)
	values := rig.values(storageSettingsFor(endpoint, nil))
	api, apiLogs := startAPI(t, values)
	startRole(t, "scheduler", values)
	_, _, addr := startGateway(t, rig, map[string]string{"AION_HEARTBEAT_INTERVAL": "1s", "AION_HEARTBEAT_MISSES": "5"})
	id := uuid.New()
	python := startPython(t, addr, id, "AION_HANDLER_MODULES=aion_worker.handlers", endpointName+"="+endpoint,
		accessName+"="+reportAccessKey, secretName+"="+reportSecretKey)
	rig.waitWorker(t, id, "active")

	storage, err := s3adapter.New(s3adapter.Options{Endpoint: endpoint, AccessKey: reportAccessKey,
		SecretKey: reportSecretKey, Bucket: reportBucket, MaxFile: 1 << 20})
	require.NoError(t, err)
	upload := func(content []byte) string {
		reference, err := storage.Put(context.Background(), execution.File{
			TaskID: uuid.New(), Name: "private-name.jpg", Size: int64(len(content)), Content: bytes.NewReader(content),
		})
		require.NoError(t, err)
		return reference
	}
	run := func(input, key, status string) uuid.UUID {
		code, body := submit(t, api, `{"type":"image.resize","payload":{"input":"`+input+`","width":50}}`, key)
		require.Equal(t, 202, code, body)
		task, err := uuid.Parse(decode(t, body).ID)
		require.NoError(t, err)
		rig.waitFor(t, task, status)
		return task
	}

	_, body := fetch(t, api, "/api/v1/task-types")
	assert.Contains(t, body, `"image.resize"`)

	good := run(upload(photo(t)), "good", "succeeded")
	reference := "s3://" + reportBucket + "/" + good.String() + "/result.jpg"
	object, err := storage.Get(context.Background(), reference)
	require.NoError(t, err)
	defer func() { _ = object.Content.Close() }()
	content, err := io.ReadAll(object.Content)
	require.NoError(t, err)
	assert.Equal(t, "image/jpeg", object.ContentType)
	size, err := jpeg.DecodeConfig(bytes.NewReader(content))
	require.NoError(t, err)
	// Upright the photo is 100x200, so a width of 50 gives 50x100.
	assert.Equal(t, [2]int{50, 100}, [2]int{size.Width, size.Height})
	assert.NotContains(t, string(content), "secret-location")
	assert.NotContains(t, string(content), "Exif")
	result := rig.result(t, good)
	for _, part := range []string{`"file": "` + reference + `"`, `"width": 50`, `"height": 100`,
		`"source_width": 100`, `"source_height": 200`, `"format": "jpeg"`} {
		assert.Contains(t, result, part)
	}

	bad := run(upload([]byte("this is not an image")), "bad", "failed")
	assert.Equal(t, "1:permanent_error", rig.executions(t, bad))
	assert.Equal(t, "input: is not a readable JPEG, PNG or WebP image", rig.lastError(t, bad))

	assert.Equal(t, 0, python.stop(t), python.logs.String())
	assert.Contains(t, python.logs.String(), "image resized")
	for _, hidden := range []string{"secret-location", "private-name", reportSecretKey} {
		assert.NotContains(t, python.logs.String(), hidden)
		assert.NotContains(t, apiLogs.String(), hidden)
	}
}
