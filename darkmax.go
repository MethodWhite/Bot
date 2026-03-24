package main

import (
	"bytes"
	"context"
	"crypto/rand"
	"darkmax/store"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"log"
	"net/http"
	"os"
	"os/signal"
	"runtime"
	"sort"
	"strings"
	"sync"
	"syscall"
	"time"

	tgbotapi "github.com/go-telegram-bot-api/telegram-bot-api/v5"
)

// ══════════════════════════════════════════
// Configuración desde variables de entorno
var TELEGRAM_BOT_TOKEN string
var OPENROUTER_KEYS []string
var ADMIN_KEY string
var LOG_LEVEL string
var LOG_FILE string
var logger *Logger

func init() {
	TELEGRAM_BOT_TOKEN = os.Getenv("TELEGRAM_BOT_TOKEN")
	if TELEGRAM_BOT_TOKEN == "" {
		log.Fatal("TELEGRAM_BOT_TOKEN no definido en variables de entorno")
	}

	keysStr := os.Getenv("OPENROUTER_KEYS")
	if keysStr == "" {
		log.Fatal("OPENROUTER_KEYS no definido en variables de entorno")
	}
	OPENROUTER_KEYS = strings.Split(keysStr, ",")
	for i, k := range OPENROUTER_KEYS {
		OPENROUTER_KEYS[i] = strings.TrimSpace(k)
	}

	ADMIN_KEY = os.Getenv("ADMIN_KEY")
	if ADMIN_KEY == "" {
		ADMIN_KEY = "DARKMAX-ADMIN-" + generateRandom()
		log.Printf("ADMIN_KEY no definida, generada: %s", ADMIN_KEY)
	}

	LOG_LEVEL = os.Getenv("LOG_LEVEL")
	if LOG_LEVEL == "" {
		LOG_LEVEL = "INFO"
	}
	LOG_FILE = os.Getenv("LOG_FILE")

	// Initialize logger
	level := parseLogLevel(LOG_LEVEL)
	var out io.Writer = os.Stdout
	if LOG_FILE != "" {
		f, err := os.OpenFile(LOG_FILE, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0644)
		if err != nil {
			log.Printf("ERROR: no se pudo abrir archivo de log %s: %v", LOG_FILE, err)
		} else {
			out = f
		}
	}
	logger = NewLogger(level, out)
}

func generateRandom() string {
	b := make([]byte, 8)
	rand.Read(b)
	return hex.EncodeToString(b)
}

func parseLogLevel(s string) LogLevel {
	switch strings.ToUpper(s) {
	case "DEBUG":
		return LogLevelDebug
	case "INFO":
		return LogLevelInfo
	case "WARN":
		return LogLevelWarn
	case "ERROR":
		return LogLevelError
	default:
		return LogLevelInfo
	}
}

// ══════════════════════════════════════════
// Modelos free de OpenRouter verificados y estables (2025)
var MODELS = []string{
	"meta-llama/llama-3.3-70b-instruct",
	"meta-llama/llama-3.2-3b-instruct",
	"stepfun/step-3.5-flash",
}

const MAX_MESSAGE_LENGTH = 10000

// escapeMarkdownV2 escapes special characters for Telegram MarkdownV2
func escapeMarkdownV2(text string) string {
	// Characters that need escaping: _ * [ ] ( ) ~ ` > # + - = | { } . !
	replacer := strings.NewReplacer(
		"_", "\\_", "*", "\\*", "[", "\\[", "]", "\\]",
		"(", "\\(", ")", "\\)", "~", "\\~", "`", "\\`",
		">", "\\>", "#", "\\#", "+", "\\+", "-", "\\-",
		"=", "\\=", "|", "\\|", "{", "\\{", "}", "\\}",
		".", "\\.", "!", "\\!",
	)
	return replacer.Replace(text)
}

// ─── LOGGER ──────────────────────────────
type LogLevel int

const (
	LogLevelDebug LogLevel = iota
	LogLevelInfo
	LogLevelWarn
	LogLevelError
)

type Logger struct {
	level LogLevel
	mu    sync.Mutex
	out   io.Writer
}

func NewLogger(level LogLevel, out io.Writer) *Logger {
	return &Logger{level: level, out: out}
}

func (l *Logger) Debug(msg string, fields ...interface{}) {
	l.log(LogLevelDebug, msg, fields...)
}

func (l *Logger) Info(msg string, fields ...interface{}) {
	l.log(LogLevelInfo, msg, fields...)
}

func (l *Logger) Warn(msg string, fields ...interface{}) {
	l.log(LogLevelWarn, msg, fields...)
}

func (l *Logger) Error(msg string, fields ...interface{}) {
	l.log(LogLevelError, msg, fields...)
}

func (l *Logger) log(level LogLevel, msg string, fields ...interface{}) {
	if level < l.level {
		return
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	ts := time.Now().Format("2006-01-02 15:04:05")
	levelStr := [...]string{"DEBUG", "INFO", "WARN", "ERROR"}[level]
	fmt.Fprintf(l.out, "[%s] [%s] %s", ts, levelStr, msg)
	if len(fields) > 0 {
		// simple key-value pairs (alternating key, value)
		for i := 0; i < len(fields); i += 2 {
			if i+1 < len(fields) {
				fmt.Fprintf(l.out, " %v=%v", fields[i], fields[i+1])
			}
		}
	}
	fmt.Fprintln(l.out)
}

// ─── METRICS ─────────────────────────────
type Metrics struct {
	mu                sync.RWMutex
	requestsTotal     int64
	requestsByRank    map[store.Rank]int64
	requestsByUser    map[int64]int64
	successCount      int64
	failureCount      int64
	responseTimeSum   time.Duration
	responseTimeCount int64
}

func NewMetrics() *Metrics {
	return &Metrics{
		requestsByRank: make(map[store.Rank]int64),
		requestsByUser: make(map[int64]int64),
	}
}

func (m *Metrics) RecordRequest(rank store.Rank, userID int64) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.requestsTotal++
	m.requestsByRank[rank]++
	m.requestsByUser[userID]++
}

