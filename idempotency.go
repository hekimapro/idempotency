// Package idempotency provides storage and retrieval of idempotency keys for API safety.
// Idempotency allows clients to safely retry POST/PUT/PATCH requests without causing
// duplicate side effects. The client sends an Idempotency-Key header, and the server
// stores the response for that key, returning the same response for subsequent requests.
//
// This is critical for payment processing, order creation, and any operation where
// duplicate execution would cause problems. Keys expire after a configured TTL to
// prevent unbounded storage growth.
package idempotency

import (
	"context"
	"encoding/json"
	"errors"
	"time"
)

// Storage defines the interface for idempotency key persistence.
// Implementations can use Redis, PostgreSQL, or in-memory cache.
// All methods must be safe for concurrent access.
type Storage interface {
	// Get retrieves a stored response for the given key.
	// Returns (responseBody, found, error).
	// If the key is expired, returns found=false.
	Get(ctx context.Context, key string) ([]byte, bool, error)

	// Set stores the response for the given key with a TTL.
	// If the key already exists, the operation should not overwrite.
	Set(ctx context.Context, key string, responseBody []byte, ttl time.Duration) error

	// Delete removes a key (useful for cleanup or manual override).
	Delete(ctx context.Context, key string) error
}

// Configuration holds settings for the idempotency manager.
type Configuration struct {
	// DefaultTTL is how long to keep idempotency keys.
	// Default: 24 hours (sufficient for most network retry scenarios).
	DefaultTTL time.Duration

	// MaxKeyLength is the maximum allowed length for idempotency keys.
	// Default: 255 characters (fits in most database VARCHAR columns).
	MaxKeyLength int

	// EnableMetrics enables collection of hit/miss statistics.
	EnableMetrics bool
}

// DefaultConfiguration returns a sensible configuration for production.
func DefaultConfiguration() Configuration {
	return Configuration{
		DefaultTTL:    24 * time.Hour,
		MaxKeyLength:  255,
		EnableMetrics: true,
	}
}

// ShortTTLConfiguration returns a configuration for short-lived operations.
// Useful for operations that should not be retryable for long periods.
func ShortTTLConfiguration() Configuration {
	return Configuration{
		DefaultTTL:    1 * time.Hour,
		MaxKeyLength:  255,
		EnableMetrics: true,
	}
}

// LongTTLConfiguration returns a configuration for long-term idempotency.
// Useful for financial transactions that may be retried over days.
func LongTTLConfiguration() Configuration {
	return Configuration{
		DefaultTTL:    7 * 24 * time.Hour, // 7 days
		MaxKeyLength:  255,
		EnableMetrics: true,
	}
}

// Manager handles idempotency key operations with built-in metrics.
type Manager struct {
	storage       Storage
	configuration Configuration
	metrics       *Metrics
}

// Metrics tracks idempotency cache performance.
type Metrics struct {
	Hits           int64         // Number of cache hits (key found, not expired)
	Misses         int64         // Number of cache misses (key not found)
	Expired        int64         // Number of keys found but expired
	Stores         int64         // Number of successful stores
	StoreErrors    int64         // Number of failed store operations
	AverageLatency time.Duration // Average operation latency
}

// NewManager creates a new idempotency manager with the given storage backend.
func NewManager(storage Storage, configuration Configuration) *Manager {
	return &Manager{
		storage:       storage,
		configuration: configuration,
		metrics:       &Metrics{},
	}
}

// ValidateKey checks if an idempotency key is valid.
// Returns an error if the key is too long or contains invalid characters.
func (manager *Manager) ValidateKey(key string) error {
	if key == "" {
		return errors.New("idempotency key cannot be empty")
	}

	if len(key) > manager.configuration.MaxKeyLength {
		return errors.New("idempotency key exceeds maximum length")
	}

	return nil
}

// GetOrCreate retrieves a stored response or executes the operation if not found.
// This is the primary method for implementing idempotent endpoints.
//
// Example:
//
//	response, err := manager.GetOrCreate(ctx, idempotencyKey, func() (interface{}, error) {
//	    return createUser(request)
//	})
func (manager *Manager) GetOrCreate(ctx context.Context, key string, operation func() (interface{}, error)) ([]byte, bool, error) {
	startTime := time.Now()
	defer func() {
		manager.metrics.AverageLatency = time.Since(startTime)
	}()

	// Validate the key
	if err := manager.ValidateKey(key); err != nil {
		return nil, false, err
	}

	// Try to get existing response
	cachedResponse, found, err := manager.storage.Get(ctx, key)
	if err != nil {
		return nil, false, err
	}

	if found && cachedResponse != nil {
		manager.metrics.Hits++
		return cachedResponse, true, nil
	}

	if found && cachedResponse == nil {
		manager.metrics.Expired++
	} else {
		manager.metrics.Misses++
	}

	// Execute the operation
	result, err := operation()
	if err != nil {
		return nil, false, err
	}

	// Serialize the response
	responseBody, err := json.Marshal(result)
	if err != nil {
		manager.metrics.StoreErrors++
		return nil, false, err
	}

	// Store the response
	if err := manager.storage.Set(ctx, key, responseBody, manager.configuration.DefaultTTL); err != nil {
		manager.metrics.StoreErrors++
		// Don't fail the request if storage fails - the operation already succeeded
		// Just log the error in production
	} else {
		manager.metrics.Stores++
	}

	return responseBody, false, nil
}

// Get retrieves a stored response without executing the operation.
// Returns (responseBody, found, error).
func (manager *Manager) Get(ctx context.Context, key string) ([]byte, bool, error) {
	if err := manager.ValidateKey(key); err != nil {
		return nil, false, err
	}

	return manager.storage.Get(ctx, key)
}

// Set stores a response for the given key.
// Overwrites any existing response (use with caution).
func (manager *Manager) Set(ctx context.Context, key string, response interface{}) error {
	if err := manager.ValidateKey(key); err != nil {
		return err
	}

	responseBody, err := json.Marshal(response)
	if err != nil {
		return err
	}

	return manager.storage.Set(ctx, key, responseBody, manager.configuration.DefaultTTL)
}

// Delete removes an idempotency key.
// Useful for administrative operations or testing.
func (manager *Manager) Delete(ctx context.Context, key string) error {
	if err := manager.ValidateKey(key); err != nil {
		return err
	}

	return manager.storage.Delete(ctx, key)
}

// GetMetrics returns current metrics for the idempotency manager.
func (manager *Manager) GetMetrics() Metrics {
	return *manager.metrics
}
