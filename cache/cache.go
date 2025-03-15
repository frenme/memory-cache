package cache

import (
	"context"
	"encoding/json"
	"expvar"
	"fmt"
	"runtime"
	"sync"
	"sync/atomic"
	"time"
)

type Cache struct {
	mu     sync.RWMutex
	items  map[string]*CacheItem
	lru    *LRUList
	config *Config

	hits        int64
	misses      int64
	evictions   int64
	size        int64
	memoryUsage int64

	ctx    context.Context
	cancel context.CancelFunc
	wg     sync.WaitGroup
}

func New(config *Config) *Cache {
	if config == nil {
		config = DefaultConfig()
	}

	ctx, cancel := context.WithCancel(context.Background())

	cache := &Cache{
		items:  make(map[string]*CacheItem),
		lru:    NewLRUList(),
		config: config,
		ctx:    ctx,
		cancel: cancel,
	}

	cache.wg.Add(1)
	go cache.cleanupExpired()

	return cache
}

func (c *Cache) Get(key string) (interface{}, bool) {
	c.mu.RLock()
	item, exists := c.items[key]
	c.mu.RUnlock()

	if !exists {
		atomic.AddInt64(&c.misses, 1)
		return nil, false
	}

	if item.IsExpired() {
		c.Delete(key)
		atomic.AddInt64(&c.misses, 1)
		return nil, false
	}

	item.Touch()
	c.lru.MoveToFront(item)

	atomic.AddInt64(&c.hits, 1)
	return item.Value, true
}

func (c *Cache) Set(key string, value interface{}, ttl time.Duration) error {
	if ttl == 0 {
		ttl = c.config.DefaultTTL
	}

	newItem := NewCacheItem(key, value, ttl)

	c.mu.Lock()
	defer c.mu.Unlock()

	if existingItem, exists := c.items[key]; exists {
		c.lru.Remove(existingItem)
		atomic.AddInt64(&c.memoryUsage, -existingItem.Size)
		ReleaseCacheItem(existingItem)
		atomic.AddInt64(&c.size, -1)
	}

	if err := c.evictIfNeeded(newItem.Size); err != nil {
		ReleaseCacheItem(newItem)
		return err
	}

	c.items[key] = newItem
	c.lru.AddToFront(newItem)
	atomic.AddInt64(&c.size, 1)
	atomic.AddInt64(&c.memoryUsage, newItem.Size)

	return nil
}

func (c *Cache) Delete(key string) bool {
	c.mu.Lock()
	defer c.mu.Unlock()

	item, exists := c.items[key]
	if !exists {
		return false
	}

	delete(c.items, key)
	c.lru.Remove(item)
	atomic.AddInt64(&c.size, -1)
	atomic.AddInt64(&c.memoryUsage, -item.Size)

	ReleaseCacheItem(item)
	return true
}

func (c *Cache) Clear() {
	c.mu.Lock()
	defer c.mu.Unlock()

	for _, item := range c.items {
		ReleaseCacheItem(item)
	}

	c.items = make(map[string]*CacheItem)
	c.lru = NewLRUList()
	atomic.StoreInt64(&c.size, 0)
	atomic.StoreInt64(&c.memoryUsage, 0)
}

func (c *Cache) Stats() Stats {
	c.mu.RLock()
	defer c.mu.RUnlock()

	return Stats{
		Hits:        atomic.LoadInt64(&c.hits),
		Misses:      atomic.LoadInt64(&c.misses),
		Evictions:   atomic.LoadInt64(&c.evictions),
		Size:        atomic.LoadInt64(&c.size),
		MemoryUsage: atomic.LoadInt64(&c.memoryUsage),
		MaxSize:     int64(c.config.MaxSize),
		MaxMemory:   c.config.MaxMemory,
	}
}

func (c *Cache) evictIfNeeded(newItemSize int64) error {
	currentSize := atomic.LoadInt64(&c.size)
	currentMemory := atomic.LoadInt64(&c.memoryUsage)

	needEviction := false
	if currentSize >= int64(c.config.MaxSize) {
		needEviction = true
	}
	if currentMemory+newItemSize > c.config.MaxMemory {
		needEviction = true
	}

	if !needEviction {
		return nil
	}

	itemsToEvict := 1
	if currentSize >= int64(c.config.MaxSize) {
		itemsToEvict = max(itemsToEvict, int(currentSize-int64(c.config.MaxSize)+1))
	}

	for i := 0; i < itemsToEvict; i++ {
		oldest := c.lru.RemoveLast()
		if oldest == nil {
			break
		}

		delete(c.items, oldest.Key)
		atomic.AddInt64(&c.size, -1)
		atomic.AddInt64(&c.memoryUsage, -oldest.Size)
		atomic.AddInt64(&c.evictions, 1)

		ReleaseCacheItem(oldest)

		if atomic.LoadInt64(&c.memoryUsage)+newItemSize <= c.config.MaxMemory {
			break
		}
	}

	return nil
}

