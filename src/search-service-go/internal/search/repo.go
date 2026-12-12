package search

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"go.mongodb.org/mongo-driver/bson"
	"go.mongodb.org/mongo-driver/mongo"
	"go.mongodb.org/mongo-driver/mongo/options"

	"searchservice/internal/model"
)

var (
	ErrNotFound  = errors.New("item not found")
	ErrBadInput  = errors.New("invalid message")
	collectionNm = "Item"
)

// Repo implements all MongoDB operations used by the HTTP layer and consumers.
type Repo struct {
	coll *mongo.Collection
}

func NewRepo(db *mongo.Database) *Repo {
	return &Repo{coll: db.Collection(collectionNm)}
}

// EnsureTextIndex creates the same text index as the .NET service
// ({Make, Model, Color}, default language english, name "[TEXT]") if no text
// index exists yet. Existing indexes are left untouched so the service can be
// pointed at the live SearchDb during cutover.
func (r *Repo) EnsureTextIndex(ctx context.Context) error {
	names, err := r.coll.Indexes().List(ctx)
	if err != nil {
		return fmt.Errorf("list indexes: %w", err)
	}
	defer names.Close(ctx)

	for names.Next(ctx) {
		var idx struct {
			Key bson.M `bson:"key"`
		}
		if err := names.Decode(&idx); err != nil {
			return fmt.Errorf("decode index: %w", err)
		}
		if _, ok := idx.Key["_fts"]; ok {
			return nil
		}
	}
	if err := names.Err(); err != nil {
		return fmt.Errorf("iterate indexes: %w", err)
	}

	_, err = r.coll.Indexes().CreateOne(ctx, mongo.IndexModel{
		Keys: bson.D{
			{Key: "Make", Value: "text"},
			{Key: "Model", Value: "text"},
			{Key: "Color", Value: "text"},
		},
		Options: options.Index().SetName("[TEXT]"),
	})
	if err != nil {
		return fmt.Errorf("create text index: %w", err)
	}
	return nil
}

// Result is the paged search output.
type Result struct {
	Results    []model.Item
	TotalCount int64
	PageCount  int
}

// Search runs the same aggregation semantics as MongoDB.Entities
// PagedSearch: match -> sort (text score first when searching) -> skip ->
// limit, with the total count computed in a $facet.
func (r *Repo) Search(ctx context.Context, p Parameters, now time.Time) (Result, error) {
	pipeline := mongo.Pipeline{
		{{Key: "$match", Value: BuildFilter(p, now)}},
	}

	skip := int64((p.PageNumber - 1) * p.PageSize)
	pipeline = append(pipeline, bson.D{{Key: "$facet", Value: bson.D{
		{Key: "_count", Value: bson.A{
			bson.D{{Key: "$count", Value: "count"}},
		}},
		{Key: "_results", Value: bson.A{
			bson.D{{Key: "$sort", Value: BuildSort(p)}},
			bson.D{{Key: "$skip", Value: skip}},
			bson.D{{Key: "$limit", Value: int64(p.PageSize)}},
		}},
	}}})

	cur, err := r.coll.Aggregate(ctx, pipeline)
	if err != nil {
		return Result{}, fmt.Errorf("aggregate search: %w", err)
	}
	defer cur.Close(ctx)

	var raw []struct {
		Count []struct {
			Count int64 `bson:"count"`
		} `bson:"_count"`
		Results []model.Item `bson:"_results"`
	}
	if err := cur.All(ctx, &raw); err != nil {
		return Result{}, fmt.Errorf("decode search: %w", err)
	}

	res := Result{Results: []model.Item{}}
	if len(raw) > 0 {
		res.Results = raw[0].Results
		if len(raw[0].Count) > 0 {
			res.TotalCount = raw[0].Count[0].Count
		}
	}
	if res.Results == nil {
		res.Results = []model.Item{}
	}
	res.PageCount = PageCount(res.TotalCount, p.PageSize)
	return res, nil
}

// InsertOrReplace upserts a full document by id (MongoDB.Entities SaveAsync).
func (r *Repo) InsertOrReplace(ctx context.Context, item model.Item) error {
	if item.ID == "" {
		return fmt.Errorf("%w: missing item id", ErrBadInput)
	}
	_, err := r.coll.ReplaceOne(ctx,
		bson.D{{Key: "_id", Value: item.ID}},
		item,
		options.Replace().SetUpsert(true),
	)
	if err != nil {
		return fmt.Errorf("upsert item %s: %w", item.ID, err)
	}
	return nil
}

// SaveMany upserts documents (used by startup seeding).
func (r *Repo) SaveMany(ctx context.Context, items []model.Item) error {
	if len(items) == 0 {
		return nil
	}
	models := make([]mongo.WriteModel, 0, len(items))
	for _, item := range items {
		if item.ID == "" {
			continue
		}
		models = append(models, mongo.NewReplaceOneModel().
			SetFilter(bson.D{{Key: "_id", Value: item.ID}}).
			SetReplacement(item).
			SetUpsert(true))
	}
	if len(models) == 0 {
		return nil
	}
	_, err := r.coll.BulkWrite(ctx, models, options.BulkWrite().SetOrdered(false))
	if err != nil {
		return fmt.Errorf("bulk upsert items: %w", err)
	}
	return nil
}

