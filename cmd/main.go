package main

import (
	"context"
	"flag"
	"fmt"
	"log"
	"os"
	"os/signal"
	"strconv"
	"strings"
	"syscall"
	"time"

	"memory-cache/cache"
	"memory-cache/server"
)

var (
	port            = flag.Int("port", 8080, "HTTP server port")
	maxSize         = flag.Int("max-size", 10000, "Maximum number of cache items")
	maxMemory       = flag.String("max-memory", "100MB", "Maximum memory usage (e.g., 100MB, 1GB)")
	defaultTTL      = flag.Duration("default-ttl", time.Hour, "Default TTL for cache items")
	cleanupInterval = flag.Duration("cleanup-interval", 5*time.Minute, "Cleanup interval for expired items")
	enableMetrics   = flag.Bool("metrics", true, "Enable metrics collection")
	interactive     = flag.Bool("interactive", false, "Enable interactive CLI mode")
	benchmark       = flag.Bool("benchmark", false, "Run benchmark tests")
)

func main() {
	flag.Parse()

	maxMemoryBytes, err := parseMemorySize(*maxMemory)
	if err != nil {
		log.Fatalf("Invalid max-memory format: %v", err)
	}

	config := &cache.Config{
		MaxSize:         *maxSize,
		MaxMemory:       maxMemoryBytes,
		DefaultTTL:      *defaultTTL,
		CleanupInterval: *cleanupInterval,
		EnableMetrics:   *enableMetrics,
	}

	c := cache.New(config)
	defer c.Close()

	monitor := cache.NewMonitor(c)

	fmt.Printf("Memory Cache Server\n")
	fmt.Printf("==================\n")
	fmt.Printf("Max Items: %d\n", config.MaxSize)
	fmt.Printf("Max Memory: %s\n", formatBytes(config.MaxMemory))
	fmt.Printf("Default TTL: %v\n", config.DefaultTTL)
	fmt.Printf("Cleanup Interval: %v\n", config.CleanupInterval)
	fmt.Printf("Metrics Enabled: %v\n", config.EnableMetrics)
	fmt.Printf("\n")

	if *benchmark {
		runBenchmark(c)
		return
	}

	if *interactive {
		runInteractiveCLI(c, monitor)
		return
	}

	srv := server.NewServer(c, monitor, *port)

	go func() {
		if err := srv.Start(); err != nil {
			log.Printf("Server stopped: %v", err)
		}
	}()

	populateDemoData(c)

	waitForShutdown(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()

		fmt.Println("\nShutting down server...")
		if err := srv.Stop(ctx); err != nil {
			log.Printf("Server shutdown error: %v", err)
		}
	})
}

func parseMemorySize(size string) (int64, error) {
	size = strings.ToUpper(strings.TrimSpace(size))

	var multiplier int64 = 1
	var numStr string

	if strings.HasSuffix(size, "GB") {
		multiplier = 1024 * 1024 * 1024
		numStr = strings.TrimSuffix(size, "GB")
	} else if strings.HasSuffix(size, "MB") {
		multiplier = 1024 * 1024
		numStr = strings.TrimSuffix(size, "MB")
	} else if strings.HasSuffix(size, "KB") {
		multiplier = 1024
		numStr = strings.TrimSuffix(size, "KB")
	} else if strings.HasSuffix(size, "B") {
		numStr = strings.TrimSuffix(size, "B")
	} else {
		numStr = size
	}

	num, err := strconv.ParseInt(numStr, 10, 64)
	if err != nil {
		return 0, err
	}

	return num * multiplier, nil
}

func formatBytes(bytes int64) string {
	const unit = 1024
	if bytes < unit {
		return fmt.Sprintf("%d B", bytes)
	}
	div, exp := int64(unit), 0
	for n := bytes / unit; n >= unit; n /= unit {
		div *= unit
		exp++
	}
	return fmt.Sprintf("%.1f %cB", float64(bytes)/float64(div), "KMGTPE"[exp])
}

func populateDemoData(c *cache.Cache) {
	fmt.Println("Populating cache with demo data...")

	demoData := map[string]interface{}{
		"user:1":      map[string]string{"name": "John Doe", "email": "john@example.com"},
		"user:2":      map[string]string{"name": "Jane Smith", "email": "jane@example.com"},
		"config:app":  map[string]interface{}{"debug": true, "version": "1.0.0"},
		"stats:daily": []int{100, 150, 200, 175, 225},
		"message":     "Hello, World!",
		"pi":          3.14159,
		"active":      true,
	}

	for key, value := range demoData {
		if err := c.Set(key, value, 0); err != nil {
			log.Printf("Failed to set demo data for key %s: %v", key, err)
		}
	}

	c.Set("temp:session", "temporary_session_data", 10*time.Minute)
	c.Set("temp:token", "auth_token_123", 5*time.Minute)

	fmt.Printf("Demo data loaded. Cache now contains %d items.\n", len(c.GetKeys()))
}

