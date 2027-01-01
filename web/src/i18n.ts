import { ApiError } from './api'
import { useLanguage } from './language'
import { en, type Dictionary } from './locales/en'
import { vi } from './locales/vi'

// Цены остаются в рублях, меняется только запись: ₽1,234.50 или 1.234,50 ₽.
function create(t: Dictionary, locale: string) {
  const rubles = new Intl.NumberFormat(locale, { style: 'currency', currency: 'RUB', currencyDisplay: 'narrowSymbol', trailingZeroDisplay: 'stripIfInteger' })
  const dates = new Intl.DateTimeFormat(locale, { day: 'numeric', month: 'long', hour: '2-digit', minute: '2-digit' })
  const days = new Intl.DateTimeFormat(locale, { day: 'numeric', month: 'long', year: 'numeric' })
  const times = new Intl.DateTimeFormat(locale, { hour: '2-digit', minute: '2-digit' })
  const numbers = new Intl.NumberFormat(locale)
  const range = (from: string, to: string, options: Intl.DateTimeFormatOptions) =>
    new Intl.DateTimeFormat(locale, options).formatRange(new Date(from), new Date(to))
  return {
    t,
    money: (kopecks: number) => rubles.format(kopecks / 100),
    date: (iso: string) => dates.format(new Date(iso)),
    day: (iso: string) => days.format(new Date(iso)),
    time: (iso: string) => times.format(new Date(iso)),
    // Слоты живут по времени магазина, а не покупателя.
    dayIn: (iso: string, timeZone: string) => new Intl.DateTimeFormat(locale, { weekday: 'long', day: 'numeric', month: 'long', timeZone }).format(new Date(iso)),
    slotHours: (from: string, to: string, timeZone: string) => range(from, to, { hour: '2-digit', minute: '2-digit', timeZone }),
    slot: (from: string, to: string, timeZone?: string) => range(from, to, { day: 'numeric', month: 'long', hour: '2-digit', minute: '2-digit', timeZone }),
    number: (value: number) => numbers.format(value),
    errorText(error: unknown): string {
      if (!(error instanceof ApiError)) return t.errors.unknown
      if (error.code === 'too_many_attempts') return t.errors.tooMany(Number(error.details.retry_after))
      const known = t.errors.byCode[error.code]
      if (known) return known
      if (error.code !== 'validation_error') return t.errors.unavailable
      if (error.details.field === 'email') return t.errors.email
      if (error.details.field === 'password') return t.errors.password
      if (error.details.field === 'photo') return t.errors.photo
      return t.errors.validation
    },
  }
}

const languages = { en: create(en, 'en-GB'), vi: create(vi, 'vi-VN') }

export const useI18n = () => languages[useLanguage()]

export const shortId = (id: string) => id.slice(0, 8)
