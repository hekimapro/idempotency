package main

import (
    "context"
    "encoding/json"
    "fmt"
    "net/http"
    "time"

    "github.com/hekimapro/idempotency"
)

func main() {
    fmt.Println("=== Idempotency Package Examples ===")

    exampleBasicUsage()
    exampleHTTPMiddleware()
    exampleDuplicateRequests()
    exampleErrorHandling()
    exampleMetrics()
    exampleDifferentTTLs()
    examplePaymentProcessing()
}

func exampleBasicUsage() {
    fmt.Println("1. Basic Idempotency Usage")
    fmt.Println("   -----------------------")

    storage := idempotency.NewMemoryStorage()
    config := idempotency.DefaultConfiguration()
    manager := idempotency.NewManager(storage, config)
    ctx := context.Background()

    // Simulate a payment processing operation
    paymentOperation := func() (interface{}, error) {
        fmt.Println("   Processing payment... (this should happen only once)")
        return map[string]interface{}{
            "transaction_id": "tx_12345",
            "status":         "completed",
            "amount":         99.95,
        }, nil
    }

    // First request - processes payment
    response1, fromCache, err := manager.GetOrCreate(ctx, "payment-key-001", paymentOperation)
    if err != nil {
        fmt.Printf("   Error: %v\n", err)
        return
    }

    fmt.Printf("   First request: fromCache=%v, response=%s\n", fromCache, string(response1))

    // Second request (duplicate) - returns cached response
    response2, fromCache, err := manager.GetOrCreate(ctx, "payment-key-001", paymentOperation)
    if err != nil {
        fmt.Printf("   Error: %v\n", err)
        return
    }

    fmt.Printf("   Second request: fromCache=%v, response=%s\n", fromCache, string(response2))
    fmt.Println()
}

func exampleHTTPMiddleware() {
    fmt.Println("2. HTTP Middleware Integration")
    fmt.Println("   ---------------------------")

    storage := idempotency.NewMemoryStorage()
    config := idempotency.DefaultConfiguration()
    manager := idempotency.NewManager(storage, config)

    // HTTP handler with idempotency
    createUserHandler := func(w http.ResponseWriter, r *http.Request, idempotencyKey string) {
        operation := func() (interface{}, error) {
            // In real code, this would create a user in the database
            return map[string]interface{}{
                "user_id": "usr_12345",
                "email":   "user@example.com",
                "status":  "created",
            }, nil
        }

        response, fromCache, err := manager.GetOrCreate(r.Context(), idempotencyKey, operation)
        if err != nil {
            http.Error(w, err.Error(), http.StatusInternalServerError)
            return
        }

        w.Header().Set("Content-Type", "application/json")
        w.Header().Set("X-Idempotent-Response", fmt.Sprintf("%v", fromCache))
        w.WriteHeader(http.StatusCreated)
        w.Write(response)
    }

    // Simulate requests with the same idempotency key
    idempotencyKey := "create-user-key-123"

    fmt.Println("   First request (creates user):")
    mockWriter := &mockResponseWriter{headers: make(http.Header)}
    mockRequest, _ := http.NewRequest("POST", "/api/users", nil)

    createUserHandler(mockWriter, mockRequest, idempotencyKey)
    fmt.Printf("      Status: %d, Headers: X-Idempotent-Response=%s\n",
        mockWriter.status, mockWriter.headers.Get("X-Idempotent-Response"))
    fmt.Printf("      Body: %s\n", string(mockWriter.body))

    fmt.Println("\n   Second request (cached response):")
    mockWriter2 := &mockResponseWriter{headers: make(http.Header)}

    createUserHandler(mockWriter2, mockRequest, idempotencyKey)
    fmt.Printf("      Status: %d, Headers: X-Idempotent-Response=%s\n",
        mockWriter2.status, mockWriter2.headers.Get("X-Idempotent-Response"))
    fmt.Printf("      Body: %s\n", string(mockWriter2.body))

    fmt.Println()
}

