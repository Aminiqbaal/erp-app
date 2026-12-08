import React, { useState, useEffect, useCallback } from 'react';
import { api } from '../../api';
import { TabBar, downloadCsv } from '../../components/hrShared';
import { useData, PStatus, Notice, Modal, Grid, FormField, HistoryTable, btn, inputStyle, fmtDate, fmtTime, cell, headCell, tableStyle, todayISO } from '../procurement/procShared';

const TYPE = { stockout_risk: 'Risiko stockout', supplier_delay: 'Keterlambatan supplier', shipment_delay: 'Keterlambatan pengiriman', fleet: 'Armada', approval: 'Approval tertahan' };
const RESULT = { effective: 'Efektif', partial: 'Sebagian efektif', ineffective: 'Tidak efektif' };

function Kpi({ label, value, sub, bad }) {
  return (
    <div style={{ flex: '1 1 170px', border: '1px solid #ddd', borderLeft: `5px solid ${bad ? '#dc3545' : '#28a745'}`, borderRadius: '6px', padding: '10px 14px', background: '#fff' }}>
      <div style={{ fontSize: '12px', color: '#777' }}>{label}</div>
      <div style={{ fontSize: '24px', fontWeight: 'bold' }}>{value}</div>
      {sub ? <div style={{ fontSize: '11px', color: '#777' }}>{sub}</div> : null}
    </div>
  );
}

