// ProjectTauBot runs independently of the administrative notification bot.
package main

import (
	"context"
	"crypto/rand"
	"errors"
	"log"
	"net/http"
	"os"
	"strconv"
	"strings"
	"sync"
	"time"

	tg "github.com/go-telegram-bot-api/telegram-bot-api/v5"
	"gorm.io/gorm"
	"ssstatistics/internal/config"
	repo "ssstatistics/internal/repository"
	votes "ssstatistics/internal/service/cardvotes"
	"ssstatistics/internal/service/stats/wrapped"
)

type bot struct {
	api     *tg.BotAPI
	db      *gorm.DB
	secret  string
	feeds   chan deck
	ballots chan ballot
}
type event struct {
	user    int64
	message int
	action  string
}
type deck struct {
	mode, kind    string
	scores        map[votes.Card]votes.Score
	pending       map[votes.Card]chan error
	sent          int
	showMap       bool
	nextPhoto     *preparedPhoto
	upcoming      <-chan deck
	rows          []votes.Entry
	details       map[int32]wrapped.RankedPhraseContext
	index         int
	touched       time.Time
	lastFeedReset time.Time
}

const (
	feedResetCooldown = 10 * time.Second
	leadersCacheTTL   = 30 * time.Second
)

type cachedDeck struct {
	rows      []votes.Entry
	details   map[int32]wrapped.RankedPhraseContext
	day       string
	expiresAt time.Time
}

var (
	botNow = time.Now

	dailyCacheMu sync.RWMutex
	dailyCache   cachedDeck

	leadersCacheMu sync.RWMutex
	leadersCache   = make(map[string]cachedDeck)
)

func cloneDeckData(rows []votes.Entry, details map[int32]wrapped.RankedPhraseContext) ([]votes.Entry, map[int32]wrapped.RankedPhraseContext) {
	rowsCopy := make([]votes.Entry, len(rows))
	copy(rowsCopy, rows)
	var detailsCopy map[int32]wrapped.RankedPhraseContext
	if details != nil {
		detailsCopy = make(map[int32]wrapped.RankedPhraseContext, len(details))
		for k, v := range details {
			detailsCopy[k] = v
		}
	}
	return rowsCopy, detailsCopy
}

func loadDailyDeckCached(today string, loader func() ([]votes.Entry, map[int32]wrapped.RankedPhraseContext, error)) ([]votes.Entry, map[int32]wrapped.RankedPhraseContext, error) {
	dailyCacheMu.RLock()
	if dailyCache.day == today && len(dailyCache.rows) > 0 {
		rows, details := cloneDeckData(dailyCache.rows, dailyCache.details)
		dailyCacheMu.RUnlock()
		return rows, details, nil
	}
	dailyCacheMu.RUnlock()

	rows, details, err := loader()
	if err != nil {
		return nil, nil, err
	}
	if len(rows) > 0 {
		rc, dc := cloneDeckData(rows, details)
		dailyCacheMu.Lock()
		dailyCache = cachedDeck{rows: rc, details: dc, day: today}
		dailyCacheMu.Unlock()
	}
	return rows, details, nil
}

func loadLeadersDeckCached(key string, loader func() ([]votes.Entry, map[int32]wrapped.RankedPhraseContext, error)) ([]votes.Entry, map[int32]wrapped.RankedPhraseContext, error) {
	now := botNow()
	leadersCacheMu.RLock()
	if cached, ok := leadersCache[key]; ok && now.Before(cached.expiresAt) {
		rows, details := cloneDeckData(cached.rows, cached.details)
		leadersCacheMu.RUnlock()
		return rows, details, nil
	}
	leadersCacheMu.RUnlock()

	rows, details, err := loader()
	if err != nil {
		return nil, nil, err
	}
	rc, dc := cloneDeckData(rows, details)
	leadersCacheMu.Lock()
	leadersCache[key] = cachedDeck{rows: rc, details: dc, expiresAt: botNow().Add(leadersCacheTTL)}
	leadersCacheMu.Unlock()
	return rows, details, nil
}

var moscow = time.FixedZone("MSK", 3*3600)

func day(t time.Time) string { return t.In(moscow).Format("2006-01-02") }

