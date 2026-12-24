import type { ComponentChildren } from "preact";
import { useEffect, useLayoutEffect, useMemo, useRef, useState } from "preact/hooks";

/**
 * The two charts of the analytics page, drawn as they always were: the same curves, steps,
 * labels and movements.
 */

const HEIGHT = 220;
const LEFT = 40;
const TOP = 4;
const BOTTOM = 166;
const RIGHT = 4;
const GAP = 10; // between the pointer and the box
const MOVE = 1500;

interface Point {
  x: number;
  y: number;
}

/** The "ease" of CSS, (.25,.1,.25,1), solved by Newton's method. */
function ease(progress: number) {
  const at = (a: number, b: number, t: number) =>
    3 * a * t + (3 * b - 6 * a) * t ** 2 + (3 * a - 3 * b + 1) * t ** 3;
  const target = Math.min(progress, 1);
  let t = target;
  for (let i = 0; i < 8; i++) {
    const slope = 0.75 + 2 * -0.75 * t + 3 * t ** 2;
    if (slope < 1e-4) break;
    t = Math.min(Math.max(t - (at(0.25, 0.25, t) - target) / slope, 0), 1);
  }
  return at(0.1, 1, t);
}

/** From 0 to 1, anew for every new `subject`. */
function useProgress(subject: unknown, wait = 0) {
  const [state, setState] = useState({ subject, t: 0 });
  useEffect(() => {
    if (matchMedia("(prefers-reduced-motion: reduce)").matches) {
      setState({ subject, t: 1 });
      return;
    }
    let frame: number;
    let start: number | undefined;
    const step = (now: number) => {
      start ??= now + wait;
      const t = Math.max(now - start, 0) / MOVE;
      if (t || !wait) setState({ subject, t: t < 1 ? ease(t) : 1 });
      if (t < 1) frame = requestAnimationFrame(step);
    };
    frame = requestAnimationFrame(step);
    return () => cancelAnimationFrame(frame);
  }, [subject]);
  return state.subject === subject ? state.t : 0;
}

const between = (from: number, to: number, t: number) =>
  Math.round((from + t * (to - from)) * 1e4) / 1e4;

/** A smooth line through the points that never goes above or below them (monotone cubic). */
function curve(points: Point[]) {
  const r = (n: number) => Math.round(n * 1e3) / 1e3;
  const steps = points.slice(1).map((p, i) => {
    const h = p.x - points[i].x;
    return { h, s: h ? (p.y - points[i].y) / h : 0 };
  });
  const sign = (n: number) => (n < 0 ? -1 : 1);
  const inner = steps.slice(1).map((b, i) => {
    const a = steps[i];
    const p = (a.s * b.h + b.s * a.h) / (a.h + b.h);
    return (sign(a.s) + sign(b.s)) * Math.min(Math.abs(a.s), Math.abs(b.s), 0.5 * Math.abs(p)) || 0;
  });
  const end = (step: { s: number }, slope: number | undefined) =>
    slope === undefined ? step.s : (3 * step.s - slope) / 2;
  const slopes = steps.length
    ? [end(steps[0], inner[0]), ...inner, end(steps[steps.length - 1], inner[inner.length - 1])]
    : [];
  return points
    .map((p, i) => {
      if (!i) return `M${r(p.x)},${r(p.y)}`;
      const from = points[i - 1];
      const d = steps[i - 1].h / 3;
      return `C${r(from.x + d)},${r(from.y + d * slopes[i - 1])},${r(p.x - d)},${r(p.y - d * slopes[i])},${r(p.x)},${r(p.y)}`;
    })
    .join("");
}

/** Four equal, round steps that reach the biggest value. */
function stepFor(max: number) {
  const rough = max / 4;
  if (rough < 1) return 1;
  const digits = String(Math.floor(rough)).length;
  const unit = digits === 1 ? 1 : 10 ** digits / 20;
  return Math.ceil(rough / unit) * unit;
}

export interface Series {
  name: string;
  color: string;
  values: number[];
}

