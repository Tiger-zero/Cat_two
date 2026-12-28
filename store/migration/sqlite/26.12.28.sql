-- Independent Markdown snapshots survive collection of retired body files.
CREATE TABLE memo_version (
  memo_id INTEGER NOT NULL,
  creator_id INTEGER NOT NULL,
  revision INTEGER NOT NULL,
  snapshot_ts INTEGER NOT NULL DEFAULT (unixepoch()),
  content TEXT NOT NULL,
  PRIMARY KEY (memo_id, revision)
);
CREATE INDEX idx_memo_version_expiry ON memo_version(snapshot_ts);

CREATE TRIGGER snapshot_memo_content AFTER UPDATE OF content ON memo
WHEN OLD.content <> NEW.content
BEGIN
  INSERT INTO memo_version (memo_id, creator_id, revision, content)
  VALUES (OLD.id, OLD.creator_id, OLD.revision, OLD.content);
END;

-- The SQLite driver runs with foreign keys off.
CREATE TRIGGER delete_memo_versions AFTER DELETE ON memo
BEGIN
  DELETE FROM memo_version WHERE memo_id = OLD.id;
END;
