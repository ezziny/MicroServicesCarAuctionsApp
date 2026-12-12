package http

import (
	"context"
	"log/slog"
	nethttp "net/http"
	"time"

	"github.com/gin-gonic/gin"

	"searchservice/internal/model"
	"searchservice/internal/search"
)

type Handler struct {
	repo *search.Repo
	log  *slog.Logger
}

func NewHandler(repo *search.Repo, log *slog.Logger) *Handler {
	return &Handler{repo: repo, log: log}
}

type searchResponse struct {
	Results    []model.Item `json:"results"`
	PageCount  int          `json:"pageCount"`
	TotalCount int64        `json:"totalCount"`
}

// Search handles GET /api/search.
func (h *Handler) Search(c *gin.Context) {
	var params search.Parameters
	if err := c.ShouldBindQuery(&params); err != nil {
		c.JSON(nethttp.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}

	params, ok := params.Normalize()
	if !ok {
		c.JSON(nethttp.StatusBadRequest, gin.H{"error": "pageNumber and pageSize must be greater than zero"})
		return
	}

	// DateTime.UtcNow is evaluated once per request in the .NET controller.
	now := time.Now().UTC()
	res, err := h.repo.Search(c.Request.Context(), params, now)
	if err != nil {
		h.log.Error("search failed", "error", err)
		c.JSON(nethttp.StatusInternalServerError, gin.H{"error": "search failed"})
		return
	}

	c.JSON(nethttp.StatusOK, searchResponse{
		Results:    res.Results,
		PageCount:  res.PageCount,
		TotalCount: res.TotalCount,
	})
}

// Health reports process liveness plus MongoDB connectivity.
func (h *Handler) Health(ping func(context.Context) error) gin.HandlerFunc {
	return func(c *gin.Context) {
		ctx, cancel := context.WithTimeout(c.Request.Context(), 2*time.Second)
		defer cancel()

		if err := ping(ctx); err != nil {
			c.JSON(nethttp.StatusServiceUnavailable, gin.H{"status": "unhealthy", "error": err.Error()})
			return
		}
		c.JSON(nethttp.StatusOK, gin.H{"status": "ok"})
	}
}
