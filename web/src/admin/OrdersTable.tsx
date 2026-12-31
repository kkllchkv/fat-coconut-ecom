import { useState } from 'react'
import { Link, useSearchParams } from 'react-router'
import { shortId } from '../i18n'
import { toast } from '../ui/toasts'
import { errorText, exportOrders, listOrders, STATUSES, toIso } from './api'
import { date, money } from './format'
import { LoadState } from './LoadState'
import { a } from './texts'
import { useLoad } from './useLoad'

const PAGE = 20

export function OrdersTable() {
  const [params, setParams] = useSearchParams()
  const [exporting, setExporting] = useState(false)
  const offset = Math.max(0, Math.trunc(Number(params.get('offset'))) || 0)
  const filters = toQuery(params)
  const { data, errorText: loadError, reload } = useLoad(() => listOrders(`${filters}&limit=${PAGE}&offset=${offset}`), [filters, offset])

  function set(name: string, value: string | string[]) {
    setParams((old) => {
      const next = new URLSearchParams(old)
      if (name !== 'offset') next.delete('offset') // другие фильтры начинаем с первой страницы
      next.delete(name)
      for (const v of [value].flat()) if (v) next.append(name, v)
      return next
    }, { replace: true })
  }

  async function download() {
    setExporting(true)
    try {
      const url = URL.createObjectURL(await exportOrders(filters))
      const link = document.createElement('a')
      link.href = url
      link.download = `orders-${new Date().toISOString().slice(0, 10)}.csv`
      link.click()
      window.setTimeout(() => URL.revokeObjectURL(url), 10_000)
    } catch (e) {
      toast(errorText(e), { kind: 'error' })
    }
    setExporting(false)
  }

  const statuses = params.getAll('status')
  return (
    <>
      <div className="admin-filters">
        <label>{a.order.search}<input type="search" value={params.get('q') ?? ''} onChange={(e) => set('q', e.target.value.trim())} data-testid="order-search" /></label>
        <label>{a.order.from}<input type="datetime-local" defaultValue={params.get('from') ?? ''} onChange={(e) => set('from', e.target.value)} data-testid="order-from" /></label>
        <label>{a.order.to}<input type="datetime-local" defaultValue={params.get('to') ?? ''} onChange={(e) => set('to', e.target.value)} data-testid="order-to" /></label>
        <label>{a.order.sort}
          <select value={params.get('sort') ?? 'newest'} onChange={(e) => set('sort', e.target.value)} data-testid="order-sort">
            {Object.entries(a.sorts).map(([value, text]) => <option key={value} value={value}>{text}</option>)}
          </select>
        </label>
      </div>
      <fieldset className="chips">
        <legend>{a.order.status}</legend>
        {STATUSES.map((s) => (
          <label key={s} className="chip">
            <input
              type="checkbox" checked={statuses.includes(s)} data-testid={`status-${s}`}
              onChange={(e) => set('status', e.target.checked ? [...statuses, s] : statuses.filter((x) => x !== s))}
            />{a.status[s]}
          </label>
        ))}
      </fieldset>
      <button type="button" className="secondary" disabled={exporting} onClick={download} data-testid="export">{a.order.export}</button>
      {(loadError || !data) && <LoadState error={loadError} onRetry={reload} />}
      {data && !loadError && (
        <>
          <div className="table">
            <table data-testid="orders-table">
              <thead>
                <tr><th>{a.order.id}</th><th>{a.order.customer}</th><th>{a.order.created}</th><th>{a.order.status}</th><th className="number">{a.order.amount}</th><th className="number">{a.order.refunded}</th></tr>
              </thead>
              <tbody>
                {data.items.map((o) => (
                  <tr key={o.id} data-testid="order-row" data-order-id={o.id}>
                    <td><Link to={`/admin/orders/${o.id}`}>{shortId(o.id)}</Link></td>
                    <td><button type="button" className="link" onClick={() => set('q', o.user_id)}>{shortId(o.user_id)}</button></td>
                    <td>{date(o.created_at)}</td>
                    <td><span className={`status ${o.status}`}>{a.status[o.status]}</span></td>
                    <td className="number">{money(o.amount)}</td>
                    <td className="number">{o.refunded_amount ? money(o.refunded_amount) : a.none}</td>
                  </tr>
                ))}
              </tbody>
            </table>
          </div>
          <div className="actions pages">
            {data.total === 0 ? <p data-testid="orders-empty">{a.order.empty}</p> : (
              <p role="status" data-testid="orders-range">{a.order.range(Math.min(offset + 1, data.total), Math.min(offset + PAGE, data.total), data.total)}</p>
            )}
            <button type="button" className="secondary" disabled={offset === 0} onClick={() => set('offset', String(Math.max(0, offset - PAGE)))} data-testid="page-previous">{a.order.previous}</button>
            <button type="button" className="secondary" disabled={offset + PAGE >= data.total} onClick={() => set('offset', String(offset + PAGE))} data-testid="page-next">{a.order.next}</button>
          </div>
        </>
      )}
    </>
  )
}

function toQuery(params: URLSearchParams): string {
  const query = new URLSearchParams()
  for (const name of ['q', 'status', 'sort']) for (const v of params.getAll(name)) query.append(name, v)
  for (const name of ['from', 'to']) {
    const local = params.get(name)
    if (local && !Number.isNaN(Date.parse(local))) query.set(name, toIso(local)!)
  }
  return query.toString()
}
