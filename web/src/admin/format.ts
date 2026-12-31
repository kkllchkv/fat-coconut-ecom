const rubles = new Intl.NumberFormat('en-GB', { style: 'currency', currency: 'RUB', currencyDisplay: 'narrowSymbol', trailingZeroDisplay: 'stripIfInteger' })
const dates = new Intl.DateTimeFormat('en-GB', { day: 'numeric', month: 'short', hour: '2-digit', minute: '2-digit', second: '2-digit' })

export const money = (kopecks: number) => rubles.format(kopecks / 100)
export const date = (iso: string) => dates.format(new Date(iso))
