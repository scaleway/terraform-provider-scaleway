package transport_test

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"

	"github.com/scaleway/scaleway-sdk-go/scw"
	"github.com/scaleway/terraform-provider-scaleway/v2/internal/transport"
)

func TestRetryOnStatusValue(t *testing.T) {
	t.Parallel()

	noWaitRetryInterval := 0 * time.Second
	defaultWaitRetryInterval := transport.DefaultWaitRetryInterval

	t.Cleanup(func() { transport.DefaultWaitRetryInterval = defaultWaitRetryInterval })
	// do not wait on retry in unit tests
	transport.DefaultWaitRetryInterval = &noWaitRetryInterval

	t.Run("succeeds after transient 403", func(t *testing.T) {
		t.Parallel()

		calls := 0

		_, err := transport.RetryOnStatusValue(t.Context(), transport.IAMPropagation, func(context.Context) (struct{}, error) {
			calls++
			if calls < 3 {
				return struct{}{}, &scw.ResponseError{StatusCode: http.StatusForbidden}
			}

			return struct{}{}, nil
		})
		if err != nil {
			t.Fatalf("expected no error, got %v", err)
		}

		if calls != 3 {
			t.Fatalf("expected 3 calls, got %d", calls)
		}
	})

	t.Run("succeeds after transient 404", func(t *testing.T) {
		t.Parallel()

		calls := 0

		value, err := transport.RetryOnStatusValue(t.Context(), transport.NotFound, func(context.Context) (string, error) {
			calls++
			if calls < 2 {
				return "", &scw.ResponseError{StatusCode: http.StatusNotFound}
			}

			return "ok", nil
		})
		if err != nil {
			t.Fatalf("expected no error, got %v", err)
		}

		if value != "ok" {
			t.Fatalf("expected ok, got %q", value)
		}

		if calls != 2 {
			t.Fatalf("expected 2 calls, got %d", calls)
		}
	})

	t.Run("retries on multiple status codes", func(t *testing.T) {
		t.Parallel()

		calls := 0

		_, err := transport.RetryOnStatusValue(t.Context(), transport.RetryPolicy{
			StatusCodes: []int{http.StatusForbidden, http.StatusNotFound},
			Timeout:     time.Minute,
			WaitTime:    time.Second,
		}, func(context.Context) (struct{}, error) {
			calls++
			if calls < 3 {
				return struct{}{}, &scw.ResponseError{StatusCode: http.StatusNotFound}
			}

			return struct{}{}, nil
		})
		if err != nil {
			t.Fatalf("expected no error, got %v", err)
		}

		if calls != 3 {
			t.Fatalf("expected 3 calls, got %d", calls)
		}
	})

	t.Run("returns non-matching error immediately", func(t *testing.T) {
		t.Parallel()

		calls := 0
		expected := errors.New("boom")

		_, err := transport.RetryOnStatusValue(t.Context(), transport.IAMPropagation, func(context.Context) (struct{}, error) {
			calls++

			return struct{}{}, expected
		})
		if !errors.Is(err, expected) {
			t.Fatalf("expected %v, got %v", expected, err)
		}

		if calls != 1 {
			t.Fatalf("expected 1 call, got %d", calls)
		}
	})

	t.Run("returns matching error after timeout", func(t *testing.T) {
		t.Parallel()

		permDenied := &scw.PermissionsDeniedError{}

		_, err := transport.RetryOnStatusValue(t.Context(), transport.RetryPolicy{
			StatusCodes: []int{http.StatusForbidden},
			Timeout:     10 * time.Millisecond,
			WaitTime:    time.Second,
		}, func(context.Context) (struct{}, error) {
			return struct{}{}, permDenied
		})
		if !errors.Is(err, permDenied) {
			t.Fatalf("expected %v, got %v", permDenied, err)
		}
	})

	t.Run("returns context error when cancelled", func(t *testing.T) {
		t.Parallel()

		cctx, cancel := context.WithCancel(t.Context())
		cancel()

		_, err := transport.RetryOnStatusValue(cctx, transport.IAMPropagation, func(context.Context) (struct{}, error) {
			return struct{}{}, &scw.ResponseError{StatusCode: http.StatusForbidden}
		})
		if !errors.Is(err, context.Canceled) {
			t.Fatalf("expected context.Canceled, got %v", err)
		}
	})
}

