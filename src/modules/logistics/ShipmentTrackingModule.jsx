import React, { useState, useEffect, useCallback } from 'react';
import { api } from '../../api';
import { TabBar, downloadCsv } from '../../components/hrShared';
import { useData, PStatus, Notice, Modal, KV, Grid, FormField, btn, inputStyle, fmtDate, fmtTime, cell, headCell, tableStyle, todayISO } from '../procurement/procShared';

const EV = {
  ready: '📦 Barang siap', planned: '🗓️ Masuk rencana', approved: '✅ Rencana disetujui', departed: '🚚 Berangkat', checkpoint: '📍 Checkpoint', delay: '⏰ Keterlambatan',
  incident: '⚠️ Kejadian', arrived: '🏁 Tiba di tujuan', delivered: '📬 Diterima', failed: '❌ Gagal kirim', eta_updated: '🔄 ETA diperbarui', cancelled: '🚫 Dibatalkan',
};
const SRC = { manual: 'Manual', gps: 'GPS', app: 'Aplikasi', carrier: 'Carrier' };

function DelayBadge({ d }) {
  if (!d?.delayed) return <span style={{ color: '#155724' }}>Tepat jadwal</span>;
  const label = { eta_lewat: 'ETA terlewat', melewati_kebutuhan: 'Belum berangkat', terlambat_tiba: 'Tiba terlambat' }[d.kind] || 'Terlambat';
  return <span style={{ color: '#a71d2a', fontWeight: 'bold' }}>⚠ {label} {d.days} hari</span>;
}

export default function ShipmentTrackingModule() {
  const [tab, setTab] = useState('track');
  const [openId, setOpenId] = useState(null);
  return (
    <div>
      <h2 style={{ marginTop: 0 }}>📍 Shipment Tracking</h2>
      <p style={{ color: '#666' }}>Pantau status pengiriman dari keberangkatan hingga diterima, bandingkan progres dengan jadwal, dan catat bukti serah terima.</p>
      <TabBar tabs={[['track', 'Pelacakan'], ['alerts', 'Peringatan keterlambatan'], ['report', 'Laporan ketepatan waktu']]} value={tab} onChange={setTab} />
      {tab === 'track' && <Track openId={openId} setOpenId={setOpenId} />}
      {tab === 'alerts' && <Alerts onOpen={(id) => { setOpenId(id); setTab('track'); }} />}
      {tab === 'report' && <Report />}
    </div>
  );
}

