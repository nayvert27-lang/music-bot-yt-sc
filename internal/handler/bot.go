package handler

import (
	"context"
	"fmt"
	"html"
	"log/slog"
	"strconv"
	"strings"
	"time"

	"gopkg.in/telebot.v3"

	"github.com/ausiankin1/music-bot/internal/i18n"
	"github.com/ausiankin1/music-bot/internal/model"
	"github.com/ausiankin1/music-bot/internal/search"
	"github.com/ausiankin1/music-bot/internal/service"
)

const (
	cbToggleSource = "toggle_source"
	cbToggleLang   = "toggle_lang"
	cbDownload     = "dl"
	cbPage         = "pg"
	cbNoop         = "noop"
	cbRecogDL      = "rdl"

	pageSize = 10
)

type Bot struct {
	bot         *telebot.Bot
	music       *service.MusicService
	pool        *service.WorkerPool
	media       *service.MediaClient
	botUsername string
	logger      *slog.Logger
}

func NewBot(bot *telebot.Bot, music *service.MusicService, pool *service.WorkerPool, media *service.MediaClient, botUsername string, logger *slog.Logger) *Bot {
	return &Bot{bot: bot, music: music, pool: pool, media: media, botUsername: botUsername, logger: logger}
}

func (h *Bot) Register() {
	h.bot.Handle("/start", h.onStart)
	// Кнопки reply-меню зависят от языка — регистрируем для каждого.
	for _, l := range i18n.All {
		h.bot.Handle(&telebot.Btn{Text: i18n.T(l, "btn_settings")}, h.onSettings)
		h.bot.Handle(&telebot.Btn{Text: i18n.T(l, "btn_search")}, h.onSearchPrompt)
	}
	h.bot.Handle(telebot.OnText, h.onText)
	h.bot.Handle(telebot.OnVoice, h.onVoice)
	h.bot.Handle(telebot.OnVideoNote, h.onVideoNote)
	h.bot.Handle(&telebot.Btn{Unique: cbRecogDL}, h.onRecogDownload)
	h.bot.Handle(&telebot.Btn{Unique: cbToggleSource}, h.onToggleSource)
	h.bot.Handle(&telebot.Btn{Unique: cbToggleLang}, h.onToggleLang)
	h.bot.Handle(&telebot.Btn{Unique: cbDownload}, h.onDownloadClick)
	h.bot.Handle(&telebot.Btn{Unique: cbPage}, h.onPage)
	h.bot.Handle(&telebot.Btn{Unique: cbNoop}, func(c telebot.Context) error { return c.Respond() })
}

// user возвращает пользователя (создаёт при первом обращении).
func (h *Bot) user(c telebot.Context) (*model.User, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	return h.music.GetUser(ctx, c.Sender().ID, i18n.Normalize(c.Sender().LanguageCode))
}

func (h *Bot) defaultLang(c telebot.Context) string {
	return i18n.Normalize(c.Sender().LanguageCode)
}

func isMenuButton(text string) bool {
	for _, l := range i18n.All {
		if text == i18n.T(l, "btn_search") || text == i18n.T(l, "btn_settings") {
			return true
		}
	}
	return false
}

// ---- Reply-клавиатура ----

func mainMenu(lang string) *telebot.ReplyMarkup {
	menu := &telebot.ReplyMarkup{ResizeKeyboard: true}
	menu.Reply(
		menu.Row(menu.Text(i18n.T(lang, "btn_search"))),
		menu.Row(menu.Text(i18n.T(lang, "btn_settings"))),
	)
	return menu
}

// ---- /start ----

func (h *Bot) onStart(c telebot.Context) error {
	u, err := h.user(c)
	lang := h.defaultLang(c)
	if err != nil {
		h.logger.Error("ensure user", "err", err)
	} else {
		lang = u.Lang
	}
	return c.Send(i18n.T(lang, "start"), mainMenu(lang))
}

// ---- Настройки ----

func settingsMenu(u *model.User) *telebot.ReplyMarkup {
	m := &telebot.ReplyMarkup{}
	m.Inline(
		m.Row(m.Data(i18n.T(u.Lang, "lang_label", i18n.Label(u.Lang)), cbToggleLang, "x")),
		m.Row(m.Data(i18n.T(u.Lang, "source_label", u.Source.Label()), cbToggleSource, "x")),
	)
	return m
}

func (h *Bot) onSettings(c telebot.Context) error {
	u, err := h.user(c)
	if err != nil {
		return c.Send(i18n.T(h.defaultLang(c), "settings_err"))
	}
	return c.Send(i18n.T(u.Lang, "settings"), settingsMenu(u))
}

