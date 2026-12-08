// Package i18n содержит тексты бота на поддерживаемых языках.
package i18n

import (
	"fmt"
	"strings"
)

const (
	EN = "en"
	RU = "ru"
)

// All — список поддерживаемых языков.
var All = []string{EN, RU}

// Normalize превращает language_code Telegram в поддерживаемый язык.
func Normalize(code string) string {
	if strings.HasPrefix(strings.ToLower(code), "ru") {
		return RU
	}
	return EN
}

func Toggle(l string) string {
	if l == RU {
		return EN
	}
	return RU
}

func Label(l string) string {
	if l == RU {
		return "🇷🇺 Русский"
	}
	return "🇬🇧 English"
}

var messages = map[string]map[string]string{
	EN: {
		"btn_search":          "🔎 Search songs",
		"btn_settings":        "⚙️ Settings",
		"start":               "👋 Hi! I find and download music from SoundCloud or YouTube.\n\nPress «🔎 Search songs» and send a track or artist name, or paste a Spotify track link.",
		"search_prompt":       "Send a track or artist name, or a Spotify track link.",
		"searching":           "🔎 Searching...",
		"not_found":           "😔 Nothing found. Try another query.",
		"results":             "Results %d-%d of %d:",
		"settings":            "To change parameters use the buttons below:",
		"lang_label":          "Language: %s",
		"source_label":        "Source: %s",
		"lang_changed":        "✅ The language has been successfully changed.",
		"settings_err":        "❌ Could not load settings.",
		"err_try_later":       "❌ Error, try again later",
		"expired":             "⌛ Results expired, please search again.",
		"queue_full":          "⏳ The queue is full, try again a bit later.",
		"queued":              "⏳ Queued for download...",
		"dl_failed":           "❌ Could not download the track. Try another one.",
		"send_failed":         "❌ Could not send the file (maybe it is over 50 MB).",
		"spotify_unsupported": "😔 Only Spotify track links are supported (not playlists or albums).",
		"spotify_failed":      "😔 Could not read this Spotify link.",
		"caption":             "Find any song🎧",
		"corrected":           "🔍 Showing results for: %s",
		"recognizing":         "🎧 Listening...",
		"recognized":          "🎵 Recognized:\n<b>%s</b> — %s",
		"not_recognized":      "🤷 Could not recognize this track.",
		"recog_failed":        "❌ Recognition is unavailable right now, try later.",
		"recog_disabled":      "❌ Recognition is not enabled.",
		"btn_download":        "⬇️ Download",
		"yandex_failed":       "😔 Could not read this Yandex Music link.",
	},
	RU: {
		"btn_search":          "🔎 Поиск песен",
		"btn_settings":        "⚙️ Настройки",
		"start":               "👋 Привет! Я помогу найти и скачать музыку из SoundCloud или YouTube.\n\nНажми «🔎 Поиск песен» и отправь название трека или исполнителя либо ссылку на трек Spotify.",
		"search_prompt":       "Введи название трека или исполнителя либо ссылку на трек Spotify.",
		"searching":           "🔎 Ищу треки...",
		"not_found":           "😔 Ничего не найдено. Попробуй другой запрос.",
		"results":             "Результаты %d-%d из %d:",
		"settings":            "Для изменения параметров используй кнопки ниже:",
		"lang_label":          "Язык: %s",
		"source_label":        "Источник: %s",
		"lang_changed":        "✅ Язык успешно изменён.",
		"settings_err":        "❌ Не удалось получить настройки.",
		"err_try_later":       "❌ Ошибка, попробуй позже",
		"expired":             "⌛ Результаты устарели, выполни поиск заново.",
		"queue_full":          "⏳ Очередь переполнена, попробуй чуть позже.",
		"queued":              "⏳ В очереди на скачивание...",
		"dl_failed":           "❌ Не удалось скачать трек. Попробуй другой.",
		"send_failed":         "❌ Не удалось отправить файл (возможно, больше 50 MB).",
		"spotify_unsupported": "😔 Поддерживаются только ссылки на треки Spotify (не плейлисты и альбомы).",
		"spotify_failed":      "😔 Не удалось прочитать ссылку Spotify.",
		"caption":             "Найти любую песню🎧",
		"corrected":           "🔍 Показаны результаты для: %s",
		"recognizing":         "🎧 Слушаю...",
		"recognized":          "🎵 Распознано:\n<b>%s</b> — %s",
		"not_recognized":      "🤷 Не удалось распознать трек.",
		"recog_failed":        "❌ Распознавание сейчас недоступно, попробуй позже.",
		"recog_disabled":      "❌ Распознавание не включено.",
		"btn_download":        "⬇️ Скачать",
		"yandex_failed":       "😔 Не удалось прочитать ссылку Яндекс.Музыки.",
	},
}

// T возвращает текст по ключу; при отсутствии — английский вариант.
func T(lang, key string, args ...any) string {
	s, ok := messages[lang][key]
	if !ok {
		s = messages[EN][key]
	}
	if len(args) > 0 {
		return fmt.Sprintf(s, args...)
	}
	return s
}

// Caption — HTML-подпись под аудио со ссылкой на бота.
func Caption(lang, botUsername string) string {
	return fmt.Sprintf(`<a href="https://t.me/%s">%s</a>`, botUsername, T(lang, "caption"))
}
