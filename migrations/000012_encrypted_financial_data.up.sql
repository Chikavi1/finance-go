-- Ciphertext is opaque to PostgreSQL. Legacy columns remain only as neutral
-- compatibility columns. The application backfill clears their old values
-- before serving requests.
ALTER TABLE transactions
  ADD COLUMN IF NOT EXISTS amount_ciphertext TEXT,
  ADD COLUMN IF NOT EXISTS description_ciphertext TEXT,
  ADD COLUMN IF NOT EXISTS notes_ciphertext TEXT;
ALTER TABLE accounts
  ADD COLUMN IF NOT EXISTS balance_ciphertext TEXT;
