import { useState } from 'react'
import { Link, useSearchParams } from 'react-router'
import { shortId } from '../i18n'
import { toast } from '../ui/toasts'
import { errorText, listDeliveries, releaseDelivery, type AdminDelivery } from './api'
import { date } from './format'
import { LoadState } from './LoadState'
import { a } from './texts'
import { useLoad } from './useLoad'

const PAGE = 50

export function Deliveries() {
  const [params, setParams] = useSearchParams()
  const status = params.get('status') ?? ''
  const late = params.get('late') === 'true'
  const [limit, setLimit] = useState(PAGE)
  const { data, errorText: loadError, reload } = useLoad(() => listDeliveries(status, late, limit), [status, late, limit])

  function filter(nextStatus: string, nextLate: boolean) {
    setParams({ ...(nextStatus && { status: nextStatus }), ...(nextLate && { late: 'true' }) }, { replace: true })
  }

  async function release(delivery: AdminDelivery) {
    try {
      await releaseDelivery(delivery.id)
      toast(a.delivery.released)
    } catch (e) {
      toast(errorText(e), { kind: 'error' })
    }
    reload()
  }

  return (
    <>
      <div className="admin-filters">
        <label>{a.order.status}
          <select value={status} onChange={(e) => filter(e.target.value, late)} data-testid="delivery-filter">
            <option value="">{a.all}</option>
            {Object.entries(a.delivery.status).map(([value, text]) => <option key={value} value={value}>{text}</option>)}
          </select>
        </label>
        <label className="check"><input type="checkbox" checked={late} onChange={(e) => filter(status, e.target.checked)} data-testid="delivery-only-late" />{a.delivery.onlyLate}</label>
      </div>
      {!data || loadError ? <LoadState error={loadError} onRetry={reload} /> : data.total === 0 ? <p data-testid="deliveries-empty">{a.delivery.empty}</p> : (
        <>
          <div className="table">
            <table data-testid="deliveries-table">
              <thead><tr><th>{a.order.id}</th><th>{a.order.status}</th><th>{a.delivery.slot}</th><th>{a.delivery.address}</th><th>{a.delivery.courier}</th><th>{a.delivery.signal}</th><th className="number">{a.delivery.failures}</th><th /></tr></thead>
              <tbody>
                {data.items.map((d) => (
                  <tr key={d.id} data-testid="delivery-row" data-order-id={d.order_id} data-status={d.status}>
                    <td><Link to={`/admin/orders/${d.order_id}`}>{shortId(d.order_id)}</Link></td>
                    <td>{a.delivery.status[d.status]}{d.late && <span className="error">, {a.delivery.late}</span>}</td>
                    <td>{d.slot_starts_at ? date(d.slot_starts_at) : a.none}</td>
                    <td className="wrap">{d.address?.text ?? a.none}</td>
                    <td>{d.courier_id ? shortId(d.courier_id) : a.none}</td>
                    <td>{d.courier ? date(d.courier.recorded_at) : a.none}</td>
                    <td className="number">{d.failed_attempts}</td>
                    <td>{(d.status === 'ASSIGNED' || d.status === 'ON_THE_WAY') && <button type="button" className="link" onClick={() => release(d)} data-testid="delivery-release">{a.delivery.release}</button>}</td>
                  </tr>
                ))}
              </tbody>
            </table>
          </div>
          {data.items.length < data.total && limit < 100 && <button type="button" className="secondary" onClick={() => setLimit(100)} data-testid="deliveries-more">{a.letter.more}</button>}
        </>
      )}
    </>
  )
}
