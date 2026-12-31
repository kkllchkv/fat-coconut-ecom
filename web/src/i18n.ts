import { ApiError } from './api'
import { ru } from './locales/ru'

const rubles = new Intl.NumberFormat('ru-RU', { style: 'currency', currency: 'RUB', trailingZeroDisplay: 'stripIfInteger' })
const dates = new Intl.DateTimeFormat('ru-RU', { day: 'numeric', month: 'long', hour: '2-digit', minute: '2-digit' })
const days = new Intl.DateTimeFormat('ru-RU', { day: 'numeric', month: 'long', year: 'numeric' })
const numbers = new Intl.NumberFormat('ru-RU')
const times = new Intl.DateTimeFormat('ru-RU', { hour: '2-digit', minute: '2-digit' })

const i18n = {
  t: ru,
  money: (kopecks: number) => rubles.format(kopecks / 100),
  date: (iso: string) => dates.format(new Date(iso)),
  day: (iso: string) => days.format(new Date(iso)),
  number: (value: number) => numbers.format(value),
  time: (iso: string) => times.format(new Date(iso)),
  errorText(error: unknown): string {
    if (!(error instanceof ApiError)) return ru.errors.unknown
    if (error.code === 'too_many_attempts') return ru.errors.tooMany(Number(error.details.retry_after))
    const known = ru.errors.byCode[error.code]
    if (known) return known
    if (error.code !== 'validation_error') return ru.errors.unavailable
    if (error.details.field === 'email') return ru.errors.email
    if (error.details.field === 'password') return ru.errors.password
    if (error.details.field === 'photo') return ru.errors.photo
    return ru.errors.validation
  },
}

export const useI18n = () => i18n

export const shortId = (id: string) => id.slice(0, 8)
