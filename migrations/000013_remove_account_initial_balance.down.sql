-- Kept only for rollback compatibility. Restoring these columns does not
-- recreate an opening balance; new rows start at zero.
ALTER TABLE accounts ADD COLUMN IF NOT EXISTS balance DOUBLE PRECISION NOT NULL DEFAULT 0;
ALTER TABLE accounts ADD COLUMN IF NOT EXISTS balance_ciphertext TEXT;
