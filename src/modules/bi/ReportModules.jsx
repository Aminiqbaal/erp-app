import React, { useState, useEffect } from 'react';
import { TabBar } from '../../components/hrShared';
import { useData, Notice, Modal, FormField, Grid, KV, ApprovalPanel, HistoryTable, inputStyle, cell, headCell, tableStyle, fmtDate, normRole } from '../procurement/procShared';
import { api, btn, ReportCenter, ResultView, fmtVal, qs, Kpi } from './biShared';
import { todayStr, addDaysStr } from '../crm/crmShared';

const Head = ({ icon, title, intro }) => (<><h2 style={{ marginTop: 0 }}>{icon} {title}</h2><p style={{ color: '#666', marginTop: 0 }}>{intro}</p></>);

// 10.2 Operational Reports
export function OpsReportsModule() {
  return (
    <div data-testid="ops-reports-module">
      <Head icon="🧾" title="Operational Reports" intro="Laporan outstanding dan daftar pengecualian dari modul operasional. Data yang tampil mengikuti hak akses Anda atas modul sumbernya; tindak lanjuti masalah di modul transaksi terkait." />
      <ReportCenter category="ops" />
    </div>
  );
}

// 10.4 Sales & Inventory Reports
export function SalesInvReportsModule() {
  return (
    <div data-testid="salesinv-reports-module">
      <Head icon="📦" title="Sales & Inventory Reports" intro="Penjualan, retur, pergerakan stok, slow-moving, aging, perputaran, dan risiko kehabisan stok — bandingkan tren dan cari penyebab penyimpangan." />
      <ReportCenter category="salesinv" />
    </div>
  );
}

// 10.3 Financial Reports
export function FinanceReportsModule({ role }) {
  const [tab, setTab] = useState('reports');
  const [msg, setMsg] = useState(null);
  const ok = (text) => setMsg({ type: 'ok', text });
  const bad = (text) => setMsg({ type: 'err', text });
  const publish = async (rep, params) => {
    const note = window.prompt('Catatan snapshot (opsional):', '');
    if (note === null) return;
    try { await api.post('/bi/published', { reportId: rep.id, params, note }); ok('Snapshot dibuat (draft). Tinjau, lalu ajukan untuk diterbitkan.'); setTab('published'); } catch (e) { bad(e.message); }
  };
  return (
    <div data-testid="finance-reports-module">
      <Head icon="🏦" title="Financial Reports" intro="Neraca, laba rugi, arus kas, dan trial balance dari General Ledger. Laporan dapat dibekukan sebagai snapshot, ditinjau Finance, diperiksa status penutupan periodenya, disetujui, lalu diterbitkan." />
      <Notice msg={msg} onClose={() => setMsg(null)} />
      <TabBar tabs={[['reports', 'Laporan'], ['published', 'Snapshot & Penerbitan']]} value={tab} onChange={setTab} />
      {tab === 'reports' && <ReportCenter category="finance" extraButtons={(rep, params) => rep && <button onClick={() => publish(rep, params)} style={btn('#6f42c1')} data-testid="publish-snapshot">📌 Buat snapshot untuk diterbitkan</button>} />}
      {tab === 'published' && <Published role={role} ok={ok} bad={bad} />}
    </div>
  );
}

const PUB = { draft: 'Draft', pending_approval: 'Menunggu approval', approved: 'Diterbitkan', rejected: 'Ditolak', revision: 'Perlu revisi', cancelled: 'Dibatalkan' };