func TestRetryableTransportHonorsContext(t *testing.T) {
	t.Parallel()

	wait := 100 * time.Millisecond
	rt := transport.NewRetryableTransportWithOptions(http.DefaultTransport, transport.RetryableTransportOptions{
		RetryWaitMin: &wait,
		RetryWaitMax: &wait,
	})
	client := &http.Client{Transport: rt}

	t.Run("cancels slow request at deadline", func(t *testing.T) {
		t.Parallel()

		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			select {
			case <-time.After(3 * time.Second):
			case <-r.Context().Done():
			}
		}))
		t.Cleanup(server.Close)

		ctx, cancel := context.WithTimeout(t.Context(), 200*time.Millisecond)
		defer cancel()

		req, err := http.NewRequestWithContext(ctx, http.MethodGet, server.URL, nil)
		if err != nil {
			t.Fatal(err)
		}

		start := time.Now()

		resp, err := client.Do(req)
		if resp != nil {
			_ = resp.Body.Close()
		}

		elapsed := time.Since(start)

		if !errors.Is(err, context.DeadlineExceeded) {
			t.Fatalf("expected context.DeadlineExceeded, got %v", err)
		}

		if elapsed > time.Second {
			t.Fatalf("expected request to stop near deadline, took %s", elapsed)
		}
	})

	t.Run("stops retrying on 500 at deadline", func(t *testing.T) {
		t.Parallel()

		var attempts atomic.Int32

		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			attempts.Add(1)
			w.WriteHeader(http.StatusInternalServerError)
		}))
		t.Cleanup(server.Close)

		ctx, cancel := context.WithTimeout(t.Context(), 150*time.Millisecond)
		defer cancel()

		req, err := http.NewRequestWithContext(ctx, http.MethodGet, server.URL, nil)
		if err != nil {
			t.Fatal(err)
		}

		start := time.Now()

		resp, err := client.Do(req)
		if resp != nil {
			_ = resp.Body.Close()
		}

		elapsed := time.Since(start)

		if !errors.Is(err, context.DeadlineExceeded) {
			t.Fatalf("expected context.DeadlineExceeded, got %v", err)
		}

		if attempts.Load() >= 4 {
			t.Fatalf("expected retries to stop at deadline, got %d attempts", attempts.Load())
		}

		if elapsed > time.Second {
			t.Fatalf("expected retries to stop near deadline, took %s", elapsed)
		}
	})
}

func TestRetryOnStatus(t *testing.T) {
	t.Parallel()

	noWaitRetryInterval := 0 * time.Second
	defaultWaitRetryInterval := transport.DefaultWaitRetryInterval

	t.Cleanup(func() { transport.DefaultWaitRetryInterval = defaultWaitRetryInterval })
	// do not wait on retry in unit tests
	transport.DefaultWaitRetryInterval = &noWaitRetryInterval

	t.Run("succeeds after transient 403", func(t *testing.T) {
		t.Parallel()

		calls := 0

		err := transport.RetryOnStatus(t.Context(), transport.IAMPropagation, func(context.Context) error {
			calls++
			if calls < 2 {
				return &scw.ResponseError{StatusCode: http.StatusForbidden}
			}

			return nil
		})
		if err != nil {
			t.Fatalf("expected no error, got %v", err)
		}

		if calls != 2 {
			t.Fatalf("expected 2 calls, got %d", calls)
		}
	})

	t.Run("returns non-matching error immediately", func(t *testing.T) {
		t.Parallel()

		calls := 0
		expected := errors.New("boom")

		err := transport.RetryOnStatus(t.Context(), transport.NotFound, func(context.Context) error {
			calls++

			return expected
		})
		if !errors.Is(err, expected) {
			t.Fatalf("expected %v, got %v", expected, err)
		}

		if calls != 1 {
			t.Fatalf("expected 1 call, got %d", calls)
		}
	})
}

func TestRetryOnReverseDNSError(t *testing.T) {
	t.Parallel()

	noWaitRetryInterval := 0 * time.Second
	defaultWaitRetryInterval := transport.DefaultWaitRetryInterval

	t.Cleanup(func() { transport.DefaultWaitRetryInterval = defaultWaitRetryInterval })
	// do not wait on retry in unit tests
	transport.DefaultWaitRetryInterval = &noWaitRetryInterval

	reverseErr := &scw.InvalidArgumentsError{Details: []scw.InvalidArgumentsErrorDetail{{ArgumentName: "reverse", Reason: "constraint"}}}

	t.Run("succeeds once reverse resolves", func(t *testing.T) {
		t.Parallel()

		calls := 0

		err := transport.RetryOnReverseDNSError(t.Context(), time.Minute, time.Hour, func(context.Context) error {
			calls++
			if calls < 3 {
				return reverseErr
			}

			return nil
		})
		if err != nil {
			t.Fatalf("expected no error, got %v", err)
		}

		if calls != 3 {
			t.Fatalf("expected 3 calls, got %d", calls)
		}
	})

	t.Run("returns non-reverse error immediately", func(t *testing.T) {
		t.Parallel()

		calls := 0
		expected := &scw.InvalidArgumentsError{Details: []scw.InvalidArgumentsErrorDetail{{ArgumentName: "tags", Reason: "constraint"}}}

		err := transport.RetryOnReverseDNSError(t.Context(), time.Minute, time.Hour, func(context.Context) error {
			calls++

			return expected
		})
		if !errors.Is(err, expected) {
			t.Fatalf("expected %v, got %v", expected, err)
		}

		if calls != 1 {
			t.Fatalf("expected 1 call, got %d", calls)
		}
	})

	t.Run("returns reverse error once timeout elapses", func(t *testing.T) {
		t.Parallel()

		calls := 0

		err := transport.RetryOnReverseDNSError(t.Context(), 0, time.Hour, func(context.Context) error {
			calls++

			return reverseErr
		})
		if !errors.Is(err, reverseErr) {
			t.Fatalf("expected %v, got %v", reverseErr, err)
		}

		if calls != 1 {
			t.Fatalf("expected 1 call, got %d", calls)
		}
	})
}
