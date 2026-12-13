-- 付款方式（payment method）功能整体移除：订阅和付款记录上的引用列、
-- 预置数据表、以及功能清单里对应的条目一起删掉。

ALTER TABLE payment_record
    DROP CONSTRAINT IF EXISTS payment_records_payment_method_id_workspace_id_fkey;
ALTER TABLE payment_record DROP COLUMN IF EXISTS payment_method_id;

ALTER TABLE subscription
    DROP CONSTRAINT IF EXISTS subscriptions_payment_method_id_workspace_id_fkey;
ALTER TABLE subscription DROP COLUMN IF EXISTS payment_method_id;

DROP TABLE IF EXISTS payment_method;

DELETE FROM feature_catalog WHERE module = 'paymentmethod';
