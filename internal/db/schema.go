package db

// Pragmas for optimal SQLite performance.
var Pragmas = []string{
	`PRAGMA journal_mode=WAL`,
	`PRAGMA foreign_keys=ON`,
	`PRAGMA busy_timeout=5000`,
	`PRAGMA synchronous=NORMAL`,
}

// SchemaStatements defines the new supernode schema.
var SchemaStatements = []string{
	// Members table — registered DIDs
	`CREATE TABLE IF NOT EXISTS members (
		did        TEXT PRIMARY KEY,
		alias      TEXT NOT NULL DEFAULT '',
		added_at   TEXT NOT NULL,
		last_sync  TEXT NOT NULL DEFAULT ''
	)`,

	// Seen posts table — dedup and moderation log
	`CREATE TABLE IF NOT EXISTS seen_posts (
		cid        TEXT PRIMARY KEY,
		author     TEXT NOT NULL,
		timestamp  TEXT NOT NULL,
		status     TEXT NOT NULL DEFAULT 'seen',
		reason     TEXT NOT NULL DEFAULT '',
		first_seen TEXT NOT NULL
	)`,

	// Indexes
	`CREATE INDEX IF NOT EXISTS idx_seen_posts_author ON seen_posts(author)`,
	`CREATE INDEX IF NOT EXISTS idx_seen_posts_status ON seen_posts(status)`,
}
