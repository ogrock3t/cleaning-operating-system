package task

import "github.com/ogrock3t/cleaning-operating-system/internal/infra/postgres/transaction"

type Repository struct {
	tx *transaction.Manager
}

func New(tx *transaction.Manager) *Repository {
	return &Repository{tx: tx}
}
