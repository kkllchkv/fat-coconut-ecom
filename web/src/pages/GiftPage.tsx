import {
  DndContext, DragOverlay, KeyboardCode, KeyboardSensor, MouseSensor, pointerWithin, rectIntersection, TouchSensor,
  useDraggable, useDroppable, useSensor, useSensors, type CollisionDetection, type DragEndEvent,
} from '@dnd-kit/core'
import { useEffect, useState } from 'react'
import { useNavigate, useParams } from 'react-router'
import { getBoxSizes, type BoxSize, type Product } from '../api'
import { MAX_BOXES, MAX_MESSAGE, setBoxes, useCart } from '../cart'
import { toNextSlot } from '../gift/keyboard'
import { useI18n } from '../i18n'
import { toast } from '../ui/toasts'
import { useProducts } from '../useProducts'

type Slots = (number | null)[] // id напитка в каждой ячейке
type DragData = { productId: number; from: number | null } // from: из какой ячейки, null если с полки

// Мышь и палец указывают точку, а с клавиатуры есть только прямоугольник бутылки.
const collide: CollisionDetection = (args) => (args.pointerCoordinates ? pointerWithin(args) : rectIntersection(args))

export function GiftPage() {
  const { t, money, errorText } = useI18n()
  const { index } = useParams() // есть, когда меняем набор из корзины
  const navigate = useNavigate()
  const { boxes } = useCart()
  const editing = index === undefined ? undefined : boxes[Number(index)]
  const { products, error, reload } = useProducts('limit=100')
  const [sizes, setSizes] = useState<BoxSize[]>([])
  const [sizesError, setSizesError] = useState('')
  const [slots, setSlots] = useState<Slots>(editing?.product_ids ?? [null, null, null, null])
  const [message, setMessage] = useState(editing?.message ?? '')
  const [dragged, setDragged] = useState<DragData | null>(null)

  useEffect(() => {
    getBoxSizes().then((r) => setSizes(r.items), (e: unknown) => setSizesError(errorText(e)))
  }, [errorText])

  const sensors = useSensors(
    useSensor(MouseSensor, { activationConstraint: { distance: 5 } }), // короткий щелчок остаётся щелчком
    useSensor(TouchSensor, { activationConstraint: { delay: 180, tolerance: 6 } }), // а касание прокручивает страницу
    useSensor(KeyboardSensor, {
      coordinateGetter: toNextSlot,
      keyboardCodes: { start: [KeyboardCode.Space], cancel: [KeyboardCode.Esc], end: [KeyboardCode.Space] },
    }),
  )

  const find = (id: number | null) => products?.find((p) => p.id === id)
  const name = (id: number | null) => find(id)?.name ?? ''
  const box = sizes.find((s) => s.size === slots.length)
  const filled = slots.filter((id) => id !== null).length
  const total = slots.reduce<number>((sum, id) => sum + (find(id)?.price ?? 0), box?.price ?? 0)
  const full = filled === slots.length
  const tooMany = !editing && boxes.length >= MAX_BOXES

  function put(id: number, slot: number) {
    setSlots((old) => old.map((v, i) => (i === slot ? id : v)))
  }

  function add(product: Product) {
    const free = slots.indexOf(null)
    if (free < 0) toast(t.gift.noRoom)
    else put(product.id, free)
  }

  function drop({ active, over }: DragEndEvent) {
    const { productId, from } = active.data.current as DragData
    setDragged(null)
    if (!over) {
      if (from !== null) remove(from) // вытащили из коробки
      return
    }
    const to = Number(over.id)
    setSlots((old) => old.map((v, i) => {
      if (i === to) return productId
      return i === from ? old[to]! : v // из ячейки в ячейку: меняем местами
    }))
  }

  function remove(slot: number) {
    const before = slots
    setSlots(slots.map((v, i) => (i === slot ? null : v)))
    toast(t.gift.removed(name(before[slot]!)), { action: { label: t.common.undo, run: () => setSlots(before) } })
  }

  function resize(size: number) {
    const bottles = slots.filter((id) => id !== null)
    if (bottles.length > size) {
      const before = slots
      toast(t.gift.shrunk(bottles.length - size), { action: { label: t.common.undo, run: () => setSlots(before) } })
    }
    // Места сохраняем, а если не помещаемся, сдвигаем бутылки вместе.
    const kept = slots.slice(size).every((id) => id === null) ? slots : bottles
    setSlots(Array.from({ length: size }, (_, i) => kept[i] ?? null))
  }

  function finish() {
    const next = { size: slots.length, product_ids: slots.filter((id) => id !== null), message: message.trim() }
    setBoxes(editing ? boxes.map((b) => (b === editing ? next : b)) : [...boxes, next])
    toast(editing ? t.gift.saved : t.gift.added)
    navigate('/cart')
  }

  if (error || sizesError) {
    return (
      <div className="error" role="alert" data-testid="gift-error">
        {error || sizesError} <button type="button" className="link" onClick={sizesError ? () => window.location.reload() : reload}>{t.common.retry}</button>
      </div>
    )
  }
  if (!products || sizes.length === 0) return <p className="muted" role="status">{t.catalog.loading}</p>

  const place = (id: string | number) => t.gift.slot(Number(id) + 1)
  return (
    <DndContext
      sensors={sensors} collisionDetection={collide}
      onDragStart={({ active }) => setDragged(active.data.current as DragData)} onDragCancel={() => setDragged(null)} onDragEnd={drop}
      accessibility={{
        screenReaderInstructions: { draggable: t.gift.instructions },
        announcements: {
          onDragStart: ({ active }) => t.gift.lifted(name((active.data.current as DragData).productId)),
          onDragOver: ({ over }) => (over ? place(over.id) : t.gift.outside),
          onDragEnd: ({ over }) => (over ? t.gift.dropped(place(over.id)) : t.gift.outside),
          onDragCancel: () => t.gift.cancelled,
        },
      }}
    >
      <section className="gift">
        <h1>{editing ? t.gift.edit : t.gift.title}</h1>
        <p className="muted">{t.gift.hint}</p>
        <div className="gift-columns">
          <ul className="shelf" aria-label={t.gift.shelf} data-testid="shelf">
            {products.map((p) => <ShelfBottle key={p.id} product={p} onAdd={() => add(p)} />)}
          </ul>
          <div className="gift-side">
            <fieldset className="chips">
              <legend>{t.gift.size}</legend>
              {sizes.map((s) => (
                <label key={s.size} className="chip">
                  <input type="radio" name="size" checked={s.size === slots.length} onChange={() => resize(s.size)} data-testid={`size-${s.size}`} />
                  {t.gift.sizeOption(s.size, money(s.price))}
                </label>
              ))}
            </fieldset>
            <ol className={`box size-${slots.length}`} data-testid="gift-box" aria-label={t.gift.box}>
              {slots.map((id, i) => <Slot key={i} index={i} product={find(id)} onRemove={() => remove(i)} />)}
            </ol>
            <label htmlFor="message">{t.gift.message}</label>
            <textarea
              id="message" rows={3} value={message} aria-describedby="message-count" data-testid="gift-message"
              onChange={(e) => setMessage([...e.target.value].slice(0, MAX_MESSAGE).join(''))} // считаем символы, как сервер
            />
            <small id="message-count" data-testid="message-count">{[...message].length} / {MAX_MESSAGE}</small>
            <p className="total">{t.common.total} <strong data-testid="gift-total">{money(total)}</strong></p>
            <button type="button" disabled={!full || tooMany} onClick={finish} data-testid="gift-submit">
              {tooMany ? t.gift.tooMany(MAX_BOXES) : !full ? t.gift.left(slots.length - filled) : editing ? t.gift.save : t.catalog.add}
            </button>
          </div>
        </div>
      </section>
      <DragOverlay>
        {dragged && <img className="dragged" src={find(dragged.productId)?.image_url} alt="" width="70" height="84" />}
      </DragOverlay>
    </DndContext>
  )
}

