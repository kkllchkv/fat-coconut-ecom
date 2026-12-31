import { useCallback, useEffect, useState } from 'react'
import { getProducts, type Product } from './api'
import { useI18n } from './i18n'

export function useProducts() {
  const { errorText } = useI18n()
  const [products, setProducts] = useState<Product[] | null>(null)
  const [error, setError] = useState('')

  const reload = useCallback(async () => {
    setError('')
    try {
      setProducts((await getProducts()).items)
    } catch (e) {
      setError(errorText(e))
    }
  }, [errorText])

  useEffect(() => {
    void reload()
  }, [reload])

  return { products, error, reload }
}
