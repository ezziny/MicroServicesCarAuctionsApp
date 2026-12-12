package consumer

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"sync"
	"time"

	amqp "github.com/rabbitmq/amqp091-go"

	"searchservice/internal/config"
	"searchservice/internal/model"
	"searchservice/internal/search"
)

const (
	maxAttempts       = 5
	retryInterval     = 5 * time.Second
	reconnectInterval = 5 * time.Second
	operationTimeout  = 30 * time.Second
	prefetch          = 10
)

type messageSpec struct {
	Type        string // contract name, e.g. AuctionCreated
	Contract    string // MassTransit type exchange, e.g. Contracts:AuctionCreated
	QueueSuffix string // e.g. auction-created
}

// Message specs mirror the MassTransit endpoint names created by the .NET
// service: KebabCaseEndpointNameFormatter("search") + message type.
var messageSpecs = []messageSpec{
	{Type: "AuctionCreated", Contract: "Contracts:AuctionCreated", QueueSuffix: "auction-created"},
	{Type: "AuctionUpdated", Contract: "Contracts:AuctionUpdated", QueueSuffix: "auction-updated"},
	{Type: "AuctionDeleted", Contract: "Contracts:AuctionDeleted", QueueSuffix: "auction-deleted"},
	{Type: "AuctionFinished", Contract: "Contracts:AuctionFinished", QueueSuffix: "auction-finished"},
	{Type: "BidPlaced", Contract: "Contracts:BidPlaced", QueueSuffix: "bid-placed"},
}

// Consumer owns the AMQP connection and the five queue consumers.
type Consumer struct {
	cfg  config.Config
	repo *search.Repo
	log  *slog.Logger
}

func New(cfg config.Config, repo *search.Repo, log *slog.Logger) *Consumer {
	return &Consumer{cfg: cfg, repo: repo, log: log}
}

// Run blocks until ctx is cancelled. It reconnects forever with a small delay,
// mirroring MassTransit's resilient bus connection.
func (c *Consumer) Run(ctx context.Context) {
	for {
		if ctx.Err() != nil {
			return
		}

		if err := c.session(ctx); err != nil {
			c.log.Error("rabbitmq session ended", "error", err)
		}
		if ctx.Err() != nil {
			return
		}

		select {
		case <-ctx.Done():
			return
		case <-time.After(reconnectInterval):
		}
	}
}

func (c *Consumer) session(ctx context.Context) error {
	c.log.Info("connecting to rabbitmq", "url", redactedURI(c.cfg))
	conn, err := amqp.DialConfig(c.cfg.RabbitURI(), amqp.Config{
		Heartbeat: 10 * time.Second,
		Properties: amqp.Table{
			"connection_name": "search-service-go",
		},
	})
	if err != nil {
		return fmt.Errorf("dial rabbitmq: %w", err)
	}
	defer conn.Close()
	c.log.Info("rabbitmq connected")

	sessionCtx, cancel := context.WithCancel(ctx)
	defer cancel()

	errCh := make(chan error, len(messageSpecs))
	var wg sync.WaitGroup

	for _, spec := range messageSpecs {
		spec := spec
		wg.Add(1)
		go func() {
			defer wg.Done()
			errCh <- c.consume(sessionCtx, conn, spec)
		}()
	}

	var sessionErr error
	select {
	case <-ctx.Done():
	case sessionErr = <-errCh:
		c.log.Error("consumer stopped; restarting session", "error", sessionErr)
	case amqpErr := <-conn.NotifyClose(make(chan *amqp.Error, 1)):
		if amqpErr != nil {
			sessionErr = fmt.Errorf("connection closed: %w", amqpErr)
		}
	}

	cancel()
	wg.Wait()
	return sessionErr
}

func (c *Consumer) consume(ctx context.Context, conn *amqp.Connection, spec messageSpec) error {
	queue := c.queueName(spec)

	ch, err := conn.Channel()
	if err != nil {
		return fmt.Errorf("open channel: %w", err)
	}
	defer ch.Close()

	if err := ch.ExchangeDeclare(
		spec.Contract,
		"fanout",
		true,  // durable
		false, // auto-delete
		false, // internal
		false, // no-wait
		nil,
	); err != nil {
		return fmt.Errorf("declare exchange %s: %w", spec.Contract, err)
	}

	if _, err := ch.QueueDeclare(
		queue,
		true,  // durable
		false, // auto-delete
		false, // exclusive
		false, // no-wait
		amqp.Table{"x-queue-type": "classic"},
	); err != nil {
		return fmt.Errorf("declare queue %s: %w", queue, err)
	}

	if err := ch.QueueBind(queue, "", spec.Contract, false, nil); err != nil {
		return fmt.Errorf("bind queue %s to %s: %w", queue, spec.Contract, err)
	}

	if err := ch.Qos(prefetch, 0, false); err != nil {
		return fmt.Errorf("set qos: %w", err)
	}

	deliveries, err := ch.Consume(
		queue,
		"",    // consumer tag
		false, // auto-ack
		false, // exclusive
		false, // no-local
		false, // no-wait
		nil,
	)
	if err != nil {
		return fmt.Errorf("consume %s: %w", queue, err)
	}

	c.log.Info("consuming", "queue", queue, "exchange", spec.Contract)

	for {
		select {
		case <-ctx.Done():
			return nil
		case d, ok := <-deliveries:
			if !ok {
				return fmt.Errorf("delivery channel closed for %s", queue)
			}
			c.process(ctx, spec, d)
		}
	}
}

