package db

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"time"

	_ "modernc.org/sqlite"
)

// DB wraps the SQLite database connection.
type DB struct {
	db *sql.DB
}

// PostRow represents a post as stored in the database.
type PostRow struct {
	CID       string   `json:"cid"`
	Author    string   `json:"author"`
	Type      string   `json:"type"`
	Content   string   `json:"content"`
	Refs      []string `json:"refs"`
	Tags      []string `json:"tags"`
	Timestamp string   `json:"timestamp"`
	Signature string   `json:"signature"`
	Verified  bool     `json:"verified"`
	IndexedAt string   `json:"indexed_at"`
}

// StampRow represents a stamp record.
type StampRow struct {
	StampCID  string `json:"stamp_cid"`
	PostCID   string `json:"post_cid"`
	Moderator string `json:"moderator"`
	Tag       string `json:"tag"`
	Timestamp string `json:"timestamp"`
}

// ModeratorRow represents a moderator entry.
type ModeratorRow struct {
	DID     string `json:"did"`
	Tag     string `json:"tag"`
	AddedAt string `json:"added_at"`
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

	// Apply pragmas
	for _, pragma := range Pragmas {
		if _, err := sqlDB.ExecContext(ctx, pragma); err != nil {
			return nil, fmt.Errorf("setting pragma: %w", err)
		}
	}

	// Create schema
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

// HasPost checks if a post with the given CID is already indexed.
func (d *DB) HasPost(ctx context.Context, cid string) (bool, error) {
	var exists int
	err := d.db.QueryRowContext(ctx, `SELECT 1 FROM posts WHERE cid = ?`, cid).Scan(&exists)
	if err == sql.ErrNoRows {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	return true, nil
}

// InsertPost inserts a verified post into the database.
func (d *DB) InsertPost(ctx context.Context, cid string, p PostRow) error {
	refsJSON, _ := json.Marshal(p.Refs)
	tagsJSON, _ := json.Marshal(p.Tags)
	now := time.Now().UTC().Format(time.RFC3339)

	_, err := d.db.ExecContext(ctx, `
		INSERT INTO posts (cid, author, type, content, refs, tags, timestamp, signature, verified, indexed_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, 1, ?)`,
		cid, p.Author, p.Type, p.Content, string(refsJSON), string(tagsJSON),
		p.Timestamp, p.Signature, now,
	)
	return err
}

// InsertStamp inserts a stamp (moderator approval) record.
func (d *DB) InsertStamp(ctx context.Context, s StampRow) error {
	_, err := d.db.ExecContext(ctx, `
		INSERT OR IGNORE INTO stamps (stamp_cid, post_cid, moderator, tag, timestamp)
		VALUES (?, ?, ?, ?, ?)`,
		s.StampCID, s.PostCID, s.Moderator, s.Tag, s.Timestamp,
	)
	return err
}

// GetPost retrieves a single post by CID.
func (d *DB) GetPost(ctx context.Context, cid string) (*PostRow, error) {
	row := d.db.QueryRowContext(ctx, `
		SELECT cid, author, type, content, refs, tags, timestamp, signature, verified, indexed_at
		FROM posts WHERE cid = ?`, cid)
	return scanPost(row)
}

// Feed returns posts that have been stamped (approved) for a given tag.
func (d *DB) Feed(ctx context.Context, tag string, limit int) ([]PostRow, error) {
	if limit <= 0 {
		limit = 50
	}
	rows, err := d.db.QueryContext(ctx, `
		SELECT DISTINCT p.cid, p.author, p.type, p.content, p.refs, p.tags, p.timestamp, p.signature, p.verified, p.indexed_at
		FROM posts p
		JOIN stamps s ON s.post_cid = p.cid
		WHERE s.tag = ? AND p.type = 'post'
		ORDER BY p.timestamp DESC
		LIMIT ?`, tag, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	return scanPosts(rows)
}

// Pending returns posts that have NOT been stamped for a given tag.
func (d *DB) Pending(ctx context.Context, tag string, limit int) ([]PostRow, error) {
	if limit <= 0 {
		limit = 50
	}
	rows, err := d.db.QueryContext(ctx, `
		SELECT p.cid, p.author, p.type, p.content, p.refs, p.tags, p.timestamp, p.signature, p.verified, p.indexed_at
		FROM posts p
		WHERE p.type = 'post'
		  AND NOT EXISTS (SELECT 1 FROM stamps s WHERE s.post_cid = p.cid AND s.tag = ?)
		ORDER BY p.timestamp DESC
		LIMIT ?`, tag, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	return scanPosts(rows)
}

// Search performs full-text search on posts.
func (d *DB) Search(ctx context.Context, query string, limit int) ([]PostRow, error) {
	if limit <= 0 {
		limit = 50
	}
	rows, err := d.db.QueryContext(ctx, `
		SELECT p.cid, p.author, p.type, p.content, p.refs, p.tags, p.timestamp, p.signature, p.verified, p.indexed_at
		FROM posts p
		JOIN posts_fts f ON f.cid = p.cid
		WHERE posts_fts MATCH ?
		ORDER BY rank
		LIMIT ?`, query, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	return scanPosts(rows)
}

// IsModerator checks if a DID is a moderator for a given tag.
func (d *DB) IsModerator(ctx context.Context, did, tag string) (bool, error) {
	var exists int
	err := d.db.QueryRowContext(ctx,
		`SELECT 1 FROM moderators WHERE did = ? AND tag = ?`, did, tag).Scan(&exists)
	if err == sql.ErrNoRows {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	return true, nil
}

// AddModerator registers a DID as a moderator for a tag.
func (d *DB) AddModerator(ctx context.Context, did, tag string) error {
	now := time.Now().UTC().Format(time.RFC3339)
	_, err := d.db.ExecContext(ctx,
		`INSERT OR IGNORE INTO moderators (did, tag, added_at) VALUES (?, ?, ?)`,
		did, tag, now,
	)
	return err
}

// ListModerators returns all moderators for a given tag.
func (d *DB) ListModerators(ctx context.Context, tag string) ([]ModeratorRow, error) {
	rows, err := d.db.QueryContext(ctx,
		`SELECT did, tag, added_at FROM moderators WHERE tag = ? ORDER BY added_at`, tag)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var result []ModeratorRow
	for rows.Next() {
		var m ModeratorRow
		if err := rows.Scan(&m.DID, &m.Tag, &m.AddedAt); err != nil {
			return nil, err
		}
		result = append(result, m)
	}
	return result, rows.Err()
}

// scanPost scans a single row into a PostRow.
func scanPost(row *sql.Row) (*PostRow, error) {
	var p PostRow
	var refsJSON, tagsJSON string
	var verified int

	err := row.Scan(&p.CID, &p.Author, &p.Type, &p.Content, &refsJSON, &tagsJSON,
		&p.Timestamp, &p.Signature, &verified, &p.IndexedAt)
	if err == sql.ErrNoRows {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}

	p.Verified = verified == 1
	json.Unmarshal([]byte(refsJSON), &p.Refs)
	json.Unmarshal([]byte(tagsJSON), &p.Tags)
	if p.Refs == nil {
		p.Refs = []string{}
	}
	if p.Tags == nil {
		p.Tags = []string{}
	}
	return &p, nil
}

// scanPosts scans multiple rows into PostRow slices.
func scanPosts(rows *sql.Rows) ([]PostRow, error) {
	var result []PostRow
	for rows.Next() {
		var p PostRow
		var refsJSON, tagsJSON string
		var verified int

		if err := rows.Scan(&p.CID, &p.Author, &p.Type, &p.Content, &refsJSON, &tagsJSON,
			&p.Timestamp, &p.Signature, &verified, &p.IndexedAt); err != nil {
			return nil, err
		}

		p.Verified = verified == 1
		json.Unmarshal([]byte(refsJSON), &p.Refs)
		json.Unmarshal([]byte(tagsJSON), &p.Tags)
		if p.Refs == nil {
			p.Refs = []string{}
		}
		if p.Tags == nil {
			p.Tags = []string{}
		}
		result = append(result, p)
	}
	if result == nil {
		result = []PostRow{}
	}
	return result, rows.Err()
}
