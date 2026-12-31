import { useCallback, useEffect, useState, type FormEvent } from 'react'
import { Link, useNavigate } from 'react-router'
import { ApiError, createOrder, quoteCart, type CartRequest, type Quote } from '../api'
import { bottleCount, clearCart, orderKey, resetOrderKey, setBoxes, setPromo, setQuantity, undoable, useCart, type Cart } from '../cart'
import { useI18n } from '../i18n'
import { Quantity } from '../Quantity'
import { useSession } from '../session'
import { toast } from '../ui/toasts'

export function CartPage() {
  const { t, money, errorText } = useI18n()
  const { user, loading } = useSession()
  const navigate = useNavigate()
  const cart = useCart()
  const { quote, fresh, error: quoteError, reload } = useQuote(cart)
  const [error, setError] = useState('')
  const [busy, setBusy] = useState(false)

  if (bottleCount(cart) === 0 && !busy) {
    return (
      <section className="empty" data-testid="cart-empty">
        <h1>{t.cart.empty}</h1>
        <Link to="/" className="button">{t.cart.choose}</Link>
      </section>
    )
  }
  if (quoteError && !quote) {
    return (
      <div className="error" role="alert" data-testid="cart-load-error">
        {quoteError} <button type="button" className="link" onClick={reload}>{t.common.retry}</button>
      </div>
    )
  }
  if (!quote) return <p className="muted" role="status">{t.cart.loading}</p>

  const names = new Map([...quote.items.map((l) => l.product), ...quote.gift_boxes.flatMap((b) => b.products)].map((p) => [p.id, p.name]))
  const shortageText = ({ product_id, available }: Quote['shortages'][number]) =>
    t.cart.shortage(names.get(product_id) ?? t.cart.product, available)

  function removeWithUndo(name: string, change: () => void) {
    const undo = undoable(change)
    toast(t.cart.removed(name), { action: { label: t.common.undo, run: undo } })
  }

  async function checkout() {
    if (!user) {
      navigate('/login?next=/cart')
      return
    }
    setBusy(true)
    setError('')
    try {
      const order = await createOrder({ ...toRequest(cart), expected_amount: quote!.amount }, orderKey())
      navigate(`/orders/${order.id}`)
      clearCart()
    } catch (e) {
      const { code, details } = e instanceof ApiError ? e : { code: '', details: {} as Record<string, unknown> }
      if (code === 'price_changed') {
        setError(t.cart.priceChanged(money(Number(details.amount))))
      } else if (code === 'promo_code_rejected') {
        setError(t.promo.reason[String(details.reason)] ?? errorText(e))
      } else if (code === 'out_of_stock') {
        setError(shortageText({ product_id: Number(details.product_id), available: Number(details.available) }))
      } else {
        setError(errorText(e))
      }
      if (['price_changed', 'promo_code_rejected', 'out_of_stock'].includes(code)) {
        resetOrderKey() // заказ не создан, следующая попытка уже с другими данными
        reload()
      }
      setBusy(false)
    }
  }

  return (
    <section className="medium">
      <h1>{t.cart.title}</h1>
      <ul className="lines" aria-busy={!fresh}>
        {quote.items.filter(({ product }) => cart.items[product.id]).map(({ product }) => {
          const quantity = cart.items[product.id]! // показываем сразу, расчёт догонит
          return (
            <li key={product.id} data-testid="cart-line" data-product-id={product.id}>
              <img src={product.image_url} alt="" width="60" height="72" />
              <strong className="line-name">{product.name}</strong>
              <Quantity product={product} value={quantity} onRemove={() => removeWithUndo(product.name, () => setQuantity(product.id, 0))} />
              <span className="line-sum" data-testid="line-sum">{money(product.price * quantity)}</span>
              <button
                type="button" className="link" aria-label={t.cart.removeNamed(product.name)} data-testid="remove"
                onClick={() => removeWithUndo(product.name, () => setQuantity(product.id, 0))}
              >{t.cart.remove}</button>
            </li>
          )
        })}
        {quote.gift_boxes.length === cart.boxes.length && quote.gift_boxes.map((box, i) => (
          <li key={i} data-testid="cart-box">
            <div className="line-name">
              <strong>{t.gift.name(box.size)}</strong>
              <p className="muted">{box.products.map((p) => p.name.replace('FatCoconut ', '')).join(', ')}</p>
              {box.message && <p className="card-text" data-testid="box-message">«{box.message}»</p>}
            </div>
            <span className="line-sum">{money(box.products.reduce((sum, p) => sum + p.price, box.price))}</span>
            <Link to={`/gift/${i}`} data-testid="edit-box">{t.cart.edit}</Link>
            <button
              type="button" className="link" aria-label={t.cart.removeNamed(t.gift.name(box.size))} data-testid="remove-box"
              onClick={() => removeWithUndo(t.gift.name(box.size), () => setBoxes(cart.boxes.filter((_, n) => n !== i)))}
            >{t.cart.remove}</button>
          </li>
        ))}
      </ul>
      {quote.shortages.map((s) => <p key={s.product_id} className="error" data-testid="line-shortage">{shortageText(s)}</p>)}
      <PromoForm quote={quote} code={cart.promo} fresh={fresh} />
      <dl className="sums">
        {quote.discount_amount > 0 && (
          <>
            <div><dt>{t.cart.subtotal}</dt><dd data-testid="cart-subtotal">{money(quote.subtotal)}</dd></div>
            <div className="discount"><dt>{t.cart.discount}</dt><dd data-testid="cart-discount">−{money(quote.discount_amount)}</dd></div>
          </>
        )}
        <div className="total"><dt>{t.common.total}</dt><dd><strong data-testid="cart-total">{money(quote.amount)}</strong></dd></div>
      </dl>
      {(error || quoteError) && <p className="error" role="alert" data-testid="cart-error">{error || quoteError}</p>}
      <button
        type="button" onClick={checkout} data-testid="checkout"
        disabled={busy || loading || !fresh || quote.shortages.length > 0 || quote.amount === 0 || quote.promo?.applied === false}
      >
        {busy ? t.cart.busy : user ? t.cart.checkout : t.cart.checkoutLogin}
      </button>
    </section>
  )
}

