import React, { useState } from 'react';
import { api } from '../../api';
import { TabBar, downloadCsv } from '../../components/hrShared';
import { useData, PStatus, Notice, Grid, KV, btn, inputStyle, fmtDate, fmtTime, cell, headCell, tableStyle } from '../procurement/procShared';
import { useInvRef, saveParam, TRACK_LABEL, SERIAL_LABEL } from './invShared';

export default function LotSerialModule() {
  const [tab, setTab] = useState('cfg');
  return (
    <div>
      <h2 style={{ marginTop: 0 }}>🏷️ Lot/Batch & Serial Number</h2>
      <p style={{ color: '#666' }}>Konfigurasi pelacakan per material, histori batch/serial, status karantina/recall, dan penelusuran barang terdampak.</p>
      <TabBar tabs={[['cfg', 'Konfigurasi material'], ['lots', 'Batch'], ['serials', 'Serial number'], ['trace', 'Ketertelusuran & recall'], ['alerts', 'Peringatan']]} value={tab} onChange={setTab} />
      {tab === 'cfg' && <Config />}
      {tab === 'lots' && <Lots />}
      {tab === 'serials' && <Serials />}
      {tab === 'trace' && <Trace />}
      {tab === 'alerts' && <Alerts />}
    </div>
  );
}

function Config() {
  const params = useData('/inventory/params');
  const [msg, setMsg] = useState(null);
  const change = async (row, trackingType) => {
    try { await saveParam(row, { trackingType }); await params.reload(); setMsg({ type: 'ok', text: `${row.name}: pelacakan diubah ke ${TRACK_LABEL[trackingType]}.` }); } catch (e) { setMsg({ type: 'err', text: e.message }); }
  };
  return (
    <div>
      <Notice msg={msg} onClose={() => setMsg(null)} />
      <p style={{ fontSize: '12px', color: '#666' }}>Jenis pelacakan hanya dapat diubah saat tidak ada saldo stok di gudang untuk material tersebut.</p>
      <table style={tableStyle}>
        <thead><tr>{['Material', 'SKU', 'Jenis', 'Stok', 'Pelacakan'].map((h) => <th key={h} style={headCell}>{h}</th>)}</tr></thead>
        <tbody>
          {params.data.map((r) => (
            <tr key={r.productId} data-testid={`cfg-${r.name}`}>
              <td style={cell}><b>{r.name}</b></td><td style={cell}>{r.sku}</td><td style={cell}>{r.productType}</td><td style={cell}>{r.stock}</td>
              <td style={cell}><select value={r.trackingType} onChange={(e) => change(r, e.target.value)} style={inputStyle} data-testid={`track-${r.name}`}>{Object.entries(TRACK_LABEL).map(([k, v]) => <option key={k} value={k}>{v}</option>)}</select></td>
            </tr>
          ))}
          {params.data.length === 0 && <tr><td colSpan={5} style={{ ...cell, textAlign: 'center', color: '#888' }}>Belum ada material.</td></tr>}
        </tbody>
      </table>
    </div>
  );
}

