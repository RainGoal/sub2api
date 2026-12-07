ALTER TABLE payment_coupon_issue_batches
    DROP CONSTRAINT IF EXISTS payment_coupon_issue_batches_target_type_check,
    ADD CONSTRAINT payment_coupon_issue_batches_target_type_check
        CHECK (target_type IN ('specific_users', 'all_active_users', 'filtered_users'));
