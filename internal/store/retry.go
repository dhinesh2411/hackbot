package store

import (
	"context"
	"errors"
	"io"
	"net"
	"strings"
	"syscall"
	"time"

	"github.com/jackc/pgx/v5/pgconn"
)

// retryValue retries transient database failures with bounded exponential
// backoff. It intentionally stops on context cancellation and on mapped
// validation/conflict/not-found errors, so callers still see deterministic
// application errors.
func retryValue[T any](ctx context.Context, fn func(context.Context) (T, error)) (T, error) {
	var zero T
	delay := 150 * time.Millisecond
	const attempts = 10
	var last error
	for i := 0; i < attempts; i++ {
		if ctx.Err() != nil {
			return zero, ctx.Err()
		}
		v, err := fn(ctx)
		if err == nil {
			return v, nil
		}
		last = err
		if ctx.Err() != nil || !retryableStoreError(err) {
			return zero, err
		}
		if i == attempts-1 {
			break
		}
		timer := time.NewTimer(delay)
		select {
		case <-ctx.Done():
			timer.Stop()
			return zero, ctx.Err()
		case <-timer.C:
		}
		if delay < 2*time.Second {
			delay *= 2
			if delay > 2*time.Second {
				delay = 2 * time.Second
			}
		}
	}
	return zero, last
}

func retryableStoreError(err error) bool {
	if err == nil {
		return false
	}
	if errors.Is(err, ErrNotFound) || errors.Is(err, ErrConflict) || errors.Is(err, ErrInvalid) {
		return false
	}
	if errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
		return false
	}
	var pgErr *pgconn.PgError
	if errors.As(err, &pgErr) {
		if strings.HasPrefix(pgErr.Code, "08") { // connection exception
			return true
		}
		switch pgErr.Code {
		case "57P01", "57P02", "57P03", "53300", "53400", "40001", "40P01":
			return true
		}
	}
	if pgconn.SafeToRetry(err) {
		return true
	}
	if errors.Is(err, io.EOF) || errors.Is(err, io.ErrUnexpectedEOF) ||
		errors.Is(err, syscall.ECONNRESET) || errors.Is(err, syscall.ECONNREFUSED) ||
		errors.Is(err, syscall.EPIPE) || errors.Is(err, net.ErrClosed) {
		return true
	}
	msg := strings.ToLower(err.Error())
	for _, needle := range []string{
		"conn closed", "connection reset", "broken pipe", "unexpected eof",
		"failed to connect", "connection refused", "server closed the connection",
		"database system is starting up", "database system is shutting down",
		"terminating connection", "no connection available", "connection busy",
		"i/o timeout", "connection timeout",
	} {
		if strings.Contains(msg, needle) {
			return true
		}
	}
	return false
}
