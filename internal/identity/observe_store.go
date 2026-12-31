package identity

import (
	"context"
	"errors"
	"io/fs"
	"net"
	"time"

	"github.com/jackc/pgx/v5/pgconn"
	"go.mongodb.org/mongo-driver/v2/mongo"
)

// StoreObserver is told about each finished transaction. operation is "read"
// or "write". failed means that the storage failed, not that a callback refused
// the request, for example because a record does not exist.
type StoreObserver func(operation string, duration time.Duration, failed bool)

type observedStore struct {
	store   Store
	observe StoreObserver
}

// ObserveStore reports every transaction on store to observe.
func ObserveStore(store Store, observe StoreObserver) Store { return observedStore{store, observe} }

func (s observedStore) Read(ctx context.Context, fn func(ReadTx) error) error {
	start, refused := time.Now(), false
	err := s.store.Read(ctx, func(tx ReadTx) error {
		err := fn(tx)
		refused = refusedByCallback(tx, err)
		return err
	})
	s.observe("read", time.Since(start), storageFailed(ctx, err, refused))
	return err
}

func (s observedStore) Write(ctx context.Context, fn func(Tx) error) error {
	start, refused := time.Now(), false
	err := s.store.Write(ctx, func(tx Tx) error {
		err := fn(tx)
		refused = refusedByCallback(tx, err)
		return err
	})
	s.observe("write", time.Since(start), storageFailed(ctx, err, refused))
	return err
}

func storageFailed(ctx context.Context, err error, refused bool) bool {
	// A client that disconnects cancels its transaction; the storage is fine.
	return err != nil && !refused && !errors.Is(ctx.Err(), context.Canceled)
}

// refusedByCallback reports whether err is the callback's own decision. Callbacks
// also return errors from the storage itself, and can hide one that a
// database transaction has recorded.
func refusedByCallback(tx ReadTx, err error) bool {
	if err == nil {
		return false
	}
	if database, ok := tx.(interface{ poisoned() bool }); ok && database.poisoned() {
		return false
	}
	var (
		postgresErr *pgconn.PgError
		connectErr  *pgconn.ConnectError
		mongoErr    mongo.ServerError
		networkErr  net.Error
		fileErr     *fs.PathError
	)
	return !errors.As(err, &postgresErr) && !errors.As(err, &connectErr) && !errors.As(err, &mongoErr) &&
		!errors.As(err, &networkErr) && !errors.As(err, &fileErr) &&
		!errors.Is(err, context.DeadlineExceeded) && !mongo.IsNetworkError(err) && !mongo.IsTimeout(err)
}
