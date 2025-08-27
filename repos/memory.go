package repos

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"slices"
	"sync"

	"github.com/danecwalker/syncable/clocks"
	"github.com/danecwalker/syncable/types"
)

type Memory struct {
	mu        sync.RWMutex
	docs      map[string]*types.Record
	seenOpIDs map[string]struct{}
	lsn       uint64
}

func docKey(id, coll, tenant string) string { return fmt.Sprintf("%s.%s.%s", id, coll, tenant) }

func NewMemory() Repo {
	return &Memory{
		docs:      make(map[string]*types.Record),
		seenOpIDs: make(map[string]struct{}),
		lsn:       0,
	}
}

func (m *Memory) GetLSN(ctx context.Context, tx *sql.Tx) (uint64, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	return m.lsn + 1, nil
}

func (m *Memory) IncLSN(ctx context.Context, tx *sql.Tx) error {
	m.mu.Lock()
	m.lsn++
	m.mu.Unlock()
	return nil
}

func (m *Memory) HasMutation(ctx context.Context, tx *sql.Tx, opID string) (bool, error) {
	m.mu.RLock()
	_, ok := m.seenOpIDs[opID]
	m.mu.RUnlock()
	return ok, nil
}

func (m *Memory) InsertMutationMeta(ctx context.Context, tx *sql.Tx, opID, collection, tenant, docID string) error {
	m.mu.Lock()
	m.seenOpIDs[opID] = struct{}{}
	m.mu.Unlock()
	return nil
}

func (m *Memory) ensureDoc(id, coll, tenant string) *types.Record {
	k := docKey(id, coll, tenant)
	rec, ok := m.docs[k]
	if !ok {
		rec = &types.Record{
			ID:         id,
			Collection: coll,
			Tenant:     tenant,
			Fields:     make(map[string]clocks.HLCTimeStamp),
			Document:   json.RawMessage(`{}`),
			Deleted:    false,
			LSN:        0,
		}
		m.docs[k] = rec
	}
	return rec
}

func (m *Memory) GetFieldTime(ctx context.Context, tx *sql.Tx, id, collection, tenant, path string) (clocks.HLCTimeStamp, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	rec, ok := m.docs[docKey(id, collection, tenant)]
	if !ok {
		return clocks.HLCTimeStamp{}, ErrNotFound
	}
	ts, ok := rec.Fields[path]
	if !ok {
		return clocks.HLCTimeStamp{}, ErrNotFound
	}
	return ts, nil
}

func (m *Memory) SetField(ctx context.Context, tx *sql.Tx, id, collection, tenant, path string, value any) error {
	m.mu.Lock()
	defer m.mu.Unlock()

	rec := m.ensureDoc(id, collection, tenant)

	var doc map[string]any
	if err := json.NewDecoder(bytes.NewReader(rec.Document)).Decode(&doc); err != nil || doc == nil {
		doc = make(map[string]any)
	}
	doc[path] = value

	b, err := json.Marshal(doc)
	if err != nil {
		return err
	}
	rec.Document = b
	return nil
}

func (m *Memory) SetFieldTime(ctx context.Context, tx *sql.Tx, id, collection, tenant, path string, ts clocks.HLCTimeStamp) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	rec := m.ensureDoc(id, collection, tenant)
	rec.Fields[path] = ts
	return nil
}

func (m *Memory) SetDeleted(ctx context.Context, tx *sql.Tx, id, collection, tenant string, deleted bool) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	rec := m.ensureDoc(id, collection, tenant)
	rec.Deleted = deleted
	return nil
}

func (m *Memory) SetLSN(ctx context.Context, tx *sql.Tx, id, collection, tenant string, lsn uint64) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	rec := m.ensureDoc(id, collection, tenant)
	rec.LSN = lsn
	return nil
}

func (m *Memory) GetAll(ctx context.Context, tx *sql.Tx, collections []string, tenant string, afterLSN, limit uint64) ([]*types.Record, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()

	var out []*types.Record
	var count uint64
	for _, r := range m.docs {
		if tenant != "" && r.Tenant != tenant {
			continue
		}
		if len(collections) > 0 && !slices.Contains(collections, r.Collection) {
			continue
		}
		if r.LSN <= afterLSN {
			continue
		}
		out = append(out, r)
		count++
		if limit > 0 && count >= limit {
			break
		}
	}
	return out, nil
}
