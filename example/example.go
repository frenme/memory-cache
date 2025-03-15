package main

import (
	"fmt"
	"time"

	"memory-cache/cache"
)

func main() {
	config := &cache.Config{
		MaxSize:         1000,
		MaxMemory:       10 * 1024 * 1024,
		DefaultTTL:      30 * time.Minute,
		CleanupInterval: time.Minute,
		EnableMetrics:   true,
	}

	c := cache.New(config)
	defer c.Close()

	monitor := cache.NewMonitor(c)

	fmt.Println("=== Memory Cache Example ===")

	demonstrateBasicOperations(c)

	demonstrateTTL(c)

	demonstratePoolEfficiency(c)

	demonstrateLRUEviction(c)

	fmt.Println("\n=== Final Statistics ===")
	monitor.PrintStats()
}

func demonstrateBasicOperations(c *cache.Cache) {
	fmt.Println("1. Basic Operations:")

	c.Set("user:123", map[string]string{
		"name":  "John Doe",
		"email": "john@example.com",
	}, 0)

	c.Set("config:database", map[string]interface{}{
		"host":     "localhost",
		"port":     5432,
		"database": "myapp",
		"ssl":      true,
	}, 0)

	c.Set("counter", 42, 0)
	c.Set("message", "Hello, World!", 0)

	if user, exists := c.Get("user:123"); exists {
		fmt.Printf("  User: %v\n", user)
	}

	if config, exists := c.Get("config:database"); exists {
		fmt.Printf("  Database config: %v\n", config)
	}

	fmt.Printf("  Key 'counter' exists: %t\n", c.Exists("counter"))
	fmt.Printf("  Key 'nonexistent' exists: %t\n", c.Exists("nonexistent"))

	deleted := c.Delete("message")
	fmt.Printf("  Deleted 'message': %t\n", deleted)

	fmt.Printf("  Cache size: %d items\n\n", len(c.GetKeys()))
}

func demonstrateTTL(c *cache.Cache) {
	fmt.Println("2. TTL (Time To Live) Demo:")

	c.Set("session:user123", "session_data", 3*time.Second)
	c.Set("temp:token", "auth_token", 5*time.Second)
	c.Set("permanent", "this_stays", 0) // без TTL

	fmt.Println("  Set items with TTL:")
	fmt.Println("    session:user123 (3s TTL)")
	fmt.Println("    temp:token (5s TTL)")
	fmt.Println("    permanent (no TTL)")

	time.Sleep(2 * time.Second)
	fmt.Println("\n  After 2 seconds:")
	checkKey(c, "session:user123")
	checkKey(c, "temp:token")
	checkKey(c, "permanent")

	time.Sleep(2 * time.Second)
	fmt.Println("\n  After 4 seconds total:")
	checkKey(c, "session:user123")
	checkKey(c, "temp:token")
	checkKey(c, "permanent")

	time.Sleep(2 * time.Second)
	fmt.Println("\n  After 6 seconds total:")
	checkKey(c, "session:user123")
	checkKey(c, "temp:token")
	checkKey(c, "permanent")

	fmt.Println()
}

func checkKey(c *cache.Cache, key string) {
	exists := c.Exists(key)
	fmt.Printf("    %s: %t\n", key, exists)
}

func demonstratePoolEfficiency(c *cache.Cache) {
	fmt.Println("3. sync.Pool Efficiency Demo:")

	start := time.Now()

	for i := 0; i < 1000; i++ {
		key := fmt.Sprintf("bulk:item:%d", i)
		value := fmt.Sprintf("bulk_value_%d", i)
		c.Set(key, value, time.Minute)
	}

	insertTime := time.Since(start)
	fmt.Printf("  Inserted 1000 items in %v\n", insertTime)

	start = time.Now()
	hits := 0

	for i := 0; i < 1000; i++ {
		key := fmt.Sprintf("bulk:item:%d", i)
		if _, exists := c.Get(key); exists {
			hits++
		}
	}

	readTime := time.Since(start)
	fmt.Printf("  Read 1000 items in %v (hit rate: %d/%d)\n", readTime, hits, 1000)

	start = time.Now()
	deleted := 0

	for i := 0; i < 500; i++ {
		key := fmt.Sprintf("bulk:item:%d", i)
		if c.Delete(key) {
			deleted++
		}
	}

	deleteTime := time.Since(start)
	fmt.Printf("  Deleted %d items in %v\n", deleted, deleteTime)
	fmt.Printf("  Objects returned to pool for reuse\n\n")
}

