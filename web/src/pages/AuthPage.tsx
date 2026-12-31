import { useState, type FormEvent } from 'react'
import { Link, Navigate, useNavigate, useSearchParams } from 'react-router'
import { login, register } from '../api'
import { useI18n } from '../i18n'
import { useSession } from '../session'

export function AuthPage({ mode }: { mode: 'login' | 'register' }) {
  const { t, errorText } = useI18n()
  const { user, setUser } = useSession()
  const navigate = useNavigate()
  const [params] = useSearchParams()
  const [error, setError] = useState('')
  const [busy, setBusy] = useState(false)
  const next = safePath(params.get('next'))
  const isLogin = mode === 'login'

  if (user) return <Navigate to={next} replace />

  async function submit(event: FormEvent<HTMLFormElement>) {
    event.preventDefault()
    const form = new FormData(event.currentTarget)
    const email = String(form.get('email')).trim()
    const password = String(form.get('password'))
    setBusy(true)
    setError('')
    try {
      const signedIn = await (isLogin ? login : register)(email, password)
      navigate(next, { replace: true })
      setUser(signedIn)
    } catch (e) {
      setError(errorText(e))
      setBusy(false)
    }
  }

  const query = params.size > 0 ? `?${params}` : ''
  return (
    <section className="narrow">
      <h1>{isLogin ? t.auth.login : t.auth.register}</h1>
      <form onSubmit={submit} data-testid={`${mode}-form`}>
        <label htmlFor="email">{t.auth.email}</label>
        <input id="email" name="email" type="email" autoComplete="email" required data-testid="email" />
        <label htmlFor="password">{t.auth.password}</label>
        <input
          id="password" name="password" type="password" required data-testid="password"
          minLength={isLogin ? undefined : 8}
          autoComplete={isLogin ? 'current-password' : 'new-password'}
          aria-describedby={isLogin ? undefined : 'password-hint'}
        />
        {!isLogin && <p className="hint" id="password-hint">{t.auth.passwordHint}</p>}
        {error && <p className="error" role="alert" data-testid="form-error">{error}</p>}
        <button type="submit" disabled={busy} data-testid="submit">{isLogin ? t.auth.signIn : t.auth.signUp}</button>
      </form>
      {isLogin && <p className="muted"><Link to="/forgot-password" data-testid="forgot-password">{t.password.forgot}</Link></p>}
      <p className="muted">
        {isLogin ? t.auth.noAccount : t.auth.haveAccount}{' '}
        <Link to={(isLogin ? '/register' : '/login') + query} data-testid="switch-mode">
          {isLogin ? t.auth.toRegister : t.auth.toLogin}
        </Link>
      </p>
    </section>
  )
}

// Возвращаем только на страницу этого магазина: ссылка с чужим адресом в next не сработает.
function safePath(next: string | null): string {
  return next && /^\/(?![/\\])/.test(next) ? next : '/'
}