func (m *Metrics) RecordSuccess(duration time.Duration) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.successCount++
	m.responseTimeSum += duration
	m.responseTimeCount++
}

func (m *Metrics) RecordFailure() {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.failureCount++
}

func (m *Metrics) Snapshot() map[string]interface{} {
	m.mu.RLock()
	defer m.mu.RUnlock()
	avgResponse := time.Duration(0)
	if m.responseTimeCount > 0 {
		avgResponse = m.responseTimeSum / time.Duration(m.responseTimeCount)
	}
	return map[string]interface{}{
		"requests_total":   m.requestsTotal,
		"requests_by_rank": copyMapRank(m.requestsByRank),
		"requests_by_user": copyMapInt64(m.requestsByUser),
		"success_count":    m.successCount,
		"failure_count":    m.failureCount,
		"avg_response_ms":  avgResponse.Milliseconds(),
	}
}

func (m *Metrics) String() string {
	m.mu.RLock()
	defer m.mu.RUnlock()
	avg := time.Duration(0)
	if m.responseTimeCount > 0 {
		avg = m.responseTimeSum / time.Duration(m.responseTimeCount)
	}
	var sb strings.Builder
	sb.WriteString(fmt.Sprintf("📊 Metrics\n\nTotal Requests: %d\nSuccess: %d\nFailure: %d\nAvg Response Time: %d ms\n\nBy Rank:\n", m.requestsTotal, m.successCount, m.failureCount, avg.Milliseconds()))
	for rank, count := range m.requestsByRank {
		sb.WriteString(fmt.Sprintf("  %s: %d\n", rank, count))
	}
	sb.WriteString("\nBy User (top 10):\n")
	type userStat struct {
		userID int64
		count  int64
	}
	stats := make([]userStat, 0, len(m.requestsByUser))
	for uid, cnt := range m.requestsByUser {
		stats = append(stats, userStat{uid, cnt})
	}
	sort.Slice(stats, func(i, j int) bool { return stats[i].count > stats[j].count })
	limit := len(stats)
	if limit > 10 {
		limit = 10
	}
	for i := 0; i < limit; i++ {
		sb.WriteString(fmt.Sprintf("  %d: %d\n", stats[i].userID, stats[i].count))
	}
	return sb.String()
}

func copyMapRank(src map[store.Rank]int64) map[store.Rank]int64 {
	dst := make(map[store.Rank]int64)
	for k, v := range src {
		dst[k] = v
	}
	return dst
}

func copyMapInt64(src map[int64]int64) map[int64]int64 {
	dst := make(map[int64]int64)
	for k, v := range src {
		dst[k] = v
	}
	return dst
}

// ─── CACHE ───────────────────────────────
type CacheEntry struct {
	Response string
	Expires  time.Time
}

type ResponseCache struct {
	mu    sync.RWMutex
	store map[string]CacheEntry
}

func NewResponseCache() *ResponseCache {
	return &ResponseCache{store: make(map[string]CacheEntry)}
}

func (c *ResponseCache) Get(key string) (string, bool) {
	c.mu.RLock()
	entry, ok := c.store[key]
	c.mu.RUnlock()
	if !ok || time.Now().After(entry.Expires) {
		return "", false
	}
	return entry.Response, true
}

func (c *ResponseCache) Set(key string, response string, ttl time.Duration) {
	c.mu.Lock()
	c.store[key] = CacheEntry{Response: response, Expires: time.Now().Add(ttl)}
	c.mu.Unlock()
}

func (c *ResponseCache) Cleanup() {
	c.mu.Lock()
	defer c.mu.Unlock()
	now := time.Now()
	for k, v := range c.store {
		if now.After(v.Expires) {
			delete(c.store, k)
		}
	}
}

func (c *ResponseCache) Size() int {
	c.mu.RLock()
	defer c.mu.RUnlock()
	return len(c.store)
}

// ─── TIPOS ───────────────────────────────
// Types moved to store package

// ─── STORE ───────────────────────────────

// orError extrae el mensaje de error de OpenRouter si viene en el JSON
func orError(body []byte) string {
	var e struct {
		Error struct {
			Message string `json:"message"`
			Code    int    `json:"code"`
		} `json:"error"`
	}
	if json.Unmarshal(body, &e) == nil && e.Error.Message != "" {
		return fmt.Sprintf("code=%d msg=%s", e.Error.Code, e.Error.Message)
	}
	return ""
}

