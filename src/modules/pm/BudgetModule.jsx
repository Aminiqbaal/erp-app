import React, { useState, useEffect, useCallback } from 'react';
import { useData, Notice, Modal, FormField, Grid, KV, ApprovalPanel, HistoryTable, inputStyle, cell, headCell, tableStyle, fmtDate, normRole, rupiah as rp } from '../procurement/procShared';
import { Kpi, PmBadge, ProjectPicker, COST_CAT, api, btn, pctTxt, askNote } from './pmShared';

const blankLine = () => ({ taskId: '', category: 'material', description: '', quantity: 1, unitCost: 0 });
const LINE_CAT = ['labor', 'material', 'service', 'overhead', 'travel', 'other', 'contingency'];

// 9.4 Project Budgeting
export default function BudgetModule({ role }) {
  const mgr = ['manager', 'admin', 'super_admin'].includes(normRole(role));
  const [pid, setPid] = useState('');
  const [proj, setProj] = useState(null);
  const [bud, setBud] = useState(null);
  const [usage, setUsage] = useState(null);
  const [lines, setLines] = useState([]);
  const [msg, setMsg] = useState(null);
  const [chg, setChg] = useState(null);
  const [busy, setBusy] = useState(false);
  const { data: tasks } = useData(pid ? `/pm/tasks?projectId=${pid}` : '/pm/tasks?projectId=none');
  const ok = (text) => setMsg({ type: 'ok', text });
  const bad = (text) => setMsg({ type: 'err', text });

  const load = useCallback(async () => {
    if (!pid) return;
    try {
      const [b, u] = await Promise.all([api.get(`/pm/projects/${pid}/budget`), api.get(`/pm/projects/${pid}/costs`)]);
      setBud(b); setUsage(u); setLines((b.lines || []).map((l) => ({ taskId: l.taskId || '', category: l.category, description: l.description, quantity: l.quantity, unitCost: l.unitCost })));
    } catch (e) { bad(e.message); }
  }, [pid]);
  useEffect(() => { load(); }, [load, proj?.status]);

  const editable = proj?.status === 'planning' && bud && ['none', 'draft', 'revision', 'rejected'].includes(bud.status);
  const total = lines.reduce((a, l) => a + (Number(l.quantity) || 0) * (Number(l.unitCost) || 0), 0);
  const setLine = (i, p) => setLines(lines.map((l, k) => (k === i ? { ...l, ...p } : l)));
  const run = async (fn, text) => { setBusy(true); try { await fn(); ok(text); await load(); } catch (e) { bad(e.message); } finally { setBusy(false); } };
  const save = () => run(() => api.put(`/pm/projects/${pid}/budget`, { lines: lines.map((l) => ({ ...l, quantity: Number(l.quantity), unitCost: Number(l.unitCost) })) }), 'Anggaran disimpan sebagai draft.');
  const submit = () => run(() => api.post(`/pm/projects/${pid}/budget/submit`, {}), 'Anggaran diajukan untuk ditinjau Finance dan manajemen.');
  const sendChange = async () => {
    setBusy(true);
    try { await api.post('/pm/changes', { projectId: pid, type: 'budget', title: chg.title, reason: chg.reason, impactCost: Number(chg.impactCost), impactDays: 0, revenueDelta: 0, budgetCategory: chg.category }); setChg(null); ok('Change request anggaran dibuat (draft) — ajukan dari menu Project Planning › Change Control.'); }
    catch (e) { bad(e.message); } finally { setBusy(false); }
  };
  return (
    <div data-testid="budget-module">
      <h2 style={{ marginTop: 0 }}>💰 Project Budgeting</h2>
      <p style={{ color: '#666', marginTop: 0 }}>Susun anggaran per work package dan kategori (tenaga kerja, material, jasa, overhead), ajukan untuk persetujuan Finance/manajemen, lalu pantau penggunaannya. Setelah disetujui, perubahan lewat change control.</p>
      <Notice msg={msg} onClose={() => setMsg(null)} />
      <ProjectPicker value={pid} onChange={(id, p) => { setPid(id); setProj(p); }} statuses={['planning', 'plan_review', 'active', 'completed']} testid="budget-project" />
      {pid && bud && (
        <div>
          <div style={{ display: 'flex', gap: '10px', flexWrap: 'wrap', margin: '8px 0 12px' }}>
            <Kpi testid="bd-status" label="Status anggaran" value={<PmBadge status={bud.status} />} sub={`estimasi awal ${rp(bud.estimatedCost)}`} />
            <Kpi testid="bd-total" label="Total diusulkan" value={rp(editable ? total : bud.total)} />
            <Kpi testid="bd-bac" label="Anggaran disetujui (BAC)" value={rp(usage?.bac)} sub={usage?.adjustments ? `termasuk perubahan ${rp(usage.adjustments)}` : ''} />
            <Kpi testid="bd-used" label="Aktual + komitmen" value={rp((usage?.actual || 0) + (usage?.committed || 0))} sub={`${pctTxt(usage?.usedPct)} dari anggaran`} />
            <Kpi testid="bd-left" label="Sisa anggaran" value={rp(usage?.remaining)} tone={usage?.remaining < 0 ? '#fff4f4' : undefined} />
          </div>
          {(usage?.alerts || []).map((a, i) => <div key={i} style={{ background: '#fff3cd', color: '#856404', padding: '6px 10px', borderRadius: '4px', margin: '4px 0', fontSize: '13px' }}>⚠ {a}</div>)}
          {proj.status !== 'planning' && bud.status === 'none' && <p style={{ color: '#777' }}>Anggaran belum disusun. Penyusunan dilakukan saat proyek berstatus Perencanaan.</p>}
          <h4>Rincian anggaran</h4>
          <div style={{ overflowX: 'auto' }}>
            <table style={tableStyle} data-testid="budget-lines">
              <thead><tr><th style={headCell}>#</th><th style={headCell}>Work package / task</th><th style={headCell}>Kategori</th><th style={headCell}>Uraian</th><th style={headCell}>Qty</th><th style={headCell}>Biaya satuan</th><th style={headCell}>Jumlah</th><th style={headCell} /></tr></thead>
              <tbody>
                {lines.map((l, i) => (
                  <tr key={i}>
                    <td style={cell}>{i + 1}</td>
                    <td style={cell}><select disabled={!editable} value={l.taskId} onChange={(e) => setLine(i, { taskId: e.target.value })} style={inputStyle}><option value="">— umum —</option>{tasks.map((t) => <option key={t.id} value={t.id}>{t.wbsCode} {t.name}</option>)}</select></td>
                    <td style={cell}><select disabled={!editable} value={l.category} onChange={(e) => setLine(i, { category: e.target.value })} style={inputStyle} data-testid={`bl-cat-${i}`}>{LINE_CAT.map((k) => <option key={k} value={k}>{COST_CAT[k]}</option>)}</select></td>
                    <td style={cell}><input disabled={!editable} value={l.description} onChange={(e) => setLine(i, { description: e.target.value })} style={inputStyle} data-testid={`bl-desc-${i}`} /></td>
                    <td style={cell}><input disabled={!editable} type="number" min="0" step="any" value={l.quantity} onChange={(e) => setLine(i, { quantity: e.target.value })} style={{ ...inputStyle, width: '80px' }} data-testid={`bl-qty-${i}`} /></td>
                    <td style={cell}><input disabled={!editable} type="number" min="0" value={l.unitCost} onChange={(e) => setLine(i, { unitCost: e.target.value })} style={{ ...inputStyle, width: '130px' }} data-testid={`bl-unit-${i}`} /></td>
                    <td style={{ ...cell, textAlign: 'right' }}>{rp((Number(l.quantity) || 0) * (Number(l.unitCost) || 0))}</td>
                    <td style={cell}>{editable && <button onClick={() => setLines(lines.filter((_, k) => k !== i))} style={btn('#dc3545')}>Hapus</button>}</td>
                  </tr>
                ))}
                {lines.length === 0 && <tr><td style={cell} colSpan={8}>Belum ada baris anggaran.</td></tr>}
                <tr style={{ fontWeight: 600 }}><td colSpan={6} style={{ ...cell, textAlign: 'right' }}>Total</td><td style={{ ...cell, textAlign: 'right' }} data-testid="budget-total">{rp(total)}</td><td style={cell} /></tr>
              </tbody>
            </table>
          </div>
          <div style={{ margin: '10px 0' }}>
            {editable && <button onClick={() => setLines([...lines, blankLine()])} style={btn('#17a2b8')} data-testid="add-bline">+ Baris</button>}
            {editable && <button disabled={busy || lines.length === 0} onClick={save} style={btn('#28a745')} data-testid="save-budget">Simpan draft</button>}
            {proj.status === 'planning' && ['draft', 'revision', 'rejected'].includes(bud.status) && <button disabled={busy} onClick={submit} style={btn('#6f42c1')} data-testid="submit-budget">Ajukan persetujuan</button>}
            {bud.status === 'approved' && ['planning', 'plan_review', 'active'].includes(proj.status) && <button onClick={() => setChg({ title: '', reason: '', impactCost: 0, category: 'other' })} style={btn('#fd7e14')} data-testid="budget-change">Ajukan perubahan anggaran</button>}
          </div>
          {bud.status !== 'none' && <ApprovalPanel type="pmbudget" doc={bud} role={role} onDone={async (m) => { ok(m); await load(); }} onError={bad} />}
          {(bud.adjustments || []).length > 0 && (
            <div style={{ margin: '10px 0' }}><b>Penyesuaian anggaran (change control)</b>
              <table style={tableStyle}><tbody>{bud.adjustments.map((a, i) => <tr key={i}><td style={cell}>{a.changeNumber}</td><td style={cell}>{a.reason}</td><td style={cell}>{COST_CAT[a.category]}</td><td style={{ ...cell, textAlign: 'right' }}>{rp(a.amount)}</td><td style={cell}>{fmtDate(a.date)}</td></tr>)}</tbody></table>
            </div>
          )}
          <h4>Penggunaan anggaran</h4>
          {usage && (
            <table style={tableStyle} data-testid="usage-table">
              <thead><tr><th style={headCell}>Kategori</th><th style={headCell}>Anggaran</th><th style={headCell}>Aktual</th><th style={headCell}>Komitmen</th><th style={headCell}>Sisa</th><th style={headCell}>Terpakai</th></tr></thead>
              <tbody>{usage.rows.map((r) => <tr key={r.category} style={{ background: r.usedPct > 100 ? '#fff4f4' : undefined }}><td style={cell}>{r.label}</td><td style={{ ...cell, textAlign: 'right' }}>{rp(r.budget)}</td><td style={{ ...cell, textAlign: 'right' }}>{rp(r.actual)}</td><td style={{ ...cell, textAlign: 'right' }}>{rp(r.committed)}</td><td style={{ ...cell, textAlign: 'right' }}>{rp(r.remaining)}</td><td style={cell}>{r.budget > 0 ? pctTxt(r.usedPct) : '-'}</td></tr>)}</tbody>
            </table>
          )}
          <HistoryTable history={bud.history} />
        </div>
      )}
      {chg && (
        <Modal title="Perubahan anggaran" onClose={() => setChg(null)} width={620}>
          <Grid>
            <FormField label="Judul *" basis="100%"><input value={chg.title} onChange={(e) => setChg({ ...chg, title: e.target.value })} style={inputStyle} data-testid="bc-title" /></FormField>
            <FormField label="Alasan *" basis="100%"><input value={chg.reason} onChange={(e) => setChg({ ...chg, reason: e.target.value })} style={inputStyle} data-testid="bc-reason" /></FormField>
            <FormField label="Selisih biaya (Rp, boleh negatif) *" basis="40%"><input type="number" value={chg.impactCost} onChange={(e) => setChg({ ...chg, impactCost: e.target.value })} style={inputStyle} data-testid="bc-cost" /></FormField>
            <FormField label="Kategori" basis="30%"><select value={chg.category} onChange={(e) => setChg({ ...chg, category: e.target.value })} style={inputStyle}>{Object.entries(COST_CAT).map(([k, v]) => <option key={k} value={k}>{v}</option>)}</select></FormField>
          </Grid>
          <button disabled={busy || !chg.title.trim() || !chg.reason.trim()} onClick={sendChange} style={btn('#28a745')} data-testid="confirm-budget-change">Buat change request</button>
        </Modal>
      )}
    </div>
  );
}
