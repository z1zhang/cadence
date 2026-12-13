-- Exchange rates synced from a provider were stored "one base = rate
-- quote" (the provider's native direction), while every consumer in this
-- codebase reads "one quote = rate base":
--
--   * the settings UI labels the field "1 unit = ? base currency";
--   * payment snapshots compute base_amount = amount * rate;
--   * display conversion multiplies by the same rate.
--
-- So a USD-base workspace showing a synced 1 USD = 7.2 CNY row would
-- convert a 7.2 CNY charge to 51.84 USD instead of 1.00 USD. The sync now
-- inverts at the boundary (currency.UpsertSyncedRates); this migration
-- repairs rows written before that fix.
--
-- Only rows attributed to a provider are flipped. Manual rows
-- (source = 'manual') were entered in the documented direction already.

UPDATE exchange_rate
SET rate = 1 / rate,
    updated_at = now()
WHERE source <> 'manual'
  AND rate > 0;
