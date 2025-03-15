package server

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/pprof"
	"strconv"
	"time"

	"memory-cache/cache"
)

type Server struct {
	cache   *cache.Cache
	monitor *cache.Monitor
	server  *http.Server
	port    int
}

func NewServer(cache *cache.Cache, monitor *cache.Monitor, port int) *Server {
	return &Server{
		cache:   cache,
		monitor: monitor,
		port:    port,
	}
}

func (s *Server) Start() error {
	mux := http.NewServeMux()

	s.registerHandlers(mux)

	s.server = &http.Server{
		Addr:    fmt.Sprintf(":%d", s.port),
		Handler: mux,
	}

	fmt.Printf("Starting cache inspection server on port %d\n", s.port)
	fmt.Printf("Available endpoints:\n")
	fmt.Printf("  http://localhost:%d/stats - Cache statistics\n", s.port)
	fmt.Printf("  http://localhost:%d/cache/keys - All cache keys\n", s.port)
	fmt.Printf("  http://localhost:%d/cache/get?key=<key> - Get cache value\n", s.port)
	fmt.Printf("  http://localhost:%d/cache/set?key=<key>&value=<value>&ttl=<seconds> - Set cache value\n", s.port)
	fmt.Printf("  http://localhost:%d/cache/delete?key=<key> - Delete cache value\n", s.port)
	fmt.Printf("  http://localhost:%d/cache/clear - Clear all cache\n", s.port)
	fmt.Printf("  http://localhost:%d/debug/vars - expvar metrics\n", s.port)
	fmt.Printf("  http://localhost:%d/debug/pprof/ - pprof profiling\n", s.port)

	return s.server.ListenAndServe()
}

func (s *Server) Stop(ctx context.Context) error {
	return s.server.Shutdown(ctx)
}

func (s *Server) registerHandlers(mux *http.ServeMux) {
	mux.HandleFunc("/stats", s.handleStats)

	mux.HandleFunc("/cache/keys", s.handleGetKeys)
	mux.HandleFunc("/cache/get", s.handleGet)
	mux.HandleFunc("/cache/set", s.handleSet)
	mux.HandleFunc("/cache/delete", s.handleDelete)
	mux.HandleFunc("/cache/clear", s.handleClear)
	mux.HandleFunc("/cache/exists", s.handleExists)

	mux.HandleFunc("/health", s.handleHealth)

	mux.HandleFunc("/", s.handleIndex)

	mux.HandleFunc("/debug/pprof/", pprof.Index)
	mux.HandleFunc("/debug/pprof/cmdline", pprof.Cmdline)
	mux.HandleFunc("/debug/pprof/profile", pprof.Profile)
	mux.HandleFunc("/debug/pprof/symbol", pprof.Symbol)
	mux.HandleFunc("/debug/pprof/trace", pprof.Trace)

}

func (s *Server) handleStats(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
		return
	}

	stats := s.monitor.GetDetailedStats()

	w.Header().Set("Content-Type", "application/json")
	if err := json.NewEncoder(w).Encode(stats); err != nil {
		http.Error(w, "Failed to encode stats", http.StatusInternalServerError)
		return
	}
}

func (s *Server) handleGetKeys(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
		return
	}

	keys := s.cache.GetKeys()

	w.Header().Set("Content-Type", "application/json")
	if err := json.NewEncoder(w).Encode(map[string]interface{}{
		"keys":  keys,
		"count": len(keys),
	}); err != nil {
		http.Error(w, "Failed to encode keys", http.StatusInternalServerError)
		return
	}
}

func (s *Server) handleGet(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
		return
	}

	key := r.URL.Query().Get("key")
	if key == "" {
		http.Error(w, "Missing key parameter", http.StatusBadRequest)
		return
	}

	value, exists := s.cache.Get(key)
	if !exists {
		http.Error(w, "Key not found", http.StatusNotFound)
		return
	}

	w.Header().Set("Content-Type", "application/json")
	if err := json.NewEncoder(w).Encode(map[string]interface{}{
		"key":   key,
		"value": value,
		"found": true,
	}); err != nil {
		http.Error(w, "Failed to encode value", http.StatusInternalServerError)
		return
	}
}

func (s *Server) handleSet(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost && r.Method != http.MethodPut {
		http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
		return
	}

	key := r.URL.Query().Get("key")
	value := r.URL.Query().Get("value")
	ttlStr := r.URL.Query().Get("ttl")

	if key == "" {
		http.Error(w, "Missing key parameter", http.StatusBadRequest)
		return
	}

	if value == "" {
		http.Error(w, "Missing value parameter", http.StatusBadRequest)
		return
	}

	var ttl time.Duration
	if ttlStr != "" {
		seconds, err := strconv.Atoi(ttlStr)
		if err != nil {
			http.Error(w, "Invalid TTL parameter", http.StatusBadRequest)
			return
		}
		ttl = time.Duration(seconds) * time.Second
	}

	if err := s.cache.Set(key, value, ttl); err != nil {
		http.Error(w, fmt.Sprintf("Failed to set value: %v", err), http.StatusInternalServerError)
		return
	}

	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(map[string]interface{}{
		"success": true,
		"key":     key,
		"value":   value,
		"ttl":     ttl.String(),
	})
}

func (s *Server) handleDelete(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodDelete {
		http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
		return
	}

	key := r.URL.Query().Get("key")
	if key == "" {
		http.Error(w, "Missing key parameter", http.StatusBadRequest)
		return
	}

	deleted := s.cache.Delete(key)

	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(map[string]interface{}{
		"deleted": deleted,
		"key":     key,
	})
}

func (s *Server) handleClear(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost && r.Method != http.MethodDelete {
		http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
		return
	}

	s.cache.Clear()

	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(map[string]interface{}{
		"success": true,
		"message": "Cache cleared",
	})
}

func (s *Server) handleExists(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
		return
	}

	key := r.URL.Query().Get("key")
	if key == "" {
		http.Error(w, "Missing key parameter", http.StatusBadRequest)
		return
	}

	exists := s.cache.Exists(key)

	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(map[string]interface{}{
		"key":    key,
		"exists": exists,
	})
}

func (s *Server) handleHealth(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
		return
	}

	stats := s.cache.Stats()

	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(map[string]interface{}{
		"status":       "healthy",
		"timestamp":    time.Now().Unix(),
		"cache_size":   stats.Size,
		"memory_usage": stats.MemoryUsage,
	})
}

func (s *Server) handleIndex(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
		return
	}

	endpoints := map[string]string{
		"GET /stats":           "Cache statistics",
		"GET /cache/keys":      "List all cache keys",
		"GET /cache/get":       "Get value by key",
		"POST /cache/set":      "Set cache value",
		"DELETE /cache/delete": "Delete cache value",
		"POST /cache/clear":    "Clear all cache",
		"GET /cache/exists":    "Check key existence",
		"GET /health":          "Health check",
		"GET /debug/vars":      "Expvar metrics",
		"GET /debug/pprof/":    "Performance profiling",
	}

	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(map[string]interface{}{
		"service":   "Memory Cache API",
		"endpoints": endpoints,
	})
}