func main() {
	config.LoadConfigurations()
	token := config.Config.TelegramBot.PlayerBotToken
	if token == "" || token == config.Config.TelegramBot.Token {
		log.Fatal("Укажите отдельный telegram.playerBotToken")
	}
	api, err := tg.NewBotAPIWithClient(token, tg.APIEndpoint, &http.Client{Timeout: 45 * time.Second})
	if err != nil {
		log.Fatal("Telegram недоступен. Проверьте подключение и токен")
	}
	if !strings.EqualFold(api.Self.UserName, "projectTaubot") {
		log.Fatal("Токен принадлежит другому боту")
	}
	os.Setenv("DB_AUTO_MIGRATE", "skip")
	repo.CreateConnection()
	key, err := votes.LoadKey(repo.Database)
	if err != nil || len(key) < 20 {
		log.Fatal("Проверьте таблицы голосования")
	}
	b := bot{api, repo.Database, key, make(chan deck, 3), make(chan ballot, 64)}
	go b.prepare()
	for i := 0; i < 4; i++ {
		go b.save()
	}
	_, err = api.Request(tg.NewSetMyCommands(
		tg.BotCommand{Command: "feed", Description: "Последние слова экипажа"},
		tg.BotCommand{Command: "daily", Description: "Подборка дня"},
		tg.BotCommand{Command: "top", Description: "Топ и антитоп"},
		tg.BotCommand{Command: "start", Description: "Главное меню"}))
	if err != nil {
		log.Print("Не удалось обновить команды")
	}
	log.Print("ProjectTauBot готов")
	b.poll()
}

// Preserve order per user and bound the number of concurrent database requests.
func (b bot) poll() {
	var queues [8]chan event
	for i := range queues {
		queues[i] = make(chan event, 16)
		go b.worker(queues[i])
	}
	u := tg.NewUpdate(0)
	u.Timeout = 25
	u.AllowedUpdates = []string{"message", "callback_query"}
	for {
		updates, err := b.api.GetUpdates(u)
		if err != nil {
			log.Print("Ошибка получения обновлений Telegram")
			time.Sleep(5 * time.Second)
			continue
		}
		for _, update := range updates {
			u.Offset = update.UpdateID + 1
			if cb := update.CallbackQuery; cb != nil {
				b.api.Request(tg.NewCallback(cb.ID, "Чтобы открыть клавиатуру, отправьте /start."))
				continue
			}
			m := update.Message
			if m == nil || m.From == nil || !m.Chat.IsPrivate() || m.Chat.ID <= 0 || m.Chat.ID != m.From.ID {
				continue
			}
			e := event{user: m.Chat.ID, message: m.MessageID, action: action(m.Text)}
			select {
			case queues[e.user%int64(len(queues))] <- e:
			default:
				log.Print("Очередь команд заполнена")
			}
		}
	}
}

type ballot struct {
	e      event
	card   votes.Card
	voter  string
	value  int16
	result chan error
}

func (b bot) save() {
	for v := range b.ballots {
		ctx, cancel := context.WithTimeout(context.Background(), 12*time.Second)
		err := votes.Cast(b.db.WithContext(ctx), v.card, v.value, v.voter, votes.Digest(b.secret, "telegram-limit", v.voter))
		cancel()
		v.result <- err
		if err == nil {
			continue
		}
		text := "Не удалось подтвердить оценку. Откройте подборку повторно."
		if errors.Is(err, votes.ErrDuplicate) {
			text = "Вы уже оценили эту запись."
		}
		if errors.Is(err, votes.ErrLimited) {
			text = "Превышен лимит голосов. Оценка не учтена. Попробуйте позже."
		}
		msg := tg.NewMessage(v.e.user, text)
		msg.ReplyToMessageID = v.e.message
		if _, err := b.api.Send(msg); err != nil {
			log.Print("Не удалось сообщить об ошибке голосования")
		}
	}
}

// Preload only public data. Scores belong to the private session.
func (b bot) prepare() {
	for {
		if len(b.feeds) == cap(b.feeds) {
			time.Sleep(time.Second)
			continue
		}
		ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
		d := deck{mode: "feed", kind: "phrase"}
		err := d.load(b.db.WithContext(ctx))
		cancel()
		if err != nil || len(d.rows) == 0 {
			time.Sleep(10 * time.Second)
			continue
		}
		b.feeds <- d
	}
}

