package api

import (
	"encoding/json"
	"log"
	"net/http"
	"strconv"

	"github.com/go-chi/chi/v5"

	"github.com/systemshift/dagit-server/internal/db"
	"github.com/systemshift/dagit-server/internal/ingest"
	"github.com/systemshift/dagit-server/internal/ipfs"
)

// Server holds dependencies for HTTP handlers.
type Server struct {
	DB   *db.DB
	IPFS *ipfs.Client
}

// HealthCheck returns server status.
func (s *Server) HealthCheck(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, map[string]string{
		"status": "ok",
		"ipfs":   boolStr(s.IPFS.IsAvailable()),
	})
}

// Submit accepts a CID, fetches from IPFS, verifies, and indexes.
func (s *Server) Submit(w http.ResponseWriter, r *http.Request) {
	var req struct {
		CID string `json:"cid"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid JSON"})
		return
	}
	if req.CID == "" {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "cid is required"})
		return
	}

	result, err := ingest.Submit(r.Context(), s.DB, s.IPFS, req.CID)
	if err != nil {
		log.Printf("submit error for %s: %v", req.CID, err)
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
		return
	}

	writeJSON(w, http.StatusOK, result)
}

// Feed returns approved posts for a tag.
func (s *Server) Feed(w http.ResponseWriter, r *http.Request) {
	tag := r.URL.Query().Get("tag")
	if tag == "" {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "tag parameter is required"})
		return
	}

	limit := queryInt(r, "limit", 50)
	posts, err := s.DB.Feed(r.Context(), tag, limit)
	if err != nil {
		log.Printf("feed error: %v", err)
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
		return
	}

	writeJSON(w, http.StatusOK, posts)
}

// Pending returns posts awaiting moderation for a tag.
func (s *Server) Pending(w http.ResponseWriter, r *http.Request) {
	tag := r.URL.Query().Get("tag")
	if tag == "" {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "tag parameter is required"})
		return
	}

	limit := queryInt(r, "limit", 50)
	posts, err := s.DB.Pending(r.Context(), tag, limit)
	if err != nil {
		log.Printf("pending error: %v", err)
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
		return
	}

	writeJSON(w, http.StatusOK, posts)
}

// GetPost returns a single post by CID.
func (s *Server) GetPost(w http.ResponseWriter, r *http.Request) {
	cid := chi.URLParam(r, "cid")
	if cid == "" {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "cid is required"})
		return
	}

	post, err := s.DB.GetPost(r.Context(), cid)
	if err != nil {
		log.Printf("get post error: %v", err)
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
		return
	}
	if post == nil {
		writeJSON(w, http.StatusNotFound, map[string]string{"error": "not found"})
		return
	}

	writeJSON(w, http.StatusOK, post)
}

// Search performs full-text search on posts.
func (s *Server) Search(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query().Get("q")
	if q == "" {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "q parameter is required"})
		return
	}

	limit := queryInt(r, "limit", 50)
	posts, err := s.DB.Search(r.Context(), q, limit)
	if err != nil {
		log.Printf("search error: %v", err)
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
		return
	}

	writeJSON(w, http.StatusOK, posts)
}

// AddModerator registers a DID as moderator for a tag.
func (s *Server) AddModerator(w http.ResponseWriter, r *http.Request) {
	var req struct {
		DID string `json:"did"`
		Tag string `json:"tag"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid JSON"})
		return
	}
	if req.DID == "" || req.Tag == "" {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "did and tag are required"})
		return
	}

	if err := s.DB.AddModerator(r.Context(), req.DID, req.Tag); err != nil {
		log.Printf("add moderator error: %v", err)
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
		return
	}

	writeJSON(w, http.StatusOK, map[string]string{"status": "ok", "did": req.DID, "tag": req.Tag})
}

// ListModerators returns moderators for a tag.
func (s *Server) ListModerators(w http.ResponseWriter, r *http.Request) {
	tag := r.URL.Query().Get("tag")
	if tag == "" {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "tag parameter is required"})
		return
	}

	mods, err := s.DB.ListModerators(r.Context(), tag)
	if err != nil {
		log.Printf("list moderators error: %v", err)
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
		return
	}
	if mods == nil {
		mods = []db.ModeratorRow{}
	}

	writeJSON(w, http.StatusOK, mods)
}

// writeJSON writes a JSON response with the given status code.
func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	json.NewEncoder(w).Encode(v)
}

// queryInt reads an integer query parameter with a default.
func queryInt(r *http.Request, key string, defaultVal int) int {
	s := r.URL.Query().Get(key)
	if s == "" {
		return defaultVal
	}
	v, err := strconv.Atoi(s)
	if err != nil || v <= 0 {
		return defaultVal
	}
	return v
}

func boolStr(b bool) string {
	if b {
		return "available"
	}
	return "unavailable"
}
