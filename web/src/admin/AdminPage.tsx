import { NavLink, Route, Routes } from 'react-router'
import { Deliveries } from './Deliveries'
import { Letters } from './Letters'
import { OrderDetails } from './OrderDetails'
import { OrdersTable } from './OrdersTable'
import { ProductsTable } from './ProductsTable'
import { PromoCodes } from './PromoCodes'
import { Reconciliations } from './Reconciliations'
import { StuckPayments } from './StuckPayments'
import { a } from './texts'

const TABS = [
  { path: '', name: 'orders' }, { path: 'stuck', name: 'stuck' }, { path: 'products', name: 'products' },
  { path: 'deliveries', name: 'deliveries' },
  { path: 'promos', name: 'promos' }, { path: 'reconciliation', name: 'reconciliation' },
  { path: 'letters', name: 'letters' },
] as const

export default function AdminPage() {
  return (
    <section className="admin" lang="en">
      <nav className="tabs" aria-label={a.title}>
        {TABS.map((tab) => (
          <NavLink key={tab.path} to={`/admin${tab.path && `/${tab.path}`}`} end data-testid={`admin-${tab.name}`}>{a[tab.name]}</NavLink>
        ))}
      </nav>
      <Routes>
        <Route index element={<OrdersTable />} />
        <Route path="orders/:id" element={<OrderDetails />} />
        <Route path="stuck" element={<StuckPayments />} />
        <Route path="products" element={<ProductsTable />} />
        <Route path="promos" element={<PromoCodes />} />
        <Route path="reconciliation" element={<Reconciliations />} />
        <Route path="deliveries" element={<Deliveries />} />
        <Route path="letters" element={<Letters />} />
      </Routes>
    </section>
  )
}
