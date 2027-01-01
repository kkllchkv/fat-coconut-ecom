import { useEffect, useState } from 'react'
import { getSlots, type Delivery } from '../api'
import { useI18n } from '../i18n'
import { IslandMap, SHOP } from './IslandMap'
import { Planner } from './Planner'
import { useDelivery } from './useDelivery'

const SIGNAL_LOST = 30_000

export function DeliverySection({ orderId }: { orderId: string }) {
  const { t, errorText } = useI18n()
  const { delivery, error, accept } = useDelivery(orderId)
  const [changing, setChanging] = useState(false)
  if (!delivery) {
    return error
      ? <p className="error" role="alert" data-testid="delivery-error">{t.delivery.title}: {errorText(error)}</p>
      : <p className="muted" role="status" data-testid="delivery-preparing">{t.delivery.preparing}</p>
  }
  const planning = delivery.status === 'AWAITING_SLOT' || (delivery.status === 'SCHEDULED' && changing)
  return (
    <section className="delivery" aria-labelledby="delivery-title" data-testid="delivery" data-status={delivery.status}>
      <h2 id="delivery-title">{t.delivery.title}</h2>
      {planning ? (
        <Planner
          key={`${delivery.id}:${delivery.failed_attempts}`} delivery={delivery}
          onSaved={(next) => { accept(next); setChanging(false) }}
          onCancel={changing ? () => setChanging(false) : undefined}
        />
      ) : <Tracker delivery={delivery} onChange={() => setChanging(true)} />}
    </section>
  )
}

function Tracker({ delivery, onChange }: { delivery: Delivery; onChange: () => void }) {
  const { t, time, slot } = useI18n()
  const [zone, setZone] = useState<string>()
  const lost = useSignalLost(delivery)
  // Слоты показываем по времени магазина. Если его не узнать, останется время покупателя.
  useEffect(() => { getSlots().then((s) => setZone(s.timezone), () => {}) }, [])
  const { status, address, courier } = delivery
  const moving = status === 'ON_THE_WAY'
  return (
    <>
      <div role="status">
        <p className="delivery-status" data-testid="delivery-status">{t.delivery.status[status]}</p>
        {status === 'DELIVERED' && delivery.delivered_at && <p>{t.delivery.deliveredAt(time(delivery.delivered_at))}</p>}
        {delivery.late && <p data-testid="delivery-late">{t.delivery.late}</p>}
        {lost && courier && <p data-testid="signal-lost">{t.delivery.signalLost(time(courier.recorded_at))}</p>}
      </div>
      {status !== 'CANCELLED' && address && (
        <>
          <dl className="facts">
            {status !== 'DELIVERED' && delivery.slot_starts_at && delivery.slot_ends_at && (
              <div><dt>{t.delivery.when}</dt><dd data-testid="delivery-slot">{slot(delivery.slot_starts_at, delivery.slot_ends_at, zone)}</dd></div>
            )}
            <div><dt>{t.delivery.address}</dt><dd data-testid="delivery-address">{address.text}</dd></div>
            {delivery.comment && <div><dt>{t.delivery.comment}</dt><dd>{delivery.comment}</dd></div>}
          </dl>
          <IslandMap home={address} courier={moving ? courier ?? SHOP : null} />
        </>
      )}
      {status === 'SCHEDULED' && <button type="button" className="secondary" onClick={onChange} data-testid="delivery-change">{t.delivery.change}</button>}
    </>
  )
}

// useSignalLost: курьер в пути, но новых точек давно нет. Время считаем по часам этой страницы,
// потому что часы покупателя и курьера могут расходиться.
function useSignalLost({ status, courier }: Delivery) {
  const [lost, setLost] = useState(false)
  useEffect(() => {
    setLost(false)
    if (status !== 'ON_THE_WAY') return
    const timer = window.setTimeout(() => setLost(true), SIGNAL_LOST)
    return () => window.clearTimeout(timer)
  }, [status, courier?.recorded_at])
  return lost
}
