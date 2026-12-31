// Запросы к магазину по контрактам из contracts/openapi.

export type User = { id: string; email: string; role: 'customer' | 'admin' }

export type Product = {
  id: number
  name: string
  description: string
  volume_ml: number
  price: number
  available: number
  image_url: string
}

export type OrderStatus =
  | 'PENDING_PAYMENT' | 'PAID' | 'PAYMENT_FAILED' | 'CANCELLED' | 'PARTIALLY_REFUNDED' | 'REFUNDED'

export type Order = {
  id: string
  status: OrderStatus
  items: { product_id: number; name: string; quantity: number; price: number }[]
  amount: number
  refunded_amount: number
  created_at: string
}

export type Refund = {
  id: string
  amount: number
  kind: 'requested' | 'order_cancelled' | 'extra_payment' | 'amount_mismatch'
  status: 'PENDING' | 'SUCCEEDED' | 'FAILED'
  created_at: string
}

export type Payment = {
  id: string
  order_id: string
  status: 'CREATED' | 'PENDING' | 'PROCESSING' | 'DECLINED' | 'SUCCEEDED' | 'FAILED' | 'CANCELLED'
  amount: number
  refunded_amount: number
  checkout_url: string | null
  failure_reason: string | null
  attempt: number
  needs_review: boolean
  refunds: Refund[]
  expires_at: string
}

export type Page<T> = { items: T[]; total: number }

export class ApiError extends Error {
  constructor(
    public status: number, // 0 значит, что ответа не было
    public code: string,
    public details: Record<string, unknown> = {},
  ) {
    super(code)
  }
}

// Access-токен живёт только в памяти вкладки: из localStorage его украл бы любой чужой скрипт.
// После перезагрузки страницы новый токен выдаётся по refresh-cookie.
let accessToken: string | null = null
let onSessionLost = () => {}

export function whenSessionLost(callback: () => void) {
  onSessionLost = callback
}

async function send(method: string, path: string, body?: unknown, headers: Record<string, string> = {}) {
  let response: Response
  try {
    response = await fetch(path, {
      method,
      headers: {
        ...(body === undefined ? {} : { 'Content-Type': 'application/json' }),
        ...(accessToken ? { Authorization: `Bearer ${accessToken}` } : {}),
        ...headers,
      },
      body: body === undefined ? undefined : JSON.stringify(body),
    })
  } catch {
    throw new ApiError(0, 'network_error')
  }
  if (response.status === 204) return null
  const data = await response.json().catch(() => null)
  if (!response.ok) {
    throw new ApiError(response.status, data?.error?.code ?? 'internal_error', data?.error?.details)
  }
  return data
}

// Запрос от имени покупателя. Если токен истёк, обновляем его и повторяем один раз.
async function sendAsUser(method: string, path: string, body?: unknown, headers?: Record<string, string>) {
  const used = accessToken
  try {
    return await send(method, path, body, headers)
  } catch (error) {
    if (!(error instanceof ApiError) || error.status !== 401) throw error
    if (accessToken === used && !(await refresh())) {
      onSessionLost()
      throw error
    }
    return send(method, path, body, headers)
  }
}

let refreshing: Promise<boolean> | null = null

// Refresh-токен одноразовый, поэтому два обновления сразу недопустимы: второе получит 401.
// Внутри вкладки помогает общий promise, между вкладками блокировка браузера.
function refresh(): Promise<boolean> {
  refreshing ??= withLock(async () => {
    try {
      accessToken = (await send('POST', '/api/auth/refresh')).access_token
      return true
    } catch (error) {
      if (error instanceof ApiError && error.status === 401) {
        accessToken = null
        return false
      }
      throw error
    }
  }).finally(() => {
    refreshing = null
  })
  return refreshing
}

function withLock(work: () => Promise<boolean>): Promise<boolean> {
  // navigator.locks есть только на HTTPS и localhost.
  return navigator.locks ? navigator.locks.request('fatcoconut-refresh', work) : work()
}

export async function restoreSession(): Promise<User | null> {
  return (await refresh()) ? send('GET', '/api/auth/me') : null
}

export async function login(email: string, password: string): Promise<User> {
  accessToken = (await send('POST', '/api/auth/login', { email, password })).access_token
  return send('GET', '/api/auth/me')
}

export async function register(email: string, password: string): Promise<User> {
  await send('POST', '/api/auth/register', { email, password })
  return login(email, password)
}

export async function logout() {
  await send('POST', '/api/auth/logout')
  accessToken = null
}

export const getProducts = (): Promise<Page<Product>> => send('GET', '/api/products?limit=100')

export const createOrder = (items: { product_id: number; quantity: number }[], key: string): Promise<Order> =>
  sendAsUser('POST', '/api/orders', { items }, { 'Idempotency-Key': key })

export const getOrders = (offset: number): Promise<Page<Order>> =>
  sendAsUser('GET', `/api/orders?limit=20&offset=${offset}`)

export const getOrder = (id: string): Promise<Order> => sendAsUser('GET', `/api/orders/${encodeURIComponent(id)}`)

export const getPayment = (orderId: string): Promise<Payment> =>
  sendAsUser('GET', `/api/payments?order_id=${encodeURIComponent(orderId)}`)

export const cancelOrder = (id: string): Promise<Order> => sendAsUser('POST', `/api/orders/${encodeURIComponent(id)}/cancel`)

// watchOrder держит соединение с магазином и вызывает onChange, когда меняется заказ или платёж.
// EventSource не умеет передавать токен, поэтому поток читаем через fetch.
// Завершается, когда соединение закрылось, и бросает ошибку, если его не открыть.
export async function watchOrder(id: string, onChange: () => void, signal: AbortSignal) {
  const response = await fetch(`/api/orders/${encodeURIComponent(id)}/events`, {
    headers: { Authorization: `Bearer ${accessToken}` }, signal,
  })
  if (!response.ok || !response.body) throw new ApiError(response.status, 'live_updates_unavailable')
  const reader = response.body.pipeThrough(new TextDecoderStream()).getReader()
  let buffer = ''
  for (;;) {
    const { value, done } = await reader.read()
    if (done) return
    buffer += value
    const messages = buffer.split('\n\n')
    buffer = messages.pop()! // последнее сообщение могло прийти не целиком
    if (messages.some((m) => m.startsWith('event:'))) onChange() // строки с двоеточия это пульс
  }
}

export const retryPayment = (paymentId: string): Promise<Payment> =>
  sendAsUser('POST', `/api/payments/${encodeURIComponent(paymentId)}/retry`)
