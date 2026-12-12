package model

import "time"

// Item mirrors SearchService.Entities.Item in the .NET service.
//
// BSON field names are PascalCase because that is how MongoDB.Entities stored
// the documents (see real data in SearchDb.Item). JSON tags and their order
// intentionally mirror the ASP.NET Core camelCase response so clients and
// comparison scripts see byte-compatible payloads (including `id` last).
type Item struct {
	ReservePrice   int       `bson:"ReservePrice" json:"reservePrice"`
	Seller         string    `bson:"Seller" json:"seller"`
	Winner         *string   `bson:"Winner" json:"winner"`
	SoldAmount     int       `bson:"SoldAmount" json:"soldAmount"`
	CurrentHighBid int       `bson:"CurrentHighBid" json:"currentHighBid"`
	CreatedAt      time.Time `bson:"CreatedAt" json:"createdAt"`
	UpdatedAt      time.Time `bson:"UpdatedAt" json:"updatedAt"`
	AuctionEnd     time.Time `bson:"AuctionEnd" json:"auctionEnd"`
	Status         string    `bson:"Status" json:"status"`
	Make           string    `bson:"Make" json:"make"`
	Model          string    `bson:"Model" json:"model"`
	Year           int       `bson:"Year" json:"year"`
	Color          string    `bson:"Color" json:"color"`
	Mileage        int       `bson:"Mileage" json:"mileage"`
	ImageUrl       string    `bson:"ImageUrl" json:"imageUrl"`
	ID             string    `bson:"_id" json:"id"`
}
