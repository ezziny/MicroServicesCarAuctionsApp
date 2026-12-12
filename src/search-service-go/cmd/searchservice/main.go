package main

import (
	"context"
	"errors"
	"log/slog"
	nethttp "net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"go.mongodb.org/mongo-driver/mongo"
	"go.mongodb.org/mongo-driver/mongo/options"

	"searchservice/internal/config"
	"searchservice/internal/consumer"
	httpapi "searchservice/internal/http"
	"searchservice/internal/search"
	"searchservice/internal/seed"
)

func main() {
	log := slog.New(slog.NewTextHandler(os.Stdout, &slog.HandlerOptions{Level: slog.LevelInfo}))
	slog.SetDefault(log)

	cfg, err := config.Load()
	if err != nil {
		log.Error("invalid configuration", "error", err)
		os.Exit(1)
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	log.Info("starting search service (go)",
		"listen", cfg.ListenAddr,
		"mongoDatabase", cfg.MongoDatabase,
		"queuePrefix", cfg.QueuePrefix,
		"auctionServiceUrl", cfg.AuctionServiceURL,
	)

	client, err := connectMongo(ctx, cfg, log)
	if err != nil {
		log.Error("unable to connect to mongodb", "error", err)
		os.Exit(1)
	}
	defer func() {
		disconnectCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		if err := client.Disconnect(disconnectCtx); err != nil {
			log.Error("mongo disconnect", "error", err)
		}
	}()

	repo := search.NewRepo(client.Database(cfg.MongoDatabase))

	if err := ensureIndex(ctx, repo, log); err != nil {
		log.Error("unable to ensure text index", "error", err)
		os.Exit(1)
	}

	if cfg.SeedOnStartup {
		seeder := seed.New(cfg, repo, log)
		go seeder.Run(ctx)
	}

	consumerDone := make(chan struct{})
	go func() {
		defer close(consumerDone)
		consumer.New(cfg, repo, log).Run(ctx)
	}()

	handler := httpapi.NewHandler(repo, log)
	router := httpapi.NewRouter(handler, func(pingCtx context.Context) error {
		return client.Ping(pingCtx, nil)
	}, log)

	srv := &nethttp.Server{
		Addr:              cfg.ListenAddr,
		Handler:           router,
		ReadHeaderTimeout: 10 * time.Second,
	}

	serveErr := make(chan error, 1)
	go func() {
		log.Info("http server listening", "addr", cfg.ListenAddr)
		err := srv.ListenAndServe()
		if err != nil && !errors.Is(err, nethttp.ErrServerClosed) {
			serveErr <- err
		}
	}()

	select {
	case <-ctx.Done():
		log.Info("shutdown signal received")
	case err := <-serveErr:
		log.Error("http server failed", "error", err)
		stop()
	}

	shutdownCtx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	if err := srv.Shutdown(shutdownCtx); err != nil {
		log.Error("http shutdown", "error", err)
	}

	select {
	case <-consumerDone:
	case <-shutdownCtx.Done():
		log.Warn("consumer did not stop in time")
	}
}

func connectMongo(ctx context.Context, cfg config.Config, log *slog.Logger) (*mongo.Client, error) {
	clientOpts := options.Client().
		ApplyURI(cfg.MongoURI).
		SetServerSelectionTimeout(10 * time.Second)

	for attempt := 1; ; attempt++ {
		client, err := mongo.Connect(ctx, clientOpts)
		if err == nil {
			err = client.Ping(ctx, nil)
		}
		if err == nil {
			log.Info("mongodb connected", "database", cfg.MongoDatabase)
			return client, nil
		}
		if client != nil {
			_ = client.Disconnect(context.Background())
		}

		log.Warn("mongodb connection failed; retrying", "attempt", attempt, "error", err)
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		case <-time.After(5 * time.Second):
		}
	}
}

func ensureIndex(ctx context.Context, repo *search.Repo, log *slog.Logger) error {
	for attempt := 1; ; attempt++ {
		err := repo.EnsureTextIndex(ctx)
		if err == nil {
			log.Info("text index ready")
			return nil
		}

		log.Warn("ensuring text index failed; retrying", "attempt", attempt, "error", err)
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(5 * time.Second):
		}
	}
}
