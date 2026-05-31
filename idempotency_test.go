package idempotency

import (
    "context"
    "errors"
    "sync"
    "testing"
    "time"
)

func TestMemoryStorageGetSet(t *testing.T) {
    storage := NewMemoryStorage()
    ctx := context.Background()
    key := "test-key-1"
    response := []byte(`{"status":"ok"}`)
    ttl := 1 * time.Hour

    // Set the key
    err := storage.Set(ctx, key, response, ttl)
    if err != nil {
        t.Fatalf("Failed to set: %v", err)
    }

    // Get the key
    retrieved, found, err := storage.Get(ctx, key)
    if err != nil {
        t.Fatalf("Failed to get: %v", err)
    }

    if !found {
        t.Errorf("Expected key to be found")
    }

    if string(retrieved) != string(response) {
        t.Errorf("Expected %s, got %s", response, retrieved)
    }
}

func TestMemoryStorageExpiration(t *testing.T) {
    storage := NewMemoryStorage()
    ctx := context.Background()
    key := "expiring-key"
    response := []byte(`{"status":"ok"}`)
    ttl := 10 * time.Millisecond

    // Set with short TTL
    err := storage.Set(ctx, key, response, ttl)
    if err != nil {
        t.Fatalf("Failed to set: %v", err)
    }

    // Should be found immediately
    _, found, _ := storage.Get(ctx, key)
    if !found {
        t.Errorf("Key should be found before expiration")
    }

    // Wait for expiration
    time.Sleep(20 * time.Millisecond)

    // Should be expired now
    _, found, _ = storage.Get(ctx, key)
    if found {
        t.Errorf("Key should have expired")
    }
}

func TestManagerValidateKey(t *testing.T) {
    config := DefaultConfiguration()
    storage := NewMemoryStorage()
    manager := NewManager(storage, config)

    tests := []struct {
        name      string
        key       string
        shouldErr bool
    }{
        {"valid key", "user-123-action", false},
        {"empty key", "", true},
        {"long key", string(make([]byte, 300)), true},
    }

    for _, testCase := range tests {
        t.Run(testCase.name, func(t *testing.T) {
            err := manager.ValidateKey(testCase.key)
            if testCase.shouldErr && err == nil {
                t.Errorf("Expected error but got none")
            }
            if !testCase.shouldErr && err != nil {
                t.Errorf("Expected no error but got: %v", err)
            }
        })
    }
}

func TestManagerGetOrCreate(t *testing.T) {
    config := DefaultConfiguration()
    storage := NewMemoryStorage()
    manager := NewManager(storage, config)
    ctx := context.Background()
    key := "create-test-key"

    operationCount := 0
    operation := func() (interface{}, error) {
        operationCount++
        return map[string]string{"status": "created", "id": "123"}, nil
    }

    // First call should execute the operation
    response, fromCache, err := manager.GetOrCreate(ctx, key, operation)
    if err != nil {
        t.Fatalf("Unexpected error: %v", err)
    }

    if fromCache {
        t.Errorf("First call should not come from cache")
    }

    if operationCount != 1 {
        t.Errorf("Expected operation to be executed once, got %d", operationCount)
    }

    // Second call should return cached response
    response2, fromCache, err := manager.GetOrCreate(ctx, key, operation)
    if err != nil {
        t.Fatalf("Unexpected error: %v", err)
    }

    if !fromCache {
        t.Errorf("Second call should come from cache")
    }

    if operationCount != 1 {
        t.Errorf("Operation should not be executed again, got %d", operationCount)
    }

    if string(response) != string(response2) {
        t.Errorf("Cached response should match original")
    }
}

func TestManagerGetOrCreateWithError(t *testing.T) {
    config := DefaultConfiguration()
    storage := NewMemoryStorage()
    manager := NewManager(storage, config)
    ctx := context.Background()
    key := "error-test-key"

    expectedError := errors.New("operation failed")
    operationCount := 0

    operation := func() (interface{}, error) {
        operationCount++
        return nil, expectedError
    }

    // Operation fails, should not cache
    _, fromCache, err := manager.GetOrCreate(ctx, key, operation)
    if err != expectedError {
        t.Errorf("Expected %v, got %v", expectedError, err)
    }

    if fromCache {
        t.Errorf("Failed operation should not be cached")
    }

    if operationCount != 1 {
        t.Errorf("Expected operation to be executed once, got %d", operationCount)
    }

    // Second call should execute again (not cached)
    _, fromCache, err = manager.GetOrCreate(ctx, key, operation)
    if err != expectedError {
        t.Errorf("Expected %v, got %v", expectedError, err)
    }

    if fromCache {
        t.Errorf("Failed operation should not be cached")
    }

    if operationCount != 2 {
        t.Errorf("Expected operation to be executed again, got %d", operationCount)
    }
}

