import { createContext, useContext, useEffect, useState, type ReactNode } from 'react'
import { restoreSession, saveLanguage, whenSessionLost, type User } from './api'
import { adoptLanguage, hasChosenLanguage, useLanguage } from './language'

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

  // Письма приходят на языке аккаунта, поэтому он должен совпадать с языком сайта.
  // Главнее то, что покупатель выбрал в этом браузере, а без выбора берём язык аккаунта.
  const language = useLanguage()
  useEffect(() => {
    if (!user || user.language === language) return
    if (!hasChosenLanguage()) {
      adoptLanguage(user.language)
      return
    }
    saveLanguage(language).then(
      (saved) => setUser((now) => (now?.id === saved.id ? saved : now)),
      () => {}, // попробуем при следующем входе
    )
  }, [user, language])

  return <SessionContext value={{ user, loading, setUser }}>{children}</SessionContext>
}

export function useSession(): Session {
  const session = useContext(SessionContext)
  if (!session) throw new Error('useSession вызван вне SessionProvider')
  return session
}
