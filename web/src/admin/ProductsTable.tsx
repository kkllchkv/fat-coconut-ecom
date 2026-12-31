import { useState, type KeyboardEvent } from 'react'
import { ApiError } from '../api'
import { toast } from '../ui/toasts'
import { errorText, listProducts, toKopecks, toRubles, updateProduct, type AdminProduct } from './api'
import { money } from './format'
import { LoadState } from './LoadState'
import { a } from './texts'
import { useLoad } from './useLoad'

export function ProductsTable() {
  const { data, setData, errorText: loadError, reload } = useLoad(listProducts, [])
  if (!data || loadError) return <LoadState error={loadError} onRetry={reload} />
  const replace = (next: AdminProduct) => setData({ items: data.items.map((p) => (p.id === next.id ? next : p)) })
  return (
    <div className="table">
      <table data-testid="products-table">
        <thead><tr><th>{a.product.name}</th><th>{a.product.price}</th><th>{a.product.stock}</th><th /></tr></thead>
        <tbody>{data.items.map((p) => <ProductRow key={p.id} product={p} onChange={replace} />)}</tbody>
      </table>
    </div>
  )
}

function ProductRow({ product, onChange }: { product: AdminProduct; onChange: (p: AdminProduct) => void }) {
  const [draft, setDraft] = useState<{ price: string; stock: string } | null>(null)
  const [error, setError] = useState('')
  const [busy, setBusy] = useState(false)

  function close() {
    setDraft(null)
    setError('')
  }

  async function save() {
    const price = toKopecks(draft!.price)
    const stock = /^\d{1,7}$/.test(draft!.stock.trim()) ? Number(draft!.stock) : null
    if (price === null || price < 100) return setError(a.product.badPrice)
    if (stock === null) return setError(a.product.badStock)
    const change = stock - product.available // отправляем разницу, чтобы не затереть продажи
    if (price === product.price && change === 0) return close()
    setBusy(true)
    try {
      onChange(await updateProduct(product.id, { version: product.version, price, stock_change: change }))
      toast(a.product.saved(product.name))
      close()
    } catch (e) {
      if (e instanceof ApiError && e.code === 'product_changed') {
        const current = e.details.product as AdminProduct
        onChange(current) // следующая попытка пойдёт уже с новой версией
        // Поле, которое не трогали, берёт новое значение, иначе повтор отменил бы чужую правку.
        setDraft({
          price: price === product.price ? toRubles(current.price) : draft!.price,
          stock: change === 0 ? String(current.available) : draft!.stock,
        })
        setError(a.product.conflict(money(current.price), current.available))
      } else {
        setError(errorText(e))
      }
    }
    setBusy(false)
  }

  function onKeyDown(event: KeyboardEvent) {
    if (event.key === 'Enter' && !busy) void save()
    if (event.key === 'Escape') close()
  }

  return (
    <>
      <tr data-testid="product-row" data-product-id={product.id} data-version={product.version}>
        <td>{product.name}</td>
        {draft ? (
          <>
            <td><input autoFocus inputMode="decimal" aria-label={a.product.price} value={draft.price} onChange={(e) => setDraft({ ...draft, price: e.target.value })} onKeyDown={onKeyDown} data-testid="edit-price" /></td>
            <td><input inputMode="numeric" aria-label={a.product.stock} value={draft.stock} onChange={(e) => setDraft({ ...draft, stock: e.target.value })} onKeyDown={onKeyDown} data-testid="edit-stock" /></td>
            <td>
              <div className="actions">
                <button type="button" disabled={busy} onClick={save} data-testid="save-product">{a.save}</button>
                <button type="button" className="secondary" onClick={close} data-testid="discard-product">{a.discard}</button>
              </div>
            </td>
          </>
        ) : (
          <>
            <td data-testid="price">{toRubles(product.price)}</td>
            <td data-testid="stock">{product.available}</td>
            <td><button type="button" className="secondary" onClick={() => setDraft({ price: toRubles(product.price), stock: String(product.available) })} data-testid="edit-product">{a.edit}</button></td>
          </>
        )}
      </tr>
      {error && <tr><td colSpan={4}><p className="error" role="alert" data-testid="product-row-error">{error}</p></td></tr>}
    </>
  )
}
