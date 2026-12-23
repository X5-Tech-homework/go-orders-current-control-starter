package main

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"strconv"
	"syscall"
	"time"

	"example.com/order-service/internal/handler"
	"example.com/order-service/internal/repository/memory"
	"example.com/order-service/internal/service"
	"example.com/order-service/internal/worker"
)

func main() {
	logger := slog.New(slog.NewJSONHandler(os.Stdout, nil))
	repository := memory.NewOrderRepository()
	orderService := service.NewOrderService(repository)
	workerCount := envIntOrDefault("WORKER_COUNT", 2)
	queueSize := envIntOrDefault("WORKER_QUEUE_SIZE", 32)
	pool := worker.New(workerCount, queueSize, logger, func(ctx context.Context, task worker.Task) {
		select {
		case <-time.After(100 * time.Millisecond):
		case <-ctx.Done():
		}
	})
	router := handler.NewRouterWithNotifier(orderService, logger, func(_ context.Context, id int64) {
		if err := pool.Submit(worker.Task{OrderID: id}); err != nil {
			logger.Warn("order notification skipped", slog.Int64("order_id", id), slog.Any("error", err))
		}
	})

	address := envOrDefault("HTTP_ADDR", ":8080")
	logger.Info("starting HTTP server", slog.String("address", address))

	server := &http.Server{
		Addr:    address,
		Handler: router,
	}

	serverErrors := make(chan error, 1)
	go func() { serverErrors <- server.ListenAndServe() }()

	signalCtx, stopSignals := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stopSignals()
	select {
	case <-signalCtx.Done():
		logger.Info("shutdown started")
	case err := <-serverErrors:
		if !errors.Is(err, http.ErrServerClosed) {
			logger.Error("HTTP server stopped", slog.String("error", err.Error()))
			pool.Stop(context.Background())
			os.Exit(1)
		}
	}

	shutdownCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := server.Shutdown(shutdownCtx); err != nil {
		logger.Error("HTTP graceful shutdown failed", slog.Any("error", err))
		_ = server.Close()
	}
	pool.Stop(shutdownCtx)
	logger.Info("shutdown complete")
}

func envIntOrDefault(key string, fallback int) int {
	value, err := strconv.Atoi(os.Getenv(key))
	if err != nil || value < 1 {
		return fallback
	}
	return value
}

func envOrDefault(key, fallback string) string {
	if value := os.Getenv(key); value != "" {
		return value
	}
	return fallback
}
