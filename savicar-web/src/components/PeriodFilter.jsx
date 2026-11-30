import { useState, useRef } from 'react'

function maskDate(val) {
  const d = val.replace(/\D/g, '').slice(0, 8)
  let r = d
  if (d.length > 2) r = d.slice(0, 2) + '/' + d.slice(2)
  if (d.length > 4) r = d.slice(0, 2) + '/' + d.slice(2, 4) + '/' + d.slice(4)
  return r
}

function brToISO(br) {
  const d = br.replace(/\D/g, '')
  if (d.length !== 8) return ''
  return `${d.slice(4, 8)}-${d.slice(2, 4)}-${d.slice(0, 2)}`
}

function isoToBR(iso) {
  if (!iso || iso.length < 10) return ''
  const [y, m, d] = iso.split('-')
  return `${d}/${m}/${y}`
}

// State for an optional start/end date period. fromISO / toISO are '' when empty or half-typed;
// `ready` is false while a date is half-typed, so callers keep the last result instead of querying.
export function usePeriod() {
  const [fromDisplay, setFromDisplay] = useState('')
  const [toDisplay, setToDisplay] = useState('')
  const fromISO = brToISO(fromDisplay)
  const toISO = brToISO(toDisplay)
  return {
    fromDisplay, toDisplay, setFromDisplay, setToDisplay,
    fromISO, toISO,
    ready: (fromDisplay === '' || fromISO !== '') && (toDisplay === '' || toISO !== ''),
    invalidRange: !!(fromISO && toISO && fromISO > toISO),
    hasFilter: fromDisplay !== '' || toDisplay !== '',
    clear: () => { setFromDisplay(''); setToDisplay('') },
  }
}

// Data início / Data fim with text mask + native date picker, and a Limpar button. `children` render after them.
export default function PeriodFilter({ period, loading, children }) {
  const fromPickerRef = useRef(null)
  const toPickerRef = useRef(null)
  const { fromDisplay, toDisplay, setFromDisplay, setToDisplay, fromISO, toISO, hasFilter, clear } = period

  return (
    <div style={{ display: 'flex', alignItems: 'center', gap: '12px', marginBottom: '24px', flexWrap: 'wrap' }}>
      <span style={{ color: '#aaa', fontSize: '0.9rem' }}>Data início</span>
      <div className="date-picker-wrapper">
        <input type="text" value={fromDisplay} onChange={e => setFromDisplay(maskDate(e.target.value))}
          placeholder="dd/mm/aaaa" maxLength={10} className="crud-search" style={{ width: '130px' }} />
        <input type="date" ref={fromPickerRef} className="hidden-date-picker" value={fromISO}
          onChange={e => setFromDisplay(isoToBR(e.target.value))} />
        <button type="button" className="btn-calendar" onClick={() => fromPickerRef.current?.showPicker()}>📅</button>
      </div>

      <span style={{ color: '#aaa', fontSize: '0.9rem' }}>Data fim</span>
      <div className="date-picker-wrapper">
        <input type="text" value={toDisplay} onChange={e => setToDisplay(maskDate(e.target.value))}
          placeholder="dd/mm/aaaa" maxLength={10} className="crud-search" style={{ width: '130px' }} />
        <input type="date" ref={toPickerRef} className="hidden-date-picker" value={toISO}
          onChange={e => setToDisplay(isoToBR(e.target.value))} />
        <button type="button" className="btn-calendar" onClick={() => toPickerRef.current?.showPicker()}>📅</button>
      </div>

      <button type="button" onClick={clear} disabled={!hasFilter} style={{
        padding: '7px 16px', background: 'transparent', border: '1px solid #555', borderRadius: '6px',
        color: '#ccc', cursor: hasFilter ? 'pointer' : 'not-allowed', opacity: hasFilter ? 1 : 0.5,
      }}>Limpar</button>

      {children}

      {loading && <span style={{ color: '#aaa', fontSize: '0.9rem' }}>Carregando...</span>}
    </div>
  )
}
