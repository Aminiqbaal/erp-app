import React, { useState, useEffect, useCallback } from 'react';
import { TabBar } from '../../components/hrShared';
import { useData, Notice, Modal, FormField, Grid, inputStyle, cell, headCell, tableStyle, fmtDate, normRole, rupiah as rp } from '../procurement/procShared';
import { Kpi, PmBadge, Rag, ProjectPicker, COST_CAT, idx, api, btn, pctTxt, todayStr, askNote } from './pmShared';

const MANUAL = ['material', 'service', 'overhead', 'travel', 'other'];

// 9.5 Cost Tracking
export default function CostModule({ role }) {
  const mgr = ['manager', 'admin', 'super_admin'].includes(normRole(role));
  const [pid, setPid] = useState('');
  const [tab, setTab] = useState('report');
  const [msg, setMsg] = useState(null);
  const ok = (text) => setMsg({ type: 'ok', text });
  const bad = (text) => setMsg({ type: 'err', text });
  return (
    <div data-testid="cost-module">
      <h2 style={{ marginTop: 0 }}>📉 Cost Tracking</h2>
      <p style={{ color: '#666', marginTop: 0 }}>Biaya aktual dan komitmen dari timesheet, pembelian (procurement via cost center proyek), dan entri biaya manual yang diverifikasi. Dibandingkan dengan anggaran, lengkap dengan CPI, forecast biaya akhir, dan tindakan korektif.</p>
      <Notice msg={msg} onClose={() => setMsg(null)} />
      <ProjectPicker value={pid} onChange={(id) => setPid(id)} statuses={['planning', 'plan_review', 'active', 'completed']} testid="cost-project" />
      {pid && (
        <>
          <TabBar tabs={[['report', 'Laporan Biaya'], ['entries', 'Entri Biaya']]} value={tab} onChange={setTab} />
          {tab === 'report' ? <Report pid={pid} ok={ok} bad={bad} /> : <Entries pid={pid} mgr={mgr} ok={ok} bad={bad} />}
        </>
      )}
    </div>
  );
}

