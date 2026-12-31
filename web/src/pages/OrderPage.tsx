import { useEffect, useState } from 'react'
import { Link, useParams } from 'react-router'
import { ApiError, errorText, getOrder, getPayment, type Order, type Payment } from '../api'
import { date, money, shortId } from '../format'
import { StatusLabel } from '../StatusLabel'

const failureText: Record<string, string> = {
  card_declined: 'Банк отклонил карту.',
  insufficient_funds: 'На карте не хватило денег.',
  expired: 'Время на оплату вышло.',
  gateway_unavailable: 'Платёжная система не ответила.',
}

export function OrderPage() {
  const { id = '' } = useParams()
  const [order, setOrder] = useState<Order | null>(null)
  const [payment, setPayment] = useState<Payment | null>(null)
  const [error, setError] = useState<ApiError | null>(null)

  // Итог оплаты приходит в магазин отдельно от покупателя, поэтому статус опрашиваем,
  // пока он не станет конечным.
  useEffect(() => {
    let active = true
    let timer: number | undefined
    const started = Date.now()
    setOrder(null)
    setPayment(null)
    setError(null)

    async function poll() {
      try {
        const [nextOrder, nextPayment] = await Promise.all([getOrder(id), getPayment(id).catch(ignoreNotFound)])
        if (!active) return
        setOrder(nextOrder)
        setPayment(nextPayment)
        setError(null)
        if (nextOrder.status !== 'PENDING_PAYMENT') return
      } catch (e) {
        if (!active) return
        const failure = e instanceof ApiError ? e : new ApiError(0, 'internal_error')
        setError(failure)
        if (failure.status === 404 || failure.status === 401) return
      }
      timer = window.setTimeout(poll, Date.now() - started < 30_000 ? 1000 : 3000)
    }
    void poll()
    return () => {
      active = false
      window.clearTimeout(timer)
    }
  }, [id])

  if (error?.status === 404) {
    return (
      <section className="empty" data-testid="order-not-found">
        <h1>Такого заказа нет</h1>
        <Link to="/orders" className="button">Мои заказы</Link>
      </section>
    )
  }
  return (
    <section className="medium">
      {error && <p className="error" role="alert" data-testid="order-error">{errorText(error)}</p>}
      {!order && !error && <p className="muted" role="status">Загружаем заказ…</p>}
      {order && (
        <>
          <h1>Заказ {shortId(order.id)}</h1>
          <p className="muted">{date(order.created_at)}</p>
          <div className={`status-box ${order.status}`} role="status" data-testid="order-status" data-status={order.status}>
            <StatusLabel status={order.status} />
            <StatusDetails order={order} payment={payment} />
          </div>
          <ul className="lines">
            {order.items.map((item) => (
              <li key={item.product_id} data-testid="order-line">
                <span className="line-name">{item.name}, {item.quantity} шт.</span>
                <span className="line-sum">{money(item.price * item.quantity)}</span>
              </li>
            ))}
          </ul>
          <p className="total">Итого <strong data-testid="order-total">{money(order.amount)}</strong></p>
        </>
      )}
    </section>
  )
}

function StatusDetails({ order, payment }: { order: Order; payment: Payment | null }) {
  if (order.status === 'PAID') return <p>Спасибо! Кокосы уже собираются.</p>
  if (order.status === 'PAYMENT_FAILED') {
    return (
      <>
        <p data-testid="failure-reason">{failureText[payment?.failure_reason ?? ''] ?? 'Оплата не прошла.'} Деньги не списаны.</p>
        <Link to="/" className="button">Собрать новый заказ</Link>
      </>
    )
  }
  if (payment?.status === 'PENDING' && payment.checkout_url && /^https?:\/\//.test(payment.checkout_url)) {
    return (
      <>
        <p>Если вы уже заплатили, статус обновится сам.</p>
        <a href={payment.checkout_url} className="button" data-testid="pay-link">Оплатить {money(order.amount)}</a>
      </>
    )
  }
  if (payment && payment.status !== 'CREATED') return <p>Получили ответ банка, обновляем заказ…</p>
  return <p data-testid="payment-preparing">Готовим страницу оплаты…</p>
}

// 404 значит, что событие о заказе до payments ещё не дошло.
function ignoreNotFound(error: unknown): null {
  if (error instanceof ApiError && error.status === 404) return null
  throw error
}
