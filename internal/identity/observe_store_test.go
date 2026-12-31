package identity

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgconn"
)

func TestObserveStoreSeparatesStorageFailuresFromRefusals(t *testing.T) {
	dir := t.TempDir()
	files, err := NewFileStore(dir)
	if err != nil {
		t.Fatal(err)
	}
	var operation string
	var failed bool
	calls := 0
	store := ObserveStore(files, func(o string, d time.Duration, f bool) {
		calls++
		operation, failed = o, f
		if d <= 0 {
			t.Errorf("duration %v", d)
		}
	})
	cancelled, cancel := context.WithCancel(t.Context())
	cancel()
	for _, tc := range []struct {
		name   string
		ctx    context.Context
		err    error
		failed bool
	}{
		{"success", t.Context(), nil, false},
		{"missing record", t.Context(), ErrNotFound, false},
		{"refused request", t.Context(), errors.New("invalid grant"), false},
		{"client disconnected", cancelled, nil, false},
		{"database error", t.Context(), fmt.Errorf("load: %w", &pgconn.PgError{Code: "57014"}), true},
		{"timeout", t.Context(), context.DeadlineExceeded, true},
	} {
		calls = 0
		err := store.Write(tc.ctx, func(Tx) error { return tc.err })
		if tc.err != nil && !errors.Is(err, tc.err) {
			t.Errorf("%s: error changed to %v", tc.name, err)
		}
		if calls != 1 || operation != "write" || failed != tc.failed {
			t.Errorf("%s: %d calls, operation %q, failed %v", tc.name, calls, operation, failed)
		}
	}
	if err := os.WriteFile(filepath.Join(dir, "identity.json"), []byte("damaged"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := store.Read(t.Context(), func(ReadTx) error { return nil }); err == nil || operation != "read" || !failed {
		t.Errorf("damaged file: %v, operation %q, failed %v", err, operation, failed)
	}
}

// A database transaction can record an error that the callback does not see.
func TestObserveStoreNoticesPoisonedTransactions(t *testing.T) {
	for _, tx := range []Tx{&postgresTx{err: errors.New("lost connection")}, &mongoTx{err: errors.New("lost connection")}} {
		if refusedByCallback(tx, ErrNotFound) {
			t.Errorf("%T: storage failure counted as a refusal", tx)
		}
	}
	if !refusedByCallback(&postgresTx{}, ErrNotFound) {
		t.Error("refusal counted as a storage failure")
	}
}
