import { useCallback } from 'react'
import { Link } from 'react-router'
import { PriceSlider } from '../catalog/PriceSlider'
import { ProductCard } from '../catalog/ProductCard'
import { ProductDialog } from '../catalog/ProductDialog'
import { SearchBox } from '../catalog/SearchBox'
import { KINDS, SORTS, useFilters } from '../catalog/useFilters'
import { useI18n } from '../i18n'
import { useProducts } from '../useProducts'

export function CatalogPage() {
  const { t } = useI18n()
  const { filters, query, set, reset, active, productId } = useFilters()
  const { page, products, error, loading, reload } = useProducts(query)
  const bounds = page?.price_range

  const search = useCallback((q: string) => set({ q }), [set])
  const setPrice = useCallback(({ min, max }: { min: number | null; max: number | null }) => {
    set({ min_price: min?.toString() ?? null, max_price: max?.toString() ?? null })
  }, [set])
  const open = (id: number) => set({ product: String(id) }, false)

  return (
    <>
      <h1 className="hero">{t.catalog.title} <span>{t.catalog.subtitle}</span></h1>
      <section className="filters" aria-label={t.filters.title}>
        <SearchBox value={filters.q} onSearch={search} onPick={(p) => open(p.id)} />
        <fieldset className="chips">
          <legend>{t.filters.kind}</legend>
          {KINDS.map((kind) => (
            <label key={kind} className="chip">
              <input
                type="checkbox" checked={filters.kinds.includes(kind)} data-testid={`kind-${kind}`}
                onChange={(e) => set({ kind: e.target.checked ? [...filters.kinds, kind] : filters.kinds.filter((k) => k !== kind) })}
              />{t.kind[kind]}
            </label>
          ))}
          <label className="chip">
            <input type="checkbox" checked={filters.inStock} onChange={(e) => set({ in_stock: e.target.checked ? 'true' : null })} data-testid="in-stock" />
            {t.filters.inStock}
          </label>
        </fieldset>
        {bounds && (
          <PriceSlider bounds={bounds} value={{ min: filters.min, max: filters.max }} onChange={setPrice} />
        )}
        <label className="sort">{t.filters.sort}
          <select value={filters.sort} onChange={(e) => set({ sort: e.target.value })} data-testid="sort">
            {SORTS.map((s) => <option key={s} value={s}>{t.sort[s]}</option>)}
          </select>
        </label>
      </section>
      <div className="found">
        <p role="status" data-testid="found">{page ? t.filters.found(page.total) : !error && t.catalog.loading}</p>
        {active && <button type="button" className="link" onClick={reset} data-testid="reset-filters">{t.filters.reset}</button>}
        <Link to="/gift" data-testid="gift-link">{t.gift.link}</Link>
      </div>
      {error && (
        <div className="error" role="alert" data-testid="catalog-error">
          {error} <button type="button" className="link" onClick={reload}>{t.common.retry}</button>
        </div>
      )}
      <ul className="catalog" aria-busy={loading} data-testid="catalog">
        {products?.map((p) => <ProductCard key={p.id} product={p} onOpen={() => open(p.id)} />)}
      </ul>
      {productId && (
        <ProductDialog key={productId} id={productId} known={products?.find((p) => String(p.id) === productId)} onClose={() => set({ product: null })} onReview={reload} />
      )}
    </>
  )
}
