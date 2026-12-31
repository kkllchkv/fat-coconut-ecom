import type { Product } from '../api'
import { useI18n } from '../i18n'

// Rating показывает среднюю оценку, а пока отзывов нет, не показывает ничего.
export function Rating({ product }: { product: Product }) {
  const { t, number } = useI18n()
  if (product.rating === null) return null
  return (
    <p className="rating" data-testid="rating">
      <span aria-hidden="true">★ {number(product.rating)}</span>
      <span className="hidden">{t.review.average(number(product.rating))}</span>{' '}
      <span className="muted">{t.review.count(product.reviews_count)}</span>
    </p>
  )
}

export function Stars({ value }: { value: number }) {
  const { t } = useI18n()
  return <span className="stars" role="img" aria-label={t.review.stars(value)}>{'★'.repeat(value)}<span>{'★'.repeat(5 - value)}</span></span>
}
