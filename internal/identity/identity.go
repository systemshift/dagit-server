package identity

import (
	"crypto/ed25519"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"math/big"
	"os"
	"path/filepath"
	"strings"

	"github.com/multiformats/go-multibase"
)

const defaultIdentityRelPath = ".config/memex/dagitserver-identity.json"

// base58btc alphabet (Bitcoin).
const base58Alphabet = "123456789ABCDEFGHJKLMNPQRSTUVWXYZabcdefghijkmnopqrstuvwxyz"

// ed25519Multicodec is the multicodec prefix for Ed25519 public keys (0xED01).
var ed25519Multicodec = []byte{0xed, 0x01}

// PKCS8 DER prefix for Ed25519 private key (16 bytes).
var pkcs8Prefix = []byte{
	0x30, 0x2E, 0x02, 0x01, 0x00, 0x30, 0x05, 0x06,
	0x03, 0x2B, 0x65, 0x70, 0x04, 0x22, 0x04, 0x20,
}

// libp2p protobuf prefix: field1=varint(1) Ed25519, field2=len(32).
var libp2pPubkeyPrefix = []byte{0x08, 0x01, 0x12, 0x20}

// Identity holds an Ed25519 keypair and the derived DID.
type Identity struct {
	DID        string `json:"did"`
	PublicKey  string `json:"public_key"`  // base64-encoded 32 bytes
	PrivateKey string `json:"private_key"` // base64-encoded 32-byte seed
}

// LoadIdentity reads the identity file at the given path, or generates a new one if missing.
// If path is empty, uses the default (~/.config/memex/dagitserver-identity.json).
func LoadIdentity(path string) (*Identity, error) {
	if path == "" {
		home, err := os.UserHomeDir()
		if err != nil {
			return nil, fmt.Errorf("cannot determine home directory: %w", err)
		}
		path = filepath.Join(home, defaultIdentityRelPath)
	}

	// Expand ~ prefix
	if strings.HasPrefix(path, "~/") {
		home, err := os.UserHomeDir()
		if err != nil {
			return nil, fmt.Errorf("cannot determine home directory: %w", err)
		}
		path = filepath.Join(home, path[2:])
	}

	data, err := os.ReadFile(path)
	if err == nil {
		var id Identity
		if err := json.Unmarshal(data, &id); err != nil {
			return nil, fmt.Errorf("parse identity: %w", err)
		}
		return &id, nil
	}

	if !os.IsNotExist(err) {
		return nil, fmt.Errorf("read identity: %w", err)
	}

	return generateIdentity(path)
}

// generateIdentity creates a new Ed25519 keypair and writes it to disk.
func generateIdentity(path string) (*Identity, error) {
	pub, priv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		return nil, fmt.Errorf("generate key: %w", err)
	}

	seed := priv.Seed()
	did := encodeDIDKey([]byte(pub))

	id := &Identity{
		DID:        did,
		PublicKey:  base64.StdEncoding.EncodeToString(pub),
		PrivateKey: base64.StdEncoding.EncodeToString(seed),
	}

	if err := os.MkdirAll(filepath.Dir(path), 0755); err != nil {
		return nil, fmt.Errorf("create identity dir: %w", err)
	}

	data, err := json.MarshalIndent(id, "", "  ")
	if err != nil {
		return nil, fmt.Errorf("marshal identity: %w", err)
	}

	if err := os.WriteFile(path, data, 0600); err != nil {
		return nil, fmt.Errorf("write identity: %w", err)
	}

	return id, nil
}

// SigningKey returns the Ed25519 private key from the identity's seed.
func (id *Identity) SigningKey() (ed25519.PrivateKey, error) {
	seed, err := base64.StdEncoding.DecodeString(id.PrivateKey)
	if err != nil {
		return nil, fmt.Errorf("decode private key: %w", err)
	}
	return ed25519.NewKeyFromSeed(seed), nil
}

