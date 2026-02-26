package db

import (
	"context"
	"database/sql"
	"fmt"
	"time"

	_ "modernc.org/sqlite"
)

// DB wraps the SQLite database connection.
type DB struct {
	db *sql.DB
}

// MemberRow represents a registered community member.
type MemberRow struct {
	DID      string `json:"did"`
	Alias    string `json:"alias"`
	AddedAt  string `json:"added_at"`
	LastSync string `json:"last_sync"`
}

// SeenPostRow represents a post the server has encountered.
type SeenPostRow struct {
	CID       string `json:"cid"`
	Author    string `json:"author"`
	Timestamp string `json:"timestamp"`
	Status    string `json:"status"`
	Reason    string `json:"reason"`
	FirstSeen string `json:"first_seen"`
}

// Open creates a new database connection and initializes the schema.
func Open(ctx context.Context, dbPath string) (*DB, error) {
	sqlDB, err := sql.Open("sqlite", dbPath)
	if err != nil {
		return nil, fmt.Errorf("opening sqlite: %w", err)
	}

	if err := sqlDB.PingContext(ctx); err != nil {
		return nil, fmt.Errorf("pinging sqlite: %w", err)
	}

	for _, pragma := range Pragmas {
		if _, err := sqlDB.ExecContext(ctx, pragma); err != nil {
			return nil, fmt.Errorf("setting pragma: %w", err)
		}
	}

	for _, stmt := range SchemaStatements {
		if _, err := sqlDB.ExecContext(ctx, stmt); err != nil {
			return nil, fmt.Errorf("creating schema: %w", err)
		}
	}

	return &DB{db: sqlDB}, nil
}

// Close closes the database connection.
func (d *DB) Close() error {
	return d.db.Close()
}

// --- Members ---

// AddMember registers a DID as a community member.
func (d *DB) AddMember(ctx context.Context, did, alias string) error {
	now := time.Now().UTC().Format(time.RFC3339)
	_, err := d.db.ExecContext(ctx,
		`INSERT OR IGNORE INTO members (did, alias, added_at) VALUES (?, ?, ?)`,
		did, alias, now,
	)
	return err
}

// ListMembers returns all registered members.
func (d *DB) ListMembers(ctx context.Context) ([]MemberRow, error) {
	rows, err := d.db.QueryContext(ctx,
		`SELECT did, alias, added_at, last_sync FROM members ORDER BY added_at`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var result []MemberRow
	for rows.Next() {
		var m MemberRow
		if err := rows.Scan(&m.DID, &m.Alias, &m.AddedAt, &m.LastSync); err != nil {
			return nil, err
		}
		result = append(result, m)
	}
	if result == nil {
		result = []MemberRow{}
	}
	return result, rows.Err()
}

// UpdateMemberSync updates the last_sync timestamp for a member.
func (d *DB) UpdateMemberSync(ctx context.Context, did string) error {
	now := time.Now().UTC().Format(time.RFC3339)
	_, err := d.db.ExecContext(ctx,
		`UPDATE members SET last_sync = ? WHERE did = ?`, now, did)
	return err
}

// --- Seen Posts ---

// HasSeenPost checks if a post CID has already been encountered.
func (d *DB) HasSeenPost(ctx context.Context, cid string) (bool, error) {
	var exists int
	err := d.db.QueryRowContext(ctx,
		`SELECT 1 FROM seen_posts WHERE cid = ?`, cid).Scan(&exists)
	if err == sql.ErrNoRows {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	return true, nil
}

// RecordPost inserts a seen post with the given status and reason.
func (d *DB) RecordPost(ctx context.Context, cid, author, timestamp, status, reason string) error {
	now := time.Now().UTC().Format(time.RFC3339)
	_, err := d.db.ExecContext(ctx,
		`INSERT OR IGNORE INTO seen_posts (cid, author, timestamp, status, reason, first_seen)
		 VALUES (?, ?, ?, ?, ?, ?)`,
		cid, author, timestamp, status, reason, now,
	)
	return err
}

// ApprovedPostCIDs returns CIDs of approved posts, newest first, up to limit.
func (d *DB) ApprovedPostCIDs(ctx context.Context, limit int) ([]SeenPostRow, error) {
	if limit <= 0 {
		limit = 500
	}
	rows, err := d.db.QueryContext(ctx,
		`SELECT cid, author, timestamp, status, reason, first_seen
		 FROM seen_posts WHERE status = 'approved'
		 ORDER BY timestamp DESC LIMIT ?`, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var result []SeenPostRow
	for rows.Next() {
		var p SeenPostRow
		if err := rows.Scan(&p.CID, &p.Author, &p.Timestamp, &p.Status, &p.Reason, &p.FirstSeen); err != nil {
			return nil, err
		}
		result = append(result, p)
	}
	if result == nil {
		result = []SeenPostRow{}
	}
	return result, rows.Err()
}

// CountRecentByAuthor counts posts from an author with status 'approved'
// recorded since the given cutoff time (for rate limiting).
func (d *DB) CountRecentByAuthor(ctx context.Context, author, since string) (int, error) {
	var count int
	err := d.db.QueryRowContext(ctx,
		`SELECT COUNT(*) FROM seen_posts
		 WHERE author = ? AND status = 'approved' AND first_seen >= ?`,
		author, since).Scan(&count)
	return count, err
}
