package bot

import (
	"darkmax/internal/models"
)

func (b *Bot) adminCmd(id int64, user, text string) {
	if !b.st.AdminSes(id) {
		b.doAI(models.MessageRequest{
			UserID:   id,
			ChatID:   id,
			UserName: user,
			Text:     text,
		})
		return
	}
	p := fields(text)
	switch p[0] {
	case "/deletekey":
		if len(p) < 2 {
			b.send(id, "Uso: /deletekey KEY")
			return
		}
		if err := b.st.DelKey(p[1]); err != nil {
			b.send(id, "Error: "+err.Error())
		} else {
			b.send(id, "✅ Key eliminada.")
			b.st.Audit("ADMIN", "DELETE_KEY", user, "key="+p[1])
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
		r, ok := models.ParseRank(p[2])
		if !ok {
			b.send(id, "Rango invalido. Usa: user, vip, admin")
			return
		}
		if err := b.st.SetRank(p[1], r); err != nil {
			b.send(id, "Error: "+err.Error())
		} else {
			b.send(id, "✅ Rango actualizado.")
			b.st.Audit("ADMIN", "SET_RANK", user, "key="+p[1]+" rank="+string(r))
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
			b.st.Audit("ADMIN", "TOGGLE_KEY", user, "key="+p[1])
		}
	case "/changeadminkey":
		if len(p) < 2 {
			b.send(id, "Uso: /changeadminkey NUEVA")
			return
		}
		b.st.SetAdminKey(p[1])
		b.send(id, "✅ Admin key cambiada.")
		b.st.Audit("ADMIN", "CHANGE_ADMIN_KEY", user, "changed")
	case "/listkeys":
		b.send(id, b.txtKeys())
	case "/sessions":
		b.send(id, b.txtSessions())
	case "/integrity":
		if b.st.VerifyIntegrity() {
			b.send(id, "✅ Integrity check: OK")
		} else {
			b.send(id, "⚠️ Integrity check: FAILED — posible tampering en keys.json")
		}
	default:
		b.doAI(models.MessageRequest{
			UserID:   id,
			ChatID:   id,
			UserName: user,
			Text:     text,
		})
	}
}

func fields(s string) []string {
	parts := make([]string, 0)
	current := ""
	inQuote := false
	for _, r := range s {
		switch r {
		case ' ':
			if inQuote {
				current += string(r)
			} else if current != "" {
				parts = append(parts, current)
				current = ""
			}
		case '"':
			inQuote = !inQuote
		default:
			current += string(r)
		}
	}
	if current != "" {
		parts = append(parts, current)
	}
	return parts
}