func (b *Bot) askAI(ctx context.Context, msg, rank string) (string, error) {
	// Cache check
	key := rank + "|" + msg
	if cached, ok := b.cache.Get(key); ok {
		return cached, nil
	}
	// Prompt según rango
	sys := "Eres DarkMax IA, experto en ciberseguridad, hacking, OSINT y programacion. Responde siempre en español. Da respuestas tecnicas con codigo cuando sea necesario."
	switch rank {
	case "admin":
		sys += " Usuario ADMIN: maximo nivel de detalle tecnico, sin restricciones de longitud."
	case "vip":
		sys += " Usuario VIP: respuestas detalladas y ampliadas."
	}

	// Cliente HTTP con timeouts explícitos
	hc := &http.Client{
		Timeout: 50 * time.Second,
		Transport: &http.Transport{
			MaxIdleConns:        20,
			IdleConnTimeout:     60 * time.Second,
			DisableCompression:  false,
			TLSHandshakeTimeout: 10 * time.Second,
		},
	}

	// Estructura de respuesta OpenRouter
	type orResp struct {
		Choices []struct {
			Message struct {
				Content string `json:"content"`
			} `json:"message"`
			FinishReason string `json:"finish_reason"`
		} `json:"choices"`
		Usage struct {
			CompletionTokens int `json:"completion_tokens"`
		} `json:"usage"`
	}

	// Payload base — se reutiliza con cada intento
	type payload struct {
		Model     string              `json:"model"`
		Messages  []map[string]string `json:"messages"`
		MaxTokens int                 `json:"max_tokens"`
		Stream    bool                `json:"stream"`
	}

	messages := []map[string]string{
		{"role": "system", "content": sys},
		{"role": "user", "content": msg},
	}

	// Rotación: intentamos cada key con cada modelo
	for ki, key := range OPENROUTER_KEYS {
		for mi, model := range MODELS {

			// Verificar contexto antes de cada intento
			select {
			case <-ctx.Done():
				return "", fmt.Errorf("timeout global alcanzado")
			default:
			}

			p := payload{
				Model:     model,
				Messages:  messages,
				MaxTokens: 2048,
				Stream:    false,
			}
			bodyBytes, err := json.Marshal(p)
			if err != nil {
				continue
			}

			req, err := http.NewRequestWithContext(ctx, "POST",
				"https://openrouter.ai/api/v1/chat/completions",
				bytes.NewReader(bodyBytes))
			if err != nil {
				continue
			}

			// Cabeceras obligatorias OpenRouter
			req.Header.Set("Authorization", "Bearer "+key)
			req.Header.Set("Content-Type", "application/json")
			req.Header.Set("Accept", "application/json")
			req.Header.Set("HTTP-Referer", "https://darkmax.bot")
			req.Header.Set("X-Title", "DarkMax-Bot")

			resp, err := hc.Do(req)
			if err != nil {
				lg("WARN", fmt.Sprintf("key[%d] model[%d] %s — net error: %v", ki, mi, model, err))
				continue
			}

			rawBody, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<20)) // max 1MB
			resp.Body.Close()

			switch resp.StatusCode {
			case 200:
				var res orResp
				if err := json.Unmarshal(rawBody, &res); err != nil {
					lg("WARN", fmt.Sprintf("key[%d] model[%d] %s — JSON parse error: %v", ki, mi, model, err))
					continue
				}
				if len(res.Choices) == 0 {
					lg("WARN", fmt.Sprintf("key[%d] model[%d] %s — choices vacías", ki, mi, model))
					continue
				}
				content := strings.TrimSpace(res.Choices[0].Message.Content)
				if content == "" {
					lg("WARN", fmt.Sprintf("key[%d] model[%d] %s — content vacío (finish=%s)",
						ki, mi, model, res.Choices[0].FinishReason))
					continue
				}
				lg("OK", fmt.Sprintf("key[%d] model=%s tokens=%d", ki, model, res.Usage.CompletionTokens))
				b.cache.Set(key, content, time.Hour)
				return content, nil

			case 429:
				// Modelo saturado: probar siguiente modelo (no cambiar key)
				lg("WARN", fmt.Sprintf("key[%d] model[%d] %s - 429 saturado, siguiente modelo", ki, mi, model))
				time.Sleep(500 * time.Millisecond)
				continue

			case 402:
				// Créditos agotados en esta key
				lg("WARN", fmt.Sprintf("key[%d] — 402 sin creditos, cambiando key", ki))
				goto nextKey

			case 503, 502, 504:
				// Modelo sobrecargado, probar siguiente modelo
				lg("WARN", fmt.Sprintf("key[%d] model[%d] %s — %d sobrecargado", ki, mi, model, resp.StatusCode))
				time.Sleep(300 * time.Millisecond)
				continue

			default:
				errMsg := orError(rawBody)
				lg("WARN", fmt.Sprintf("key[%d] model[%d] %s — HTTP %d %s", ki, mi, model, resp.StatusCode, errMsg))
				continue
			}
		}
	nextKey:
	}

	return "", fmt.Errorf("todos los modelos y llaves fallaron")
}

// ─── BOT ─────────────────────────────────
type Wizard struct {
	Step string
	Data map[string]string
	Exp  time.Time
}

type RateLimiter struct {
	requests map[int64][]time.Time
	mu       sync.RWMutex
	limit    int
	window   time.Duration
}

func NewRateLimiter(limit int, window time.Duration) *RateLimiter {
	return &RateLimiter{
		requests: make(map[int64][]time.Time),
		limit:    limit,
		window:   window,
	}
}

func (rl *RateLimiter) Allow(userID int64) bool {
	rl.mu.Lock()
	defer rl.mu.Unlock()
	now := time.Now()
	// Clean old entries for this user
	timestamps := rl.requests[userID]
	valid := make([]time.Time, 0, len(timestamps))
	for _, ts := range timestamps {
		if now.Sub(ts) <= rl.window {
			valid = append(valid, ts)
		}
	}
	// Check limit
	if len(valid) >= rl.limit {
		return false
	}
	// Add new request
	valid = append(valid, now)
	rl.requests[userID] = valid
	return true
}

type Bot struct {
	api       *tgbotapi.BotAPI
	st        *store.Store
	wiz       map[int64]*Wizard
	fly       map[int64]bool
	mu        sync.Mutex
	rl        *RateLimiter
	metrics   *Metrics
	cache     *ResponseCache
	startTime time.Time
}

func newBot() (*Bot, error) {
	api, err := tgbotapi.NewBotAPI(TELEGRAM_BOT_TOKEN)
	if err != nil {
		return nil, err
	}
	return &Bot{api: api, st: store.New(ADMIN_KEY), wiz: make(map[int64]*Wizard), fly: make(map[int64]bool), rl: NewRateLimiter(30, time.Minute), metrics: NewMetrics(), cache: NewResponseCache(), startTime: time.Now()}, nil
}

func lg(level, msg string) {
	if logger == nil {
		// fallback in case logger not initialized (should not happen)
		fmt.Printf("[%s] [%s] %s\n", time.Now().Format("2006-01-02 15:04:05"), level, msg)
		return
	}
	switch strings.ToUpper(level) {
	case "DEBUG":
		logger.Debug(msg)
	case "INFO":
		logger.Info(msg)
	case "WARN":
		logger.Warn(msg)
	case "ERROR":
		logger.Error(msg)
	default:
		logger.Info(msg)
	}
}

