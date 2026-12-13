-- Archive and delete used to be the same action: the UI's "archive"
-- wrote deleted_at. Now archive is the business state (status
-- cancelled/expired) and delete is the soft delete. Put rows archived
-- under the old behaviour back into the archive view; before this
-- change there was no user-facing delete, so every deleted_at row came
-- from that single archive action.

UPDATE subscription
SET deleted_at = NULL,
    updated_at = now()
WHERE deleted_at IS NOT NULL;