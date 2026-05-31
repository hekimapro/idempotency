package idempotency

import (
    "context"
    "sync"
    "time"
)

// MemoryStorage implements Storage using an in-memory map.
// Suitable for single-instance deployments or testing.
// Not recommended for production with multiple server instances.
type MemoryStorage struct {
    storage map[string]memoryEntry
    mutex   sync.RWMutex
}

type memoryEntry struct {
    response  []byte
    expiresAt time.Time
}

// NewMemoryStorage creates a new in-memory idempotency storage.
func NewMemoryStorage() *MemoryStorage {
    storage := &MemoryStorage{
        storage: make(map[string]memoryEntry),
    }

    // Start cleanup goroutine
    go storage.cleanup()

    return storage
}

// Get implements Storage.Get.
func (storage *MemoryStorage) Get(ctx context.Context, key string) ([]byte, bool, error) {
    storage.mutex.RLock()
    defer storage.mutex.RUnlock()

    entry, exists := storage.storage[key]
    if !exists {
        return nil, false, nil
    }

    // Check if expired
    if time.Now().After(entry.expiresAt) {
        return nil, false, nil
    }

    return entry.response, true, nil
}

// Set implements Storage.Set.
func (storage *MemoryStorage) Set(ctx context.Context, key string, responseBody []byte, ttl time.Duration) error {
    storage.mutex.Lock()
    defer storage.mutex.Unlock()

    storage.storage[key] = memoryEntry{
        response:  responseBody,
        expiresAt: time.Now().Add(ttl),
    }

    return nil
}

// Delete implements Storage.Delete.
func (storage *MemoryStorage) Delete(ctx context.Context, key string) error {
    storage.mutex.Lock()
    defer storage.mutex.Unlock()

    delete(storage.storage, key)
    return nil
}

// cleanup periodically removes expired entries.
func (storage *MemoryStorage) cleanup() {
    ticker := time.NewTicker(1 * time.Hour)
    defer ticker.Stop()

    for range ticker.C {
        storage.mutex.Lock()
        now := time.Now()
        for key, entry := range storage.storage {
            if now.After(entry.expiresAt) {
                delete(storage.storage, key)
            }
        }
        storage.mutex.Unlock()
    }
}