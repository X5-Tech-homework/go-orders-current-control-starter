package worker_test

import (
	"context"
	"io"
	"log/slog"
	"sync/atomic"
	"testing"
	"time"

	"example.com/order-service/internal/worker"
	"github.com/stretchr/testify/require"
)

func TestPoolLimitsParallelismAndDrainsOnStop(t *testing.T) {
	var active, maximum, completed atomic.Int32
	release := make(chan struct{})
	pool := worker.New(2, 4, slog.New(slog.NewTextHandler(io.Discard, nil)), func(context.Context, worker.Task) {
		current := active.Add(1)
		for {
			old := maximum.Load()
			if current <= old || maximum.CompareAndSwap(old, current) {
				break
			}
		}
		<-release
		active.Add(-1)
		completed.Add(1)
	})

	require.NoError(t, pool.Submit(worker.Task{OrderID: 1}))
	require.NoError(t, pool.Submit(worker.Task{OrderID: 2}))
	deadline := time.After(time.Second)
	for active.Load() != 2 {
		select {
		case <-deadline:
			t.Fatal("workers did not start")
		default:
			time.Sleep(time.Millisecond)
		}
	}
	require.EqualValues(t, 2, maximum.Load())
	require.NoError(t, pool.Submit(worker.Task{OrderID: 3}))
	close(release)
	pool.Stop(context.Background())
	require.EqualValues(t, 3, completed.Load())
	require.ErrorIs(t, pool.Submit(worker.Task{OrderID: 4}), worker.ErrStopped)
}

func TestPoolReportsFullQueue(t *testing.T) {
	started, release := make(chan struct{}), make(chan struct{})
	pool := worker.New(1, 1, slog.New(slog.NewTextHandler(io.Discard, nil)), func(context.Context, worker.Task) {
		select {
		case started <- struct{}{}:
		default:
		}
		<-release
	})
	require.NoError(t, pool.Submit(worker.Task{OrderID: 1}))
	<-started
	require.NoError(t, pool.Submit(worker.Task{OrderID: 2})) // buffered
	require.ErrorIs(t, pool.Submit(worker.Task{OrderID: 3}), worker.ErrQueueFull)
	close(release)
	pool.Stop(context.Background())
}
