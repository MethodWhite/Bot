package bot

import (
	"context"
	"fmt"
	"os"
	"os/signal"
	"strings"
	"sync"
	"syscall"
	"time"

	"darkmax/internal/ai"
	"darkmax/internal/config"
	"darkmax/internal/logger"
	"darkmax/internal/models"
	"darkmax/internal/store"

	tgbotapi "github.com/go-telegram-bot-api/telegram-bot-api/v5"
)

const (
	aiTimeout       = 55 * time.Second
	wizardTimeout   = 5 * time.Minute
	sessionMaxIdle  = 24 * time.Hour
	cleanupInterval = 10 * time.Minute
	cacheTTL        = 2 * time.Minute
	workers         = 20
	jobBuffer       = 500
)

type Bot struct {
	api     *tgbotapi.BotAPI
	st      *store.Store
	ai      *ai.Client
	wiz     map[int64]*models.Wizard
	fly     map[int64]bool
	cache   map[string]models.CachedResponse
	mu      sync.Mutex
}

func New(cfg *config.Config) (*Bot, error) {
	api, err := tgbotapi.NewBotAPI(cfg.TelegramToken)
	if err != nil {
		return nil, fmt.Errorf("telegram api: %w", err)
	}

	return &Bot{
		api:   api,
		st:    store.Load(),
		ai:    ai.NewClient(cfg.OpenRouterKeys, cfg.Models),
		wiz:   make(map[int64]*models.Wizard),
		fly:   make(map[int64]bool),
		cache: make(map[string]models.CachedResponse),
	}, nil
}

func (b *Bot) Run() {
	logger.Infof("DarkMax IA activo: @%s", b.api.Self.UserName)

	u := tgbotapi.NewUpdate(0)
	u.Timeout = 30
	ch := b.api.GetUpdatesChan(u)
	jobs := make(chan tgbotapi.Update, jobBuffer)

	for i := 0; i < workers; i++ {
		go func() {
			for update := range jobs {
				b.handle(update)
			}
		}()
	}

	stop := make(chan os.Signal, 1)
	signal.Notify(stop, syscall.SIGINT, syscall.SIGTERM)

	go b.cleanupLoop(stop)

	go func() {
		for update := range ch {
			jobs <- update
		}
	}()

	<-stop
	logger.Info("DarkMax IA apagandose...")
	close(jobs)
}

func (b *Bot) cleanupLoop(stop chan os.Signal) {
	ticker := time.NewTicker(cleanupInterval)
	defer ticker.Stop()
	for {
		select {
		case <-ticker.C:
			b.cleanupWizards()
			b.cleanupCache()
			b.st.CleanupSessions(sessionMaxIdle)
		case <-stop:
			return
		}
	}
}

func (b *Bot) cleanupWizards() {
	b.mu.Lock()
	defer b.mu.Unlock()
	now := time.Now()
	for id, w := range b.wiz {
		if now.After(w.Exp) {
			delete(b.wiz, id)
		}
	}
}

func (b *Bot) cleanupCache() {
	b.mu.Lock()
	defer b.mu.Unlock()
	cutoff := time.Now().Add(-cacheTTL)
	for k, v := range b.cache {
		if v.At.Before(cutoff) {
			delete(b.cache, k)
		}
	}
}

func (b *Bot) send(id int64, text string) {
	b.api.Send(tgbotapi.NewMessage(id, text))
}

func (b *Bot) sendLong(id int64, text string) {
	for len(text) > 4000 {
		cut := 4000
		for i := cut; i > 3700 && i > 0; i-- {
			if text[i] == '\n' {
				cut = i
				break
			}
		}
		b.send(id, text[:cut])
		text = text[cut:]
		time.Sleep(100 * time.Millisecond)
	}
	if text != "" {
		b.send(id, text)
	}
}

func (b *Bot) sendTyping(id int64) {
	b.api.Send(tgbotapi.NewChatAction(id, tgbotapi.ChatTyping))
}

func (b *Bot) checkFlight(id int64) bool {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.fly[id] {
		return false
	}
	b.fly[id] = true
	return true
}

func (b *Bot) releaseFlight(id int64) {
	b.mu.Lock()
	b.fly[id] = false
	b.mu.Unlock()
}

