import { useCallback, useMemo } from 'react'
import { useSearchParams } from 'react-router'

export const KINDS = ['pure', 'fruit', 'sparkling', 'dessert'] as const
export const SORTS = ['', 'price_asc', 'price_desc', 'name'] as const

const NAMES = ['q', 'kind', 'min_price', 'max_price', 'in_stock', 'sort']

// useFilters хранит фильтры в адресе страницы: ссылкой можно поделиться, а «Назад» их вернёт.
export function useFilters() {
  const [params, setParams] = useSearchParams()

  const set = useCallback((changes: Record<string, string | string[] | null>, replace = true) => {
    setParams((old) => {
      const next = new URLSearchParams(old)
      for (const [name, value] of Object.entries(changes)) {
        next.delete(name)
        for (const v of [value ?? []].flat()) if (v !== '') next.append(name, v)
      }
      return next
    }, { replace, preventScrollReset: true })
  }, [setParams])

  // В адресе могут написать что угодно, в API уходит только понятное.
  const filters = useMemo(() => {
    const price = (name: string) => {
      const raw = params.get(name)
      return raw && /^\d{1,9}$/.test(raw) ? Number(raw) : null
    }
    return {
      q: (params.get('q') ?? '').slice(0, 100),
      kinds: KINDS.filter((k) => params.getAll('kind').includes(k)),
      min: price('min_price'),
      max: price('max_price'),
      inStock: params.get('in_stock') === 'true',
      sort: SORTS.find((s) => s === params.get('sort')) ?? '',
    }
  }, [params])

  const query = useMemo(() => {
    const out = new URLSearchParams({ limit: '100' })
    if (filters.q) out.set('q', filters.q)
    for (const kind of filters.kinds) out.append('kind', kind)
    const crossed = filters.min !== null && filters.max !== null && filters.min > filters.max
    if (filters.min !== null) out.set('min_price', String(filters.min))
    if (filters.max !== null && !crossed) out.set('max_price', String(filters.max))
    if (filters.inStock) out.set('in_stock', 'true')
    if (filters.sort) out.set('sort', filters.sort)
    return out.toString()
  }, [filters])

  const active = filters.q !== '' || filters.kinds.length > 0 || filters.min !== null || filters.max !== null || filters.inStock
  const reset = useCallback(() => set(Object.fromEntries(NAMES.map((n) => [n, null]))), [set])
  return { filters, query, set, reset, active, productId: params.get('product') }
}
