import React, { useState, useEffect } from 'react';
import { api } from '../../api';
import { TabBar } from '../../components/hrShared';
import {
  useData, PStatus, Notice, Modal, KV, Grid, FormField, HistoryTable, btn, inputStyle, rupiah, fmtDate, fmtTime, cell, headCell, tableStyle,
} from '../procurement/procShared';

const MODES = { road: 'Darat', sea: 'Laut', air: 'Udara', rail: 'Kereta', courier: 'Kurir' };
const INC = { delay: 'Keterlambatan', breakdown: 'Kendaraan rusak', accident: 'Kecelakaan', traffic: 'Kemacetan', weather: 'Cuaca', other: 'Lainnya' };

export default function TransportModule() {
  const [tab, setTab] = useState('orders');
  return (
    <div>
      <h2 style={{ marginTop: 0 }}>🛣️ Transportation Management</h2>
      <p style={{ color: '#666' }}>Pilih moda & carrier/armada, bandingkan biaya-kapasitas-SLA, terbitkan dokumen perjalanan, pantau hambatan, lalu rekonsiliasi biaya aktual.</p>
      <TabBar tabs={[['orders', 'Transport order'], ['carriers', 'Carrier & tarif'], ['perf', 'Performa pengiriman']]} value={tab} onChange={setTab} />
      {tab === 'orders' && <Orders />}
      {tab === 'carriers' && <Carriers />}
      {tab === 'perf' && <Performance />}
    </div>
  );
}

function printDoc(to) {
  const d = to.documents || {};
  const rows = (d.shipments || []).map((s) => `<tr><td>${s.shipmentNumber}<br/><small>${s.trackingCode}</small></td><td>${s.customerName}<br/>${s.destAddress}, ${s.destCity}</td><td>${(s.items || []).map((i) => `${i.name} × ${i.qty}`).join('<br/>')}</td><td>${s.totalWeightKg} kg</td><td style="width:90px"></td></tr>`).join('');
  const w = window.open('', '_blank');
  if (!w) { window.alert('Izinkan pop-up untuk mencetak dokumen.'); return; }
  w.document.write(`<html><head><title>${d.number}</title><style>body{font-family:Arial;padding:24px}table{width:100%;border-collapse:collapse}td,th{border:1px solid #999;padding:6px;font-size:13px;vertical-align:top}</style></head><body>
  <h2>SURAT JALAN ${d.number}</h2><p>Transport Order: <b>${to.orderNumber}</b> · Rencana: ${to.planNumber}<br/>Moda: ${MODES[to.mode] || to.mode} · ${to.assignType === 'own_fleet' ? `Armada ${to.vehiclePlate}` : `Carrier ${to.carrierName}`} · Pengemudi: ${to.driverName || '-'}<br/>
  Berangkat: ${to.plannedDepartDate} · Estimasi tiba: ${to.plannedArrivalDate}</p>
  <table><thead><tr><th>Pengiriman</th><th>Penerima & alamat</th><th>Barang</th><th>Berat</th><th>TTD penerima</th></tr></thead><tbody>${rows}</tbody></table>
  <p><b>Instruksi pengiriman:</b> ${d.instructions || '-'}<br/><b>Kontak lapangan:</b> ${d.onSiteContact || '-'}</p></body></html>`);
  w.document.close();
  w.print();
}

