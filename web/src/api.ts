// Запросы к магазину по контрактам из contracts/openapi.

import { currentLanguage, type Language } from './language'

export type User = { id: string; email: string; role: 'customer' | 'admin' | 'courier'; language: Language }

export type Product = {
  id: number
  name: string
  description: string
  kind: 'pure' | 'fruit' | 'sparkling' | 'dessert'
  volume_ml: number
  price: number
  available: number
  image_url: string
  rating: number | null
  reviews_count: number
}

export type Review = { id: string; rating: number; text: string; photo_url: string | null; created_at: string }

export type MyReview = { can_review: boolean; review: Review | null }

export type ProductPage = Page<Product> & { price_range: { min: number; max: number } | null }

export type BoxSize = { size: number; price: number }

export type CartRequest = {
  items: { product_id: number; quantity: number }[]
  gift_boxes: { size: number; product_ids: number[]; message: string }[]
  promo_code: string
  expected_amount?: number
}

export type Quote = {
  items: { product: Product; quantity: number }[]
  gift_boxes: { size: number; price: number; message: string; products: Product[] }[]
  shortages: { product_id: number; available: number }[]
  promo: { code: string; applied: boolean; reason: string | null; min_amount: number | null } | null
  subtotal: number
  discount_amount: number
  amount: number
}

export type OrderStatus =
  | 'PENDING_PAYMENT' | 'PAID' | 'PAYMENT_FAILED' | 'CANCELLED' | 'PARTIALLY_REFUNDED' | 'REFUNDED'

export type Order = {
  id: string
  status: OrderStatus
  items: { product_id: number; name: string; quantity: number; price: number }[]
  gift_boxes: { size: number; price: number; message: string; items: { product_id: number; name: string; price: number }[] }[]
  subtotal: number
  discount_amount: number
  promo_code: string | null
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
  attempts_left: number
  needs_review: boolean
  refunds: Refund[]
  expires_at: string
}

export type Point = { x: number; y: number }

export type Slots = { timezone: string; items: { starts_at: string; ends_at: string; available: number }[] }

export type DeliveryStatus = 'AWAITING_SLOT' | 'SCHEDULED' | 'ASSIGNED' | 'ON_THE_WAY' | 'DELIVERED' | 'CANCELLED'

export type CourierPlace = Point & { recorded_at: string }

export type Delivery = {
  id: string
  order_id: string
  status: DeliveryStatus
  slot_starts_at: string | null
  slot_ends_at: string | null
  address: (Point & { text: string }) | null
  comment: string
  courier: CourierPlace | null
  late: boolean
  failed_attempts: number
  failure_reason: 'nobody_home' | 'wrong_address' | null
  delivered_at: string | null
  updated_at: string
}

export type DeliveryPlan = { slot_starts_at: string; address: Point & { text: string }; comment: string }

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

async function send(method: string, path: string, body?: unknown, headers: Record<string, string> = {}, signal?: AbortSignal, as: 'json' | 'blob' = 'json') {
  const isForm = body instanceof FormData // у формы с файлом браузер сам напишет Content-Type
  let response: Response
  try {
    response = await fetch(path, {
      method,
      headers: {
        'Accept-Language': currentLanguage(),
        ...(body === undefined || isForm ? {} : { 'Content-Type': 'application/json' }),
        ...(accessToken ? { Authorization: `Bearer ${accessToken}` } : {}),
        ...headers,
      },
      body: body === undefined || isForm ? body : JSON.stringify(body),
      signal,
    })
  } catch {
    throw new ApiError(0, 'network_error')
  }
  if (response.ok && as === 'blob') return response.blob()
  if (response.status === 204) return null
  const data = await response.json().catch(() => null)
  if (!response.ok) {
    throw new ApiError(response.status, data?.error?.code ?? 'internal_error', data?.error?.details)
  }
  return data
}

// Запрос от имени покупателя. Если токен истёк, обновляем его и повторяем один раз.
export async function sendAsUser(method: string, path: string, body?: unknown, headers?: Record<string, string>, as?: 'blob') {
  const used = accessToken
  try {
    return await send(method, path, body, headers, undefined, as)
  } catch (error) {
    if (!(error instanceof ApiError) || error.status !== 401) throw error
    if (accessToken === used && !(await refresh())) {
      onSessionLost()
      throw error
    }
    return send(method, path, body, headers, undefined, as)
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
  await send('POST', '/api/auth/register', { email, password, language: currentLanguage() })
  return login(email, password)
}

export const saveLanguage = (language: Language): Promise<User> => sendAsUser('PATCH', '/api/auth/me', { language })

export async function logout() {
  await send('POST', '/api/auth/logout')
  accessToken = null
}

export const requestPasswordReset = (email: string) => send('POST', '/api/auth/password-reset', { email })

export const confirmPasswordReset = (token: string, password: string) =>
  send('POST', '/api/auth/password-reset/confirm', { token, password })

export const getProducts = (query: string, signal?: AbortSignal): Promise<ProductPage> =>
  send('GET', `/api/products?${query}`, undefined, {}, signal)

export const getProduct = (id: string): Promise<Product> => send('GET', `/api/products/${encodeURIComponent(id)}`)

export const getReviews = (productId: number, offset: number): Promise<Page<Review>> =>
  send('GET', `/api/products/${productId}/reviews?limit=20&offset=${offset}`)

export const getMyReview = (productId: number): Promise<MyReview> => sendAsUser('GET', `/api/products/${productId}/reviews/mine`)

export const createReview = (productId: number, form: FormData): Promise<Review> =>
  sendAsUser('POST', `/api/products/${productId}/reviews`, form)

export const deleteReview = (id: string) => sendAsUser('DELETE', `/api/reviews/${encodeURIComponent(id)}`)

export const getBoxSizes = (): Promise<{ items: BoxSize[] }> => send('GET', '/api/gift-boxes')

export const quoteCart = (cart: CartRequest, signal: AbortSignal): Promise<Quote> =>
  send('POST', '/api/cart/quote', cart, {}, signal)

export const createOrder = (cart: CartRequest, key: string): Promise<Order> =>
  sendAsUser('POST', '/api/orders', cart, { 'Idempotency-Key': key })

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

export const getSlots = (): Promise<Slots> => send('GET', '/api/deliveries/slots')

export const getDelivery = (orderId: string): Promise<Delivery> =>
  sendAsUser('GET', `/api/deliveries?order_id=${encodeURIComponent(orderId)}`)

export const planDelivery = (id: string, plan: DeliveryPlan): Promise<Delivery> =>
  sendAsUser('PUT', `/api/deliveries/${encodeURIComponent(id)}/plan`, plan)

// watchDelivery слушает доставку по WebSocket, пока соединение не закроется. Браузер не умеет добавлять
// к WebSocket заголовки, поэтому токен уходит первым сообщением.
export function watchDelivery(
  id: string, onDelivery: (delivery: Delivery) => void, onCourier: (place: CourierPlace) => void, signal: AbortSignal,
): Promise<void> {
  return new Promise((resolve) => {
    const socket = new WebSocket(`${location.origin.replace(/^http/, 'ws')}/api/deliveries/${encodeURIComponent(id)}/live`)
    signal.addEventListener('abort', () => socket.close(), { once: true })
    socket.onopen = () => socket.send(JSON.stringify({ type: 'auth', token: accessToken }))
    socket.onmessage = (event) => {
      const message = JSON.parse(event.data)
      if (signal.aborted) return
      if (message.type === 'delivery') onDelivery(message.delivery)
      if (message.type === 'location') onCourier(message.courier)
    }
    socket.onclose = () => resolve()
  })
}
