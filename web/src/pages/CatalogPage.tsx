import { setQuantity, useCart } from '../cart'
import { money } from '../format'
import { Quantity } from '../Quantity'
import { useProducts } from '../useProducts'

export function CatalogPage() {
  const { products, error, reload } = useProducts()
  const cart = useCart()

  return (
    <>
      <h1 className="hero">Толстый кокос. <span>Тонкий вкус.</span></h1>
      {error && (
        <div className="error" role="alert" data-testid="catalog-error">
          {error} <button type="button" className="link" onClick={reload}>Повторить</button>
        </div>
      )}
      {!products && !error && <p className="muted" role="status">Загружаем напитки…</p>}
      <ul className="catalog" data-testid="catalog">
        {products?.map((p) => {
          const inCart = cart[p.id] ?? 0
          return (
            <li key={p.id} className="product" data-testid="product" data-product-id={p.id}>
              <img src={p.image_url} alt="" width="200" height="240" />
              <h2 data-testid="product-name">{p.name}</h2>
              <p>{p.description}</p>
              <p className="muted" data-testid="product-stock">
                {p.volume_ml} мл{p.available === 0 ? ', закончился' : p.available <= 10 ? `, осталось ${p.available}` : ''}
              </p>
              <div className="buy">
                <strong data-testid="product-price">{money(p.price)}</strong>
                {inCart > 0 ? (
                  <Quantity product={p} value={inCart} />
                ) : (
                  <button type="button" disabled={p.available === 0} onClick={() => setQuantity(p.id, 1)} aria-label={`В корзину: ${p.name}`} data-testid="add-to-cart">
                    В корзину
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