func (h *Bot) onToggleSource(c telebot.Context) error {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	if _, err := h.music.ToggleUserSource(ctx, c.Sender().ID, h.defaultLang(c)); err != nil {
		return c.Respond(&telebot.CallbackResponse{Text: i18n.T(h.defaultLang(c), "err_try_later")})
	}
	u, err := h.music.GetUser(ctx, c.Sender().ID, h.defaultLang(c))
	if err != nil {
		return c.Respond(&telebot.CallbackResponse{Text: i18n.T(h.defaultLang(c), "err_try_later")})
	}
	_ = c.Edit(i18n.T(u.Lang, "settings"), settingsMenu(u))
	return c.Respond()
}

func (h *Bot) onToggleLang(c telebot.Context) error {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	if _, err := h.music.ToggleUserLang(ctx, c.Sender().ID, h.defaultLang(c)); err != nil {
		return c.Respond(&telebot.CallbackResponse{Text: i18n.T(h.defaultLang(c), "err_try_later")})
	}
	u, err := h.music.GetUser(ctx, c.Sender().ID, h.defaultLang(c))
	if err != nil {
		return c.Respond(&telebot.CallbackResponse{Text: i18n.T(h.defaultLang(c), "err_try_later")})
	}
	_ = c.Respond()
	_ = c.Delete()
	// Новое reply-меню на выбранном языке + обновлённые настройки.
	if err := c.Send(i18n.T(u.Lang, "lang_changed"), mainMenu(u.Lang)); err != nil {
		return err
	}
	return c.Send(i18n.T(u.Lang, "settings"), settingsMenu(u))
}

// ---- Поиск ----

func (h *Bot) onSearchPrompt(c telebot.Context) error {
	u, err := h.user(c)
	lang := h.defaultLang(c)
	if err == nil {
		lang = u.Lang
	}
	return c.Send(i18n.T(lang, "search_prompt"))
}

func (h *Bot) onText(c telebot.Context) error {
	text := strings.TrimSpace(c.Text())
	if text == "" || strings.HasPrefix(text, "/") || isMenuButton(text) {
		return nil
	}
	u, err := h.user(c)
	if err != nil {
		h.logger.Error("get user", "err", err)
		return c.Send(i18n.T(h.defaultLang(c), "err_try_later"))
	}

	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	status, err := c.Bot().Send(c.Chat(), i18n.T(u.Lang, "searching"))
	if err != nil {
		return err
	}
	edit := func(what string, opts ...any) { _, _ = h.bot.Edit(status, what, opts...) }

	query := text
	if link, ok := service.ParseYandexTrackLink(text); ok {
		yt, err := h.media.ResolveYandex(ctx, link)
		if err != nil {
			h.logger.Warn("yandex resolve", "err", err, "link", link)
			edit(i18n.T(u.Lang, "yandex_failed"))
			return nil
		}
		// Уже скачивали этот трек — отдаём file_id мгновенно.
		if cached, err := h.music.GetCachedByKey(ctx, yt.Artist, yt.Title); err == nil && h.sendCached(c, cached, u.Lang) {
			_ = h.bot.Delete(status)
			return nil
		}
		query = yt.Query
	} else if link, kind, ok := service.ParseSpotifyLink(text); ok {
		if kind != "track" {
			edit(i18n.T(u.Lang, "spotify_unsupported"))
			return nil
		}
		q, err := service.SpotifyQuery(ctx, link)
		if err != nil {
			h.logger.Warn("spotify resolve", "err", err, "link", link)
			edit(i18n.T(u.Lang, "spotify_failed"))
			return nil
		}
		query = q
	}

	searchID, res, err := h.music.SearchAndStore(ctx, u.Source, query)
	if err != nil {
		h.logger.Info("search failed", "err", err, "query", query)
		edit(i18n.T(u.Lang, "not_found"))
		return nil
	}

	txt, markup := resultsPage(u.Lang, searchID, res, 0)
	edit(txt, markup)
	return nil
}

func pageCount(n int) int { return (n + pageSize - 1) / pageSize }

