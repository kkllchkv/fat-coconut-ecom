import { lazy, Suspense, useEffect, type ReactNode } from 'react'
import { Link, Navigate, NavLink, Route, Routes, useLocation, useNavigate } from 'react-router'
import { logout } from './api'
import { bottleCount, clearCart, useCart } from './cart'
import { useI18n } from './i18n'
import { chooseLanguage, useLanguage, type Language } from './language'
import { AuthPage } from './pages/AuthPage'
import { CartPage } from './pages/CartPage'
import { CatalogPage } from './pages/CatalogPage'
import { GiftPage } from './pages/GiftPage'
import { OrderPage } from './pages/OrderPage'
import { OrdersPage } from './pages/OrdersPage'
import { ForgotPasswordPage, ResetPasswordPage } from './pages/PasswordPages'
import { useSession } from './session'
import { Toasts } from './ui/toasts'

// Покупателям код админки не нужен, браузер загрузит его только администратору.
const AdminPage = lazy(() => import('./admin/AdminPage'))

export function App() {
  const { pathname } = useLocation()
  useEffect(() => {
    window.scrollTo(0, 0)
  }, [pathname])

  return (
    <>
      <Header />
      <main>
        <Routes>
          <Route path="/" element={<CatalogPage />} />
          <Route path="/gift" element={<GiftPage key="new" />} />
          <Route path="/gift/:index" element={<GiftPage key="edit" />} />
          <Route path="/cart" element={<CartPage />} />
          <Route path="/login" element={<AuthPage key="login" mode="login" />} />
          <Route path="/register" element={<AuthPage key="register" mode="register" />} />
          <Route path="/forgot-password" element={<ForgotPasswordPage />} />
          <Route path="/reset-password" element={<ResetPasswordPage />} />
          <Route path="/orders" element={<Private><OrdersPage /></Private>} />
          <Route path="/orders/:id" element={<Private><OrderPage /></Private>} />
          <Route path="/admin/*" element={<Admin />} />
          <Route path="*" element={<NotFound />} />
        </Routes>
      </main>
      <Toasts />
    </>
  )
}

function Admin() {
  const { t } = useI18n()
  const { user } = useSession()
  return (
    <Private>
      {user?.role === 'admin'
        ? <Suspense fallback={<p className="muted" role="status">{t.common.loading}</p>}><AdminPage /></Suspense>
        : <NotFound />}
    </Private>
  )
}

function LanguageSwitch() {
  const { t } = useI18n()
  return (
    <select className="language" value={useLanguage()} aria-label={t.nav.language} onChange={(e) => chooseLanguage(e.target.value as Language)} data-testid="language">
      <option value="en" lang="en">English</option>
      <option value="vi" lang="vi">Tiếng Việt</option>
    </select>
  )
}

function Header() {
  const { t } = useI18n()
  const { user, loading, setUser } = useSession()
  const navigate = useNavigate()
  const count = bottleCount(useCart())

  async function leave() {
    // Даже если связи нет, на этом экране покупатель выходит.
    await logout().catch(() => {})
    clearCart()
    navigate('/')
    setUser(null)
  }

  return (
    <header>
      <Link to="/" className="logo" data-testid="nav-home">FatCoconut</Link>
      <nav aria-label={t.nav.menu}>
        {user?.role === 'admin' && <NavLink to="/admin" data-testid="nav-admin">{t.nav.admin}</NavLink>}
        {user && <NavLink to="/orders" data-testid="nav-orders">{t.nav.orders}</NavLink>}
        <NavLink to="/gift" data-testid="nav-gift">{t.nav.gift}</NavLink>
        <NavLink to="/cart" data-testid="nav-cart">
          {t.nav.cart}{count > 0 && <span className="badge" data-testid="cart-count">{count}</span>}
        </NavLink>
        {!loading && !user && <NavLink to="/login" data-testid="nav-login">{t.nav.login}</NavLink>}
        {user && (
          <button type="button" className="link" onClick={leave} title={user.email} data-testid="logout">{t.nav.logout}</button>
        )}
      </nav>
      <LanguageSwitch />
    </header>
  )
}

// Private показывает страницу только после входа и запоминает, куда вернуться.
function Private({ children }: { children: ReactNode }) {
  const { t } = useI18n()
  const { user, loading } = useSession()
  const { pathname } = useLocation()
  if (loading) return <p className="muted" role="status">{t.common.loading}</p>
  if (!user) return <Navigate to={`/login?next=${encodeURIComponent(pathname)}`} replace />
  return children
}

function NotFound() {
  const { t } = useI18n()
  return (
    <section className="empty" data-testid="not-found">
      <h1>{t.common.notFound}</h1>
      <Link to="/" className="button">{t.common.openCatalog}</Link>
    </section>
  )
}
