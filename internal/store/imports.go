package store

import (
	"context"
	"fmt"

	"github.com/edrfln/spending-analyzer/internal/store/sqlc"
)

// DeleteImport deletes one import and the transactions only it contains.
// Rows that an overlapping import also contains are handed to that import
// instead of being cascaded away. It returns the number of transactions removed.
func (s *Store) DeleteImport(ctx context.Context, importID int64) (int64, error) {
	var deleted int64
	err := s.WithTx(ctx, func(q *sqlc.Queries) error {
		if err := q.ReassignSharedImportTransactions(ctx, importID); err != nil {
			return fmt.Errorf("reassigning shared transactions: %w", err)
		}
		n, err := q.CountTransactionsByImport(ctx, importID)
		if err != nil {
			return fmt.Errorf("counting transactions: %w", err)
		}
		if err := q.DeleteImport(ctx, importID); err != nil {
			return fmt.Errorf("deleting import: %w", err)
		}
		deleted = n
		return nil
	})
	return deleted, err
}

// DeleteAllImports deletes every import and transaction. It returns the
// number of imports and transactions removed.
func (s *Store) DeleteAllImports(ctx context.Context) (imports, transactions int64, err error) {
	err = s.WithTx(ctx, func(q *sqlc.Queries) error {
		if imports, err = q.CountImports(ctx); err != nil {
			return fmt.Errorf("counting imports: %w", err)
		}
		if transactions, err = q.CountAllTransactions(ctx); err != nil {
			return fmt.Errorf("counting transactions: %w", err)
		}
		if err = q.DeleteAllImports(ctx); err != nil {
			return fmt.Errorf("deleting imports: %w", err)
		}
		return nil
	})
	return imports, transactions, err
}
