import { useState, type FormEvent } from 'react'
import { errorText, listReconciliations, reconcile, toIso, type Reconciliation } from './api'
import { date, money } from './format'
import { LoadState } from './LoadState'
import { a } from './texts'
import { useLoad } from './useLoad'

export function Reconciliations() {
  const { data, errorText: loadError, reload } = useLoad(listReconciliations, [])
  const [error, setError] = useState('')
  const [busy, setBusy] = useState(false)

  async function run(event: FormEvent<HTMLFormElement>) {
    event.preventDefault()
    const form = new FormData(event.currentTarget)
    setBusy(true)
    setError('')
    try {
      await reconcile({ from: toIso(form.get('from')), to: toIso(form.get('to')) })
      reload()
    } catch (e) {
      setError(errorText(e))
    }
    setBusy(false)
  }

  return (
    <>
      <p className="muted">{a.recon.hint}</p>
      <form className="admin-filters" onSubmit={run}>
        <label>{a.order.from}<input type="datetime-local" step="1" name="from" data-testid="recon-from" /></label>
        <label>{a.order.to}<input type="datetime-local" step="1" name="to" data-testid="recon-to" /></label>
        <button type="submit" disabled={busy} data-testid="recon-run">{a.recon.run}</button>
      </form>
      {error && <p className="error" role="alert" data-testid="recon-error">{error}</p>}
      {(!data || loadError) && <LoadState error={loadError} onRetry={reload} />}
      {data?.items.length === 0 && <p>{a.recon.empty}</p>}
      {data?.items.map((report, i) => <Report key={report.id} report={report} open={i === 0} />)}
    </>
  )
}

function Report({ report, open }: { report: Reconciliation; open: boolean }) {
  const count = report.discrepancies.length
  const side = (status: string | null, amount: number | null) => (status === null ? a.none : `${status}, ${amount === null ? a.none : money(amount)}`)
  return (
    <details open={open} data-testid="report" data-discrepancies={count}>
      <summary>
        {date(report.from)} – {date(report.to)}. {a.recon.checked(report.checked)}.{' '}
        <strong className={count ? 'error' : undefined}>{count ? a.recon.found(count) : a.recon.clean}</strong>
      </summary>
      {count > 0 && (
        <div className="table">
          <table>
            <thead><tr><th>{a.recon.type}</th><th>{a.payment.operation}</th><th>{a.recon.shop}</th><th>{a.recon.gateway}</th></tr></thead>
            <tbody>
              {report.discrepancies.map((d) => (
                <tr key={d.operation + d.operation_id} data-testid="discrepancy" data-type={d.type}>
                  <td>{a.recon.types[d.type]}</td><td>{d.operation} {d.operation_id}</td>
                  <td>{side(d.shop_status, d.shop_amount)}</td><td>{side(d.gateway_status, d.gateway_amount)}</td>
                </tr>
              ))}
            </tbody>
          </table>
        </div>
      )}
    </details>
  )
}