function Published({ role, ok, bad }) {
  const { data: list, reload } = useData('/bi/published');
  const [det, setDet] = useState(null);
  const [full, setFull] = useState(null);
  const [note, setNote] = useState('');
  const open = async (id) => { try { setFull(await api.get(`/bi/published/${id}`)); setDet(id); } catch (e) { bad(e.message); } };
  const cur = det && (list.find((x) => x.id === det) || full);
  const act = async (path, body, text) => { try { await api.post(`/bi/published/${det}/${path}`, body || {}); ok(text); await reload(); await open(det); } catch (e) { bad(e.message); } };
  const del = async () => { if (!window.confirm('Hapus snapshot?')) return; try { await api.del(`/bi/published/${det}`); ok('Snapshot dihapus.'); setDet(null); await reload(); } catch (e) { bad(e.message); } };
  return (
    <div data-testid="published-tab">
      <table style={tableStyle}>
        <thead><tr><th style={headCell}>No.</th><th style={headCell}>Laporan</th><th style={headCell}>Periode</th><th style={headCell}>Dibuat oleh</th><th style={headCell}>Periode ditutup?</th><th style={headCell}>Status</th><th style={headCell} /></tr></thead>
        <tbody>
          {list.map((p) => (
            <tr key={p.id} data-testid={`pub-row-${p.reportNumber}`}>
              <td style={cell}><b>{p.reportNumber}</b></td><td style={cell}>{p.title}</td><td style={cell}>{p.periodLabel}</td><td style={cell}>{p.createdByName}</td>
              <td style={cell}>{(p.unclosedMonths || []).length === 0 ? '✔ ya' : <span style={{ color: '#a71d2a' }}>belum: {p.unclosedMonths.join(', ')}</span>}</td><td style={cell}>{PUB[p.status]}</td>
              <td style={cell}><button onClick={() => open(p.id)} style={btn('#17a2b8')} data-testid={`pub-open-${p.reportNumber}`}>Buka</button></td>
            </tr>
          ))}
          {list.length === 0 && <tr><td style={cell} colSpan={7}>Belum ada snapshot — buat dari tab Laporan.</td></tr>}
        </tbody>
      </table>
      {cur && full && (
        <Modal title={`${full.reportNumber} — ${full.title}`} onClose={() => { setDet(null); setFull(null); }} width={1000}>
          <Grid>
            <KV label="Status"><b>{PUB[cur.status]}</b></KV><KV label="Periode">{full.periodLabel}</KV><KV label="Dibuat oleh">{full.createdByName}</KV>
            <KV label="Penutupan periode">{(cur.unclosedMonths || []).length === 0 ? 'Semua periode sudah ditutup' : `Belum ditutup: ${cur.unclosedMonths.join(', ')}`}</KV>
          </Grid>
          {(cur.unclosedMonths || []).length > 0 && <div style={{ background: '#fff3cd', color: '#856404', padding: '6px 10px', borderRadius: '4px', fontSize: '13px' }}>Laporan hanya dapat diajukan setelah periode ditutup/direkonsiliasi. Tutup periode di Finance, lalu buat snapshot baru.</div>}
          <ResultView res={full.result} />
          <h4>Catatan tinjauan Finance</h4>
          {(cur.reviewNotes || []).map((n, i) => <div key={i} style={{ fontSize: '13px', borderBottom: '1px solid #eee', padding: '3px 0' }}>{n.by}: {n.note}</div>)}
          {['draft', 'revision'].includes(cur.status) && (
            <div style={{ margin: '8px 0' }}>
              <input value={note} onChange={(e) => setNote(e.target.value)} placeholder="Catatan: saldo, perbandingan periode, transaksi tidak wajar…" style={{ ...inputStyle, width: '70%', display: 'inline-block' }} data-testid="pub-note" />
              <button disabled={!note.trim()} onClick={async () => { await act('review', { note }, 'Catatan tinjauan disimpan.'); setNote(''); }} style={btn('#17a2b8')} data-testid="pub-add-note">Tambah catatan</button>
            </div>
          )}
          <ApprovalPanel type="bireport" doc={cur} role={role} onDone={async (m) => { ok(m); await reload(); await open(det); }} onError={bad} />
          <div style={{ margin: '10px 0' }}>
            {['draft', 'revision', 'rejected'].includes(cur.status) && <button onClick={() => act('submit', {}, 'Laporan diajukan untuk persetujuan.')} style={btn('#28a745')} data-testid="pub-submit">Ajukan untuk diterbitkan</button>}
            {['draft', 'revision', 'rejected', 'pending_approval'].includes(cur.status) && <button onClick={() => { const n = window.prompt('Alasan pembatalan (wajib):'); if (n && n.trim()) act('cancel', { note: n.trim() }, 'Snapshot dibatalkan.'); }} style={btn('#6c757d')}>Batalkan</button>}
            {['draft', 'cancelled'].includes(cur.status) && <button onClick={del} style={btn('#dc3545')}>Hapus</button>}
            {['xlsx', 'pdf', 'csv'].map((f) => <button key={f} onClick={() => api.download(`/bi/published/${det}/export?format=${f}`, `${cur.reportNumber}.${f}`).catch((e) => bad(e.message))} style={btn('#17a2b8')} data-testid={`pub-export-${f}`}>⬇ {f.toUpperCase()}</button>)}
          </div>
          <HistoryTable history={cur.history} />
        </Modal>
      )}
    </div>
  );
}