function Area({ points, color, id }: { points: Point[]; color: string; id: string }) {
  const t = useProgress(points);
  // New numbers or another width: the line moves there from where it is now.
  const shown = useRef<Point[] | null>(null);
  const from = useRef<{ to: Point[]; points: Point[] | null }>({ to: points, points: null });
  if (from.current.to !== points) from.current = { to: points, points: shown.current };
  const before = from.current.points;
  const now =
    before && t < 1
      ? points.map((p, i) => {
          const old = before[Math.floor((i * before.length) / points.length)];
          return { x: between(old.x, p.x, t), y: between(old.y, p.y, t) };
        })
      : points;
  if (t > 0) shown.current = now;

  const line = curve(now);
  const entering = !before && t < 1;
  const width = t * (points[points.length - 1].x - points[0].x);
  return (
    <>
      <defs>
        <linearGradient id={id} x1="0" y1="0" x2="0" y2="1">
          <stop offset="5%" stop-color={color} stop-opacity="0.3" />
          <stop offset="95%" stop-color={color} stop-opacity="0" />
        </linearGradient>
        {entering && (
          <clipPath id={`${id}-clip`}>
            <rect x={points[0].x} y="0" width={width} height={BOTTOM + 2} />
          </clipPath>
        )}
      </defs>
      <g clip-path={entering ? `url(#${id}-clip)` : undefined}>
        <path
          d={`${line}L${now[now.length - 1].x},${BOTTOM}L${now[0].x},${BOTTOM}Z`}
          fill={`url(#${id})`}
          fill-opacity="0.6"
        />
        <path d={line} fill="none" stroke={color} stroke-width="2" />
      </g>
    </>
  );
}

interface Spot {
  index: number;
  y: number;
}

/** The box next to the pointer. It glides from spot to spot. */
function Box({ spot, x, right, children }: {
  spot: Spot | null;
  x: number;
  right: number;
  children: ComponentChildren;
}) {
  const box = useRef<HTMLDivElement>(null);
  // Escape hides it, until it would be somewhere else.
  const place = spot && `${spot.index} ${spot.y}`;
  const [hiddenAt, setHiddenAt] = useState<string | null>(null);
  if (hiddenAt && hiddenAt !== place) setHiddenAt(null);
  useEffect(() => {
    const onKey = (e: KeyboardEvent) => e.key === "Escape" && setHiddenAt(place);
    document.addEventListener("keydown", onKey);
    return () => document.removeEventListener("keydown", onKey);
  }, [place]);

  useLayoutEffect(() => {
    const { style } = box.current!;
    if (!spot) {
      style.transition = style.transform = "";
      return;
    }
    const { width, height } = box.current!.getBoundingClientRect();
    const fit = (at: number, size: number, from: number, to: number) =>
      at + GAP + size > to ? Math.max(at - size - GAP, from) : Math.max(at + GAP, from);
    if (!matchMedia("(prefers-reduced-motion: reduce)").matches)
      style.transition = "transform 400ms ease";
    style.transform = `translate(${fit(x, width, LEFT, right)}px, ${fit(spot.y, height, TOP, BOTTOM)}px)`;
  });
  return (
    <div
      ref={box}
      tabIndex={-1}
      style={{
        visibility: spot && hiddenAt !== place ? "visible" : "hidden",
        pointerEvents: "none",
        position: "absolute",
        top: 0,
        left: 0,
      }}
    >
      {spot && children}
    </div>
  );
}

