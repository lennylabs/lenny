// SPDX-License-Identifier: MIT

package idempotencymw

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/lennylabs/lenny/pkg/idempotency"
)

// cancelAwareStore is a Store that fails Put and Release on a context that
// is done, as the Postgres store's statements do, and records the deadline
// of the last final write.
type cancelAwareStore struct {
	*MemoryStore
	deadline atomic.Bool
}

func (s *cancelAwareStore) Put(ctx context.Context, rec idempotency.Record) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	_, ok := ctx.Deadline()
	s.deadline.Store(ok)
	return s.MemoryStore.Put(ctx, rec)
}

func (s *cancelAwareStore) Release(ctx context.Context, key idempotency.Key) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	_, ok := ctx.Deadline()
	s.deadline.Store(ok)
	return s.MemoryStore.Release(ctx, key)
}

// disconnecting sends one keyed POST /v1/sessions to h whose context the
// inner handler cancels, as a client disconnect does, before it returns.
func disconnecting(t *testing.T, h http.Handler) *httptest.ResponseRecorder {
	t.Helper()
	ctx, cancel := context.WithCancel(context.Background())
	req := httptest.NewRequest(http.MethodPost, "/v1/sessions", strings.NewReader(`{}`)).WithContext(context.WithValue(ctx, cancelKey{}, cancel))
	req.Header.Set(HeaderName, "k1")
	req.Header.Set("X-Lenny-Tenant-ID", "acme")
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	return rec
}

type cancelKey struct{}

// cancelling wraps next so that the request's context is cancelled after
// next writes its response.
func cancelling(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		next.ServeHTTP(w, r)
		if cancel, ok := r.Context().Value(cancelKey{}).(context.CancelFunc); ok {
			cancel()
		}
	})
}

// TestAResponseIsStoredWhenTheClientDisconnectsAfterTheOperationRan checks
// that a request whose context is cancelled after the handler returned
// still stores its response, under a bounded deadline, so a retry with the
// same key replays it rather than answering IDEMPOTENCY_KEY_IN_FLIGHT.
//
// spec: §11.5 (Idempotency)
func TestAResponseIsStoredWhenTheClientDisconnectsAfterTheOperationRan(t *testing.T) {
	inner, calls := countingCreate()
	store := &cancelAwareStore{MemoryStore: NewMemoryStore()}
	h := Wrap(cancelling(inner), store, testOptions(Options{}))
	first := disconnecting(t, h)
	if first.Code != http.StatusCreated {
		t.Fatalf("first: status %d, want 201", first.Code)
	}
	if !store.deadline.Load() {
		t.Error("the final store ran without a deadline")
	}
	retry := scopedRequest(t, h, "alice", "", "k1", `{}`)
	if retry.Code != http.StatusCreated || retry.Body.String() != first.Body.String() || calls.Load() != 1 {
		t.Errorf("retry after the disconnect: status %d body %s after %d calls, want the stored response after 1", retry.Code, retry.Body.String(), calls.Load())
	}
}

// TestAReleasedClaimLetsARetryRunWhenTheClientDisconnected checks that a
// 5xx response whose request context is cancelled after the handler
// returned still releases its claim, so a retry with the same key runs the
// operation again.
//
// spec: §11.5 (Idempotency)
func TestAReleasedClaimLetsARetryRunWhenTheClientDisconnected(t *testing.T) {
	var calls atomic.Int64
	inner := http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		if calls.Add(1) == 1 {
			w.WriteHeader(http.StatusServiceUnavailable)
			return
		}
		w.WriteHeader(http.StatusCreated)
	})
	store := &cancelAwareStore{MemoryStore: NewMemoryStore()}
	h := Wrap(cancelling(inner), store, testOptions(Options{}))
	if first := disconnecting(t, h); first.Code != http.StatusServiceUnavailable {
		t.Fatalf("first: status %d, want 503", first.Code)
	}
	if retry := scopedRequest(t, h, "alice", "", "k1", `{}`); retry.Code != http.StatusCreated || calls.Load() != 2 {
		t.Errorf("retry after the released claim: status %d after %d calls, want 201 after 2", retry.Code, calls.Load())
	}
}

// TestAPanickingHandlerReleasesItsClaimAfterADisconnect checks that the
// deferred release of a handler that panics runs without the request's
// cancellation, so a retry runs the operation.
//
// spec: §11.5 (Idempotency)
func TestAPanickingHandlerReleasesItsClaimAfterADisconnect(t *testing.T) {
	var calls atomic.Int64
	inner := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if calls.Add(1) == 1 {
			if cancel, ok := r.Context().Value(cancelKey{}).(context.CancelFunc); ok {
				cancel()
			}
			panic("handler failure")
		}
		w.WriteHeader(http.StatusCreated)
	})
	store := &cancelAwareStore{MemoryStore: NewMemoryStore()}
	h := Wrap(inner, store, testOptions(Options{}))
	func() {
		defer func() { _ = recover() }()
		disconnecting(t, h)
	}()
	if retry := scopedRequest(t, h, "alice", "", "k1", `{}`); retry.Code != http.StatusCreated || calls.Load() != 2 {
		t.Errorf("retry after the panic: status %d after %d calls, want 201 after 2", retry.Code, calls.Load())
	}
}

// TestFinalContextIsBoundedAndIgnoresCancellation checks that the final
// write's context outlives the request's cancellation, keeps its values, and
// carries the configured deadline, or the default one for a zero timeout.
//
// spec: §11.5 (Idempotency)
func TestFinalContextIsBoundedAndIgnoresCancellation(t *testing.T) {
	parent, cancel := context.WithCancel(context.WithValue(context.Background(), cancelKey{}, "v"))
	cancel()
	for _, timeout := range []time.Duration{0, time.Second} {
		ctx, done := FinalContext(parent, timeout)
		if ctx.Err() != nil || ctx.Value(cancelKey{}) != "v" {
			t.Errorf("timeout %v: err %v value %v, want live with the parent's values", timeout, ctx.Err(), ctx.Value(cancelKey{}))
		}
		want := timeout
		if want == 0 {
			want = DefaultFinalWriteTimeout
		}
		if dl, ok := ctx.Deadline(); !ok || time.Until(dl) > want || time.Until(dl) < want-time.Second {
			t.Errorf("timeout %v: deadline %v (set %v), want about %v from now", timeout, dl, ok, want)
		}
		done()
	}
}

// TestAKeyedRequestTheStoragePredicateRefusesRunsAndIsNotStored checks that
// a keyed request that Options.Stored refuses runs every time, claims no
// key, and is not refused for an incomplete principal.
//
// spec: §11.5 (Idempotency)
func TestAKeyedRequestTheStoragePredicateRefusesRunsAndIsNotStored(t *testing.T) {
	inner, calls := countingCreate()
	store := &countingStore{inner: NewMemoryStore()}
	h := Wrap(inner, store, Options{Stored: func(_ *http.Request, body []byte) bool {
		return strings.Contains(string(body), "stored")
	}})
	for i := 0; i < 2; i++ {
		req := httptest.NewRequest(http.MethodPost, "/mcp", strings.NewReader(`{"method":"tools/list"}`))
		req.Header.Set(HeaderName, "k1")
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		if rec.Code != http.StatusCreated {
			t.Fatalf("attempt %d: status %d, want the handler's 201", i, rec.Code)
		}
	}
	if calls.Load() != 2 || store.claims.Load() != 0 {
		t.Errorf("%d runs and %d claims, want 2 runs and no claim", calls.Load(), store.claims.Load())
	}
}
