package api

import (
	"encoding/json"
	"log"
	"net/http"
	"strings"

	"github.com/systemshift/dagit-server/internal/db"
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

// Register accepts a DID and adds it as a community member.
func (s *Server) Register(w http.ResponseWriter, r *http.Request) {
	var req struct {
		DID   string `json:"did"`
		Alias string `json:"alias"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid JSON"})
		return
	}
	if req.DID == "" || !strings.HasPrefix(req.DID, "did:key:z") {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "valid did is required (did:key:z...)"})
		return
	}

	if err := s.DB.AddMember(r.Context(), req.DID, req.Alias); err != nil {
		log.Printf("register error: %v", err)
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
		return
	}

	writeJSON(w, http.StatusOK, map[string]string{"status": "registered", "did": req.DID})
}

// writeJSON writes a JSON response with the given status code.
func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	json.NewEncoder(w).Encode(v)
}

func boolStr(b bool) string {
	if b {
		return "available"
	}
	return "unavailable"
}