// Seed returns the raw 32-byte Ed25519 seed.
func (id *Identity) Seed() ([]byte, error) {
	return base64.StdEncoding.DecodeString(id.PrivateKey)
}

// KeyPEM builds a PKCS8 PEM for importing into Kubo.
func (id *Identity) KeyPEM() (string, error) {
	seed, err := id.Seed()
	if err != nil {
		return "", err
	}

	der := append(append([]byte{}, pkcs8Prefix...), seed...)
	b64 := base64.StdEncoding.EncodeToString(der)

	var lines []string
	for i := 0; i < len(b64); i += 64 {
		end := i + 64
		if end > len(b64) {
			end = len(b64)
		}
		lines = append(lines, b64[i:end])
	}
	return "-----BEGIN PRIVATE KEY-----\n" + strings.Join(lines, "\n") + "\n-----END PRIVATE KEY-----\n", nil
}

// DIDToIPNSName derives the IPNS name (k-prefixed base36 CIDv1) from a DID.
func DIDToIPNSName(did string) (string, error) {
	pubkey, err := DecodeDIDKey(did)
	if err != nil {
		return "", err
	}

	// libp2p protobuf PublicKey: type=Ed25519(1), data=pubkey
	protobuf := append(append([]byte{}, libp2pPubkeyPrefix...), pubkey...)

	// Identity multihash: 0x00 (identity hash) + varint length + data
	multihash := append([]byte{0x00, byte(len(protobuf))}, protobuf...)

	// CIDv1: 0x01 (version) + 0x72 (libp2p-key codec) + multihash
	cidBytes := append([]byte{0x01, 0x72}, multihash...)

	// Base36 with 'k' multibase prefix
	encoded, err := multibase.Encode(multibase.Base36, cidBytes)
	if err != nil {
		return "", fmt.Errorf("base36 encode: %w", err)
	}
	return encoded, nil
}

// DecodeDIDKey decodes a did:key:z... string to a raw 32-byte Ed25519 public key.
func DecodeDIDKey(did string) ([]byte, error) {
	if !strings.HasPrefix(did, "did:key:z") {
		return nil, fmt.Errorf("invalid did:key format: %s", did)
	}
	encoded := did[9:] // strip "did:key:z"

	// Base58btc decode
	num := new(big.Int)
	for _, c := range encoded {
		idx := strings.IndexRune(base58Alphabet, c)
		if idx < 0 {
			return nil, fmt.Errorf("invalid base58 character: %c", c)
		}
		num.Mul(num, big.NewInt(58))
		num.Add(num, big.NewInt(int64(idx)))
	}

	// Convert to 34 bytes (2 prefix + 32 key)
	prefixed := num.Bytes()
	if len(prefixed) < 34 {
		padded := make([]byte, 34)
		copy(padded[34-len(prefixed):], prefixed)
		prefixed = padded
	}

	if len(prefixed) < 2 || prefixed[0] != 0xed || prefixed[1] != 0x01 {
		return nil, fmt.Errorf("invalid multicodec prefix for Ed25519 key")
	}

	return prefixed[2:], nil
}

// encodeDIDKey encodes a raw Ed25519 public key as did:key:z... using
// multicodec 0xED01 prefix and base58btc encoding.
func encodeDIDKey(publicKey []byte) string {
	prefixed := append(append([]byte{}, ed25519Multicodec...), publicKey...)

	num := new(big.Int).SetBytes(prefixed)
	zero := big.NewInt(0)
	base := big.NewInt(58)
	mod := new(big.Int)

	var encoded []byte
	for num.Cmp(zero) > 0 {
		num.DivMod(num, base, mod)
		encoded = append([]byte{base58Alphabet[mod.Int64()]}, encoded...)
	}

	for _, b := range prefixed {
		if b == 0 {
			encoded = append([]byte{'1'}, encoded...)
		} else {
			break
		}
	}

	return "did:key:z" + string(encoded)
}
