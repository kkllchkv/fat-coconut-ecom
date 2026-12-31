import { setQuantity, useCart } from '../cart'
import { useI18n } from '../i18n'
import { Quantity } from '../Quantity'
import { useProducts } from '../useProducts'

export function CatalogPage() {
  const { t, money } = useI18n()
  const { products, error, reload } = useProducts()
  const cart = useCart()

  return (
    <>
      <h1 className="hero">{t.catalog.title} <span>{t.catalog.subtitle}</span></h1>
      {error && (
        <div className="error" role="alert" data-testid="catalog-error">
          {error} <button type="button" className="link" onClick={reload}>{t.common.retry}</button>
        </div>
      )}
      {!products && !error && <p className="muted" role="status">{t.catalog.loading}</p>}
      <ul className="catalog" data-testid="catalog">
        {products?.map((p) => {
          const inCart = cart[p.id] ?? 0
          return (
            <li key={p.id} className="product" data-testid="product" data-product-id={p.id}>
              <img src={p.image_url} alt="" width="200" height="240" />
              <h2 data-testid="product-name">{p.name}</h2>
              <p>{p.description}</p>
              <p className="muted" data-testid="product-stock">
                {t.catalog.volume(p.volume_ml)}
                {p.available === 0 ? `, ${t.catalog.soldOut}` : p.available <= 10 ? `, ${t.catalog.left(p.available)}` : ''}
              </p>
              <div className="buy">
                <strong data-testid="product-price">{money(p.price)}</strong>
                {inCart > 0 ? (
                  <Quantity product={p} value={inCart} />
                ) : (
                  <button type="button" disabled={p.available === 0} onClick={() => setQuantity(p.id, 1)} aria-label={t.catalog.addNamed(p.name)} data-testid="add-to-cart">
                    {t.catalog.add}
                  </button>
                )}
              </div>
            </li>
          )
        })}
      </ul>
    </>
  )
}