func exampleDuplicateRequests() {
    fmt.Println("3. Preventing Duplicate Processing")
    fmt.Println("   -------------------------------")

    storage := idempotency.NewMemoryStorage()
    config := idempotency.DefaultConfiguration()
    manager := idempotency.NewManager(storage, config)
    ctx := context.Background()

    // Simulate a charge operation
    chargeCount := 0
    chargeOperation := func() (interface{}, error) {
        chargeCount++
        return map[string]interface{}{
            "charge_id": fmt.Sprintf("ch_%d", chargeCount),
            "amount":    49.99,
            "status":    "succeeded",
        }, nil
    }

    // Simulate network retry with the same idempotency key
    idempotencyKey := "charge-order-456"

    for i := 1; i <= 3; i++ {
        response, fromCache, err := manager.GetOrCreate(ctx, idempotencyKey, chargeOperation)
        if err != nil {
            fmt.Printf("   Request %d: error - %v\n", i, err)
            continue
        }

        var result map[string]interface{}
        json.Unmarshal(response, &result)
        fmt.Printf("   Request %d: fromCache=%v, charge_id=%s\n",
            i, fromCache, result["charge_id"])
    }

    fmt.Printf("\n   Total charges processed: %d (should be 1)\n", chargeCount)
    fmt.Println()
}

func exampleErrorHandling() {
    fmt.Println("4. Error Handling")
    fmt.Println("   -------------")

    storage := idempotency.NewMemoryStorage()
    config := idempotency.DefaultConfiguration()
    manager := idempotency.NewManager(storage, config)
    ctx := context.Background()

    key := "error-test-key"

    // Operation that fails
    failingOperation := func() (interface{}, error) {
        return nil, fmt.Errorf("validation failed: invalid email")
    }

    // First attempt fails
    _, fromCache, err := manager.GetOrCreate(ctx, key, failingOperation)
    fmt.Printf("   First attempt: error=%v\n", err)

    // Second attempt should execute again (not cached because previous failed)
    _, fromCache, err = manager.GetOrCreate(ctx, key, failingOperation)
    fmt.Printf("   Second attempt: error=%v, fromCache=%v\n", err, fromCache)

    // Now a successful operation with same key would create cache
    successOperation := func() (interface{}, error) {
        return map[string]string{"status": "success"}, nil
    }

    response, fromCache, err := manager.GetOrCreate(ctx, key, successOperation)
    fmt.Printf("   Success operation: fromCache=%v, response=%s\n", fromCache, string(response))

    // Subsequent requests will use cache
    response, fromCache, err = manager.GetOrCreate(ctx, key, successOperation)
    fmt.Printf("   After success: fromCache=%v, response=%s\n", fromCache, string(response))

    fmt.Println()
}

func exampleMetrics() {
    fmt.Println("5. Metrics and Monitoring")
    fmt.Println("   ---------------------")

    storage := idempotency.NewMemoryStorage()
    config := idempotency.DefaultConfiguration()
    manager := idempotency.NewManager(storage, config)
    ctx := context.Background()

    operation := func() (interface{}, error) {
        return map[string]string{"status": "ok"}, nil
    }

    // Generate some traffic
    for i := 0; i < 10; i++ {
        key := fmt.Sprintf("metric-key-%d", i%3)
        manager.GetOrCreate(ctx, key, operation)
    }

    metrics := manager.GetMetrics()

    fmt.Println("   Idempotency Metrics:")
    fmt.Printf("      Hits: %d\n", metrics.Hits)
    fmt.Printf("      Misses: %d\n", metrics.Misses)
    fmt.Printf("      Stores: %d\n", metrics.Stores)
    fmt.Printf("      Expired: %d\n", metrics.Expired)
    fmt.Printf("      Store Errors: %d\n", metrics.StoreErrors)
    fmt.Printf("      Average Latency: %v\n", metrics.AverageLatency)

    fmt.Println()
}