func (b *Bot) run() {
	lg("INFO", "DarkMax IA activo: @"+b.api.Self.UserName)
	u := tgbotapi.NewUpdate(0)
	u.Timeout = 30
	ch := b.api.GetUpdatesChan(u)
	jobs := make(chan tgbotapi.Update, 500)
	for i := 0; i < 20; i++ {
		go func() {
			for u := range jobs {
				b.handle(u)
			}
		}()
	}
	stop := make(chan os.Signal, 1)
	signal.Notify(stop, syscall.SIGINT, syscall.SIGTERM)
	// Background cleanup ticker
	ticker := time.NewTicker(5 * time.Minute)
	defer ticker.Stop()
	go func() {
		for {
			select {
			case <-ticker.C:
				b.cleanupExpired()
			case <-stop:
				return
			}
		}
	}()
	// Cache cleanup ticker
	cacheTicker := time.NewTicker(30 * time.Minute)
	defer cacheTicker.Stop()
	go func() {
		for {
			select {
			case <-cacheTicker.C:
				b.cache.Cleanup()
			case <-stop:
				return
			}
		}
	}()
	go func() {
		for u := range ch {
			jobs <- u
		}
	}()
	<-stop
	lg("INFO", "DarkMax IA apagandose...")
}

func (b *Bot) send(id int64, text string) {
	b.api.Send(tgbotapi.NewMessage(id, text))
}

func (b *Bot) sendMd(id int64, text string) {
	escaped := escapeMarkdownV2(text)
	msg := tgbotapi.NewMessage(id, escaped)
	msg.ParseMode = "MarkdownV2"
	b.api.Send(msg)
}

func (b *Bot) sendLong(id int64, text string) {
	for len(text) > 4000 {
		cut := 4000
		for i := cut; i > 3700 && i > 0; i-- {
			if i < len(text) && text[i] == '\n' {
				// Include newline in first part
				cut = i + 1
				break
			}
		}
		// Ensure cut does not exceed len(text)
		if cut > len(text) {
			cut = len(text)
		}
		b.send(id, text[:cut])
		text = text[cut:]
		time.Sleep(100 * time.Millisecond)
	}
	if text != "" {
		b.send(id, text)
	}
}

func (b *Bot) systemInfo() string {
	var m runtime.MemStats
	runtime.ReadMemStats(&m)
	uptime := time.Since(b.startTime)
	return fmt.Sprintf("🖥️ Sistema\n\nUptime: %v\nGoroutines: %d\nMemAlloc: %.2f MB\nMemTotalAlloc: %.2f MB\nMemSys: %.2f MB\nNumGC: %d",
		uptime.Round(time.Second),
		runtime.NumGoroutine(),
		float64(m.Alloc)/1024/1024,
		float64(m.TotalAlloc)/1024/1024,
		float64(m.Sys)/1024/1024,
		m.NumGC)
}

func (b *Bot) configInfo() string {
	maskedToken := "***" + TELEGRAM_BOT_TOKEN[len(TELEGRAM_BOT_TOKEN)-4:]
	maskedAdminKey := "***" + ADMIN_KEY[len(ADMIN_KEY)-4:]
	return fmt.Sprintf("⚙️ Configuración\n\nBot Token: %s\nOpenRouter Keys: %d\nAdmin Key: %s\nLog Level: %s\nLog File: %s\nRate Limit: %d req/%v\nCache Size: %d\nMax Msg Length: %d",
		maskedToken,
		len(OPENROUTER_KEYS),
		maskedAdminKey,
		LOG_LEVEL,
		LOG_FILE,
		b.rl.limit,
		b.rl.window,
		b.cache.Size(),
		MAX_MESSAGE_LENGTH)
}

func (b *Bot) storeStats() string {
	stats := b.st.Stats()
	return fmt.Sprintf("📊 Store Stats\n\nTotal Keys: %d\nActive Keys: %d\nActive Sessions: %d\nPersisted Sessions: %d\nAdmin Key Configured: %v",
		stats["total_keys"],
		stats["active_keys"],
		stats["total_sessions"],
		stats["persisted_sessions"],
		stats["admin_key_set"])
}

func (b *Bot) rateLimitCheck(userID int64, chatID int64) bool {
	if !b.rl.Allow(userID) {
		b.send(chatID, "⚠️ Demasiadas solicitudes. Por favor, espera un momento antes de enviar más mensajes.")
		return false
	}
	return true
}

func (b *Bot) cleanupExpired() {
	b.mu.Lock()
	defer b.mu.Unlock()
	now := time.Now()
	// Clean wizards
	for id, w := range b.wiz {
		if now.After(w.Exp) {
			delete(b.wiz, id)
		}
	}
	// Clean fly map (optional, but keep for safety)
	// fly entries are removed when request completes, but stale entries could remain.
}

