package repos

import (
	"context"
	"database/sql"
	"errors"

	"github.com/danecwalker/syncable/clocks"
	"github.com/danecwalker/syncable/types"
)

var ErrNotFound = errors.New("not found")

type Repo interface {
	GetLSN(ctx context.Context, tx *sql.Tx) (uint64, error)
	IncLSN(ctx context.Context, tx *sql.Tx) error

	HasMutation(ctx context.Context, tx *sql.Tx, opID string) (bool, error)
	InsertMutationMeta(ctx context.Context, tx *sql.Tx, opID, collection, tenant, docID string) error

	GetFieldTime(ctx context.Context, tx *sql.Tx, id, collection, tenant, path string) (clocks.HLCTimeStamp, error)
	SetField(ctx context.Context, tx *sql.Tx, id, collection, tenant, path string, value any) error
	SetFieldTime(ctx context.Context, tx *sql.Tx, id, collection, tenant, path string, ts clocks.HLCTimeStamp) error
	SetDeleted(ctx context.Context, tx *sql.Tx, id, collection, tenant string, deleted bool) error
	SetLSN(ctx context.Context, tx *sql.Tx, id, collection, tenant string, lsn uint64) error

	GetAll(ctx context.Context, tx *sql.Tx, collections []string, tenant string, afterLSN, limit uint64) ([]*types.Record, error)
}
