package database

import (
	"context"
	"github.com/agnathor/finances-go/internal/security/encryption"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgtype"
	"strconv"
)

func protectTransaction(ctx context.Context, tx interface {
	Exec(context.Context, string, ...any) (pgconn.CommandTag, error)
}, crypt *encryption.Service, id pgtype.UUID, amount float64, description string, notes pgtype.Text) error {
	a, e := crypt.Encrypt(strconv.FormatFloat(amount, 'g', -1, 64))
	if e != nil {
		return e
	}
	d, e := crypt.Encrypt(description)
	if e != nil {
		return e
	}
	n := ""
	if notes.Valid {
		n = notes.String
	}
	nc, e := crypt.Encrypt(n)
	if e != nil {
		return e
	}
	_, e = tx.Exec(ctx, `UPDATE transactions SET amount_ciphertext=$1,description_ciphertext=$2,notes_ciphertext=$3,amount=0,description='',notes=NULL WHERE id=$4`, a, d, nc, id)
	return e
}
func readTransactionCipher(ctx context.Context, pool interface {
	QueryRow(context.Context, string, ...any) pgx.Row
}, crypt *encryption.Service, id pgtype.UUID, fallbackAmount float64, fallbackDescription string, fallbackNotes pgtype.Text) (float64, string, pgtype.Text, error) {
	var a, d, n *string
	if e := pool.QueryRow(ctx, `SELECT amount_ciphertext,description_ciphertext,notes_ciphertext FROM transactions WHERE id=$1`, id).Scan(&a, &d, &n); e != nil {
		return 0, "", pgtype.Text{}, e
	}
	if a == nil {
		return fallbackAmount, fallbackDescription, fallbackNotes, nil
	}
	af, e := crypt.DecryptFloat(*a)
	if e != nil {
		return 0, "", pgtype.Text{}, e
	}
	ds, e := crypt.Decrypt(*d)
	if e != nil {
		return 0, "", pgtype.Text{}, e
	}
	var nt pgtype.Text
	if n != nil {
		v, e := crypt.Decrypt(*n)
		if e != nil {
			return 0, "", pgtype.Text{}, e
		}
		nt = pgtype.Text{String: v, Valid: v != ""}
	}
	return af, ds, nt, nil
}
func protectAccount(ctx context.Context, pool interface {
	Exec(context.Context, string, ...any) (pgconn.CommandTag, error)
}, crypt *encryption.Service, id pgtype.UUID, balance float64) error {
	v, e := crypt.EncryptFloat(balance)
	if e != nil {
		return e
	}
	_, e = pool.Exec(ctx, `UPDATE accounts SET balance_ciphertext=$1,balance=0 WHERE id=$2`, v, id)
	return e
}
