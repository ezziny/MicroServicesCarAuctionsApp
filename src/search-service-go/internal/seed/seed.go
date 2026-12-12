package seed

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/url"
	"time"

	"searchservice/internal/config"
	"searchservice/internal/model"
	"searchservice/internal/search"
)

const (
	maxAttempts   = 3
	retryInterval = 5 * time.Second
)

// Runner performs the startup seed from AuctionService, matching DbSeeder:
// only run when the collection is empty, and never prevent startup on failure.
type Runner struct {
	cfg    config.Config
	repo   *search.Repo
	log    *slog.Logger
	client *http.Client
}

func New(cfg config.Config, repo *search.Repo, log *slog.Logger) *Runner {
	return &Runner{
		cfg:    cfg,
		repo:   repo,
		log:    log,
		client: &http.Client{Timeout: 30 * time.Second},
	}
}

// Run seeds the database if it is empty. Errors are logged and swallowed,
// matching the .NET ApplicationStarted callback.
func (r *Runner) Run(ctx context.Context) {
	count, err := r.repo.Count(ctx)
	if err != nil {
		r.log.Error("seed: failed to count items", "error", err)
		return
	}
	if count > 0 {
		r.log.Info("seed: database already populated; skipping", "items", count)
		return
	}

	lastUpdated, err := r.repo.LastUpdated(ctx)
	if err != nil {
		r.log.Error("seed: failed to read last updated", "error", err)
		return
	}

	items, err := r.fetchItems(ctx, lastUpdated)
	if err != nil {
		r.log.Error("seed: failed to fetch auctions; continuing without seeded data", "error", err)
		return
	}
	r.log.Info("seed: returned from auction service", "items", len(items))

	if err := r.repo.SaveMany(ctx, items); err != nil {
		r.log.Error("seed: failed to save items", "error", err)
		return
	}
	r.log.Info("seed: complete", "items", len(items))
}

func (r *Runner) fetchItems(ctx context.Context, lastUpdated string) ([]model.Item, error) {
	if r.cfg.AuctionServiceURL == "" {
		return nil, fmt.Errorf("AuctionServiceUrl is not configured")
	}
	endpoint := r.cfg.AuctionServiceURL + "/api/auctions"
	if lastUpdated != "" {
		endpoint += "?date=" + url.QueryEscape(lastUpdated)
	}

	var lastErr error
	for attempt := 1; attempt <= maxAttempts; attempt++ {
		items, err := r.get(ctx, endpoint)
		if err == nil {
			return items, nil
		}
		lastErr = err
		r.log.Warn("seed: fetch failed; retrying", "attempt", attempt, "maxAttempts", maxAttempts, "error", err)

		select {
		case <-ctx.Done():
			return nil, lastErr
		case <-time.After(retryInterval):
		}
	}
	return nil, lastErr
}

func (r *Runner) get(ctx context.Context, endpoint string) ([]model.Item, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		return nil, err
	}
	resp, err := r.client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		body, _ := io.ReadAll(io.LimitReader(resp.Body, 1024))
		return nil, fmt.Errorf("GET %s: status %d: %s", endpoint, resp.StatusCode, string(body))
	}

	var items []model.Item
	if err := json.NewDecoder(resp.Body).Decode(&items); err != nil {
		return nil, fmt.Errorf("decode auctions: %w", err)
	}
	if items == nil {
		items = []model.Item{}
	}
	return items, nil
}
