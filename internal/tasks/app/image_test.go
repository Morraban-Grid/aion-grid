package app_test

import (
	"encoding/json"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/Morraban-Grid/aion-grid/internal/tasks/adapters/jsonschema"
	"github.com/Morraban-Grid/aion-grid/internal/tasks/app"
	"github.com/Morraban-Grid/aion-grid/internal/tasks/domain"
)

func imageRegistry(t *testing.T) *app.Registry {
	t.Helper()
	registry, err := app.NewRegistry([]domain.TaskType{domain.ImageResize(4)}, jsonschema.NewCompiler())
	require.NoError(t, err)
	return registry
}

// AC-039-01
func TestAC_039_01_Declaration(t *testing.T) {
	got, known := imageRegistry(t).Lookup("image.resize")
	require.True(t, known)
	assert.Equal(t, domain.RuntimePython, got.Runtime)
	assert.Equal(t, domain.PriorityDefault, got.DefaultPriority)
	assert.Equal(t, 2*time.Minute, got.DefaultTimeout)
	assert.Equal(t, 10*time.Minute, got.MaxTimeout)
	assert.Equal(t, 4, got.DefaultMaxRetries)
	assert.True(t, json.Valid(got.Schema))
}

// AC-039-02
func TestAC_039_02_Payload(t *testing.T) {
	registry := imageRegistry(t)
	check := func(payload string) error {
		_, err := registry.Check(app.Request{Type: "image.resize", Payload: []byte(payload)})
		return err
	}
	const input = `"input":"s3://aion-files/in/photo.jpg"`
	for _, fields := range []string{
		`"width":100`, `"height":10000`, `"width":1,"height":1,"mode":"fit"`,
		`"width":10,"height":20,"mode":"fill","format":"webp","quality":1,"allow_upscale":true`,
		`"width":10,"height":20,"mode":"stretch","format":"png","quality":100`, `"width":10,"format":"jpeg"`,
	} {
		assert.NoError(t, check(`{`+input+`,`+fields+`}`), fields)
	}
	for _, payload := range []string{
		`{"width":10}`,
		`{"input":"http://host/a.png","width":10}`,
		`{` + input + `}`,
		`{` + input + `,"width":10,"mode":"fill"}`,
		`{` + input + `,"height":10,"mode":"stretch"}`,
		`{` + input + `,"width":0}`,
		`{` + input + `,"width":10001}`,
		`{` + input + `,"width":1.5}`,
		`{` + input + `,"width":"10"}`,
		`{` + input + `,"width":10,"mode":"crop"}`,
		`{` + input + `,"width":10,"format":"gif"}`,
		`{` + input + `,"width":10,"quality":0}`,
		`{` + input + `,"width":10,"quality":101}`,
		`{` + input + `,"width":10,"allow_upscale":"yes"}`,
		`{` + input + `,"width":10,"color":"red"}`,
	} {
		assert.Error(t, check(payload), payload)
	}
}
