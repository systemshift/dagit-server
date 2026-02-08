package ipfs

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"time"
)

// Client talks to the IPFS HTTP API.
type Client struct {
	baseURL    string
	httpClient *http.Client
}

// NewClient creates an IPFS API client.
func NewClient(apiURL string) *Client {
	return &Client{
		baseURL: apiURL,
		httpClient: &http.Client{
			Timeout: 30 * time.Second,
		},
	}
}

// Cat fetches raw bytes for a CID.
func (c *Client) Cat(cid string) ([]byte, error) {
	url := fmt.Sprintf("%s/cat?arg=%s", c.baseURL, cid)
	resp, err := c.httpClient.Post(url, "", nil)
	if err != nil {
		return nil, fmt.Errorf("ipfs cat request: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		body, _ := io.ReadAll(resp.Body)
		return nil, fmt.Errorf("ipfs cat failed (status %d): %s", resp.StatusCode, body)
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

// Pin pins a CID to prevent garbage collection.
func (c *Client) Pin(cid string) error {
	url := fmt.Sprintf("%s/pin/add?arg=%s", c.baseURL, cid)
	resp, err := c.httpClient.Post(url, "", nil)
	if err != nil {
		return fmt.Errorf("ipfs pin request: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		body, _ := io.ReadAll(resp.Body)
		return fmt.Errorf("ipfs pin failed (status %d): %s", resp.StatusCode, body)
	}

	return nil
}

// IsAvailable checks if the IPFS daemon is reachable.
func (c *Client) IsAvailable() bool {
	client := &http.Client{Timeout: 2 * time.Second}
	url := fmt.Sprintf("%s/id", c.baseURL)
	resp, err := client.Post(url, "", nil)
	if err != nil {
		return false
	}
	resp.Body.Close()
	return resp.StatusCode == http.StatusOK
}
