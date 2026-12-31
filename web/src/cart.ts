// Корзина хранится в браузере, на сервере её нет.
import { useSyncExternalStore } from 'react'

export type Cart = Record<string, number> // id товара → количество

const CART = 'fatcoconut-cart'
const KEY = 'fatcoconut-order-key'
export const MAX_QUANTITY = 99

const listeners = new Set<() => void>()
let cart = load()

function load(): Cart {
  try {
    const raw: unknown = JSON.parse(localStorage.getItem(CART) ?? '{}')
    return Object.fromEntries(
      Object.entries(raw as object).filter(
        ([id, n]) => /^\d+$/.test(id) && Number.isInteger(n) && n > 0 && n <= MAX_QUANTITY,
      ),
    )
  } catch {
    return {}
  }
}

function save(next: Cart) {
  cart = next
  localStorage.setItem(CART, JSON.stringify(next))
  localStorage.removeItem(KEY) // другой состав корзины это другой заказ
  listeners.forEach((notify) => notify())
}

// Корзину могли изменить в соседней вкладке.
window.addEventListener('storage', (event) => {
  if (event.key !== CART && event.key !== null) return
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

export function setQuantity(id: number, quantity: number) {
  const { [id]: _, ...rest } = cart
  save(quantity > 0 ? { ...rest, [id]: Math.min(quantity, MAX_QUANTITY) } : rest)
}

export const clearCart = () => save({})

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

// crypto.randomUUID есть только на HTTPS и localhost, getRandomValues работает везде.
function newUUID(): string {
  const bytes = crypto.getRandomValues(new Uint8Array(16))
  bytes[6] = (bytes[6]! & 0x0f) | 0x40
  bytes[8] = (bytes[8]! & 0x3f) | 0x80
  const hex = Array.from(bytes, (b) => b.toString(16).padStart(2, '0')).join('')
  return hex.replace(/^(.{8})(.{4})(.{4})(.{4})(.{12})$/, '$1-$2-$3-$4-$5')
}