function Orders() {
  const tos = useData('/transport-orders');
  const plans = useData('/shipment-plans');
  const [msg, setMsg] = useState(null);
  const [planId, setPlanId] = useState('');
  const [detail, setDetail] = useState(null);
  const ok = (text) => setMsg({ type: 'ok', text });
  const err = (text) => setMsg({ type: 'err', text });
  const used = new Set(tos.data.filter((t) => t.status !== 'cancelled').map((t) => t.planId));
  const free = plans.data.filter((p) => p.status === 'approved' && !used.has(p.id));
  const create = async () => {
    try { const t = await api.post('/transport-orders', { planId }); setPlanId(''); await Promise.all([tos.reload(), plans.reload()]); setDetail(t); ok(`Transport order ${t.orderNumber} dibuat.`); } catch (e) { err(e.message); }
  };
  const reload = async (id, text) => {
    await Promise.all([tos.reload(), plans.reload()]);
    try { setDetail(await api.get(`/transport-orders/${id}`)); } catch { setDetail(null); }
    if (text) ok(text);
  };
  return (
    <div>
      <Notice msg={msg} onClose={() => setMsg(null)} />
      {tos.error && <Notice msg={{ type: 'err', text: tos.error }} onClose={() => {}} />}
      <div style={{ display: 'flex', gap: '8px', marginBottom: '10px' }}>
        <select value={planId} onChange={(e) => setPlanId(e.target.value)} style={{ padding: '6px', minWidth: '320px' }} data-testid="to-plan">
          <option value="">— pilih rencana pengiriman yang disetujui —</option>
          {free.map((p) => <option key={p.id} value={p.id}>{p.planNumber} — {p.name} ({p.totalWeightKg} kg)</option>)}
        </select>
        <button disabled={!planId} onClick={create} style={btn('#28a745')} data-testid="create-to">+ Buat transport order</button>
      </div>
      <div style={{ overflowX: 'auto' }}>
        <table style={tableStyle}>
          <thead><tr>{['No. TO', 'Rencana', 'Moda', 'Muatan', 'Penugasan', 'Estimasi biaya', 'Biaya aktual', 'Status', ''].map((h) => <th key={h} style={headCell}>{h}</th>)}</tr></thead>
          <tbody>
            {tos.data.map((t) => (
              <tr key={t.id} data-testid={`to-row-${t.orderNumber}`}>
                <td style={cell}><b>{t.orderNumber}</b></td><td style={cell}>{t.planNumber}</td><td style={cell}>{MODES[t.mode]}</td><td style={cell}>{t.totalWeightKg} kg</td>
                <td style={cell}>{t.assignType === 'own_fleet' ? `Armada ${t.vehiclePlate}` : t.carrierName || '-'}</td>
                <td style={{ ...cell, textAlign: 'right' }}>{t.estimatedCost ? rupiah(t.estimatedCost) : '-'}</td>
                <td style={{ ...cell, textAlign: 'right' }}>{t.actual ? rupiah(t.actual.cost) : '-'}</td>
                <td style={cell}><PStatus status={t.status} /></td>
                <td style={cell}><button onClick={() => reload(t.id)} style={btn('#17a2b8')}>Rincian</button></td>
              </tr>
            ))}
            {tos.data.length === 0 && <tr><td colSpan={9} style={{ ...cell, textAlign: 'center', color: '#888' }}>Belum ada transport order.</td></tr>}
          </tbody>
        </table>
      </div>
      {detail && <TODetail to={detail} onClose={() => setDetail(null)} onChanged={(t) => reload(detail.id, t)} onError={err} />}
    </div>
  );
}

