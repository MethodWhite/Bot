package store

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"os"
	"strings"
	"sync"
	"time"
)

// Rank represents user privilege level
type Rank string

const (
	USER  Rank = "user"
	VIP   Rank = "vip"
	ADMIN Rank = "admin"
)

// Key represents an access key
type Key struct {
	K      string     `json:"key"`
	Rank   Rank       `json:"rank"`
	Owner  string     `json:"owner"`
	By     string     `json:"by"`
	At     time.Time  `json:"at"`
	Exp    *time.Time `json:"exp,omitempty"`
	UsedBy int64      `json:"used_by,omitempty"`
	Active bool       `json:"active"`
	Uses   int        `json:"uses"`
}

// Session represents an active user session
type Session struct {
	ID    int64
	User  string
	Rank  Rank
	Key   string
	Start time.Time
	Msgs  int
}

// DB is the persistent database structure
type DB struct {
	Keys     map[string]*Key     `json:"keys"`
	AdminKey string              `json:"admin_key"`
	Sessions map[string]*Session `json:"sessions,omitempty"` // persist sessions
}

// Store manages keys and sessions with thread-safe operations
type Store struct {
	mu  sync.RWMutex
	db  DB
	ses map[int64]*Session
}

// New creates a new Store with the given admin key.
// If keys.json exists, it's loaded; otherwise a demo key is created.
func New(adminKey string) *Store {
	s := &Store{
		ses: make(map[int64]*Session),
		db:  DB{Keys: make(map[string]*Key), AdminKey: adminKey},
	}
	if raw, err := os.ReadFile("keys.json"); err == nil {
		if err := json.Unmarshal(raw, &s.db); err != nil {
			// Log error via stderr since logger may not be initialized yet
			fmt.Printf("[ERROR] keys.json corrupt: %v\n", err)
			// Rename corrupt file for inspection
			backup := fmt.Sprintf("keys.json.corrupt.%d", time.Now().Unix())
			if err := os.Rename("keys.json", backup); err != nil {
				fmt.Printf("[ERROR] could not rename corrupt file: %v\n", err)
			} else {
				fmt.Printf("[WARN] corrupt file renamed to %s\n", backup)
			}
			// Continue with empty database
			s.db = DB{Keys: make(map[string]*Key), AdminKey: adminKey}
		}
		// Override admin key with provided one
		s.db.AdminKey = adminKey
		// Restore persisted sessions
		if s.db.Sessions != nil {
			for _, ses := range s.db.Sessions {
				s.ses[ses.ID] = ses
			}
			fmt.Printf("[INFO] Sessions restored: %d\n", len(s.ses))
		}
	} else {
		// Create demo key
		s.db.Keys["DARKMAX-DEMO"] = &Key{
			K: "DARKMAX-DEMO", Rank: USER, Owner: "Demo",
			By: "system", At: time.Now(), Active: true,
		}
		if err := s.flush(); err != nil {
			fmt.Printf("ERROR: could not create initial keys.json: %v\n", err)
		}
	}
	if s.db.Sessions == nil {
		s.db.Sessions = make(map[string]*Session)
	}
	return s
}

func (s *Store) flush() error {
	// Synchronize in-memory sessions to map for persistence
	s.db.Sessions = make(map[string]*Session)
	for id, ses := range s.ses {
		s.db.Sessions[fmt.Sprintf("%d", id)] = ses
	}
	raw, err := json.MarshalIndent(s.db, "", "  ")
	if err != nil {
		return fmt.Errorf("json marshal: %w", err)
	}

	// Atomic write: write to temp file then rename
	tmp := "keys.json.tmp"
	if err := os.WriteFile(tmp, raw, 0600); err != nil {
		return fmt.Errorf("write temp file: %w", err)
	}
	if err := os.Rename(tmp, "keys.json"); err != nil {
		return fmt.Errorf("rename temp file: %w", err)
	}
	return nil
}