function Lots() {
  const ref = useInvRef();
  const [pid, setPid] = useState('');
  const lots = useData(`/inventory/lots${pid ? `?productId=${pid}` : ''}`);
  const [msg, setMsg] = useState(null);
  const setStatus = async (l, status) => {
    const n = window.prompt(`Alasan mengubah status batch ${l.lotNo} menjadi ${status} (wajib):`);
    if (!n || !n.trim()) return;
    try { await api.post(`/inventory/lots/${l.id}/status`, { status, note: n }); await lots.reload(); setMsg({ type: 'ok', text: 'Status batch diperbarui.' }); } catch (e) { setMsg({ type: 'err', text: e.message }); }
  };
  const col = { ok: '#155724', expiring: '#856404', expired: '#a71d2a' };
  return (
    <div>
      <Notice msg={msg} onClose={() => setMsg(null)} />
      <select value={pid} onChange={(e) => setPid(e.target.value)} style={{ padding: '6px', marginBottom: '8px', minWidth: '260px' }} data-testid="lot-prod"><option value="">Semua material</option>{ref.products.map((p) => <option key={p.id} value={p.id}>{p.name}</option>)}</select>
      <div style={{ overflowX: 'auto' }}>
        <table style={tableStyle}>
          <thead><tr>{['Material', 'Batch', 'Pemasok', 'Diterima', 'Produksi', 'Kedaluwarsa', 'Sisa', 'Status', 'Referensi awal', ''].map((h) => <th key={h} style={headCell}>{h}</th>)}</tr></thead>
          <tbody>
            {lots.data.map((l) => (
              <tr key={l.id} data-testid={`lot-${l.lotNo}`}>
                <td style={cell}>{l.productName}</td><td style={cell}><b>{l.lotNo}</b></td><td style={cell}>{l.supplier || '-'}</td><td style={cell}>{l.receivedDate ? fmtDate(l.receivedDate) : '-'}</td><td style={cell}>{l.mfgDate ? fmtDate(l.mfgDate) : '-'}</td>
                <td style={{ ...cell, color: col[l.expiryState] || '#333' }}>{l.expiryDate ? `${fmtDate(l.expiryDate)} (${l.daysToExpiry} hari)` : '-'}</td><td style={cell}><b>{l.onHand}</b></td>
                <td style={cell}><PStatus status={l.status || 'active'} /></td><td style={cell}>{l.firstRef || '-'}</td>
                <td style={cell}>
                  {l.status !== 'quarantine' && <button onClick={() => setStatus(l, 'quarantine')} style={btn('#ffc107', '#000')} data-testid={`quarantine-${l.lotNo}`}>Karantina</button>}
                  {l.status !== 'recalled' && <button onClick={() => setStatus(l, 'recalled')} style={btn('#dc3545')} data-testid={`recall-${l.lotNo}`}>Recall</button>}
                  {l.status && l.status !== 'active' && <button onClick={() => setStatus(l, 'active')} style={btn('#28a745')}>Aktifkan</button>}
                </td>
              </tr>
            ))}
            {lots.data.length === 0 && <tr><td colSpan={10} style={{ ...cell, textAlign: 'center', color: '#888' }}>Belum ada batch. Batch terbentuk saat penerimaan/penempatan material berpelacakan batch.</td></tr>}
          </tbody>
        </table>
      </div>
    </div>
  );
}

function Serials() {
  const ref = useInvRef();
  const [f, setF] = useState({ productId: '', status: '' });
  const ser = useData(`/inventory/serials?productId=${f.productId}&status=${f.status}`);
  return (
    <div>
      <div style={{ display: 'flex', gap: '8px', marginBottom: '8px' }}>
        <select value={f.productId} onChange={(e) => setF({ ...f, productId: e.target.value })} style={{ padding: '6px', minWidth: '240px' }}><option value="">Semua material</option>{ref.products.map((p) => <option key={p.id} value={p.id}>{p.name}</option>)}</select>
        <select value={f.status} onChange={(e) => setF({ ...f, status: e.target.value })} style={{ padding: '6px' }}><option value="">Semua status</option>{Object.entries(SERIAL_LABEL).map(([k, v]) => <option key={k} value={k}>{v}</option>)}</select>
      </div>
      <table style={tableStyle}>
        <thead><tr>{['Serial', 'Material', 'Status', 'Lokasi', 'Pemasok', 'Garansi s.d.', 'Keluar ke', 'Diterima'].map((h) => <th key={h} style={headCell}>{h}</th>)}</tr></thead>
        <tbody>
          {ser.data.map((s) => (
            <tr key={s.id} data-testid={`serial-${s.serialNo}`}>
              <td style={cell}><b>{s.serialNo}</b></td><td style={cell}>{s.productName}</td><td style={cell}>{SERIAL_LABEL[s.status] || s.status}</td>
              <td style={cell}>{s.warehouseName ? `${s.warehouseName} / ${s.binCode || '-'}` : '-'}</td><td style={cell}>{s.supplier || '-'}</td><td style={cell}>{s.warrantyUntil ? fmtDate(s.warrantyUntil) : '-'}</td>
              <td style={cell}>{s.issuedTo ? `${s.issuedTo} (${s.issuedRef || ''})` : '-'}</td><td style={cell}>{s.receivedDate ? fmtDate(s.receivedDate) : '-'}</td>
            </tr>
          ))}
          {ser.data.length === 0 && <tr><td colSpan={8} style={{ ...cell, textAlign: 'center', color: '#888' }}>Belum ada nomor serial.</td></tr>}
        </tbody>
      </table>
    </div>
  );
}