export default function SupplyChainMonitorModule() {
  const [tab, setTab] = useState('dash');
  const [mon, setMon] = useState(null);
  const acts = useData('/sc-actions');
  const [msg, setMsg] = useState(null);
  const [sev, setSev] = useState('');
  const [typ, setTyp] = useState('');
  const [form, setForm] = useState(null);
  const ok = (text) => setMsg({ type: 'ok', text });
  const err = (text) => setMsg({ type: 'err', text });

  const load = useCallback(async () => { try { setMon(await api.get('/logistics/monitor')); } catch (e) { setMsg({ type: 'err', text: e.message }); } }, []);
  useEffect(() => { load(); }, [load]);
  const refresh = async () => { await Promise.all([load(), acts.reload()]); };

  const startAction = (e) => setForm({ exceptionKey: e.key, exceptionType: e.type, refNumber: e.refNumber, severity: e.severity, title: `Mitigasi: ${e.title}`, description: e.detail, ownerName: '', dueDate: '' });
  const saveAction = async () => {
    try { const a = await api.post('/sc-actions', form); setForm(null); await refresh(); ok(`Tindakan ${a.actionNumber} dibuat.`); } catch (e) { err(e.message); }
  };
  const k = mon?.kpis;
  const exc = (mon?.exceptions || []).filter((e) => (!sev || e.severity === sev) && (!typ || e.type === typ));
  const exportRisk = () => mon && downloadCsv('laporan-risiko-operasional.csv', [
    ['Tingkat', 'Jenis', 'Referensi', 'Judul', 'Keterangan', 'Hari', 'Tindakan terbuka'],
    ...mon.exceptions.map((e) => [e.severity, TYPE[e.type], e.refNumber, e.title, e.detail, e.days, e.openActions]),
  ]);

  return (
    <div>
      <h2 style={{ marginTop: 0 }}>🛰️ Supply Chain Monitoring</h2>
      <p style={{ color: '#666' }}>Dashboard terpadu procurement, inventory, penjualan, dan logistik: indikator risiko, daftar exception, serta tindakan mitigasi dan evaluasinya.</p>
      <Notice msg={msg} onClose={() => setMsg(null)} />
      <TabBar tabs={[['dash', 'Dashboard & exception'], ['actions', `Tindakan mitigasi (${acts.data.filter((a) => a.status !== 'done').length} terbuka)`], ['risk', 'Laporan risiko']]} value={tab} onChange={setTab} />

      {tab === 'dash' && mon && (
        <>
          <div style={{ display: 'flex', gap: '10px', flexWrap: 'wrap', margin: '8px 0 14px' }}>
            <Kpi label="Risiko stockout" value={k.stockoutRisk} sub="produk dengan cakupan stok < lead time" bad={k.stockoutRisk > 0} />
            <Kpi label="PO terbuka / terlambat" value={`${k.openPOs} / ${k.latePOs}`} sub="keterlambatan supplier" bad={k.latePOs > 0} />
            <Kpi label="Pengiriman dalam perjalanan" value={k.shipmentsInTransit} sub={`${k.delayedShipments} menyimpang dari jadwal`} bad={k.delayedShipments > 0} />
            <Kpi label="Ketepatan pengiriman (90 hr)" value={k.onTimeDeliveryRate === null ? 'n/a' : `${k.onTimeDeliveryRate}%`} sub={`${k.delivered90d} pengiriman diterima`} bad={k.onTimeDeliveryRate !== null && k.onTimeDeliveryRate < 90} />
            <Kpi label="Armada tersedia" value={`${k.fleetAvailable}/${k.fleetTotal}`} sub="kendaraan aktif" bad={k.fleetTotal > 0 && k.fleetAvailable === 0} />
            <Kpi label="Approval menunggu" value={k.pendingApprovals} sub="PR, PO, rencana, forecast" />
            <Kpi label="Tindakan mitigasi terbuka" value={k.openActions} />
          </div>
          <p style={{ fontSize: '12px', color: '#777' }}>Produksi: {k.production.note}.</p>
          <div style={{ display: 'flex', gap: '8px', marginBottom: '8px', flexWrap: 'wrap' }}>
            <select value={sev} onChange={(e) => setSev(e.target.value)} style={{ padding: '6px' }} data-testid="exc-sev"><option value="">Semua tingkat</option>{['critical', 'high', 'medium', 'low'].map((s) => <option key={s} value={s}>{s}</option>)}</select>
            <select value={typ} onChange={(e) => setTyp(e.target.value)} style={{ padding: '6px' }}><option value="">Semua jenis</option>{Object.entries(TYPE).map(([kk, v]) => <option key={kk} value={kk}>{v}</option>)}</select>
            <button onClick={refresh} style={btn('#17a2b8')}>Segarkan</button>
          </div>
          <div style={{ overflowX: 'auto' }}>
            <table style={tableStyle}>
              <thead><tr>{['Tingkat', 'Jenis', 'Referensi', 'Masalah', 'Rincian', 'Tindakan', ''].map((h) => <th key={h} style={headCell}>{h}</th>)}</tr></thead>
              <tbody>
                {exc.map((e) => (
                  <tr key={e.key} data-testid={`exc-${e.type}-${e.refNumber}`}>
                    <td style={cell}><PStatus status={e.severity} /></td><td style={cell}>{TYPE[e.type]}</td><td style={cell}>{e.refNumber || '-'}</td>
                    <td style={cell}><b>{e.title}</b></td><td style={cell}>{e.detail}</td><td style={cell}>{e.openActions > 0 ? `${e.openActions} terbuka` : '-'}</td>
                    <td style={cell}><button onClick={() => startAction(e)} style={btn('#ffc107', '#000')} data-testid={`mitigate-${e.refNumber}`}>Buat tindakan</button></td>
                  </tr>
                ))}
                {exc.length === 0 && <tr><td colSpan={7} style={{ ...cell, textAlign: 'center', color: '#155724' }}>✅ Tidak ada exception pada filter ini.</td></tr>}
              </tbody>
            </table>
          </div>
        </>
      )}

      {tab === 'actions' && <Actions acts={acts} onChanged={refresh} ok={ok} err={err} />}

      {tab === 'risk' && mon && (
        <div>
          <button onClick={exportRisk} style={{ ...btn('#6c757d'), marginBottom: '8px' }}>Ekspor CSV</button>
          <Grid>
            {['critical', 'high', 'medium', 'low'].map((s) => <div key={s} style={{ minWidth: '120px' }}><PStatus status={s} /> <b style={{ fontSize: '20px' }}>{mon.summary.bySeverity[s] || 0}</b></div>)}
            <div>Total exception: <b>{mon.summary.total}</b> · dibuat {fmtTime(mon.generatedAt)}</div>
          </Grid>
          <table style={tableStyle}>
            <thead><tr>{['Jenis risiko', 'Total', 'Kritis', 'Tinggi', 'Sedang', 'Rendah'].map((h) => <th key={h} style={headCell}>{h}</th>)}</tr></thead>
            <tbody>
              {mon.summary.byType.map((t) => <tr key={t.type}><td style={cell}>{TYPE[t.type]}</td><td style={cell}><b>{t.total}</b></td><td style={cell}>{t.critical}</td><td style={cell}>{t.high}</td><td style={cell}>{t.medium}</td><td style={cell}>{t.low}</td></tr>)}
              {mon.summary.byType.length === 0 && <tr><td colSpan={6} style={{ ...cell, textAlign: 'center', color: '#155724' }}>Tidak ada risiko operasional terdeteksi.</td></tr>}
            </tbody>
          </table>
          <h4>Efektivitas tindakan mitigasi</h4>
          <table style={tableStyle}>
            <thead><tr>{['Tindakan', 'PJ', 'Tenggat', 'Status', 'Evaluasi'].map((h) => <th key={h} style={headCell}>{h}</th>)}</tr></thead>
            <tbody>
              {acts.data.map((a) => <tr key={a.id}><td style={cell}>{a.actionNumber} — {a.title}</td><td style={cell}>{a.ownerName}</td><td style={{ ...cell, color: a.status !== 'done' && a.dueDate < todayISO() ? '#a71d2a' : '#333' }}>{fmtDate(a.dueDate)}</td><td style={cell}><PStatus status={a.status} /></td><td style={cell}>{a.evaluation ? `${RESULT[a.evaluation.result]} — ${a.evaluation.note}` : '-'}</td></tr>)}
              {acts.data.length === 0 && <tr><td colSpan={5} style={{ ...cell, textAlign: 'center', color: '#888' }}>Belum ada tindakan.</td></tr>}
            </tbody>
          </table>
        </div>
      )}

      {form && (
        <Modal title="Tindakan mitigasi baru" onClose={() => setForm(null)} width={700}>
          <p style={{ fontSize: '13px', color: '#555' }}>Terkait: <b>{form.refNumber}</b> ({TYPE[form.exceptionType]}) — {form.description}</p>
          <Grid>
            <FormField label="Judul tindakan *" basis="100%"><input value={form.title} onChange={(e) => setForm({ ...form, title: e.target.value })} style={inputStyle} data-testid="act-title" /></FormField>
            <FormField label="Penanggung jawab *" basis="40%"><input value={form.ownerName} onChange={(e) => setForm({ ...form, ownerName: e.target.value })} style={inputStyle} data-testid="act-owner" /></FormField>
            <FormField label="Tenggat *" basis="25%"><input type="date" min={todayISO()} value={form.dueDate} onChange={(e) => setForm({ ...form, dueDate: e.target.value })} style={inputStyle} data-testid="act-due" /></FormField>
            <FormField label="Rencana tindakan" basis="100%"><input value={form.description} onChange={(e) => setForm({ ...form, description: e.target.value })} style={inputStyle} /></FormField>
          </Grid>
          <button onClick={saveAction} style={btn('#28a745')} data-testid="save-action">Simpan tindakan</button>
        </Modal>
      )}
    </div>
  );
}

