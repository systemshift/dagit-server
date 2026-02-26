package feed

import (
	"context"
	"encoding/json"
	"fmt"
	"log"
	"sync"

	"github.com/systemshift/dagit-server/internal/dagit"
	"github.com/systemshift/dagit-server/internal/db"
	"github.com/systemshift/dagit-server/internal/identity"
	"github.com/systemshift/dagit-server/internal/ipfs"
)

const kuboKeyName = "dagitserver-did"

// FeedIndex is the IPNS-published feed index.
type FeedIndex struct {
	Author string      `json:"author"`
	Posts  []FeedEntry `json:"posts"`
}

// FeedEntry is one item in a feed index.
type FeedEntry struct {
	CID       string `json:"cid"`
	Timestamp string `json:"timestamp"`
}

// Config holds sync parameters.
type Config struct {
	CommunityTag string
	FeedCap      int
	RateLimit    int
}

// Manager handles polling member feeds, filtering, and publishing the curated feed.
type Manager struct {
	ipfs     *ipfs.Client
	db       *db.DB
	identity *identity.Identity
	config   Config
	mu       sync.Mutex
}

// NewManager creates a feed Manager.
func NewManager(ipfsClient *ipfs.Client, database *db.DB, id *identity.Identity, cfg Config) *Manager {
	return &Manager{
		ipfs:     ipfsClient,
		db:       database,
		identity: id,
		config:   cfg,
	}
}

// EnsureKuboKey imports the server's Ed25519 key into Kubo if not already present.
func (m *Manager) EnsureKuboKey() error {
	keys, err := m.ipfs.KeyList()
	if err != nil {
		return fmt.Errorf("list keys: %w", err)
	}
	for _, k := range keys {
		if k.Name == kuboKeyName {
			return nil
		}
	}

	pem, err := m.identity.KeyPEM()
	if err != nil {
		return fmt.Errorf("build PEM: %w", err)
	}

	return m.ipfs.KeyImport(kuboKeyName, pem)
}

// SyncAll polls all member feeds, verifies and filters posts, pins approved ones,
// and publishes the curated community feed.
func (m *Manager) SyncAll() error {
	ctx := context.Background()
	members, err := m.db.ListMembers(ctx)
	if err != nil {
		return fmt.Errorf("list members: %w", err)
	}
	if len(members) == 0 {
		return nil
	}

	// Rate limit tracking: count new approvals per member this cycle
	cycleApprovals := make(map[string]int)
	var approvalsMu sync.Mutex

	// Process members with bounded concurrency
	sem := make(chan struct{}, 5)
	var wg sync.WaitGroup

	for _, member := range members {
		wg.Add(1)
		go func(did string) {
			defer wg.Done()
			sem <- struct{}{}
			defer func() { <-sem }()

			if err := m.syncMember(ctx, did, cycleApprovals, &approvalsMu); err != nil {
				log.Printf("sync %s: %v", did[:20], err)
			}
		}(member.DID)
	}
	wg.Wait()

	// Publish the curated feed
	if err := m.publishFeed(ctx); err != nil {
		return fmt.Errorf("publish feed: %w", err)
	}

	return nil
}

// syncMember resolves one member's IPNS feed, fetches new posts, and processes them.
func (m *Manager) syncMember(ctx context.Context, did string, cycleApprovals map[string]int, mu *sync.Mutex) error {
	// Derive IPNS name from DID
	ipnsName, err := identity.DIDToIPNSName(did)
	if err != nil {
		return fmt.Errorf("derive IPNS name: %w", err)
	}

	// Resolve IPNS → CID
	feedCID, err := m.ipfs.NameResolve(ipnsName)
	if err != nil {
		return fmt.Errorf("resolve IPNS: %w", err)
	}

	// Fetch feed index
	var feed FeedIndex
	if err := m.ipfs.CatJSON(feedCID, &feed); err != nil {
		return fmt.Errorf("fetch feed: %w", err)
	}

	for _, entry := range feed.Posts {
		// Check dedup
		seen, err := m.db.HasSeenPost(ctx, entry.CID)
		if err != nil {
			log.Printf("dedup check %s: %v", entry.CID[:12], err)
			continue
		}
		if seen {
			continue
		}

		// Check cycle rate limit
		mu.Lock()
		count := cycleApprovals[did]
		mu.Unlock()
		if count >= m.config.RateLimit {
			m.db.RecordPost(ctx, entry.CID, did, entry.Timestamp, "rejected", "rate limit exceeded")
			continue
		}

		// Fetch the actual post from IPFS
		postData, err := m.ipfs.Cat(entry.CID)
		if err != nil {
			log.Printf("fetch post %s: %v", entry.CID[:12], err)
			continue
		}

		var post dagit.Post
		if err := json.Unmarshal(postData, &post); err != nil {
			m.db.RecordPost(ctx, entry.CID, did, entry.Timestamp, "rejected", "invalid JSON")
			continue
		}

		// Verify signature
		valid, err := dagit.VerifySignature(&post)
		if err != nil || !valid {
			m.db.RecordPost(ctx, entry.CID, did, entry.Timestamp, "rejected", "bad signature")
			continue
		}

		// Verify author matches member DID
		if post.Author != did {
			m.db.RecordPost(ctx, entry.CID, did, entry.Timestamp, "rejected", "author mismatch")
			continue
		}

		// Check community tag
		if !hasTag(post.Tags, m.config.CommunityTag) {
			// Skip silently — not tagged for this community
			m.db.RecordPost(ctx, entry.CID, post.Author, post.Timestamp, "seen", "no community tag")
			continue
		}

		// Pin and approve
		if err := m.ipfs.Pin(entry.CID); err != nil {
			log.Printf("pin %s: %v", entry.CID[:12], err)
		}
		m.db.RecordPost(ctx, entry.CID, post.Author, post.Timestamp, "approved", "")

		mu.Lock()
		cycleApprovals[did]++
		mu.Unlock()
	}

	// Update last sync time
	m.db.UpdateMemberSync(ctx, did)
	return nil
}

// publishFeed builds the curated feed index and publishes it to IPNS.
func (m *Manager) publishFeed(ctx context.Context) error {
	approved, err := m.db.ApprovedPostCIDs(ctx, m.config.FeedCap)
	if err != nil {
		return fmt.Errorf("query approved posts: %w", err)
	}

	feed := FeedIndex{
		Author: m.identity.DID,
		Posts:  make([]FeedEntry, 0, len(approved)),
	}
	for _, p := range approved {
		feed.Posts = append(feed.Posts, FeedEntry{
			CID:       p.CID,
			Timestamp: p.Timestamp,
		})
	}

	data, err := json.Marshal(feed)
	if err != nil {
		return fmt.Errorf("marshal feed: %w", err)
	}

	feedCID, err := m.ipfs.Add(data)
	if err != nil {
		return fmt.Errorf("add feed to IPFS: %w", err)
	}

	if err := m.ipfs.NamePublish(feedCID, kuboKeyName); err != nil {
		return fmt.Errorf("publish IPNS: %w", err)
	}

	log.Printf("published curated feed: %d posts, CID=%s", len(feed.Posts), feedCID)
	return nil
}

// hasTag checks if a tag slice contains the target tag.
func hasTag(tags []string, target string) bool {
	for _, t := range tags {
		if t == target {
			return true
		}
	}
	return false
}
