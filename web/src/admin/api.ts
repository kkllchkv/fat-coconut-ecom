import { ApiError, sendAsUser, type Delivery, type Order, type OrderStatus, type Page, type Payment, type Product, type Refund } from '../api'
import { a } from './texts'

export type AdminOrder = Order & { user_id: string }
export type AdminProduct = Product & { version: number }

export type AdminPayment = Payment & {
  user_id: string
  review_reason: string | null
  review_since: string | null
  refundable: number
  attempts: {
    id: string; number: number; status: string; session_id: string | null
    captured_amount: number | null; failure_reason: string | null; updated_at: string
  }[]
  ledger: { operation_id: string; kind: string; account: string; amount: number; created_at: string }[]
}

export type StuckItem = { payment_id: string; order_id: string; refund_id: string | null; reason: string; amount: number; since: string }

export type PromoCode = {
  code: string; percent: number | null; fixed_amount: number | null; min_amount: number
  max_uses: number | null; used: number; once_per_customer: boolean; ends_at: string | null
}

export type NewPromoCode = {
  code: string; percent?: number; fixed_amount?: number; min_amount: number
  max_uses?: number; once_per_customer: boolean; ends_at?: string
}

export type Reconciliation = {
  id: string; from: string; to: string; checked: number; created_at: string
  discrepancies: {
    type: keyof typeof a.recon.types; operation: string; operation_id: string; payment_id: string | null
    shop_status: string | null; gateway_status: string | null; shop_amount: number | null; gateway_amount: number | null
  }[]
}

export type Letter = {
  id: string; user_id: string; kind: keyof typeof a.letter.kind; email: string | null; status: keyof typeof a.letter.status
  attempts: number; last_error: string | null; created_at: string; sent_at: string | null
}

export type AdminDelivery = Delivery & { user_id: string; courier_id: string | null }

export const STATUSES = Object.keys(a.status) as OrderStatus[]

const at = (path: string, id: string | number, action = '') => `/api/admin/${path}/${encodeURIComponent(id)}${action}`

export const listOrders = (query: string): Promise<Page<AdminOrder>> => sendAsUser('GET', `/api/admin/orders?${query}`)
export const exportOrders = (query: string): Promise<Blob> => sendAsUser('GET', `/api/admin/orders/export.csv?${query}`, undefined, {}, 'blob')
export const getOrder = (id: string): Promise<AdminOrder> => sendAsUser('GET', at('orders', id))

export const getPayment = (orderId: string): Promise<AdminPayment> => sendAsUser('GET', `/api/admin/payments?order_id=${encodeURIComponent(orderId)}`)
export const listStuck = (): Promise<{ items: StuckItem[] }> => sendAsUser('GET', '/api/admin/payments/stuck')
export const refundPayment = (id: string, amount: number, key: string): Promise<Refund> =>
  sendAsUser('POST', at('payments', id, '/refunds'), { amount }, { 'Idempotency-Key': key })
export const recheckPayment = (id: string) => sendAsUser('POST', at('payments', id, '/recheck'))
export const resolvePayment = (id: string, action: 'accept' | 'refund') => sendAsUser('POST', at('payments', id, '/resolve'), { action })

export const listProducts = (): Promise<{ items: AdminProduct[] }> => sendAsUser('GET', '/api/admin/products')
export const updateProduct = (id: number, change: { version: number; price: number; stock_change: number }): Promise<AdminProduct> =>
  sendAsUser('PATCH', at('products', id), change)

export const listPromoCodes = (): Promise<{ items: PromoCode[] }> => sendAsUser('GET', '/api/admin/promo-codes')
export const createPromoCode = (promo: NewPromoCode): Promise<PromoCode> => sendAsUser('POST', '/api/admin/promo-codes', promo)
export const stopPromoCode = (code: string): Promise<PromoCode> => sendAsUser('POST', at('promo-codes', code, '/stop'))

export const listReconciliations = (): Promise<{ items: Reconciliation[] }> => sendAsUser('GET', '/api/admin/reconciliations')
export const reconcile = (period: { from?: string; to?: string }): Promise<Reconciliation> => sendAsUser('POST', '/api/admin/reconciliations', period)

export const listLetters = (status: string, limit: number): Promise<Page<Letter>> =>
  sendAsUser('GET', `/api/admin/letters?limit=${limit}${status && `&status=${status}`}`)
export const retryLetter = (id: string): Promise<Letter> => sendAsUser('POST', at('letters', id, '/retry'))

export const listDeliveries = (status: string, late: boolean, limit: number): Promise<Page<AdminDelivery>> =>
  sendAsUser('GET', `/api/admin/deliveries?limit=${limit}&late=${late}${status && `&status=${status}`}`)
export const releaseDelivery = (id: string): Promise<AdminDelivery> => sendAsUser('POST', at('deliveries', id, '/release'))

export const errorText = (e: unknown) => (e instanceof ApiError && a.errors[e.code]) || a.unknown

// Рубли из поля ввода в копейки. Считаем по строке, чтобы дробные числа ничего не потеряли.
export function toKopecks(text: string): number | null {
  const match = /^(\d{1,7})(?:[.,](\d{1,2}))?$/.exec(text.trim())
  return match ? Number(match[1]) * 100 + Number((match[2] ?? '').padEnd(2, '0')) : null
}

export const toRubles = (kopecks: number) => (kopecks % 100 === 0 ? String(kopecks / 100) : (kopecks / 100).toFixed(2))

// Поле datetime-local хранит местное время, а API ждёт UTC.
export const toIso = (local: FormDataEntryValue | string | null) => (local ? new Date(String(local)).toISOString() : undefined)
