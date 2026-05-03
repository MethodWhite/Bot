package bot

import (
	"fmt"
	"strings"
	"time"

	"darkmax/internal/logger"
	"darkmax/internal/models"

	tgbotapi "github.com/go-telegram-bot-api/telegram-bot-api/v5"
)

func (b *Bot) handle(upd tgbotapi.Update) {
	if upd.CallbackQuery != nil {
		b.handleCallback(upd.CallbackQuery)
		return
	}
	if upd.Message == nil || upd.Message.From == nil {
		return
	}

	userID := upd.Message.From.ID
	chatID := upd.Message.Chat.ID
	user := getUserName(&upd)
	text := getText(&upd)
	if text == "" {
		return
	}

	chatType := upd.Message.Chat.Type
	group := isGroup(chatType)

	logger.Debugf("handle: chat_type=%s chat_id=%d user_id=%d text=%q",
		chatType, chatID, userID, shortText(text, 40))

	if group {
		b.handleGroupMessage(upd, userID, chatID, user, text)
		return
	}

	b.handlePrivateMessage(upd, userID, chatID, user, text)
}

func (b *Bot) handleGroupMessage(upd tgbotapi.Update, userID, chatID int64, user, text string) {
	if upd.Message.IsCommand() {
		logger.Debug("handle: grupo: comando ignorado")
		return
	}

	botMention := "@" + b.api.Self.UserName
	isMentioned := strings.Contains(strings.ToLower(text), strings.ToLower(botMention))
	isReplyToBot := upd.Message.ReplyToMessage != nil &&
		upd.Message.ReplyToMessage.From != nil &&
		upd.Message.ReplyToMessage.From.ID == b.api.Self.ID

	logger.Debugf("handle: grupo: mention=%v replyToBot=%v", isMentioned, isReplyToBot)

	if !isMentioned && !isReplyToBot {
		return
	}

	if !b.st.Auth(userID) {
		b.sendAccessDenied(chatID, user)
		return
	}

	clean := strings.TrimSpace(strings.ReplaceAll(text, botMention, ""))
	if clean == "" {
		b.api.Send(tgbotapi.NewMessage(chatID, "🤖 ¿En qué te puedo ayudar?"))
		return
	}

	logger.Reqf("grupo @%s: %s", user, shortText(clean, 50))
	b.doAI(models.MessageRequest{
		UserID:   userID,
		ChatID:   chatID,
		UserName: user,
		Text:     clean,
		IsGroup:  true,
	})
}

func (b *Bot) handlePrivateMessage(upd tgbotapi.Update, userID, chatID int64, user, text string) {
	logger.Reqf("@%s: %s", user, shortText(text, 50))

	if upd.Message.IsCommand() {
		b.cmd(userID, user, upd.Message.Command())
		return
	}

	if !b.st.Auth(userID) {
		b.auth(userID, user, text)
		return
	}

	b.mu.Lock()
	w, hasWiz := b.wiz[userID]
	b.mu.Unlock()

	if hasWiz && time.Now().Before(w.Exp) {
		b.wizStep(userID, user, text, w)
		return
	}

	if strings.HasPrefix(text, "/") {
		b.adminCmd(userID, user, text)
		return
	}

	b.doAI(models.MessageRequest{
		UserID:   userID,
		ChatID:   chatID,
		UserName: user,
		Text:     text,
		IsGroup:  false,
	})
}

func (b *Bot) sendAccessDenied(chatID int64, username string) {
	msg := tgbotapi.NewMessage(chatID,
		fmt.Sprintf("🚫 @%s, no tienes acceso en este grupo. Por favor, loguéate en mi privado.", username))
	link := "https://t.me/" + b.api.Self.UserName + "?start=auth"
	kb := tgbotapi.NewInlineKeyboardMarkup(
		tgbotapi.NewInlineKeyboardRow(
			tgbotapi.NewInlineKeyboardButtonURL("🔑 Loguearme en privado", link),
		),
	)
	msg.ReplyMarkup = kb
	b.api.Send(msg)
}
