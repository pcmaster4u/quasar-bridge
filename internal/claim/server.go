package claim

import (
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strings"
	"sync"
	"time"
	"unicode"
	"unicode/utf8"
)

type entry struct {
	speaker string
	expires time.Time
}

type Service struct {
	mu      sync.Mutex
	entries map[string]entry
	token   [32]byte
	now     func() time.Time
}

func NewService(token string) (*Service, error) {
	if strings.TrimSpace(token) == "" || strings.ContainsAny(token, "\r\n") {
		return nil, errors.New("claim token is required")
	}
	return &Service{entries: make(map[string]entry), token: sha256.Sum256([]byte("Bearer " + token)), now: time.Now}, nil
}

func (s *Service) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if r.URL.Path != "/claim" {
		http.NotFound(w, r)
		return
	}
	if r.Method != http.MethodPost {
		w.Header().Set("Allow", "POST")
		http.Error(w, "method", http.StatusMethodNotAllowed)
		return
	}
	token := sha256.Sum256([]byte(r.Header.Get("Authorization")))
	if subtle.ConstantTimeCompare(token[:], s.token[:]) != 1 {
		http.Error(w, "unauthorized", http.StatusUnauthorized)
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, 4096)
	defer r.Body.Close()
	var input claimRequest
	d := json.NewDecoder(r.Body)
	d.DisallowUnknownFields()
	if d.Decode(&input) != nil || d.Decode(new(any)) != io.EOF {
		http.Error(w, "invalid body", http.StatusBadRequest)
		return
	}
	hash, err := hex.DecodeString(input.KeyHash)
	if err != nil || len(hash) != 32 || hex.EncodeToString(hash) != input.KeyHash || input.Speaker == "" || len(input.Speaker) > 256 || !utf8.ValidString(input.Speaker) || strings.IndexFunc(input.Speaker, unicode.IsControl) >= 0 || strings.TrimSpace(input.Speaker) != input.Speaker {
		http.Error(w, "invalid claim", http.StatusBadRequest)
		return
	}
	s.mu.Lock()
	now := s.now()
	for key, e := range s.entries {
		if !now.Before(e.expires) {
			delete(s.entries, key)
		}
	}
	e, exists := s.entries[input.KeyHash]
	if !exists {
		// Bound memory even when authenticated callers send distinct hashes.
		if len(s.entries) >= 10000 {
			s.mu.Unlock()
			http.Error(w, "capacity", http.StatusServiceUnavailable)
			return
		}
		e = entry{input.Speaker, now.Add(10 * time.Second)}
		s.entries[input.KeyHash] = e
	}
	won := e.speaker == input.Speaker
	s.mu.Unlock()
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(struct {
		Won bool `json:"won"`
	}{won})
}