func TestManagerDelete(t *testing.T) {
    config := DefaultConfiguration()
    storage := NewMemoryStorage()
    manager := NewManager(storage, config)
    ctx := context.Background()
    key := "delete-test-key"

    operation := func() (interface{}, error) {
        return map[string]string{"status": "ok"}, nil
    }

    // Create cached entry
    _, _, err := manager.GetOrCreate(ctx, key, operation)
    if err != nil {
        t.Fatalf("Unexpected error: %v", err)
    }

    // Delete the key
    err = manager.Delete(ctx, key)
    if err != nil {
        t.Fatalf("Failed to delete: %v", err)
    }

    // Should execute operation again (cache is gone)
    operationCount := 0
    newOperation := func() (interface{}, error) {
        operationCount++
        return map[string]string{"status": "ok"}, nil
    }

    _, fromCache, err := manager.GetOrCreate(ctx, key, newOperation)
    if err != nil {
        t.Fatalf("Unexpected error: %v", err)
    }

    if fromCache {
        t.Errorf("Should not come from cache after delete")
    }

    if operationCount != 1 {
        t.Errorf("Operation should be executed after delete")
    }
}

func TestConcurrentAccess(t *testing.T) {
    config := DefaultConfiguration()
    storage := NewMemoryStorage()
    manager := NewManager(storage, config)
    ctx := context.Background()
    key := "concurrent-key"

    operation := func() (interface{}, error) {
        time.Sleep(10 * time.Millisecond) // Simulate work
        return map[string]string{"status": "ok"}, nil
    }

    const goroutineCount = 50
    var waitGroup sync.WaitGroup

    for i := 0; i < goroutineCount; i++ {
        waitGroup.Add(1)
        go func() {
            defer waitGroup.Done()
            _, _, err := manager.GetOrCreate(ctx, key, operation)
            if err != nil {
                t.Errorf("Unexpected error: %v", err)
            }
        }()
    }

    waitGroup.Wait()

    // Only one goroutine should have executed the operation
    // The others should have gotten cached responses
    metrics := manager.GetMetrics()
    if metrics.Hits != int64(goroutineCount-1) {
        t.Errorf("Expected %d hits, got %d", goroutineCount-1, metrics.Hits)
    }

    if metrics.Stores != 1 {
        t.Errorf("Expected 1 store, got %d", metrics.Stores)
    }
}

func TestMetrics(t *testing.T) {
    config := DefaultConfiguration()
    storage := NewMemoryStorage()
    manager := NewManager(storage, config)
    ctx := context.Background()

    operation := func() (interface{}, error) {
        return map[string]string{"status": "ok"}, nil
    }

    // Create some cache hits and misses
    for i := 0; i < 5; i++ {
        key := "metric-test-" + string(rune('0'+i))
        manager.GetOrCreate(ctx, key, operation)
    }

    // Access existing keys for hits
    for i := 0; i < 3; i++ {
        key := "metric-test-0"
        manager.GetOrCreate(ctx, key, operation)
    }

    metrics := manager.GetMetrics()

    if metrics.Stores != 5 {
        t.Errorf("Expected 5 stores, got %d", metrics.Stores)
    }

    if metrics.Hits < 3 {
        t.Errorf("Expected at least 3 hits, got %d", metrics.Hits)
    }

    if metrics.Misses != 5 {
        t.Errorf("Expected 5 misses, got %d", metrics.Misses)
    }
}

func TestDifferentConfigurations(t *testing.T) {
    tests := []struct {
        name         string
        config       Configuration
        expectedTTL  time.Duration
    }{
        {"default", DefaultConfiguration(), 24 * time.Hour},
        {"short", ShortTTLConfiguration(), 1 * time.Hour},
        {"long", LongTTLConfiguration(), 7 * 24 * time.Hour},
    }

    for _, testCase := range tests {
        t.Run(testCase.name, func(t *testing.T) {
            storage := NewMemoryStorage()
            manager := NewManager(storage, testCase.config)

            if manager.configuration.DefaultTTL != testCase.expectedTTL {
                t.Errorf("Expected TTL %v, got %v", testCase.expectedTTL, manager.configuration.DefaultTTL)
            }
        })
    }
}