func demonstrateLRUEviction(c *cache.Cache) {
	fmt.Println("4. LRU Eviction Demo:")

	smallConfig := &cache.Config{
		MaxSize:         5,
		MaxMemory:       1024 * 1024, // 1MB
		DefaultTTL:      time.Hour,
		CleanupInterval: time.Minute,
		EnableMetrics:   true,
	}

	smallCache := cache.New(smallConfig)
	defer smallCache.Close()

	fmt.Printf("  Created cache with max size: %d\n", smallConfig.MaxSize)

	for i := 1; i <= 5; i++ {
		key := fmt.Sprintf("lru:%d", i)
		value := fmt.Sprintf("value_%d", i)
		smallCache.Set(key, value, 0)
		fmt.Printf("    Added %s\n", key)
	}

	fmt.Printf("  Cache full with keys: %v\n", smallCache.GetKeys())

	smallCache.Get("lru:2")
	smallCache.Get("lru:4")
	fmt.Println("  Accessed lru:2 and lru:4 (moved to front)")

	smallCache.Set("lru:6", "value_6", 0)
	fmt.Println("  Added lru:6")

	fmt.Printf("  Cache after eviction: %v\n", smallCache.GetKeys())
	fmt.Printf("  lru:1 should be evicted (least recently used)\n")

	stats := smallCache.Stats()
	fmt.Printf("  Evictions: %d\n\n", stats.Evictions)
}

func demonstrateMemoryAwareness(c *cache.Cache) {
	fmt.Println("5. Memory-Aware Operations:")

	largeData := make([]byte, 1024*100)
	for i := range largeData {
		largeData[i] = byte(i % 256)
	}

	c.Set("large:data1", largeData, 0)
	c.Set("large:data2", largeData, 0)

	stats := c.Stats()
	fmt.Printf("  Memory usage after adding large objects: %d bytes\n", stats.MemoryUsage)
	fmt.Printf("  Memory usage percentage: %.2f%%\n", stats.MemoryUsagePercent())

	c.Delete("large:data1")
	c.Delete("large:data2")

	stats = c.Stats()
	fmt.Printf("  Memory usage after cleanup: %d bytes\n\n", stats.MemoryUsage)
}

func exampleWebApplicationIntegration() {
	fmt.Println("6. Web Application Integration Example:")

	appCache := cache.New(&cache.Config{
		MaxSize:         10000,
		MaxMemory:       50 * 1024 * 1024,
		DefaultTTL:      time.Hour,
		CleanupInterval: 15 * time.Minute,
		EnableMetrics:   true,
	})
	defer appCache.Close()

	userID := "user:12345"
	userData := map[string]interface{}{
		"id":    12345,
		"name":  "Alice Johnson",
		"email": "alice@example.com",
		"roles": []string{"user", "premium"},
		"preferences": map[string]interface{}{
			"theme":    "dark",
			"language": "en",
		},
	}

	appCache.Set(userID, userData, 30*time.Minute)

	apiKey := "api:products:category:electronics"
	apiResponse := []map[string]interface{}{
		{"id": 1, "name": "Laptop", "price": 999.99},
		{"id": 2, "name": "Mouse", "price": 29.99},
		{"id": 3, "name": "Keyboard", "price": 79.99},
	}

	appCache.Set(apiKey, apiResponse, 5*time.Minute)

	if cachedUser, exists := appCache.Get(userID); exists {
		fmt.Printf("  Loaded user from cache: %v\n", cachedUser)
	}

	if cachedAPI, exists := appCache.Get(apiKey); exists {
		fmt.Printf("  Loaded API response from cache: %d products\n", len(cachedAPI.([]map[string]interface{})))
	}

	fmt.Printf("  Cache hit rate: %.2f%%\n", appCache.Stats().HitRate())
}