export function AreaChart({ series, count, label, labelEvery, colors, tooltip }: {
  series: Series[];
  count: number;
  label: (index: number) => string;
  labelEvery: number;
  colors: { grid: string; axis: string; text: string };
  tooltip: (index: number) => ComponentChildren;
}) {
  const container = useRef<HTMLDivElement>(null);
  const [width, setWidth] = useState(0);
  useLayoutEffect(() => {
    const element = container.current!;
    const measure = () => setWidth(Math.round(element.getBoundingClientRect().width));
    measure();
    const observer = new ResizeObserver(measure);
    observer.observe(element);
    return () => observer.disconnect();
  }, []);

  const right = width - RIGHT;
  const xOf = (index: number) =>
    count > 1 ? LEFT + (index * (right - LEFT)) / (count - 1) : (LEFT + right) / 2;
  const step = stepFor(Math.max(0, ...series.flatMap((s) => s.values)));
  const yOf = (value: number) => BOTTOM - (value / (4 * step)) * (BOTTOM - TOP);
  const lines = useMemo(
    () => series.map((s) => s.values.map((value, i) => ({ x: xOf(i), y: yOf(value) }))),
    [series, width],
  );

  // The pointer goes first; without one, the arrow keys.
  const [hover, setHover] = useState<Spot | null>(null);
  const [keys, setKeys] = useState<{ index: number | null; active: boolean }>({
    index: null,
    active: false,
  });
  const byKey = { index: keys.index ?? 0, y: (TOP + HEIGHT) / 2 };
  const found = hover ?? (keys.active ? byKey : null);
  const spot = found && found.index < count ? found : null;

  const point = (e: { currentTarget: HTMLElement }, at?: { clientX: number; clientY: number }) => {
    if (!at) return;
    const rect = e.currentTarget.getBoundingClientRect();
    const x = Math.round(at.clientX - rect.left);
    const y = Math.round(at.clientY - rect.top);
    if (x < LEFT || x > right || y < TOP || y > BOTTOM) return setHover(null);
    // Halfway between two days belongs to the earlier one.
    const index = count > 1 ? Math.ceil(((x - LEFT) * (count - 1)) / (right - LEFT) - 0.5) : 0;
    setHover({ index: Math.max(index, 0), y });
    setKeys((k) => (k.active ? { ...k, active: false } : k));
  };
  const onKeyDown = ({ key }: KeyboardEvent) => {
    const { index } = keys;
    if (key === "Enter" && index !== null) setKeys({ index, active: !keys.active });
    if (key !== "ArrowRight" && key !== "ArrowLeft") return;
    const forward = key === "ArrowRight";
    const next = index === null ? (forward ? 0 : count - 1) : index + (forward ? 1 : -1);
    if (next >= 0 && next < count) setKeys({ index: next, active: true });
  };

  const ticks = [];
  for (let i = 0; i < count; i += labelEvery) ticks.push(i);
  const columns = ticks.map(xOf);
  if (columns[0] !== LEFT) columns.unshift(LEFT);
  if (columns[columns.length - 1] < right) columns.push(right);
  const rows = [0, 1, 2, 3, 4];

  return (
    <div ref={container} style={{ width: "100%", height: "220px", minWidth: "0px" }}>
      <div style={{ width: "0px", overflowX: "visible" }}>
        {width > 0 && (
          <div
            style={{ position: "relative", cursor: "default", width: `${width}px`, height: "220px" }}
            onMouseEnter={(e) => point(e, e)}
            onMouseMove={(e) => point(e, e)}
            onMouseLeave={() => setHover(null)}
            onTouchMove={(e) => point(e, e.touches[0])}
            onFocusIn={() => keys.index === null && setKeys({ index: 0, active: true })}
            onFocusOut={() => setKeys((k) => (k.active ? { ...k, active: false } : k))}
            onKeyDown={onKeyDown}
          >
            <Box spot={spot} x={spot ? xOf(spot.index) : 0} right={right}>
              {spot && tooltip(spot.index)}
            </Box>
            <div
              style={{
                position: "absolute",
                width: `${width + 16}px`,
                height: "auto",
                left: "-20px",
                bottom: "0px",
              }}
            >
              <ul style={{ padding: "0px", margin: "0px", textAlign: "center" }}>
                {[...series].sort((a, b) => (a.name < b.name ? -1 : 1)).map((s) => (
                  <li key={s.name} style={{ display: "inline-block", marginRight: "10px" }}>
                    <svg
                      aria-label={`${s.name} legend icon`}
                      width="8"
                      height="8"
                      viewBox="0 0 32 32"
                      style={{ display: "inline-block", verticalAlign: "middle", marginRight: "4px" }}
                    >
                      <circle cx="16" cy="16" r="16" fill={s.color} />
                    </svg>
                    <span style={{ color: s.color }}>
                      <span style={{ color: colors.text, fontSize: "12px", textTransform: "capitalize" }}>
                        {s.name}
                      </span>
                    </span>
                  </li>
                ))}
              </ul>
            </div>
            <svg
              role="application"
              tabindex={0}
              width={width}
              height={HEIGHT}
              viewBox={`0 0 ${width} ${HEIGHT}`}
              style={{ width: "100%", height: "100%", display: "block" }}
            >
              <g stroke={colors.grid} stroke-dasharray="3 3">
                {rows.map((i) => (
                  <line key={i} x1={LEFT} y1={yOf(i * step)} x2={right} y2={yOf(i * step)} />
                ))}
                {columns.map((x) => (
                  <line key={x} x1={x} y1={TOP} x2={x} y2={BOTTOM} />
                ))}
              </g>
              {series.map((s, i) => (
                <Area key={s.name} id={`g${s.name}`} points={lines[i]} color={s.color} />
              ))}
              <line x1={LEFT} y1={BOTTOM} x2={right} y2={BOTTOM} stroke={colors.axis} />
              {spot && (
                <g pointer-events="none">
                  <path d={`M${xOf(spot.index)},${TOP}V${BOTTOM}`} stroke="#ccc" />
                  {series.map((s, i) => (
                    <circle
                      key={s.name}
                      cx={lines[i][spot.index].x}
                      cy={lines[i][spot.index].y}
                      r="4"
                      fill={s.color}
                      stroke="#fff"
                      stroke-width="2"
                    />
                  ))}
                </g>
              )}
              <g font-size="11" fill={colors.text}>
                {ticks.map((i) => (
                  <text key={i} x={xOf(i)} y={BOTTOM + 8} dy="0.71em" text-anchor="middle">
                    {label(i)}
                  </text>
                ))}
                {rows.map((i) => (
                  <text
                    key={`y${i}`}
                    x={LEFT - 8}
                    // The highest one is moved down so that nothing of it is cut off.
                    y={i === 4 ? 8.25 : yOf(i * step)}
                    dy="0.355em"
                    text-anchor="end"
                  >
                    {i * step}
                  </text>
                ))}
              </g>
            </svg>
          </div>
        )}
      </div>
    </div>
  );
}

