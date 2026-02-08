package dagit

import (
	"crypto/ed25519"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"sort"
)

// signingPayload builds the canonical signing payload for a post.
// It produces deterministic JSON: sorted keys, no whitespace, excluding the "signature" field.
func signingPayload(p *Post) ([]byte, error) {
	// Build a map of all fields except signature
	m := map[string]any{
		"v":         p.V,
		"type":      p.Type,
		"content":   p.Content,
		"author":    p.Author,
		"refs":      p.Refs,
		"tags":      p.Tags,
		"timestamp": p.Timestamp,
	}

	// Ensure refs and tags are empty arrays, not null
	if m["refs"] == nil {
		m["refs"] = []string{}
	}
	if m["tags"] == nil {
		m["tags"] = []string{}
	}

	// Sort keys and build canonical JSON
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)

	// Build ordered JSON manually for deterministic output
	buf := []byte("{")
	for i, k := range keys {
		if i > 0 {
			buf = append(buf, ',')
		}
		keyJSON, err := json.Marshal(k)
		if err != nil {
			return nil, fmt.Errorf("marshal key %q: %w", k, err)
		}
		valJSON, err := json.Marshal(m[k])
		if err != nil {
			return nil, fmt.Errorf("marshal value for %q: %w", k, err)
		}
		buf = append(buf, keyJSON...)
		buf = append(buf, ':')
		buf = append(buf, valJSON...)
	}
	buf = append(buf, '}')

	return buf, nil
}

// VerifySignature checks that the post's signature is valid for the author's DID.
func VerifySignature(p *Post) (bool, error) {
	if p.Signature == "" {
		return false, fmt.Errorf("post has no signature")
	}

	pubkey, err := DecodeDID(p.Author)
	if err != nil {
		return false, fmt.Errorf("decode author DID: %w", err)
	}

	sig, err := base64.StdEncoding.DecodeString(p.Signature)
	if err != nil {
		return false, fmt.Errorf("base64 decode signature: %w", err)
	}

	if len(sig) != ed25519.SignatureSize {
		return false, fmt.Errorf("signature wrong length: got %d, want %d", len(sig), ed25519.SignatureSize)
	}

	payload, err := signingPayload(p)
	if err != nil {
		return false, fmt.Errorf("build signing payload: %w", err)
	}

	return ed25519.Verify(pubkey, payload, sig), nil
}