function Trace() {
  const ref = useInvRef();
  const [f, setF] = useState({ productId: '', kind: 'lot', value: '' });
  const [res, setRes] = useState(null);
  const [error, setError] = useState('');
  const go = async () => {
    try { setRes(await api.get(`/inventory/traceability?productId=${f.productId}&${f.kind === 'lot' ? 'lotNo' : 'serialNo'}=${encodeURIComponent(f.value.trim())}`)); setError(''); } catch (e) { setError(e.message); setRes(null); }
  };
  const exportAffected = () => res && downloadCsv(`barang-terdampak-${res.lotNo || res.serialNo}.csv`, [
    ['Tanggal', 'Jenis', 'Referensi', 'Pihak penerima', 'Gudang', 'Qty'], ...res.affectedOutbound.map((a) => [a.date, a.type, a.ref, a.partner, a.warehouse, -a.qty]),
  ]);
  return (
    <div>
      <div style={{ display: 'flex', gap: '8px', flexWrap: 'wrap', marginBottom: '8px' }}>
        <select value={f.productId} onChange={(e) => setF({ ...f, productId: e.target.value })} style={{ padding: '6px', minWidth: '240px' }} data-testid="trace-prod"><option value="">— pilih material —</option>{ref.products.map((p) => <option key={p.id} value={p.id}>{p.name}</option>)}</select>
        <select value={f.kind} onChange={(e) => setF({ ...f, kind: e.target.value })} style={{ padding: '6px' }} data-testid="trace-kind"><option value="lot">Nomor batch</option><option value="serial">Nomor serial</option></select>
        <input placeholder="nomor…" value={f.value} onChange={(e) => setF({ ...f, value: e.target.value })} style={{ padding: '6px' }} data-testid="trace-value" />
        <button disabled={!f.productId || !f.value.trim()} onClick={go} style={btn('#17a2b8')} data-testid="trace-go">Telusuri</button>
      </div>
      {error && <Notice msg={{ type: 'err', text: error }} onClose={() => setError('')} />}
      {res && (
        <div data-testid="trace-result">
          <Grid>
            <KV label="Material">{res.productName}</KV><KV label={res.serialNo ? 'Serial' : 'Batch'}>{res.serialNo || res.lotNo}</KV>
            {res.lot && <><KV label="Status batch"><PStatus status={res.lot.status || 'active'} /></KV><KV label="Pemasok">{res.lot.supplier}</KV><KV label="Kedaluwarsa">{res.lot.expiryDate ? fmtDate(res.lot.expiryDate) : '-'}</KV><KV label="Sisa stok"><b>{res.remainingQty}</b></KV></>}
            {res.serial && <><KV label="Status">{SERIAL_LABEL[res.serial.status] || res.serial.status}</KV><KV label="Lokasi">{res.serial.warehouseName ? `${res.serial.warehouseName} / ${res.serial.binCode}` : '-'}</KV><KV label="Keluar ke">{res.serial.issuedTo}</KV></>}
            <KV label="Total masuk / keluar">{res.totalIn} / {res.totalOut}</KV>
          </Grid>
          {res.currentLocations?.length > 0 && <p style={{ fontSize: '13px' }}>Lokasi saat ini: {res.currentLocations.map((l) => `${l.warehouse} / ${l.bin || '-'}: ${l.qty}`).join(' · ')}</p>}
          <h4 style={{ marginBottom: '4px' }}>Barang terdampak (sudah keluar) <button onClick={exportAffected} style={btn('#6c757d')}>Ekspor CSV</button></h4>
          <table style={tableStyle}>
            <thead><tr>{['Tanggal', 'Jenis', 'Referensi', 'Penerima', 'Gudang', 'Qty'].map((h) => <th key={h} style={headCell}>{h}</th>)}</tr></thead>
            <tbody>
              {res.affectedOutbound.map((a, i) => <tr key={i} data-testid={`affected-${i}`}><td style={cell}>{fmtDate(a.date)}</td><td style={cell}>{a.type}</td><td style={cell}>{a.ref}</td><td style={cell}>{a.partner || '-'}</td><td style={cell}>{a.warehouse || '-'}</td><td style={cell}>{-a.qty}</td></tr>)}
              {res.affectedOutbound.length === 0 && <tr><td colSpan={6} style={{ ...cell, textAlign: 'center', color: '#155724' }}>Belum ada barang keluar dari batch/serial ini.</td></tr>}
            </tbody>
          </table>
          {(res.transfers || []).length > 0 && <p style={{ fontSize: '13px' }}>Transfer terkait: {res.transfers.map((t) => `${t.transferNumber} (${t.from} → ${t.to}, ${t.status})`).join(' · ')}</p>}
          <h4 style={{ marginBottom: '4px' }}>Histori lengkap</h4>
          <table style={tableStyle}>
            <thead><tr>{['Tanggal', 'Jenis', 'Alasan', 'Referensi', 'Pihak', 'Gudang / bin', 'Qty'].map((h) => <th key={h} style={headCell}>{h}</th>)}</tr></thead>
            <tbody>{res.history.map((h, i) => <tr key={i}><td style={cell}>{fmtDate(h.date)}</td><td style={cell}>{h.type}</td><td style={cell}>{h.reason}</td><td style={cell}>{h.ref}</td><td style={cell}>{h.partner || '-'}</td><td style={cell}>{h.warehouse || '-'} / {h.bin || '-'}</td><td style={{ ...cell, color: h.qty > 0 ? '#155724' : '#a71d2a' }}>{h.qty}</td></tr>)}</tbody>
          </table>
          {res.lot?.history?.length > 0 && <p style={{ fontSize: '12px', color: '#555' }}>Perubahan status: {res.lot.history.map((h) => `${fmtTime(h.at)} ${h.from}→${h.to} (${h.note})`).join(' | ')}</p>}
        </div>
      )}
    </div>
  );
}

