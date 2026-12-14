// Package claim coordinates heuristic phrase ownership between speakers.
package claim

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/url"
	"os"
	"strings"
	"time"
	"unicode"
)

type Claimer interface {
	Claim(ctx context.Context, key, speaker string) (won bool, err error)
}

type Config struct {
	Mode     string `json:"mode"`
	URL      string `json:"url"`
	TokenEnv string `json:"token_env"`
}

func (c Config) Validate() error {
	if c.Mode != "" && c.Mode != "off" && c.Mode != "observe" && c.Mode != "enforce" {
		return errors.New("claim.mode must be off, observe or enforce")
	}
	if c.URL != "" {
		u, err := url.Parse(c.URL)
		if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Hostname() == "" || u.User != nil || u.RawQuery != "" || u.Fragment != "" || (u.Path != "" && u.Path != "/") {
			return errors.New("invalid claim.url: expected HTTP origin")
		}
	}
	if c.Mode == "observe" || c.Mode == "enforce" {
		if c.URL == "" || c.TokenEnv == "" {
			return errors.New("claim requires url and token_env")
		}
	}
	return nil
}

// Normalize keeps Unicode letters and numbers, treating punctuation as space.
func Normalize(text string) string {
	return strings.Join(strings.FieldsFunc(strings.ToLower(text), func(r rune) bool {
		return !unicode.IsLetter(r) && !unicode.IsNumber(r) && !unicode.IsMark(r)
	}), " ")
}

// Key uses aligned five-second UTC buckets. Only the hash leaves the bridge.
func Key(text string, at time.Time) string {
	sum := sha256.Sum256([]byte(fmt.Sprintf("%d:%s", at.Unix()/5, Normalize(text))))
	return hex.EncodeToString(sum[:])
}

type Client struct{ endpoint, token string }

func NewClient(c Config) (*Client, error) {
	if err := c.Validate(); err != nil {
		return nil, err
	}
	token := os.Getenv(c.TokenEnv)
	if strings.TrimSpace(token) == "" || strings.ContainsAny(token, "\r\n") {
		return nil, errors.New("claim token environment variable is empty or invalid")
	}
	return &Client{endpoint: strings.TrimRight(c.URL, "/") + "/claim", token: token}, nil
}

type claimRequest struct {
	KeyHash string `json:"key_hash"`
	Speaker string `json:"speaker"`
}

func (c *Client) Claim(ctx context.Context, key, speaker string) (bool, error) {
	won, err := c.claim(ctx, key, speaker)
	if err != nil {
		// Never log transport errors: they can contain endpoints or credentials.
		slog.Warn("native_claim_fail_open")
		return true, errors.New("claim unavailable")
	}
	return won, nil
}

func (c *Client) claim(ctx context.Context, key, speaker string) (bool, error) {
	ctx, cancel := context.WithTimeout(ctx, 300*time.Millisecond)
	defer cancel()
	body, err := json.Marshal(claimRequest{key, speaker})
	if err != nil {
		return true, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.endpoint, bytes.NewReader(body))
	if err != nil {
		return true, err
	}
	req.Header.Set("Authorization", "Bearer "+c.token)
	req.Header.Set("Content-Type", "application/json")
	h := &http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	resp, err := h.Do(req)
	if err != nil {
		return true, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return true, errors.New("claim status")
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, 1025))
	if err != nil || len(data) > 1024 {
		return true, errors.New("claim response size")
	}
	var result struct {
		Won *bool `json:"won"`
	}
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.DisallowUnknownFields()
	if dec.Decode(&result) != nil || result.Won == nil || dec.Decode(new(any)) != io.EOF {
		return true, errors.New("claim response")
	}
	return *result.Won, nil
}
