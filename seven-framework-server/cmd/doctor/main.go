// Command doctor checks local development settings without bootstrapping the server.
package main

import (
	"context"
	"fmt"
	"io"
	"net"
	"os"
	"runtime"
	"strconv"
	"time"

	"github.com/CaixyPromise/seven-framework/seven-framework-server/internal/infrastructure/cache/redis"
	"github.com/CaixyPromise/seven-framework/seven-framework-server/internal/infrastructure/datasource"
	"github.com/CaixyPromise/seven-framework/seven-framework-server/internal/shared/config"
	amqp "github.com/rabbitmq/amqp091-go"
)

func main() {
	fmt.Println("✓ Build toolchain", runtime.Version())
	if len(os.Args) != 2 {
		fmt.Println("Run make doctor from the repository root.")
		os.Exit(2)
	}
	cfg, err := config.Load(os.Args[1])
	if err != nil {
		// Raw loader and connection errors can include credentials.
		fmt.Println("✗ Check local application.yaml and keys. For first use run scripts/dev/init-local.sh --help.")
		os.Exit(1)
	}
	fmt.Println("✓ Local configuration")
	if !check(cfg, os.Stdout) {
		os.Exit(1)
	}
}

func check(cfg config.Config, out io.Writer) bool {
	ok := true
	report := func(name string, passed bool, hint string) {
		if passed {
			fmt.Fprintln(out, "✓", name)
		} else {
			fmt.Fprintln(out, "✗", name, hint)
			ok = false
		}
	}
	listener, err := net.Listen("tcp", cfg.Address())
	report("API port "+strconv.Itoa(cfg.Server.Port), err == nil, "Check server.host or free the port.")
	if err == nil {
		listener.Close()
	}
	db, err := datasource.NewProvider(cfg.Datasource, nil)
	report("Database "+cfg.Datasource.Driver, err == nil && db.Configured(), "Check the server, database name and credentials.")
	if err == nil {
		db.Close()
	}
	if cfg.Cache.Redis.Enabled {
		ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		defer cancel()
		cache := redis.NewProvider(cfg.Cache.Redis)
		defer cache.Close()
		report("Redis", cache.Configured() && cache.Ping(ctx) == nil, "Check Redis and cache.redis settings.")
	}
	if cfg.RabbitMQ.Enabled {
		report("RabbitMQ port", reachable(cfg.RabbitMQ), "Check the broker address and port.")
	}
	return ok
}

func reachable(cfg config.RabbitMQConfig) bool {
	host, port := cfg.Host, cfg.Port
	if cfg.URL != "" {
		uri, err := amqp.ParseURI(cfg.URL)
		if err != nil {
			return false
		}
		host, port = uri.Host, uri.Port
	}
	conn, err := net.DialTimeout("tcp", net.JoinHostPort(host, strconv.Itoa(port)), 3*time.Second)
	if err != nil {
		return false
	}
	conn.Close()
	return true
}
