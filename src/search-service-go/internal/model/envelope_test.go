package model_test

import (
	"encoding/json"
	"testing"

	"searchservice/internal/model"
)

const massTransitEnvelope = `{
  "messageId": "3f1c2f0e-4b1e-4f7a-9d6e-2b9d4f8f0a11",
  "messageType": ["urn:message:Contracts:AuctionCreated"],
  "message": {
    "id": "40490065-dac7-46b6-acc4-df507e0d6570",
    "reservePrice": 20000,
    "seller": "tom",
    "winner": null,
    "soldAmount": 0,
    "currentHighBid": 0,
    "createdAt": "2026-12-10T23:04:29.31Z",
    "updatedAt": "2026-12-10T23:04:29.31Z",
    "auctionEnd": "2026-12-30T23:04:29.31Z",
    "status": "Live",
    "make": "Audi",
    "model": "TT",
    "year": 2020,
    "color": "Black",
    "mileage": 25400,
    "imageUrl": "https://example.com/audi.jpg"
  },
  "sentTime": "2026-12-10T23:04:29.32Z",
  "sourceAddress": "rabbitmq://rabbitmq/bus-abc",
  "destinationAddress": "rabbitmq://rabbitmq/Contracts:AuctionCreated",
  "headers": {},
  "host": {
    "machineName": "auctionservice",
    "processName": "AuctionService",
    "processId": 1,
    "assemblyVersion": "1.0.0.0"
  }
}`

func TestDecodeEnvelope(t *testing.T) {
	typeName, payload, err := model.DecodeEnvelope([]byte(massTransitEnvelope))
	if err != nil {
		t.Fatalf("DecodeEnvelope: %v", err)
	}
	if typeName != "AuctionCreated" {
		t.Fatalf("typeName = %q, want AuctionCreated", typeName)
	}

	var msg model.AuctionCreated
	if err := json.Unmarshal(payload, &msg); err != nil {
		t.Fatalf("unmarshal payload: %v", err)
	}
	if msg.ID != "40490065-dac7-46b6-acc4-df507e0d6570" {
		t.Errorf("id = %q", msg.ID)
	}
	if msg.Make != "Audi" || msg.Model != "TT" || msg.Mileage != 25400 {
		t.Errorf("unexpected payload: %+v", msg)
	}
	if msg.Winner != nil {
		t.Errorf("winner = %v, want nil", *msg.Winner)
	}

	item := msg.ToItem()
	if item.ID != msg.ID || item.Status != "Live" {
		t.Errorf("unexpected mapped item: %+v", item)
	}
	if item.CreatedAt.IsZero() || item.AuctionEnd.IsZero() {
		t.Errorf("dates were not parsed: %+v", item)
	}
}

func TestDecodeEnvelopeRawPayloadFallback(t *testing.T) {
	body := []byte(`{"id":"abc","auctionId":"abc","amount":100,"bidStatus":"Accepted"}`)
	typeName, payload, err := model.DecodeEnvelope(body)
	if err != nil {
		t.Fatalf("DecodeEnvelope: %v", err)
	}
	if typeName != "" {
		t.Fatalf("typeName = %q, want empty", typeName)
	}
	if string(payload) != string(body) {
		t.Fatalf("payload = %s, want original body", payload)
	}
}

func TestDecodeEnvelopeNullMessageFallsBackToBody(t *testing.T) {
	body := []byte(`{"messageId":"x","messageType":["urn:message:Contracts:AuctionDeleted"],"message":null}`)
	typeName, payload, err := model.DecodeEnvelope(body)
	if err != nil {
		t.Fatalf("DecodeEnvelope: %v", err)
	}
	if typeName != "AuctionDeleted" {
		t.Fatalf("typeName = %q", typeName)
	}
	if string(payload) != string(body) {
		t.Fatalf("payload = %s, want original body", payload)
	}
}
