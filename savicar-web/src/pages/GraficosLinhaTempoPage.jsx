import { useState, useEffect } from 'react'
import { fetchOrdersByPeriod } from '../api'
import PeriodFilter, { usePeriod } from '../components/PeriodFilter'
import SegmentedToggle from '../components/SegmentedToggle'

// Bucket keys are 'YYYY-MM-DD' (day) or 'YYYY-MM' (month).
const bucketOf = (iso, byMonth) => (byMonth ? iso.slice(0, 7) : iso)

function nextBucket(key, byMonth) {
  if (byMonth) {
    const [y, m] = key.split('-').map(Number)
    return m === 12 ? `${y + 1}-01` : `${y}-${String(m + 1).padStart(2, '0')}`
  }
  const [y, m, d] = key.split('-').map(Number)
  return new Date(Date.UTC(y, m - 1, d + 1)).toISOString().slice(0, 10)
}

function labelOf(key, byMonth) {
  const [y, m, d] = key.split('-')
  return byMonth ? `${m}/${y}` : `${d}/${m}/${y}`
}

// Fills buckets without orders with 0 so the line shows the real timeline.
function fillGaps(rows, byMonth, fromISO, toISO) {
  if (rows.length === 0) return []
  const counts = new Map(rows.map(r => [r.period, r.orders]))
  const start = fromISO ? bucketOf(fromISO, byMonth) : rows[0].period
  const end = toISO ? bucketOf(toISO, byMonth) : rows[rows.length - 1].period
  const result = []
  for (let k = start; k <= end && result.length < 2000; k = nextBucket(k, byMonth)) {
    result.push({ key: k, label: labelOf(k, byMonth), orders: counts.get(k) ?? 0 })
  }
  return result
}

function LineChart({ points }) {
  const W = 900, H = 340
  const m = { l: 50, r: 24, t: 20, b: 56 }
  const maxOrders = Math.max(...points.map(p => p.orders), 1)
  const step = maxOrders <= 5 ? 1 : Math.ceil(maxOrders / 5)
  const yMax = Math.ceil(maxOrders / step) * step
  const ticks = Array.from({ length: yMax / step + 1 }, (_, i) => i * step)

  const x = i => m.l + (points.length === 1 ? (W - m.l - m.r) / 2 : (i / (points.length - 1)) * (W - m.l - m.r))
  const y = v => m.t + (1 - v / yMax) * (H - m.t - m.b)

  const line = points.map((p, i) => `${i === 0 ? 'M' : 'L'} ${x(i).toFixed(1)} ${y(p.orders).toFixed(1)}`).join(' ')
  const area = `${line} L ${x(points.length - 1).toFixed(1)} ${y(0)} L ${x(0).toFixed(1)} ${y(0)} Z`
  const labelEvery = Math.max(1, Math.ceil(points.length / 10))
  const showDots = points.length <= 120

  return (
    <svg viewBox={`0 0 ${W} ${H}`} style={{ width: '100%', maxWidth: '960px' }} role="img" aria-label="OS na linha do tempo">
      {ticks.map(t => (
        <g key={t}>
          <line x1={m.l} x2={W - m.r} y1={y(t)} y2={y(t)} stroke="#2e3044" strokeWidth="1" />
          <text x={m.l - 8} y={y(t) + 4} textAnchor="end" fontSize="11" fill="#94a3b8">{t}</text>
        </g>
      ))}
      <path d={area} fill="#f97316" opacity="0.15" />
      <path d={line} fill="none" stroke="#f97316" strokeWidth="2.5" strokeLinejoin="round" />
      {points.map((p, i) => (
        <g key={p.key}>
          {showDots && <circle cx={x(i)} cy={y(p.orders)} r="3.5" fill="#f97316" />}
          <circle cx={x(i)} cy={y(p.orders)} r="9" fill="transparent">
            <title>{`${p.label}: ${p.orders} OS`}</title>
          </circle>
          {i % labelEvery === 0 && (
            <text x={x(i)} y={H - m.b + 18} textAnchor="end" fontSize="11" fill="#94a3b8"
              transform={`rotate(-35 ${x(i)} ${H - m.b + 18})`}>{p.label}</text>
          )}
        </g>
      ))}
    </svg>
  )
}

export default function GraficosLinhaTempoPage() {
  const period = usePeriod()
  const { fromISO, toISO, ready, invalidRange, hasFilter } = period
  const [groupBy, setGroupBy] = useState('month')
  const [rows, setRows] = useState(null)
  const [loading, setLoading] = useState(false)
  const [error, setError] = useState(null)

  useEffect(() => {
    if (!ready || invalidRange) return
    let cancelled = false
    setLoading(true)
    setError(null)
    fetchOrdersByPeriod(groupBy, fromISO, toISO)
      .then(d => { if (!cancelled) setRows({ groupBy, fromISO, toISO, data: d }) })
      .catch(err => { if (!cancelled) setError(err.message) })
      .finally(() => { if (!cancelled) setLoading(false) })
    return () => { cancelled = true }
  }, [fromISO, toISO, ready, invalidRange, groupBy])

  // Build the points with the parameters the rows were fetched with, so a half-updated state never mixes them.
  const byMonth = rows?.groupBy === 'month'
  const points = rows ? fillGaps(rows.data, byMonth, rows.fromISO, rows.toISO) : []
  const total = points.reduce((acc, p) => acc + p.orders, 0)

  return (
    <div className="crud-page">
      <div className="crud-toolbar">
        <h2>📈 Gráficos</h2>
      </div>

      <h3 style={{ color: '#e2e8f0', margin: '0 0 12px' }}>OS na linha do tempo</h3>

      <SegmentedToggle value={groupBy} onChange={setGroupBy} options={[['day', 'Por dia'], ['month', 'Por mês']]} />

      <PeriodFilter period={period} loading={loading} />

      {invalidRange && <p className="error">A data início deve ser anterior ou igual à data fim.</p>}
      {error && <p className="error">{error}</p>}

      {rows && (points.length === 0
        ? <p style={{ color: '#aaa' }}>Nenhuma OS encontrada{hasFilter ? ' para o período informado' : ''}.</p>
        : (
          <>
            <p style={{ color: '#e2e8f0', margin: '0 0 12px' }}>
              Total de OS no período: <strong style={{ color: '#f97316' }}>{total}</strong>
            </p>
            <LineChart points={points} />
          </>
        )
      )}
    </div>
  )
}
