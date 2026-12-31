import { useEffect, useState } from 'react'
import { getProduct, type Product } from '../api'
import { useI18n } from '../i18n'
import { Dialog } from '../ui/Dialog'
import { BuyButton, stockText } from './ProductCard'
import { Rating } from './Rating'
import { Reviews } from './Reviews'

// ProductDialog открывается по ссылке ?product=7, поэтому товар догружаем сами: в списке его может не быть.
export function ProductDialog({ id, known, onClose, onReview }: { id: string; known: Product | undefined; onClose: () => void; onReview: () => void }) {
  const { t, money, errorText } = useI18n()
  const [product, setProduct] = useState(known)
  const [error, setError] = useState('')
  const [version, setVersion] = useState(0)

  useEffect(() => {
    let closed = false
    getProduct(id).then(
      (p) => { if (!closed) setProduct(p) },
      (e: unknown) => { if (!closed) setError(errorText(e)) },
    )
    return () => { closed = true }
  }, [id, version, errorText])

  return (
    <Dialog title={product?.name ?? t.cart.product} onClose={onClose} testId="product-dialog" wide>
      {error && !product && <p className="error" role="alert" data-testid="product-error">{error}</p>}
      {!product && !error && <p className="muted" role="status">{t.common.loading}</p>}
      {product && (
        <>
          <div className="product-details">
            <img src={product.image_url} alt="" width="260" height="312" />
            <div>
              <Rating product={product} />
              <p className="tag">{t.kind[product.kind]}</p>
              <p>{product.description}</p>
              <p className="muted" data-testid="dialog-stock">{stockText(t, product)}</p>
              <div className="buy">
                <strong data-testid="dialog-price">{money(product.price)}</strong>
                <BuyButton product={product} />
              </div>
            </div>
          </div>
          <Reviews productId={product.id} onChange={() => { setVersion((v) => v + 1); onReview() }} />
        </>
      )}
    </Dialog>
  )
}