function Track({ openId, setOpenId }) {
  const ships = useData('/shipments');
  const [msg, setMsg] = useState(null);
  const [filter, setFilter] = useState('active');
  const [code, setCode] = useState('');
  const [detail, setDetail] = useState(null);
  const ok = (text) => setMsg({ type: 'ok', text });
  const err = (text) => setMsg({ type: 'err', text });
  const load = useCallback(async (id) => { try { setDetail(await api.get(`/shipments/${id}`)); } catch (e) { setMsg({ type: 'err', text: e.message }); } }, []);
  useEffect(() => { if (openId) { load(openId); setOpenId(null); } }, [openId, load, setOpenId]);
  const lookup = async () => {
    try { const s = await api.get(`/shipments/track/${encodeURIComponent(code.trim())}`); setDetail(s); setMsg(null); } catch (e) { err(e.message); }
  };
  const reload = async (id, text) => { await ships.reload(); await load(id); if (text) ok(text); };
  const rows = ships.data.filter((s) => {
    if (filter === 'active') return ['approved', 'in_transit'].includes(s.status);
    if (filter === 'delayed') return s.delay?.delayed && !['delivered', 'failed', 'cancelled'].includes(s.status);
    return !filter || s.status === filter;
  });
  return (
    <div>
      <Notice msg={msg} onClose={() => setMsg(null)} />
      {ships.error && <Notice msg={{ type: 'err', text: ships.error }} onClose={() => {}} />}
      <div style={{ display: 'flex', gap: '8px', flexWrap: 'wrap', marginBottom: '10px' }}>
        <select value={filter} onChange={(e) => setFilter(e.target.value)} style={{ padding: '6px' }} data-testid="track-filter">
          <option value="active">Aktif (disetujui & dalam perjalanan)</option><option value="delayed">Terlambat</option><option value="">Semua</option>
          {['planned', 'in_transit', 'delivered', 'failed'].map((s) => <option key={s} value={s}>{s}</option>)}
        </select>
        <input placeholder="Cari kode tracking (TRK-…)" value={code} onChange={(e) => setCode(e.target.value)} style={{ padding: '6px', minWidth: '220px' }} data-testid="track-code" />
        <button onClick={lookup} disabled={!code.trim()} style={btn('#17a2b8')}>Lacak</button>
      </div>
      <div style={{ overflowX: 'auto' }}>
        <table style={tableStyle}>
          <thead><tr>{['No.', 'Tracking', 'Customer', 'Tujuan', 'Carrier', 'Status', 'ETA', 'Lokasi terakhir', 'Jadwal', ''].map((h) => <th key={h} style={headCell}>{h}</th>)}</tr></thead>
          <tbody>
            {rows.map((s) => (
              <tr key={s.id} data-testid={`trk-row-${s.shipmentNumber}`}>
                <td style={cell}><b>{s.shipmentNumber}</b></td><td style={cell}>{s.trackingCode}</td><td style={cell}>{s.customerName}</td><td style={cell}>{s.destCity}</td>
                <td style={cell}>{s.carrierName || '-'}</td><td style={cell}><PStatus status={s.status} /></td><td style={cell}>{s.eta ? fmtDate(s.eta) : '-'}</td>
                <td style={cell}>{s.lastLocation || '-'}</td><td style={cell}><DelayBadge d={s.delay} /></td>
                <td style={cell}><button onClick={() => load(s.id)} style={btn('#17a2b8')}>Lacak</button></td>
              </tr>
            ))}
            {rows.length === 0 && <tr><td colSpan={10} style={{ ...cell, textAlign: 'center', color: '#888' }}>Tidak ada pengiriman pada filter ini.</td></tr>}
          </tbody>
        </table>
      </div>
      {detail && <TrackDetail s={detail} onClose={() => setDetail(null)} onChanged={(t) => reload(detail.id, t)} onError={err} />}
    </div>
  );
}

