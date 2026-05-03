package store

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"log"
	"os"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"darkmax/internal/logger"
	"darkmax/internal/models"
)

type TokenBucket struct {
	tokens     int64
	lastRefill int64
	mu         sync.Mutex
}

func (tb *TokenBucket) allow() bool {
	tb.mu.Lock()
	defer tb.mu.Unlock()
	now := time.Now().Unix()
	elapsed := now - atomic.LoadInt64(&tb.lastRefill)
	if elapsed > 0 {
		atomic.AddInt64(&tb.tokens, elapsed*10)
		if atomic.LoadInt64(&tb.tokens) > 100 {
			atomic.StoreInt64(&tb.tokens, 100)
		}
		atomic.StoreInt64(&tb.lastRefill, now)
	}
	if atomic.LoadInt64(&tb.tokens) > 0 {
		atomic.AddInt64(&tb.tokens, -1)
		return true
	}
	return false
}

type AuditLogger struct {
	file *os.File
	mu   sync.Mutex
}

func newAuditLogger() *AuditLogger {
	file, err := os.OpenFile("audit.log", os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0600)
	if err != nil {
		log.Printf("Error opening audit log: %v", err)
		return nil
	}
	return &AuditLogger{file: file}
}

func (al *AuditLogger) log(level, event, user, details string) {
	if al == nil {
		return
	}
	al.mu.Lock()
	defer al.mu.Unlock()
	entry := fmt.Sprintf("[%s] [%s] %s @%s: %s\n",
		time.Now().Format("2006-01-02 15:04:05"), level, event, user, details)
	al.file.WriteString(entry)
}

func computeChecksum(data []byte) string {
	h := sha256.Sum256(data)
	return hex.EncodeToString(h[:])
}

func verifyIntegrity() bool {
	data, err := os.ReadFile("keys.json")
	if err != nil {
		return false
	}
	computed := computeChecksum(data)
	stored, err := os.ReadFile("keys.json.checksum")
	if err != nil {
		os.WriteFile("keys.json.checksum", []byte(computed), 0600)
		return true
	}
	return computed == strings.TrimSpace(string(stored))
}

func updateChecksum() {
	data, err := os.ReadFile("keys.json")
	if err != nil {
		return
	}
	checksum := computeChecksum(data)
	os.WriteFile("keys.json.checksum", []byte(checksum), 0600)
}

type Store struct {
	mu        sync.RWMutex
	db        models.DB
	ses       map[int64]*models.Session
	rateLimit map[int64]*TokenBucket
	audit     *AuditLogger
}

func Load() *Store {
	s := &Store{
		ses:       make(map[int64]*models.Session),
		rateLimit: make(map[int64]*TokenBucket),
		audit:     newAuditLogger(),
		db: models.DB{
			Keys:     make(map[string]*models.Key),
			AdminKey: "",
		},
	}

	if !verifyIntegrity() {
		logger.Warn("store: keys.json integrity check FAILED — possible tampering")
	}

	if raw, err := os.ReadFile("keys.json"); err == nil {
		if err := json.Unmarshal(raw, &s.db); err != nil {
			logger.Warnf("store: keys.json corrupto, iniciando vacío: %v", err)
		}
		if s.db.Keys == nil {
			s.db.Keys = make(map[string]*models.Key)
		}
		if s.db.Sessions != nil {
			for _, ses := range s.db.Sessions {
				s.ses[ses.ID] = ses
			}
			logger.Infof("store: sesiones restauradas: %d", len(s.ses))
		}
	} else {
		s.db.Keys["DARKMAX-DEMO"] = &models.Key{
			K: "DARKMAX-DEMO", Rank: models.RankUser, Owner: "Demo",
			By: "system", At: time.Now(), Active: true,
		}
		s.flush()
	}

	if s.db.Sessions == nil {
		s.db.Sessions = make(map[string]*models.Session)
	}

	if s.db.AdminKey == "" {
		s.db.AdminKey = "DARKMAX-ADMIN-" + generateRandom(8)
	}
	s.audit.log("INFO", "STORE_LOAD", "system", fmt.Sprintf("keys=%d sessions=%d", len(s.db.Keys), len(s.ses)))

	return s
}

func generateRandom(n int) string {
	b := make([]byte, n)
	rand.Read(b)
	return hex.EncodeToString(b)
}