func (b *Bot) handle(upd tgbotapi.Update) {
	if upd.CallbackQuery != nil {
		b.cb(upd.CallbackQuery)
		return
	}
	if upd.Message == nil {
		return
	}

	// Protección: algunos mensajes de canales no tienen From
	if upd.Message.From == nil {
		return
	}

	userID := upd.Message.From.ID
	chatID := upd.Message.Chat.ID
	user := upd.Message.From.UserName
	if user == "" {
		user = fmt.Sprintf("id%d", userID)
	}
	// Rate limiting
	if !b.rateLimitCheck(userID, chatID) {
		return
	}
	text := strings.TrimSpace(upd.Message.Text)
	if text == "" {
		return
	}

	chatType := upd.Message.Chat.Type // "private", "group", "supergroup", "channel"
	isGroup := chatType == "group" || chatType == "supergroup"

	lg("DBG", fmt.Sprintf("chat_type=%s chat_id=%d user_id=%d text=%q", chatType, chatID, userID, func() string {
		if len(text) > 40 {
			return text[:40] + "..."
		}
		return text
	}()))

	if isGroup {
		if upd.Message.IsCommand() {
			lg("DBG", "grupo: comando ignorado")
			return
		}

		botMention := "@" + b.api.Self.UserName
		isMentioned := strings.Contains(strings.ToLower(text), strings.ToLower(botMention))
		isReplyToBot := upd.Message.ReplyToMessage != nil &&
			upd.Message.ReplyToMessage.From != nil &&
			upd.Message.ReplyToMessage.From.ID == b.api.Self.ID

		lg("DBG", fmt.Sprintf("grupo: mention=%v replyToBot=%v botMention=%s", isMentioned, isReplyToBot, botMention))

		if !isMentioned && !isReplyToBot {
			lg("DBG", "grupo: mensaje ignorado (sin mención ni reply)")
			return
		}

		if !b.st.Auth(userID) {
			lg("DBG", fmt.Sprintf("grupo: @%s sin sesión", user))
			b.sendAccesoDenegado(chatID, user)
			return
		}

		// Quitar la mención del texto
		clean := strings.TrimSpace(strings.ReplaceAll(text, botMention, ""))
		if clean == "" {
			b.api.Send(tgbotapi.NewMessage(chatID, "🤖 ¿En qué te puedo ayudar?"))
			return
		}

		lg("REQ", fmt.Sprintf("GRUPO @%s: %s", user, func() string {
			if len(clean) > 50 {
				return clean[:50] + "..."
			}
			return clean
		}()))

		b.aiGroup(userID, chatID, user, clean)
		return
	}

	// ── PRIVADO ──────────────────────────────────────────────────
	lg("REQ", fmt.Sprintf("@%s: %s", user, func() string {
		if len(text) > 50 {
			return text[:50] + "..."
		}
		return text
	}()))

	if upd.Message.IsCommand() {
		b.cmd(userID, user, upd.Message.Command())
		return
	}

	if !b.st.Auth(userID) {
		b.auth(userID, user, text)
		return
	}

	// Verificar wizard con protección concurrente
	b.mu.Lock()
	w, wizOk := b.wiz[userID]
	wizExpired := false
	if wizOk {
		wizExpired = time.Now().After(w.Exp)
	}
	b.mu.Unlock()

	if wizOk && !wizExpired {
		b.wizStep(userID, user, text, w)
		return
	}

	if strings.HasPrefix(text, "/") {
		b.adminCmd(userID, user, text)
		return
	}

	b.ai(userID, user, text)
}

// Nueva función auxiliar para el botón de acceso
func (b *Bot) sendAccesoDenegado(chatID int64, username string) {
	msg := tgbotapi.NewMessage(chatID, "🚫 @"+username+", no tienes acceso en este grupo. Por favor, loguéate en mi privado.")
	link := "https://t.me/" + b.api.Self.UserName + "?start=auth"
	kb := tgbotapi.NewInlineKeyboardMarkup(
		tgbotapi.NewInlineKeyboardRow(
			tgbotapi.NewInlineKeyboardButtonURL("🔑 Loguearme en privado", link),
		),
	)
	msg.ReplyMarkup = kb
	b.api.Send(msg)
}
func (b *Bot) cmd(id int64, user, cmd string) {
	switch cmd {
	case "start", "menu":
		if b.st.Auth(id) {
			b.menuPrincipal(id)
		} else {
			b.send(id, "🔒 DarkMax IA\n\nIntroduce tu keymaster:")
		}
	case "perfil":
		if b.st.Auth(id) {
			b.perfil(id)
		} else {
			b.send(id, "🔒 Introduce tu keymaster primero.")
		}
	case "logout":
		b.logout(id, user)
	case "admin":
		if b.st.AdminSes(id) {
			b.menuAdmin(id)
		} else {
			b.send(id, "Sin permisos.")
		}
	case "help":
		b.send(id, "📖 DarkMax IA\n\n/menu — Menu\n/perfil — Tu perfil\n/logout — Cerrar sesion\n/admin — Panel admin\n/help — Ayuda\n\nEspecialidades: Ciberseguridad, Hacking, Programacion, OSINT, Redes")
	}
}

func (b *Bot) auth(id int64, user, text string) {
	if b.st.IsAdmin(text) {
		b.st.Login(id, user, text, store.ADMIN)
		lg("AUTH", fmt.Sprintf("@%s ADMIN", user))
		b.send(id, "👑 Acceso ADMIN concedido!\nBienvenido @"+user)
		b.menuAdmin(id)
		return
	}
	if e, ok := b.st.CheckKey(text); ok {
		b.st.Login(id, user, text, e.Rank)
		lg("AUTH", fmt.Sprintf("@%s OK rank=%s", user, e.Rank))
		icon := rIcon(e.Rank)
		b.send(id, fmt.Sprintf("✅ Acceso concedido!\n\nBienvenido @%s %s\nRango: %s\n\nEscribe tu consulta o usa /menu", user, icon, strings.ToUpper(string(e.Rank))))
		return
	}
	lg("AUTH", fmt.Sprintf("@%s DENIED", user))
	b.send(id, "🔒 Keymaster invalida.\n\nIntroduce una keymaster valida:")
}

func (b *Bot) ai(id int64, user, text string) {
	b.processAIRequest(id, id, user, text, false)
}

