import { useCallback, useEffect, useState } from 'react'
import { Link } from 'react-router'
import { getOrders, type Order } from '../api'
import { shortId, useI18n } from '../i18n'
import { StatusLabel } from '../StatusLabel'

export function OrdersPage() {
  const { t, money, date, errorText } = useI18n()
  const [orders, setOrders] = useState<Order[]>([])
  const [total, setTotal] = useState<number | null>(null)
  const [error, setError] = useState('')
  const [busy, setBusy] = useState(false)

  const load = useCallback(async (offset: number) => {
    setBusy(true)
    setError('')
    try {
      const page = await getOrders(offset)
      // Пока листали, мог появиться новый заказ и сдвинуть список: повторы убираем.
      setOrders((old) => {
        const kept = offset === 0 ? [] : old
        return [...kept, ...page.items.filter((o) => !kept.some((k) => k.id === o.id))]
      })
      setTotal(page.total)
    } catch (e) {
      setError(errorText(e))
    } finally {
      setBusy(false)
    }
  }, [errorText])

  useEffect(() => {
    void load(0)
  }, [load])

  if (total === 0) {
    return (
      <section className="empty" data-testid="orders-empty">
        <h1>{t.orders.empty}</h1>
        <Link to="/" className="button">{t.common.openCatalog}</Link>
      </section>
    )
  }
  return (
    <section className="medium">
      <h1>{t.orders.title}</h1>
      {total === null && !error && <p className="muted" role="status">{t.orders.loading}</p>}
      <ul className="orders" data-testid="orders">
        {orders.map((o) => (
          <li key={o.id}>
            <Link to={`/orders/${o.id}`} data-testid="order-row" data-order-id={o.id}>
              <span><strong>{shortId(o.id)}</strong><small>{date(o.created_at)}</small></span>
              <StatusLabel status={o.status} />
              <span className="line-sum">{money(o.amount)}</span>
            </Link>
          </li>
        ))}
      </ul>
      {error && (
        <div className="error" role="alert" data-testid="orders-error">
          {error} <button type="button" className="link" onClick={() => load(orders.length)}>{t.common.retry}</button>
        </div>
      )}
      {total !== null && orders.length < total && !error && (
        <button type="button" className="secondary" disabled={busy} onClick={() => load(orders.length)} data-testid="orders-more">{t.orders.more}</button>
      )}
    </section>
  )
}
