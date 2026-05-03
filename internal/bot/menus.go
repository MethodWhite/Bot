package bot

import (
	"fmt"
	"strings"
	"time"

	"darkmax/internal/models"

	tgbotapi "github.com/go-telegram-bot-api/telegram-bot-api/v5"
)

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
			exp = "⏳ " + models.Dur(rem)
			if rem < 72*time.Hour {
				warn = "\n⚠️ Tu acceso expira pronto!"
			}
		}
	}
	mask := models.MaskKey(ses.Key)
	text := fmt.Sprintf("👤 Mi Perfil\n\n@%s %s %s\n\n🔑 Key: %s\n📅 Expiracion: %s\n💬 Mensajes: %d\n⏱️ Sesion: %s\n📅 Desde: %s%s",
		ses.User, ses.Rank.Icon(), strings.ToUpper(string(ses.Rank)),
		mask, exp, ses.Msgs, models.Dur(time.Since(ses.Start)),
		ses.Start.Format("02/01/2006 15:04"), warn)
	kb := tgbotapi.NewInlineKeyboardMarkup(tgbotapi.NewInlineKeyboardRow(
		tgbotapi.NewInlineKeyboardButtonData("🤖 Consultar IA", "m_ai"),
		tgbotapi.NewInlineKeyboardButtonData("🚪 Cerrar Sesion", "m_logout"),
	))
	msg := tgbotapi.NewMessage(id, text)
	msg.ReplyMarkup = kb
	b.api.Send(msg)
}

func (b *Bot) txtStats() string {
	total, active, ses, msgs := b.st.Stats()
	return fmt.Sprintf("📊 Stats\n\n🔑 Keys: %d (activas: %d)\n👥 Sesiones: %d\n💬 Mensajes totales: %d", total, active, ses, msgs)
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
		sb.WriteString(fmt.Sprintf("%d. %s %s %s — %s\n", i+1, st, k.Rank.Icon(), k.K, k.Owner))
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
		sb.WriteString(fmt.Sprintf("%d. %s @%s — %s — %d msgs\n",
			i+1, s.Rank.Icon(), s.User, models.Dur(time.Since(s.Start)), s.Msgs))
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
			exp = models.Dur(rem) + " restantes"
		}
	}
	return fmt.Sprintf("🔑 Key Info\n\nKey: %s\nEstado: %s\nRango: %s %s\nDueño: %s\nCrea: %s\nCreada: %s\nExp: %s\nUsos: %d",
		e.K, st, e.Rank.Icon(), strings.ToUpper(string(e.Rank)), e.Owner, e.By, e.At.Format("02/01/2006"), exp, e.Uses)
}
