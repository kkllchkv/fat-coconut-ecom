import { useState } from 'react'
import { Link, useNavigate } from 'react-router'
import { ApiError, createOrder } from '../api'
import { clearCart, orderKey, setQuantity, useCart } from '../cart'
import { useI18n } from '../i18n'
import { Quantity } from '../Quantity'
import { useSession } from '../session'
import { useProducts } from '../useProducts'

export function CartPage() {
  const { t, money, errorText } = useI18n()
  const { products, error: loadError, reload } = useProducts()
  const { user, loading } = useSession()
  const navigate = useNavigate()
  const cart = useCart()
  const [error, setError] = useState('')
  const [busy, setBusy] = useState(false)

  if (Object.keys(cart).length === 0 && !busy) {
    return (
      <section className="empty" data-testid="cart-empty">
        <h1>{t.cart.empty}</h1>
        <Link to="/" className="button">{t.cart.choose}</Link>
      </section>
    )
  }
  if (loadError) {
    return (
      <div className="error" role="alert" data-testid="cart-load-error">
        {loadError} <button type="button" className="link" onClick={reload}>{t.common.retry}</button>
      </div>
    )
  }
  if (!products) return <p className="muted" role="status">{t.cart.loading}</p>

  const lines = products.filter((p) => cart[p.id]).map((product) => ({ product, quantity: cart[product.id]! }))
  const total = lines.reduce((sum, l) => sum + l.product.price * l.quantity, 0)
  const short = lines.some((l) => l.quantity > l.product.available)

  async function checkout() {
    if (!user) {
      navigate('/login?next=/cart')
      return
    }
    setBusy(true)
    setError('')
    try {
      const items = lines.map((l) => ({ product_id: l.product.id, quantity: l.quantity }))
      const order = await createOrder(items, orderKey())
      navigate(`/orders/${order.id}`)
      clearCart()
    } catch (e) {
      if (e instanceof ApiError && e.code === 'out_of_stock') {
        const name = lines.find((l) => l.product.id === e.details.product_id)?.product.name ?? t.cart.product
        setError(t.cart.shortage(name, Number(e.details.available)))
        await reload()
      } else {
        setError(errorText(e))
      }
      setBusy(false)
    }
  }

  return (
    <section className="medium">
      <h1>{t.cart.title}</h1>
      <ul className="lines">
        {lines.map(({ product, quantity }) => (
          <li key={product.id} data-testid="cart-line" data-product-id={product.id}>
            <img src={product.image_url} alt="" width="60" height="72" />
            <div className="line-name">
              <strong>{product.name}</strong>
              {quantity > product.available && (
                <p className="error" data-testid="line-shortage">
                  {product.available === 0 ? t.cart.soldOut : t.cart.left(product.available)}
                </p>
              )}
            </div>
            <Quantity product={product} value={quantity} />
            <span className="line-sum" data-testid="line-sum">{money(product.price * quantity)}</span>
            <button type="button" className="link" onClick={() => setQuantity(product.id, 0)} aria-label={t.cart.removeNamed(product.name)} data-testid="remove">{t.cart.remove}</button>
          </li>
        ))}
      </ul>
      <p className="total">{t.common.total} <strong data-testid="cart-total">{money(total)}</strong></p>
      {error && <p className="error" role="alert" data-testid="cart-error">{error}</p>}
      <button type="button" onClick={checkout} disabled={busy || loading || short || lines.length === 0} data-testid="checkout">
        {busy ? t.cart.busy : user ? t.cart.checkout : t.cart.checkoutLogin}
      </button>
    </section>
  )
}
