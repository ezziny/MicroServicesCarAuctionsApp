# syntax=docker/dockerfile:1

FROM golang:1.24-alpine AS build
WORKDIR /src

COPY go.mod go.sum ./
RUN go mod download

COPY . .
RUN CGO_ENABLED=0 GOOS=linux go build -trimpath -ldflags="-s -w" -o /out/searchservice ./cmd/searchservice

FROM alpine:3.21
RUN apk add --no-cache ca-certificates

COPY --from=build /out/searchservice /searchservice

# The service listens on :80 by default (ASPNETCORE_URLS/PORT can override).
EXPOSE 80
ENTRYPOINT ["/searchservice"]