function Actions({ acts, onChanged, ok, err }) {
  const [open, setOpen] = useState(null);
  const run = async (fn, text) => { try { await fn(); await onChanged(); setOpen(null); ok(text); } catch (e) { err(e.message); } };
  const ask = (q) => window.prompt(q, '');
  return (
    <div style={{ overflowX: 'auto' }}>
      <table style={tableStyle}>
        <thead><tr>{['No.', 'Tindakan', 'Terkait', 'PJ', 'Tenggat', 'Status', 'Evaluasi', ''].map((h) => <th key={h} style={headCell}>{h}</th>)}</tr></thead>
        <tbody>
          {acts.data.map((a) => (
            <tr key={a.id} data-testid={`action-${a.actionNumber}`}>
              <td style={cell}><b>{a.actionNumber}</b></td><td style={cell}>{a.title}</td><td style={cell}>{a.refNumber || '-'}</td><td style={cell}>{a.ownerName}</td>
              <td style={{ ...cell, color: a.status !== 'done' && a.dueDate < todayISO() ? '#a71d2a' : '#333' }}>{fmtDate(a.dueDate)}</td>
              <td style={cell}><PStatus status={a.status} /></td><td style={cell}>{a.evaluation ? RESULT[a.evaluation.result] : '-'}</td>
              <td style={cell}>
                {a.status === 'open' && <button onClick={() => run(() => api.post(`/sc-actions/${a.id}/progress`, { status: 'in_progress', note: '' }), 'Tindakan dimulai.')} style={btn('#17a2b8')}>Mulai</button>}
                {a.status !== 'done' && <button onClick={() => { const n = ask('Hasil tindakan (wajib):'); if (n && n.trim()) run(() => api.post(`/sc-actions/${a.id}/progress`, { status: 'done', note: n }), 'Tindakan diselesaikan.'); }} style={btn('#28a745')} data-testid={`done-${a.actionNumber}`}>Selesai</button>}
                {a.status === 'done' && !a.evaluation && <button onClick={() => { const r = ask('Hasil evaluasi: effective / partial / ineffective'); if (!r) return; const n = ask('Catatan evaluasi (wajib):'); if (n && n.trim()) run(() => api.post(`/sc-actions/${a.id}/evaluate`, { result: r.trim(), note: n }), 'Evaluasi tersimpan.'); }} style={btn('#6f42c1')} data-testid={`eval-${a.actionNumber}`}>Evaluasi</button>}
                {a.status === 'open' && <button onClick={() => { if (window.confirm('Hapus tindakan?')) run(() => api.del(`/sc-actions/${a.id}`), 'Tindakan dihapus.'); }} style={btn('#dc3545')}>Hapus</button>}
                <button onClick={() => setOpen(a)} style={btn('#6c757d')}>Rincian</button>
              </td>
            </tr>
          ))}
          {acts.data.length === 0 && <tr><td colSpan={8} style={{ ...cell, textAlign: 'center', color: '#888' }}>Belum ada tindakan mitigasi. Buat dari daftar exception di dashboard.</td></tr>}
        </tbody>
      </table>
      {open && (
        <Modal title={`${open.actionNumber} — ${open.title}`} onClose={() => setOpen(null)} width={760}>
          <p>{open.description || '-'}</p>
          {open.outcome ? <p><b>Hasil:</b> {open.outcome}</p> : null}
          {open.evaluation ? <p><b>Evaluasi:</b> {RESULT[open.evaluation.result]} — {open.evaluation.note} ({open.evaluation.by})</p> : null}
          <HistoryTable history={open.history} />
        </Modal>
      )}
    </div>
  );
}
