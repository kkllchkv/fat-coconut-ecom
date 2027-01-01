import { useCallback, useEffect, useState, type FormEvent } from 'react'
import { getSlots, planDelivery, type Delivery, type Point, type Slots } from '../api'
import { useI18n } from '../i18n'
import { toast } from '../ui/toasts'
import { inZone, IslandMap } from './IslandMap'

type Props = { delivery: Delivery; onSaved: (delivery: Delivery) => void; onCancel?: () => void }

// Planner выбирает время и место доставки.
export function Planner({ delivery, onSaved, onCancel }: Props) {
  const { t, errorText, dayIn, slotHours } = useI18n()
  const [slots, setSlots] = useState<Slots | null>(null)
  const [chosen, setChosen] = useState(delivery.slot_starts_at ?? '')
  const [home, setHome] = useState<Point | null>(delivery.address)
  const [text, setText] = useState(delivery.address?.text ?? '')
  const [comment, setComment] = useState(delivery.comment)
  const [error, setError] = useState('')
  const [busy, setBusy] = useState(false)
  const loadSlots = useCallback(() => getSlots().then(setSlots), [])
  useEffect(() => { loadSlots().catch((e) => setError(errorText(e))) }, [loadSlots, errorText])

  const mine = (startsAt: string) => delivery.slot_starts_at !== null && Date.parse(startsAt) === Date.parse(delivery.slot_starts_at)
  const outside = home !== null && !inZone(home)

  async function submit(event: FormEvent) {
    event.preventDefault()
    if (!chosen) return setError(t.delivery.chooseSlot)
    if (!home) return setError(t.delivery.chooseHome)
    if (!text.trim()) return setError(t.delivery.writeAddress)
    setBusy(true)
    setError('')
    try {
      const saved = await planDelivery(delivery.id, { slot_starts_at: chosen, address: { x: home.x, y: home.y, text }, comment })
      toast(t.delivery.saved)
      onSaved(saved)
      return
    } catch (e) {
      setError(errorText(e))
      setBusy(false)
    }
    await loadSlots().catch(() => {}) // место мог занять другой покупатель
  }

  const dayOf = (s: Slots['items'][number]) => dayIn(s.starts_at, slots!.timezone)
  const days = [...new Set(slots?.items.map(dayOf))]
  return (
    <form onSubmit={submit} noValidate data-testid="delivery-form">
      {delivery.failure_reason && <p className="notice" data-testid="delivery-failure">{t.delivery.failure[delivery.failure_reason]}</p>}
      <p id="map-hint" className="muted">{t.delivery.pickHint}</p>
      <IslandMap home={home} onPick={setHome} />
      <p role="status" className={outside ? 'error' : 'muted'} data-testid="home-place">{outside ? t.delivery.outside : home ? t.delivery.picked(home.x, home.y) : t.delivery.notPicked}</p>
      <label htmlFor="delivery-address">{t.delivery.address}</label>
      <input id="delivery-address" value={text} maxLength={200} placeholder={t.delivery.addressExample} onChange={(e) => setText(e.target.value)} data-testid="address-text" />
      <label htmlFor="delivery-comment">{t.delivery.commentFor}</label>
      <input id="delivery-comment" value={comment} maxLength={200} onChange={(e) => setComment(e.target.value)} data-testid="address-comment" />
      <fieldset className="slots" data-testid="slots">
        <legend>{t.delivery.when}</legend>
        {slots && <p className="muted">{t.delivery.zone(slots.timezone)}</p>}
        {days.map((day) => (
          <div key={day} className="chips" role="group" aria-label={day}>
            <span className="slots-day">{day}</span>
            {slots!.items.filter((s) => dayOf(s) === day).map((s) => (
              <label key={s.starts_at} className="chip">
                <input
                  type="radio" name="slot" value={s.starts_at} checked={Date.parse(chosen) === Date.parse(s.starts_at)} disabled={s.available === 0 && !mine(s.starts_at)}
                  onChange={() => setChosen(s.starts_at)} data-testid="slot" data-available={s.available}
                />{slotHours(s.starts_at, s.ends_at, slots!.timezone)}
              </label>
            ))}
          </div>
        ))}
      </fieldset>
      {error && <p className="error" role="alert" data-testid="plan-error">{error}</p>}
      <div className="actions">
        <button type="submit" disabled={busy || outside} data-testid="plan-save">{t.delivery.save}</button>
        {onCancel && <button type="button" className="secondary" onClick={onCancel} data-testid="plan-cancel">{t.common.cancel}</button>}
      </div>
    </form>
  )
}
