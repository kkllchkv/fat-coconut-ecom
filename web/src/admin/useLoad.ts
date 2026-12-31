import { useCallback, useEffect, useState, type DependencyList } from 'react'
import { errorText } from './api'

// useLoad загружает данные экрана и умеет перечитать их после действия.
export function useLoad<T>(load: () => Promise<T>, deps: DependencyList) {
  const [data, setData] = useState<T | null>(null)
  const [error, setError] = useState<unknown>(null)
  const [attempt, setAttempt] = useState(0)

  useEffect(() => {
    let stale = false
    load().then(
      (next) => { if (!stale) { setData(next); setError(null) } },
      (e: unknown) => { if (!stale) setError(e) },
    )
    return () => { stale = true }
  }, [...deps, attempt])

  const reload = useCallback(() => setAttempt((n) => n + 1), [])
  return { data, setData, error, errorText: error ? errorText(error) : '', reload }
}