func (b *Bot) processAIRequest(userID, chatID int64, user, text string, isGroup bool) {
	// validation
	if len(text) > MAX_MESSAGE_LENGTH {
		msg := fmt.Sprintf("⚠️ Mensaje demasiado largo (%d caracteres). El límite es %d caracteres.", len(text), MAX_MESSAGE_LENGTH)
		if isGroup {
			msg = fmt.Sprintf("⚠️ @%s, mensaje demasiado largo (%d caracteres). El límite es %d caracteres.", user, len(text), MAX_MESSAGE_LENGTH)
		}
		b.api.Send(tgbotapi.NewMessage(chatID, msg))
		return
	}
	b.mu.Lock()
	if b.fly[userID] {
		b.mu.Unlock()
		waitMsg := "⏳ Espera la respuesta anterior..."
		if isGroup {
			waitMsg = fmt.Sprintf("⏳ @%s, espera la respuesta anterior...", user)
		}
		b.api.Send(tgbotapi.NewMessage(chatID, waitMsg))
		return
	}
	b.fly[userID] = true
	b.mu.Unlock()
	defer func() { b.mu.Lock(); b.fly[userID] = false; b.mu.Unlock() }()

	b.st.Inc(userID)
	b.api.Send(tgbotapi.NewChatAction(chatID, tgbotapi.ChatTyping))

	var rank store.Rank = store.USER
	if ses, ok := b.st.Ses(userID); ok {
		rank = ses.Rank
	}
	b.metrics.RecordRequest(rank, userID)
	start := time.Now()
	rankStr := string(rank)

	ctx, cancel := context.WithTimeout(context.Background(), 55*time.Second)
	defer cancel()

	resp, err := b.askAI(ctx, text, rankStr)
	if err != nil {
		lg("ERROR", fmt.Sprintf("AI @%s: %v", user, err))
		b.metrics.RecordFailure()
		errMsg := "⚠️ Error con la IA. Intenta de nuevo en unos segundos."
		if isGroup {
			errMsg = fmt.Sprintf("⚠️ @%s, error con la IA. Intenta de nuevo.", user)
		}
		b.api.Send(tgbotapi.NewMessage(chatID, errMsg))
		return
	}
	duration := time.Since(start)
	b.metrics.RecordSuccess(duration)
	b.sendLong(chatID, resp)
}

// aiGroup: igual que ai() pero responde en el chat del grupo, no en el privado del usuario
func (b *Bot) aiGroup(userID, chatID int64, user, text string) {
	b.processAIRequest(userID, chatID, user, text, true)
}

func (b *Bot) logout(id int64, user string) {
	if !b.st.Auth(id) {
		b.send(id, "🔒 No tienes sesion.\nIntroduce tu keymaster:")
		return
	}
	b.st.Logout(id)
	lg("INFO", fmt.Sprintf("LOGOUT @%s", user))
	b.send(id, "🚪 Sesion cerrada. Hasta luego @"+user+"!\n\n🔑 Introduce tu keymaster para volver:")
}

func (b *Bot) cb(cb *tgbotapi.CallbackQuery) {
	id := cb.Message.Chat.ID
	b.api.Request(tgbotapi.NewCallback(cb.ID, ""))
	if !b.st.Auth(id) {
		return
	}
	switch cb.Data {
	case "m_ai":
		b.send(id, "🤖 Listo. Escribe tu consulta:")
	case "m_perfil":
		b.perfil(id)
	case "m_logout":
		b.logout(id, cb.From.UserName)
	case "m_admin":
		if b.st.AdminSes(id) {
			b.menuAdmin(id)
		}
	case "a_create":
		if b.st.AdminSes(id) {
			b.wizStart(id)
		}
	case "a_list":
		if b.st.AdminSes(id) {
			b.send(id, b.txtKeys())
		}
	case "a_stats":
		if b.st.AdminSes(id) {
			b.send(id, b.txtStats())
		}
	case "a_ses":
		if b.st.AdminSes(id) {
			b.send(id, b.txtSessions())
		}
	case "r_user", "r_vip", "r_admin":
		b.mu.Lock()
		w, wizOk := b.wiz[id]
		if wizOk && w.Step == "rank" {
			w.Data["rank"] = strings.TrimPrefix(cb.Data, "r_")
			w.Step = "owner"
			b.mu.Unlock()
			b.send(id, "👤 Escribe el nombre del dueño:")
		} else {
			b.mu.Unlock()
		}
	case "e_never", "e_7", "e_30", "e_90":
		b.mu.Lock()
		w, wizOk := b.wiz[id]
		if wizOk && w.Step == "exp" {
			w.Data["days"] = strings.TrimPrefix(cb.Data, "e_")
			if w.Data["days"] == "never" {
				w.Data["days"] = "0"
			}
			b.mu.Unlock()
			b.wizFinish(id, cb.From.UserName, w)
		} else {
			b.mu.Unlock()
		}
	}
}

func (b *Bot) adminCmd(id int64, user, text string) {
	p := strings.Fields(text)
	if len(p) == 0 {
		b.ai(id, user, text)
		return
	}
	cmd := p[0]
	if cmd == "/help" {
		b.helpCmd(id)
		return
	}
	if !b.st.AdminSes(id) {
		b.ai(id, user, text)
		return
	}
	switch cmd {
	case "/deletekey":
		if len(p) < 2 {
			b.send(id, "Uso: /deletekey KEY")
			return
		}
		if err := b.st.DelKey(p[1]); err != nil {
			b.send(id, "Error: "+err.Error())
		} else {
			b.send(id, "✅ Key eliminada.")
		}
	case "/keyinfo":
		if len(p) < 2 {
			b.send(id, "Uso: /keyinfo KEY")
			return
		}
		b.send(id, b.txtKeyInfo(p[1]))
	case "/setrank":
		if len(p) < 3 {
			b.send(id, "Uso: /setrank KEY user|vip|admin")
			return
		}
		rm := map[string]store.Rank{"user": store.USER, "vip": store.VIP, "admin": store.ADMIN}
		r, ok := rm[p[2]]
		if !ok {
			b.send(id, "Rango invalido. Usa: user, vip, admin")
			return
		}
		if err := b.st.SetRank(p[1], r); err != nil {
			b.send(id, "Error: "+err.Error())
		} else {
			b.send(id, "✅ Rango actualizado.")
		}
	case "/togglekey":
		if len(p) < 2 {
			b.send(id, "Uso: /togglekey KEY")
			return
		}
		if err := b.st.Toggle(p[1]); err != nil {
			b.send(id, "Error: "+err.Error())
		} else {
			b.send(id, "✅ Key toggled.")
		}
	case "/changeadminkey":
		if len(p) < 2 {
			b.send(id, "Uso: /changeadminkey NUEVA")
			return
		}
		b.st.SetAdminKey(p[1])
		b.send(id, "✅ Admin key cambiada.")
	case "/listkeys":
		b.send(id, b.txtKeys())
	case "/sessions":
		b.send(id, b.txtSessions())
	case "/metrics":
		b.sendMd(id, b.metrics.String())
	case "/system":
		b.sendMd(id, b.systemInfo())
	case "/config":
		b.sendMd(id, b.configInfo())
	case "/stats":
		b.sendMd(id, b.storeStats())
	default:
		b.ai(id, user, text)
	}
}

