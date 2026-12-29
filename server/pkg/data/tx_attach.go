package data

import "fmt"

// AttachEntTx unwraps an opaque domain Transaction into the concrete ent
// transaction type Tx, then hands it to build to construct a repository bound
// to that transaction. It collapses the "is this the expected ent.Tx?"
// assertion that every transactional ent adapter would otherwise duplicate.
//
// Tx is the concrete ent transaction type (e.g. *enterprise_ent.Tx or
// *plugin_ent.Tx); R is the repository interface.
//
// Go cannot express a self-referential constraint that R satisfies
// AttachableTransactionalRepository[R], so the result is asserted at runtime as
// a defensive net. In practice the per-repo compile-time contract assertions
// (var _ AttachableTransactionalRepository[...] = (*xxxRepo)(nil)) already pin
// this down, so the assertion never fires.
func AttachEntTx[Tx any, R any](
	tx Transaction,
	build func(entTx Tx) R,
) (AttachableTransactionalRepository[R], error) {
	entTx, ok := tx.(Tx)
	if !ok {
		var want Tx
		return nil, fmt.Errorf("data: transaction is not a %T", want)
	}
	attachable, ok := any(build(entTx)).(AttachableTransactionalRepository[R])
	if !ok {
		return nil, fmt.Errorf("data: built repository does not implement AttachableTransactionalRepository")
	}
	return attachable, nil
}
