// Package errtext turns errors into Russian user-facing texts.
package errtext

import (
	"context"
	"errors"
	"net"

	"github.com/id070/haikuclient/internal/autoconfig"
	"github.com/id070/haikuclient/internal/batch"
	"github.com/id070/haikuclient/internal/netproxy"
)

type Text struct{ Short, Full string }

type kinder interface{ IMAPKind() string }

var other = Text{"ошибка", "Не удалось подключиться"}

// Describe maps err (and provider ID for auth errors) to a Text.
func Describe(err error, providerID string) Text {
	if err == nil {
		return Text{}
	}
	if errors.Is(err, autoconfig.ErrNotFound) {
		return Text{"сервер?", "Не удалось определить сервер. Укажите его вручную"}
	}
	if errors.Is(err, autoconfig.ErrOAuthOnly) {
		return Text{"нужен OAuth", "Этот сервис требует OAuth, haikuclient его не поддерживает"}
	}
	var pe *netproxy.Error
	if errors.As(err, &pe) {
		return proxy(pe.Reason)
	}
	timeout := Text{"не отвечает", "Сервер не отвечает"}
	var k kinder
	if errors.As(err, &k) {
		switch k.IMAPKind() {
		case "auth":
			return auth(providerID)
		case "network":
			return Text{"нет связи", "Нет подключения к серверу"}
		case "timeout":
			return timeout
		case "tls":
			return Text{"сертификат", "Ошибка сертификата сервера"}
		}
		return other
	}
	var ne net.Error
	if errors.Is(err, context.DeadlineExceeded) || (errors.As(err, &ne) && ne.Timeout()) {
		return timeout
	}
	return other
}

func proxy(r netproxy.Reason) Text {
	switch r {
	case netproxy.ReasonUnreachable:
		return Text{"прокси", "Прокси недоступен"}
	case netproxy.ReasonAuth:
		return Text{"прокси", "Прокси не принял логин или пароль"}
	case netproxy.ReasonRefused:
		return Text{"нет связи", "Прокси не смог подключиться к серверу"}
	case netproxy.ReasonConfig:
		return Text{"прокси", "Настройки прокси не читаются. Укажите прокси заново"}
	}
	return Text{"прокси", "Ошибка прокси"}
}

func auth(providerID string) Text {
	switch providerID {
	case "webde", "gmx":
		return Text{"пароль или IMAP", "Неверный пароль или выключен IMAP. Включите IMAP: Einstellungen → POP3/IMAP Abruf"}
	case "tonline":
		return Text{"пароль", "Неверный пароль. Нужен отдельный пароль для почтовых программ (E-Mail-Passwort), а не пароль от входа в Kundencenter"}
	case "google", "yahoo":
		return Text{"пароль", "Неверный пароль. Нужен пароль приложения"}
	}
	return Text{"пароль", "Неверный пароль"}
}

// ForLine describes a batch line problem (Short = Full).
func ForLine(s batch.LineStatus) Text {
	var m string
	switch s {
	case batch.LineInvalid:
		m = "Не похоже на адрес:пароль"
	case batch.LineDupInList:
		m = "Повтор в списке"
	case batch.LineDupExisting:
		m = "Уже добавлен"
	default:
		return Text{}
	}
	return Text{m, m}
}
