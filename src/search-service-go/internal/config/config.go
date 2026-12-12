package config

import (
	"fmt"
	"net/url"
	"os"
	"strconv"
	"strings"
)

// Config holds runtime configuration for the Go SearchService.
// Environment variable names mirror the ones used by the .NET service so the
// same docker-compose environment can be reused during cutover.
type Config struct {
	MongoURI          string
	MongoDatabase     string
	AuctionServiceURL string
	RabbitHost        string
	RabbitUsername    string
	RabbitPassword    string
	RabbitVHost       string
	QueuePrefix       string
	ListenAddr        string
	SeedOnStartup     bool
}

func Load() (Config, error) {
	c := Config{
		MongoURI:          firstNonEmpty(os.Getenv("ConnectionStrings__MongoDb"), os.Getenv("MONGODB_URI")),
		MongoDatabase:     env("MongoDb__Database", "SearchDb"),
		AuctionServiceURL: strings.TrimRight(os.Getenv("AuctionServiceUrl"), "/"),
		RabbitHost:        env("RabbitMq__Host", "localhost"),
		RabbitUsername:    env("RabbitMq__Username", "guest"),
		RabbitPassword:    env("RabbitMq__Password", "guest"),
		RabbitVHost:       env("RabbitMq__VHost", "/"),
		QueuePrefix:       env("Consumer__QueuePrefix", "search"),
		SeedOnStartup:     envBool("Seed__Enabled", true),
	}

	if c.MongoURI == "" {
		return Config{}, fmt.Errorf("MongoDB connection string not found (set ConnectionStrings__MongoDb or MONGODB_URI)")
	}

	c.ListenAddr = listenAddr()
	return c, nil
}

// RabbitURI builds an amqp:// URI from the individual RabbitMQ settings.
func (c Config) RabbitURI() string {
	host := strings.TrimSpace(c.RabbitHost)
	host = strings.TrimPrefix(host, "amqp://")
	host = strings.TrimPrefix(host, "amqps://")
	if !hasPort(host) {
		host += ":5672"
	}

	vhost := c.RabbitVHost
	if vhost == "" {
		vhost = "/"
	}

	u := url.URL{
		Scheme: "amqp",
		User:   url.UserPassword(c.RabbitUsername, c.RabbitPassword),
		Host:   host,
		Path:   "/",
	}
	if vhost != "/" {
		u.Path = "/" + strings.Trim(vhost, "/")
	}
	return u.String()
}

func hasPort(host string) bool {
	// Strip an optional path before looking for the port separator.
	if i := strings.IndexByte(host, '/'); i >= 0 {
		host = host[:i]
	}
	return strings.Contains(host, ":")
}

// listenAddr resolves the listen address. It honours PORT first, then
// ASPNETCORE_URLS (e.g. http://+:80) and defaults to :80 like the container.
func listenAddr() string {
	if port := os.Getenv("PORT"); port != "" {
		return ":" + port
	}

	urls := os.Getenv("ASPNETCORE_URLS")
	if urls == "" {
		return ":80"
	}

	first := strings.TrimSpace(strings.Split(urls, ";")[0])
	if parsed, err := url.Parse(first); err == nil && parsed.Port() != "" {
		return ":" + parsed.Port()
	}

	// Fall back to manual parsing for values such as http://+:8080.
	if i := strings.LastIndexByte(first, ':'); i >= 0 {
		if port := strings.TrimRight(first[i+1:], "/"); port != "" {
			return ":" + port
		}
	}

	return ":80"
}

func env(key, def string) string {
	if v := strings.TrimSpace(os.Getenv(key)); v != "" {
		return v
	}
	return def
}

func envBool(key string, def bool) bool {
	v := strings.TrimSpace(os.Getenv(key))
	if v == "" {
		return def
	}
	b, err := strconv.ParseBool(v)
	if err != nil {
		return def
	}
	return b
}

func firstNonEmpty(values ...string) string {
	for _, v := range values {
		if strings.TrimSpace(v) != "" {
			return strings.TrimSpace(v)
		}
	}
	return ""
}