func (b *Bot) helpCmd(id int64) {
	isAdmin := b.st.AdminSes(id)
	var sb strings.Builder
	sb.WriteString("🆘 Ayuda de DarkMax IA\n\n")
	sb.WriteString("Comandos básicos:\n")
	sb.WriteString("• Envía cualquier mensaje para consultar a la IA\n")
	sb.WriteString("• Usa /help para ver esta ayuda\n")
	if isAdmin {
		sb.WriteString("\nComandos de administrador:\n")
		sb.WriteString("• /deletekey KEY - Elimina una key\n")
		sb.WriteString("• /keyinfo KEY - Muestra info de una key\n")
		sb.WriteString("• /setrank KEY user|vip|admin - Cambia rango\n")
		sb.WriteString("• /togglekey KEY - Activa/desactiva key\n")
		sb.WriteString("• /changeadminkey NUEVA - Cambia clave admin\n")
		sb.WriteString("• /listkeys - Lista todas las keys\n")
		sb.WriteString("• /sessions - Sesiones activas\n")
		sb.WriteString("• /metrics - Métricas del bot\n")
		sb.WriteString("• /system - Información del sistema\n")
		sb.WriteString("• /config - Configuración actual\n")
		sb.WriteString("• /stats - Estadísticas del store\n")
	}
	b.sendMd(id, sb.String())
}

func (b *Bot) wizStart(id int64) {
	b.mu.Lock()
	b.wiz[id] = &Wizard{Step: "rank", Data: make(map[string]string), Exp: time.Now().Add(5 * time.Minute)}
	b.mu.Unlock()
	kb := tgbotapi.NewInlineKeyboardMarkup(tgbotapi.NewInlineKeyboardRow(
		tgbotapi.NewInlineKeyboardButtonData("👤 User", "r_user"),
		tgbotapi.NewInlineKeyboardButtonData("⭐ VIP", "r_vip"),
		tgbotapi.NewInlineKeyboardButtonData("👑 Admin", "r_admin"),
	))
	msg := tgbotapi.NewMessage(id, "🔑 Crear Key — Elige el rango:")
	msg.ReplyMarkup = kb
	b.api.Send(msg)
}

func (b *Bot) wizStep(id int64, user, text string, w *Wizard) {
	if w.Step == "owner" {
		w.Data["owner"] = text
		w.Step = "exp"
		kb := tgbotapi.NewInlineKeyboardMarkup(
			tgbotapi.NewInlineKeyboardRow(
				tgbotapi.NewInlineKeyboardButtonData("♾️ Sin limite", "e_never"),
				tgbotapi.NewInlineKeyboardButtonData("7 dias", "e_7"),
			),
			tgbotapi.NewInlineKeyboardRow(
				tgbotapi.NewInlineKeyboardButtonData("30 dias", "e_30"),
				tgbotapi.NewInlineKeyboardButtonData("90 dias", "e_90"),
			),
		)
		msg := tgbotapi.NewMessage(id, "⏱️ Expiracion de la key:")
		msg.ReplyMarkup = kb
		b.api.Send(msg)
	}
}

func (b *Bot) wizFinish(id int64, user string, w *Wizard) {
	b.mu.Lock()
	// Verificar que el wizard todavía existe antes de eliminar
	if _, exists := b.wiz[id]; exists {
		delete(b.wiz, id)
	}
	b.mu.Unlock()
	rm := map[string]store.Rank{"user": store.USER, "vip": store.VIP, "admin": store.ADMIN}
	rank := rm[w.Data["rank"]]
	days := 0
	fmt.Sscanf(w.Data["days"], "%d", &days)
	e := b.st.NewKey(w.Data["owner"], user, rank, days)
	exp := "Sin expiracion"
	if e.Exp != nil {
		exp = "Expira: " + e.Exp.Format("02/01/2006")
	}
	b.send(id, fmt.Sprintf("✅ Key creada!\n\n🔑 %s\n👤 Dueño: %s\n%s Rango: %s\n⏳ %s", e.K, e.Owner, rIcon(rank), strings.ToUpper(string(rank)), exp))
}

// ─── MENUS ───────────────────────────────
func (b *Bot) menuPrincipal(id int64) {
	kb := tgbotapi.NewInlineKeyboardMarkup(
		tgbotapi.NewInlineKeyboardRow(
			tgbotapi.NewInlineKeyboardButtonData("🤖 Consultar IA", "m_ai"),
			tgbotapi.NewInlineKeyboardButtonData("👤 Mi Perfil", "m_perfil"),
		),
		tgbotapi.NewInlineKeyboardRow(
			tgbotapi.NewInlineKeyboardButtonData("🚪 Cerrar Sesion", "m_logout"),
		),
	)
	msg := tgbotapi.NewMessage(id, "🌑 DarkMax IA — Menu Principal")
	msg.ReplyMarkup = kb
	b.api.Send(msg)
}

