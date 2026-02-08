package dagit

import (
	"crypto/ed25519"
	"fmt"
	"strings"

	"github.com/mr-tron/base58"
)

// ed25519MulticodecPrefix is the 2-byte multicodec prefix for Ed25519 public keys.
var ed25519MulticodecPrefix = []byte{0xed, 0x01}

// DecodeDID extracts the Ed25519 public key from a did:key DID.
// Input format: did:key:z6Mk...
func DecodeDID(did string) (ed25519.PublicKey, error) {
	const prefix = "did:key:z"
	if !strings.HasPrefix(did, prefix) {
		return nil, fmt.Errorf("invalid DID format: must start with %q", prefix)
	}

	encoded := did[len(prefix):]
	decoded, err := base58.Decode(encoded)
	if err != nil {
		return nil, fmt.Errorf("base58 decode failed: %w", err)
	}

	if len(decoded) != 34 {
		return nil, fmt.Errorf("decoded key wrong length: got %d, want 34", len(decoded))
	}

	if decoded[0] != ed25519MulticodecPrefix[0] || decoded[1] != ed25519MulticodecPrefix[1] {
		return nil, fmt.Errorf("invalid multicodec prefix: got %x%x, want ed01", decoded[0], decoded[1])
	}

	return ed25519.PublicKey(decoded[2:]), nil
}
