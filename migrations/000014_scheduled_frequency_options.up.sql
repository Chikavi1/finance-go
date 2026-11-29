ALTER TABLE scheduled_movements DROP CONSTRAINT IF EXISTS scheduled_movements_frequency_check;
ALTER TABLE scheduled_movements ADD CONSTRAINT scheduled_movements_frequency_check
  CHECK (frequency IN ('daily', 'weekdays', 'weekly', 'biweekly', 'monthly', 'yearly', 'custom'));
