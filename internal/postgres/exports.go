package postgres

import (
	"context"
	"github.com/Qingbolan/SoCPool/internal/domain"
)

// CompleteExport shares the admission/storage transaction lock with payloads
// and results, so simultaneous export completions cannot exceed the byte budget.
func (s *Store) CompleteExport(ctx context.Context, tenant, id string, content []byte, checksum string) error {
	cipher, e := s.Vault.Encrypt(tenant, content)
	if e != nil {
		return e
	}
	tx, e := s.beginCapacityTransaction(ctx, s.Reports)
	if e != nil {
		return e
	}
	defer tx.Rollback(ctx)
	if e = s.capacity(ctx, tx, tenant, 0, int64(len(cipher))); e != nil {
		return e
	}
	tag, e := tx.Exec(ctx, "UPDATE exports SET state='ready',content=$3,checksum=$4 WHERE id=$1 AND tenant_id=$2 AND state='generating'", id, tenant, cipher, checksum)
	if e != nil {
		return e
	}
	if tag.RowsAffected() != 1 {
		return domain.ErrConflict
	}
	return tx.Commit(ctx)
}
