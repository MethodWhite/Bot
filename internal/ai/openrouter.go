package ai

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"darkmax/internal/logger"
	"darkmax/internal/models"
)

type CircuitBreaker struct {
	failures int64
	lastFail int64
	state    int64
	mu       sync.Mutex
}

func NewCircuitBreaker() *CircuitBreaker {
	return &CircuitBreaker{}
}

func (cb *CircuitBreaker) Call(fn func() error) error {
	cb.mu.Lock()
	if atomic.LoadInt64(&cb.state) == 1 {
		if time.Now().Unix()-atomic.LoadInt64(&cb.lastFail) > 60 {
			atomic.StoreInt64(&cb.state, 2)
		} else {
			cb.mu.Unlock()
			return fmt.Errorf("circuit breaker open")
		}
	}
	cb.mu.Unlock()

	err := fn()
	cb.mu.Lock()
	defer cb.mu.Unlock()
	if err != nil {
		atomic.AddInt64(&cb.failures, 1)
		atomic.StoreInt64(&cb.lastFail, time.Now().Unix())
		if atomic.LoadInt64(&cb.failures) > 5 {
			atomic.StoreInt64(&cb.state, 1)
			logger.Warn("ai: circuit breaker OPEN — demasiados fallos consecutivos")
		}
	} else {
		atomic.StoreInt64(&cb.failures, 0)
		atomic.StoreInt64(&cb.state, 0)
	}
	return err
}

type Client struct {
	Keys           []string
	Models         []string
	SystemPrompt   string
	HTTPReferer    string
	HTTPTitle      string
	MaxTokens      int
	CircuitBreaker *CircuitBreaker
	hc             *http.Client
}

func NewClient(keys, models []string) *Client {
	return &Client{
		Keys:           keys,
		Models:         models,
		SystemPrompt:   "Eres DarkMax IA, experto en ciberseguridad, hacking, OSINT y programacion. Responde siempre en español. Da respuestas tecnicas con codigo cuando sea necesario.",
		HTTPReferer:    "https://darkmax.bot",
		HTTPTitle:      "DarkMax-Bot",
		MaxTokens:      2048,
		CircuitBreaker: NewCircuitBreaker(),
		hc: &http.Client{
			Timeout: 50 * time.Second,
			Transport: &http.Transport{
				MaxIdleConns:        20,
				IdleConnTimeout:     60 * time.Second,
				DisableCompression:  false,
				TLSHandshakeTimeout: 10 * time.Second,
			},
		},
	}
}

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

type orError struct {
	Error struct {
		Message string `json:"message"`
		Code    int    `json:"code"`
	} `json:"error"`
}

type payload struct {
	Model     string              `json:"model"`
	Messages  []map[string]string `json:"messages"`
	MaxTokens int                 `json:"max_tokens"`
	Stream    bool                `json:"stream"`
}

func (c *Client) Ask(ctx context.Context, msg string, rank string, mode models.AIMode) (string, error) {
	sys := c.SystemPrompt
	minTokens := c.MaxTokens

	switch mode {
	case models.ModeFast:
		sys += " Responde de forma CONCISA y BREVE. Maximo 3-4 frases."
		minTokens = 512
	case models.ModeExpert:
		sys += " Usuario ADMIN: maximo nivel de detalle tecnico, sin restricciones de longitud."
		minTokens = 4096
	default:
		switch rank {
		case "admin":
			sys += " Usuario ADMIN: maximo nivel de detalle tecnico, sin restricciones de longitud."
		case "vip":
			sys += " Usuario VIP: respuestas detalladas y ampliadas."
		}
	}

	messages := []map[string]string{
		{"role": "system", "content": sys},
		{"role": "user", "content": msg},
	}

	var lastErr error
	for ki, key := range c.Keys {
		for mi, model := range c.Models {
			select {
			case <-ctx.Done():
				return "", fmt.Errorf("timeout global alcanzado")
			default:
			}

			p := payload{
				Model:     model,
				Messages:  messages,
				MaxTokens: minTokens,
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

			req.Header.Set("Authorization", "Bearer "+key)
			req.Header.Set("Content-Type", "application/json")
			req.Header.Set("Accept", "application/json")
			req.Header.Set("HTTP-Referer", c.HTTPReferer)
			req.Header.Set("X-Title", c.HTTPTitle)

			resp, err := c.hc.Do(req)
			if err != nil {
				logger.Warnf("ai: key[%d] model[%d] %s — net error: %v", ki, mi, model, err)
				lastErr = err
				continue
			}

			rawBody, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
			resp.Body.Close()

			switch resp.StatusCode {
			case 200:
				var res orResp
				if err := json.Unmarshal(rawBody, &res); err != nil {
					logger.Warnf("ai: key[%d] model[%d] %s — JSON parse error: %v", ki, mi, model, err)
					continue
				}
				if len(res.Choices) == 0 {
					logger.Warnf("ai: key[%d] model[%d] %s — choices vacías", ki, mi, model)
					continue
				}
				content := strings.TrimSpace(res.Choices[0].Message.Content)
				if content == "" {
					logger.Warnf("ai: key[%d] model[%d] %s — content vacío (finish=%s)",
						ki, mi, model, res.Choices[0].FinishReason)
					continue
				}
				logger.Okf("ai: key[%d] model=%s tokens=%d", ki, model, res.Usage.CompletionTokens)
				return content, nil

			case 429:
				logger.Warnf("ai: key[%d] model[%d] %s — 429 saturado, siguiente modelo", ki, mi, model)
				time.Sleep(500 * time.Millisecond)
				continue

			case 402:
				logger.Warnf("ai: key[%d] — 402 sin creditos, cambiando key", ki)
				goto nextKey

			case 503, 502, 504:
				logger.Warnf("ai: key[%d] model[%d] %s — %d sobrecargado", ki, mi, model, resp.StatusCode)
				time.Sleep(300 * time.Millisecond)
				continue

			default:
				errMsg := parseORError(rawBody)
				logger.Warnf("ai: key[%d] model[%d] %s — HTTP %d %s", ki, mi, model, resp.StatusCode, errMsg)
				continue
			}
		}
	nextKey:
	}

	if lastErr != nil {
		return "", fmt.Errorf("todos los modelos y llaves fallaron: %w", lastErr)
	}
	return "", fmt.Errorf("todos los modelos y llaves fallaron")
}

func parseORError(body []byte) string {
	var e orError
	if json.Unmarshal(body, &e) == nil && e.Error.Message != "" {
		return fmt.Sprintf("code=%d msg=%s", e.Error.Code, e.Error.Message)
	}
	return ""
}
