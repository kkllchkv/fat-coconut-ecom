import type { OrderStatus } from './api'

const labels: Record<OrderStatus, string> = {
  PENDING_PAYMENT: 'Ждёт оплаты',
  PAID: 'Оплачен',
  PAYMENT_FAILED: 'Не оплачен',
}

export function StatusLabel({ status }: { status: OrderStatus }) {
  return <strong className={`status ${status}`} data-testid="status-label">{labels[status]}</strong>
}
