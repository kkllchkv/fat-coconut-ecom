import { useEffect, useRef, useState, type KeyboardEvent } from 'react'
import type { Product } from '../api'
import { useI18n } from '../i18n'
import { useDebounced } from '../useDebounced'
import { useProducts } from '../useProducts'

type Props = { value: string; onSearch: (q: string) => void; onPick: (product: Product) => void }

// SearchBox это поле с подсказками: стрелки выбирают, Enter открывает, Esc закрывает.
export function SearchBox({ value, onSearch, onPick }: Props) {
  const { t, money } = useI18n()
  const [text, setText] = useState(value)
  const [open, setOpen] = useState(false)
  const [active, setActive] = useState(-1)
  const settled = useDebounced(text.trim())
  const sent = useRef(value)
  const { products, loading } = useProducts(open && settled ? `${new URLSearchParams({ q: settled, limit: '5' })}` : null)
  const options = open && settled && settled === text.trim() ? products ?? [] : []

  // Фильтр могли сбросить снаружи: кнопкой или переходом «Назад».
  useEffect(() => {
    if (value === sent.current) return
    sent.current = value
    setText(value)
  }, [value])

  useEffect(() => {
    if (settled === sent.current || settled !== text.trim()) return
    sent.current = settled
    onSearch(settled)
  }, [settled, text, onSearch])

  useEffect(() => setActive(-1), [products])

  function pick(product: Product) {
    setOpen(false)
    onPick(product)
  }

  function onKeyDown(event: KeyboardEvent) {
    if (event.key === 'Escape' && open) {
      event.preventDefault()
      setOpen(false)
    } else if (event.key === 'Enter') {
      const chosen = options[active]
      if (chosen) {
        event.preventDefault() // иначе этот же Enter нажмёт кнопку в открывшемся окне
        pick(chosen)
      } else {
        setOpen(false)
      }
    } else if ((event.key === 'ArrowDown' || event.key === 'ArrowUp') && options.length > 0) {
      event.preventDefault()
      const step = event.key === 'ArrowDown' ? 1 : -1
      setActive((active + step + options.length + (active < 0 && step < 0 ? 1 : 0)) % options.length)
    }
  }

  return (
    <div className="search" onBlur={(e) => !e.currentTarget.contains(e.relatedTarget) && setOpen(false)}>
      <input
        type="search" role="combobox" aria-label={t.filters.search} placeholder={t.filters.search} maxLength={100} autoComplete="off"
        aria-expanded={options.length > 0} aria-controls="suggestions" aria-autocomplete="list"
        aria-activedescendant={options[active] ? `suggestion-${options[active].id}` : undefined}
        value={text} onChange={(e) => { setText(e.target.value); setOpen(true) }} onFocus={() => setOpen(true)} onKeyDown={onKeyDown} data-testid="search"
      />
      <ul id="suggestions" role="listbox" aria-label={t.filters.suggestions} hidden={options.length === 0} aria-busy={loading} data-testid="suggestions">
        {options.map((p, i) => (
          <li
            key={p.id} id={`suggestion-${p.id}`} role="option" aria-selected={i === active} data-testid="suggestion"
            onMouseDown={(e) => { e.preventDefault(); pick(p) }}
          >
            <img src={p.image_url} alt="" width="30" height="36" />
            <span>{p.name}</span>
            <span className="muted">{money(p.price)}</span>
          </li>
        ))}
      </ul>
    </div>
  )
}
