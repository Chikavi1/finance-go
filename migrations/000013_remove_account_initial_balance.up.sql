-- Account balances are derived exclusively from transactions. The legacy
-- columns are removed so an opening balance cannot be stored independently.
ALTER TABLE accounts DROP COLUMN IF EXISTS balance_ciphertext;
ALTER TABLE accounts DROP COLUMN IF EXISTS balance;