// Delete removes a document by id; deleting a missing id is a no-op.
func (r *Repo) Delete(ctx context.Context, id string) error {
	if id == "" {
		return fmt.Errorf("%w: missing item id", ErrBadInput)
	}
	if _, err := r.coll.DeleteOne(ctx, bson.D{{Key: "_id", Value: id}}); err != nil {
		return fmt.Errorf("delete item %s: %w", id, err)
	}
	return nil
}

// UpdateAuction sets only the fields carried by AuctionUpdated, matching
// ModifyOnly(Color, Mileage, Make, Year, Model).
func (r *Repo) UpdateAuction(ctx context.Context, msg model.AuctionUpdated) error {
	if msg.ID == nil || *msg.ID == "" {
		return fmt.Errorf("%w: missing auction id", ErrBadInput)
	}
	set := bson.D{
		{Key: "Make", Value: msg.Make},
		{Key: "Model", Value: msg.Model},
		{Key: "Year", Value: msg.Year},
		{Key: "Color", Value: msg.Color},
		{Key: "Mileage", Value: msg.Mileage},
	}
	if _, err := r.coll.UpdateOne(ctx,
		bson.D{{Key: "_id", Value: *msg.ID}},
		bson.D{{Key: "$set", Value: set}},
	); err != nil {
		return fmt.Errorf("update auction %s: %w", *msg.ID, err)
	}
	return nil
}

// FinishAuction mirrors AuctionFinishedConsumer: always set Status=Finished;
// when sold also set Winner/SoldAmount.
func (r *Repo) FinishAuction(ctx context.Context, msg model.AuctionFinished) error {
	if msg.AuctionID == "" {
		return fmt.Errorf("%w: missing auctionId", ErrBadInput)
	}

	set := bson.D{{Key: "Status", Value: "Finished"}}
	if msg.ItemSold {
		if msg.Amount == nil {
			return fmt.Errorf("%w: itemSold=true without amount", ErrBadInput)
		}
		set = append(set,
			bson.E{Key: "Winner", Value: msg.Winner},
			bson.E{Key: "SoldAmount", Value: *msg.Amount},
		)
	}

	res, err := r.coll.UpdateOne(ctx,
		bson.D{{Key: "_id", Value: msg.AuctionID}},
		bson.D{{Key: "$set", Value: set}},
	)
	if err != nil {
		return fmt.Errorf("finish auction %s: %w", msg.AuctionID, err)
	}
	if res.MatchedCount == 0 {
		return ErrNotFound
	}
	return nil
}

// ApplyBid mirrors BidPlacedConsumer: only accepted bids that beat the current
// high bid update the document.
func (r *Repo) ApplyBid(ctx context.Context, msg model.BidPlaced) error {
	if msg.AuctionID == "" {
		return fmt.Errorf("%w: missing auctionId", ErrBadInput)
	}
	if !containsFold(msg.BidStatus, "accepted") {
		return nil
	}

	_, err := r.coll.UpdateOne(ctx,
		bson.D{
			{Key: "_id", Value: msg.AuctionID},
			{Key: "CurrentHighBid", Value: bson.D{{Key: "$lt", Value: msg.Amount}}},
		},
		bson.D{{Key: "$set", Value: bson.D{{Key: "CurrentHighBid", Value: msg.Amount}}}},
	)
	if err != nil {
		return fmt.Errorf("apply bid for %s: %w", msg.AuctionID, err)
	}
	return nil
}

// Count returns the number of indexed items.
func (r *Repo) Count(ctx context.Context) (int64, error) {
	n, err := r.coll.CountDocuments(ctx, bson.D{})
	if err != nil {
		return 0, fmt.Errorf("count items: %w", err)
	}
	return n, nil
}

// LastUpdated returns the newest UpdatedAt as an RFC3339 string (empty when the
// collection is empty). The AuctionService parses this with DateTime.Parse.
func (r *Repo) LastUpdated(ctx context.Context) (string, error) {
	var doc struct {
		UpdatedAt time.Time `bson:"UpdatedAt"`
	}
	err := r.coll.FindOne(ctx, bson.D{},
		options.FindOne().
			SetSort(bson.D{{Key: "UpdatedAt", Value: -1}}).
			SetProjection(bson.D{{Key: "UpdatedAt", Value: 1}}),
	).Decode(&doc)
	if errors.Is(err, mongo.ErrNoDocuments) {
		return "", nil
	}
	if err != nil {
		return "", fmt.Errorf("find last updated: %w", err)
	}
	if doc.UpdatedAt.IsZero() {
		return "", nil
	}
	return doc.UpdatedAt.UTC().Format(time.RFC3339Nano), nil
}

func containsFold(s, substr string) bool {
	// Equivalent to string.Contains(..., StringComparison.OrdinalIgnoreCase).
	return strings.Contains(strings.ToLower(s), strings.ToLower(substr))
}
