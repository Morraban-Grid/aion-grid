package httpadapter_test

import (
	"github.com/Morraban-Grid/aion-grid/internal/shared/api"
	"github.com/Morraban-Grid/aion-grid/internal/tasks"
)

// stubs fills the operations of other modules, which these tests do not call.
type stubs struct{ api.StrictServerInterface }

// server is the generated interface with only the task operations working.
type server struct {
	stubs
	*tasks.HTTPHandler
}

func serve(module *tasks.Module) api.StrictServerInterface { return server{HTTPHandler: module.HTTP()} }