func resultsPage(lang, searchID string, res *model.SearchResult, page int) (string, *telebot.ReplyMarkup) {
	tracks := res.Tracks
	pages := pageCount(len(tracks))
	if page < 0 || page >= pages {
		page = 0
	}
	from := page * pageSize
	to := from + pageSize
	if to > len(tracks) {
		to = len(tracks)
	}

	m := &telebot.ReplyMarkup{}
	rows := make([]telebot.Row, 0, pageSize+1)
	for i := from; i < to; i++ {
		rows = append(rows, m.Row(m.Data(formatButtonLabel(tracks[i]), cbDownload, fmt.Sprintf("%s:%d", searchID, i))))
	}
	if pages > 1 {
		prev := (page - 1 + pages) % pages
		next := (page + 1) % pages
		rows = append(rows, m.Row(
			m.Data("⬅️", cbPage, fmt.Sprintf("%s:%d", searchID, prev)),
			m.Data(fmt.Sprintf("%d / %d", page+1, pages), cbNoop, "x"),
			m.Data("➡️", cbPage, fmt.Sprintf("%s:%d", searchID, next)),
		))
	}
	m.Inline(rows...)
	txt := i18n.T(lang, "results", from+1, to, len(tracks))
	if res.CorrectedQuery != "" {
		txt = i18n.T(lang, "corrected", res.CorrectedQuery) + "\n" + txt
	}
	return txt, m
}

func formatButtonLabel(t model.Track) string {
	dur := "--:--"
	if t.Duration > 0 {
		dur = fmt.Sprintf("%d:%02d", t.Duration/60, t.Duration%60)
	}
	title := strings.Join(strings.Fields(t.Title), " ")
	performer := strings.Join(strings.Fields(t.Uploader), " ")
	label := fmt.Sprintf("%s | %s | %s", dur, title, performer)
	runes := []rune(label)
	if len(runes) > 55 {
		return string(runes[:54]) + "…"
	}
	return label
}

// splitData разбирает "searchID:number".
func splitData(data string) (string, int, bool) {
	i := strings.LastIndex(data, ":")
	if i < 0 {
		return "", 0, false
	}
	n, err := strconv.Atoi(data[i+1:])
	if err != nil {
		return "", 0, false
	}
	return data[:i], n, true
}

// ---- Листание ----

