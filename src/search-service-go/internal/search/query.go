package search

import (
	"math"
	"time"

	"go.mongodb.org/mongo-driver/bson"
)

const (
	// SearchScoreField is the temporary aggregation field used to sort text
	// matches, mirroring MongoDB.Entities' SortByTextScore.
	SearchScoreField = "_Text_Match_Score_"

	defaultPageNumber = 1
	defaultPageSize   = 4
)

// Parameters mirrors SearchService.Helpers.SearchParameters.
type Parameters struct {
	SearchTerm string `form:"searchTerm"`
	PageNumber int    `form:"pageNumber"`
	PageSize   int    `form:"pageSize"`
	Seller     string `form:"seller"`
	Winner     string `form:"winner"`
	OrderBy    string `form:"orderBy"`
	FilterBy   string `form:"filterBy"`
}

// Normalize applies the same defaults as the .NET model binder and rejects
// values that would make the paged query invalid.
func (p Parameters) Normalize() (Parameters, bool) {
	if p.PageNumber == 0 {
		p.PageNumber = defaultPageNumber
	}
	if p.PageSize == 0 {
		p.PageSize = defaultPageSize
	}
	return p, p.PageNumber > 0 && p.PageSize > 0
}

// BuildFilter reproduces SearchController.Search filtering.
// NOTE: filterBy values are case-sensitive in the .NET service ("Finished",
// "EndingSoon"); unmatched values fall through to the live default.
//
// The C# driver merges non-conflicting filters into one document (e.g.
// {$text: ..., AuctionEnd: ...}) and only emits $and when top-level keys
// collide (EndingSoon has two AuctionEnd clauses). Mirroring that keeps the
// query plan - and therefore text-score tie ordering - identical.
func BuildFilter(p Parameters, now time.Time) bson.D {
	type condition struct {
		key   string
		value any
	}
	conds := []condition{}

	if p.SearchTerm != "" {
		conds = append(conds, condition{"$text", bson.D{
			{Key: "$search", Value: p.SearchTerm},
			{Key: "$caseSensitive", Value: false},
			{Key: "$diacriticSensitive", Value: false},
		}})
	}

	switch p.FilterBy {
	case "Finished":
		conds = append(conds, condition{"AuctionEnd", bson.D{{Key: "$lt", Value: now}}})
	case "EndingSoon":
		conds = append(conds,
			condition{"AuctionEnd", bson.D{{Key: "$lt", Value: now.Add(6 * time.Hour)}}},
			condition{"AuctionEnd", bson.D{{Key: "$gt", Value: now}}},
		)
	default:
		conds = append(conds, condition{"AuctionEnd", bson.D{{Key: "$gt", Value: now}}})
	}

	if p.Seller != "" {
		conds = append(conds, condition{"Seller", p.Seller})
	}
	if p.Winner != "" {
		conds = append(conds, condition{"Winner", p.Winner})
	}

	seen := make(map[string]bool, len(conds))
	duplicate := false
	for _, c := range conds {
		if seen[c.key] {
			duplicate = true
			break
		}
		seen[c.key] = true
	}

	if !duplicate {
		doc := make(bson.D, 0, len(conds))
		for _, c := range conds {
			doc = append(doc, bson.E{Key: c.key, Value: c.value})
		}
		return doc
	}

	arr := make(bson.A, 0, len(conds))
	for _, c := range conds {
		arr = append(arr, bson.D{{Key: c.key, Value: c.value}})
	}
	return bson.D{{Key: "$and", Value: arr}}
}

// BuildSort reproduces SearchController.Search ordering. When a search term is
// present the text score is the primary sort key, exactly like
// .SortByTextScore() followed by .Sort(...) in MongoDB.Entities.
func BuildSort(p Parameters) bson.D {
	sort := bson.D{}
	if p.SearchTerm != "" {
		// MongoDB.Entities' MetaTextScore renders {$meta: "textScore"} directly
		// in the sort document; doing the same keeps tie ordering identical.
		sort = append(sort, bson.E{
			Key:   SearchScoreField,
			Value: bson.D{{Key: "$meta", Value: "textScore"}},
		})
	}

	switch p.OrderBy {
	case "Make":
		sort = append(sort, bson.E{Key: "Make", Value: 1})
	case "Color":
		sort = append(sort, bson.E{Key: "Color", Value: 1})
	case "Mileage":
		sort = append(sort, bson.E{Key: "Mileage", Value: 1})
	case "Model":
		sort = append(sort, bson.E{Key: "Model", Value: 1})
	case "New":
		sort = append(sort, bson.E{Key: "CreatedAt", Value: -1})
	default:
		sort = append(sort, bson.E{Key: "SoldAmount", Value: 1})
	}

	return sort
}

// PageCount mirrors MongoDB.Entities PagedSearch.ExecuteAsync.
func PageCount(total int64, pageSize int) int {
	if total > 0 && total <= int64(pageSize) {
		return 1
	}
	return int(math.Ceil(float64(total) / float64(pageSize)))
}