func runInteractiveCLI(c *cache.Cache, monitor *cache.Monitor) {
	fmt.Println("Interactive CLI Mode")
	fmt.Println("Commands: get <key>, set <key> <value> [ttl], delete <key>, keys, stats, clear, help, quit")
	fmt.Print("\n> ")

	for {
		var input string
		if _, err := fmt.Scanln(&input); err != nil {
			continue
		}

		parts := strings.Fields(input)
		if len(parts) == 0 {
			fmt.Print("> ")
			continue
		}

		cmd := strings.ToLower(parts[0])

		switch cmd {
		case "get":
			if len(parts) < 2 {
				fmt.Println("Usage: get <key>")
			} else {
				if value, exists := c.Get(parts[1]); exists {
					fmt.Printf("Value: %v\n", value)
				} else {
					fmt.Println("Key not found")
				}
			}

		case "set":
			if len(parts) < 3 {
				fmt.Println("Usage: set <key> <value> [ttl_seconds]")
			} else {
				var ttl time.Duration
				if len(parts) > 3 {
					if seconds, err := strconv.Atoi(parts[3]); err == nil {
						ttl = time.Duration(seconds) * time.Second
					}
				}
				if err := c.Set(parts[1], parts[2], ttl); err != nil {
					fmt.Printf("Error: %v\n", err)
				} else {
					fmt.Println("Value set successfully")
				}
			}

		case "delete":
			if len(parts) < 2 {
				fmt.Println("Usage: delete <key>")
			} else {
				if c.Delete(parts[1]) {
					fmt.Println("Key deleted successfully")
				} else {
					fmt.Println("Key not found")
				}
			}

		case "keys":
			keys := c.GetKeys()
			fmt.Printf("Keys (%d): %v\n", len(keys), keys)

		case "stats":
			monitor.PrintStats()

		case "clear":
			c.Clear()
			fmt.Println("Cache cleared")

		case "help":
			fmt.Println("Available commands:")
			fmt.Println("  get <key>              - Get value by key")
			fmt.Println("  set <key> <value> [ttl] - Set value with optional TTL in seconds")
			fmt.Println("  delete <key>           - Delete key")
			fmt.Println("  keys                   - List all keys")
			fmt.Println("  stats                  - Show cache statistics")
			fmt.Println("  clear                  - Clear all cache")
			fmt.Println("  quit                   - Exit")

		case "quit", "exit":
			fmt.Println("Goodbye!")
			return

		default:
			fmt.Printf("Unknown command: %s. Type 'help' for available commands.\n", cmd)
		}

		fmt.Print("> ")
	}
}

func runBenchmark(c *cache.Cache) {
	fmt.Println("Running benchmark tests...")

	fmt.Print("Write performance test... ")
	start := time.Now()
	for i := 0; i < 100000; i++ {
		key := fmt.Sprintf("bench:key:%d", i)
		value := fmt.Sprintf("value_%d", i)
		c.Set(key, value, time.Hour)
	}
	writeTime := time.Since(start)
	fmt.Printf("%.2f ops/sec\n", 100000.0/writeTime.Seconds())

	fmt.Print("Read performance test... ")
	start = time.Now()
	hits := 0
	for i := 0; i < 100000; i++ {
		key := fmt.Sprintf("bench:key:%d", i)
		if _, exists := c.Get(key); exists {
			hits++
		}
	}
	readTime := time.Since(start)
	fmt.Printf("%.2f ops/sec (hit rate: %.2f%%)\n",
		100000.0/readTime.Seconds(),
		float64(hits)/1000.0)

	stats := c.Stats()
	fmt.Printf("\nBenchmark results:\n")
	fmt.Printf("Items in cache: %d\n", stats.Size)
	fmt.Printf("Memory usage: %s\n", formatBytes(stats.MemoryUsage))
	fmt.Printf("Hit rate: %.2f%%\n", stats.HitRate())
}

func waitForShutdown(cleanup func()) {
	sigChan := make(chan os.Signal, 1)
	signal.Notify(sigChan, syscall.SIGINT, syscall.SIGTERM)

	<-sigChan
	cleanup()
}