function Report({ pid, ok, bad }) {
  const [r, setR] = useState(null);
  const load = useCallback(async () => { try { setR(await api.get(`/pm/projects/${pid}/costs`)); } catch (e) { bad(e.message); } }, [pid]); // eslint-disable-line react-hooks/exhaustive-deps
  useEffect(() => { load(); }, [load]);
  if (!r) return <p>Memuat…</p>;
  const action = async () => {
    const t = askNote('Tindakan korektif biaya (judul):');
    if (!t) return;
    try { await api.post('/pm/issues', { projectId: pid, type: 'action', title: t, description: `Dibuat dari laporan biaya: aktual ${rp(r.actual)}, komitmen ${rp(r.committed)}, EAC ${rp(r.eac)}, CPI ${idx(r.cpi)}`, severity: r.costRag === 'red' ? 'high' : 'medium', ownerName: '', dueDate: '', response: '' }); ok('Tindakan korektif dicatat di issue log (menu Progress Monitoring).'); } catch (e) { bad(e.message); }
  };
  return (
    <div data-testid="cost-report">
      {r.pendingVerification > 0 && <div style={{ background: '#fff3cd', color: '#856404', padding: '6px 10px', borderRadius: '4px', margin: '4px 0', fontSize: '13px' }}>{r.pendingVerification} entri biaya/timesheet masih menunggu verifikasi dan belum dihitung.</div>}
      {(r.alerts || []).map((a, i) => <div key={i} style={{ background: '#f8d7da', color: '#721c24', padding: '6px 10px', borderRadius: '4px', margin: '4px 0', fontSize: '13px' }} data-testid="cost-alert">⚠ {a}</div>)}
      <div style={{ display: 'flex', gap: '10px', flexWrap: 'wrap', margin: '10px 0' }}>
        <Kpi testid="ct-bac" label="Anggaran (BAC)" value={rp(r.bac)} sub={r.baselineBac ? `baseline ${rp(r.baselineBac)}` : r.budgetStatus === 'approved' ? '' : 'anggaran belum disetujui'} />
        <Kpi testid="ct-actual" label="Biaya aktual" value={rp(r.actual)} />
        <Kpi testid="ct-committed" label="Komitmen" value={rp(r.committed)} />
        <Kpi testid="ct-remaining" label="Sisa anggaran" value={rp(r.remaining)} sub={`${pctTxt(r.usedPct)} terpakai`} tone={r.remaining < 0 ? '#fff4f4' : undefined} />
        <Kpi testid="ct-eac" label="Forecast biaya akhir (EAC)" value={rp(r.eac)} sub={`ETC ${rp(r.etc)} · VAC ${rp(r.vac)}`} />
        <Kpi testid="ct-cpi" label="CPI" value={<span>{idx(r.cpi)} <Rag value={r.costRag} /></span>} sub={`progres ${pctTxt(r.progress)} · EV ${rp(r.ev)}`} />
      </div>
      <h4>Anggaran vs aktual vs komitmen</h4>
      <table style={tableStyle} data-testid="cost-rows">
        <thead><tr><th style={headCell}>Kelompok biaya</th><th style={headCell}>Anggaran</th><th style={headCell}>Aktual</th><th style={headCell}>Komitmen</th><th style={headCell}>Sisa</th><th style={headCell}>Terpakai</th></tr></thead>
        <tbody>{r.rows.map((x) => <tr key={x.category} style={{ background: x.usedPct > 100 ? '#fff4f4' : undefined }}><td style={cell}>{x.label}</td><td style={{ ...cell, textAlign: 'right' }}>{rp(x.budget)}</td><td style={{ ...cell, textAlign: 'right' }}>{rp(x.actual)}</td><td style={{ ...cell, textAlign: 'right' }}>{rp(x.committed)}</td><td style={{ ...cell, textAlign: 'right' }}>{rp(x.remaining)}</td><td style={cell}>{x.budget > 0 ? pctTxt(x.usedPct) : '-'}</td></tr>)}</tbody>
      </table>
      <Grid>
        <div style={{ flex: '1 1 300px' }}>
          <h4>Sumber biaya aktual</h4>
          <table style={tableStyle}><tbody>
            <tr><td style={cell}>Tenaga kerja (timesheet disetujui)</td><td style={{ ...cell, textAlign: 'right' }}>{rp(r.sources.labor)}</td></tr>
            <tr><td style={cell}>Pembelian (invoice supplier, cost center {r.costCenter || 'tidak ditautkan'})</td><td style={{ ...cell, textAlign: 'right' }}>{rp(r.sources.procurement)}</td></tr>
            <tr><td style={cell}>Entri biaya manual (terverifikasi)</td><td style={{ ...cell, textAlign: 'right' }}>{rp(r.sources.manual)}</td></tr>
            <tr><td style={cell}>Alokasi overhead</td><td style={{ ...cell, textAlign: 'right' }}>{rp(r.sources.overhead)}</td></tr>
          </tbody></table>
        </div>
        <div style={{ flex: '1 1 300px' }}>
          <h4>Sumber komitmen</h4>
          <table style={tableStyle}><tbody>
            <tr><td style={cell}>PO terbuka & PR (procurement)</td><td style={{ ...cell, textAlign: 'right' }}>{rp(r.committedSources.procurement)}</td></tr>
            <tr><td style={cell}>Komitmen manual (terverifikasi)</td><td style={{ ...cell, textAlign: 'right' }}>{rp(r.committedSources.manual)}</td></tr>
            <tr><td style={cell}>Sisa jam alokasi tenaga kerja</td><td style={{ ...cell, textAlign: 'right' }}>{rp(r.committedSources.labor)}</td></tr>
          </tbody></table>
        </div>
      </Grid>
      <div style={{ margin: '10px 0' }}><button onClick={action} style={btn('#fd7e14')} data-testid="cost-action">Catat tindakan korektif</button><button onClick={load} style={btn('#17a2b8')}>Muat ulang</button></div>
    </div>
  );
}