function TrackDetail({ s, onClose, onChanged, onError }) {
  const [busy, setBusy] = useState(false);
  const [ev, setEv] = useState({ type: 'checkpoint', location: '', lat: '', lng: '', note: '', source: 'manual', newEta: '' });
  const [eta, setEta] = useState({ eta: s.eta || '', reason: '' });
  const [dv, setDv] = useState({ receiverName: '', receivedDate: todayISO(), condition: 'good', note: '', proofRef: '' });
  const live = ['approved', 'in_transit'].includes(s.status);
  const run = async (fn, text) => { setBusy(true); try { await fn(); await onChanged(text); } catch (e) { onError(e.message); } finally { setBusy(false); } };
  const post = (path, body, text) => run(() => api.post(`/shipments/${s.id}${path}`, body), text);
  return (
    <Modal title={`Pelacakan ${s.shipmentNumber} · ${s.trackingCode}`} onClose={onClose} width={1000}>
      <Grid>
        <KV label="Status"><PStatus status={s.status} /></KV><KV label="Jadwal"><DelayBadge d={s.delay} /></KV><KV label="ETA">{s.eta ? fmtDate(s.eta) : '-'}</KV>
        <KV label="Jadwal tiba rencana">{s.plannedArrival ? fmtDate(s.plannedArrival) : '-'}</KV><KV label="Tanggal dibutuhkan">{fmtDate(s.requiredDate)}</KV><KV label="Lokasi terakhir">{s.lastLocation}</KV>
        <KV label="Customer">{s.customerName}</KV><KV label="Tujuan">{s.destAddress}, {s.destCity}</KV><KV label="Carrier">{s.carrierName}</KV>
      </Grid>
      {s.pod && (
        <div style={{ background: '#f1fbf3', padding: '8px 12px', borderRadius: '6px', margin: '6px 0' }}>
          <b>Bukti serah terima</b>: diterima oleh {s.pod.receiverName} pada {fmtDate(s.pod.receivedDate)} — kondisi {s.pod.condition}{s.pod.proofRef ? ` — bukti: ${s.pod.proofRef}` : ''}{s.pod.note ? ` — ${s.pod.note}` : ''}
        </div>
      )}
      <b>Histori perjalanan</b>
      <div style={{ borderLeft: '3px solid #17a2b8', margin: '6px 0 12px 8px', paddingLeft: '12px' }} data-testid="timeline">
        {[...(s.events || [])].reverse().map((e, i) => (
          <div key={i} style={{ marginBottom: '8px', fontSize: '13px' }}>
            <b>{EV[e.type] || e.type}</b> <span style={{ color: '#777' }}>· {fmtTime(e.at)} · {SRC[e.source] || e.source}{e.by ? ` · ${e.by}` : ''}</span>
            {e.location ? <div>📍 {e.location}{e.lat ? ` (${e.lat}, ${e.lng})` : ''}</div> : null}
            {e.note ? <div>{e.note}</div> : null}
          </div>
        ))}
      </div>
      {(s.etaHistory || []).length > 0 && (
        <div style={{ fontSize: '12px', color: '#555', marginBottom: '8px' }}>
          Riwayat ETA: {s.etaHistory.map((h) => `${h.from ? fmtDate(h.from) : '-'} → ${fmtDate(h.to)} (${h.reason})`).join(' | ')}
        </div>
      )}
      {live && (
        <div style={{ background: '#f9f9f9', padding: '10px', borderRadius: '6px', margin: '8px 0' }}>
          <b>Update status / lokasi</b>
          <Grid>
            <FormField label="Jenis" basis="14%"><select value={ev.type} onChange={(e) => setEv({ ...ev, type: e.target.value })} style={inputStyle} data-testid="ev-type"><option value="checkpoint">Checkpoint</option><option value="delay">Keterlambatan</option><option value="incident">Kejadian</option><option value="arrived">Tiba di tujuan</option></select></FormField>
            <FormField label="Lokasi" basis="20%"><input value={ev.location} onChange={(e) => setEv({ ...ev, location: e.target.value })} style={inputStyle} data-testid="ev-location" /></FormField>
            <FormField label="Lat" basis="9%"><input type="number" step="any" value={ev.lat} onChange={(e) => setEv({ ...ev, lat: e.target.value })} style={inputStyle} /></FormField>
            <FormField label="Lng" basis="9%"><input type="number" step="any" value={ev.lng} onChange={(e) => setEv({ ...ev, lng: e.target.value })} style={inputStyle} /></FormField>
            <FormField label="Sumber" basis="12%"><select value={ev.source} onChange={(e) => setEv({ ...ev, source: e.target.value })} style={inputStyle}>{Object.entries(SRC).map(([k, v]) => <option key={k} value={k}>{v}</option>)}</select></FormField>
            <FormField label="ETA baru (opsional)" basis="14%"><input type="date" value={ev.newEta} onChange={(e) => setEv({ ...ev, newEta: e.target.value })} style={inputStyle} /></FormField>
            <FormField label="Keterangan (wajib untuk keterlambatan/kejadian)" basis="100%"><input value={ev.note} onChange={(e) => setEv({ ...ev, note: e.target.value })} style={inputStyle} data-testid="ev-note" /></FormField>
          </Grid>
          <button disabled={busy} onClick={() => post('/events', { ...ev, lat: Number(ev.lat || 0), lng: Number(ev.lng || 0) }, 'Event pelacakan dicatat.')} style={btn('#17a2b8')} data-testid="add-event">Catat event</button>
        </div>
      )}
      {['planned', 'approved', 'in_transit'].includes(s.status) && (
        <div style={{ background: '#fffaf0', padding: '10px', borderRadius: '6px', margin: '8px 0' }}>
          <b>Perbarui estimasi kedatangan (ETA)</b>
          <Grid>
            <FormField label="ETA baru" basis="16%"><input type="date" value={eta.eta} onChange={(e) => setEta({ ...eta, eta: e.target.value })} style={inputStyle} data-testid="eta-new" /></FormField>
            <FormField label="Alasan (hasil investigasi) *" basis="55%"><input value={eta.reason} onChange={(e) => setEta({ ...eta, reason: e.target.value })} style={inputStyle} data-testid="eta-reason" /></FormField>
          </Grid>
          <button disabled={busy || !eta.eta || !eta.reason.trim()} onClick={() => post('/eta', eta, 'ETA diperbarui.')} style={btn('#ffc107', '#000')} data-testid="save-eta">Simpan ETA</button>
        </div>
      )}
      {s.status === 'in_transit' && (
        <div style={{ background: '#f6fff6', padding: '10px', borderRadius: '6px', margin: '8px 0' }}>
          <b>Konfirmasi penerimaan oleh penerima</b>
          <Grid>
            <FormField label="Nama penerima *" basis="22%"><input value={dv.receiverName} onChange={(e) => setDv({ ...dv, receiverName: e.target.value })} style={inputStyle} data-testid="dv-name" /></FormField>
            <FormField label="Tgl terima" basis="15%"><input type="date" max={todayISO()} value={dv.receivedDate} onChange={(e) => setDv({ ...dv, receivedDate: e.target.value })} style={inputStyle} /></FormField>
            <FormField label="Kondisi" basis="14%"><select value={dv.condition} onChange={(e) => setDv({ ...dv, condition: e.target.value })} style={inputStyle} data-testid="dv-cond"><option value="good">Baik</option><option value="partial">Sebagian</option><option value="damaged">Rusak</option></select></FormField>
            <FormField label="No./tautan bukti serah terima" basis="25%"><input value={dv.proofRef} onChange={(e) => setDv({ ...dv, proofRef: e.target.value })} style={inputStyle} /></FormField>
            <FormField label="Catatan (wajib bila sebagian/rusak)" basis="100%"><input value={dv.note} onChange={(e) => setDv({ ...dv, note: e.target.value })} style={inputStyle} /></FormField>
          </Grid>
          <button disabled={busy || !dv.receiverName.trim()} onClick={() => post('/deliver', dv, 'Penerimaan dikonfirmasi; bukti serah terima dicatat.')} style={btn('#28a745')} data-testid="deliver-btn">Konfirmasi diterima</button>
          <button disabled={busy} onClick={() => { const n = window.prompt('Alasan pengiriman gagal (wajib):'); if (n && n.trim()) post('/fail', { note: n }, 'Pengiriman ditandai gagal.'); }} style={btn('#dc3545')}>Tandai gagal</button>
        </div>
      )}
    </Modal>
  );
}

