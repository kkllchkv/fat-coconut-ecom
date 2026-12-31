import type { Product } from './api'
import { useI18n } from './i18n'
import { MAX_QUANTITY, setQuantity } from './cart'

export function Quantity({ product, value }: { product: Product; value: number }) {
  const { t } = useI18n()
  return (
    <div className="quantity" role="group" aria-label={t.catalog.quantity(product.name)}>
      <button type="button" aria-label={t.catalog.less} data-testid="decrease" onClick={() => setQuantity(product.id, value - 1)}>−</button>
      <output data-testid="quantity">{value}</output>
      <button
        type="button" aria-label={t.catalog.more} data-testid="increase"
        disabled={value >= Math.min(product.available, MAX_QUANTITY)}
        onClick={() => setQuantity(product.id, value + 1)}
      >+</button>
    </div>
  )
}
