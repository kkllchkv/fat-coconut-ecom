import { useCallback, useEffect, useState } from 'react'
import { ApiError, getDelivery, watchDelivery, type Delivery } from '../api'

const RETRY = 3000
const REFRESH = 15_000

// useDelivery следит за доставкой: меняет её по WebSocket, а пока соединения нет, перечитывает раз в три секунды.
// Пока доставка не появилась, возвращает null: событие об оплате могло ещё не дойти.
export function useDelivery(orderId: string) {
  const [delivery, setDelivery] = useState<Delivery | null>(null)
  const [error, setError] = useState<unknown>(null)

  // Ответ на запрос и сообщение из соединения могут прийти не по порядку.
  const accept = useCallback((next: Delivery) => setDelivery((now) => (now?.id === next.id ? newest(now, next) : next)), [])

  useEffect(() => {
    const stop = new AbortController()
    setDelivery(null)
    setError(null)

    async function load() {
      const next = await getDelivery(orderId)
      if (stop.signal.aborted) return next
      accept(next)
      setError(null)
      return next
    }

    async function follow() {
      while (!stop.signal.aborted) {
        try {
          const { id, status } = await load()
          if (status === 'DELIVERED' || status === 'CANCELLED') return
          // Оборванное соединение браузер замечает не сразу, поэтому изредка перечитываем и при живом.
          const timer = window.setInterval(() => load().catch(() => {}), REFRESH)
          await watchDelivery(id, accept, (courier) => setDelivery((now) => now && newest(now, { ...now, courier })), stop.signal)
          window.clearInterval(timer)
        } catch (e) {
          if (stop.signal.aborted) return
          if (!(e instanceof ApiError && e.status === 404)) setError(e)
        }
        await new Promise((resolve) => window.setTimeout(resolve, RETRY))
      }
    }

    void follow()
    return () => stop.abort()
  }, [orderId, accept])

  return { delivery, error, accept }
}

function newest(now: Delivery, next: Delivery): Delivery {
  if (Date.parse(next.updated_at) < Date.parse(now.updated_at)) return now
  const older = now.courier && next.courier && Date.parse(next.courier.recorded_at) < Date.parse(now.courier.recorded_at)
  return older ? { ...next, courier: now.courier } : next
}
