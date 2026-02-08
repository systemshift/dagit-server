package db

// SQLite pragmas for optimal performance.
var Pragmas = []string{
	`PRAGMA journal_mode=WAL`,
	`PRAGMA foreign_keys=ON`,
	`PRAGMA busy_timeout=5000`,
	`PRAGMA synchronous=NORMAL`,
}

// Schema DDL statements.
var SchemaStatements = []string{
	// Posts table — every verified post
	`CREATE TABLE IF NOT EXISTS posts (
		cid        TEXT PRIMARY KEY,
		author     TEXT NOT NULL,
		type       TEXT NOT NULL DEFAULT 'post',
		content    TEXT NOT NULL,
		refs       TEXT NOT NULL DEFAULT '[]',
		tags       TEXT NOT NULL DEFAULT '[]',
		timestamp  TEXT NOT NULL,
		signature  TEXT NOT NULL,
		verified   INTEGER NOT NULL DEFAULT 0,
		indexed_at TEXT NOT NULL
	)`,

	// Stamps table — moderator approvals
	`CREATE TABLE IF NOT EXISTS stamps (
		stamp_cid  TEXT PRIMARY KEY,
		post_cid   TEXT NOT NULL,
		moderator  TEXT NOT NULL,
		tag        TEXT NOT NULL,
		timestamp  TEXT NOT NULL,
		FOREIGN KEY (post_cid) REFERENCES posts(cid)
	)`,

	// Moderators table — trusted DIDs per community tag
	`CREATE TABLE IF NOT EXISTS moderators (
		did      TEXT NOT NULL,
		tag      TEXT NOT NULL,
		added_at TEXT NOT NULL,
		PRIMARY KEY (did, tag)
	)`,

	// Indexes
	`CREATE INDEX IF NOT EXISTS idx_posts_author ON posts(author)`,
	`CREATE INDEX IF NOT EXISTS idx_posts_type ON posts(type)`,
	`CREATE INDEX IF NOT EXISTS idx_posts_timestamp ON posts(timestamp)`,
	`CREATE INDEX IF NOT EXISTS idx_stamps_post_cid ON stamps(post_cid)`,
	`CREATE INDEX IF NOT EXISTS idx_stamps_tag ON stamps(tag)`,
	`CREATE INDEX IF NOT EXISTS idx_stamps_moderator ON stamps(moderator)`,

	// FTS5 virtual table for full-text search
	`CREATE VIRTUAL TABLE IF NOT EXISTS posts_fts USING fts5(
		cid UNINDEXED,
		content,
		tags
	)`,

	// FTS sync triggers
	`CREATE TRIGGER IF NOT EXISTS posts_fts_insert AFTER INSERT ON posts BEGIN
		INSERT INTO posts_fts(cid, content, tags) VALUES (NEW.cid, NEW.content, NEW.tags);
	END`,

	`CREATE TRIGGER IF NOT EXISTS posts_fts_delete AFTER DELETE ON posts BEGIN
		DELETE FROM posts_fts WHERE cid = OLD.cid;
	END`,

	`CREATE TRIGGER IF NOT EXISTS posts_fts_update AFTER UPDATE OF content, tags ON posts BEGIN
		DELETE FROM posts_fts WHERE cid = OLD.cid;
		INSERT INTO posts_fts(cid, content, tags) VALUES (NEW.cid, NEW.content, NEW.tags);
	END`,
}
