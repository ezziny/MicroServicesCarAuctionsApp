package model

import "time"

// Payload structs mirror src/Contracts/*.cs JSON shapes (camelCase).

type AuctionCreated struct {
	ID             string    `json:"id"`
	ReservePrice   int       `json:"reservePrice"`
	Seller         string    `json:"seller"`
	Winner         *string   `json:"winner"`
	SoldAmount     int       `json:"soldAmount"`
	CurrentHighBid int       `json:"currentHighBid"`
	CreatedAt      time.Time `json:"createdAt"`
	UpdatedAt      time.Time `json:"updatedAt"`
	AuctionEnd     time.Time `json:"auctionEnd"`
	Status         string    `json:"status"`
	Make           string    `json:"make"`
	Model          string    `json:"model"`
	Year           int       `json:"year"`
	Color          string    `json:"color"`
	Mileage        int       `json:"mileage"`
	ImageUrl       string    `json:"imageUrl"`
}

func (m AuctionCreated) ToItem() Item {
	return Item{
		ReservePrice:   m.ReservePrice,
		Seller:         m.Seller,
		Winner:         m.Winner,
		SoldAmount:     m.SoldAmount,
		CurrentHighBid: m.CurrentHighBid,
		CreatedAt:      m.CreatedAt,
		UpdatedAt:      m.UpdatedAt,
		AuctionEnd:     m.AuctionEnd,
		Status:         m.Status,
		Make:           m.Make,
		Model:          m.Model,
		Year:           m.Year,
		Color:          m.Color,
		Mileage:        m.Mileage,
		ImageUrl:       m.ImageUrl,
		ID:             m.ID,
	}
}

type AuctionUpdated struct {
	ID      *string `json:"id"`
	Make    *string `json:"make"`
	Model   *string `json:"model"`
	Year    int     `json:"year"`
	Color   *string `json:"color"`
	Mileage int     `json:"mileage"`
}

type AuctionDeleted struct {
	ID string `json:"id"`
}

type AuctionFinished struct {
	ItemSold  bool    `json:"itemSold"`
	AuctionID string  `json:"auctionId"`
	Winner    *string `json:"winner"`
	Seller    string  `json:"seller"`
	Amount    *int    `json:"amount"`
}

type BidPlaced struct {
	ID        string    `json:"id"`
	AuctionID string    `json:"auctionId"`
	Bidder    string    `json:"bidder"`
	BidTime   time.Time `json:"bidTime"`
	Amount    int       `json:"amount"`
	BidStatus string    `json:"bidStatus"`
}