function TODetail({ to, onClose, onChanged, onError }) {
  const [busy, setBusy] = useState(false);
  const [opts, setOpts] = useState([]);
  const [pick, setPick] = useState(null);
  const [driver, setDriver] = useState(to.driverName || '');
  const [why, setWhy] = useState('');
  const [doc, setDoc] = useState({ instructions: '', onSiteContact: '' });
  const [inc, setInc] = useState({ type: 'delay', note: '', location: '', delayHours: 0 });
  const [act, setAct] = useState({ lines: [{ label: 'Biaya angkut', amount: '' }], distanceKm: '', fuelLiters: '', note: '' });
  const [rec, setRec] = useState('');
  const st = to.status;
  const run = async (fn, text) => { setBusy(true); try { await fn(); await onChanged(text); } catch (e) { onError(e.message); } finally { setBusy(false); } };
  const post = (path, body, text) => run(() => api.post(`/transport-orders/${to.id}${path}`, body), text);

  useEffect(() => {
    if (st === 'draft' || st === 'assigned') {
      api.get(`/transport-orders/options?planId=${to.planId}&transportOrderId=${to.id}`).then(setOpts).catch((e) => onError(e.message));
    }
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [to.id, st]);

  const cheapest = Math.min(...opts.filter((o) => o.feasible && typeof o.estimatedCost === 'number').map((o) => o.estimatedCost), Infinity);
  const assign = () => {
    const o = opts[pick];
    const body = o.type === 'carrier'
      ? { assignType: 'carrier', carrierId: o.carrierId, rateId: o.rateId, driverName: driver, selectionNote: why }
      : { assignType: 'own_fleet', vehicleId: o.vehicleId, driverName: driver, selectionNote: why };
    post('/assign', body, 'Carrier/armada ditugaskan.');
  };
  const total = act.lines.reduce((a, l) => a + Number(l.amount || 0), 0);

  return (
    <Modal title={`Transport Order ${to.orderNumber}`} onClose={onClose} width={1080}>
      <Grid>
        <KV label="Status"><PStatus status={st} /></KV><KV label="Rencana">{to.planNumber} — {to.planName}</KV><KV label="Moda">{MODES[to.mode]}</KV>
        <KV label="Rute">{to.originCity} → {(to.destCities || []).join(', ')}</KV><KV label="Muatan">{to.totalWeightKg} kg · {to.totalVolumeM3} m³</KV>
        <KV label="Jadwal">{fmtDate(to.plannedDepartDate)} → {fmtDate(to.plannedArrivalDate)}</KV><KV label="Pengiriman">{(to.shipmentNumbers || []).join(', ')}</KV>
        <KV label="Penugasan">{to.assignType === 'own_fleet' ? `Armada ${to.vehiclePlate}` : to.carrierName}</KV><KV label="Pengemudi">{to.driverName}</KV>
        <KV label="Estimasi biaya"><b>{to.estimatedCost ? rupiah(to.estimatedCost) : '-'}</b></KV>
      </Grid>

      {(st === 'draft' || st === 'assigned') && (
        <div style={{ background: '#f3f8ff', padding: '12px', borderRadius: '6px', margin: '10px 0' }}>
          <b>Perbandingan opsi (biaya, kapasitas, jadwal, SLA)</b>
          <div style={{ overflowX: 'auto' }}>
            <table style={tableStyle}>
              <thead><tr>{['', 'Opsi', 'Rute', 'Estimasi biaya', 'Transit', 'SLA', 'On-time historis', 'Kelayakan'].map((h) => <th key={h} style={headCell}>{h}</th>)}</tr></thead>
              <tbody>
                {opts.map((o, i) => (
                  <tr key={i} style={{ background: o.feasible ? undefined : '#fdf1f2' }}>
                    <td style={cell}><input type="radio" name="opt" disabled={!o.feasible} checked={pick === i} onChange={() => { setPick(i); if (o.driverName) setDriver(o.driverName); }} data-testid={`opt-${i}`} /></td>
                    <td style={cell}>{o.name}{o.estimatedCost === cheapest ? ' 💲' : ''}</td><td style={cell}>{o.route || '-'}</td>
                    <td style={{ ...cell, textAlign: 'right' }}>{typeof o.estimatedCost === 'number' ? rupiah(o.estimatedCost) : 'n/a'}</td>
                    <td style={cell}>{o.transitDays} hari</td><td style={cell}>{o.slaDays ? `${o.slaDays} hari` : '-'}</td>
                    <td style={cell}>{o.historicalOnTimeRate === null || o.historicalOnTimeRate === undefined ? '-' : `${o.historicalOnTimeRate}%`}</td>
                    <td style={cell}>{o.feasible ? '✅' : `❌ ${(o.reasons || []).join('; ')}`}</td>
                  </tr>
                ))}
                {opts.length === 0 && <tr><td colSpan={8} style={{ ...cell, color: '#888', textAlign: 'center' }}>Belum ada opsi: tambahkan tarif carrier untuk moda & rute ini, atau daftarkan armada.</td></tr>}
              </tbody>
            </table>
          </div>
          <Grid>
            <FormField label="Pengemudi" basis="25%"><input value={driver} onChange={(e) => setDriver(e.target.value)} style={inputStyle} /></FormField>
            <FormField label="Alasan pemilihan (wajib bila bukan termurah)" basis="55%"><input value={why} onChange={(e) => setWhy(e.target.value)} style={inputStyle} data-testid="assign-why" /></FormField>
          </Grid>
          <button disabled={busy || pick === null} onClick={assign} style={btn('#28a745')} data-testid="assign-btn">{st === 'assigned' ? 'Ganti penugasan' : 'Tugaskan'}</button>
        </div>
      )}
      {to.comparison?.length > 0 && st !== 'draft' && to.selectionNote ? <p style={{ fontSize: '13px' }}>Alasan pemilihan: “{to.selectionNote}”</p> : null}

      {(st === 'assigned' || st === 'docs_issued') && (
        <div style={{ background: '#fffaf0', padding: '12px', borderRadius: '6px', margin: '10px 0' }}>
          <b>Dokumen perjalanan & instruksi pengiriman</b>
          <Grid>
            <FormField label="Instruksi pengiriman" basis="55%"><input value={doc.instructions} onChange={(e) => setDoc({ ...doc, instructions: e.target.value })} style={inputStyle} data-testid="doc-instr" /></FormField>
            <FormField label="Kontak lapangan" basis="30%"><input value={doc.onSiteContact} onChange={(e) => setDoc({ ...doc, onSiteContact: e.target.value })} style={inputStyle} /></FormField>
          </Grid>
          <button disabled={busy} onClick={() => post('/issue-documents', doc, 'Dokumen perjalanan diterbitkan.')} style={btn('#17a2b8')} data-testid="issue-docs">{st === 'docs_issued' ? 'Terbitkan ulang' : 'Terbitkan surat jalan'}</button>
          {st === 'docs_issued' && <button onClick={() => printDoc(to)} style={btn('#6f42c1')}>Cetak {to.documents?.number}</button>}
          {st === 'docs_issued' && <button disabled={busy} onClick={() => post('/depart', {}, 'Keberangkatan dicatat; pengiriman berstatus dalam perjalanan.')} style={btn('#28a745')} data-testid="depart-btn">Berangkat</button>}
        </div>
      )}

      {st === 'in_transit' && (
        <div style={{ background: '#f6fff6', padding: '12px', borderRadius: '6px', margin: '10px 0' }}>
          <b>Pemantauan perjalanan — catat hambatan</b>
          <Grid>
            <FormField label="Jenis" basis="16%"><select value={inc.type} onChange={(e) => setInc({ ...inc, type: e.target.value })} style={inputStyle}>{Object.entries(INC).map(([k, v]) => <option key={k} value={k}>{v}</option>)}</select></FormField>
            <FormField label="Uraian *" basis="36%"><input value={inc.note} onChange={(e) => setInc({ ...inc, note: e.target.value })} style={inputStyle} data-testid="inc-note" /></FormField>
            <FormField label="Lokasi" basis="18%"><input value={inc.location} onChange={(e) => setInc({ ...inc, location: e.target.value })} style={inputStyle} /></FormField>
            <FormField label="Tunda (jam)" basis="10%"><input type="number" min="0" value={inc.delayHours} onChange={(e) => setInc({ ...inc, delayHours: e.target.value })} style={inputStyle} /></FormField>
          </Grid>
          <button disabled={busy || !inc.note.trim()} onClick={() => post('/incidents', { ...inc, delayHours: Number(inc.delayHours || 0) }, 'Hambatan dicatat; ETA pengiriman disesuaikan.')} style={btn('#ffc107', '#000')} data-testid="add-incident">Catat hambatan</button>
          <span style={{ fontSize: '12px', color: '#555' }}> Konfirmasi penerimaan per pengiriman dilakukan di menu Shipment Tracking.</span>
        </div>
      )}
      {(to.incidents || []).length > 0 && (
        <table style={tableStyle}>
          <thead><tr>{['Waktu', 'Jenis', 'Uraian', 'Lokasi', 'Tunda', 'Oleh'].map((h) => <th key={h} style={headCell}>{h}</th>)}</tr></thead>
          <tbody>{to.incidents.map((i, k) => <tr key={k}><td style={cell}>{fmtTime(i.at)}</td><td style={cell}>{INC[i.type]}</td><td style={cell}>{i.note}</td><td style={cell}>{i.location || '-'}</td><td style={cell}>{i.delayHours ? `${i.delayHours} jam` : '-'}</td><td style={cell}>{i.by}</td></tr>)}</tbody>
        </table>
      )}

      {st === 'delivered' && (
        <div style={{ background: '#f9f9f9', padding: '12px', borderRadius: '6px', margin: '10px 0' }}>
          <p style={{ margin: '0 0 6px' }}>Semua pengiriman telah selesai ({to.onTime === true ? 'tepat waktu' : to.onTime === false ? 'ada keterlambatan/kegagalan' : '-'}). Catat biaya aktual lalu rekonsiliasi.</p>
          <b>Biaya aktual</b>
          {act.lines.map((l, i) => (
            <div key={i} style={{ display: 'flex', gap: '6px', margin: '4px 0' }}>
              <input placeholder="Uraian (mis. BBM, tol, uang makan)" value={l.label} onChange={(e) => setAct({ ...act, lines: act.lines.map((x, k) => (k === i ? { ...x, label: e.target.value } : x)) })} style={{ ...inputStyle, width: '300px' }} />
              <input type="number" min="0" placeholder="Nominal" value={l.amount} onChange={(e) => setAct({ ...act, lines: act.lines.map((x, k) => (k === i ? { ...x, amount: e.target.value } : x)) })} style={{ ...inputStyle, width: '160px' }} data-testid={`act-amt-${i}`} />
              {act.lines.length > 1 && <button onClick={() => setAct({ ...act, lines: act.lines.filter((_, k) => k !== i) })} style={btn('#dc3545')}>×</button>}
            </div>
          ))}
          <button onClick={() => setAct({ ...act, lines: [...act.lines, { label: '', amount: '' }] })} style={btn('#17a2b8')}>+ Baris biaya</button>
          <Grid>
            <FormField label="Jarak tempuh (km)" basis="18%"><input type="number" min="0" value={act.distanceKm} onChange={(e) => setAct({ ...act, distanceKm: e.target.value })} style={inputStyle} /></FormField>
            <FormField label="BBM (liter)" basis="14%"><input type="number" min="0" value={act.fuelLiters} onChange={(e) => setAct({ ...act, fuelLiters: e.target.value })} style={inputStyle} /></FormField>
            <FormField label="Catatan" basis="45%"><input value={act.note} onChange={(e) => setAct({ ...act, note: e.target.value })} style={inputStyle} /></FormField>
          </Grid>
          <div style={{ margin: '6px 0' }}><b>Total aktual: {rupiah(total)}</b> {to.estimatedCost ? `· estimasi ${rupiah(to.estimatedCost)}` : ''}</div>
          <button disabled={busy} onClick={() => post('/actuals', { costLines: act.lines.map((l) => ({ label: l.label, amount: Number(l.amount || 0) })), distanceKm: Number(act.distanceKm || 0), fuelLiters: Number(act.fuelLiters || 0), note: act.note }, 'Biaya aktual dicatat.')} style={btn('#007bff')} data-testid="save-actuals">Simpan biaya aktual</button>
          {to.actual && (
            <div style={{ marginTop: '10px', paddingTop: '10px', borderTop: '1px solid #ddd' }}>
              <b>Rekonsiliasi</b> — aktual {rupiah(to.actual.cost)} vs estimasi {rupiah(to.estimatedCost)}
              <div style={{ margin: '6px 0' }}><input placeholder="Catatan (wajib bila selisih > 10%)" value={rec} onChange={(e) => setRec(e.target.value)} style={{ ...inputStyle, width: '420px' }} data-testid="rec-note" /></div>
              <button disabled={busy} onClick={() => post('/reconcile', { note: rec }, 'Rekonsiliasi selesai; transport order ditutup.')} style={btn('#28a745')} data-testid="reconcile-btn">Rekonsiliasi & tutup</button>
            </div>
          )}
        </div>
      )}
      {st === 'closed' && to.reconciliation && (
        <div style={{ background: '#f1fbf3', padding: '10px', borderRadius: '6px', margin: '10px 0' }}>
          <b>Hasil rekonsiliasi</b>: estimasi {rupiah(to.reconciliation.estimated)} · kontrak {rupiah(to.reconciliation.contract)} · aktual <b>{rupiah(to.reconciliation.actual)}</b> ·
          selisih {rupiah(to.reconciliation.variance)} ({to.reconciliation.variancePct}%) {to.reconciliation.withinTolerance ? '✅ dalam toleransi' : '⚠ di luar toleransi'} {to.reconciliation.note ? `— ${to.reconciliation.note}` : ''}
        </div>
      )}
      {['draft', 'assigned', 'docs_issued'].includes(st) && (
        <button disabled={busy} onClick={() => { const n = window.prompt('Alasan pembatalan (wajib):'); if (n && n.trim()) post('/cancel', { note: n }, 'Transport order dibatalkan.'); }} style={btn('#6c757d')}>Batalkan TO</button>
      )}
      <HistoryTable history={to.history} />
    </Modal>
  );
}

const emptyRate = () => ({ mode: 'road', origin: '', destination: '', baseCharge: '', perKg: '', minCharge: '', transitDays: 1, slaDays: 2, maxKg: '' });

function Carriers() {
  const cs = useData('/carriers');
  const [msg, setMsg] = useState(null);
  const [editing, setEditing] = useState(null);
  const [show, setShow] = useState(false);
  const [form, setForm] = useState({ name: '', contactName: '', phone: '', email: '', status: 'active', notes: '', rates: [emptyRate()] });
  const open = (c) => {
    setEditing(c ? c.id : null);
    setForm(c ? { name: c.name, contactName: c.contactName || '', phone: c.phone || '', email: c.email || '', status: c.status, notes: c.notes || '', rates: c.rates?.length ? c.rates : [emptyRate()] }
      : { name: '', contactName: '', phone: '', email: '', status: 'active', notes: '', rates: [emptyRate()] });
    setShow(true); setMsg(null);
  };
  const save = async () => {
    try {
      const num = (v) => Number(v || 0);
      const body = { ...form, rates: form.rates.map((r) => ({ ...r, baseCharge: num(r.baseCharge), perKg: num(r.perKg), minCharge: num(r.minCharge), transitDays: num(r.transitDays), slaDays: num(r.slaDays), maxKg: num(r.maxKg) })) };
      if (editing) await api.put(`/carriers/${editing}`, body); else await api.post('/carriers', body);
      await cs.reload(); setShow(false); setMsg({ type: 'ok', text: 'Carrier tersimpan.' });
    } catch (e) { setMsg({ type: 'err', text: e.message }); }
  };
  const del = async (c) => { if (window.confirm(`Hapus carrier ${c.name}?`)) { try { await api.del(`/carriers/${c.id}`); await cs.reload(); } catch (e) { setMsg({ type: 'err', text: e.message }); } } };
  const setRate = (i, patch) => setForm({ ...form, rates: form.rates.map((r, k) => (k === i ? { ...r, ...patch } : r)) });
  return (
    <div>
      <Notice msg={msg} onClose={() => setMsg(null)} />
      {!show && <button onClick={() => open(null)} style={{ ...btn('#28a745'), marginBottom: '10px' }} data-testid="new-carrier">+ Carrier</button>}
      {show && (
        <div style={{ background: '#f9f9f9', padding: '16px', border: '1px solid #ddd', borderRadius: '8px', marginBottom: '16px' }}>
          <Grid>
            <FormField label="Nama carrier *" basis="28%"><input value={form.name} onChange={(e) => setForm({ ...form, name: e.target.value })} style={inputStyle} data-testid="carrier-name" /></FormField>
            <FormField label="Kontak" basis="20%"><input value={form.contactName} onChange={(e) => setForm({ ...form, contactName: e.target.value })} style={inputStyle} /></FormField>
            <FormField label="Telepon" basis="16%"><input value={form.phone} onChange={(e) => setForm({ ...form, phone: e.target.value })} style={inputStyle} /></FormField>
            <FormField label="Email" basis="20%"><input value={form.email} onChange={(e) => setForm({ ...form, email: e.target.value })} style={inputStyle} /></FormField>
            <FormField label="Status" basis="10%"><select value={form.status} onChange={(e) => setForm({ ...form, status: e.target.value })} style={inputStyle}><option value="active">Aktif</option><option value="inactive">Nonaktif</option></select></FormField>
          </Grid>
          <b>Tarif (biaya = max(minimum, dasar + per kg × berat))</b>
          <div style={{ overflowX: 'auto' }}>
            <table style={tableStyle}>
              <thead><tr>{['Moda', 'Asal (kosong=semua)', 'Tujuan (kosong=semua)', 'Biaya dasar', 'Per kg', 'Minimum', 'Transit (hari)', 'SLA (hari)', 'Maks kg', ''].map((h) => <th key={h} style={headCell}>{h}</th>)}</tr></thead>
              <tbody>
                {form.rates.map((r, i) => (
                  <tr key={i}>
                    <td style={cell}><select value={r.mode} onChange={(e) => setRate(i, { mode: e.target.value })} style={inputStyle}>{Object.entries(MODES).map(([k, v]) => <option key={k} value={k}>{v}</option>)}</select></td>
                    <td style={cell}><input value={r.origin} onChange={(e) => setRate(i, { origin: e.target.value })} style={{ ...inputStyle, width: '110px' }} data-testid={`rate-origin-${i}`} /></td>
                    <td style={cell}><input value={r.destination} onChange={(e) => setRate(i, { destination: e.target.value })} style={{ ...inputStyle, width: '110px' }} data-testid={`rate-dest-${i}`} /></td>
                    {['baseCharge', 'perKg', 'minCharge'].map((k) => <td key={k} style={cell}><input type="number" min="0" value={r[k]} onChange={(e) => setRate(i, { [k]: e.target.value })} style={{ ...inputStyle, width: '100px' }} data-testid={`rate-${k}-${i}`} /></td>)}
                    {['transitDays', 'slaDays', 'maxKg'].map((k) => <td key={k} style={cell}><input type="number" min="0" value={r[k]} onChange={(e) => setRate(i, { [k]: e.target.value })} style={{ ...inputStyle, width: '80px' }} /></td>)}
                    <td style={cell}><button onClick={() => setForm({ ...form, rates: form.rates.filter((_, k) => k !== i) })} style={btn('#dc3545')}>×</button></td>
                  </tr>
                ))}
              </tbody>
            </table>
          </div>
          <button onClick={() => setForm({ ...form, rates: [...form.rates, emptyRate()] })} style={{ ...btn('#17a2b8'), marginTop: '6px' }}>+ Tarif</button>
          <div style={{ marginTop: '10px' }}><button onClick={save} style={btn('#007bff')} data-testid="save-carrier">Simpan</button><button onClick={() => setShow(false)} style={btn('#6c757d')}>Batal</button></div>
        </div>
      )}
      <table style={tableStyle}>
        <thead><tr>{['Carrier', 'Kontak', 'Tarif', 'Status', ''].map((h) => <th key={h} style={headCell}>{h}</th>)}</tr></thead>
        <tbody>
          {cs.data.map((c) => (
            <tr key={c.id}>
              <td style={cell}><b>{c.name}</b></td><td style={cell}>{c.contactName} {c.phone}</td>
              <td style={cell}>{(c.rates || []).map((r) => `${MODES[r.mode]} ${r.origin || '*'}→${r.destination || '*'} (${rupiah(r.perKg)}/kg)`).join('; ')}</td>
              <td style={cell}>{c.status === 'inactive' ? 'Nonaktif' : 'Aktif'}</td>
              <td style={cell}><button onClick={() => open(c)} style={btn('#17a2b8')}>Ubah</button><button onClick={() => del(c)} style={btn('#dc3545')}>Hapus</button></td>
            </tr>
          ))}
          {cs.data.length === 0 && <tr><td colSpan={5} style={{ ...cell, textAlign: 'center', color: '#888' }}>Belum ada carrier.</td></tr>}
        </tbody>
      </table>
    </div>
  );
}

function Performance() {
  const p = useData('/transport/performance');
  const pct = (v) => (v === null || v === undefined ? 'n/a' : `${v}%`);
  return (
    <div style={{ overflowX: 'auto' }}>
      {p.error && <Notice msg={{ type: 'err', text: p.error }} onClose={() => {}} />}
      <table style={tableStyle}>
        <thead><tr>{['Carrier / armada', 'Jumlah TO', 'Tepat waktu', 'Hambatan', 'Total estimasi', 'Total aktual', 'Biaya/kg', 'Rata-rata selisih'].map((h) => <th key={h} style={headCell}>{h}</th>)}</tr></thead>
        <tbody>
          {p.data.map((r) => (
            <tr key={r.carrier}><td style={cell}><b>{r.carrier}</b></td><td style={cell}>{r.orders}</td><td style={cell}>{pct(r.onTimeRate)}</td><td style={cell}>{r.incidents}</td>
              <td style={{ ...cell, textAlign: 'right' }}>{rupiah(r.totalEstimated)}</td><td style={{ ...cell, textAlign: 'right' }}>{rupiah(r.totalActual)}</td>
              <td style={cell}>{r.costPerKg === null || r.costPerKg === undefined ? 'n/a' : rupiah(r.costPerKg)}</td><td style={cell}>{pct(r.avgVariancePct)}</td></tr>
          ))}
          {p.data.length === 0 && <tr><td colSpan={8} style={{ ...cell, textAlign: 'center', color: '#888' }}>Belum ada pengiriman selesai.</td></tr>}
        </tbody>
      </table>
    </div>
  );
}