func (c *Cache) cleanupExpired() {
	defer c.wg.Done()

	ticker := time.NewTicker(c.config.CleanupInterval)
	defer ticker.Stop()

	for {
		select {
		case <-c.ctx.Done():
			return
		case <-ticker.C:
			c.performCleanup()
		}
	}
}

func (c *Cache) performCleanup() {
	c.mu.Lock()
	defer c.mu.Unlock()

	expiredKeys := make([]string, 0)
	now := time.Now()

	for key, item := range c.items {
		if !item.ExpiresAt.IsZero() && now.After(item.ExpiresAt) {
			expiredKeys = append(expiredKeys, key)
		}
	}

	for _, key := range expiredKeys {
		if item, exists := c.items[key]; exists {
			delete(c.items, key)
			c.lru.Remove(item)
			atomic.AddInt64(&c.size, -1)
			atomic.AddInt64(&c.memoryUsage, -item.Size)
			ReleaseCacheItem(item)
		}
	}
}

func (c *Cache) Close() error {
	c.cancel()
	c.wg.Wait()
	c.Clear()
	return nil
}

func (c *Cache) GetKeys() []string {
	c.mu.RLock()
	defer c.mu.RUnlock()

	keys := make([]string, 0, len(c.items))
	for key := range c.items {
		keys = append(keys, key)
	}
	return keys
}

func (c *Cache) Exists(key string) bool {
	c.mu.RLock()
	item, exists := c.items[key]
	c.mu.RUnlock()

	if !exists {
		return false
	}

	return !item.IsExpired()
}

func max(a, b int) int {
	if a > b {
		return a
	}
	return b
}

type Monitor struct {
	cache     *Cache
	startTime time.Time
	mu        sync.RWMutex

	cacheStats   *expvar.Map
	systemStats  *expvar.Map
	runtimeStats *expvar.Map
}

func NewMonitor(cache *Cache) *Monitor {
	m := &Monitor{
		cache:        cache,
		startTime:    time.Now(),
		cacheStats:   expvar.NewMap("cache"),
		systemStats:  expvar.NewMap("system"),
		runtimeStats: expvar.NewMap("runtime"),
	}

	m.registerMetrics()
	go m.updateMetricsPeriodically()

	return m
}

func (m *Monitor) registerMetrics() {
	m.cacheStats.Set("hits", expvar.Func(func() interface{} {
		return m.cache.Stats().Hits
	}))

	m.cacheStats.Set("misses", expvar.Func(func() interface{} {
		return m.cache.Stats().Misses
	}))

	m.cacheStats.Set("evictions", expvar.Func(func() interface{} {
		return m.cache.Stats().Evictions
	}))

	m.cacheStats.Set("size", expvar.Func(func() interface{} {
		return m.cache.Stats().Size
	}))

	m.cacheStats.Set("memory_usage", expvar.Func(func() interface{} {
		return m.cache.Stats().MemoryUsage
	}))

	m.cacheStats.Set("hit_rate", expvar.Func(func() interface{} {
		stats := m.cache.Stats()
		total := stats.Hits + stats.Misses
		if total == 0 {
			return 0.0
		}
		return float64(stats.Hits) / float64(total) * 100
	}))

	m.cacheStats.Set("memory_usage_percent", expvar.Func(func() interface{} {
		stats := m.cache.Stats()
		if stats.MaxMemory == 0 {
			return 0.0
		}
		return float64(stats.MemoryUsage) / float64(stats.MaxMemory) * 100
	}))

	m.systemStats.Set("uptime_seconds", expvar.Func(func() interface{} {
		return time.Since(m.startTime).Seconds()
	}))

	m.systemStats.Set("current_timestamp", expvar.Func(func() interface{} {
		return time.Now().Unix()
	}))

	m.runtimeStats.Set("goroutines", expvar.Func(func() interface{} {
		return runtime.NumGoroutine()
	}))

	m.runtimeStats.Set("gc_runs", expvar.Func(func() interface{} {
		var ms runtime.MemStats
		runtime.ReadMemStats(&ms)
		return ms.NumGC
	}))

	m.runtimeStats.Set("alloc_bytes", expvar.Func(func() interface{} {
		var ms runtime.MemStats
		runtime.ReadMemStats(&ms)
		return ms.Alloc
	}))

	m.runtimeStats.Set("sys_bytes", expvar.Func(func() interface{} {
		var ms runtime.MemStats
		runtime.ReadMemStats(&ms)
		return ms.Sys
	}))

	m.runtimeStats.Set("heap_alloc_bytes", expvar.Func(func() interface{} {
		var ms runtime.MemStats
		runtime.ReadMemStats(&ms)
		return ms.HeapAlloc
	}))

	m.runtimeStats.Set("heap_objects", expvar.Func(func() interface{} {
		var ms runtime.MemStats
		runtime.ReadMemStats(&ms)
		return ms.HeapObjects
	}))
}

