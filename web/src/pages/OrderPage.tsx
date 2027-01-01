import { useCallback, useEffect, useRef, useState } from 'react'
import { Link, useParams } from 'react-router'
import { ApiError, cancelOrder, getOrder, getPayment, retryPayment, watchOrder, type Order, type OrderStatus, type Payment } from '../api'
import { DeliverySection } from '../delivery/DeliverySection'
import { shortId, useI18n } from '../i18n'
import { StatusLabel } from '../StatusLabel'
import { Dialog } from '../ui/Dialog'
import { toast } from '../ui/toasts'

// Доставка появляется после оплаты.
const WITH_DELIVERY: OrderStatus[] = ['PAID', 'PARTIALLY_REFUNDED', 'REFUNDED']

export function OrderPage() {
  const { id = '' } = useParams()
  const { t, money, date, errorText } = useI18n()
  const [order, setOrder] = useState<Order | null>(null)
  const [payment, setPayment] = useState<Payment | null>(null)
  const [error, setError] = useState<ApiError | null>(null)
  const [confirming, setConfirming] = useState(false)
  const [busy, setBusy] = useState(false)
  const refresh = useRef(() => {})

  // Итог оплаты приходит в магазин отдельно от покупателя. О переменах сообщает живое соединение,
  // а пока его нет, заказ перечитываем раз в пару секунд.
  useEffect(() => {
    const stop = new AbortController()
    let timer: number | undefined
    let live = false
    let latest = 0
    setOrder(null)
    setPayment(null)
    setError(null)

    async function load() {
      window.clearTimeout(timer)
      const request = ++latest // ответы могут прийти не по порядку, нужен только последний
      try {
        const [nextOrder, nextPayment] = await Promise.all([getOrder(id), getPayment(id).catch(ignoreNotFound)])
        if (stop.signal.aborted || request !== latest) return
        setOrder(nextOrder)
        setPayment(nextPayment)
        setError(null)
        // Опрашивать больше незачем. Живое соединение остаётся: деньги могут вернуть и позже.
        if (settled(nextOrder, nextPayment)) return
      } catch (e) {
        if (stop.signal.aborted || request !== latest) return
        const failure = e instanceof ApiError ? e : new ApiError(0, 'internal_error')
        setError(failure)
        if (failure.status === 404 || failure.status === 401) {
          stop.abort()
          return
        }
      }
      timer = window.setTimeout(load, live ? 15_000 : 2000)
    }

    async function watch() {
      while (!stop.signal.aborted) {
        await watchOrder(id, () => { live = true; void load() }, stop.signal).catch(() => {})
        live = false
        await new Promise((resolve) => window.setTimeout(resolve, 3000))
      }
    }

    refresh.current = load
    void load().then(watch)
    return () => {
      stop.abort()
      window.clearTimeout(timer)
    }
  }, [id])

  const act = useCallback(async (action: () => Promise<unknown>, done?: string) => {
    setBusy(true)
    try {
      await action()
      if (done) toast(done)
    } catch (e) {
      toast(errorText(e), { kind: 'error' })
    }
    setBusy(false)
    refresh.current()
  }, [errorText])

  if (error?.status === 404) {
    return (
      <section className="empty" data-testid="order-not-found">
        <h1>{t.order.notFound}</h1>
        <Link to="/orders" className="button">{t.order.mine}</Link>
      </section>
    )
  }
  return (
    <section className="medium">
      {error && <p className="error" role="alert" data-testid="order-error">{errorText(error)}</p>}
      {!order && !error && <p className="muted" role="status">{t.order.loading}</p>}
      {order && (
        <>
          <h1>{t.order.title(shortId(order.id))}</h1>
          <p className="muted">{date(order.created_at)}</p>
          <div className={`status-box ${order.status}`} role="status" data-testid="order-status" data-status={order.status} data-payment-status={payment?.status}>
            <StatusLabel status={order.status} />
            <StatusDetails order={order} payment={payment} busy={busy} onRetry={() => act(() => retryPayment(payment!.id))} />
          </div>
          {WITH_DELIVERY.includes(order.status) && <DeliverySection orderId={order.id} />}
          <ul className="lines">
            {order.items.map((item) => (
              <li key={item.product_id} data-testid="order-line">
                <span className="line-name">{t.order.line(item.name, item.quantity)}</span>
                {(order.status === 'PAID' || order.status === 'PARTIALLY_REFUNDED') && <Link to={`/?product=${item.product_id}`} data-testid="write-review">{t.review.write}</Link>}
                <span className="line-sum">{money(item.price * item.quantity)}</span>
              </li>
            ))}
            {order.gift_boxes.map((box, i) => (
              <li key={i} data-testid="order-box">
                <div className="line-name">
                  {t.gift.name(box.size)}
                  <p className="muted">{box.items.map((item) => item.name.replace('FatCoconut ', '')).join(', ')}</p>
                  {box.message && <p className="card-text">“{box.message}”</p>}
                </div>
                <span className="line-sum">{money(box.items.reduce((sum, item) => sum + item.price, box.price))}</span>
              </li>
            ))}
            {order.discount_amount > 0 && (
              <li className="discount" data-testid="order-discount">
                <span className="line-name">{t.promo.applied(order.promo_code ?? '')}</span>
                <span className="line-sum">−{money(order.discount_amount)}</span>
              </li>
            )}
          </ul>
          <p className="total">{t.common.total} <strong data-testid="order-total">{money(order.amount)}</strong></p>
          {payment && payment.refunds.length > 0 && <Refunds payment={payment} />}
          {order.status === 'PENDING_PAYMENT' && (
            <button type="button" className="link danger" disabled={busy} onClick={() => setConfirming(true)} data-testid="cancel-order">{t.order.cancel}</button>
          )}
        </>
      )}
      {confirming && (
        <Dialog title={t.order.cancelTitle} onClose={() => setConfirming(false)} testId="cancel-dialog">
          <p>{t.order.cancelText}</p>
          <div className="actions">
            <button
              type="button" className="danger" data-testid="cancel-confirm"
              onClick={() => { setConfirming(false); void act(() => cancelOrder(id), t.order.cancelDone) }}
            >{t.order.cancelConfirm}</button>
            <button type="button" className="secondary" onClick={() => setConfirming(false)} data-testid="cancel-dismiss">{t.common.cancel}</button>
          </div>
        </Dialog>
      )}
    </section>
  )
}

