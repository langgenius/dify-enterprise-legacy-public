package data

import (
	"context"
	"fmt"
)

type Transaction interface {
	Commit() error
	Rollback() error
}

type TransactionalRepository[T any] interface {
	// Begin creates a copy of the repository in a new transaction
	// Important: All subsequent operations on the returned repository should be executed in the transaction
	Begin(ctx context.Context) (TransactionalRepository[T], error)
	// Get current transaction
	GetTx() Transaction
	// Unwrap the type and return the repository in current transaction
	Unwrap() T
}

type AttachableTransactionalRepository[T any] interface {
	TransactionalRepository[T]
	// AttachTx must return a new AttachableTransactionalRepository[T] with the transaction attached
	// without mutating the current instance.
	AttachTx(tx Transaction) (AttachableTransactionalRepository[T], error)
}

func withTx[T any](ctx context.Context,
	tRepo TransactionalRepository[T],
	fn func(ctx context.Context, repo TransactionalRepository[T]) error,
) error {
	var err error
	var tx Transaction
	var repo TransactionalRepository[T]

	repo, err = tRepo.Begin(ctx)
	if err != nil {
		return err
	}
	tx = repo.GetTx()
	if tx == nil {
		return fmt.Errorf("Not in a transaction")
	}

	defer func() {
		p := recover()
		if p != nil {
			tx.Rollback()
			panic(p)
		}
	}()

	defer func() {
		if err != nil {
			tx.Rollback()
		}
	}()

	err = fn(ctx, repo)
	if err != nil {
		return err
	}
	if commitErr := tx.Commit(); commitErr != nil {
		err = commitErr
		return commitErr
	}
	return nil
}

func WithTx[T any](ctx context.Context,
	tRepo TransactionalRepository[T],
	fn func(ctx context.Context, repo T) error,
) error {
	return withTx(ctx, tRepo, func(ctx context.Context, repo TransactionalRepository[T]) error {
		return fn(ctx, repo.Unwrap())
	})
}

func WithTx2[A, B any](ctx context.Context,
	repo1 AttachableTransactionalRepository[A],
	repo2 AttachableTransactionalRepository[B],
	fn func(ctx context.Context, repo1 A, repo2 B) error,
) error {
	return withTx(ctx, repo1, func(ctx context.Context, repo1 TransactionalRepository[A]) error {
		repo2, err := repo2.AttachTx(repo1.GetTx())
		if err != nil {
			return err
		}
		return fn(ctx, repo1.Unwrap(), repo2.Unwrap())
	})
}
func WithTx3[A, B, C any](ctx context.Context,
	repo1 AttachableTransactionalRepository[A],
	repo2 AttachableTransactionalRepository[B],
	repo3 AttachableTransactionalRepository[C],
	fn func(ctx context.Context, repo1 A, repo2 B, repo3 C) error,
) error {
	return withTx(ctx, repo1, func(ctx context.Context, repo1 TransactionalRepository[A]) error {
		repo2, err := repo2.AttachTx(repo1.GetTx())
		if err != nil {
			return err
		}
		repo3, err := repo3.AttachTx(repo1.GetTx())
		if err != nil {
			return err
		}
		return fn(ctx, repo1.Unwrap(), repo2.Unwrap(), repo3.Unwrap())
	})
}

func WithTx4[A, B, C, D any](ctx context.Context,
	repo1 AttachableTransactionalRepository[A],
	repo2 AttachableTransactionalRepository[B],
	repo3 AttachableTransactionalRepository[C],
	repo4 AttachableTransactionalRepository[D],
	fn func(ctx context.Context, repo1 A, repo2 B, repo3 C, repo4 D) error,
) error {
	return withTx(ctx, repo1, func(ctx context.Context, repo1 TransactionalRepository[A]) error {
		repo2, err := repo2.AttachTx(repo1.GetTx())
		if err != nil {
			return err
		}
		repo3, err := repo3.AttachTx(repo1.GetTx())
		if err != nil {
			return err
		}
		repo4, err := repo4.AttachTx(repo1.GetTx())
		if err != nil {
			return err
		}
		return fn(ctx, repo1.Unwrap(), repo2.Unwrap(), repo3.Unwrap(), repo4.Unwrap())
	})
}

func WithTx5[A, B, C, D, E any](ctx context.Context,
	repo1 AttachableTransactionalRepository[A],
	repo2 AttachableTransactionalRepository[B],
	repo3 AttachableTransactionalRepository[C],
	repo4 AttachableTransactionalRepository[D],
	repo5 AttachableTransactionalRepository[E],
	fn func(ctx context.Context, repo1 A, repo2 B, repo3 C, repo4 D, repo5 E) error,
) error {
	return withTx(ctx, repo1, func(ctx context.Context, repo1 TransactionalRepository[A]) error {
		repo2, err := repo2.AttachTx(repo1.GetTx())
		if err != nil {
			return err
		}
		repo3, err := repo3.AttachTx(repo1.GetTx())
		if err != nil {
			return err
		}
		repo4, err := repo4.AttachTx(repo1.GetTx())
		if err != nil {
			return err
		}
		repo5, err := repo5.AttachTx(repo1.GetTx())
		if err != nil {
			return err
		}
		return fn(ctx, repo1.Unwrap(), repo2.Unwrap(), repo3.Unwrap(), repo4.Unwrap(), repo5.Unwrap())
	})
}
