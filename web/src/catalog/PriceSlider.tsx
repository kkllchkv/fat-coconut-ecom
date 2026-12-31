import { useEffect, useState } from 'react'
import { useI18n } from '../i18n'

type Limits = { min: number | null; max: number | null } // null значит «без ограничения»
type Props = { bounds: { min: number; max: number }; value: Limits; onChange: (value: Limits) => void }

const STEP = 1000 // 10 рублей

// PriceSlider это два стандартных ползунка на одной дорожке: их можно двигать мышью, пальцем и стрелками.
export function PriceSlider({ bounds, value, onChange }: Props) {
  const { t, money } = useI18n()
  const low = Math.floor(bounds.min / STEP) * STEP
  const high = Math.max(Math.ceil(bounds.max / STEP) * STEP, low + STEP)
  const [range, setRange] = useState(value)

  useEffect(() => setRange({ min: value.min, max: value.max }), [value.min, value.max])

  // В адрес пишем не каждый шаг, а место, где ползунок остановился.
  useEffect(() => {
    if (range.min === value.min && range.max === value.max) return
    const timer = window.setTimeout(() => onChange(range), 250)
    return () => window.clearTimeout(timer)
  }, [range, value.min, value.max, onChange])

  const min = clamp(range.min ?? low, low, high)
  const max = clamp(range.max ?? high, min, high)
  const minText = money(min === low ? bounds.min : min)
  const maxText = money(max === high ? bounds.max : max)
  const percent = (price: number) => ((price - low) / (high - low)) * 100

  return (
    <fieldset className="price" data-testid="price-filter">
      <legend>{t.filters.price} <output data-testid="price-label">{minText} – {maxText}</output></legend>
      <div className="slider">
        <span className="slider-fill" style={{ left: `${percent(min)}%`, right: `${100 - percent(max)}%` }} />
        <input
          type="range" min={low} max={high} step={STEP} value={min} aria-label={t.filters.priceFrom} aria-valuetext={minText} data-testid="price-min"
          className={min > (low + high) / 2 ? 'on-top' : undefined} // иначе у правого края его не достать из-под второго
          onChange={(e) => {
            const next = Math.min(Number(e.target.value), max)
            setRange({ ...range, min: next === low ? null : next })
          }}
        />
        <input
          type="range" min={low} max={high} step={STEP} value={max} aria-label={t.filters.priceTo} aria-valuetext={maxText} data-testid="price-max"
          onChange={(e) => {
            const next = Math.max(Number(e.target.value), min)
            setRange({ ...range, max: next === high ? null : next })
          }}
        />
      </div>
    </fieldset>
  )
}

const clamp = (n: number, low: number, high: number) => Math.min(Math.max(n, low), high)