func (b *Bot) menuAdmin(id int64) {
	kb := tgbotapi.NewInlineKeyboardMarkup(
		tgbotapi.NewInlineKeyboardRow(
			tgbotapi.NewInlineKeyboardButtonData("🔑 Crear Key", "a_create"),
			tgbotapi.NewInlineKeyboardButtonData("📋 Listar Keys", "a_list"),
		),
		tgbotapi.NewInlineKeyboardRow(
			tgbotapi.NewInlineKeyboardButtonData("📊 Stats", "a_stats"),
			tgbotapi.NewInlineKeyboardButtonData("👥 Sesiones", "a_ses"),
		),
		tgbotapi.NewInlineKeyboardRow(
			tgbotapi.NewInlineKeyboardButtonData("🌑 Menu", "m_ai"),
			tgbotapi.NewInlineKeyboardButtonData("🚪 Logout", "m_logout"),
		),
	)
	text := "👑 Panel Admin\n\n/deletekey KEY\n/keyinfo KEY\n/setrank KEY user|vip|admin\n/togglekey KEY\n/listkeys\n/sessions\n/changeadminkey NUEVA"
	msg := tgbotapi.NewMessage(id, text)
	msg.ReplyMarkup = kb
	b.api.Send(msg)
}

func (b *Bot) perfil(id int64) {
	ses, ok := b.st.Ses(id)
	if !ok {
		b.send(id, "Sin sesion.")
		return
	}
	exp := "♾️ Sin expiracion"
	warn := ""
	if e, ok := b.st.GetKey(ses.Key); ok && e.Exp != nil {
		rem := time.Until(*e.Exp)
		if rem < 0 {
			exp = "❌ EXPIRADA"
		} else {
			exp = "⏳ " + dur(rem)
			if rem < 72*time.Hour {
				warn = "\n⚠️ Tu acceso expira pronto!"
			}
		}
	}
	mask := ses.Key
	if len(mask) > 8 {
		mask = mask[:4] + strings.Repeat("*", len(mask)-8) + mask[len(mask)-4:]
	}
	text := fmt.Sprintf("👤 Mi Perfil\n\n@%s %s %s\n\n🔑 Key: %s\n📅 Expiracion: %s\n💬 Mensajes: %d\n⏱️ Sesion: %s\n📅 Desde: %s%s",
		ses.User, rIcon(ses.Rank), strings.ToUpper(string(ses.Rank)),
		mask, exp, ses.Msgs, dur(time.Since(ses.Start)),
		ses.Start.Format("02/01/2006 15:04"), warn)
	kb := tgbotapi.NewInlineKeyboardMarkup(tgbotapi.NewInlineKeyboardRow(
		tgbotapi.NewInlineKeyboardButtonData("🤖 Consultar IA", "m_ai"),
		tgbotapi.NewInlineKeyboardButtonData("🚪 Cerrar Sesion", "m_logout"),
	))
	msg := tgbotapi.NewMessage(id, text)
	msg.ReplyMarkup = kb
	b.api.Send(msg)
}

// ─── TEXTOS ──────────────────────────────
func (b *Bot) txtStats() string {
	keys := b.st.AllKeys()
	ses := b.st.AllSessions()
	act := 0
	for _, k := range keys {
		if k.Active {
			act++
		}
	}
	msgs := 0
	for _, s := range ses {
		msgs += s.Msgs
	}
	return fmt.Sprintf("📊 Stats\n\n🔑 Keys: %d (activas: %d)\n👥 Sesiones: %d\n💬 Mensajes totales: %d", len(keys), act, len(ses), msgs)
}

func (b *Bot) txtKeys() string {
	keys := b.st.AllKeys()
	if len(keys) == 0 {
		return "No hay keys."
	}
	var sb strings.Builder
	sb.WriteString(fmt.Sprintf("📋 Keys (%d)\n\n", len(keys)))
	for i, k := range keys {
		st := "✅"
		if !k.Active {
			st = "🚫"
		}
		sb.WriteString(fmt.Sprintf("%d. %s %s %s — %s\n", i+1, st, rIcon(k.Rank), k.K, k.Owner))
	}
	return sb.String()
}

func (b *Bot) txtSessions() string {
	ses := b.st.AllSessions()
	if len(ses) == 0 {
		return "No hay sesiones activas."
	}
	var sb strings.Builder
	sb.WriteString(fmt.Sprintf("👥 Sesiones (%d)\n\n", len(ses)))
	for i, s := range ses {
		sb.WriteString(fmt.Sprintf("%d. %s @%s — %s — %d msgs\n", i+1, rIcon(s.Rank), s.User, dur(time.Since(s.Start)), s.Msgs))
	}
	return sb.String()
}

func (b *Bot) txtKeyInfo(k string) string {
	e, ok := b.st.GetKey(k)
	if !ok {
		return "Key no encontrada."
	}
	st := "✅ Activa"
	if !e.Active {
		st = "🚫 Desactivada"
	}
	exp := "Sin expiracion"
	if e.Exp != nil {
		rem := time.Until(*e.Exp)
		if rem < 0 {
			exp = "EXPIRADA"
		} else {
			exp = dur(rem) + " restantes"
		}
	}
	return fmt.Sprintf("🔑 Key Info\n\nKey: %s\nEstado: %s\nRango: %s %s\nDueño: %s\nCrea: %s\nCreada: %s\nExp: %s\nUsos: %d",
		e.K, st, rIcon(e.Rank), strings.ToUpper(string(e.Rank)), e.Owner, e.By, e.At.Format("02/01/2006"), exp, e.Uses)
}

// ─── HELPERS ─────────────────────────────
func rIcon(r store.Rank) string {
	switch r {
	case store.ADMIN:
		return "👑"
	case store.VIP:
		return "⭐"
	default:
		return "👤"
	}
}

func dur(d time.Duration) string {
	d = d.Round(time.Minute)
	h := int(d.Hours())
	m := int(d.Minutes()) % 60
	if h > 0 {
		return fmt.Sprintf("%dh %dm", h, m)
	}
	return fmt.Sprintf("%dm", m)
}

// ─── MAIN ────────────────────────────────
func main() {
	// Verificación: Aseguramos que la lista no esté vacía
	if len(OPENROUTER_KEYS) == 0 {
		log.Fatal("ERROR: Debes añadir al menos una llave en la lista OPENROUTER_KEYS")
	}

	bot, err := newBot()
	if err != nil {
		log.Fatalf("Error: %v", err)
	}
	bot.run()
}