func GenerateSecureKey(rank models.Rank) string {
	rnd := make([]byte, 16)
	if _, err := rand.Read(rnd); err != nil {
		panic("no se pudo generar key segura")
	}
	hash := sha256.Sum256(rnd)
	return fmt.Sprintf("%s-%s", rank.Prefix(), strings.ToUpper(hex.EncodeToString(hash[:12])))
}

func IsValidKeyFormat(k string) bool {
	if len(k) < 10 || len(k) > 64 {
		return false
	}
	for _, c := range k {
		if !(c == '-' || (c >= 'A' && c <= 'Z') || (c >= '0' && c <= '9')) {
			return false
		}
	}
	return true
}

func (s *Store) flush() {
	s.db.Sessions = make(map[string]*models.Session)
	for id, ses := range s.ses {
		s.db.Sessions[fmt.Sprintf("%d", id)] = ses
	}
	raw, err := json.MarshalIndent(s.db, "", "  ")
	if err != nil {
		logger.Errorf("store: error marshaling db: %v", err)
		return
	}
	if err := os.WriteFile("keys.json", raw, 0600); err != nil {
		logger.Errorf("store: error writing keys.json: %v", err)
	}
	updateChecksum()
}

func (s *Store) CheckRateLimit(id int64) bool {
	s.mu.Lock()
	tb, ok := s.rateLimit[id]
	if !ok {
		tb = &TokenBucket{tokens: 100, lastRefill: time.Now().Unix()}
		s.rateLimit[id] = tb
	}
	s.mu.Unlock()
	return tb.allow()
}

func (s *Store) Audit(level, event, user, details string) {
	s.audit.log(level, event, user, details)
}

func (s *Store) VerifyIntegrity() bool {
	return verifyIntegrity()
}

func (s *Store) CheckKey(k string) (*models.Key, bool) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	e, ok := s.db.Keys[k]
	if !ok || !e.Active {
		return nil, false
	}
	return e, true
}

func (s *Store) IsAdmin(k string) bool {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return k == s.db.AdminKey
}

func (s *Store) Login(id int64, user, key string, rank models.Rank, mode string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.ses[id] = &models.Session{ID: id, User: user, Rank: rank, Key: key, Start: time.Now(), Mode: mode}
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
	return ok && ses.Rank == models.RankAdmin
}

func (s *Store) Ses(id int64) (*models.Session, bool) {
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

func (s *Store) NewKey(owner, by string, rank models.Rank, days int) *models.Key {
	e := &models.Key{
		K:      GenerateSecureKey(rank),
		Rank:   rank,
		Owner:  owner,
		By:     by,
		At:     time.Now(),
		Active: true,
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
		return fmt.Errorf("no encontrada")
	}
	delete(s.db.Keys, k)
	s.flush()
	return nil
}

func (s *Store) GetKey(k string) (*models.Key, bool) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	e, ok := s.db.Keys[k]
	return e, ok
}

func (s *Store) AllKeys() []*models.Key {
	s.mu.RLock()
	defer s.mu.RUnlock()
	list := make([]*models.Key, 0, len(s.db.Keys))
	for _, v := range s.db.Keys {
		list = append(list, v)
	}
	return list
}

func (s *Store) SetRank(k string, r models.Rank) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	e, ok := s.db.Keys[k]
	if !ok {
		return fmt.Errorf("no encontrada")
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
		return fmt.Errorf("no encontrada")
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

func (s *Store) AllSessions() []*models.Session {
	s.mu.RLock()
	defer s.mu.RUnlock()
	list := make([]*models.Session, 0, len(s.ses))
	for _, v := range s.ses {
		list = append(list, v)
	}
	return list
}

func (s *Store) Stats() (totalKeys, activeKeys, totalSessions, totalMsgs int) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	activeKeys = 0
	for _, k := range s.db.Keys {
		totalKeys++
		if k.Active {
			activeKeys++
		}
	}
	totalSessions = len(s.ses)
	for _, ses := range s.ses {
		totalMsgs += ses.Msgs
	}
	return
}

func (s *Store) CleanupSessions(maxIdle time.Duration) {
	s.mu.Lock()
	defer s.mu.Unlock()
	cutoff := time.Now().Add(-maxIdle)
	cleaned := 0
	for id, ses := range s.ses {
		if ses.Start.Before(cutoff) {
			delete(s.ses, id)
			cleaned++
		}
	}
	if cleaned > 0 {
		s.flush()
		logger.Infof("store: cleaned %d stale sessions", cleaned)
	}
}

func (s *Store) GetAdminKey() string {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.db.AdminKey
}
