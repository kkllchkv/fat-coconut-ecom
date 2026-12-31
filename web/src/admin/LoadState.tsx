import { a } from './texts'

// LoadState показывает ошибку загрузки или то, что данные ещё едут.
export function LoadState({ error, onRetry }: { error: string; onRetry: () => void }) {
  if (!error) return <p className="muted" role="status">{a.loading}</p>
  return (
    <div className="error" role="alert" data-testid="admin-error">
      {error} <button type="button" className="link" onClick={onRetry}>{a.retry}</button>
    </div>
  )
}
