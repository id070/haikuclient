package errtext

import (
	"context"
	"errors"
	"fmt"
	"testing"

	"github.com/id070/haikuclient/internal/autoconfig"
	"github.com/id070/haikuclient/internal/batch"
	"github.com/id070/haikuclient/internal/netproxy"
)

type kindErr string

func (k kindErr) Error() string    { return "imap: " + string(k) }
func (k kindErr) IMAPKind() string { return string(k) }

type toErr struct{}

func (toErr) Error() string   { return "to" }
func (toErr) Timeout() bool   { return true }
func (toErr) Temporary() bool { return false }

func TestDescribe(t *testing.T) {
	tests := []struct {
		err         error
		prov        string
		short, full string
	}{
		{kindErr("auth"), "webde", "пароль или IMAP", "Неверный пароль или выключен IMAP. Включите IMAP: Einstellungen → POP3/IMAP Abruf"},
		{kindErr("auth"), "gmx", "пароль или IMAP", "Неверный пароль или выключен IMAP. Включите IMAP: Einstellungen → POP3/IMAP Abruf"},
		{kindErr("auth"), "tonline", "пароль", "Неверный пароль. Нужен отдельный пароль для почтовых программ (E-Mail-Passwort), а не пароль от входа в Kundencenter"},
		{kindErr("auth"), "google", "пароль", "Неверный пароль. Нужен пароль приложения"},
		{kindErr("auth"), "yahoo", "пароль", "Неверный пароль. Нужен пароль приложения"},
		{kindErr("auth"), "other", "пароль", "Неверный пароль"},
		{autoconfig.ErrNotFound, "", "сервер?", "Не удалось определить сервер. Укажите его вручную"},
		{fmt.Errorf("w: %w", autoconfig.ErrOAuthOnly), "", "нужен OAuth", "Этот сервис требует OAuth, haikuclient его не поддерживает"},
		{kindErr("network"), "", "нет связи", "Нет подключения к серверу"},
		{fmt.Errorf("imap network: %w", &netproxy.Error{Reason: netproxy.ReasonUnreachable, Err: errors.New("x")}), "", "прокси", "Прокси недоступен"},
		{&netproxy.Error{Reason: netproxy.ReasonAuth, Err: errors.New("x")}, "", "прокси", "Прокси не принял логин или пароль"},
		{&netproxy.Error{Reason: netproxy.ReasonRefused, Err: errors.New("x")}, "", "нет связи", "Прокси не смог подключиться к серверу"},
		{&netproxy.Error{Reason: netproxy.ReasonProtocol, Err: errors.New("x")}, "", "прокси", "Ошибка прокси"},
		{kindErr("timeout"), "", "не отвечает", "Сервер не отвечает"},
		{context.DeadlineExceeded, "", "не отвечает", "Сервер не отвечает"},
		{toErr{}, "", "не отвечает", "Сервер не отвечает"},
		{kindErr("tls"), "", "сертификат", "Ошибка сертификата сервера"},
		{kindErr("protocol"), "", "ошибка", "Не удалось подключиться"},
		{errors.New("boom"), "", "ошибка", "Не удалось подключиться"},
	}
	for i, tc := range tests {
		got := Describe(tc.err, tc.prov)
		if got.Short != tc.short || got.Full != tc.full {
			t.Errorf("%d: %+v", i, got)
		}
	}
	if got := Describe(nil, "webde"); got != (Text{}) {
		t.Errorf("nil: %+v", got)
	}
}

func TestForLine(t *testing.T) {
	for s, w := range map[batch.LineStatus]string{
		batch.LineInvalid:     "Не похоже на адрес:пароль",
		batch.LineDupInList:   "Повтор в списке",
		batch.LineDupExisting: "Уже добавлен",
	} {
		if got := ForLine(s); got.Short != w || got.Full != w {
			t.Errorf("%s: %+v", s, got)
		}
	}
	if got := ForLine(batch.LineOK); got != (Text{}) {
		t.Errorf("ok: %+v", got)
	}
}
