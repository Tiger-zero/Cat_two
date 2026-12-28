-- Daily review batches are retained even when no notes qualify.
CREATE TABLE review_day (
  user_id INTEGER NOT NULL,
  day TEXT NOT NULL CHECK (date(day, '+0 days') IS day),
  version INTEGER NOT NULL DEFAULT 1,
  PRIMARY KEY (user_id, day)
);

CREATE TABLE review_item (
  user_id INTEGER NOT NULL,
  day TEXT NOT NULL CHECK (date(day, '+0 days') IS day),
  memo_id INTEGER NOT NULL,
  position INTEGER NOT NULL,
  state INTEGER NOT NULL DEFAULT 0 CHECK (state BETWEEN 0 AND 3),
  processed_ts INTEGER,
  PRIMARY KEY (user_id, day, memo_id),
  UNIQUE (user_id, day, position)
);
CREATE INDEX idx_review_item_memo_id ON review_item(memo_id);