function Alerts({ onOpen }) {
  const a = useData('/logistics/tracking/alerts');
  return (
    <div style={{ overflowX: 'auto' }}>
      {a.error && <Notice msg={{ type: 'err', text: a.error }} onClose={() => {}} />}
      <table style={tableStyle}>
        <thead><tr>{['Terlambat', 'Pengiriman', 'Customer', 'Tujuan', 'Status', 'Pesan', ''].map((h) => <th key={h} style={headCell}>{h}</th>)}</tr></thead>
        <tbody>
          {a.data.map((x) => (
            <tr key={x.id} data-testid={`alert-${x.shipmentNumber}`}>
              <td style={{ ...cell, color: '#a71d2a' }}><b>{x.delayDays} hari</b></td><td style={cell}><b>{x.shipmentNumber}</b><div style={{ fontSize: '11px' }}>{x.trackingCode}</div></td>
              <td style={cell}>{x.customerName}</td><td style={cell}>{x.destCity}</td><td style={cell}><PStatus status={x.status} /></td><td style={cell}>{x.message}</td>
              <td style={cell}><button onClick={() => onOpen(x.id)} style={btn('#17a2b8')}>Investigasi</button></td>
            </tr>
          ))}
          {a.data.length === 0 && <tr><td colSpan={7} style={{ ...cell, textAlign: 'center', color: '#155724' }}>✅ Tidak ada pengiriman yang menyimpang dari jadwal.</td></tr>}
        </tbody>
      </table>
    </div>
  );
}

