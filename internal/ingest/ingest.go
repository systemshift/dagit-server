package ingest

import (
	"context"
	"encoding/json"
	"fmt"

	"github.com/systemshift/dagit-server/internal/dagit"
	"github.com/systemshift/dagit-server/internal/db"
	"github.com/systemshift/dagit-server/internal/ipfs"
)

// Result describes the outcome of a submit operation.
type Result struct {
	CID     string `json:"cid"`
	Status  string `json:"status"` // "indexed", "skipped", "stamp_recorded", "rejected"
	Message string `json:"message,omitempty"`
}

// Submit fetches a CID from IPFS, verifies it, and indexes it.
func Submit(ctx context.Context, database *db.DB, client *ipfs.Client, cid string) (*Result, error) {
	// 1. Check if already indexed
	exists, err := database.HasPost(ctx, cid)
	if err != nil {
		return nil, fmt.Errorf("checking if post exists: %w", err)
	}
	if exists {
		return &Result{CID: cid, Status: "skipped", Message: "already indexed"}, nil
	}

	// 2. Fetch from IPFS
	data, err := client.Cat(cid)
	if err != nil {
		return nil, fmt.Errorf("fetching from IPFS: %w", err)
	}

	// 3. Parse into Post
	var post dagit.Post
	if err := json.Unmarshal(data, &post); err != nil {
		return nil, fmt.Errorf("parsing post JSON: %w", err)
	}

	// 4. Validate schema version
	if post.V != dagit.MessageVersion {
		return &Result{CID: cid, Status: "rejected", Message: fmt.Sprintf("unsupported version: %d", post.V)}, nil
	}

	// 5. Verify signature
	valid, err := dagit.VerifySignature(&post)
	if err != nil {
		return &Result{CID: cid, Status: "rejected", Message: fmt.Sprintf("signature verification error: %v", err)}, nil
	}
	if !valid {
		return &Result{CID: cid, Status: "rejected", Message: "invalid signature"}, nil
	}

	// Ensure refs/tags are non-nil for storage
	if post.Refs == nil {
		post.Refs = []string{}
	}
	if post.Tags == nil {
		post.Tags = []string{}
	}

	// 6. Insert into posts table
	row := db.PostRow{
		Author:    post.Author,
		Type:      post.Type,
		Content:   post.Content,
		Refs:      post.Refs,
		Tags:      post.Tags,
		Timestamp: post.Timestamp,
		Signature: post.Signature,
	}
	if err := database.InsertPost(ctx, cid, row); err != nil {
		return nil, fmt.Errorf("inserting post: %w", err)
	}

	// 7. If type == "stamp", process as moderator approval
	if post.Type == "stamp" {
		return processStamp(ctx, database, cid, &post)
	}

	return &Result{CID: cid, Status: "indexed"}, nil
}

// processStamp handles a stamp-type post: checks moderator status and records the stamp.
func processStamp(ctx context.Context, database *db.DB, stampCID string, post *dagit.Post) (*Result, error) {
	if len(post.Refs) == 0 {
		return &Result{CID: stampCID, Status: "indexed", Message: "stamp has no refs, indexed as post only"}, nil
	}
	if len(post.Tags) == 0 {
		return &Result{CID: stampCID, Status: "indexed", Message: "stamp has no tags, indexed as post only"}, nil
	}

	targetCID := post.Refs[0]
	tag := post.Tags[0]

	// Check if author is a moderator for this tag
	isMod, err := database.IsModerator(ctx, post.Author, tag)
	if err != nil {
		return nil, fmt.Errorf("checking moderator status: %w", err)
	}
	if !isMod {
		return &Result{CID: stampCID, Status: "indexed", Message: "author is not a moderator for tag " + tag}, nil
	}

	// Record the stamp
	stamp := db.StampRow{
		StampCID:  stampCID,
		PostCID:   targetCID,
		Moderator: post.Author,
		Tag:       tag,
		Timestamp: post.Timestamp,
	}
	if err := database.InsertStamp(ctx, stamp); err != nil {
		return nil, fmt.Errorf("inserting stamp: %w", err)
	}

	return &Result{CID: stampCID, Status: "stamp_recorded", Message: fmt.Sprintf("approved %s for %s", targetCID, tag)}, nil
}
