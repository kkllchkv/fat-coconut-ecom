import { useCallback, useEffect, useState } from 'react'
import { deleteReview, getMyReview, getReviews, type MyReview, type Page, type Review } from '../api'
import { useI18n } from '../i18n'
import { useSession } from '../session'
import { toast } from '../ui/toasts'
import { Stars } from './Rating'
import { ReviewForm } from './ReviewForm'

// Reviews показывает отзывы о товаре. Форма видна тому, кто товар купил и ещё не писал о нём.
export function Reviews({ productId, onChange }: { productId: number; onChange: () => void }) {
  const { t, day, errorText } = useI18n()
  const { user, loading } = useSession()
  const [page, setPage] = useState<Page<Review> | null>(null)
  const [mine, setMine] = useState<MyReview | null>(null)
  const [error, setError] = useState('')

  const load = useCallback(async () => {
    try {
      const [reviews, my] = await Promise.all([getReviews(productId, 0), user && getMyReview(productId)])
      setPage(reviews)
      setMine(my)
      setError('')
    } catch (e) {
      setError(errorText(e))
    }
  }, [productId, user, errorText])

  useEffect(() => {
    if (!loading) void load()
  }, [load, loading])

  async function more() {
    try {
      const next = await getReviews(productId, page!.items.length)
      const known = new Set(page!.items.map((r) => r.id)) // пока читали, мог появиться новый отзыв и сдвинуть страницы
      setPage({ total: next.total, items: [...page!.items, ...next.items.filter((r) => !known.has(r.id))] })
    } catch (e) {
      toast(errorText(e), { kind: 'error' })
    }
  }

  async function remove(review: Review) {
    try {
      await deleteReview(review.id)
      toast(t.review.removed)
    } catch (e) {
      toast(errorText(e), { kind: 'error' })
    }
    changed()
  }

  function changed() {
    void load()
    onChange()
  }

  return (
    <section className="reviews" data-testid="reviews">
      <h3>{t.review.title}</h3>
      {error && <p className="error" role="alert">{error} <button type="button" className="link" onClick={() => void load()}>{t.common.retry}</button></p>}
      {mine?.can_review && <ReviewForm productId={productId} onSaved={() => { toast(t.review.saved); changed() }} />}
      {page?.total === 0 && <p className="muted" data-testid="reviews-empty">{t.review.empty}</p>}
      <ul>
        {page?.items.map((r) => (
          <li key={r.id} data-testid="review" data-review-id={r.id}>
            <p><Stars value={r.rating} /> <span className="muted">{day(r.created_at)}</span></p>
            {r.text && <p className="review-text">{r.text}</p>}
            {r.photo_url && (
              <a href={r.photo_url} target="_blank" rel="noreferrer" data-testid="review-photo">
                <img src={r.photo_url} alt={t.review.photoAlt} loading="lazy" />
              </a>
            )}
            {(mine?.review?.id === r.id || user?.role === 'admin') && (
              <button type="button" className="link danger" onClick={() => remove(r)} data-testid="review-delete">{t.review.remove}</button>
            )}
          </li>
        ))}
      </ul>
      {page && page.items.length < page.total && <button type="button" className="secondary" onClick={more} data-testid="reviews-more">{t.orders.more}</button>}
    </section>
  )
}