// 10.5 Data Analytics
export function AnalyticsModule({ role }) {
  const [tab, setTab] = useState('analysis');
  const [msg, setMsg] = useState(null);
  const [form, setForm] = useState(null);
  const ok = (text) => setMsg({ type: 'ok', text });
  const bad = (text) => setMsg({ type: 'err', text });
  return (
    <div data-testid="analytics-module">
      <Head icon="🔬" title="Data Analytics" intro="Tren dan proyeksi, segmentasi pelanggan (RFM), klasifikasi produk (ABC), deteksi anomali, korelasi, dan kualitas data — dilengkapi rekomendasi serta pemantauan hasil keputusan." />
      <Notice msg={msg} onClose={() => setMsg(null)} />
      <TabBar tabs={[['analysis', 'Analisis'], ['insights', 'Rekomendasi'], ['decisions', 'Keputusan & Hasil']]} value={tab} onChange={setTab} />
      {tab === 'analysis' && <ReportCenter category="analytics" />}
      {tab === 'insights' && <Insights onDecide={(i) => { setForm({ title: i.finding.slice(0, 120), finding: i.finding, recommendation: i.recommendation, decision: '', ownerName: '', reviewDate: addDaysStr(todayStr(), 30), metricKey: i.metric || '' }); setTab('decisions'); }} bad={bad} />}
      {tab === 'decisions' && <Decisions role={role} form={form} setForm={setForm} ok={ok} bad={bad} />}
    </div>
  );
}

const SEV = { high: ['Tinggi', '#f8d7da', '#721c24'], medium: ['Sedang', '#fff3cd', '#856404'], info: ['Info', '#d1ecf1', '#0c5460'] };

function Insights({ onDecide, bad }) {
  const [list, setList] = useState(null);
  useEffect(() => { api.get('/bi/analytics/insights').then(setList).catch((e) => bad(e.message)); }, []); // eslint-disable-line react-hooks/exhaustive-deps
  if (!list) return <p>Menganalisis data…</p>;
  return (
    <div data-testid="insights">
      <p style={{ fontSize: '13px', color: '#666' }}>Temuan berbasis aturan dari data terkini; jadikan keputusan agar hasilnya dipantau.</p>
      {list.map((i) => {
        const [label, bg, fg] = SEV[i.severity] || SEV.info;
        return (
          <div key={i.id} style={{ border: '1px solid #ddd', borderLeft: `5px solid ${fg}`, borderRadius: '6px', padding: '8px 12px', margin: '8px 0' }} data-testid={`insight-${i.id}`}>
            <span style={{ background: bg, color: fg, padding: '2px 8px', borderRadius: '10px', fontSize: '11px', fontWeight: 'bold' }}>{label}</span> <b>{i.area}</b>
            <div style={{ fontSize: '13px', margin: '4px 0' }}>{i.finding}</div>
            <div style={{ fontSize: '13px', color: '#155724' }}><b>Rekomendasi:</b> {i.recommendation}</div>
            {i.id !== 'none' && <button onClick={() => onDecide(i)} style={btn('#28a745')} data-testid={`decide-${i.id}`}>Catat keputusan</button>}
          </div>
        );
      })}
    </div>
  );
}