export interface Part {
  name: string;
  value: number;
  color: string;
}

function sector(from: number, to: number) {
  const r = (n: number) => Math.round(n * 1e4) / 1e4;
  const angle = Math.min(to - from, 359.999); // a full circle would start where it ends
  const at = (radius: number, degrees: number) => {
    const radians = (-degrees * Math.PI) / 180;
    return `${r(60 + Math.cos(radians) * radius)},${r(60 + Math.sin(radians) * radius)}`;
  };
  const big = +(angle > 180);
  const end = from + angle;
  return `M${at(54, from)}A54,54,0,${big},0,${at(54, end)}L${at(34, end)}A34,34,0,${big},1,${at(34, from)}Z`;
}

export function Donut({ parts }: { parts: Part[] }) {
  const shown = useRef<number[]>([]);
  const signature = parts.map((p) => `${p.name}${p.value}`).join();
  const from = useRef({ signature, angles: shown.current });
  if (from.current.signature !== signature)
    from.current = { signature, angles: shown.current };
  const t = useProgress(signature, 400);

  const total = parts.reduce((sum, p) => sum + p.value, 0);
  const gap = parts.length > 1 ? 3 : 0;
  const room = 360 - gap * parts.length;
  const angles = parts.map((p, i) => between(from.current.angles[i] ?? 0, (p.value / total) * room, t));
  shown.current = angles;
  let start = 0;
  return (
    <div style={{ position: "relative", cursor: "default", width: "120px", height: "120px" }}>
      <svg
        role="application"
        tabindex={0}
        width="120"
        height="120"
        viewBox="0 0 120 120"
        style={{ width: "100%", height: "100%", display: "block" }}
      >
        {parts.map((p, i) => {
          const begin = i ? start + gap : 0;
          start = begin + angles[i];
          return start > begin && <path key={p.name} d={sector(begin, start)} fill={p.color} />;
        })}
      </svg>
    </div>
  );
}