function PromoForm({ quote, code, fresh }: { quote: Quote; code: string; fresh: boolean }) {
  const { t, money } = useI18n()
  const promo = code && quote.promo?.code === code ? quote.promo : null

  function apply(event: FormEvent<HTMLFormElement>) {
    event.preventDefault()
    setPromo(String(new FormData(event.currentTarget).get('promo')).trim().toUpperCase())
  }

  if (promo?.applied) {
    return (
      <p className="promo-applied" data-testid="promo-applied">
        {t.promo.applied(promo.code)} <button type="button" className="link" onClick={() => setPromo('')} data-testid="promo-remove">{t.cart.remove}</button>
      </p>
    )
  }
  return (
    <form className="promo" onSubmit={apply} data-testid="promo-form">
      <label htmlFor="promo">{t.promo.label}</label>
      <div className="promo-row">
        <input id="promo" name="promo" defaultValue={code} maxLength={30} autoComplete="off" autoCapitalize="characters" aria-describedby="promo-error" data-testid="promo-input" />
        <button type="submit" className="secondary" disabled={!fresh} data-testid="promo-submit">{t.promo.apply}</button>
        {code && <button type="button" className="link" onClick={() => setPromo('')} data-testid="promo-remove">{t.promo.without}</button>}
      </div>
      <p className="error" id="promo-error" role="status" data-testid="promo-error">
        {promo && (promo.reason === 'min_amount' ? t.promo.minAmount(money(promo.min_amount!)) : t.promo.reason[promo.reason!])}
      </p>
    </form>
  )
}

const toRequest = ({ items, boxes, promo }: Cart): CartRequest => ({
  items: Object.entries(items).map(([id, quantity]) => ({ product_id: Number(id), quantity })),
  gift_boxes: boxes,
  promo_code: promo,
})

// useQuote считает корзину на сервере при каждом изменении. fresh говорит, что расчёт относится к текущей корзине.
function useQuote(cart: Cart) {
  const { errorText } = useI18n()
  const [result, setResult] = useState<{ quote: Quote; cart: Cart } | null>(null)
  const [error, setError] = useState('')
  const [attempt, setAttempt] = useState(0)

  useEffect(() => {
    if (bottleCount(cart) === 0) return
    const stop = new AbortController()
    quoteCart(toRequest(cart), stop.signal).then(
      (quote) => { setResult({ quote, cart }); setError('') },
      (e: unknown) => { if (!stop.signal.aborted) setError(errorText(e)) },
    )
    return () => stop.abort()
  }, [cart, attempt, errorText])

  const reload = useCallback(() => setAttempt((n) => n + 1), [])
  return { quote: result?.quote ?? null, fresh: result?.cart === cart, error, reload }
}
