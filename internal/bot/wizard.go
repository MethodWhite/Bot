package bot

import (
	"fmt"
	"strconv"
	"strings"
	"time"

	"darkmax/internal/logger"
	"darkmax/internal/models"

	tgbotapi "github.com/go-telegram-bot-api/telegram-bot-api/v5"
)

func (b *Bot) wizStart(id int64) {
	b.mu.Lock()
	b.wiz[id] = &models.Wizard{
		Step: "rank",
		Data: make(map[string]string),
		Exp:  time.Now().Add(wizardTimeout),
	}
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

func (b *Bot) wizStep(id int64, user, text string, w *models.Wizard) {
	switch w.Step {
	case "owner":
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

func (b *Bot) wizFinish(id int64, user string, w *models.Wizard) {
	b.mu.Lock()
	delete(b.wiz, id)
	b.mu.Unlock()

	rank, _ := models.ParseRank(w.Data["rank"])
	days, _ := strconv.Atoi(w.Data["days"])

	e := b.st.NewKey(w.Data["owner"], user, rank, days)

	expStr := "Sin expiracion"
	if e.Exp != nil {
		expStr = "Expira: " + e.Exp.Format("02/01/2006")
	}

	b.send(id, fmt.Sprintf("✅ Key creada!\n\n🔑 %s\n👤 Dueño: %s\n%s Rango: %s\n⏳ %s",
		e.K, e.Owner, rank.Icon(), strings.ToUpper(string(rank)), expStr))

	logger.Infof("wiz: @%s creó key %s (rank=%s, dueño=%s)", user, e.K, rank, w.Data["owner"])
}

func (b *Bot) handleCallback(cb *tgbotapi.CallbackQuery) {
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
		w, ok := b.wiz[id]
		b.mu.Unlock()
		if ok && w.Step == "rank" {
			w.Data["rank"] = strings.TrimPrefix(cb.Data, "r_")
			w.Step = "owner"
			b.send(id, "👤 Escribe el nombre del dueño:")
		}
	case "e_never", "e_7", "e_30", "e_90":
		b.mu.Lock()
		w, ok := b.wiz[id]
		b.mu.Unlock()
		if ok && w.Step == "exp" {
			w.Data["days"] = strings.TrimPrefix(cb.Data, "e_")
			if w.Data["days"] == "never" {
				w.Data["days"] = "0"
			}
			b.wizFinish(id, cb.From.UserName, w)
		}
	}
}
