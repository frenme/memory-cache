package cache

import (
	"sync"
	"time"
)

type CacheItem struct {
	Key       string
	Value     interface{}
	ExpiresAt time.Time
	LastUsed  time.Time
	Size      int64
	next      *CacheItem
	prev      *CacheItem
}

func (item *CacheItem) IsExpired() bool {
	return !item.ExpiresAt.IsZero() && time.Now().After(item.ExpiresAt)
}

func (item *CacheItem) Touch() {
	item.LastUsed = time.Now()
}

func (item *CacheItem) Reset() {
	item.Key = ""
	item.Value = nil
	item.ExpiresAt = time.Time{}
	item.LastUsed = time.Time{}
	item.Size = 0
	item.next = nil
	item.prev = nil
}

var ItemPool = sync.Pool{
	New: func() interface{} {
		return &CacheItem{}
	},
}

func NewCacheItem(key string, value interface{}, ttl time.Duration) *CacheItem {
	item := ItemPool.Get().(*CacheItem)
	item.Key = key
	item.Value = value
	item.LastUsed = time.Now()

	if ttl > 0 {
		item.ExpiresAt = time.Now().Add(ttl)
	}

	item.Size = calculateItemSize(key, value)
	return item
}

func ReleaseCacheItem(item *CacheItem) {
	item.Reset()
	ItemPool.Put(item)
}

func calculateItemSize(key string, value interface{}) int64 {
	size := int64(len(key))

	switch v := value.(type) {
	case string:
		size += int64(len(v))
	case []byte:
		size += int64(len(v))
	case int, int32, int64, float32, float64:
		size += 8
	default:
		size += 64
	}

	size += 64
	return size
}

type LRUList struct {
	mu     sync.RWMutex
	head   *CacheItem
	tail   *CacheItem
	length int
}

func NewLRUList() *LRUList {
	return &LRUList{}
}

func (l *LRUList) MoveToFront(item *CacheItem) {
	l.mu.Lock()
	defer l.mu.Unlock()

	if l.head == item {
		return
	}

	l.removeFromList(item)
	l.addToFront(item)
}

func (l *LRUList) AddToFront(item *CacheItem) {
	l.mu.Lock()
	defer l.mu.Unlock()

	l.addToFront(item)
	l.length++
}

func (l *LRUList) RemoveLast() *CacheItem {
	l.mu.Lock()
	defer l.mu.Unlock()

	if l.tail == nil {
		return nil
	}

	item := l.tail
	l.removeFromList(item)
	l.length--

	return item
}

func (l *LRUList) Remove(item *CacheItem) {
	l.mu.Lock()
	defer l.mu.Unlock()

	l.removeFromList(item)
	l.length--
}

func (l *LRUList) Len() int {
	l.mu.RLock()
	defer l.mu.RUnlock()
	return l.length
}

func (l *LRUList) addToFront(item *CacheItem) {
	item.next = l.head
	item.prev = nil

	if l.head != nil {
		l.head.prev = item
	} else {
		l.tail = item
	}

	l.head = item
}

func (l *LRUList) removeFromList(item *CacheItem) {
	if item.prev != nil {
		item.prev.next = item.next
	} else {
		l.head = item.next
	}

	if item.next != nil {
		item.next.prev = item.prev
	} else {
		l.tail = item.prev
	}

	item.next = nil
	item.prev = nil
}

func (l *LRUList) GetOldestItems(n int) []*CacheItem {
	l.mu.RLock()
	defer l.mu.RUnlock()

	if n <= 0 || l.length == 0 {
		return nil
	}

	if n > l.length {
		n = l.length
	}

	items := make([]*CacheItem, 0, n)
	current := l.tail

	for i := 0; i < n && current != nil; i++ {
		items = append(items, current)
		current = current.prev
	}

	return items
}

type Config struct {
	MaxSize         int
	MaxMemory       int64
	DefaultTTL      time.Duration
	CleanupInterval time.Duration
	EnableMetrics   bool
}

func DefaultConfig() *Config {
	return &Config{
		MaxSize:         10000,
		MaxMemory:       100 * 1024 * 1024,
		DefaultTTL:      time.Hour,
		CleanupInterval: time.Minute * 5,
		EnableMetrics:   true,
	}
}

type Stats struct {
	Hits        int64 `json:"hits"`
	Misses      int64 `json:"misses"`
	Evictions   int64 `json:"evictions"`
	Size        int64 `json:"size"`
	MemoryUsage int64 `json:"memory_usage"`
	MaxSize     int64 `json:"max_size"`
	MaxMemory   int64 `json:"max_memory"`
}

func (s Stats) HitRate() float64 {
	total := s.Hits + s.Misses
	if total == 0 {
		return 0
	}
	return float64(s.Hits) / float64(total) * 100
}

func (s Stats) MemoryUsagePercent() float64 {
	if s.MaxMemory == 0 {
		return 0
	}
	return float64(s.MemoryUsage) / float64(s.MaxMemory) * 100
}
