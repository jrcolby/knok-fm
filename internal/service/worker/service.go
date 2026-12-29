package worker

import (
	"context"
	"fmt"
	"knock-fm/internal/domain"
	"log/slog"
	"os"
	"os/signal"
	"strconv"
	"sync/atomic"
	"syscall"
	"time"
)

const (
	// pollInterval is how long to wait when the queue is empty
	pollInterval = 2 * time.Second

	// jobTimeout is the maximum time a single job may run before being abandoned,
	// so a stuck Chromium can't block the queue.
	jobTimeout = 90 * time.Second

	// claimDuration is how long a claimed knok stays ours. Longer than jobTimeout,
	// so it only lapses if this process dies.
	claimDuration = 3 * time.Minute

	// maxAttempts is how often to try a knok before publishing it without metadata
	maxAttempts = 5

	// stallDeadline is how long the loop may go without a heartbeat before the
	// process exits. It beats between jobs, so this must exceed jobTimeout.
	stallDeadline = 4 * time.Minute

	// heartbeatFile holds the unix time of the last heartbeat, for the Docker healthcheck
	heartbeatFile = "/tmp/worker-heartbeat"
)

// WorkerService extracts metadata for queued knoks
type WorkerService struct {
	logger    *slog.Logger
	knokRepo  domain.KnokRepository
	processor *JobProcessor

	ctx      context.Context
	cancel   context.CancelFunc
	done     chan struct{} // closed when the job loop has stopped
	lastBeat atomic.Int64  // unix seconds
}

// New creates a new worker service
func New(logger *slog.Logger, knokRepo domain.KnokRepository) *WorkerService {
	ctx, cancel := context.WithCancel(context.Background())
	return &WorkerService{
		logger:    logger,
		knokRepo:  knokRepo,
		processor: NewJobProcessor(logger, knokRepo),
		ctx:       ctx,
		cancel:    cancel,
		done:      make(chan struct{}),
	}
}

// Start processes jobs until interrupted
func (w *WorkerService) Start() error {
	w.heartbeat()
	go w.processJobs()
	go w.watchdog()

	stop := make(chan os.Signal, 1)
	signal.Notify(stop, syscall.SIGINT, syscall.SIGTERM)

	w.logger.Info("Worker service is running. Press Ctrl+C to stop.")
	<-stop

	return w.Stop()
}

// Stop shuts down the worker, giving the current job a moment to go back in the queue
func (w *WorkerService) Stop() error {
	w.cancel()
	select {
	case <-w.done:
		return nil
	case <-time.After(8 * time.Second): // Docker kills the container after 10
		return fmt.Errorf("job loop did not stop in time")
	}
}

// processJobs works through the queue one knok at a time
func (w *WorkerService) processJobs() {
	defer close(w.done)

	for w.ctx.Err() == nil {
		w.heartbeat()

		knok, err := w.knokRepo.ClaimNextExtraction(w.ctx, claimDuration)
		if err != nil && w.ctx.Err() == nil {
			w.logger.Error("Failed to claim next job", "error", err)
		}
		if knok != nil {
			w.processJob(knok)
			continue
		}

		select {
		case <-w.ctx.Done():
		case <-time.After(pollInterval):
		}
	}
}

// processJob runs one claimed job, then completes it, reschedules it or gives up on it
func (w *WorkerService) processJob(knok *domain.Knok) {
	logger := w.logger.With("knok_id", knok.ID, "attempt", knok.Attempts)

	// More attempts than allowed means earlier ones took the whole process down
	err := fmt.Errorf("gave up after %d attempts", maxAttempts)
	if knok.Attempts <= maxAttempts {
		err = w.runWithTimeout(func(ctx context.Context) error {
			return w.processor.ProcessMetadataExtraction(ctx, knok, logger)
		})
	}
	if err == nil {
		logger.Info("Job completed")
		return
	}

	// Record the outcome even when shutting down
	ctx, cancel := context.WithTimeout(context.WithoutCancel(w.ctx), 5*time.Second)
	defer cancel()

	if w.ctx.Err() != nil {
		logger.Info("Shutting down, returning job to the queue")
		err = w.knokRepo.RetryExtraction(ctx, knok.ID, "worker shut down", 0)
	} else if knok.Attempts >= maxAttempts {
		logger.Error("Job failed for good, publishing without metadata", "error", err)
		err = w.processor.PublishWithoutMetadata(ctx, knok, logger)
	} else {
		delay := retryDelay(knok.Attempts)
		logger.Warn("Job failed, will retry", "error", err, "retry_in", delay)
		err = w.knokRepo.RetryExtraction(ctx, knok.ID, err.Error(), delay)
	}
	if err != nil {
		// The claim lapses on its own, so the job is picked up again regardless
		logger.Error("Failed to record job outcome", "error", err)
	}
}

// retryDelay backs off from 15 seconds, quadrupling each time: about 20 minutes in total
func retryDelay(attempt int) time.Duration {
	return 15 * time.Second << (2 * (attempt - 1))
}

// runWithTimeout abandons the job if it overruns, even if it ignores its context
func (w *WorkerService) runWithTimeout(job func(context.Context) error) error {
	ctx, cancel := context.WithTimeout(w.ctx, jobTimeout)
	defer cancel()

	result := make(chan error, 1)
	go func() {
		// A page that crashes the parser should cost one attempt, not the worker
		defer func() {
			if r := recover(); r != nil {
				result <- fmt.Errorf("job panicked: %v", r)
			}
		}()
		result <- job(ctx)
	}()

	select {
	case err := <-result:
		return err
	case <-ctx.Done():
		return fmt.Errorf("job abandoned: %w", ctx.Err())
	}
}

// heartbeat records that the job loop is still moving
func (w *WorkerService) heartbeat() {
	now := time.Now().Unix()
	w.lastBeat.Store(now)
	if err := os.WriteFile(heartbeatFile, []byte(strconv.FormatInt(now, 10)), 0644); err != nil {
		w.logger.Warn("Failed to write heartbeat", "error", err)
	}
}

// watchdog exits the process if the job loop stalls so that Docker restarts it.
// Compose marks a container unhealthy but only restarts one that has stopped.
func (w *WorkerService) watchdog() {
	for {
		select {
		case <-w.ctx.Done():
			return
		case <-time.After(30 * time.Second):
			if stalled := time.Since(time.Unix(w.lastBeat.Load(), 0)); stalled > stallDeadline {
				w.logger.Error("Watchdog: job loop stalled, exiting to be restarted", "stalled_for", stalled.Round(time.Second))
				os.Exit(1)
			}
		}
	}
}
