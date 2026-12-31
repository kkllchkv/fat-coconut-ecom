import type { Product } from '../api'
import { setQuantity, useCart } from '../cart'
import { useI18n } from '../i18n'
import type { Dictionary } from '../locales/ru'
import { Quantity } from '../Quantity'
import { Rating } from './Rating'

export function ProductCard({ product, onOpen }: { product: Product; onOpen: () => void }) {
  const { t, money } = useI18n()
  return (
    <li className="product" data-testid="product" data-product-id={product.id}>
      <button type="button" className="cover" onClick={onOpen} aria-label={t.catalog.details(product.name)} data-testid="open-product">
        <img src={product.image_url} alt="" width="200" height="240" />
      </button>
      <h2 data-testid="product-name">{product.name}</h2>
      <Rating product={product} />
      <p>{product.description}</p>
      <p className="muted" data-testid="product-stock">{stockText(t, product)}</p>
      <div className="buy">
        <strong data-testid="product-price">{money(product.price)}</strong>
        <BuyButton product={product} />
      </div>
    </li>
  )
}

export function BuyButton({ product }: { product: Product }) {
  const { t } = useI18n()
  const inCart = useCart().items[product.id] ?? 0
  if (inCart > 0) return <Quantity product={product} value={inCart} />
  return (
    <button
      type="button" disabled={product.available === 0} onClick={() => setQuantity(product.id, 1)}
      aria-label={t.catalog.addNamed(product.name)} data-testid="add-to-cart"
    >{t.catalog.add}</button>
  )
}

export function stockText(t: Dictionary, { volume_ml, available }: Product) {
  const stock = available === 0 ? `, ${t.catalog.soldOut}` : available <= 10 ? `, ${t.catalog.left(available)}` : ''
  return t.catalog.volume(volume_ml) + stock
}
