import { useState, type FormEvent } from 'react'
import { Link, useLocation, useNavigate } from 'react-router'
import { ApiError, confirmPasswordReset, requestPasswordReset } from '../api'
import { useI18n } from '../i18n'
import { toast } from '../ui/toasts'

// Первый шаг: попросить письмо со ссылкой.
export function ForgotPasswordPage() {
  const { t, errorText } = useI18n()
  const [sentTo, setSentTo] = useState('')
  const [error, setError] = useState('')
  const [busy, setBusy] = useState(false)

  async function submit(event: FormEvent<HTMLFormElement>) {
    event.preventDefault()
    const email = String(new FormData(event.currentTarget).get('email')).trim()
    setBusy(true)
    setError('')
    try {
      await requestPasswordReset(email)
      setSentTo(email)
    } catch (e) {
      setError(errorText(e))
    }
    setBusy(false)
  }

  return (
    <section className="narrow">
      <h1>{t.password.forgot}</h1>
      {sentTo ? <p role="status" data-testid="reset-sent">{t.password.sent(sentTo)}</p> : (
        <form onSubmit={submit} data-testid="forgot-form">
          <label htmlFor="email">{t.auth.email}</label>
          <input id="email" name="email" type="email" autoComplete="email" required data-testid="email" />
          {error && <p className="error" role="alert" data-testid="form-error">{error}</p>}
          <button type="submit" disabled={busy} data-testid="submit">{t.password.send}</button>
        </form>
      )}
      <p className="muted"><Link to="/login" data-testid="back-to-login">{t.password.back}</Link></p>
    </section>
  )
}

// Второй шаг: сюда ведёт ссылка из письма. Токен стоит после #, поэтому на сервер со страницей не уходит.
export function ResetPasswordPage() {
  const { t, errorText } = useI18n()
  const navigate = useNavigate()
  const token = new URLSearchParams(useLocation().hash.slice(1)).get('token')
  const [expired, setExpired] = useState(!token)
  const [error, setError] = useState('')
  const [busy, setBusy] = useState(false)

  async function submit(event: FormEvent<HTMLFormElement>) {
    event.preventDefault()
    const password = String(new FormData(event.currentTarget).get('password'))
    setBusy(true)
    setError('')
    try {
      await confirmPasswordReset(token!, password)
      toast(t.password.changed)
      navigate('/login', { replace: true })
    } catch (e) {
      if (e instanceof ApiError && e.status === 410) setExpired(true)
      else setError(errorText(e))
      setBusy(false)
    }
  }

  return (
    <section className="narrow">
      <h1>{t.password.reset}</h1>
      {expired ? (
        <>
          <p role="alert" data-testid="reset-expired">{t.password.expired}</p>
          <Link to="/forgot-password" className="button" data-testid="reset-again">{t.password.again}</Link>
        </>
      ) : (
        <form onSubmit={submit} data-testid="reset-form">
          <label htmlFor="password">{t.password.new}</label>
          <input
            id="password" name="password" type="password" required minLength={8} autoComplete="new-password"
            aria-describedby="password-hint" data-testid="password"
          />
          <p className="hint" id="password-hint">{t.auth.passwordHint}</p>
          {error && <p className="error" role="alert" data-testid="form-error">{error}</p>}
          <button type="submit" disabled={busy} data-testid="submit">{t.password.save}</button>
        </form>
      )}
    </section>
  )
}