function ShelfBottle({ product, onAdd }: { product: Product; onAdd: () => void }) {
  const { t, money } = useI18n()
  const soldOut = product.available === 0
  const data: DragData = { productId: product.id, from: null }
  const { attributes, listeners, setNodeRef } = useDraggable({ id: `shelf-${product.id}`, data, disabled: soldOut })
  return (
    <li>
      <button
        type="button" ref={setNodeRef} {...listeners} {...attributes} disabled={soldOut} onClick={onAdd}
        className="bottle" aria-label={t.gift.add(product.name)} data-testid="shelf-bottle" data-product-id={product.id}
      >
        <img src={product.image_url} alt="" width="70" height="84" draggable={false} />
        <span>{product.name.replace('FatCoconut ', '')}</span>
        <small>{soldOut ? t.catalog.soldOut : money(product.price)}</small>
      </button>
    </li>
  )
}

function Slot({ index, product, onRemove }: { index: number; product: Product | undefined; onRemove: () => void }) {
  const { t } = useI18n()
  const { setNodeRef, isOver } = useDroppable({ id: index })
  return (
    <li ref={setNodeRef} className={isOver ? 'slot over' : 'slot'} data-testid="slot" data-product-id={product?.id ?? ''} aria-label={t.gift.slot(index + 1)}>
      {product && <SlotBottle index={index} product={product} onRemove={onRemove} />}
    </li>
  )
}

function SlotBottle({ index, product, onRemove }: { index: number; product: Product; onRemove: () => void }) {
  const { t } = useI18n()
  const data: DragData = { productId: product.id, from: index }
  const { attributes, listeners, setNodeRef, isDragging } = useDraggable({ id: `slot-${index}`, data })
  return (
    <>
      <button type="button" ref={setNodeRef} {...listeners} {...attributes} className={isDragging ? 'bottle lifted' : 'bottle'} aria-label={product.name} data-testid="slot-bottle">
        <img src={product.image_url} alt="" width="70" height="84" draggable={false} />
      </button>
      <button type="button" className="icon slot-remove" onClick={onRemove} aria-label={t.cart.removeNamed(product.name)} data-testid="slot-remove">×</button>
    </>
  )
}