const EFF = { membaik: ['Membaik', '#155724'], memburuk: ['Memburuk', '#a71d2a'], 'tidak berubah': ['Tidak berubah', '#555'], 'tidak ada data': ['Tidak ada data', '#555'] };

function Decisions({ form, setForm, ok, bad }) {
  const { data: list, reload } = useData('/bi/decisions');
  const { data: metrics } = useData('/bi/kpi-metrics');
  const [busy, setBusy] = useState(false);
  const blank = () => ({ title: '', finding: '', recommendation: '', decision: '', ownerName: '', reviewDate: addDaysStr(todayStr(), 30), metricKey: '' });
  const save = async () => { setBusy(true); try { await api.post('/bi/decisions', form); setForm(null); ok('Keputusan dicatat; nilai dasar metrik disimpan.'); await reload(); } catch (e) { bad(e.message); } finally { setBusy(false); } };
  const review = async (d, status) => {
    const note = window.prompt(status === 'implemented' ? 'Catatan pelaksanaan (opsional):' : 'Catatan hasil (wajib):', '');
    if (note === null || (status !== 'implemented' && !note.trim())) return;
    try { await api.post(`/bi/decisions/${d.id}/review`, { status, outcomeNote: note }); ok('Status keputusan diperbarui.'); await reload(); } catch (e) { bad(e.message); }
  };
  const mlabel = (k) => metrics.find((m) => m.key === k)?.label || '-';
  const today = todayStr();
  return (
    <div data-testid="decisions-tab">
      <button onClick={() => setForm(blank())} style={btn('#28a745')} data-testid="add-decision">+ Catat keputusan</button>
      <table style={{ ...tableStyle, marginTop: '10px' }}>
        <thead><tr><th style={headCell}>Keputusan</th><th style={headCell}>PIC</th><th style={headCell}>Metrik dipantau</th><th style={headCell}>Dasar → Sekarang</th><th style={headCell}>Tinjau</th><th style={headCell}>Status</th><th style={headCell} /></tr></thead>
        <tbody>
          {list.map((d) => (
            <tr key={d.id} data-testid={`dec-row-${d.title}`}>
              <td style={cell}><b>{d.title}</b><div style={{ fontSize: '12px', color: '#555' }}>{d.decision}</div>{d.outcomeNote && <div style={{ fontSize: '12px', color: '#155724' }}>Hasil: {d.outcomeNote}</div>}</td><td style={cell}>{d.ownerName}</td><td style={cell}>{mlabel(d.metricKey)}</td>
              <td style={cell}>{d.metricKey ? `${d.baselineHasData ? fmtVal('num', d.baselineValue) : '—'} → ${d.reviewAt || d.reviewedAt ? (d.reviewHasData ? fmtVal('num', d.reviewValue) : '—') : 'belum ditinjau'}` : '-'}{d.effectiveness && <div style={{ color: (EFF[d.effectiveness] || [])[1], fontWeight: 'bold', fontSize: '12px' }}>{(EFF[d.effectiveness] || [d.effectiveness])[0]}</div>}</td>
              <td style={{ ...cell, color: d.status !== 'reviewed' && d.status !== 'dropped' && d.reviewDate < today ? '#a71d2a' : undefined }}>{fmtDate(d.reviewDate)}</td><td style={cell}>{{ planned: 'Direncanakan', implemented: 'Dilaksanakan', reviewed: 'Sudah ditinjau', dropped: 'Dibatalkan' }[d.status]}</td>
              <td style={cell}>{d.status === 'planned' && <button onClick={() => review(d, 'implemented')} style={btn('#17a2b8')} data-testid={`dec-impl-${d.title}`}>Dilaksanakan</button>}{['planned', 'implemented'].includes(d.status) && <><button onClick={() => review(d, 'reviewed')} style={btn('#28a745')} data-testid={`dec-review-${d.title}`}>Tinjau hasil</button><button onClick={() => review(d, 'dropped')} style={btn('#6c757d')}>Batalkan</button></>}</td>
            </tr>
          ))}
          {list.length === 0 && <tr><td style={cell} colSpan={7}>Belum ada keputusan.</td></tr>}
        </tbody>
      </table>
      {form && (
        <Modal title="Keputusan berbasis data" onClose={() => setForm(null)} width={760}>
          <Grid>
            <FormField label="Judul *" basis="100%"><input value={form.title} onChange={(e) => setForm({ ...form, title: e.target.value })} style={inputStyle} data-testid="dc-title" /></FormField>
            <FormField label="Temuan" basis="100%"><textarea value={form.finding} onChange={(e) => setForm({ ...form, finding: e.target.value })} style={{ ...inputStyle, minHeight: '48px' }} /></FormField>
            <FormField label="Rekomendasi analis" basis="100%"><textarea value={form.recommendation} onChange={(e) => setForm({ ...form, recommendation: e.target.value })} style={{ ...inputStyle, minHeight: '48px' }} /></FormField>
            <FormField label="Keputusan yang diambil *" basis="100%"><textarea value={form.decision} onChange={(e) => setForm({ ...form, decision: e.target.value })} style={{ ...inputStyle, minHeight: '48px' }} data-testid="dc-decision" /></FormField>
            <FormField label="Penanggung jawab *" basis="30%"><input value={form.ownerName} onChange={(e) => setForm({ ...form, ownerName: e.target.value })} style={inputStyle} data-testid="dc-owner" /></FormField>
            <FormField label="Tinjau hasil pada *" basis="22%"><input type="date" value={form.reviewDate} onChange={(e) => setForm({ ...form, reviewDate: e.target.value })} style={inputStyle} /></FormField>
            <FormField label="Metrik yang dipantau" basis="40%"><select value={form.metricKey} onChange={(e) => setForm({ ...form, metricKey: e.target.value })} style={inputStyle} data-testid="dc-metric"><option value="">— tanpa pemantauan metrik —</option>{metrics.map((m) => <option key={m.key} value={m.key}>{m.label}</option>)}</select></FormField>
          </Grid>
          <button disabled={busy || !form.title.trim() || !form.decision.trim() || !form.ownerName.trim()} onClick={save} style={btn('#28a745')} data-testid="save-decision">Simpan</button>
        </Modal>
      )}
    </div>
  );
}