func (m *Monitor) updateMetricsPeriodically() {
	ticker := time.NewTicker(30 * time.Second)
	defer ticker.Stop()

	for range ticker.C {
		runtime.GC()
	}
}

func (m *Monitor) GetDetailedStats() map[string]interface{} {
	m.mu.RLock()
	defer m.mu.RUnlock()

	cacheStats := m.cache.Stats()

	var ms runtime.MemStats
	runtime.ReadMemStats(&ms)

	return map[string]interface{}{
		"cache": map[string]interface{}{
			"hits":                 cacheStats.Hits,
			"misses":               cacheStats.Misses,
			"evictions":            cacheStats.Evictions,
			"size":                 cacheStats.Size,
			"memory_usage":         cacheStats.MemoryUsage,
			"max_size":             cacheStats.MaxSize,
			"max_memory":           cacheStats.MaxMemory,
			"hit_rate":             m.calculateHitRate(cacheStats),
			"memory_usage_percent": m.calculateMemoryUsagePercent(cacheStats),
		},
		"system": map[string]interface{}{
			"uptime_seconds":    time.Since(m.startTime).Seconds(),
			"current_timestamp": time.Now().Unix(),
		},
		"runtime": map[string]interface{}{
			"goroutines":       runtime.NumGoroutine(),
			"gc_runs":          ms.NumGC,
			"alloc_bytes":      ms.Alloc,
			"sys_bytes":        ms.Sys,
			"heap_alloc_bytes": ms.HeapAlloc,
			"heap_objects":     ms.HeapObjects,
			"gc_pause_ns":      ms.PauseNs[(ms.NumGC+255)%256],
		},
	}
}

func (m *Monitor) calculateHitRate(stats Stats) float64 {
	total := stats.Hits + stats.Misses
	if total == 0 {
		return 0.0
	}
	return float64(stats.Hits) / float64(total) * 100
}

func (m *Monitor) calculateMemoryUsagePercent(stats Stats) float64 {
	if stats.MaxMemory == 0 {
		return 0.0
	}
	return float64(stats.MemoryUsage) / float64(stats.MaxMemory) * 100
}

func (m *Monitor) ExportJSON() ([]byte, error) {
	stats := m.GetDetailedStats()
	return json.MarshalIndent(stats, "", "  ")
}

func (m *Monitor) PrintStats() {
	stats := m.GetDetailedStats()

	fmt.Println("=== Cache Statistics ===")
	cache := stats["cache"].(map[string]interface{})
	fmt.Printf("Hits: %d\n", cache["hits"])
	fmt.Printf("Misses: %d\n", cache["misses"])
	fmt.Printf("Evictions: %d\n", cache["evictions"])
	fmt.Printf("Size: %d items\n", cache["size"])
	fmt.Printf("Memory Usage: %s (%.2f%%)\n",
		formatBytes(cache["memory_usage"].(int64)),
		cache["memory_usage_percent"].(float64))
	fmt.Printf("Hit Rate: %.2f%%\n", cache["hit_rate"].(float64))

	fmt.Println("\n=== Runtime Statistics ===")
	runtime := stats["runtime"].(map[string]interface{})
	fmt.Printf("Goroutines: %d\n", runtime["goroutines"])
	fmt.Printf("GC Runs: %d\n", runtime["gc_runs"])
	fmt.Printf("Allocated: %s\n", formatBytes(runtime["alloc_bytes"].(uint64)))
	fmt.Printf("System: %s\n", formatBytes(runtime["sys_bytes"].(uint64)))
	fmt.Printf("Heap: %s (%d objects)\n",
		formatBytes(runtime["heap_alloc_bytes"].(uint64)),
		runtime["heap_objects"])

	fmt.Println("\n=== System Statistics ===")
	system := stats["system"].(map[string]interface{})
	fmt.Printf("Uptime: %.2f seconds\n", system["uptime_seconds"].(float64))
}

func formatBytes(bytes interface{}) string {
	var b int64
	switch v := bytes.(type) {
	case int64:
		b = v
	case uint64:
		b = int64(v)
	default:
		return "unknown"
	}

	const unit = 1024
	if b < unit {
		return fmt.Sprintf("%d B", b)
	}
	div, exp := int64(unit), 0
	for n := b / unit; n >= unit; n /= unit {
		div *= unit
		exp++
	}
	return fmt.Sprintf("%.1f %cB", float64(b)/float64(div), "KMGTPE"[exp])
}
