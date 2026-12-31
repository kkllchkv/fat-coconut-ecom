import { useState, type FormEvent } from 'react'
import { Dialog } from '../ui/Dialog'
import { toast } from '../ui/toasts'
import { createPromoCode, errorText, listPromoCodes, stopPromoCode, toIso, toKopecks } from './api'
import { date, money } from './format'
import { LoadState } from './LoadState'
import { a } from './texts'
import { useLoad } from './useLoad'

export function PromoCodes() {
  const { data, errorText: loadError, reload } = useLoad(listPromoCodes, [])
  const [creating, setCreating] = useState(false)
  if (!data || loadError) return <LoadState error={loadError} onRetry={reload} />

  async function stop(code: string) {
    try {
      await stopPromoCode(code)
      toast(a.promo.stopped(code))
    } catch (e) {
      toast(errorText(e), { kind: 'error' })
    }
    reload()
  }

  return (
    <>
      <button type="button" onClick={() => setCreating(true)} data-testid="promo-new">{a.promo.create}</button>
      <div className="table">
        <table data-testid="promo-table">
          <thead><tr><th>{a.promo.code}</th><th>{a.promo.discount}</th><th>{a.promo.minimum}</th><th>{a.promo.used}</th><th>{a.promo.once}</th><th>{a.promo.ends}</th><th /></tr></thead>
          <tbody>
            {data.items.map((p) => {
              const ended = p.ends_at !== null && new Date(p.ends_at) <= new Date()
              return (
                <tr key={p.code} className={ended ? 'muted' : undefined} data-testid="promo-row" data-code={p.code}>
                  <td>{p.code}</td>
                  <td>{p.percent === null ? money(p.fixed_amount!) : `${p.percent}%`}</td>
                  <td>{p.min_amount ? money(p.min_amount) : a.none}</td>
                  <td>{p.used}{p.max_uses !== null && ` / ${p.max_uses}`}</td>
                  <td>{p.once_per_customer ? a.yes : a.no}</td>
                  <td>{p.ends_at ? date(p.ends_at) : a.none}</td>
                  <td>{!ended && <button type="button" className="link danger" onClick={() => stop(p.code)} data-testid="promo-stop">{a.promo.stop}</button>}</td>
                </tr>
              )
            })}
          </tbody>
        </table>
      </div>
      {creating && <PromoDialog onClose={() => setCreating(false)} onCreated={() => { setCreating(false); reload() }} />}
    </>
  )
}

function PromoDialog({ onClose, onCreated }: { onClose: () => void; onCreated: () => void }) {
  const [error, setError] = useState('')
  const [busy, setBusy] = useState(false)

  async function submit(event: FormEvent<HTMLFormElement>) {
    event.preventDefault()
    const form = new FormData(event.currentTarget)
    const text = (name: string) => String(form.get(name) ?? '').trim()
    const percent = text('type') === 'percent'
    const value = percent ? Number(text('value')) : toKopecks(text('value'))
    const minimum = toKopecks(text('minimum') || '0')
    if (value === null || !Number.isInteger(value) || minimum === null) return setError(a.errors.validation_error!)
    setBusy(true)
    try {
      const promo = await createPromoCode({
        code: text('code'), ...(percent ? { percent: value } : { fixed_amount: value }), min_amount: minimum,
        max_uses: text('max_uses') ? Number(text('max_uses')) : undefined,
        once_per_customer: form.has('once'), ends_at: toIso(form.get('ends_at')),
      })
      toast(a.promo.created(promo.code))
      onCreated()
    } catch (e) {
      setError(errorText(e))
      setBusy(false)
    }
  }

  return (
    <Dialog title={a.promo.create} onClose={onClose} testId="promo-dialog">
      <form onSubmit={submit}>
        <label htmlFor="code">{a.promo.code}</label>
        <input id="code" name="code" required minLength={3} maxLength={30} pattern="[A-Za-z0-9_\-]+" autoComplete="off" data-testid="promo-code" />
        <label htmlFor="type">{a.promo.type}</label>
        <select id="type" name="type" data-testid="promo-type"><option value="percent">{a.promo.percent}</option><option value="fixed">{a.promo.fixed}</option></select>
        <label htmlFor="value">{a.promo.value}</label>
        <input id="value" name="value" inputMode="decimal" required data-testid="promo-value" />
        <label htmlFor="minimum">{a.promo.minAmount}</label>
        <input id="minimum" name="minimum" inputMode="decimal" data-testid="promo-minimum" />
        <label htmlFor="max_uses">{a.promo.maxUses}</label>
        <input id="max_uses" name="max_uses" type="number" min={1} max={1000000} data-testid="promo-max-uses" />
        <label htmlFor="ends_at">{a.promo.endsAt}</label>
        <input id="ends_at" name="ends_at" type="datetime-local" data-testid="promo-ends" />
        <label className="check"><input type="checkbox" name="once" data-testid="promo-once" /> {a.promo.once}</label>
        {error && <p className="error" role="alert" data-testid="promo-form-error">{error}</p>}
        <button type="submit" disabled={busy} data-testid="promo-create">{a.promo.add}</button>
      </form>
    </Dialog>
  )
}
