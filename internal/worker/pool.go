package worker

import (
	"context"
	"errors"
	"log/slog"
	"sync"
)

var ErrQueueFull = errors.New("worker queue is full")
var ErrStopped = errors.New("worker pool is stopped")

type Task struct {
	OrderID int64
}

type Pool struct {
	jobs   chan Task
	logger *slog.Logger
	work   func(context.Context, Task)
	ctx    context.Context
	cancel context.CancelFunc

	mu      sync.RWMutex
	stopped bool
	workers sync.WaitGroup
}

func New(workerCount, queueSize int, logger *slog.Logger, work func(context.Context, Task)) *Pool {
	if workerCount < 1 || queueSize < 0 || work == nil {
		panic("worker: workerCount must be positive, queueSize non-negative, and work non-nil")
	}
	ctx, cancel := context.WithCancel(context.Background())
	p := &Pool{jobs: make(chan Task, queueSize), logger: logger, work: work, ctx: ctx, cancel: cancel}
	p.workers.Add(workerCount)
	for id := 1; id <= workerCount; id++ {
		go p.run(id)
	}
	return p
}

func (p *Pool) run(id int) {
	defer p.workers.Done()
	for task := range p.jobs {
		p.logger.Info("processing order notification", slog.Int64("order_id", task.OrderID), slog.Int("worker_id", id))
		p.work(p.ctx, task)
	}
}

func (p *Pool) Submit(task Task) error {
	p.mu.RLock()
	defer p.mu.RUnlock()
	if p.stopped {
		return ErrStopped
	}
	select {
	case p.jobs <- task:
		return nil
	default:
		return ErrQueueFull
	}
}

func (p *Pool) Stop(ctx context.Context) {
	p.mu.Lock()
	if !p.stopped {
		p.stopped = true
		close(p.jobs)
	}
	p.mu.Unlock()

	done := make(chan struct{})
	go func() { p.workers.Wait(); close(done) }()
	select {
	case <-done:
	case <-ctx.Done():
		p.cancel()
		<-done
	}
	p.cancel()
}
