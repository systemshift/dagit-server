package dagit

// MessageVersion matches the dagit Python library MESSAGE_VERSION.
const MessageVersion = 2

// Post represents a dagit post as stored on IPFS.
type Post struct {
	V         int      `json:"v"`
	Type      string   `json:"type"`
	Content   string   `json:"content"`
	Author    string   `json:"author"`
	Refs      []string `json:"refs"`
	Tags      []string `json:"tags"`
	Timestamp string   `json:"timestamp"`
	Signature string   `json:"signature"`
}