function Report() {
  const [from, setFrom] = useState('');
  const [to, setTo] = useState('');
  const [rep, setRep] = useState(null);
  const [error, setError] = useState('');
  const load = useCallback(async () => {
    try { setRep(await api.get(`/logistics/tracking/delay-report?from=${from}&to=${to}`)); setError(''); } catch (e) { setError(e.message); }
  }, [from, to]);
  useEffect(() => { load(); }, [load]);
  const exportCsv = () => rep && downloadCsv(`ketepatan-pengiriman-${rep.from}_${rep.to}.csv`, [
    ['Pengiriman', 'Customer', 'Kota', 'Carrier', 'Target', 'Diterima', 'Terlambat (hari)', 'Event hambatan', 'Kondisi'],
    ...rep.rows.map((r) => [r.shipmentNumber, r.customerName, r.destCity, r.carrierName, r.target, r.deliveredDate, r.lateDays, r.delayEvents, r.condition]),
  ]);
  return (
    <div>
      <div style={{ display: 'flex', gap: '8px', alignItems: 'center', marginBottom: '10px' }}>
        <label>Dari <input type="date" value={from} onChange={(e) => setFrom(e.target.value)} style={{ padding: '5px' }} /></label>
        <label>Sampai <input type="date" value={to} onChange={(e) => setTo(e.target.value)} style={{ padding: '5px' }} /></label>
        <span style={{ fontSize: '12px', color: '#777' }}>(kosong = 90 hari terakhir)</span>
        <button onClick={exportCsv} style={btn('#6c757d')} disabled={!rep}>Ekspor CSV</button>
      </div>
      {error && <Notice msg={{ type: 'err', text: error }} onClose={() => setError('')} />}
      {rep && (
        <>
          <Grid>
            <KV label="Pengiriman diterima">{rep.summary.delivered}</KV><KV label="Tepat waktu"><b>{rep.summary.onTimeRate}%</b> ({rep.summary.onTime})</KV>
            <KV label="Terlambat">{rep.summary.late} (rata-rata {rep.summary.avgLateDays} hari)</KV><KV label="Gagal kirim">{rep.summary.failed}</KV><KV label="Sedang terlambat">{rep.summary.currentlyDelayed}</KV>
          </Grid>
          <div style={{ overflowX: 'auto' }}>
            <table style={tableStyle}>
              <thead><tr>{['Pengiriman', 'Customer', 'Kota', 'Carrier', 'Target', 'Diterima', 'Terlambat', 'Event hambatan', 'Kondisi'].map((h) => <th key={h} style={headCell}>{h}</th>)}</tr></thead>
              <tbody>
                {rep.rows.map((r) => (
                  <tr key={r.shipmentNumber}><td style={cell}><b>{r.shipmentNumber}</b></td><td style={cell}>{r.customerName}</td><td style={cell}>{r.destCity}</td><td style={cell}>{r.carrierName || '-'}</td>
                    <td style={cell}>{fmtDate(r.target)}</td><td style={cell}>{fmtDate(r.deliveredDate)}</td><td style={{ ...cell, color: r.lateDays > 0 ? '#a71d2a' : '#155724' }}>{r.lateDays > 0 ? `${r.lateDays} hari` : 'Tepat waktu'}</td>
                    <td style={cell}>{r.delayEvents}</td><td style={cell}>{r.condition || '-'}</td></tr>
                ))}
                {rep.rows.length === 0 && <tr><td colSpan={9} style={{ ...cell, textAlign: 'center', color: '#888' }}>Belum ada pengiriman diterima pada periode ini.</td></tr>}
              </tbody>
            </table>
          </div>
          {rep.byCity.length > 0 && <p style={{ fontSize: '13px' }}>Keterlambatan per kota: {rep.byCity.map((c) => `${c.city} ${c.late}/${c.total}`).join(' · ')}</p>}
        </>
      )}
    </div>
  );
}
