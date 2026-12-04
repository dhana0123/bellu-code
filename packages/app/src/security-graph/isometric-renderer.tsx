import { ConnectorIcon, type ConnectorIconID } from "@bellucode/ui/connector-icon"
import { createEffect, createMemo, createUniqueId, For, Index, on, onCleanup, onMount, Show } from "solid-js"
import { createStore } from "solid-js/store"
import { useLanguage } from "@/runtime/i18n/language"
import { findAttackPath, type AttackRole } from "./isometric-attack"
import { cubeFaces, cubeLabel, facePoints, ISO_COS } from "./isometric-geometry"
import { computeIsometricLayout, type IsoPoint } from "./isometric-layout"
import { ISO_CUBE_SIZE, routeIsometricLinks } from "./isometric-links"
import type { LayoutKind } from "./layout"
import { brandLogo, kindIcon } from "./icons"
import { CATEGORY_KEY, ISO_KIND_COLOR, KIND_KEY } from "./theme"
import type { GraphData, GraphNode } from "./model"

const half = ISO_CUBE_SIZE / 2
const reach = ISO_CUBE_SIZE * ISO_COS
const LOGO = Math.round(ISO_CUBE_SIZE * 0.62)
const MIN_ZOOM = 0.25
const MAX_ZOOM = 5
/** Pointer travel in pixels before a press becomes a drag, so a click on a cube still selects it. */
const DRAG_SLOP = 4
const LABEL_MAX = 24
/** Time per hop of the attack path animation, and how long the finished path holds before it plays again. */
const HOP_MS = 1400
const HOLD_HOPS = 3
const REDUCED_MOTION = "(prefers-reduced-motion: reduce)"
/** One diamond of the ground grid: the layout's lattice step (84) projected at 30 degrees. Cubes stand on crossings. */
const CELL_H = 84
const CELL_W = CELL_H / Math.tan(Math.PI / 6)
/** How far the ground reaches past the layout, in layout sizes, so panning and zooming out never find its edge. */
const GROUND_REACH = 12

type Props = {
  data: GraphData
  lensKind: LayoutKind
  selected?: string
  onSelect: (id?: string) => void
}

// Provider marks for the right face, read from the node name (the fixture and slices name the provider).
const PROVIDERS: readonly [RegExp, ConnectorIconID][] = [
  [/kubernetes|\bk8s\b/i, "kubernetes"],
  [/\baws\b|\bs3\b|\beks\b|\bec2\b|\blambda\b|amazon/i, "aws"],
  [/google cloud|\bgcp\b|\bgke\b|\bgcs\b/i, "google-cloud"],
  [/azure/i, "azure"],
  [/cloudflare/i, "cloudflare"],
]
const provider = (node: GraphNode) => PROVIDERS.find(([pattern]) => pattern.test(node.name))?.[1]

const d = (points: readonly IsoPoint[]) =>
  points.map((p, i) => `${i === 0 ? "M" : "L"}${p.x.toFixed(1)},${p.y.toFixed(1)}`).join("")

function placed(markup: string, x: number, y: number) {
  return markup.replace("<svg ", `<svg x="${x.toFixed(1)}" y="${y.toFixed(1)}" width="${LOGO}" height="${LOGO}" `)
}

const ROLE_KEY = {
  entry: "security.graph.attack.role.entry",
  pivot: "security.graph.attack.role.pivot",
  exploit: "security.graph.attack.role.exploit",
  target: "security.graph.attack.role.target",
} as const satisfies Record<AttackRole, string>

const clamp = (value: number) => Math.min(MAX_ZOOM, Math.max(MIN_ZOOM, value))

/**
 * The graph as an isometric city: one cube per node on a pale ground, links along the two 30 degree directions.
 * Drag or two-finger scroll pans, the wheel or a pinch zooms around the pointer, double-click zooms in.
 */
