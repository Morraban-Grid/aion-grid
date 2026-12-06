package api

import "github.com/gin-gonic/gin"

// basePath is the server URL of the contract.
const basePath = "/api/v1"

// Register mounts the operations of the contract on the router. Errors are answered as problems.
func Register(router *gin.Engine, server StrictServerInterface) {
	badRequest := func(c *gin.Context, _ error) { WriteBadRequest(c, "The request cannot be read.") }
	strict := NewStrictHandlerWithOptions(server, nil, StrictGinServerOptions{
		RequestErrorHandlerFunc:  badRequest,
		HandlerErrorFunc:         WriteError,
		ResponseErrorHandlerFunc: WriteError,
	})
	RegisterHandlersWithOptions(router, strict, GinServerOptions{
		BaseURL:      basePath,
		ErrorHandler: func(c *gin.Context, err error, _ int) { badRequest(c, err) },
	})
}
