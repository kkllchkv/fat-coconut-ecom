package service

import (
	"fmt"
	"html/template"
	"net/url"
	"strings"
	"time"
)

// Тексты писем. Каждое письмо это тема, заголовок, пара фраз и одна кнопка.

type content struct {
	Subject string
	Heading string
	Lines   []string
	Button  string
	Link    string
	Footer  string
	Lang    string
}

func KnownLanguage(language string) bool { return language == "en" || language == "vi" }

func (s *Service) render(l Letter, to Recipient, now time.Time) Message {
	c := texts(l.Kind, to.Language, shortID(l.Data.OrderID), money(l.Data.Amount, to.Language), minutesLeft(l.Data.ExpiresAt, now))
	c.Lang = to.Language
	if l.Kind == PasswordReset {
		// После # токен остаётся в браузере и не попадает в логи серверов.
		c.Link = s.cfg.ShopURL + "/reset-password#token=" + url.QueryEscape(l.Data.Token)
	} else {
		c.Link = s.cfg.ShopURL + "/orders/" + l.Data.OrderID
	}
	var html strings.Builder
	if err := layout.Execute(&html, c); err != nil {
		panic(err) // возможно только при ошибке в самом шаблоне
	}
	text := c.Heading + "\n\n" + strings.Join(c.Lines, "\n") + "\n\n" + c.Button + ": " + c.Link + "\n\n" + c.Footer + "\n"
	return Message{ID: l.ID, To: to.Email, Subject: c.Subject, Text: text, HTML: html.String()}
}

func texts(kind Kind, language, order, sum string, minutes int) content {
	if language == "vi" {
		footer := "Bạn nhận được thư này vì đã đăng ký tại FatCoconut."
		switch kind {
		case PasswordReset:
			return content{
				Subject: "Đặt mật khẩu mới", Heading: "Đặt mật khẩu mới",
				Lines:  []string{fmt.Sprintf("Liên kết chỉ dùng được một lần và hết hạn sau %d phút.", minutes), "Nếu bạn không yêu cầu, hãy bỏ qua thư này: mật khẩu cũ vẫn còn hiệu lực."},
				Button: "Chọn mật khẩu mới", Footer: footer,
			}
		case PaymentRefunded:
			return content{
				Subject: "Đã hoàn tiền cho đơn hàng " + order, Heading: "Chúng tôi đã hoàn lại " + sum,
				Lines:  []string{"Tiền của đơn hàng " + order + " đang được chuyển về thẻ của bạn. Ngân hàng có thể cần vài ngày."},
				Button: "Xem đơn hàng", Footer: footer,
			}
		case DeliveryStarted:
			return content{
				Subject: "Đơn hàng " + order + " đang trên đường đến", Heading: "Người giao hàng đã xuất phát",
				Lines:  []string{"Bạn có thể theo dõi người giao hàng trên bản đồ."},
				Button: "Mở bản đồ", Footer: footer,
			}
		case DeliveryCompleted:
			return content{
				Subject: "Đã giao đơn hàng " + order, Heading: "Chúc bạn ngon miệng!",
				Lines:  []string{"Đơn hàng " + order + " đã được giao. Hãy cho chúng tôi biết bạn thấy đồ uống thế nào."},
				Button: "Mở đơn hàng", Footer: footer,
			}
		case DeliveryFailed:
			return content{
				Subject: "Chưa giao được đơn hàng " + order, Heading: "Chúng tôi không gặp được bạn",
				Lines:  []string{"Người giao hàng đã đến nhưng chưa giao được đơn hàng " + order + ". Hãy chọn thời gian khác, giao lại miễn phí."},
				Button: "Chọn thời gian", Footer: footer,
			}
		}
		return content{
			Subject: "Đã thanh toán đơn hàng " + order, Heading: "Cảm ơn bạn! Chúng tôi đã nhận được " + sum,
			Lines:  []string{"Đơn hàng " + order + " đã được thanh toán. Chúng tôi đang chuẩn bị dừa cho bạn."},
			Button: "Xem đơn hàng", Footer: footer,
		}
	}
	unit := "minutes"
	if minutes == 1 {
		unit = "minute"
	}
	footer := "You received this letter because you have an account at FatCoconut."
	switch kind {
	case PasswordReset:
		return content{
			Subject: "Set a new password", Heading: "Set a new password",
			Lines:  []string{fmt.Sprintf("The link works once and expires in %d %s.", minutes, unit), "If you did not ask for it, ignore this letter: your old password still works."},
			Button: "Choose a new password", Footer: footer,
		}
	case PaymentRefunded:
		return content{
			Subject: "Refund for order " + order, Heading: "We have refunded " + sum,
			Lines:  []string{"The money for order " + order + " is on its way to your card. Your bank may need a few days."},
			Button: "Open the order", Footer: footer,
		}
	case DeliveryStarted:
		return content{
			Subject: "Order " + order + " is on its way", Heading: "The courier has set off",
			Lines:  []string{"You can follow the courier on the map."},
			Button: "Open the map", Footer: footer,
		}
	case DeliveryCompleted:
		return content{
			Subject: "Order " + order + " is delivered", Heading: "Enjoy your coconuts!",
			Lines:  []string{"Order " + order + " is delivered. Tell us how you liked the drinks."},
			Button: "Open the order", Footer: footer,
		}
	case DeliveryFailed:
		return content{
			Subject: "We could not deliver order " + order, Heading: "We missed you",
			Lines:  []string{"The courier came but could not hand over order " + order + ". Choose another time, it is free."},
			Button: "Choose a time", Footer: footer,
		}
	}
	return content{
		Subject: "Order " + order + " is paid", Heading: "Thank you! We have received " + sum,
		Lines:  []string{"Order " + order + " is paid. We are already packing your coconuts."},
		Button: "Open the order", Footer: footer,
	}
}