func (b *Bot) getSession(id int64) (*models.Session, bool) {
	return b.st.Ses(id)
}

func (b *Bot) getMode(userID int64, text string) models.AIMode {
	if mode := extractMode(text); mode != "" {
		return mode
	}
	if ses, ok := b.st.Ses(userID); ok && ses.Mode != "" {
		return models.AIMode(ses.Mode)
	}
	return models.ModeNormal
}

func extractMode(text string) models.AIMode {
	switch {
	case containsWord(text, "/fast"):
		return models.ModeFast
	case containsWord(text, "/expert"):
		return models.ModeExpert
	default:
		return ""
	}
}

func containsWord(s, word string) bool {
	return len(s) >= len(word) && (s == word || containsSubstr(s, word))
}

func containsSubstr(s, sub string) bool {
	for i := 0; i <= len(s)-len(sub); i++ {
		if s[i:i+len(sub)] == sub {
			return true
		}
	}
	return false
}

func (b *Bot) sanitizeText(text string) string {
	if mode := extractMode(text); mode != "" {
		prefix := "/" + string(mode)
		text = text[len(prefix):]
	}
	return text
}

func (b *Bot) doAI(req models.MessageRequest) {
	if !b.st.CheckRateLimit(req.UserID) {
		b.send(req.ChatID, "⏳ Demasiadas peticiones. Espera unos segundos.")
		return
	}

	if !b.checkFlight(req.UserID) {
		b.send(req.ChatID, "⏳ Espera la respuesta anterior...")
		return
	}
	defer b.releaseFlight(req.UserID)

	b.st.Inc(req.UserID)
	b.sendTyping(req.ChatID)

	sanitized := b.sanitizeText(req.Text)
	mode := b.getMode(req.UserID, req.Text)

	cacheKey := fmt.Sprintf("%d:%s:%s", req.UserID, sanitized, mode)
	if cached, ok := b.checkCache(cacheKey); ok {
		b.sendLong(req.ChatID, cached)
		return
	}

	rank := "user"
	if ses, ok := b.st.Ses(req.UserID); ok {
		rank = string(ses.Rank)
	}

	ctx, cancel := context.WithTimeout(context.Background(), aiTimeout)
	defer cancel()

	var resp string
	err := b.ai.CircuitBreaker.Call(func() error {
		var aiErr error
		resp, aiErr = b.ai.Ask(ctx, sanitized, rank, mode)
		return aiErr
	})

	if err != nil {
		logger.Errorf("ai: @%s: %v", req.UserName, err)
		b.send(req.ChatID, "⚠️ Error con la IA. Intenta de nuevo en unos segundos.")
		return
	}

	b.setCache(cacheKey, resp)
	b.sendLong(req.ChatID, resp)
	b.st.Audit("INFO", "AI_RESPONSE", req.UserName,
		fmt.Sprintf("mode=%s len=%d", mode, len(resp)))
}

func (b *Bot) checkCache(key string) (string, bool) {
	b.mu.Lock()
	defer b.mu.Unlock()
	if c, ok := b.cache[key]; ok && time.Since(c.At) < cacheTTL {
		return c.Resp, true
	}
	return "", false
}

func (b *Bot) setCache(key, resp string) {
	b.mu.Lock()
	b.cache[key] = models.CachedResponse{Resp: resp, At: time.Now()}
	b.mu.Unlock()
}

func getUserName(upd *tgbotapi.Update) string {
	if upd.Message != nil && upd.Message.From != nil {
		if u := upd.Message.From.UserName; u != "" {
			return u
		}
		return fmt.Sprintf("id%d", upd.Message.From.ID)
	}
	return "unknown"
}

func getText(upd *tgbotapi.Update) string {
	if upd.Message == nil {
		return ""
	}
	return strings.TrimSpace(upd.Message.Text)
}

func isGroup(chatType string) bool {
	return chatType == "group" || chatType == "supergroup"
}

func shortText(s string, n int) string {
	if len(s) <= n {
		return s
	}
	return s[:n] + "..."
}

func getRank(st *store.Store, id int64) string {
	if ses, ok := st.Ses(id); ok {
		return string(ses.Rank)
	}
	return "user"
}
