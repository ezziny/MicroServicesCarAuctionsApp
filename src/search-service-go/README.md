# search-service-go

Go (Gin) rewrite of `src/SearchService` (.NET). It preserves the HTTP contract,
MongoDB document schema, and MassTransit/RabbitMQ message handling so the
Gateway, AuctionService, BiddingService and frontend keep working unchanged.


## Layout

```
cmd/searchservice/main.go        wiring, startup, graceful shutdown
internal/config/config.go        env config (.NET-compatible names)
internal/model/item.go           Item document (PascalCase BSON, camelCase JSON)
internal/model/messages.go       Contract payloads (AuctionCreated/Updated/...)
internal/model/envelope.go       MassTransit envelope decoding
internal/search/query.go         filter/sort/paging semantics (unit tested)
internal/search/repo.go          Mongo operations
internal/consumer/consumer.go    AMQP consume loop + dispatch + retry
internal/seed/seed.go            startup seed from AuctionService
internal/http/                   Gin router/handlers
```

## Configuration

| Env var | Default | Purpose |
|---|---|---|
| `ConnectionStrings__MongoDb` (or `MONGODB_URI`) | required | Mongo connection string |
| `MongoDb__Database` | `SearchDb` | Database name (`SearchDbShadow` for shadow) |
| `AuctionServiceUrl` | – | Seed source (`http://auctionservice`) |
| `RabbitMq__Host` | `localhost` | Host or `host:port` (scheme optional) |
| `RabbitMq__Username` / `RabbitMq__Password` | `guest`/`guest` | AMQP credentials |
| `RabbitMq__VHost` | `/` | AMQP vhost |
| `Consumer__QueuePrefix` | `search` | `search` = primary queues, `search-go` = shadow queues |
| `PORT` / `ASPNETCORE_URLS` | `:80` | Listen address |

### Queue modes

- **Primary** (`Consumer__QueuePrefix=search`): consumes the existing
  `search-auction-created`, `search-auction-updated`, `search-auction-deleted`,
  `search-auction-finished`, `search-bid-placed` queues.
- **Shadow** (`Consumer__QueuePrefix=search-go`): declares durable
  `search-go-*` queues bound to `Contracts:AuctionCreated/Updated/Deleted/
  Finished/BidPlaced` fanout exchanges, receiving copies without stealing
  messages from the .NET consumer.

Both modes declare the `Contracts:*` exchanges/queues idempotently, so a fresh
broker works too.

## Local run

```bash
cd src/search-service-go
go test ./...
go run ./cmd/searchservice
```

## Docker / shadow deployment

```bash
docker compose build searchservice-go
docker compose up -d searchservice-go
curl http://localhost:7009/api/search?pageSize=2
```

`docker-compose.yml` runs it as a shadow of the .NET service:

| | .NET baseline | Go shadow |
|---|---|---|
| Host port | `7002` | `7009` |
| Mongo DB | `SearchDb` | `SearchDbShadow` |
| Queues | `search-*` (primary) | `search-go-*` (shadow) |

The shadow is not routed by the Gateway.

## Parity check

```bash
# Query matrix: byte-compares responses from baseline and shadow
scripts/compare-search.sh
BASE_URL=... SHADOW_URL=... scripts/compare-search.sh
```

For tie-free, byte-identical query comparison, point both services at the same
Mongo database (second instance, different `Port`/`Consumer__QueuePrefix`).
Text-score ties are resolved by physical document order, so two different
databases can legitimately return tied documents in a different order.

## Behaviour notes / intentional differences

- HTTP contract, JSON casing/order, date format, defaults (`pageNumber=1`,
  `pageSize=4`), filter values (`Finished`/`EndingSoon`, case-sensitive),
  ordering values (`Make`/`Color`/`Mileage`/`Model`/`New`, default
  `SoldAmount` asc) and text-score ordering match the .NET service.
- Invalid paging (`pageNumber/pageSize <= 0`) returns `400`; the .NET service
  returned `500`.
- `AuctionFinished`/`BidPlaced` for an unknown auction is retried (5×5s) and
  then parked/logged instead of throwing a NullReferenceException.
- Poison messages are logged with their body and nacked without requeue after
  5 attempts (no unbounded redelivery loop).
- `GET /health` is additive (MongoDB ping).

## Cutover / rollback

1. Prove parity in shadow.
2. Rebuild `searchservice` with this image and set:
   `Consumer__QueuePrefix=search`, `MongoDb__Database=SearchDb`, same port `80`.
3. Verify `GET /search` through the Gateway and `GET /api/search` directly.
4. Roll back by redeploying the .NET image and returning queue ownership to it.