func exampleDifferentTTLs() {
    fmt.Println("6. Different TTL Configurations")
    fmt.Println("   ----------------------------")

    ctx := context.Background()

    // Configuration for different use cases
    useCases := []struct {
        name        string
        config      idempotency.Configuration
        description string
    }{
        {"Payment Processing", idempotency.LongTTLConfiguration(), "Keep for 7 days"},
        {"API Requests", idempotency.DefaultConfiguration(), "Keep for 24 hours"},
        {"Short-lived Ops", idempotency.ShortTTLConfiguration(), "Keep for 1 hour"},
    }

    for _, useCase := range useCases {
        storage := idempotency.NewMemoryStorage()
        manager := idempotency.NewManager(storage, useCase.config)

        key := "test-" + useCase.name
        operation := func() (interface{}, error) {
            return map[string]string{"use_case": useCase.name}, nil
        }

        manager.GetOrCreate(ctx, key, operation)

        fmt.Printf("   %s: TTL=%v (%s)\n",
            useCase.name, useCase.config.DefaultTTL, useCase.description)
    }

    fmt.Println()
}

func examplePaymentProcessing() {
    fmt.Println("7. Real-World: Payment Processing")
    fmt.Println("   ------------------------------")

    storage := idempotency.NewMemoryStorage()
    config := idempotency.LongTTLConfiguration() // Keep for 7 days
    manager := idempotency.NewManager(storage, config)
    ctx := context.Background()

    // Simulate a payment charge with idempotency key
    type PaymentRequest struct {
        Amount      float64
        Currency    string
        Description string
    }

    processPayment := func(idempotencyKey string, payment PaymentRequest) {
        operation := func() (interface{}, error) {
            // In production, this would call Stripe, PayPal, etc.
            fmt.Printf("   💳 Charging %.2f %s: %s\n",
                payment.Amount, payment.Currency, payment.Description)

            return map[string]interface{}{
                "transaction_id": "tx_" + idempotencyKey[:8],
                "amount":         payment.Amount,
                "currency":       payment.Currency,
                "status":         "succeeded",
                "timestamp":      time.Now().Unix(),
            }, nil
        }

        response, fromCache, err := manager.GetOrCreate(ctx, idempotencyKey, operation)
        if err != nil {
            fmt.Printf("   ❌ Payment failed: %v\n", err)
            return
        }

        var result map[string]interface{}
        json.Unmarshal(response, &result)

        if fromCache {
            fmt.Printf("   🔄 Duplicate request - returning cached result\n")
        } else {
            fmt.Printf("   ✅ Payment processed successfully\n")
        }

        fmt.Printf("      Transaction ID: %s\n", result["transaction_id"])
        fmt.Printf("      Status: %s\n", result["status"])
    }

    // Create a payment
    payment := PaymentRequest{
        Amount:      99.95,
        Currency:    "USD",
        Description: "Enterprise License",
    }

    idempotencyKey := "payment-license-" + time.Now().Format("20060102")

    fmt.Println("\n   Customer submits payment form:")
    processPayment(idempotencyKey, payment)

    fmt.Println("\n   Network retry (user clicked submit twice):")
    processPayment(idempotencyKey, payment)

    fmt.Println("\n   Customer retries after 1 hour (same key):")
    time.Sleep(1 * time.Second) // Simulate time passing
    processPayment(idempotencyKey, payment)

    fmt.Println()
}

// mockResponseWriter implements http.ResponseWriter for testing
type mockResponseWriter struct {
    headers http.Header
    status  int
    body    []byte
}

func (writer *mockResponseWriter) Header() http.Header {
    if writer.headers == nil {
        writer.headers = make(http.Header)
    }
    return writer.headers
}

func (writer *mockResponseWriter) Write(data []byte) (int, error) {
    writer.body = append(writer.body, data...)
    return len(data), nil
}

func (writer *mockResponseWriter) WriteHeader(statusCode int) {
    writer.status = statusCode
}