import { useEffect, useSyncExternalStore } from 'react'
import { useI18n } from '../i18n'

type Toast = { id: number; text: string; kind: 'info' | 'error'; action?: { label: string; run: () => void } }

const LIFETIME = 6000
let toasts: Toast[] = []
let lastId = 0
const listeners = new Set<() => void>()

function update(next: Toast[]) {
  toasts = next
  listeners.forEach((notify) => notify())
}

function subscribe(listener: () => void) {
  listeners.add(listener)
  return () => {
    listeners.delete(listener)
  }
}

export function toast(text: string, options: Partial<Omit<Toast, 'id' | 'text'>> = {}) {
  lastId += 1
  update([...toasts.slice(-2), { id: lastId, text, kind: 'info', ...options }]) // на экране не больше трёх
}

const dismiss = (id: number) => update(toasts.filter((t) => t.id !== id))

export function Toasts() {
  const shown = useSyncExternalStore(subscribe, () => toasts)
  return (
    <div className="toasts" role="status" aria-live="polite" data-testid="toasts">
      {shown.map((t) => <ToastCard key={t.id} toast={t} />)}
    </div>
  )
}

function ToastCard({ toast: { id, text, kind, action } }: { toast: Toast }) {
  const { t } = useI18n()
  useEffect(() => {
    const timer = window.setTimeout(() => dismiss(id), LIFETIME)
    return () => window.clearTimeout(timer)
  }, [id])

  return (
    <div className={`toast ${kind}`} data-testid="toast" data-kind={kind}>
      <span>{text}</span>
      {action && (
        <button type="button" className="link" data-testid="toast-action" onClick={() => { action.run(); dismiss(id) }}>{action.label}</button>
      )}
      <button type="button" className="icon" aria-label={t.common.close} data-testid="toast-close" onClick={() => dismiss(id)}>×</button>
    </div>
  )
}
