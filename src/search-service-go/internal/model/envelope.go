package model

import (
	"encoding/json"
	"strings"
	"time"
)

// Envelope is the MassTransit message wrapper observed on the wire
// (content_type application/vnd.masstransit+json).
//
// Only the fields the consumer needs are modelled; unknown metadata is
// ignored on purpose so future MassTransit headers do not break ingestion.
type Envelope struct {
	MessageID          string          `json:"messageId"`
	MessageType        []string        `json:"messageType"`
	Message            json.RawMessage `json:"message"`
	SentTime           time.Time       `json:"sentTime"`
	SourceAddress      string          `json:"sourceAddress"`
	DestinationAddress string          `json:"destinationAddress"`
}

// DecodeEnvelope extracts the contract type name and the raw `message`
// payload. If the body is not an envelope (raw payload mode), it returns the
// whole body as payload and an empty type so callers can fall back to the
// queue's known contract.
func DecodeEnvelope(body []byte) (typeName string, payload json.RawMessage, err error) {
	var env Envelope
	if err := json.Unmarshal(body, &env); err != nil {
		return "", nil, err
	}

	if len(env.Message) > 0 && string(env.Message) != "null" {
		return contractName(env.MessageType), env.Message, nil
	}

	// No message wrapper: treat the body itself as the contract payload.
	return contractName(env.MessageType), body, nil
}

func contractName(messageTypes []string) string {
	if len(messageTypes) == 0 {
		return ""
	}
	// urn:message:Contracts:AuctionCreated -> AuctionCreated
	full := messageTypes[0]
	if i := strings.LastIndexByte(full, ':'); i >= 0 && i+1 < len(full) {
		return full[i+1:]
	}
	return full
}
