import { useCallback, useEffect, useState } from 'react'
import { getProducts, type ProductPage } from './api'
import { useI18n } from './i18n'

// useProducts загружает каталог. query это строка фильтров для API, null значит «пока не нужно».
// Пока грузится новый список, старый остаётся на экране.
export function useProducts(query: string | null = '') {
  const { errorText } = useI18n()
  const [page, setPage] = useState<ProductPage | null>(null)
  const [error, setError] = useState('')
  const [loading, setLoading] = useState(true)
  const [attempt, setAttempt] = useState(0)

  useEffect(() => {
    if (query === null) return
    const stop = new AbortController() // ответ на прошлые фильтры не должен прийти позже нового
    setLoading(true)
    getProducts(query, stop.signal).then(
      (next) => { setPage(next); setError(''); setLoading(false) },
      (e: unknown) => {
        if (stop.signal.aborted) return
        setError(errorText(e))
        setLoading(false)
      },
    )
    return () => stop.abort()
  }, [query, attempt, errorText])

  const reload = useCallback(() => setAttempt((n) => n + 1), [])
  return { page, products: page?.items ?? null, error, loading, reload }
}
