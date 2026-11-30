import { useState, useEffect } from 'react'
import { useNavigate } from 'react-router-dom'
import { fetchOrdersByMake, fetchOrdersByModel, fetchOrdersByCar, fetchOrdersOfCar, fetchServiceOrderById } from '../api'
import PeriodFilter, { usePeriod } from '../components/PeriodFilter'
import SegmentedToggle from '../components/SegmentedToggle'

// items: [{ key, label, orders }]; onSelect(item) makes bars / slices / legend rows clickable.
function BarsChart({ items, onSelect }) {
  const total = items.reduce((acc, d) => acc + d.orders, 0)
  const max = Math.max(...items.map(d => d.orders), 1)
  return (
    <div style={{ display: 'flex', flexDirection: 'column', gap: '10px', maxWidth: '900px' }}>
      {items.map(d => (
        <div key={d.key} onClick={onSelect ? () => onSelect(d) : undefined}
          title={onSelect ? 'Clique para detalhar' : undefined}
          style={{ display: 'grid', gridTemplateColumns: '160px 1fr 90px', alignItems: 'center', gap: '12px', cursor: onSelect ? 'pointer' : 'default' }}>
          <span style={{ color: '#e2e8f0', textAlign: 'right', overflow: 'hidden', textOverflow: 'ellipsis', whiteSpace: 'nowrap' }}>
            {d.label}
          </span>
          <div style={{ background: '#181925', borderRadius: '6px', height: '26px' }}>
            <div style={{
              width: `${(d.orders / max) * 100}%`, minWidth: '4px', height: '100%',
              background: '#f97316', borderRadius: '6px', transition: 'width 0.3s',
            }} />
          </div>
          <span style={{ color: '#e2e8f0', fontWeight: 600 }}>
            {d.orders} <span style={{ color: '#94a3b8', fontWeight: 400, fontSize: '0.8rem' }}>({Math.round((d.orders / total) * 100)}%)</span>
          </span>
        </div>
      ))}
    </div>
  )
}

const sliceColor = i => `hsl(${Math.round((i * 137.5) % 360)}, 65%, 55%)`

function PieChart({ items, onSelect }) {
  const total = items.reduce((acc, d) => acc + d.orders, 0)
  const R = 110
  let angle = -Math.PI / 2
  const slices = items.map((d, i) => {
    const frac = d.orders / total
    const start = angle
    angle += frac * 2 * Math.PI
    const large = frac > 0.5 ? 1 : 0
    const pt = a => `${(R * Math.cos(a)).toFixed(2)} ${(R * Math.sin(a)).toFixed(2)}`
    const path = frac >= 0.9999 ? null : `M 0 0 L ${pt(start)} A ${R} ${R} 0 ${large} 1 ${pt(angle)} Z`
    return { ...d, path, color: sliceColor(i), pct: Math.round(frac * 100) }
  })
  const click = onSelect ? s => onSelect(s) : undefined
  const cursor = onSelect ? 'pointer' : 'default'
  return (
    <div style={{ display: 'flex', alignItems: 'center', gap: '40px', flexWrap: 'wrap', paddingLeft: '80px' }}>
      <svg viewBox="-120 -120 240 240" width="280" height="280" role="img" aria-label="Gráfico de pizza">
        {slices.map(s => s.path
          ? <path key={s.key} d={s.path} fill={s.color} stroke="#12131a" strokeWidth="1.5" style={{ cursor }} onClick={click && (() => click(s))}><title>{`${s.label}: ${s.orders} (${s.pct}%)`}</title></path>
          : <circle key={s.key} r={R} fill={s.color} style={{ cursor }} onClick={click && (() => click(s))}><title>{`${s.label}: ${s.orders} (100%)`}</title></circle>)}
      </svg>
      <div style={{ display: 'flex', flexDirection: 'column', gap: '8px' }}>
        {slices.map(s => (
          <div key={s.key} onClick={click && (() => click(s))}
            style={{ display: 'flex', alignItems: 'center', gap: '10px', color: '#e2e8f0', cursor }}>
            <span style={{ width: '14px', height: '14px', borderRadius: '3px', background: s.color, flexShrink: 0 }} />
            <span>{s.label}</span>
            <span style={{ fontWeight: 600 }}>{s.orders}</span>
            <span style={{ color: '#94a3b8', fontSize: '0.8rem' }}>({s.pct}%)</span>
          </div>
        ))}
      </div>
    </div>
  )
}

const STATUS_LABELS = { 0: 'Orçamento', 1: 'Aberta', 2: 'Em Andamento', 3: 'Aguardando Peças', 4: 'Em Teste', 5: 'Concluído' }
const brl = v => Number(v || 0).toLocaleString('pt-BR', { style: 'currency', currency: 'BRL' })

// Drill-down levels: 0 marcas -> 1 modelos -> 2 carros -> 3 OS (tabela). `path` holds the picks made so far.
const LEVEL_TITLES = [
  () => 'Marcas por OS',
  path => `Modelos de ${path[0].name} por OS`,
  path => `Carros do modelo ${path[1].name} por OS`,
  path => `OS do carro ${path[2].name}`,
]
const LEVEL_HINTS = [
  'Clique numa marca para ver os modelos.',
  'Clique num modelo para ver os carros.',
  'Clique num carro para ver as OS.',
  'Clique numa OS para abri-la.',
]

// 'YYYY-MM-DD HH:mm' -> 'DD/MM/YYYY HH:mm'
function fmtDateTime(v) {
  const m = /^(\d{4})-(\d{2})-(\d{2})(?: (\d{2}:\d{2}))?/.exec(v || '')
  return m ? `${m[3]}/${m[2]}/${m[1]}${m[4] ? ' ' + m[4] : ''}` : ''
}

