package main

import (
	"context"
	"log"
	"net/http"
	"os"
	"os/signal"
	"strconv"
	"syscall"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/go-chi/chi/v5/middleware"

	"github.com/systemshift/dagit-server/internal/api"
	"github.com/systemshift/dagit-server/internal/db"
	"github.com/systemshift/dagit-server/internal/feed"
	"github.com/systemshift/dagit-server/internal/identity"
	"github.com/systemshift/dagit-server/internal/ipfs"
)

func getEnv(key, defaultValue string) string {
	if value := os.Getenv(key); value != "" {
		return value
	}
	return defaultValue
}

func getEnvInt(key string, defaultValue int) int {
	s := os.Getenv(key)
	if s == "" {
		return defaultValue
	}
	v, err := strconv.Atoi(s)
	if err != nil {
		return defaultValue
	}
	return v
}

func getEnvDuration(key string, defaultValue time.Duration) time.Duration {
	s := os.Getenv(key)
	if s == "" {
		return defaultValue
	}
	d, err := time.ParseDuration(s)
	if err != nil {
		return defaultValue
	}
	return d
}

func main() {
	port := getEnv("PORT", "5000")
	dbPath := getEnv("DAGIT_DB", "dagitserver.db")
	ipfsAPI := getEnv("IPFS_API", "http://localhost:5001/api/v0")
	identityPath := getEnv("DAGITSERVER_IDENTITY", "")
	communityTag := getEnv("COMMUNITY_TAG", "paper-trail")
	syncInterval := getEnvDuration("SYNC_INTERVAL", 5*time.Minute)
	feedCap := getEnvInt("FEED_CAP", 500)
	rateLimit := getEnvInt("RATE_LIMIT", 10)

	ctx := context.Background()

	// Load or generate server identity
	id, err := identity.LoadIdentity(identityPath)
	if err != nil {
		log.Fatalf("Failed to load identity: %v", err)
	}
	log.Printf("Server DID: %s", id.DID)

	// Derive and print IPNS name
	ipnsName, err := identity.DIDToIPNSName(id.DID)
	if err != nil {
		log.Fatalf("Failed to derive IPNS name: %v", err)
	}
	log.Printf("IPNS name: %s", ipnsName)

	// Create IPFS client
	ipfsClient := ipfs.NewClient(ipfsAPI)

	// Open database
	database, err := db.Open(ctx, dbPath)
	if err != nil {
		log.Fatalf("Failed to open database: %v", err)
	}
	defer database.Close()

	// Create feed manager
	mgr := feed.NewManager(ipfsClient, database, id, feed.Config{
		CommunityTag: communityTag,
		FeedCap:      feedCap,
		RateLimit:    rateLimit,
	})

	// Import key into Kubo (best-effort at startup)
	if ipfsClient.IsAvailable() {
		if err := mgr.EnsureKuboKey(); err != nil {
			log.Printf("Warning: could not import key into Kubo: %v", err)
		} else {
			log.Println("Kubo key imported successfully")
		}
	} else {
		log.Println("Warning: Kubo not available at startup")
	}

	// Start background syncer
	syncer := feed.NewSyncer(mgr, ipfsClient, syncInterval)
	syncer.Start()
	log.Printf("Feed syncer started (interval=%s, tag=%s)", syncInterval, communityTag)

	// Create API server
	apiServer := &api.Server{
		DB:   database,
		IPFS: ipfsClient,
	}

	// Set up router
	r := chi.NewRouter()
	r.Use(middleware.Logger)
	r.Use(middleware.Recoverer)

	r.Get("/health", apiServer.HealthCheck)
	r.Post("/register", apiServer.Register)

	// Create HTTP server
	srv := &http.Server{
		Addr:         ":" + port,
		Handler:      r,
		ReadTimeout:  15 * time.Second,
		WriteTimeout: 15 * time.Second,
		IdleTimeout:  60 * time.Second,
	}

	// Start server in goroutine
	go func() {
		log.Printf("Starting dagit-server on http://localhost:%s", port)
		if err := srv.ListenAndServe(); err != nil && err != http.ErrServerClosed {
			log.Fatalf("Server failed: %v", err)
		}
	}()

	// Wait for interrupt signal
	quit := make(chan os.Signal, 1)
	signal.Notify(quit, syscall.SIGINT, syscall.SIGTERM)
	<-quit

	log.Println("Shutting down...")
	syncer.Stop()

	shutdownCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	if err := srv.Shutdown(shutdownCtx); err != nil {
		log.Fatalf("Server forced to shutdown: %v", err)
	}

	log.Println("Server exited")
}
