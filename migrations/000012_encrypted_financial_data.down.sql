ALTER TABLE transactions DROP COLUMN IF EXISTS amount_ciphertext, DROP COLUMN IF EXISTS description_ciphertext, DROP COLUMN IF EXISTS notes_ciphertext;
ALTER TABLE accounts DROP COLUMN IF EXISTS balance_ciphertext;
