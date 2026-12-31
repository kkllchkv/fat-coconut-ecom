// Корзина хранится в браузере, на сервере её нет.
import { useSyncExternalStore } from 'react'

export type GiftBox = { size: number; product_ids: number[]; message: string }

export type Cart = {
  items: Record<string, number> // id товара → количество
  boxes: GiftBox[]
  promo: string
}

const CART = 'fatcoconut-cart'
const EXTRAS = 'fatcoconut-cart-extras' // наборы и промокод
const KEY = 'fatcoconut-order-key'
export const MAX_QUANTITY = 99
export const MAX_BOXES = 3
export const MAX_MESSAGE = 200

const listeners = new Set<() => void>()
let cart = load()

function read(name: string): unknown {
  try {
    return JSON.parse(localStorage.getItem(name) ?? 'null')
  } catch {
    return null
  }
}

// Хранилище браузера мог изменить кто угодно, поэтому берём из него только похожее на правду.
function load(): Cart {
  const items = Object.entries(read(CART) ?? {}).filter(
    ([id, n]) => /^\d+$/.test(id) && Number.isInteger(n) && n > 0 && n <= MAX_QUANTITY,
  )
  const extras = (read(EXTRAS) ?? {}) as Partial<Cart>
  return {
    items: Object.fromEntries(items),
    boxes: Array.isArray(extras.boxes) ? extras.boxes.filter(isBox).slice(0, MAX_BOXES) : [],
    promo: typeof extras.promo === 'string' ? extras.promo : '',
  }
}

function isBox(box: GiftBox | null) {
  return Array.isArray(box?.product_ids) && box.product_ids.length === box.size
    && box.product_ids.every(Number.isInteger) && typeof box.message === 'string'
}

function save(changes: Partial<Cart>) {
  cart = { ...cart, ...changes }
  localStorage.setItem(CART, JSON.stringify(cart.items))
  localStorage.setItem(EXTRAS, JSON.stringify({ boxes: cart.boxes, promo: cart.promo }))
  localStorage.removeItem(KEY) // другой состав корзины это другой заказ
  listeners.forEach((notify) => notify())
}

// Корзину могли изменить в соседней вкладке.
window.addEventListener('storage', (event) => {
  if (event.key !== CART && event.key !== EXTRAS && event.key !== null) return
  cart = load()
  listeners.forEach((notify) => notify())
})

function subscribe(listener: () => void) {
  listeners.add(listener)
  return () => {
    listeners.delete(listener)
  }
}

export const useCart = () => useSyncExternalStore(subscribe, () => cart)

export const bottleCount = ({ items, boxes }: Cart) =>
  Object.values(items).reduce((sum, n) => sum + n, 0) + boxes.length

export function setQuantity(id: number, quantity: number) {
  const { [id]: _, ...rest } = cart.items
  save({ items: quantity > 0 ? { ...rest, [id]: Math.min(quantity, MAX_QUANTITY) } : rest })
}

export const setPromo = (promo: string) => save({ promo })
export const setBoxes = (boxes: GiftBox[]) => save({ boxes })
export const clearCart = () => save({ items: {}, boxes: [], promo: '' })

// Запоминаем корзину целиком, чтобы удаление можно было отменить.
export function undoable(change: () => void): () => void {
  const { items, boxes } = cart
  change()
  return () => save({ items, boxes })
}

// Ключ не меняется, пока не изменилась корзина. Поэтому повтор после обрыва связи
// вернёт уже созданный заказ, а не оформит второй.
export function orderKey(): string {
  let key = localStorage.getItem(KEY)
  if (!key) {
    key = newUUID()
    localStorage.setItem(KEY, key)
  }
  return key
}

export const resetOrderKey = () => localStorage.removeItem(KEY)

// crypto.randomUUID есть только на HTTPS и localhost, getRandomValues работает везде.
export function newUUID(): string {
  const bytes = crypto.getRandomValues(new Uint8Array(16))
  bytes[6] = (bytes[6]! & 0x0f) | 0x40
  bytes[8] = (bytes[8]! & 0x3f) | 0x80
  const hex = Array.from(bytes, (b) => b.toString(16).padStart(2, '0')).join('')
  return hex.replace(/^(.{8})(.{4})(.{4})(.{4})(.{12})$/, '$1-$2-$3-$4-$5')
}
