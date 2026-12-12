package search

import (
	"testing"
	"time"

	"go.mongodb.org/mongo-driver/bson"
)

func TestBuildFilterDefaultIsLive(t *testing.T) {
	now := time.Date(2026, 12, 12, 12, 0, 0, 0, time.UTC)
	conds := condsOf(t, BuildFilter(Parameters{}, now))

	if len(conds) != 1 {
		t.Fatalf("conditions = %d, want 1: %v", len(conds), conds)
	}
	assertDateOp(t, conds[0], "AuctionEnd", "$gt", now)
}

func TestBuildFilterFinished(t *testing.T) {
	now := time.Date(2026, 12, 12, 12, 0, 0, 0, time.UTC)
	conds := condsOf(t, BuildFilter(Parameters{FilterBy: "Finished"}, now))
	if len(conds) != 1 {
		t.Fatalf("conditions = %v", conds)
	}
	assertDateOp(t, conds[0], "AuctionEnd", "$lt", now)
}

func TestBuildFilterEndingSoon(t *testing.T) {
	now := time.Date(2026, 12, 12, 12, 0, 0, 0, time.UTC)
	conds := condsOf(t, BuildFilter(Parameters{FilterBy: "EndingSoon"}, now))
	if len(conds) != 2 {
		t.Fatalf("conditions = %v, want 2", conds)
	}
	assertDateOp(t, conds[0], "AuctionEnd", "$lt", now.Add(6*time.Hour))
	assertDateOp(t, conds[1], "AuctionEnd", "$gt", now)
}

func TestBuildFilterIsCaseSensitiveLikeDotNet(t *testing.T) {
	now := time.Date(2026, 12, 12, 12, 0, 0, 0, time.UTC)
	// The .NET switch uses "Finished"/"EndingSoon" literals; lowercase is the
	// live default, which is what the running baseline does.
	conds := condsOf(t, BuildFilter(Parameters{FilterBy: "finished"}, now))
	if len(conds) != 1 {
		t.Fatalf("conditions = %v", conds)
	}
	assertDateOp(t, conds[0], "AuctionEnd", "$gt", now)
}

func TestBuildFilterSearchSellerWinner(t *testing.T) {
	now := time.Now().UTC()
	conds := condsOf(t, BuildFilter(Parameters{
		SearchTerm: "audi",
		Seller:     "bob",
		Winner:     "tom",
	}, now))

	if len(conds) != 4 {
		t.Fatalf("conditions = %v, want 4", conds)
	}
	text := valueOf(conds[0], "$text")
	if text == nil {
		t.Fatalf("missing $text clause: %v", conds)
	}
	textDoc, ok := text.(bson.D)
	if !ok || textDoc[0].Key != "$search" || textDoc[0].Value != "audi" {
		t.Fatalf("unexpected $text clause: %v", text)
	}
	if valueOf(conds[2], "Seller") != "bob" {
		t.Errorf("seller clause = %v", conds[2])
	}
	if valueOf(conds[3], "Winner") != "tom" {
		t.Errorf("winner clause = %v", conds[3])
	}
}

func valueOf(doc bson.D, key string) any {
	for _, e := range doc {
		if e.Key == key {
			return e.Value
		}
	}
	return nil
}

func TestBuildSort(t *testing.T) {
	tests := []struct {
		name    string
		params  Parameters
		wantKey string
		wantVal int
	}{
		{"default", Parameters{}, "SoldAmount", 1},
		{"make", Parameters{OrderBy: "Make"}, "Make", 1},
		{"color", Parameters{OrderBy: "Color"}, "Color", 1},
		{"mileage", Parameters{OrderBy: "Mileage"}, "Mileage", 1},
		{"model", Parameters{OrderBy: "Model"}, "Model", 1},
		{"new", Parameters{OrderBy: "New"}, "CreatedAt", -1},
		{"lowercase falls through", Parameters{OrderBy: "new"}, "SoldAmount", 1},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := BuildSort(tt.params)
			if len(got) != 1 {
				t.Fatalf("sort = %v", got)
			}
			if got[0].Key != tt.wantKey || got[0].Value != tt.wantVal {
				t.Fatalf("sort = %v, want %s:%d", got, tt.wantKey, tt.wantVal)
			}
		})
	}
}

func TestBuildSortTextScoreFirst(t *testing.T) {
	got := BuildSort(Parameters{SearchTerm: "audi", OrderBy: "Make"})
	if len(got) != 2 {
		t.Fatalf("sort = %v", got)
	}
	if got[0].Key != SearchScoreField {
		t.Fatalf("first sort = %v, want text score", got[0])
	}
	meta, ok := got[0].Value.(bson.D)
	if !ok || len(meta) != 1 || meta[0].Key != "$meta" || meta[0].Value != "textScore" {
		t.Fatalf("first sort = %v, want {$meta: textScore}", got[0])
	}
	if got[1].Key != "Make" || got[1].Value != 1 {
		t.Fatalf("second sort = %v, want Make asc", got[1])
	}
}

func TestPageCount(t *testing.T) {
	tests := []struct {
		total, pageSize, want int
	}{
		{0, 4, 0},
		{1, 4, 1},
		{4, 4, 1},
		{5, 4, 2},
		{11, 4, 3},
		{12, 4, 3},
		{13, 4, 4},
	}
	for _, tt := range tests {
		if got := PageCount(int64(tt.total), tt.pageSize); got != tt.want {
			t.Errorf("PageCount(%d,%d) = %d, want %d", tt.total, tt.pageSize, got, tt.want)
		}
	}
}

func condsOf(t *testing.T, filter bson.D) []bson.D {
	t.Helper()
	if len(filter) == 1 && filter[0].Key == "$and" {
		raw, ok := filter[0].Value.(bson.A)
		if !ok {
			t.Fatalf("$and value type = %T", filter[0].Value)
		}
		out := make([]bson.D, 0, len(raw))
		for _, c := range raw {
			doc, ok := c.(bson.D)
			if !ok {
				t.Fatalf("condition type = %T", c)
			}
			out = append(out, doc)
		}
		return out
	}

	// The C# driver merges non-conflicting clauses into a single document;
	// expose each top-level field as its own condition for assertions.
	out := make([]bson.D, 0, len(filter))
	for _, e := range filter {
		out = append(out, bson.D{e})
	}
	return out
}

func assertDateOp(t *testing.T, cond bson.D, field, op string, want time.Time) {
	t.Helper()
	if len(cond) != 1 || cond[0].Key != field {
		t.Fatalf("condition = %v, want field %s", cond, field)
	}
	inner, ok := cond[0].Value.(bson.D)
	if !ok || len(inner) != 1 || inner[0].Key != op {
		t.Fatalf("condition = %v, want %s %s", cond, field, op)
	}
	got, ok := inner[0].Value.(time.Time)
	if !ok {
		t.Fatalf("value type = %T", inner[0].Value)
	}
	if !got.Equal(want) {
		t.Fatalf("%s %s = %s, want %s", field, op, got, want)
	}
}
