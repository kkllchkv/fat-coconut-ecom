import { useEffect, useState } from 'react'
import { Link, useParams } from 'react-router'
import { ApiError } from '../api'
import { newUUID } from '../cart'
import { Dialog } from '../ui/Dialog'
import { toast } from '../ui/toasts'
import { errorText, getOrder, getPayment, recheckPayment, refundPayment, resolvePayment, toKopecks, toRubles, type AdminPayment } from './api'
import { date, money } from './format'
import { LoadState } from './LoadState'
import { a } from './texts'
import { useLoad } from './useLoad'

export function OrderDetails() {
  const { id = '' } = useParams()
  const order = useLoad(() => getOrder(id), [id])
  const payment = useLoad(() => getPayment(id).catch(noPayment), [id])

  // Заказ узнаёт об оплате и возврате позже платежа, поэтому открытый экран сам перечитывает оба.
  const { reload: reloadOrder } = order
  const { reload: reloadPayment } = payment
  useEffect(() => {
    const timer = window.setInterval(() => { reloadOrder(); reloadPayment() }, 3000)
    return () => window.clearInterval(timer)
  }, [reloadOrder, reloadPayment])

  if (order.error instanceof ApiError && order.error.status === 404) return <p data-testid="admin-order-missing">{a.order.notFound}</p>
  if (!order.data) return <LoadState error={order.errorText} onRetry={order.reload} />
  const o = order.data
  const reload = () => { order.reload(); payment.reload() }

  return (
    <>
      <p><Link to="/admin">{a.order.back}</Link></p>
      <h1>{a.order.id} {o.id.slice(0, 8)}</h1>
      <dl className="facts">
        <div><dt>{a.order.status}</dt><dd className={`status ${o.status}`} data-testid="admin-order-status" data-status={o.status}>{a.status[o.status]}</dd></div>
        <div><dt>{a.order.created}</dt><dd>{date(o.created_at)}</dd></div>
        <div><dt>{a.order.customer}</dt><dd><Link to={`/admin?q=${o.user_id}`}>{o.user_id}</Link></dd></div>
        <div><dt>{a.order.id}</dt><dd>{o.id}</dd></div>
      </dl>
      <ul className="lines">
        {o.items.map((i) => (
          <li key={i.product_id}><span className="line-name">{i.name} × {i.quantity}</span><span className="line-sum">{money(i.price * i.quantity)}</span></li>
        ))}
        {o.gift_boxes.map((box, n) => (
          <li key={n}>
            <div className="line-name">
              {a.order.gift(box.size)}
              <p className="muted">{box.items.map((i) => i.name).join(', ')}</p>
              {box.message && <p className="card-text">{a.order.message}: {box.message}</p>}
            </div>
            <span className="line-sum">{money(box.items.reduce((sum, i) => sum + i.price, box.price))}</span>
          </li>
        ))}
        {o.discount_amount > 0 && <li><span className="line-name">{a.order.discount} {o.promo_code}</span><span className="line-sum">−{money(o.discount_amount)}</span></li>}
      </ul>
      <p className="total">{a.order.amount} <strong>{money(o.amount)}</strong></p>
      <h2>{a.payment.title}</h2>
      {payment.errorText && <LoadState error={payment.errorText} onRetry={payment.reload} />}
      {payment.data ? <PaymentPanel payment={payment.data} onChange={reload} /> : !payment.errorText && <p className="muted">{a.payment.none}</p>}
    </>
  )
}

function noPayment(e: unknown): null {
  if (e instanceof ApiError && e.status === 404) return null
  throw e
}

type Window = 'refund' | 'accept' | 'giveBack' | null

