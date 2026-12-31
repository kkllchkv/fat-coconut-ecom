// Package mail отправляет письма по SMTP.
package mail

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"mime"
	"mime/multipart"
	"mime/quotedprintable"
	"net"
	"net/mail"
	"net/smtp"
	"net/textproto"
	"time"

	"github.com/kkllchkv/fat-coconut-ecom/services/notifications/internal/service"
)

const timeout = 10 * time.Second

type Mailer struct {
	addr string
	from mail.Address
}

func New(addr string, from mail.Address) *Mailer { return &Mailer{addr: addr, from: from} }

func (m *Mailer) Send(ctx context.Context, message service.Message) error {
	body, err := m.compose(message)
	if err != nil {
		return err
	}
	conn, err := (&net.Dialer{Timeout: timeout}).DialContext(ctx, "tcp", m.addr)
	if err != nil {
		return err
	}
	defer conn.Close()
	// Срок на весь разговор: почта, которая молчит, не должна занять нас навсегда.
	if err := conn.SetDeadline(time.Now().Add(timeout)); err != nil {
		return err
	}
	host, _, _ := net.SplitHostPort(m.addr)
	client, err := smtp.NewClient(conn, host)
	if err != nil {
		return classify(err)
	}
	defer client.Close()
	if err := client.Mail(m.from.Address); err != nil {
		return classify(err)
	}
	if err := client.Rcpt(message.To); err != nil {
		return classify(err)
	}
	w, err := client.Data()
	if err != nil {
		return classify(err)
	}
	if _, err := w.Write(body); err != nil {
		return err
	}
	if err := w.Close(); err != nil { // только здесь сервер подтверждает, что принял письмо
		return classify(err)
	}
	_ = client.Quit() // письмо уже принято, ошибка прощания ничего не меняет
	return nil
}

// classify: коды 5xx значат постоянный отказ, 4xx можно повторить.
func classify(err error) error {
	if reply, ok := errors.AsType[*textproto.Error](err); ok && reply.Code >= 500 {
		return fmt.Errorf("%w: %w", service.ErrRejected, err)
	}
	return err
}

// compose собирает письмо из двух вариантов: простого текста и HTML.
func (m *Mailer) compose(message service.Message) ([]byte, error) {
	var out bytes.Buffer
	parts := multipart.NewWriter(&out)
	to := mail.Address{Address: message.To}
	for _, header := range [][2]string{
		{"From", m.from.String()},
		{"To", to.String()},
		{"Subject", mime.QEncoding.Encode("utf-8", message.Subject)},
		{"Date", time.Now().UTC().Format(time.RFC1123Z)},
		{"Message-ID", "<" + message.ID + "@fatcoconut>"},
		{"MIME-Version", "1.0"},
		{"Content-Type", `multipart/alternative; boundary="` + parts.Boundary() + `"`},
	} {
		fmt.Fprintf(&out, "%s: %s\r\n", header[0], header[1])
	}
	out.WriteString("\r\n")
	for _, part := range [][2]string{{"text/plain", message.Text}, {"text/html", message.HTML}} {
		w, err := parts.CreatePart(textproto.MIMEHeader{
			"Content-Type":              {part[0] + "; charset=utf-8"},
			"Content-Transfer-Encoding": {"quoted-printable"},
		})
		if err != nil {
			return nil, err
		}
		encoder := quotedprintable.NewWriter(w)
		if _, err := encoder.Write([]byte(part[1])); err != nil {
			return nil, err
		}
		if err := encoder.Close(); err != nil {
			return nil, err
		}
	}
	if err := parts.Close(); err != nil {
		return nil, err
	}
	return out.Bytes(), nil
}