// settled: заказ больше не изменится сам, перечитывать его незачем.
function settled(order: Order, payment: Payment | null) {
  if (order.status === 'PENDING_PAYMENT' || !payment) return false
  if (payment.refunds.some((r) => r.status === 'PENDING')) return false
  // Отменённый заказ ждёт, пока платёж узнает об отмене и вернёт деньги, если они успели списаться.
  if (order.status === 'CANCELLED') return payment.status === 'CANCELLED' || payment.refunds.length > 0
  return true
}

type DetailsProps = { order: Order; payment: Payment | null; busy: boolean; onRetry: () => void }

function StatusDetails({ order, payment, busy, onRetry }: DetailsProps) {
  const { t, money, time } = useI18n()
  const reason = t.failure[payment?.failure_reason ?? '']
  switch (order.status) {
    case 'PAID':
      return <p>{t.order.paid}</p>
    case 'CANCELLED':
      return <p>{t.order.cancelled}</p>
    case 'PARTIALLY_REFUNDED':
    case 'REFUNDED':
      return <p data-testid="refunded-sum">{t.order.refunded(money(order.refunded_amount))}</p>
    case 'PAYMENT_FAILED':
      return (
        <>
          <p data-testid="failure-reason">
            {reason ?? t.order.failed} {payment?.refunds.length === 0 && t.order.notCharged}
          </p>
          <Link to="/" className="button">{t.order.again}</Link>
        </>
      )
  }
  if (payment?.needs_review) return <p data-testid="payment-review">{t.order.review}</p>
  if (payment?.status === 'PROCESSING') return <p data-testid="payment-processing">{t.order.processing}</p>
  if (payment?.status === 'DECLINED') {
    return (
      <>
        <p data-testid="decline-reason">{reason ?? t.order.failed} {t.order.declined(time(payment.expires_at))}</p>
        <button type="button" disabled={busy} onClick={onRetry} data-testid="pay-retry">{t.order.retry}</button>
      </>
    )
  }
  if (payment?.status === 'PENDING' && payment.checkout_url && /^https?:\/\//.test(payment.checkout_url)) {
    return (
      <>
        <p>{t.order.payHint}</p>
        <a href={payment.checkout_url} className="button" data-testid="pay-link">{t.order.pay(money(order.amount))}</a>
      </>
    )
  }
  if (payment && payment.status !== 'CREATED') return <p>{t.order.updating}</p>
  return <p data-testid="payment-preparing">{t.order.preparing}</p>
}

function Refunds({ payment }: { payment: Payment }) {
  const { t, money } = useI18n()
  return (
    <div data-testid="refunds">
      <h2>{t.order.refunds}</h2>
      <ul className="lines">
        {payment.refunds.map((r) => (
          <li key={r.id} data-testid="refund" data-status={r.status} data-kind={r.kind}>
            <span className="line-name">{t.order.refundKind[r.kind]}</span>
            <span className="muted">{t.order.refundStatus[r.status]}</span>
            <span className="line-sum">{money(r.amount)}</span>
          </li>
        ))}
      </ul>
    </div>
  )
}

// 404 значит, что событие о заказе до payments ещё не дошло.
function ignoreNotFound(error: unknown): null {
  if (error instanceof ApiError && error.status === 404) return null
  throw error
}
