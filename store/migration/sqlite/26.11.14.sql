ALTER TABLE attachment_storage_cleanup RENAME TO previous_attachment_cleanup;
CREATE TABLE attachment_storage_cleanup (
  job_id INTEGER PRIMARY KEY AUTOINCREMENT,
  uid TEXT NOT NULL,
  creator_id INTEGER NOT NULL,
  memo_id INTEGER,
  storage_type TEXT NOT NULL,
  reference TEXT NOT NULL,
  payload TEXT NOT NULL,
  next_attempt_ts BIGINT NOT NULL DEFAULT 0
);
INSERT INTO attachment_storage_cleanup (job_id, uid, creator_id, memo_id, storage_type, reference, payload, next_attempt_ts)
  SELECT attachment_id, uid, creator_id, memo_id, storage_type, reference, payload, next_attempt_ts
  FROM previous_attachment_cleanup;
DROP TABLE previous_attachment_cleanup;

-- Reclaim immutable bodies only after the SQLite mutation commits.
CREATE TABLE memo_body_cleanup (
  digest TEXT PRIMARY KEY NOT NULL
);
CREATE TRIGGER queue_changed_memo_body AFTER UPDATE OF body_digest ON memo
WHEN OLD.body_digest != '' AND OLD.body_digest != NEW.body_digest
BEGIN
  INSERT OR IGNORE INTO memo_body_cleanup (digest) VALUES (OLD.body_digest);
END;
CREATE TRIGGER queue_deleted_memo_body AFTER DELETE ON memo WHEN OLD.body_digest != ''
BEGIN
  INSERT OR IGNORE INTO memo_body_cleanup (digest) VALUES (OLD.body_digest);
END;

CREATE INDEX idx_attachment_cleanup_uid ON attachment_storage_cleanup(uid);
CREATE TRIGGER queue_replaced_attachment AFTER UPDATE OF reference, storage_type ON attachment
WHEN OLD.storage_type = 'LOCAL' AND (OLD.reference != NEW.reference OR OLD.storage_type != NEW.storage_type)
BEGIN
  INSERT INTO attachment_storage_cleanup (uid, creator_id, memo_id, storage_type, reference, payload)
  VALUES (OLD.uid, OLD.creator_id, OLD.memo_id, OLD.storage_type, OLD.reference, '{}');
END;

CREATE TABLE telegram_confirmation (
  bot_id TEXT NOT NULL,
  chat_id INTEGER NOT NULL,
  update_id INTEGER NOT NULL,
  message_id INTEGER NOT NULL,
  due_ts INTEGER NOT NULL,
  PRIMARY KEY (bot_id, chat_id, update_id)
);
CREATE INDEX idx_telegram_confirmation_due ON telegram_confirmation(bot_id, chat_id, due_ts DESC, update_id);

-- The retired provider settings can include unused API credentials.
DELETE FROM system_setting WHERE name = 'AI';
