package handler

import (
	"net/http"

	"golang.org/x/text/language"
)

var matcher = language.NewMatcher([]language.Tag{language.English, language.Vietnamese}) // первый язык запасной

// readLanguage выбирает язык по заголовку Accept-Language.
func readLanguage(r *http.Request) string {
	_, index := language.MatchStrings(matcher, r.Header.Get("Accept-Language"))
	return [...]string{"en", "vi"}[index]
}

// localized отмечает, на каком языке ответ и что он зависит от заголовка запроса.
func localized(w http.ResponseWriter, language string) {
	w.Header().Set("Content-Language", language)
	w.Header().Add("Vary", "Accept-Language")
}