// 10.6 Budget vs Actual Analysis
export function BudgetActualModule({ role }) {
  const mgr = ['manager', 'admin', 'super_admin'].includes(normRole(role));
  const [key, setKey] = useState(0);
  const [cur, setCur] = useState({ id: '' });
  const [msg, setMsg] = useState(null);
  const [form, setForm] = useState(null);
  const { data: vars, reload } = useData('/bi/variance');
  const ok = (text) => setMsg({ type: 'ok', text });
  const bad = (text) => setMsg({ type: 'err', text });
  const open = (row) => {
    const v = vars.find((x) => x.key === row.key && x.source === cur.id) || {};
    setForm({ row, explanation: v.explanation || '', action: v.action || '', actionOwner: v.actionOwner || '', dueDate: v.dueDate || addDaysStr(todayStr(), 14), revision: v.revisionRequested === true, revisionNote: v.revisionNote || '', close: false });
  };
  const save = async () => {
    const f = form;
    const label = f.row.account || f.row.project || f.row.period || f.row.costCenter || '';
    try {
      await api.post('/bi/variance', { source: cur.id, key: f.row.key, label, variance: Number(f.row.variance || 0), explanation: f.explanation, action: f.action, actionOwner: f.actionOwner, dueDate: f.action ? f.dueDate : '', revisionRequested: f.revision, revisionNote: f.revisionNote, close: f.close });
      setForm(null); ok('Penjelasan/tindak lanjut disimpan.'); await reload(); setKey((k) => k + 1);
    } catch (e) { bad(e.message); }
  };
  return (
    <div data-testid="budget-actual-module">
      <Head icon="⚖️" title="Budget vs Actual Analysis" intro="Anggaran yang disetujui dibandingkan dengan realisasi: selisih nominal dan persentase, penanda di luar toleransi, penjelasan pemilik anggaran, serta tindakan korektif atau permintaan revisi oleh manajemen." />
      <Notice msg={msg} onClose={() => setMsg(null)} />
      <ReportCenter category="budget" resultKey={key} onRun={(r, id) => setCur({ id })} rowAction={(row) => row.key ? <button onClick={() => open(row)} style={btn(row.flag ? '#fd7e14' : '#17a2b8')} data-testid="var-open">{row.explanation || row.actionState ? 'Ubah' : 'Jelaskan'}</button> : null} actionLabel="Penjelasan / tindakan" />
      {form && (
        <Modal title="Penjelasan selisih & tindakan korektif" onClose={() => setForm(null)} width={700}>
          <p style={{ fontSize: '13px' }}><b>{form.row.account || form.row.project || form.row.period}</b> — selisih {fmtVal('money', Number(form.row.variance))} ({fmtVal('pct', form.row.variancePct)}) {form.row.flag ? <b style={{ color: '#a71d2a' }}>· {form.row.flag}</b> : null}</p>
          <FormField label="Penjelasan penyebab (pemilik anggaran)" basis="100%"><textarea value={form.explanation} onChange={(e) => setForm({ ...form, explanation: e.target.value })} style={{ ...inputStyle, minHeight: '70px' }} data-testid="var-explanation" /></FormField>
          {mgr ? (
            <>
              <h4 style={{ margin: '8px 0' }}>Keputusan manajemen</h4>
              <Grid>
                <FormField label="Tindakan korektif" basis="100%"><input value={form.action} onChange={(e) => setForm({ ...form, action: e.target.value })} style={inputStyle} data-testid="var-action" /></FormField>
                <FormField label="PIC tindakan" basis="40%"><input value={form.actionOwner} onChange={(e) => setForm({ ...form, actionOwner: e.target.value })} style={inputStyle} /></FormField>
                <FormField label="Tenggat" basis="25%"><input type="date" value={form.dueDate} onChange={(e) => setForm({ ...form, dueDate: e.target.value })} style={inputStyle} /></FormField>
              </Grid>
              <label style={{ display: 'block', margin: '6px 0' }}><input type="checkbox" checked={form.revision} onChange={(e) => setForm({ ...form, revision: e.target.checked })} data-testid="var-revision" /> Ajukan revisi anggaran (bila diperbolehkan)</label>
              {form.revision && <FormField label="Alasan revisi *" basis="100%"><input value={form.revisionNote} onChange={(e) => setForm({ ...form, revisionNote: e.target.value })} style={inputStyle} data-testid="var-revision-note" /></FormField>}
              <label style={{ display: 'block', margin: '6px 0' }}><input type="checkbox" checked={form.close} onChange={(e) => setForm({ ...form, close: e.target.checked })} /> Tutup (selisih sudah ditangani)</label>
            </>
          ) : <p style={{ fontSize: '12px', color: '#777' }}>Tindakan korektif dan permintaan revisi ditetapkan oleh Manager/Admin.</p>}
          <button onClick={save} style={btn('#28a745')} data-testid="save-variance">Simpan</button>
        </Modal>
      )}
    </div>
  );
}
