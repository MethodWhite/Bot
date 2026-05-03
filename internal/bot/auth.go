package bot

import (
	"fmt"
	"strings"

	"darkmax/internal/logger"
	"darkmax/internal/models"
)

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
		b.send(id, "📖 DarkMax IA\n\n/menu — Menu\n/perfil — Tu perfil\n/logout — Cerrar sesion\n/admin — Panel admin\n/help — Ayuda\n\nModos IA:\n/fast — Respuesta rápida\n/expert — Respuesta experta\n\nEspecialidades: Ciberseguridad, Hacking, Programacion, OSINT, Redes")
	case "fast":
		b.setUserMode(id, models.ModeFast)
	case "expert":
		b.setUserMode(id, models.ModeExpert)
	case "normal":
		b.setUserMode(id, models.ModeNormal)
	}
}

func (b *Bot) setUserMode(id int64, mode models.AIMode) {
	if !b.st.Auth(id) {
		b.send(id, "🔒 Introduce tu keymaster primero.")
		return
	}
	if ses, ok := b.st.Ses(id); ok {
		ses.Mode = string(mode)
	}
	b.send(id, fmt.Sprintf("✅ Modo cambiado a: %s", mode))
}

func (b *Bot) auth(id int64, user, text string) {
	if b.st.IsAdmin(text) {
		b.st.Login(id, user, text, models.RankAdmin, "normal")
		logger.Authf("@%s ADMIN", user)
		b.st.Audit("AUTH", "LOGIN_ADMIN", user, "admin key used")
		b.send(id, fmt.Sprintf("👑 Acceso ADMIN concedido!\nBienvenido @%s", user))
		b.menuAdmin(id)
		return
	}
	if e, ok := b.st.CheckKey(text); ok {
		b.st.Login(id, user, text, e.Rank, "normal")
		logger.Authf("@%s OK rank=%s", user, e.Rank)
		b.st.Audit("AUTH", "LOGIN", user, fmt.Sprintf("rank=%s key=%s", e.Rank, e.K))
		b.send(id, fmt.Sprintf("✅ Acceso concedido!\n\nBienvenido @%s %s\nRango: %s\n\nEscribe tu consulta o usa /menu\n/fast para respuestas rapidas\n/expert para respuestas detalladas",
			user, e.Rank.Icon(), strings.ToUpper(string(e.Rank))))
		return
	}
	logger.Authf("@%s DENIED", user)
	b.st.Audit("WARN", "AUTH_DENIED", user, fmt.Sprintf("attempted key: %s", text[:minInt(len(text), 8)]+"..."))
	b.send(id, "🔒 Keymaster invalida.\n\nIntroduce una keymaster valida:")
}

func (b *Bot) logout(id int64, user string) {
	if !b.st.Auth(id) {
		b.send(id, "🔒 No tienes sesion.\nIntroduce tu keymaster:")
		return
	}
	b.st.Logout(id)
	logger.Infof("LOGOUT @%s", user)
	b.st.Audit("INFO", "LOGOUT", user, "")
	b.send(id, fmt.Sprintf("🚪 Sesion cerrada. Hasta luego @%s!\n\n🔑 Introduce tu keymaster para volver:", user))
}

func minInt(a, b int) int {
	if a < b {
		return a
	}
	return b
}
