import { useEffect, useState, type FormEvent } from 'react'
import { createReview } from '../api'
import { useI18n } from '../i18n'

const MAX_PHOTO = 5 * 1024 * 1024
const PHOTO_TYPES = ['image/jpeg', 'image/png', 'image/webp']

export function ReviewForm({ productId, onSaved }: { productId: number; onSaved: () => void }) {
  const { t, errorText } = useI18n()
  const [photo, setPhoto] = useState<File | null>(null)
  const [error, setError] = useState('')
  const [busy, setBusy] = useState(false)
  const preview = usePreview(photo)

  // Проверяем сразу, чтобы не отправлять лишние мегабайты. Последнее слово всё равно за сервером.
  function choose(file: File | undefined) {
    setPhoto(null)
    setError('')
    if (!file) return
    if (!PHOTO_TYPES.includes(file.type)) setError(t.errors.byCode.photo_not_supported!)
    else if (file.size > MAX_PHOTO) setError(t.errors.byCode.photo_too_large!)
    else setPhoto(file)
  }

  async function submit(event: FormEvent<HTMLFormElement>) {
    event.preventDefault()
    const form = new FormData(event.currentTarget)
    if (!form.has('rating')) return setError(t.review.chooseRating)
    form.delete('photo')
    if (photo) form.set('photo', photo)
    setBusy(true)
    setError('')
    try {
      await createReview(productId, form)
      onSaved()
    } catch (e) {
      setError(errorText(e))
      setBusy(false)
    }
  }

  return (
    <form onSubmit={submit} className="review-form" data-testid="review-form">
      <fieldset className="star-input">
        <legend>{t.review.rating}</legend>
        <div>
          {[5, 4, 3, 2, 1].map((n) => ( // справа налево: так CSS может закрасить все звёзды до выбранной
            <label key={n}><input type="radio" name="rating" value={n} aria-label={t.review.stars(n)} data-testid={`rating-${n}`} />★</label>
          ))}
        </div>
      </fieldset>
      <label htmlFor="review-text">{t.review.text}</label>
      <textarea id="review-text" name="text" rows={3} maxLength={1000} data-testid="review-text" />
      <div className="dropzone">
        {preview ? <img src={preview} alt={t.review.photoAlt} data-testid="photo-preview" /> : <span>{t.review.photo}</span>}
        <input
          type="file" name="photo" accept={PHOTO_TYPES.join()} aria-label={t.review.photo} data-testid="review-file"
          onChange={(e) => { choose(e.target.files?.[0]); e.target.value = '' }}
        />
      </div>
      {photo && <button type="button" className="link" onClick={() => setPhoto(null)} data-testid="photo-remove">{t.review.photoRemove}</button>}
      {error && <p className="error" role="alert" data-testid="review-error">{error}</p>}
      <button type="submit" disabled={busy} data-testid="review-submit">{busy ? t.review.sending : t.review.send}</button>
    </form>
  )
}

function usePreview(file: File | null) {
  const [url, setUrl] = useState('')
  useEffect(() => {
    if (!file) return
    const created = URL.createObjectURL(file)
    setUrl(created)
    return () => {
      URL.revokeObjectURL(created)
      setUrl('')
    }
  }, [file])
  return url
}
