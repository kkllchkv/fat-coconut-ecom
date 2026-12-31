import { Link } from 'react-router'
import { listStuck } from './api'
import { date, money } from './format'
import { LoadState } from './LoadState'
import { a } from './texts'
import { useLoad } from './useLoad'

export function StuckPayments() {
  const { data, errorText, reload } = useLoad(listStuck, [])
  if (!data || errorText) return <LoadState error={errorText} onRetry={reload} />
  if (data.items.length === 0) return <p data-testid="stuck-empty">{a.stuckEmpty}</p>
  return (
    <div className="table">
      <table data-testid="stuck-table">
        <thead><tr><th>{a.order.id}</th><th>{a.payment.reason}</th><th className="number">{a.order.amount}</th><th>{a.since}</th></tr></thead>
        <tbody>
          {data.items.map((s) => (
            <tr key={s.payment_id + s.refund_id} data-testid="stuck-row" data-order-id={s.order_id}>
              <td><Link to={`/admin/orders/${s.order_id}`}>{s.order_id.slice(0, 8)}</Link></td>
              <td>{a.reason[s.reason]}</td><td className="number">{money(s.amount)}</td><td>{date(s.since)}</td>
            </tr>
          ))}
        </tbody>
      </table>
    </div>
  )
}