func (c *Consumer) process(ctx context.Context, spec messageSpec, d amqp.Delivery) {
	err := c.processWithRetry(ctx, spec, d.Body)
	if err == nil {
		if ackErr := d.Ack(false); ackErr != nil {
			c.log.Error("ack failed", "queue", spec.QueueSuffix, "error", ackErr)
		}
		return
	}

	if ctx.Err() != nil {
		// Shutting down: put the message back so nothing is lost.
		_ = d.Nack(false, true)
		return
	}

	c.log.Error("parking unprocessable message",
		"queue", c.queueName(spec),
		"messageId", d.MessageId,
		"error", err,
		"body", string(d.Body),
	)
	// requeue=false: avoid an unbounded redelivery loop. The body is logged
	// above so a poison message can be replayed manually.
	_ = d.Nack(false, false)
}

func (c *Consumer) processWithRetry(ctx context.Context, spec messageSpec, body []byte) error {
	var lastErr error
	for attempt := 1; attempt <= maxAttempts; attempt++ {
		opCtx, cancel := context.WithTimeout(ctx, operationTimeout)
		lastErr = c.handle(opCtx, spec, body)
		cancel()

		if lastErr == nil {
			return nil
		}
		if errors.Is(lastErr, search.ErrBadInput) {
			return lastErr // permanent: no point retrying malformed payloads
		}
		if attempt == maxAttempts {
			break
		}

		c.log.Warn("message handler failed; retrying",
			"queue", c.queueName(spec),
			"attempt", attempt,
			"maxAttempts", maxAttempts,
			"error", lastErr,
		)

		select {
		case <-ctx.Done():
			return lastErr
		case <-time.After(retryInterval):
		}
	}
	return lastErr
}

func (c *Consumer) handle(ctx context.Context, spec messageSpec, body []byte) error {
	typeName, payload, err := model.DecodeEnvelope(body)
	if err != nil {
		return fmt.Errorf("%w: decode envelope: %v", search.ErrBadInput, err)
	}
	if typeName == "" {
		typeName = spec.Type
	}

	switch typeName {
	case "AuctionCreated":
		var msg model.AuctionCreated
		if err := json.Unmarshal(payload, &msg); err != nil {
			return fmt.Errorf("%w: decode AuctionCreated: %v", search.ErrBadInput, err)
		}
		c.log.Info("consumed AuctionCreated", "id", msg.ID)
		return c.repo.InsertOrReplace(ctx, msg.ToItem())

	case "AuctionUpdated":
		var msg model.AuctionUpdated
		if err := json.Unmarshal(payload, &msg); err != nil {
			return fmt.Errorf("%w: decode AuctionUpdated: %v", search.ErrBadInput, err)
		}
		id := ""
		if msg.ID != nil {
			id = *msg.ID
		}
		c.log.Info("consumed AuctionUpdated", "id", id)
		return c.repo.UpdateAuction(ctx, msg)

	case "AuctionDeleted":
		var msg model.AuctionDeleted
		if err := json.Unmarshal(payload, &msg); err != nil {
			return fmt.Errorf("%w: decode AuctionDeleted: %v", search.ErrBadInput, err)
		}
		c.log.Info("consumed AuctionDeleted", "id", msg.ID)
		return c.repo.Delete(ctx, msg.ID)

	case "AuctionFinished":
		var msg model.AuctionFinished
		if err := json.Unmarshal(payload, &msg); err != nil {
			return fmt.Errorf("%w: decode AuctionFinished: %v", search.ErrBadInput, err)
		}
		c.log.Info("consumed AuctionFinished", "auctionId", msg.AuctionID, "itemSold", msg.ItemSold)
		return c.repo.FinishAuction(ctx, msg)

	case "BidPlaced":
		var msg model.BidPlaced
		if err := json.Unmarshal(payload, &msg); err != nil {
			return fmt.Errorf("%w: decode BidPlaced: %v", search.ErrBadInput, err)
		}
		c.log.Info("consumed BidPlaced", "auctionId", msg.AuctionID, "amount", msg.Amount, "status", msg.BidStatus)
		return c.repo.ApplyBid(ctx, msg)

	default:
		return fmt.Errorf("%w: unknown message type %q", search.ErrBadInput, typeName)
	}
}

func (c *Consumer) queueName(spec messageSpec) string {
	return c.cfg.QueuePrefix + "-" + spec.QueueSuffix
}

func redactedURI(cfg config.Config) string {
	return fmt.Sprintf("amqp://%s:***@%s", cfg.RabbitUsername, cfg.RabbitHost)
}
