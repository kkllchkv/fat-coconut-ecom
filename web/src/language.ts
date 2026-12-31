import { useSyncExternalStore } from 'react'

export type Language = 'en' | 'vi'

const KEY = 'fatcoconut-language'
const listeners = new Set<() => void>()
let chosen = read() // то, что покупатель выбрал сам
let current = chosen ?? preferred()
document.documentElement.lang = current

// Выбор в одной вкладке меняет язык и в остальных.
window.addEventListener('storage', (event) => {
  if (event.key !== KEY) return
  chosen = read()
  if (chosen) apply(chosen)
})

function read(): Language | null {
  try {
    const saved = localStorage.getItem(KEY)
    return saved === 'en' || saved === 'vi' ? saved : null
  } catch {
    return null // хранилище закрыто настройками браузера
  }
}

// Первый из языков браузера, который мы знаем. Если такого нет, английский.
function preferred(): Language {
  const known = navigator.languages.map((l) => l.slice(0, 2).toLowerCase()).find((l) => l === 'en' || l === 'vi')
  return known === 'vi' ? 'vi' : 'en'
}

function apply(language: Language) {
  current = language
  document.documentElement.lang = language
  listeners.forEach((notify) => notify())
}

export function chooseLanguage(language: Language) {
  chosen = language
  try {
    localStorage.setItem(KEY, language)
  } catch {
    // выбор проживёт до перезагрузки
  }
  apply(language)
}

// adoptLanguage берёт язык из аккаунта, если в этом браузере покупатель ничего не выбирал.
export function adoptLanguage(language: Language) {
  if (!chosen) apply(language)
}

export const hasChosenLanguage = () => chosen !== null
export const currentLanguage = () => current

function subscribe(listener: () => void) {
  listeners.add(listener)
  return () => {
    listeners.delete(listener)
  }
}

export const useLanguage = () => useSyncExternalStore(subscribe, currentLanguage)