function carLabel(r) {
  const plate = r.plate || 'Sem placa'
  return r.customer_name ? `${plate} — ${r.customer_name}` : plate
}

function loadLevel(path, fromISO, toISO) {
  switch (path.length) {
    case 0:
      return fetchOrdersByMake(fromISO, toISO)
        .then(rows => rows.map(r => ({ key: `k${r.id_make}`, label: r.make, orders: r.orders, id: r.id_make })))
    case 1:
      return fetchOrdersByModel(path[0].id, fromISO, toISO)
        .then(rows => rows.map(r => ({ key: `m${r.id_model}`, label: r.model, orders: r.orders, id: r.id_model })))
    case 2:
      return fetchOrdersByCar(path[1].id, fromISO, toISO)
        .then(rows => rows.map(r => ({ key: `c${r.id_customer_model}`, label: carLabel(r), orders: r.orders, id: r.id_customer_model, plate: r.plate })))
    default:
      return fetchOrdersOfCar(path[2].id, fromISO, toISO)
  }
}

function OrdersTable({ orders, onOpen }) {
  return (
    <table style={{ maxWidth: '900px' }}>
      <thead>
        <tr><th>OS</th><th>Entrada</th><th>Cliente</th><th>Status</th><th style={{ textAlign: 'right' }}>Valor</th></tr>
      </thead>
      <tbody>
        {orders.map(o => (
          <tr key={o.id_order} onClick={() => onOpen(o.id_order)} style={{ cursor: 'pointer' }} title="Clique para abrir a OS">
            <td style={{ color: '#f97316', fontWeight: 600 }}>#{o.id_order}</td>
            <td>{fmtDateTime(o.date_time_in)}</td>
            <td>{o.customer_name}</td>
            <td>{STATUS_LABELS[o.status] ?? o.status}</td>
            <td style={{ textAlign: 'right' }}>{brl(o.final_amount)}</td>
          </tr>
        ))}
      </tbody>
    </table>
  )
}

export default function GraficosPage() {
  const navigate = useNavigate()
  const [data, setData] = useState(null) // { path, rows } — rows belong to that path
  const [path, setPath] = useState([])   // [{ id, name }] for make, model, car
  const [chartType, setChartType] = useState('bars')
  const [loading, setLoading] = useState(false)
  const [error, setError] = useState(null)

  const period = usePeriod()
  const { fromISO, toISO, ready, invalidRange, hasFilter } = period

  useEffect(() => {
    if (!ready || invalidRange) return
    let cancelled = false
    setLoading(true)
    setError(null)
    loadLevel(path, fromISO, toISO)
      .then(rows => { if (!cancelled) setData({ path, rows }) })
      .catch(err => { if (!cancelled) setError(err.message) })
      .finally(() => { if (!cancelled) setLoading(false) })
    return () => { cancelled = true }
  }, [fromISO, toISO, ready, invalidRange, path])

  const level = path.length
  const rows = data?.path === path ? data.rows : null // never render rows fetched for another level

  function drillInto(item) {
    setPath(p => [...p, { id: item.id, name: item.plate !== undefined ? (item.plate || 'Sem placa') : item.label }])
  }

  async function openOrder(id) {
    try {
      const item = await fetchServiceOrderById(id)
      navigate('/service-orders/edit', { state: { item } })
    } catch (err) {
      setError(err.message)
    }
  }

  const crumbs = ['Marcas', ...path.map(p => p.name)]
  const linkBtn = { background: 'none', border: 'none', padding: 0, color: '#f97316', cursor: 'pointer', font: 'inherit' }

  return (
    <div className="crud-page">
      <div className="crud-toolbar">
        <h2>📈 Gráficos</h2>
      </div>

      <h3 style={{ color: '#e2e8f0', margin: '0 0 6px', display: 'flex', alignItems: 'center', gap: '14px', flexWrap: 'wrap' }}>
        {level > 0 && (
          <button type="button" onClick={() => setPath(p => p.slice(0, -1))} style={{
            padding: '5px 12px', background: 'transparent', border: '1px solid #555', borderRadius: '6px',
            color: '#ccc', cursor: 'pointer', fontSize: '0.85rem', fontWeight: 400,
          }}>← Voltar</button>
        )}
        <span>{LEVEL_TITLES[level](path)}</span>
      </h3>
      {level > 0 && (
        <div style={{ color: '#94a3b8', fontSize: '0.85rem', margin: '0 0 6px' }}>
          {crumbs.map((c, i) => (
            <span key={i}>
              {i > 0 && ' › '}
              {i < crumbs.length - 1
                ? <button type="button" style={linkBtn} onClick={() => setPath(p => p.slice(0, i))}>{c}</button>
                : c}
            </span>
          ))}
        </div>
      )}
      <p style={{ color: '#94a3b8', fontSize: '0.85rem', margin: '0 0 12px' }}>{LEVEL_HINTS[level]}</p>

      {level < 3 && (
        <SegmentedToggle value={chartType} onChange={setChartType} options={[['bars', 'Barras'], ['pie', 'Pizza']]} />
      )}

      <PeriodFilter period={period} loading={loading} />

      {invalidRange && <p className="error">A data início deve ser anterior ou igual à data fim.</p>}
      {error && <p className="error">{error}</p>}

      {rows && (rows.length === 0
        ? <p style={{ color: '#aaa' }}>Nenhuma OS encontrada{hasFilter ? ' para o período informado' : ''}.</p>
        : level === 3
          ? <OrdersTable orders={rows} onOpen={openOrder} />
          : chartType === 'pie'
            ? <PieChart items={rows} onSelect={drillInto} />
            : <BarsChart items={rows} onSelect={drillInto} />
      )}
    </div>
  )
}
