package queue

import (
	"context"

	"github.com/jackc/pgx/v5"
	"github.com/riverqueue/river/rivertype"
)

// MockEnqueuer is an in-memory test double implementing Enqueuer.
type MockEnqueuer struct {
	InsertTaskFunc   func(ctx context.Context, args ExecuteTaskArgs) (*rivertype.JobInsertResult, error)
	InsertTaskTxFunc func(ctx context.Context, tx pgx.Tx, args ExecuteTaskArgs) (*rivertype.JobInsertResult, error)
}

var _ Enqueuer = (*MockEnqueuer)(nil)

func (m *MockEnqueuer) InsertTask(ctx context.Context, args ExecuteTaskArgs) (*rivertype.JobInsertResult, error) {
	if m.InsertTaskFunc != nil {
		return m.InsertTaskFunc(ctx, args)
	}
	return &rivertype.JobInsertResult{}, nil
}

func (m *MockEnqueuer) InsertTaskTx(ctx context.Context, tx pgx.Tx, args ExecuteTaskArgs) (*rivertype.JobInsertResult, error) {
	if m.InsertTaskTxFunc != nil {
		return m.InsertTaskTxFunc(ctx, tx, args)
	}
	return &rivertype.JobInsertResult{}, nil
}
