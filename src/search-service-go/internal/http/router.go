package http

import (
	"context"
	"log/slog"
	"time"

	"github.com/gin-gonic/gin"
)

// NewRouter wires the public HTTP contract. Kept identical to the .NET
// service: GET /api/search. /health is additive for compose/container checks.
func NewRouter(handler *Handler, ping func(context.Context) error, log *slog.Logger) *gin.Engine {
	gin.SetMode(gin.ReleaseMode)

	r := gin.New()
	r.Use(gin.Recovery(), LogRequests(log))

	r.GET("/api/search", handler.Search)
	r.GET("/health", handler.Health(ping))

	return r
}

// LogRequests is a tiny slog access log middleware (kept separate from Gin's
// default logger so output matches the service's structured logs).
func LogRequests(log *slog.Logger) gin.HandlerFunc {
	return func(c *gin.Context) {
		start := time.Now()
		c.Next()
		log.Info("http request",
			"method", c.Request.Method,
			"path", c.Request.URL.Path,
			"query", c.Request.URL.RawQuery,
			"status", c.Writer.Status(),
			"latency", time.Since(start).String(),
		)
	}
}