// minutesLeft: сколько минут ещё проживёт ссылка, с округлением вверх.
// Письмо могло ждать почту, поэтому считаем от момента отправки.
func minutesLeft(expiresAt *time.Time, now time.Time) int {
	if expiresAt == nil {
		return 0
	}
	return int((expiresAt.Sub(now) + time.Minute - 1) / time.Minute)
}

func shortID(id string) string { return id[:min(8, len(id))] }

// money пишет сумму так же, как сайт: ₽1,234.50 по-английски и 1.234,50 ₽ по-вьетнамски.
func money(kopecks int64, language string) string {
	thousands, decimal := ",", "."
	if language == "vi" {
		thousands, decimal = ".", ","
	}
	digits := fmt.Sprint(kopecks / 100)
	for i := len(digits) - 3; i > 0; i -= 3 {
		digits = digits[:i] + thousands + digits[i:]
	}
	if rest := kopecks % 100; rest != 0 {
		digits += fmt.Sprintf("%s%02d", decimal, rest)
	}
	if language == "vi" {
		return digits + "\u00a0₽" // неразрывный пробел
	}
	return "₽" + digits
}

var layout = template.Must(template.New("letter").Parse(`<!doctype html>
<html lang="{{.Lang}}">
<head><meta charset="utf-8"><meta name="viewport" content="width=device-width"><title>{{.Subject}}</title></head>
<body style="margin:0;padding:24px;background:#dff1f4;color:#2f1c14;font:17px/1.5 Arial,sans-serif">
<div style="max-width:520px;margin:0 auto;padding:32px;border-radius:20px;background:#ffffff">
<p style="margin:0 0 24px;font-weight:bold">FatCoconut</p>
<h1 style="margin:0 0 16px;font-size:26px;line-height:1.25">{{.Heading}}</h1>
{{range .Lines}}<p style="margin:0 0 12px">{{.}}</p>
{{end}}<p style="margin:24px 0"><a href="{{.Link}}" style="display:inline-block;padding:12px 24px;border-radius:99px;background:#2f1c14;color:#ffffff;font-weight:bold;text-decoration:none">{{.Button}}</a></p>
<p style="margin:0;color:#75594b;font-size:14px">{{.Footer}}</p>
</div>
</body>
</html>
`))
