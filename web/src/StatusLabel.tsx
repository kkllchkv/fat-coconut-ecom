import type { OrderStatus } from './api'
import { useI18n } from './i18n'

export function StatusLabel({ status }: { status: OrderStatus }) {
  const { t } = useI18n()
  return <strong className={`status ${status}`} data-testid="status-label">{t.status[status]}</strong>
}