func (b bot) worker(queue <-chan event) {
	sessions := map[int64]deck{}
	tick := time.NewTicker(10 * time.Minute)
	defer tick.Stop()
	for {
		select {
		case now := <-tick.C:
			for id, d := range sessions {
				if now.Sub(d.touched) > time.Hour {
					delete(sessions, id)
				}
			}
		case e := <-queue:
			d := sessions[e.user]
			// Two rapid taps sent before the next card arrived belong to the old card.
			if d.stale(e) {
				continue
			}
			ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
			d.showMap = false
			text, keyboard, err := b.handle(b.db.WithContext(ctx), e, &d)
			cancel()
			if err != nil {
				log.Print("Ошибка загрузки карточки")
				text = md("Архив временно недоступен. Повторите запрос через минуту.")
				keyboard = homeKeys()
				d = deck{}
			}
			msg := tg.NewMessage(e.user, text)
			msg.ParseMode = tg.ModeMarkdownV2
			msg.DisableWebPagePreview = true
			msg.ReplyMarkup = keyboard
			current := d
			if d.showMap {
				d.nextPhoto = d.prepareNextPhoto()
			}
			if sent, err := sendCard(b.api, msg, current); err == nil {
				d.sent = sent.MessageID
				d.touched = time.Now()
				sessions[e.user] = d
			} else {
				log.Print("Ошибка отправки карточки")
			}
		}
	}
}

func (d deck) stale(e event) bool { return e.message <= d.sent && !menuAction(e.action) }

// Only the session worker mutates the local score snapshot.
func (d *deck) score(c votes.Card) votes.Score {
	s := d.scores[c]
	if result := d.pending[c]; result != nil {
		select {
		case err := <-result:
			delete(d.pending, c)
			if err != nil {
				s.Score -= s.Mine
				s.Mine = 0
				d.scores[c] = s
			}
		default:
		}
	}
	return s
}

func menuAction(a string) bool {
	return a == "home" || a == "feed" || a == "daily" || a == "ratings" || strings.HasPrefix(a, "top/") || strings.HasPrefix(a, "low/")
}

func (b bot) handle(db *gorm.DB, e event, d *deck) (string, tg.ReplyKeyboardMarkup, error) {
	if e.action == "home" || e.action == "ratings" {
		*d = deck{}
		if e.action == "ratings" {
			return "*Рейтинги экипажа* · за всё время\n\n↑ Десять записей с самым высоким счётом\n↓ Десять записей с самым низким счётом\n\nВыберите категорию на клавиатуре\\.", rankKeys(), nil
		}
		return welcome, homeKeys(), nil
	}
	voter := votes.Digest(b.secret, "telegram", strconv.FormatInt(e.user, 10))
	if menuAction(e.action) {
		mode, kind, _ := strings.Cut(e.action, "/")
		if mode == "feed" || mode == "daily" {
			kind = "phrase"
		}
		if !votes.ValidKind(kind) {
			return welcome, homeKeys(), nil
		}
		if mode == "feed" && d.mode == "feed" && len(d.rows) > 0 && !d.lastFeedReset.IsZero() && botNow().Sub(d.lastFeedReset) < feedResetCooldown {
			// Keep current feed to prevent spamming full reloads.
		} else {
			nextDeck := deck{mode: mode, kind: kind}
			if mode == "feed" {
				nextDeck.lastFeedReset = botNow()
			}
			*d = nextDeck
		}
	} else {
		if len(d.rows) == 0 {
			return welcome, homeKeys(), nil
		}
		if e.action == "up" || e.action == "down" {
			c := d.rows[d.index].Card
			score := d.score(c)
			if score.Mine != 0 || score.Revoked {
				return md("Вы уже оценили эту запись."), d.keys(score), nil
			}
			value := int16(1)
			if e.action == "down" {
				value = -1
			}
			result := make(chan error, 1)
			select {
			case b.ballots <- ballot{e, c, voter, value, result}:
				if d.pending == nil {
					d.pending = make(map[votes.Card]chan error)
				}
				d.pending[c] = result
				score.Mine = int(value)
				score.Score += int(value)
				d.scores[c] = score
			default:
				return md("Оценка не отправлена. Повторите попытку через несколько секунд."), d.keys(score), nil
			}
		}
		if e.action == "prev" {
			if d.index > 0 {
				d.index--
			}
		} else if d.index+1 < len(d.rows) {
			d.index++
		} else if d.mode == "feed" || d.mode == "daily" {
			next := d.upcoming
			*d = deck{mode: "feed", kind: "phrase"}
			if next != nil {
				select {
				case ready, ok := <-next:
					if ok {
						*d = ready
					}
				default:
				}
			}
		} else {
			d.index = 0
		}
	}
	if len(d.rows) == 0 {
		if d.mode == "feed" {
			select {
			case *d = <-b.feeds:
			default:
			}
		}
		if len(d.rows) == 0 {
			if err := d.load(db); err != nil {
				return "", homeKeys(), err
			}
		}
		if len(d.rows) == 0 {
			return md("В этой категории пока нет оценок."), rankKeys(), nil
		}
		if err := d.loadScores(db, voter); err != nil {
			return "", homeKeys(), err
		}
	}
	if d.mode == "feed" && d.upcoming == nil && len(d.rows)-d.index == 4 {
		d.upcoming = b.preloadScores(voter)
	}
	score := d.score(d.rows[d.index].Card)
	d.showMap = d.kind == "phrase"
	return d.render(score, ""), d.keys(score), nil
}