function PaymentPanel({ payment, onChange }: { payment: AdminPayment; onChange: () => void }) {
  const [open, setOpen] = useState<Window>(null)
  const [busy, setBusy] = useState(false)
  const mismatch = payment.attempts.find((t) => t.status === 'REVIEW')
  // Возвраты в пути тоже занимают сумму, лишние оплаты к ней не относятся.
  const reserved = payment.refunds.filter((r) => r.kind === 'requested' && r.status !== 'FAILED').reduce((sum, r) => sum + r.amount, 0)
  const left = payment.status === 'SUCCEEDED' ? payment.amount - reserved : 0

  async function act(action: () => Promise<unknown>, done: string) {
    setBusy(true)
    try {
      await action()
      toast(done)
    } catch (e) {
      toast(errorText(e), { kind: 'error' })
    }
    setOpen(null)
    setBusy(false)
    onChange()
  }

  return (
    <>
      <p data-testid="admin-payment-status" data-status={payment.status}>{payment.status} {payment.failure_reason}</p>
      {payment.needs_review && (
        <div className="notice" role="status" data-testid="admin-review">
          <strong>{a.payment.review}. {a.reason[payment.review_reason ?? '']}</strong>
          {mismatch && <p>{a.payment.mismatch(money(mismatch.captured_amount ?? 0), money(payment.amount))}</p>}
        </div>
      )}
      <div className="actions">
        {mismatch && <button type="button" disabled={busy} onClick={() => setOpen('accept')} data-testid="resolve-accept">{a.payment.accept}</button>}
        {mismatch && <button type="button" className="danger" disabled={busy} onClick={() => setOpen('giveBack')} data-testid="resolve-refund">{a.payment.giveBack}</button>}
        {left > 0 && <button type="button" disabled={busy} onClick={() => setOpen('refund')} data-testid="refund-open">{a.payment.refund}</button>}
        <button type="button" className="secondary" disabled={busy} onClick={() => act(() => recheckPayment(payment.id), a.payment.rechecked)} data-testid="recheck">{a.payment.recheck}</button>
      </div>

      <h3>{a.payment.attempts}</h3>
      <div className="table">
        <table data-testid="attempts">
          <thead><tr><th>{a.payment.number}</th><th>{a.order.status}</th><th>{a.payment.session}</th><th className="number">{a.payment.captured}</th><th>{a.payment.reason}</th><th>{a.payment.updated}</th></tr></thead>
          <tbody>
            {payment.attempts.map((t) => (
              <tr key={t.id}>
                <td>{t.number}</td><td>{t.status}</td><td>{t.session_id ?? a.none}</td>
                <td className="number">{t.captured_amount === null ? a.none : money(t.captured_amount)}</td><td>{t.failure_reason ?? a.none}</td><td>{date(t.updated_at)}</td>
              </tr>
            ))}
          </tbody>
        </table>
      </div>
      {payment.refunds.length > 0 && (
        <>
          <h3>{a.payment.refunds}</h3>
          <div className="table">
            <table data-testid="admin-refunds">
              <thead><tr><th>{a.payment.kind}</th><th>{a.order.status}</th><th className="number">{a.order.amount}</th><th>{a.order.created}</th></tr></thead>
              <tbody>
                {payment.refunds.map((r) => (
                  <tr key={r.id} data-testid="admin-refund" data-status={r.status}><td>{r.kind}</td><td>{r.status}</td><td className="number">{money(r.amount)}</td><td>{date(r.created_at)}</td></tr>
                ))}
              </tbody>
            </table>
          </div>
        </>
      )}
      {payment.ledger.length > 0 && (
        <>
          <h3>{a.payment.ledger}</h3>
          <div className="table">
            <table data-testid="ledger">
              <thead><tr><th>{a.payment.operation}</th><th>{a.payment.account}</th><th className="number">{a.order.amount}</th><th>{a.order.created}</th></tr></thead>
              <tbody>
                {payment.ledger.map((e, i) => (
                  <tr key={i}><td>{e.kind} {e.operation_id.slice(0, 8)}</td><td>{e.account}</td><td className="number">{money(e.amount)}</td><td>{date(e.created_at)}</td></tr>
                ))}
              </tbody>
            </table>
          </div>
        </>
      )}

      {open === 'refund' && <RefundDialog left={left} busy={busy} onClose={() => setOpen(null)} onSend={(sum, key) => act(() => refundPayment(payment.id, sum, key), a.payment.refundSent)} />}
      {(open === 'accept' || open === 'giveBack') && (
        <Dialog title={a.payment[open]} onClose={() => setOpen(null)} testId="resolve-dialog">
          <p>{open === 'accept' ? a.payment.acceptText : a.payment.giveBackText}</p>
          <div className="actions">
            <button type="button" className={open === 'giveBack' ? 'danger' : ''} disabled={busy} onClick={() => act(() => resolvePayment(payment.id, open === 'accept' ? 'accept' : 'refund'), a.payment.resolved)} data-testid="resolve-confirm">{a.payment[open]}</button>
            <button type="button" className="secondary" onClick={() => setOpen(null)}>{a.cancel}</button>
          </div>
        </Dialog>
      )}
    </>
  )
}

type RefundProps = { left: number; busy: boolean; onClose: () => void; onSend: (amount: number, key: string) => void }

function RefundDialog({ left, busy, onClose, onSend }: RefundProps) {
  const [key] = useState(newUUID) // один ключ на окно: двойное нажатие не вернёт деньги дважды
  const [text, setText] = useState(toRubles(left))
  const amount = toKopecks(text)
  return (
    <Dialog title={a.payment.refundTitle} onClose={onClose} testId="refund-dialog">
      <form onSubmit={(e) => { e.preventDefault(); onSend(amount!, key) }}>
        <label htmlFor="refund-amount">{a.payment.refundAmount(money(left))}</label>
        <input id="refund-amount" inputMode="decimal" value={text} onChange={(e) => setText(e.target.value)} data-testid="refund-amount" />
        <button type="submit" className="danger" disabled={busy || !amount || amount > left} data-testid="refund-confirm">{a.payment.refundConfirm}</button>
      </form>
    </Dialog>
  )
}
