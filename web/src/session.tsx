import { createContext, useContext, useEffect, useState, type ReactNode } from 'react'
import { restoreSession, whenSessionLost, type User } from './api'

type Session = {
  user: User | null
  loading: boolean // ещё не знаем, вошёл ли покупатель
  setUser: (user: User | null) => void
}

const SessionContext = createContext<Session | null>(null)

export function SessionProvider({ children }: { children: ReactNode }) {
  const [user, setUser] = useState<User | null>(null)
  const [loading, setLoading] = useState(true)

  useEffect(() => {
    whenSessionLost(() => setUser(null))
    restoreSession()
      .then(setUser)
      .catch(() => setUser(null))
      .finally(() => setLoading(false))
  }, [])

  return <SessionContext value={{ user, loading, setUser }}>{children}</SessionContext>
}

export function useSession(): Session {
  const session = useContext(SessionContext)
  if (!session) throw new Error('useSession вызван вне SessionProvider')
  return session
}
