package ipfs

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"mime/multipart"
	"net/http"
	"strings"
	"time"
)

// Client talks to the IPFS HTTP API.
type Client struct {
	baseURL    string
	httpClient *http.Client
}

// KeyInfo represents a key in the Kubo keystore.
type KeyInfo struct {
	Name string `json:"Name"`
	ID   string `json:"Id"`
}

// NewClient creates an IPFS API client.
func NewClient(apiURL string) *Client {
	return &Client{
		baseURL: strings.TrimRight(apiURL, "/"),
		httpClient: &http.Client{
			Timeout: 30 * time.Second,
		},
	}
}

// Cat fetches raw bytes for a CID.
func (c *Client) Cat(cid string) ([]byte, error) {
	resp, err := c.httpClient.Post(c.baseURL+"/cat?arg="+cid, "", nil)
	if err != nil {
		return nil, fmt.Errorf("ipfs cat: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		body, _ := io.ReadAll(resp.Body)
		return nil, fmt.Errorf("ipfs cat: status %d: %s", resp.StatusCode, body)
	}

	return io.ReadAll(resp.Body)
}

// CatJSON fetches a CID and parses as JSON into the given target.
func (c *Client) CatJSON(cid string, target any) error {
	data, err := c.Cat(cid)
	if err != nil {
		return err
	}
	return json.Unmarshal(data, target)
}

// Add uploads content to IPFS and returns the CID.
func (c *Client) Add(content []byte) (string, error) {
	var buf bytes.Buffer
	w := multipart.NewWriter(&buf)
	part, err := w.CreateFormFile("file", "data")
	if err != nil {
		return "", fmt.Errorf("create form file: %w", err)
	}
	if _, err := part.Write(content); err != nil {
		return "", fmt.Errorf("write form data: %w", err)
	}
	w.Close()

	resp, err := c.httpClient.Post(c.baseURL+"/add", w.FormDataContentType(), &buf)
	if err != nil {
		return "", fmt.Errorf("ipfs add: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		body, _ := io.ReadAll(resp.Body)
		return "", fmt.Errorf("ipfs add: status %d: %s", resp.StatusCode, body)
	}

	var result struct {
		Hash string `json:"Hash"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&result); err != nil {
		return "", fmt.Errorf("ipfs add: parse response: %w", err)
	}
	return result.Hash, nil
}

// Pin pins a CID to prevent garbage collection.
func (c *Client) Pin(cid string) error {
	resp, err := c.httpClient.Post(c.baseURL+"/pin/add?arg="+cid, "", nil)
	if err != nil {
		return fmt.Errorf("ipfs pin: %w", err)
	}
	resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("ipfs pin: status %d", resp.StatusCode)
	}
	return nil
}

// KeyList lists all keys in the Kubo keystore.
func (c *Client) KeyList() ([]KeyInfo, error) {
	resp, err := c.httpClient.Post(c.baseURL+"/key/list", "", nil)
	if err != nil {
		return nil, fmt.Errorf("ipfs key/list: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		body, _ := io.ReadAll(resp.Body)
		return nil, fmt.Errorf("ipfs key/list: status %d: %s", resp.StatusCode, body)
	}

	var result struct {
		Keys []KeyInfo `json:"Keys"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&result); err != nil {
		return nil, fmt.Errorf("ipfs key/list: parse: %w", err)
	}
	return result.Keys, nil
}

// KeyImport imports a PEM-encoded PKCS8 private key into the Kubo keystore.
func (c *Client) KeyImport(name, pemBody string) error {
	var buf bytes.Buffer
	w := multipart.NewWriter(&buf)
	part, err := w.CreateFormFile("file", "key.pem")
	if err != nil {
		return fmt.Errorf("create form file: %w", err)
	}
	if _, err := part.Write([]byte(pemBody)); err != nil {
		return fmt.Errorf("write pem data: %w", err)
	}
	w.Close()

	url := fmt.Sprintf("%s/key/import?arg=%s&format=pem-pkcs8-cleartext", c.baseURL, name)
	resp, err := c.httpClient.Post(url, w.FormDataContentType(), &buf)
	if err != nil {
		return fmt.Errorf("ipfs key/import: %w", err)
	}
	resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("ipfs key/import: status %d", resp.StatusCode)
	}
	return nil
}

// NamePublish publishes a CID under an IPNS name using the given key.
func (c *Client) NamePublish(cid, keyName string) error {
	longClient := &http.Client{Timeout: 60 * time.Second}
	url := fmt.Sprintf("%s/name/publish?arg=/ipfs/%s&key=%s", c.baseURL, cid, keyName)
	resp, err := longClient.Post(url, "", nil)
	if err != nil {
		return fmt.Errorf("ipfs name/publish: %w", err)
	}
	resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("ipfs name/publish: status %d", resp.StatusCode)
	}
	return nil
}

// NameResolve resolves an IPNS name to a CID (without /ipfs/ prefix).
func (c *Client) NameResolve(ipnsName string) (string, error) {
	longClient := &http.Client{Timeout: 30 * time.Second}
	resp, err := longClient.Post(c.baseURL+"/name/resolve?arg="+ipnsName, "", nil)
	if err != nil {
		return "", fmt.Errorf("ipfs name/resolve: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		body, _ := io.ReadAll(resp.Body)
		return "", fmt.Errorf("ipfs name/resolve: status %d: %s", resp.StatusCode, body)
	}

	var result struct {
		Path string `json:"Path"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&result); err != nil {
		return "", fmt.Errorf("ipfs name/resolve: parse: %w", err)
	}
	return strings.TrimPrefix(result.Path, "/ipfs/"), nil
}

// IsAvailable checks if the IPFS daemon is reachable.
func (c *Client) IsAvailable() bool {
	client := &http.Client{Timeout: 2 * time.Second}
	resp, err := client.Post(c.baseURL+"/id", "", nil)
	if err != nil {
		return false
	}
	resp.Body.Close()
	return resp.StatusCode == http.StatusOK
}
