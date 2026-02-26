package feed

import (
	"log"
	"time"

	"github.com/systemshift/dagit-server/internal/ipfs"
)

// Syncer periodically polls member feeds in the background.
type Syncer struct {
	manager  *Manager
	ipfs     *ipfs.Client
	interval time.Duration
	stopCh   chan struct{}
	doneCh   chan struct{}
}

// NewSyncer creates a syncer that polls at the given interval.
func NewSyncer(manager *Manager, ipfsClient *ipfs.Client, interval time.Duration) *Syncer {
	return &Syncer{
		manager:  manager,
		ipfs:     ipfsClient,
		interval: interval,
		stopCh:   make(chan struct{}),
		doneCh:   make(chan struct{}),
	}
}

// Start launches the background polling goroutine.
func (s *Syncer) Start() {
	go func() {
		defer close(s.doneCh)
		ticker := time.NewTicker(s.interval)
		defer ticker.Stop()

		for {
			select {
			case <-s.stopCh:
				return
			case <-ticker.C:
				if !s.ipfs.IsAvailable() {
					log.Println("sync: Kubo not available, skipping")
					continue
				}
				if err := s.manager.SyncAll(); err != nil {
					log.Printf("sync error: %v", err)
				}
			}
		}
	}()
}

// Stop signals the syncer to stop and waits for it to finish.
func (s *Syncer) Stop() {
	close(s.stopCh)
	<-s.doneCh
}
