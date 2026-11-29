package database

import (
	"context"
	"fmt"

	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/agnathor/finances-go/internal/domain"
	db "github.com/agnathor/finances-go/internal/infrastructure/database/db"
	"github.com/agnathor/finances-go/internal/security/encryption"
)

type accountRepository struct {
	pool  *pgxpool.Pool
	query *db.Queries
	crypt *encryption.Service
}

func NewAccountRepository(pool *pgxpool.Pool, crypt *encryption.Service) domain.AccountRepository {
	return &accountRepository{
		pool:  pool,
		query: db.New(pool),
		crypt: crypt,
	}
}

func (r *accountRepository) Create(ctx context.Context, account *domain.Account) error {
	userUUID, err := parseUUID(account.UserID)
	if err != nil {
		return domain.ErrNotFound
	}

	created, err := r.query.CreateAccount(ctx, db.CreateAccountParams{
		UserID:   userUUID,
		Name:     account.Name,
		Type:     string(account.Type),
		Currency: account.Currency,
		Color:    account.Color,
		Icon:     account.Icon,
	})
	if err != nil {
		return err
	}

	account.ID = pgUUIDToString(created.ID)
	account.CreatedAt = created.CreatedAt.Time
	account.UpdatedAt = created.UpdatedAt.Time
	account.Balance = 0
	return nil
}

func (r *accountRepository) GetByID(ctx context.Context, id string) (*domain.Account, error) {
	accountUUID, err := parseUUID(id)
	if err != nil {
		return nil, domain.ErrNotFound
	}

	account, err := r.query.GetAccountByID(ctx, accountUUID)
	if err != nil {
		if isNotFound(err) {
			return nil, domain.ErrNotFound
		}
		return nil, err
	}

	mapped := mapAccount(account)
	if err := r.calculateBalance(ctx, mapped); err != nil {
		return nil, err
	}
	return mapped, nil
}

func (r *accountRepository) GetByUserID(ctx context.Context, userID string) ([]*domain.Account, error) {
	userUUID, err := parseUUID(userID)
	if err != nil {
		return nil, domain.ErrNotFound
	}

	accounts, err := r.query.GetAccountsByUserID(ctx, userUUID)
	if err != nil {
		return nil, err
	}

	result := make([]*domain.Account, len(accounts))
	for i, a := range accounts {
		result[i] = mapAccount(a)
		if err := r.calculateBalance(ctx, result[i]); err != nil {
			return nil, err
		}
	}

	return result, nil
}

func (r *accountRepository) Update(ctx context.Context, account *domain.Account) error {
	accountUUID, err := parseUUID(account.ID)
	if err != nil {
		return domain.ErrNotFound
	}

	updated, err := r.query.UpdateAccount(ctx, db.UpdateAccountParams{
		ID:       accountUUID,
		Name:     account.Name,
		Type:     string(account.Type),
		Currency: account.Currency,
		Color:    account.Color,
		Icon:     account.Icon,
		Archived: account.Archived,
	})
	if err != nil {
		if isNotFound(err) {
			return domain.ErrNotFound
		}
		return err
	}

	account.Balance = 0
	account.UpdatedAt = updated.UpdatedAt.Time
	return nil
}

func (r *accountRepository) calculateBalance(ctx context.Context, account *domain.Account) error {
	rows, err := r.pool.Query(ctx, `SELECT account_id, to_account_id, type, amount_ciphertext, amount FROM transactions WHERE account_id=$1 OR to_account_id=$1`, mustParseUUID(account.ID))
	if err != nil {
		return err
	}
	defer rows.Close()
	var balance float64
	for rows.Next() {
		var accountID, toAccountID pgtype.UUID
		var txType string
		var cipher *string
		var legacyAmount float64
		if err := rows.Scan(&accountID, &toAccountID, &txType, &cipher, &legacyAmount); err != nil {
			return err
		}
		amount := legacyAmount
		if cipher != nil && *cipher != "" {
			amount, err = r.crypt.DecryptFloat(*cipher)
			if err != nil {
				return err
			}
		}
		if txType == "transfer" {
			if accountID.Valid && accountID == mustParseUUID(account.ID) {
				balance -= amount
			}
			if toAccountID.Valid && toAccountID == mustParseUUID(account.ID) {
				balance += amount
			}
		} else if accountID.Valid && accountID == mustParseUUID(account.ID) {
			if txType == "income" {
				balance += amount
			} else if txType == "expense" {
				balance -= amount
			}
		}
	}
	if err := rows.Err(); err != nil {
		return err
	}
	account.Balance = balance
	return nil
}

func (r *accountRepository) Delete(ctx context.Context, id string) error {
	accountUUID, err := parseUUID(id)
	if err != nil {
		return domain.ErrNotFound
	}

	// Keep the ledger intact: accounts referenced by transactions or scheduled
	// movements cannot be removed. The UI can offer archive instead.
	var inUse bool
	if err := r.pool.QueryRow(ctx, `
		SELECT EXISTS (
			SELECT 1 FROM transactions WHERE account_id = $1 OR to_account_id = $1
			UNION ALL
			SELECT 1 FROM scheduled_movements WHERE account_id = $1
		)`, accountUUID).Scan(&inUse); err != nil {
		return err
	}
	if inUse {
		return fmt.Errorf("%w: account is used by transactions or scheduled movements", domain.ErrConflict)
	}

	return r.query.DeleteAccount(ctx, accountUUID)
}
