// options: [[value, label], ...]
export default function SegmentedToggle({ value, onChange, options }) {
  return (
    <div style={{ display: 'inline-flex', marginBottom: '16px', border: '1px solid #555', borderRadius: '6px', overflow: 'hidden' }}>
      {options.map(([key, label]) => (
        <button key={key} type="button" onClick={() => onChange(key)} style={{
          padding: '7px 18px', border: 'none', cursor: 'pointer',
          background: value === key ? '#f97316' : 'transparent',
          color: value === key ? '#fff' : '#ccc', fontWeight: value === key ? 600 : 400,
        }}>{label}</button>
      ))}
    </div>
  )
}
