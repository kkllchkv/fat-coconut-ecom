import { useCallback, useEffect, useState } from 'react'
import { Link } from 'react-router'
import { errorText, getOrders, type Order } from '../api'
import { date, money, shortId } from '../format'
import { StatusLabel } from '../StatusLabel'

export function OrdersPage() {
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
  }, [])

  useEffect(() => {
    void load(0)
  }, [load])

  if (total === 0) {
    return (
      <section className="empty" data-testid="orders-empty">
        <h1>Заказов пока нет</h1>
        <Link to="/" className="button">Открыть каталог</Link>
      </section>
    )
  }
  return (
    <section className="medium">
      <h1>Заказы</h1>
      {total === null && !error && <p className="muted" role="status">Загружаем заказы…</p>}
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
          {error} <button type="button" className="link" onClick={() => load(orders.length)}>Повторить</button>
        </div>
      )}
      {total !== null && orders.length < total && !error && (
        <button type="button" className="secondary" disabled={busy} onClick={() => load(orders.length)} data-testid="orders-more">Показать ещё</button>
      )}
    </section>
  )
}
