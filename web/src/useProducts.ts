import { useCallback, useEffect, useState } from 'react'
import { errorText, getProducts, type Product } from './api'

export function useProducts() {
  const [products, setProducts] = useState<Product[] | null>(null)
  const [error, setError] = useState('')

  const reload = useCallback(async () => {
    setError('')
    try {
      setProducts((await getProducts()).items)
    } catch (e) {
      setError(errorText(e))
    }
  }, [])

  useEffect(() => {
    void reload()
  }, [reload])

  return { products, error, reload }
}
