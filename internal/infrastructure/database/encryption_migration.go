package database

import (
	"context"
	"github.com/agnathor/finances-go/internal/security/encryption"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"strconv"
)

// BackfillEncryptedFinancialData converts legacy plaintext columns in one
// transaction and immediately replaces them with neutral values. It is
// idempotent: rows already carrying ciphertext are never re-encrypted.
func BackfillEncryptedFinancialData(ctx context.Context, pool *pgxpool.Pool, crypt *encryption.Service) error {
	tx, err := pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)
	if err := backfillTransactions(ctx, tx, crypt); err != nil {
		return err
	}
	if err := backfillAccounts(ctx, tx, crypt); err != nil {
		return err
	}
	return tx.Commit(ctx)
}

func backfillTransactions(ctx context.Context, tx pgx.Tx, crypt *encryption.Service) error {
	rows, err := tx.Query(ctx, `SELECT id, amount, description, notes FROM transactions WHERE amount_ciphertext IS NULL OR description_ciphertext IS NULL OR notes_ciphertext IS NULL`)
	if err != nil {
		return err
	}
	type legacy struct {
		id          string
		amount      float64
		description string
		notes       *string
	}
	var values []legacy
	for rows.Next() {
		var id string
		var amount float64
		var description string
		var notes *string
		if err := rows.Scan(&id, &amount, &description, &notes); err != nil {
			return err
		}
		values = append(values, legacy{id, amount, description, notes})
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return err
	}
	rows.Close()
	for _, value := range values {
		a, e := crypt.Encrypt(strconv.FormatFloat(value.amount, 'g', -1, 64))
		if e != nil {
			return e
		}
		d, e := crypt.Encrypt(value.description)
		if e != nil {
			return e
		}
		n := ""
		if value.notes != nil {
			n = *value.notes
		}
		ne, e := crypt.Encrypt(n)
		if e != nil {
			return e
		}
		if _, e = tx.Exec(ctx, `UPDATE transactions SET amount_ciphertext=$1,description_ciphertext=$2,notes_ciphertext=$3,amount=0,description='',notes=NULL WHERE id=$4`, a, d, ne, value.id); e != nil {
			return e
		}
	}
	return nil
}
func backfillAccounts(ctx context.Context, tx pgx.Tx, crypt *encryption.Service) error {
	rows, err := tx.Query(ctx, `SELECT id,balance FROM accounts WHERE balance_ciphertext IS NULL`)
	if err != nil {
		return err
	}
	type legacy struct {
		id      string
		balance float64
	}
	var values []legacy
	for rows.Next() {
		var id string
		var balance float64
		if err := rows.Scan(&id, &balance); err != nil {
			return err
		}
		values = append(values, legacy{id, balance})
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return err
	}
	rows.Close()
	for _, value := range values {
		v, e := crypt.Encrypt(strconv.FormatFloat(value.balance, 'g', -1, 64))
		if e != nil {
			return e
		}
		if _, e = tx.Exec(ctx, `UPDATE accounts SET balance_ciphertext=$1,balance=0 WHERE id=$2`, v, value.id); e != nil {
			return e
		}
	}
	return nil
}
func backfillDebts(ctx context.Context, tx pgx.Tx, crypt *encryption.Service) error {
	rows, err := tx.Query(ctx, `SELECT id,total_amount,remaining_amount,notes FROM debts WHERE total_amount_ciphertext IS NULL OR remaining_amount_ciphertext IS NULL OR notes_ciphertext IS NULL`)
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var id string
		var total, remaining float64
		var notes *string
		if err := rows.Scan(&id, &total, &remaining, &notes); err != nil {
			return err
		}
		a, e := crypt.Encrypt(strconv.FormatFloat(total, 'g', -1, 64))
		if e != nil {
			return e
		}
		b, e := crypt.Encrypt(strconv.FormatFloat(remaining, 'g', -1, 64))
		if e != nil {
			return e
		}
		n := ""
		if notes != nil {
			n = *notes
		}
		c, e := crypt.Encrypt(n)
		if e != nil {
			return e
		}
		if _, e = tx.Exec(ctx, `UPDATE debts SET total_amount_ciphertext=$1,remaining_amount_ciphertext=$2,notes_ciphertext=$3,total_amount=0,remaining_amount=0,notes=NULL WHERE id=$4`, a, b, c, id); e != nil {
			return e
		}
	}
	return rows.Err()
}
func backfillGoals(ctx context.Context, tx pgx.Tx, crypt *encryption.Service) error {
	rows, err := tx.Query(ctx, `SELECT id,target_amount,current_amount FROM goals WHERE target_amount_ciphertext IS NULL OR current_amount_ciphertext IS NULL`)
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var id string
		var target, current float64
		if err := rows.Scan(&id, &target, &current); err != nil {
			return err
		}
		a, e := crypt.Encrypt(strconv.FormatFloat(target, 'g', -1, 64))
		if e != nil {
			return e
		}
		b, e := crypt.Encrypt(strconv.FormatFloat(current, 'g', -1, 64))
		if e != nil {
			return e
		}
		if _, e = tx.Exec(ctx, `UPDATE goals SET target_amount_ciphertext=$1,current_amount_ciphertext=$2,target_amount=0,current_amount=0 WHERE id=$3`, a, b, id); e != nil {
			return e
		}
	}
	return rows.Err()
}
