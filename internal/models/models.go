package models

import (
	"fmt"
	"time"
)

type Rank string

const (
	RankUser  Rank = "user"
	RankVIP   Rank = "vip"
	RankAdmin Rank = "admin"
)

func (r Rank) Icon() string {
	switch r {
	case RankAdmin:
		return "👑"
	case RankVIP:
		return "⭐"
	default:
		return "👤"
	}
}

func (r Rank) Prefix() string {
	switch r {
	case RankAdmin:
		return "ADM"
	case RankVIP:
		return "VIP"
	default:
		return "DM"
	}
}

func ParseRank(s string) (Rank, bool) {
	switch s {
	case "user":
		return RankUser, true
	case "vip":
		return RankVIP, true
	case "admin":
		return RankAdmin, true
	default:
		return "", false
	}
}

type AIMode string

const (
	ModeNormal AIMode = "normal"
	ModeExpert AIMode = "expert"
	ModeFast   AIMode = "fast"
)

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

type Session struct {
	ID    int64     `json:"id"`
	User  string    `json:"user"`
	Rank  Rank      `json:"rank"`
	Key   string    `json:"key"`
	Start time.Time `json:"start"`
	Msgs  int       `json:"msgs"`
	Mode  string    `json:"mode,omitempty"`
}

type DB struct {
	Keys     map[string]*Key     `json:"keys"`
	AdminKey string              `json:"admin_key"`
	Sessions map[string]*Session `json:"sessions,omitempty"`
}

type Wizard struct {
	Step string
	Data map[string]string
	Exp  time.Time
}

type MessageRequest struct {
	UserID   int64
	ChatID   int64
	UserName string
	Text     string
	IsGroup  bool
	Mode     AIMode
}

type CachedResponse struct {
	Resp string
	At   time.Time
}

func Dur(d time.Duration) string {
	if d < time.Minute {
		return "<1m"
	}
	d = d.Round(time.Minute)
	h := int(d.Hours())
	m := int(d.Minutes()) % 60
	if h > 0 {
		return fmt.Sprintf("%dh %dm", h, m)
	}
	return fmt.Sprintf("%dm", m)
}

func MaskKey(k string) string {
	if len(k) <= 8 {
		return k
	}
	return k[:4] + asterisks(len(k)-8) + k[len(k)-4:]
}

func asterisks(n int) string {
	b := make([]byte, n)
	for i := range b {
		b[i] = '*'
	}
	return string(b)
}