function Alerts() {
  const a = useData('/inventory/lot-alerts');
  const label = { lot_expired: 'Kedaluwarsa', lot_expiring: 'Segera kedaluwarsa', lot_quarantine: 'Karantina', lot_recalled: 'Recall' };
  return (
    <div style={{ overflowX: 'auto' }}>
      {a.error && <Notice msg={{ type: 'err', text: a.error }} onClose={() => {}} />}
      <table style={tableStyle}>
        <thead><tr>{['Tingkat', 'Peringatan', 'Material', 'Batch', 'Kedaluwarsa', 'Sisa stok', 'Keterangan'].map((h) => <th key={h} style={headCell}>{h}</th>)}</tr></thead>
        <tbody>
          {a.data.map((x) => <tr key={x.lotId} data-testid={`lot-alert-${x.lotNo}`}><td style={cell}><PStatus status={x.severity} /></td><td style={cell}>{label[x.kind]}</td><td style={cell}>{x.productName}</td><td style={cell}><b>{x.lotNo}</b></td><td style={cell}>{x.expiryDate ? fmtDate(x.expiryDate) : '-'}</td><td style={cell}>{x.qty}</td><td style={cell}>{x.detail}</td></tr>)}
          {a.data.length === 0 && <tr><td colSpan={7} style={{ ...cell, textAlign: 'center', color: '#155724' }}>✅ Tidak ada batch yang perlu ditindaklanjuti.</td></tr>}
        </tbody>
      </table>
    </div>
  );
}