func (h *Bot) onPage(c telebot.Context) error {
	searchID, page, ok := splitData(c.Data())
	if !ok {
		return c.Respond()
	}
	u, err := h.user(c)
	if err != nil {
		return c.Respond(&telebot.CallbackResponse{Text: i18n.T(h.defaultLang(c), "err_try_later")})
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	res, err := h.music.GetSearch(ctx, searchID)
	if err != nil {
		return c.Respond(&telebot.CallbackResponse{Text: i18n.T(u.Lang, "expired"), ShowAlert: true})
	}
	txt, markup := resultsPage(u.Lang, searchID, res, page)
	_ = c.Edit(txt, markup)
	return c.Respond()
}

// ---- Скачивание ----

func (h *Bot) onDownloadClick(c telebot.Context) error {
	searchID, idx, ok := splitData(c.Data())
	if !ok {
		return c.Respond()
	}
	u, err := h.user(c)
	if err != nil {
		return c.Respond(&telebot.CallbackResponse{Text: i18n.T(h.defaultLang(c), "err_try_later")})
	}

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	track, err := h.music.GetTrack(ctx, searchID, idx)
	if err != nil {
		return c.Respond(&telebot.CallbackResponse{Text: i18n.T(u.Lang, "expired"), ShowAlert: true})
	}

	// 1. Кэш file_id (по URL, затем по нормализованному ключу artist+title)
	cached, err := h.music.GetCached(ctx, track.URL)
	if err != nil {
		cached, err = h.music.GetCachedByKey(ctx, track.Uploader, track.Title)
	}
	if err == nil && h.sendCached(c, cached, u.Lang) {
		return c.Respond()
	}

	// 2. Worker Pool
	task := model.DownloadTask{
		ChatID:    c.Chat().ID,
		Lang:      u.Lang,
		TrackURL:  track.URL,
		Title:     track.Title,
		Performer: track.Uploader,
		Duration:  track.Duration,
	}
	if !h.pool.Enqueue(task) {
		return c.Respond(&telebot.CallbackResponse{Text: i18n.T(u.Lang, "queue_full"), ShowAlert: true})
	}

	_ = c.Send(i18n.T(u.Lang, "queued"))
	return c.Respond()
}

// sendCached отправляет аудио по закэшированному file_id.
// При ошибке Telegram (file_id протух) чистит кэш и возвращает false.
func (h *Bot) sendCached(c telebot.Context, cached *model.AudioCache, lang string) bool {
	err := c.Send(&telebot.Audio{
		File:      telebot.File{FileID: cached.FileID},
		Title:     cached.Title,
		Performer: cached.Performer,
		Duration:  cached.Duration,
		Caption:   i18n.Caption(lang, h.botUsername),
	}, telebot.ModeHTML)
	if err == nil {
		return true
	}
	h.logger.Warn("send cached failed, invalidating", "err", err, "url", cached.TrackURL)
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	_ = h.music.InvalidateCache(ctx, cached)
	return false
}

// ---- Распознавание голосовых и кружков (Shazam) ----

func (h *Bot) onVoice(c telebot.Context) error {
	v := c.Message().Voice
	if v == nil {
		return nil
	}
	return h.recognize(c, &v.File, "voice.ogg")
}

func (h *Bot) onVideoNote(c telebot.Context) error {
	vn := c.Message().VideoNote
	if vn == nil {
		return nil
	}
	return h.recognize(c, &vn.File, "note.mp4")
}

func (h *Bot) recognize(c telebot.Context, file *telebot.File, name string) error {
	u, err := h.user(c)
	if err != nil {
		return c.Send(i18n.T(h.defaultLang(c), "err_try_later"))
	}
	if !h.media.Enabled() {
		return c.Send(i18n.T(u.Lang, "recog_disabled"))
	}

	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()

	status, err := h.bot.Send(c.Chat(), i18n.T(u.Lang, "recognizing"))
	if err != nil {
		return err
	}
	edit := func(what string, opts ...any) { _, _ = h.bot.Edit(status, what, opts...) }

	rc, err := h.bot.File(file)
	if err != nil {
		h.logger.Warn("download telegram file", "err", err)
		edit(i18n.T(u.Lang, "recog_failed"))
		return nil
	}
	defer rc.Close()

	res, err := h.media.Recognize(ctx, name, rc)
	if err != nil {
		h.logger.Warn("recognize", "err", err)
		edit(i18n.T(u.Lang, "recog_failed"))
		return nil
	}
	if !res.Found {
		edit(i18n.T(u.Lang, "not_recognized"))
		return nil
	}

	id, err := h.music.StoreRecognition(ctx, model.Recognition{Artist: res.Artist, Title: res.Title})
	if err != nil {
		h.logger.Error("store recognition", "err", err)
		edit(i18n.T(u.Lang, "err_try_later"))
		return nil
	}
	m := &telebot.ReplyMarkup{}
	m.Inline(m.Row(m.Data(i18n.T(u.Lang, "btn_download"), cbRecogDL, id)))
	edit(i18n.T(u.Lang, "recognized", html.EscapeString(res.Artist), html.EscapeString(res.Title)), m, telebot.ModeHTML)
	return nil
}

// onRecogDownload — «Скачать» под результатом распознавания:
// кэш по ключу → иначе лучший результат из Go search engine → WorkerPool.
func (h *Bot) onRecogDownload(c telebot.Context) error {
	u, err := h.user(c)
	if err != nil {
		return c.Respond(&telebot.CallbackResponse{Text: i18n.T(h.defaultLang(c), "err_try_later")})
	}
	ctx, cancel := context.WithTimeout(context.Background(), 45*time.Second)
	defer cancel()

	rec, err := h.music.GetRecognition(ctx, c.Data())
	if err != nil {
		return c.Respond(&telebot.CallbackResponse{Text: i18n.T(u.Lang, "expired"), ShowAlert: true})
	}
	_ = c.Respond()

	if cached, err := h.music.GetCachedByKey(ctx, rec.Artist, rec.Title); err == nil && h.sendCached(c, cached, u.Lang) {
		return nil
	}

	track, err := h.music.SearchTop(ctx, u.Source, rec.Artist+" "+rec.Title)
	if err != nil {
		h.logger.Info("recognition search failed", "err", err)
		return c.Send(i18n.T(u.Lang, "not_found"))
	}
	if cached, err := h.music.GetCached(ctx, track.URL); err == nil && h.sendCached(c, cached, u.Lang) {
		return nil
	}

	task := model.DownloadTask{
		ChatID:    c.Chat().ID,
		Lang:      u.Lang,
		TrackURL:  track.URL,
		TrackKey:  search.TrackKey(rec.Artist, rec.Title),
		Title:     rec.Title,
		Performer: rec.Artist,
		Duration:  track.Duration,
	}
	if !h.pool.Enqueue(task) {
		return c.Send(i18n.T(u.Lang, "queue_full"))
	}
	return c.Send(i18n.T(u.Lang, "queued"))
}