export function IsometricView(props: Props) {
  const language = useLanguage()
  const [view, setView] = createStore({ x: 0, y: 0, k: 1, dragging: false })
  let root: HTMLDivElement | undefined
  let svg: SVGSVGElement | undefined
  let dragged = false
  const id = createUniqueId()
  const [attack, setAttack] = createStore({ open: false, playing: false, step: 0, reduced: false })

  const layout = createMemo(() => computeIsometricLayout(props.data, props.lensKind))
  const routed = createMemo(() => routeIsometricLinks(props.data, layout().positions))
  // Any cube position: every position is on the same projected lattice, so one is enough to align the grid.
  const origin = () => layout().positions.values().next().value ?? { x: 0, y: 0 }
  const width = () => Math.max(layout().size.width, 1)
  const height = () => Math.max(layout().size.height, 1)
  // Back to front, so nearer cubes paint over farther ones like buildings in a city.
  const nodes = createMemo(() => {
    const at = layout().positions
    return [...props.data.nodes].sort((a, b) => (at.get(a.id)?.y ?? 0) - (at.get(b.id)?.y ?? 0))
  })

  // The sample attack path and the hop each step is reached by.
  const path = createMemo(() => findAttackPath(props.data))
  const hops = createMemo(() => {
    const steps = path() ?? []
    return steps.slice(1).map((step) => {
      const from = step.from!
      const item = routed().find(
        (r) =>
          (r.edge.source === from && r.edge.target === step.id) ||
          (r.edge.target === from && r.edge.source === step.id),
      )
      const points = item ? (item.edge.source === from ? item.link.points : [...item.link.points].reverse()) : []
      return { from, to: step.id, points }
    })
  })
  const total = () => hops().length
  const reached = createMemo(() => new Set((path() ?? []).slice(0, attack.step + 1).map((step) => step.id)))
  const onPath = createMemo(() => new Set((path() ?? []).map((step) => step.id)))
  const stepOf = createMemo(() => new Map((path() ?? []).map((step, i) => [step.id, i])))
  const current = () => path()?.[Math.min(attack.step, total())]?.id
  const attackState = (nodeId: string) => {
    if (!attack.open) return undefined
    if (!onPath().has(nodeId)) return "dim"
    if (nodeId === path()?.at(-1)?.id && attack.step >= total()) return "breached"
    if (nodeId === current()) return "current"
    return reached().has(nodeId) ? "reached" : "path"
  }

  // Playback: one hop per tick; the finished path holds for a few ticks, then plays again from the entry point.
  createEffect(() => {
    if (!attack.open || !attack.playing) return
    if (attack.reduced) {
      setAttack({ step: total(), playing: false })
      return
    }
    let hold = 0
    const timer = setInterval(() => {
      if (attack.step < total()) return setAttack("step", attack.step + 1)
      hold += 1
      if (hold < HOLD_HOPS) return
      hold = 0
      setAttack("step", 0)
    }, HOP_MS)
    onCleanup(() => clearInterval(timer))
  })
  // A new graph starts the path over.
  createEffect(on(path, () => setAttack({ step: 0 }), { defer: true }))
  // The word on a reached cube's tag: what the attacker did to it.
  const statusOf = (nodeId: string) => {
    const index = stepOf().get(nodeId)
    const step = index === undefined ? undefined : path()?.[index]
    if (!step || !reached().has(nodeId)) return undefined
    const key =
      step.role === "entry"
        ? "security.graph.attack.state.entry"
        : step.role === "exploit"
          ? "security.graph.attack.state.exploited"
          : step.role === "target"
            ? "security.graph.attack.state.breached"
            : "security.graph.attack.state.compromised"
    return language.t(key).toUpperCase()
  }
  const openAttack = () => setAttack({ open: true, playing: true, step: 0 })
  const closeAttack = () => setAttack({ open: false, playing: false, step: 0 })
  const jump = (index: number) => {
    setAttack({ playing: false, step: index })
    const step = path()?.[index]
    if (step) props.onSelect(step.id)
  }

  /** Scene units per screen pixel; the viewBox fits the layout into the frame. */
  const unit = () => {
    const ctm = svg?.getScreenCTM()
    return ctm && ctm.a ? 1 / ctm.a : 1
  }
  const toScene = (clientX: number, clientY: number) => {
    const ctm = svg?.getScreenCTM()
    if (!ctm) return { x: 0, y: 0 }
    const point = new DOMPoint(clientX, clientY).matrixTransform(ctm.inverse())
    return { x: point.x, y: point.y }
  }
  const zoomAt = (scene: { x: number; y: number }, factor: number) => {
    const k = clamp(view.k * factor)
    const ratio = k / view.k
    setView({ k, x: scene.x - (scene.x - view.x) * ratio, y: scene.y - (scene.y - view.y) * ratio })
  }
  const zoomCenter = (factor: number) => zoomAt({ x: width() / 2, y: height() / 2 }, factor)
  const reset = () => setView({ x: 0, y: 0, k: 1 })
  const pan = (dx: number, dy: number) => setView((v) => ({ x: v.x + dx * unit(), y: v.y + dy * unit() }))

  onMount(() => {
    if (!root) return
    const media = typeof matchMedia === "function" ? matchMedia(REDUCED_MOTION) : undefined
    if (media) {
      setAttack("reduced", media.matches)
      const change = (event: MediaQueryListEvent) => setAttack("reduced", event.matches)
      media.addEventListener("change", change)
      onCleanup(() => media.removeEventListener("change", change))
    }
    // Wheel: pinch on a trackpad (ctrl) or a mouse wheel zooms; a two-finger trackpad scroll pans.
    // The attack panel and zoom buttons scroll and click on their own.
    const overlay = (event: Event) =>
      (event.target as Element | null)?.closest?.('[data-slot="attack"], [data-slot="zoom"]')
    const wheel = (event: WheelEvent) => {
      if (overlay(event)) return
      event.preventDefault()
      const scale = event.deltaMode === 1 ? 16 : 1
      const dx = event.deltaX * scale
      const dy = event.deltaY * scale
      const trackpadPan = !event.ctrlKey && event.deltaMode === 0 && (dx !== 0 || !Number.isInteger(dy))
      if (trackpadPan) return pan(-dx, -dy)
      zoomAt(toScene(event.clientX, event.clientY), Math.exp(-dy * (event.ctrlKey ? 0.01 : 0.0015)))
    }
    root.addEventListener("wheel", wheel, { passive: false })
    onCleanup(() => root?.removeEventListener("wheel", wheel))

    // Pointers: one drags the scene, two pinch-zoom around their midpoint and pan with it.
    const pointers = new Map<number, { x: number; y: number }>()
    let start: { x: number; y: number } | undefined
    let pinch: { distance: number; mid: { x: number; y: number } } | undefined
    const measure = () => {
      const [a, b] = [...pointers.values()]
      return { distance: Math.hypot(a.x - b.x, a.y - b.y), mid: { x: (a.x + b.x) / 2, y: (a.y + b.y) / 2 } }
    }
    const down = (event: PointerEvent) => {
      if (overlay(event)) return
      if (event.button !== 0 && event.pointerType === "mouse") return
      pointers.set(event.pointerId, { x: event.clientX, y: event.clientY })
      if (pointers.size === 1) {
        start = { x: event.clientX, y: event.clientY }
        dragged = false
      }
      if (pointers.size === 2) {
        pinch = measure()
        dragged = true
      }
    }
    const move = (event: PointerEvent) => {
      const last = pointers.get(event.pointerId)
      if (!last) return
      const next = { x: event.clientX, y: event.clientY }
      pointers.set(event.pointerId, next)
      if (pointers.size === 2 && pinch) {
        const now = measure()
        pan(now.mid.x - pinch.mid.x, now.mid.y - pinch.mid.y)
        if (pinch.distance > 0) zoomAt(toScene(now.mid.x, now.mid.y), now.distance / pinch.distance)
        pinch = now
        return
      }
      if (!start) return
      if (!dragged && Math.hypot(next.x - start.x, next.y - start.y) < DRAG_SLOP) return
      if (!dragged) {
        dragged = true
        setView("dragging", true)
        root?.setPointerCapture(event.pointerId)
      }
      pan(next.x - last.x, next.y - last.y)
    }
    const up = (event: PointerEvent) => {
      pointers.delete(event.pointerId)
      if (pointers.size < 2) pinch = undefined
      if (pointers.size === 0) {
        start = undefined
        setView("dragging", false)
      }
    }
    root.addEventListener("pointerdown", down)
    root.addEventListener("pointermove", move)
    root.addEventListener("pointerup", up)
    root.addEventListener("pointercancel", up)
    onCleanup(() => {
      root?.removeEventListener("pointerdown", down)
      root?.removeEventListener("pointermove", move)
      root?.removeEventListener("pointerup", up)
      root?.removeEventListener("pointercancel", up)
    })
  })

  const kindLabel = (node: GraphNode) =>
    node.kind !== "service"
      ? language.t(KIND_KEY[node.kind])
      : node.brand
        ? language.t(CATEGORY_KEY[node.brand])
        : node.name
  const accessibleName = (node: GraphNode) =>
    language.t("security.graph.cube.label", { name: node.name, kind: kindLabel(node) })
  const markup = (node: GraphNode) => {
    const icon = node.brand ? brandLogo(node.brand) : node.kind === "service" ? undefined : kindIcon(node.kind)
    return icon && placed(icon, (reach - LOGO) / 2, (ISO_CUBE_SIZE - LOGO) / 2)
  }
  const label = (node: GraphNode) => {
    const text = cubeLabel(node.name)
    return text.length > LABEL_MAX ? `${text.slice(0, LABEL_MAX - 1)}…` : text
  }

  const select = (id: string) => (event: MouseEvent) => {
    event.stopPropagation()
    if (dragged) return
    props.onSelect(id)
  }
  const key = (id: string) => (event: KeyboardEvent) => {
    if (event.key !== "Enter" && event.key !== " ") return
    event.preventDefault()
    event.stopPropagation()
    props.onSelect(id)
  }
  const keys = (event: KeyboardEvent) => {
    if (event.target !== root) return
    const step = 40
    const actions: Record<string, () => void> = {
      "+": () => zoomCenter(1.25),
      "=": () => zoomCenter(1.25),
      "-": () => zoomCenter(0.8),
      "0": reset,
      ArrowLeft: () => pan(step, 0),
      ArrowRight: () => pan(-step, 0),
      ArrowUp: () => pan(0, step),
      ArrowDown: () => pan(0, -step),
    }
    const action = actions[event.key]
    if (!action) return
    event.preventDefault()
    action()
  }

  return (
    <div
      ref={root}
      data-component="security-graph-isometric"
      data-attack={attack.open ? "true" : undefined}
      data-dragging={view.dragging ? "true" : undefined}
      tabindex="0"
      onKeyDown={keys}
      onClick={() => !dragged && props.onSelect(undefined)}
      onDblClick={(event) => {
        if ((event.target as Element).closest('[data-slot="cube"]')) return
        zoomAt(toScene(event.clientX, event.clientY), 1.6)
      }}
    >
      <svg
        ref={svg}
        data-slot="scene"
        viewBox={`0 0 ${width().toFixed(1)} ${height().toFixed(1)}`}
        preserveAspectRatio="xMidYMid meet"
      >
        <defs>
          {/* Grid lines along both isometric directions through every cube position, so links run on the grid lines. */}
          <pattern
            id={`${id}-grid`}
            data-slot="ground-grid"
            width={CELL_W.toFixed(3)}
            height={CELL_H}
            x={origin().x.toFixed(2)}
            y={origin().y.toFixed(2)}
            patternUnits="userSpaceOnUse"
          >
            <path d={`M0,0L${CELL_W.toFixed(3)},${CELL_H}M0,${CELL_H}L${CELL_W.toFixed(3)},0`} />
          </pattern>
          {/* The ground fades out toward the top of the frame, like land running to the horizon. */}
          <linearGradient
            id={`${id}-horizon`}
            gradientUnits="userSpaceOnUse"
            x1="0"
            y1={-height() * 0.15}
            x2="0"
            y2={height() * 0.55}
          >
            <stop offset="0" stop-color="#fff" stop-opacity="0" />
            <stop offset="1" stop-color="#fff" stop-opacity="1" />
          </linearGradient>
          <mask
            id={`${id}-fade`}
            maskUnits="userSpaceOnUse"
            x={-width() * 4}
            y={-height() * 4}
            width={width() * 9}
            height={height() * 9}
          >
            <rect
              x={-width() * 4}
              y={-height() * 4}
              width={width() * 9}
              height={height() * 9}
              fill={`url(#${id}-horizon)`}
            />
          </mask>
        </defs>
        <g data-slot="ground" mask={`url(#${id}-fade)`} aria-hidden="true">
          <g transform={`translate(${view.x.toFixed(2)} ${view.y.toFixed(2)}) scale(${view.k.toFixed(4)})`}>
            <rect
              x={-width() * GROUND_REACH}
              y={-height() * GROUND_REACH}
              width={width() * (GROUND_REACH * 2 + 1)}
              height={height() * (GROUND_REACH * 2 + 1)}
              fill={`url(#${id}-grid)`}
            />
          </g>
        </g>
        <g
          data-slot="camera"
          transform={`translate(${view.x.toFixed(2)} ${view.y.toFixed(2)}) scale(${view.k.toFixed(4)})`}
        >
          <g data-slot="links" aria-hidden="true">
            <For each={routed()}>
              {(item) => (
                <g data-kind={item.edge.kind}>
                  <path data-slot="link-track" d={d(item.link.points)} />
                  <path data-slot="link-line" d={d(item.link.points)} />
                  <path data-slot="link-flow" d={d(item.link.points)} />
                </g>
              )}
            </For>
          </g>
          <Show when={attack.open}>
            <g data-slot="attack-links" aria-hidden="true">
              <Index each={hops()}>
                {(hop, index) => (
                  <Show when={index < attack.step && hop().points.length > 1}>
                    <path
                      data-state={index === attack.step - 1 && attack.playing ? "active" : "done"}
                      d={d(hop().points)}
                      pathLength="1"
                    />
                  </Show>
                )}
              </Index>
              <Show when={attack.playing && attack.step > 0 && hops()[attack.step - 1]} keyed>
                {(hop) => (
                  <Show when={hop.points.length > 1}>
                    <g data-slot="attacker">
                      <polygon points={facePoints(cubeFaces(0, 5, 10).left)} data-face="attacker-left" />
                      <polygon points={facePoints(cubeFaces(0, 5, 10).right)} data-face="attacker-right" />
                      <polygon points={facePoints(cubeFaces(0, 5, 10).top)} data-face="attacker-top" />
                      <animateMotion dur={`${HOP_MS * 0.8}ms`} fill="freeze" calcMode="linear" path={d(hop.points)} />
                    </g>
                  </Show>
                )}
              </Show>
            </g>
          </Show>
          <For each={nodes()}>
            {(node) => {
              const at = () => layout().positions.get(node.id) ?? { x: 0, y: 0 }
              const faces = () => cubeFaces(at().x, at().y, ISO_CUBE_SIZE)
              const color = ISO_KIND_COLOR[node.kind]
              const mark = provider(node)
              const tag = () => label(node).length * 6.6 + 16
              return (
                <g
                  data-slot="cube"
                  data-kind={node.kind}
                  data-selected={props.selected === node.id ? "true" : undefined}
                  data-attack={attackState(node.id)}
                  role="button"
                  tabindex="0"
                  aria-label={accessibleName(node)}
                  aria-pressed={props.selected === node.id}
                  onClick={select(node.id)}
                  onKeyDown={key(node.id)}
                >
                  <polygon
                    data-slot="shadow"
                    points={facePoints([
                      [at().x - reach + 8, at().y + half + 8],
                      [at().x + 8, at().y + ISO_CUBE_SIZE + 8],
                      [at().x + reach + 8, at().y + half + 8],
                      [at().x + 8, at().y + 8],
                    ])}
                  />
                  {/* Keyed on the step, so the ripple runs again on every arrival. */}
                  <Show
                    when={attack.playing && attack.step > 0 && current() === node.id ? attack.step : undefined}
                    keyed
                  >
                    {(_step: number) => (
                      <polygon
                        data-slot="attack-ripple"
                        points={facePoints([
                          [at().x - reach, at().y + half],
                          [at().x, at().y + ISO_CUBE_SIZE],
                          [at().x + reach, at().y + half],
                          [at().x, at().y],
                        ])}
                      />
                    )}
                  </Show>
                  <g data-slot="body">
                    <polygon data-face="left" points={facePoints(faces().left)} fill={color.left} />
                    <polygon data-face="right" points={facePoints(faces().right)} />
                    <polygon data-face="top" points={facePoints(faces().top)} fill={color.top} />
                    <Show when={attack.open && reached().has(node.id)}>
                      <polygon data-slot="attack-ring" points={facePoints(faces().top)} />
                      <polygon
                        data-slot="attack-outline"
                        points={facePoints([
                          [at().x, at().y - ISO_CUBE_SIZE],
                          [at().x + reach, at().y - half],
                          [at().x + reach, at().y + half],
                          [at().x, at().y + ISO_CUBE_SIZE],
                          [at().x - reach, at().y + half],
                          [at().x - reach, at().y - half],
                        ])}
                      />
                    </Show>
                    {/* Off the path, a veil in the ground color fades the cube while it still hides the links behind it. */}
                    <Show when={attackState(node.id) === "dim"}>
                      <g data-slot="attack-veil">
                        <polygon points={facePoints(faces().left)} />
                        <polygon points={facePoints(faces().right)} />
                        <polygon points={facePoints(faces().top)} />
                      </g>
                    </Show>
                    <g
                      data-slot="cube-icon"
                      transform={`matrix(1 -0.57735 0 1 ${at().x.toFixed(1)} ${at().y.toFixed(1)})`}
                      aria-hidden="true"
                    >
                      <Show
                        when={mark}
                        fallback={<Show when={markup(node)}>{(icon) => <g innerHTML={icon()} />}</Show>}
                      >
                        {(id) => (
                          <ConnectorIcon
                            id={id()}
                            x={((reach - LOGO) / 2).toFixed(1)}
                            y={((ISO_CUBE_SIZE - LOGO) / 2).toFixed(1)}
                            width={LOGO}
                            height={LOGO}
                          />
                        )}
                      </Show>
                    </g>
                  </g>
                  <Show when={attack.open && stepOf().has(node.id)}>
                    {(() => {
                      const text = () => {
                        const number = String((stepOf().get(node.id) ?? 0) + 1)
                        const status = statusOf(node.id)
                        return status ? `${number}  ${status}` : number
                      }
                      const wide = () => Math.max(18, text().length * 6.4 + 10)
                      return (
                        <g data-slot="attack-badge" aria-hidden="true">
                          <rect
                            x={(at().x - wide() / 2).toFixed(1)}
                            y={(at().y - ISO_CUBE_SIZE - 26).toFixed(1)}
                            width={wide().toFixed(1)}
                            height="18"
                          />
                          <text x={at().x.toFixed(1)} y={(at().y - ISO_CUBE_SIZE - 13).toFixed(1)} text-anchor="middle">
                            {text()}
                          </text>
                        </g>
                      )
                    })()}
                  </Show>
                  <g data-slot="cube-label" aria-hidden="true">
                    <rect
                      x={(at().x - tag() / 2).toFixed(1)}
                      y={(at().y + ISO_CUBE_SIZE + 12).toFixed(1)}
                      width={tag().toFixed(1)}
                      height="20"
                    />
                    <text x={at().x.toFixed(1)} y={(at().y + ISO_CUBE_SIZE + 25.5).toFixed(1)} text-anchor="middle">
                      {label(node)}
                    </text>
                  </g>
                </g>
              )
            }}
          </For>
        </g>
      </svg>
      <Show when={path()}>
        {(steps) => (
          <div
            data-slot="attack"
            data-open={attack.open ? "true" : undefined}
            onClick={(event) => event.stopPropagation()}
            onDblClick={(event) => event.stopPropagation()}
          >
            <Show
              when={attack.open}
              fallback={
                <button type="button" data-slot="attack-open" onClick={openAttack}>
                  <span data-slot="attack-dot" aria-hidden="true" />
                  {language.t("security.graph.attack.play")}
                </button>
              }
            >
              <div data-slot="attack-header">
                <span data-slot="attack-title">{language.t("security.graph.attack.title")}</span>
                <span data-slot="attack-progress">
                  {language.t("security.graph.attack.progress", {
                    current: Math.min(attack.step, total()) + 1,
                    total: total() + 1,
                  })}
                </span>
                <button
                  type="button"
                  data-slot="attack-control"
                  aria-label={language.t(
                    attack.playing ? "security.graph.attack.pause" : "security.graph.attack.resume",
                  )}
                  onClick={() => {
                    if (!attack.playing && attack.step >= total()) setAttack("step", 0)
                    setAttack("playing", !attack.playing)
                  }}
                >
                  {attack.playing ? "❚❚" : "▶"}
                </button>
                <button
                  type="button"
                  data-slot="attack-control"
                  aria-label={language.t("security.graph.attack.restart")}
                  onClick={() => setAttack({ step: 0, playing: true })}
                >
                  ↺
                </button>
                <button
                  type="button"
                  data-slot="attack-control"
                  aria-label={language.t("security.graph.attack.close")}
                  onClick={closeAttack}
                >
                  ×
                </button>
              </div>
              <ol data-slot="attack-steps">
                <For each={steps()}>
                  {(step, index) => {
                    const node = () => props.data.nodes.find((item) => item.id === step.id)
                    return (
                      <li>
                        <button
                          type="button"
                          data-role={step.role}
                          data-current={index() === Math.min(attack.step, total()) ? "true" : undefined}
                          data-reached={index() <= attack.step ? "true" : undefined}
                          onClick={() => jump(index())}
                        >
                          <span data-slot="attack-step-number">{index() + 1}</span>
                          <span data-slot="attack-step-text">
                            <span data-slot="attack-step-role">{language.t(ROLE_KEY[step.role])}</span>
                            <span data-slot="attack-step-name">{node()?.name ?? step.id}</span>
                          </span>
                        </button>
                      </li>
                    )
                  }}
                </For>
              </ol>
            </Show>
          </div>
        )}
      </Show>
      <div
        data-slot="zoom"
        onClick={(event) => event.stopPropagation()}
        onDblClick={(event) => event.stopPropagation()}
      >
        <button type="button" aria-label={language.t("security.graph.zoom.in")} onClick={() => zoomCenter(1.25)}>
          +
        </button>
        <button type="button" aria-label={language.t("security.graph.zoom.out")} onClick={() => zoomCenter(0.8)}>
          −
        </button>
        <button type="button" aria-label={language.t("security.graph.zoom.fit")} onClick={reset}>
          ⤢
        </button>
      </div>
    </div>
  )
}