function Entries({ pid, mgr, ok, bad }) {
  const { data: list, reload } = useData(`/pm/costs?projectId=${pid}`);
  const { data: tasks } = useData(`/pm/tasks?projectId=${pid}`);
  const [form, setForm] = useState(null);
  const [busy, setBusy] = useState(false);
  const blank = () => ({ kind: 'actual', category: 'material', amount: '', date: todayStr(), description: '', vendor: '', reference: '', taskId: '' });
  const save = async () => {
    setBusy(true);
    const body = { ...form, projectId: pid, amount: Number(form.amount) };
    try { if (form.id) await api.put(`/pm/costs/${form.id}`, body); else await api.post('/pm/costs', body); setForm(null); ok('Entri biaya dicatat; menunggu verifikasi.'); await reload(); } catch (e) { bad(e.message); } finally { setBusy(false); }
  };
  const act = async (c, path, body, text) => { try { await api.post(`/pm/costs/${c.id}/${path}`, body || {}); ok(text); await reload(); } catch (e) { bad(e.message); } };
  const del = async (c) => { if (!window.confirm('Hapus entri?')) return; try { await api.del(`/pm/costs/${c.id}`); ok('Entri dihapus.'); await reload(); } catch (e) { bad(e.message); } };
  return (
    <div data-testid="entries-tab">
      <button onClick={() => setForm(blank())} style={btn('#28a745')} data-testid="add-cost">+ Entri biaya</button>
      <table style={{ ...tableStyle, marginTop: '10px' }}>
        <thead><tr><th style={headCell}>Tanggal</th><th style={headCell}>Jenis</th><th style={headCell}>Kategori</th><th style={headCell}>Uraian</th><th style={headCell}>Vendor / ref</th><th style={headCell}>Jumlah</th><th style={headCell}>Status</th><th style={headCell} /></tr></thead>
        <tbody>
          {list.map((c) => (
            <tr key={c.id} data-testid={`cost-row-${c.description}`}>
              <td style={cell}>{fmtDate(c.date)}</td><td style={cell}>{c.kind === 'committed' ? 'Komitmen' : 'Aktual'}</td><td style={cell}>{COST_CAT[c.category]}</td><td style={cell}>{c.description}{c.taskName ? <div style={{ fontSize: '11px', color: '#777' }}>{c.taskName}</div> : null}</td>
              <td style={cell}>{[c.vendor, c.reference].filter(Boolean).join(' / ')}</td><td style={{ ...cell, textAlign: 'right' }}>{rp(c.amount)}</td><td style={cell}><PmBadge status={c.status === 'submitted' ? 'submitted' : c.status === 'verified' ? 'verified' : 'rejected'} /></td>
              <td style={cell}>
                {mgr && c.status === 'submitted' && <><button onClick={() => act(c, 'verify', {}, 'Entri diverifikasi dan dihitung ke biaya proyek.')} style={btn('#28a745')} data-testid={`verify-cost-${c.description}`}>Verifikasi</button><button onClick={() => { const n = askNote('Alasan penolakan (wajib):'); if (n) act(c, 'reject', { note: n }, 'Entri ditolak.'); }} style={btn('#dc3545')}>Tolak</button></>}
                {['submitted', 'rejected'].includes(c.status) && <><button onClick={() => setForm({ ...c })} style={btn('#ffc107', '#000')}>Ubah</button><button onClick={() => del(c)} style={btn('#6c757d')}>Hapus</button></>}
              </td>
            </tr>
          ))}
          {list.length === 0 && <tr><td style={cell} colSpan={8}>Belum ada entri biaya manual.</td></tr>}
        </tbody>
      </table>
      <p style={{ fontSize: '12px', color: '#777' }}>Biaya tenaga kerja otomatis dari timesheet yang disetujui; pembelian otomatis dari procurement bila proyek ditautkan ke cost center.</p>
      {form && (
        <Modal title={form.id ? 'Ubah entri biaya' : 'Entri biaya baru'} onClose={() => setForm(null)} width={720}>
          <Grid>
            <FormField label="Jenis" basis="20%"><select value={form.kind} onChange={(e) => setForm({ ...form, kind: e.target.value })} style={inputStyle} data-testid="ce-kind"><option value="actual">Aktual</option><option value="committed">Komitmen</option></select></FormField>
            <FormField label="Kategori" basis="22%"><select value={form.category} onChange={(e) => setForm({ ...form, category: e.target.value })} style={inputStyle} data-testid="ce-cat">{MANUAL.map((k) => <option key={k} value={k}>{COST_CAT[k]}</option>)}</select></FormField>
            <FormField label="Jumlah (Rp) *" basis="22%"><input type="number" min="0" value={form.amount} onChange={(e) => setForm({ ...form, amount: e.target.value })} style={inputStyle} data-testid="ce-amount" /></FormField>
            <FormField label="Tanggal *" basis="18%"><input type="date" value={form.date} onChange={(e) => setForm({ ...form, date: e.target.value })} style={inputStyle} /></FormField>
            <FormField label="Uraian *" basis="100%"><input value={form.description} onChange={(e) => setForm({ ...form, description: e.target.value })} style={inputStyle} data-testid="ce-desc" /></FormField>
            <FormField label="Vendor" basis="30%"><input value={form.vendor} onChange={(e) => setForm({ ...form, vendor: e.target.value })} style={inputStyle} /></FormField>
            <FormField label="Referensi (no. dokumen)" basis="26%"><input value={form.reference} onChange={(e) => setForm({ ...form, reference: e.target.value })} style={inputStyle} /></FormField>
            <FormField label="Aktivitas / task" basis="36%"><select value={form.taskId} onChange={(e) => setForm({ ...form, taskId: e.target.value })} style={inputStyle}><option value="">—</option>{tasks.map((t) => <option key={t.id} value={t.id}>{t.wbsCode} {t.name}</option>)}</select></FormField>
          </Grid>
          <button disabled={busy} onClick={save} style={btn('#28a745')} data-testid="save-cost">Simpan</button>
        </Modal>
      )}
    </div>
  );
}
