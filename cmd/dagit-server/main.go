package main

import (
	"context"
	"log"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/go-chi/chi/v5/middleware"

	"github.com/systemshift/dagit-server/internal/api"
	"github.com/systemshift/dagit-server/internal/db"
	"github.com/systemshift/dagit-server/internal/ipfs"
)

func getEnv(key, defaultValue string) string {
	if value := os.Getenv(key); value != "" {
		return value
	}
	return defaultValue
}

func main() {
	port := getEnv("PORT", "5000")
	dbPath := getEnv("DAGIT_DB", "dagit_server.db")
	ipfsAPI := getEnv("IPFS_API", "http://localhost:5001/api/v0")

	ctx := context.Background()

	// Open database
	database, err := db.Open(ctx, dbPath)
	if err != nil {
		log.Fatalf("Failed to open database: %v", err)
	}
	defer database.Close()

	// Create IPFS client
	ipfsClient := ipfs.NewClient(ipfsAPI)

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

	r.Route("/api", func(r chi.Router) {
		r.Post("/submit", apiServer.Submit)
		r.Get("/feed", apiServer.Feed)
		r.Get("/pending", apiServer.Pending)
		r.Get("/post/{cid}", apiServer.GetPost)
		r.Get("/search", apiServer.Search)
		r.Post("/moderators", apiServer.AddModerator)
		r.Get("/moderators", apiServer.ListModerators)
	})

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

	log.Println("Shutting down server...")

	shutdownCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	if err := srv.Shutdown(shutdownCtx); err != nil {
		log.Fatalf("Server forced to shutdown: %v", err)
	}

	log.Println("Server exited")
}
