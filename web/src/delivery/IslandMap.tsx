import type { KeyboardEvent, MouseEvent } from 'react'
import type { Point } from '../api'
import { useI18n } from '../i18n'

export const SHOP: Point = { x: 500, y: 500 }
const ZONE = 450
const SIZE = 1000

export const inZone = (p: Point) => (p.x - SHOP.x) ** 2 + (p.y - SHOP.y) ** 2 <= ZONE ** 2

const MOVES: Record<string, [number, number]> = { ArrowLeft: [-1, 0], ArrowRight: [1, 0], ArrowUp: [0, -1], ArrowDown: [0, 1] }

type Props = {
  home: Point | null
  courier?: Point | null
  onPick?: (point: Point) => void // есть только там, где дом можно выбрать
}

// IslandMap рисует остров в координатах от 0 до 1000, как в API. Ось y направлена вниз.
export function IslandMap({ home, courier, onPick }: Props) {
  const { t } = useI18n()

  function click(event: MouseEvent<SVGSVGElement>) {
    const box = event.currentTarget.getBoundingClientRect()
    onPick?.(clamp((event.clientX - box.left) / box.width * SIZE, (event.clientY - box.top) / box.height * SIZE))
  }

  function press(event: KeyboardEvent) {
    const move = MOVES[event.key]
    if (!move || !onPick) return
    event.preventDefault()
    const from = home ?? SHOP
    const step = event.shiftKey ? 100 : 10
    onPick(clamp(from.x + move[0] * step, from.y + move[1] * step))
  }

  const picking = onPick && {
    onClick: click, onKeyDown: press, tabIndex: 0, role: 'application', 'aria-label': t.delivery.pick, 'aria-describedby': 'map-hint',
  }
  return (
    <svg className="island" viewBox={`0 0 ${SIZE} ${SIZE}`} role="img" aria-label={t.delivery.map} {...picking} data-testid="island-map">
      <path className="sand" d="M120 330C170 120 350 40 540 48S890 130 938 350 960 690 850 820 620 965 450 950 130 860 70 660 92 450 120 330Z" />
      <path className="land" d="M170 350C220 170 370 92 530 98S840 170 888 360 905 670 810 782 610 912 460 900 180 820 124 650 145 450 170 350Z" />
      <path className="lagoon" d="M640 190C720 170 790 230 780 300S700 380 650 340 560 210 640 190Z" />
      <path className="road" d="M500 500C430 420 300 430 210 480M500 500C560 400 560 300 500 140M500 500C620 520 740 500 860 560M500 500C480 620 520 760 440 870M500 500C400 580 330 660 270 790" />
      <circle className="zone" cx={SHOP.x} cy={SHOP.y} r={ZONE} />
      {PALMS.map(([x, y]) => (
        <g key={x} className="palm" transform={`translate(${x} ${y})`}>
          <path d="M0 0C4-20 2-34-4-48" /><path d="M-4-48C-22-62-36-54-42-40M-4-48C-10-70-28-74-40-66M-4-48C6-70 24-72 34-62M-4-48C16-60 32-50 36-36" />
        </g>
      ))}
      {courier && home && <path className="route" d={`M${courier.x} ${courier.y}L${home.x} ${home.y}`} />}
      <g transform={`translate(${SHOP.x} ${SHOP.y})`}>
        <circle className="shop" r="34" /><text className="map-label" y="72">{t.delivery.shop}</text>
        <path className="shop-mark" d="M-14 2A14 14 0 0 0 14 2ZM4-4L14-20" />
      </g>
      {home && (
        <g transform={`translate(${home.x} ${home.y})`} data-testid="home-pin" data-x={home.x} data-y={home.y}>
          <path className="pin" d="M0 0C-12-22-32-36-32-60A32 32 0 0 1 32-60C32-36 12-22 0 0Z" /><circle className="pin-eye" cy="-60" r="12" />
        </g>
      )}
      {courier && (
        <g className="courier" style={{ transform: `translate(${courier.x}px, ${courier.y}px)` }} data-testid="courier-marker" data-x={courier.x} data-y={courier.y}>
          <circle r="30" /><path d="M-7 8L-2-3H8L13 8M8-3L5-12H11M-8-5H-2M-18 8A5 5 0 1 0-8 8 5 5 0 1 0-18 8M8 8A5 5 0 1 0 18 8 5 5 0 1 0 8 8" />
        </g>
      )}
    </svg>
  )
}

const PALMS = [[250, 330], [380, 230], [820, 440], [700, 700], [350, 740], [600, 830], [200, 620]] as const

const clamp = (x: number, y: number): Point => ({ x: limit(x), y: limit(y) })
const limit = (value: number) => Math.round(Math.min(SIZE, Math.max(0, value)))
