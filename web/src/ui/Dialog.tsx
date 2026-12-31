import { useEffect, useRef, type ReactNode } from 'react'
import { useI18n } from '../i18n'

type Props = { title: string; onClose: () => void; children: ReactNode; testId: string; wide?: boolean }

// Dialog строится на элементе <dialog>: браузер сам держит фокус внутри и закрывает окно по Esc.
export function Dialog({ title, onClose, children, testId, wide }: Props) {
  const { t } = useI18n()
  const ref = useRef<HTMLDialogElement>(null)

  useEffect(() => {
    const dialog = ref.current!
    if (!dialog.open) dialog.showModal()
    document.documentElement.classList.add('no-scroll')
    return () => {
      dialog.close()
      document.documentElement.classList.remove('no-scroll')
    }
  }, [])

  return (
    <dialog
      ref={ref} className={wide ? 'wide' : undefined} aria-labelledby={`${testId}-title`} data-testid={testId}
      onCancel={(e) => { e.preventDefault(); onClose() }}
      onMouseDown={(e) => e.target === ref.current && onClose()}
    >
      <div className="dialog-body">
        <header className="dialog-head">
          <h2 id={`${testId}-title`}>{title}</h2>
          <button type="button" className="icon" onClick={onClose} aria-label={t.common.close} data-testid="dialog-close">×</button>
        </header>
        {children}
      </div>
    </dialog>
  )
}