func (s *Store) CheckKey(k string) (*Key, bool) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	e, ok := s.db.Keys[k]
	if !ok || !e.Active {
		return nil, false
	}
	// We ignore expiration date so keys never deactivate
	// if e.Exp != nil && time.Now().After(*e.Exp) { return nil, false }
	return e, true
}

func (s *Store) IsAdmin(k string) bool {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return k == s.db.AdminKey
}

func (s *Store) Login(id int64, user, key string, rank Rank) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.ses[id] = &Session{ID: id, User: user, Rank: rank, Key: key, Start: time.Now()}
	if e, ok := s.db.Keys[key]; ok {
		e.UsedBy = id
		e.Uses++
	}
	s.flush()
}

func (s *Store) Logout(id int64) {
	s.mu.Lock()
	defer s.mu.Unlock()
	delete(s.ses, id)
	s.flush()
}

func (s *Store) Auth(id int64) bool {
	s.mu.RLock()
	defer s.mu.RUnlock()
	_, ok := s.ses[id]
	return ok
}

func (s *Store) AdminSes(id int64) bool {
	s.mu.RLock()
	defer s.mu.RUnlock()
	ses, ok := s.ses[id]
	return ok && ses.Rank == ADMIN
}

func (s *Store) Ses(id int64) (*Session, bool) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	ses, ok := s.ses[id]
	return ses, ok
}

func (s *Store) Inc(id int64) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if ses, ok := s.ses[id]; ok {
		ses.Msgs++
	}
}

func (s *Store) NewKey(owner, by string, rank Rank, days int) *Key {
	b := make([]byte, 6)
	rand.Read(b)
	pfx := map[Rank]string{ADMIN: "ADMIN", VIP: "VIP", USER: "DM"}[rank]
	e := &Key{
		K:    pfx + "-" + strings.ToUpper(hex.EncodeToString(b)),
		Rank: rank, Owner: owner, By: by,
		At: time.Now(), Active: true,
	}
	if days > 0 {
		t := time.Now().Add(time.Duration(days) * 24 * time.Hour)
		e.Exp = &t
	}
	s.mu.Lock()
	s.db.Keys[e.K] = e
	s.flush()
	s.mu.Unlock()
	return e
}

func (s *Store) DelKey(k string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, ok := s.db.Keys[k]; !ok {
		return fmt.Errorf("not found")
	}
	delete(s.db.Keys, k)
	s.flush()
	return nil
}

func (s *Store) GetKey(k string) (*Key, bool) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	e, ok := s.db.Keys[k]
	return e, ok
}

func (s *Store) AllKeys() []*Key {
	s.mu.RLock()
	defer s.mu.RUnlock()
	list := make([]*Key, 0)
	for _, v := range s.db.Keys {
		list = append(list, v)
	}
	return list
}

func (s *Store) SetRank(k string, r Rank) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	e, ok := s.db.Keys[k]
	if !ok {
		return fmt.Errorf("not found")
	}
	e.Rank = r
	s.flush()
	return nil
}

func (s *Store) Toggle(k string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	e, ok := s.db.Keys[k]
	if !ok {
		return fmt.Errorf("not found")
	}
	e.Active = !e.Active
	s.flush()
	return nil
}

func (s *Store) SetAdminKey(k string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.db.AdminKey = k
	s.flush()
}

func (s *Store) AllSessions() []*Session {
	s.mu.RLock()
	defer s.mu.RUnlock()
	list := make([]*Session, 0)
	for _, v := range s.ses {
		list = append(list, v)
	}
	return list
}

func (s *Store) Stats() map[string]interface{} {
	s.mu.RLock()
	defer s.mu.RUnlock()
	activeKeys := 0
	for _, k := range s.db.Keys {
		if k.Active {
			activeKeys++
		}
	}
	totalKeys := len(s.db.Keys)
	activeSessions := len(s.ses)
	persistedSessions := len(s.db.Sessions)
	return map[string]interface{}{
		"total_keys":         totalKeys,
		"active_keys":        activeKeys,
		"total_sessions":     activeSessions,
		"persisted_sessions": persistedSessions,
		"admin_key_set":      s.db.AdminKey != "",
	}
}
