const rubles = new Intl.NumberFormat('ru-RU', { style: 'currency', currency: 'RUB', minimumFractionDigits: 0 })
const dates = new Intl.DateTimeFormat('ru-RU', { day: 'numeric', month: 'long', hour: '2-digit', minute: '2-digit' })

export const money = (kopecks: number) => rubles.format(kopecks / 100)
export const date = (iso: string) => dates.format(new Date(iso))
export const shortId = (id: string) => id.slice(0, 8)