func (d *deck) load(db *gorm.DB) error {
	loadPhraseDetails := func(rows []votes.Entry) (map[int32]wrapped.RankedPhraseContext, error) {
		if d.kind != "phrase" || len(rows) == 0 {
			return nil, nil
		}
		ids := make([]int32, len(rows))
		for i, c := range rows {
			ids[i] = c.SourceID
		}
		return wrapped.RankedPhraseContexts(db, ids)
	}

	var err error
	switch d.mode {
	case "daily":
		today := day(botNow())
		d.rows, d.details, err = loadDailyDeckCached(today, func() ([]votes.Entry, map[int32]wrapped.RankedPhraseContext, error) {
			rows, loadErr := votes.PhraseDeck(db, today, true)
			if loadErr != nil {
				return nil, nil, loadErr
			}
			details, loadErr := loadPhraseDetails(rows)
			return rows, details, loadErr
		})
		return err
	case "feed":
		d.rows, err = votes.PhraseDeck(db, rand.Text(), false)
		if err != nil {
			return err
		}
		d.details, err = loadPhraseDetails(d.rows)
		return err
	default:
		key := d.mode + "/" + d.kind
		d.rows, d.details, err = loadLeadersDeckCached(key, func() ([]votes.Entry, map[int32]wrapped.RankedPhraseContext, error) {
			rows, loadErr := votes.Leaders(db, d.kind, d.mode == "low")
			if loadErr != nil {
				return nil, nil, loadErr
			}
			details, loadErr := loadPhraseDetails(rows)
			return rows, details, loadErr
		})
		return err
	}
}

// Reserve one public deck only near the end of an active feed. Never put a
// personalized deck back in the shared queue.
func (b bot) preloadScores(voter string) <-chan deck {
	select {
	case next := <-b.feeds:
		ready := make(chan deck, 1)
		go func() {
			defer close(ready)
			ctx, cancel := context.WithTimeout(context.Background(), 4*time.Second)
			defer cancel()
			if next.loadScores(b.db.WithContext(ctx), voter) == nil {
				ready <- next
			}
		}()
		return ready
	default:
		return nil
	}
}

func (d *deck) loadScores(db *gorm.DB, voter string) error {
	cards := make([]votes.Card, len(d.rows))
	for i, c := range d.rows {
		cards[i] = c.Card
	}
	scores, err := votes.Scores(db, cards, voter)
	if err != nil {
		return err
	}
	d.scores = make(map[votes.Card]votes.Score, len(scores))
	for _, score := range scores {
		d.scores[score.Card] = score
	}
	return nil
}
