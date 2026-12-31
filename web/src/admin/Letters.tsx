import { useState } from 'react'
import { useSearchParams } from 'react-router'
import { shortId } from '../i18n'
import { toast } from '../ui/toasts'
import { errorText, listLetters, retryLetter, type Letter } from './api'
import { date } from './format'
import { LoadState } from './LoadState'
import { a } from './texts'
import { useLoad } from './useLoad'

const PAGE = 50

export function Letters() {
  const [params, setParams] = useSearchParams()
  const status = params.get('status') ?? ''
  const [limit, setLimit] = useState(PAGE)
  const { data, errorText: loadError, reload } = useLoad(() => listLetters(status, limit), [status, limit])

  async function retry(letter: Letter) {
    try {
      await retryLetter(letter.id)
      toast(a.letter.retried)
    } catch (e) {
      toast(errorText(e), { kind: 'error' })
    }
    reload()
  }

  return (
    <>
      <div className="admin-filters">
        <label>{a.order.status}
          <select value={status} onChange={(e) => setParams(e.target.value ? { status: e.target.value } : {}, { replace: true })} data-testid="letter-status">
            <option value="">{a.all}</option>
            {Object.entries(a.letter.status).map(([value, text]) => <option key={value} value={value}>{text}</option>)}
          </select>
        </label>
      </div>
      {!data || loadError ? <LoadState error={loadError} onRetry={reload} /> : data.total === 0 ? <p data-testid="letters-empty">{a.letter.empty}</p> : (
        <>
          <div className="table">
            <table data-testid="letters-table">
              <thead><tr><th>{a.letter.title}</th><th>{a.letter.to}</th><th>{a.order.created}</th><th>{a.order.status}</th><th className="number">{a.payment.attempts}</th><th>{a.letter.error}</th><th /></tr></thead>
              <tbody>
                {data.items.map((l) => (
                  <tr key={l.id} data-testid="letter-row" data-letter-id={l.id}>
                    <td>{a.letter.kind[l.kind]}</td>
                    <td>{l.email ?? shortId(l.user_id)}</td>
                    <td>{date(l.created_at)}</td>
                    <td>{a.letter.status[l.status]}</td>
                    <td className="number">{l.attempts}</td>
                    <td>{l.last_error ?? a.none}</td>
                    <td>{l.status === 'FAILED' && <button type="button" className="link" onClick={() => retry(l)} data-testid="letter-retry">{a.letter.retry}</button>}</td>
                  </tr>
                ))}
              </tbody>
            </table>
          </div>
          {data.items.length < data.total && limit < 100 && <button type="button" className="secondary" onClick={() => setLimit(100)} data-testid="letters-more">{a.letter.more}</button>}
        </>
      )}
    </>
  )
}
