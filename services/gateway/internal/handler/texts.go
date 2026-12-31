package handler

import (
	"fmt"

	"github.com/kkllchkv/fat-coconut-ecom/services/gateway/internal/gateway"
)

// texts это все слова страниц оплаты и подтверждения на одном языке.
type texts struct {
	Lang                                          string
	Title, Card, Pay, Confirm, BankTitle          string
	Works, Declined, NoMoney, AsksCode, NeverReal string
	CodeTitle, Code, Submit, Returning, ReturnNow string
	NotFound, NotTestCard, NoCodeNeeded           string
	AlreadyPaid, Processing, Failed, Expired      string
	wrongCode                                     string
}

var english = texts{
	Lang: "en", Title: "Test payment", Card: "Test card number", Pay: "Pay", Confirm: "Your bank asks you to confirm the payment.", BankTitle: "Bank confirmation",
	Works: "the payment goes through", Declined: "the card is declined", NoMoney: "not enough money", AsksCode: "the bank asks for a code, the right one is 1234",
	NeverReal: "Do not enter a real card, the gateway will not accept it",
	CodeTitle: "Bank confirmation", Code: "Code from the text message", Submit: "Confirm", Returning: "Taking you back to the shop.", ReturnNow: "Go back now",
	NotFound: "There is no such payment.", NotTestCard: "This is not a test card. Use a number from the list below.", NoCodeNeeded: "No confirmation is needed.",
	AlreadyPaid: "This order is already paid.", Processing: "The bank is still processing the payment. Go back to the shop.",
	Failed: "The payment failed. Go back to the shop.", Expired: "The time to pay is up. Go back to the shop.",
	wrongCode: "Wrong code. Attempts left: %d.",
}

var vietnamese = texts{
	Lang: "vi", Title: "Thanh toán thử nghiệm", Card: "Số thẻ thử nghiệm", Pay: "Thanh toán", Confirm: "Ngân hàng yêu cầu bạn xác nhận thanh toán.", BankTitle: "Xác nhận của ngân hàng",
	Works: "thanh toán thành công", Declined: "thẻ bị từ chối", NoMoney: "không đủ tiền", AsksCode: "ngân hàng hỏi mã, mã đúng là 1234",
	NeverReal: "Đừng nhập thẻ thật, cổng thanh toán sẽ không chấp nhận",
	CodeTitle: "Xác nhận của ngân hàng", Code: "Mã trong tin nhắn SMS", Submit: "Xác nhận", Returning: "Đang đưa bạn về cửa hàng.", ReturnNow: "Quay lại ngay",
	NotFound: "Không có giao dịch này.", NotTestCard: "Đây không phải thẻ thử nghiệm. Hãy dùng một số trong danh sách bên dưới.", NoCodeNeeded: "Không cần xác nhận.",
	AlreadyPaid: "Đơn hàng này đã được thanh toán.", Processing: "Ngân hàng vẫn đang xử lý thanh toán. Hãy quay lại cửa hàng.",
	Failed: "Thanh toán không thành công. Hãy quay lại cửa hàng.", Expired: "Đã hết thời gian thanh toán. Hãy quay lại cửa hàng.",
	wrongCode: "Mã không đúng. Số lần thử còn lại: %d.",
}

// in выбирает язык сессии. У несуществующей сессии языка нет, тогда английский.
func in(language string) texts {
	if language == "vi" {
		return vietnamese
	}
	return english
}

func (t texts) leftAttempts(left int) string { return fmt.Sprintf(t.wrongCode, left) }

func (t texts) closed(s gateway.Status) string {
	switch s {
	case gateway.StatusSucceeded:
		return t.AlreadyPaid
	case gateway.StatusProcessing:
		return t.Processing
	case gateway.StatusFailed:
		return t.Failed
	default:
		return t.Expired
	}
}

// money пишет сумму так же, как магазин: ₽1,234.50 по-английски и 1.234,50 ₽ по-вьетнамски.
func (t texts) money(kopecks int64) string {
	thousands, decimal := ",", "."
	if t.Lang == "vi" {
		thousands, decimal = ".", ","
	}
	digits := fmt.Sprint(kopecks / 100)
	for i := len(digits) - 3; i > 0; i -= 3 {
		digits = digits[:i] + thousands + digits[i:]
	}
	if rest := kopecks % 100; rest != 0 {
		digits += fmt.Sprintf("%s%02d", decimal, rest)
	}
	if t.Lang == "vi" {
		return digits + "\u00a0₽"
	}
	return "₽" + digits
}
