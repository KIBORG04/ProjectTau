package telegram

import (
	"errors"
	"log"

	tgbotapi "github.com/go-telegram-bot-api/telegram-bot-api/v5"
	"ssstatistics/internal/config"
)

var Bot *TgBot

func Initialize() {
	Bot = &TgBot{}
	go Bot.Initialize()
}

type TgBot struct {
	Self *tgbotapi.BotAPI
}

func (t *TgBot) Send(s string) error {
	if t == nil || t.Self == nil {
		return errors.New("telegram bot not initialized")
	}
	for _, id := range config.Config.TelegramBot.TrustedChatIDs {
		msg := tgbotapi.NewMessage(int64(id), s)
		_, err := t.Self.Send(msg)
		if err != nil {
			log.Println("[telegram] failed to send notification message")
			return errors.New("telegram send failed")
		}
	}
	return nil
}

func (t *TgBot) Initialize() {
	bot, err := tgbotapi.NewBotAPI(config.Config.TelegramBot.Token)
	if err != nil {
		log.Println("[telegram] failed to initialize notification bot")
		return
	}

	t.Self = bot
}
