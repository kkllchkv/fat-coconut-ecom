import type { Product } from './api'
import { MAX_QUANTITY, setQuantity } from './cart'

export function Quantity({ product, value }: { product: Product; value: number }) {
  return (
    <div className="quantity" role="group" aria-label={`Количество: ${product.name}`}>
      <button type="button" aria-label="Убрать одну" data-testid="decrease" onClick={() => setQuantity(product.id, value - 1)}>−</button>
      <output data-testid="quantity">{value}</output>
      <button
        type="button" aria-label="Добавить одну" data-testid="increase"
        disabled={value >= Math.min(product.available, MAX_QUANTITY)}
        onClick={() => setQuantity(product.id, value + 1)}
      >+</button>
    </div>
  )
}
