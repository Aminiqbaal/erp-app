import React, { useState } from 'react';
import { api } from '../../api';
import { TabBar } from '../../components/hrShared';
import {
  useData, PStatus, Notice, Modal, KV, Grid, FormField, HistoryTable, btn, inputStyle, cell, headCell, tableStyle, todayISO, normRole, myUid,
} from '../procurement/procShared';
import { num, rp, fmtN, MGR, ADMIN, yearStart, useAccounts, AccountSelect, RangeBar } from './finShared';

const MONTHS = ['Jan', 'Feb', 'Mar', 'Apr', 'Mei', 'Jun', 'Jul', 'Agu', 'Sep', 'Okt', 'Nov', 'Des'];
const thisYear = new Date().getFullYear();

export default function BudgetModule({ role }) {
  const [tab, setTab] = useState('budgets');
  const r = normRole(role);
  return (
    <div>
      <h2 style={{ marginTop: 0 }}>📊 Budgeting &amp; Financial Reporting</h2>
      <p style={{ color: '#666' }}>
        Usulan anggaran per departemen (cost center) → review &amp; konsolidasi Finance → persetujuan manajemen. Anggaran yang disetujui mengendalikan jurnal &amp; pengeluaran kas
        (peringatan / approval / blokir sesuai pengaturan), lalu dibandingkan dengan realisasi GL. Laporan laba rugi dan neraca disusun dari buku besar.
      </p>
      <TabBar tabs={[['budgets', 'Anggaran'], ['cons', 'Konsolidasi'], ['bva', 'Budget vs actual'], ['pl', 'Laba rugi'], ['bs', 'Neraca']]} value={tab} onChange={setTab} />
      {tab === 'budgets' && <Budgets role={r} />}
      {tab === 'cons' && <Consolidated />}
      {tab === 'bva' && <VsActual />}
      {tab === 'pl' && <IncomeStatement />}
      {tab === 'bs' && <BalanceSheet />}
    </div>
  );
}

/* ------------------------------- Anggaran ------------------------------- */
function Budgets({ role }) {
  const list = useData('/finance/budgets');
  const accts = useAccounts();
  const ccs = useData('/cost-centers');
  const [msg, setMsg] = useState(null);
  const [form, setForm] = useState(null);
  const [detail, setDetail] = useState(null);
  const ok = (text) => setMsg({ type: 'ok', text });
  const err = (text) => setMsg({ type: 'err', text });
  const changed = async (doc, text) => { await list.reload(); setDetail(doc ? await api.get(`/finance/budgets/${doc.id}`).catch(() => doc) : null); if (text) ok(text); };
  return (
    <div>
      <Notice msg={msg} onClose={() => setMsg(null)} />
      {list.error && <Notice msg={{ type: 'err', text: list.error }} onClose={() => {}} />}
      <button onClick={() => setForm({})} style={{ ...btn('#28a745'), marginBottom: '10px' }} data-testid="bd-new">+ Usulan anggaran</button>
      <table style={tableStyle}>
        <thead><tr>{['No.', 'Tahun', 'Cost center', 'Judul', 'Ver.', 'Pendapatan', 'Beban', 'Hasil rencana', 'Status', ''].map((h) => <th key={h} style={headCell}>{h}</th>)}</tr></thead>
        <tbody>
          {list.data.map((b) => (
            <tr key={b.id} data-testid={`bd-row-${b.budgetNumber}`}>
              <td style={cell}><b>{b.budgetNumber}</b></td><td style={cell}>{b.year}</td><td style={cell}>{b.costCenterName}</td><td style={cell}>{b.title}</td><td style={cell}>V{b.version}</td>
              <td style={{ ...cell, textAlign: 'right' }}>{rp(b.totalRevenue)}</td><td style={{ ...cell, textAlign: 'right' }}>{rp(b.totalExpense)}</td><td style={{ ...cell, textAlign: 'right' }}>{rp(b.plannedResult)}</td>
              <td style={cell}><PStatus status={b.status} /></td>
              <td style={cell}><button onClick={async () => { try { setDetail(await api.get(`/finance/budgets/${b.id}`)); } catch (e) { err(e.message); } }} style={btn('#17a2b8')} data-testid={`bd-open-${b.budgetNumber}`}>Rincian</button></td>
            </tr>
          ))}
          {list.data.length === 0 && <tr><td colSpan={10} style={{ ...cell, textAlign: 'center', color: '#888' }}>Belum ada anggaran.</td></tr>}
        </tbody>
      </table>
      {form && <BudgetForm budget={form.budget} accounts={accts.active.filter((a) => ['revenue', 'expense'].includes(a.type))} ccs={ccs.data.filter((c) => c.active !== false)} onClose={() => setForm(null)} onError={err} onSaved={async (doc) => { setForm(null); await list.reload(); setDetail(doc); ok(`Anggaran ${doc.budgetNumber} tersimpan sebagai draft.`); }} />}
      {detail && <BudgetDetail b={detail} role={role} onClose={() => setDetail(null)} onChanged={changed} onError={err} onEdit={() => { setForm({ budget: detail }); setDetail(null); }} />}
    </div>
  );
}

function BudgetForm({ budget, accounts, ccs, onClose, onSaved, onError }) {
  const [f, setF] = useState({ year: budget?.year || thisYear, costCenterId: budget?.costCenterId || '', title: budget?.title || '', assumptions: budget?.assumptions || '' });
  const [lines, setLines] = useState((budget?.lines || []).map((l) => ({ accountCode: l.accountCode, months: l.months.map((m) => m || ''), note: l.note || '' })));
  const [busy, setBusy] = useState(false);
  const setL = (i, patch) => setLines(lines.map((l, k) => (k === i ? { ...l, ...patch } : l)));
  const setM = (i, m, v) => setL(i, { months: lines[i].months.map((x, k) => (k === m ? v : x)) });
  const spread = (i) => { const a = window.prompt('Anggaran setahun (dibagi rata 12 bulan):'); if (a && num(a) > 0) setL(i, { months: Array(12).fill(Math.round((num(a) / 12) * 100) / 100) }); };
  const save = async () => {
    setBusy(true);
    try {
      const body = { ...f, year: Number(f.year), lines: lines.map((l) => ({ accountCode: l.accountCode, note: l.note, months: l.months.map(num) })) };
      onSaved(budget ? await api.put(`/finance/budgets/${budget.id}`, body) : await api.post('/finance/budgets', body));
    } catch (e) { onError(e.message); } finally { setBusy(false); }
  };
  return (
    <Modal title={budget ? `Ubah ${budget.budgetNumber}` : 'Usulan anggaran baru'} onClose={onClose} width={1300}>
      <Grid>
        <FormField label="Tahun *" basis="10%"><select value={f.year} disabled={!!budget} onChange={(e) => setF({ ...f, year: e.target.value })} style={inputStyle} data-testid="bf-year">{[thisYear - 1, thisYear, thisYear + 1, thisYear + 2, thisYear + 3].map((y) => <option key={y} value={y}>{y}</option>)}</select></FormField>
        <FormField label="Cost center / departemen" basis="26%"><select value={f.costCenterId} disabled={!!budget} onChange={(e) => setF({ ...f, costCenterId: e.target.value })} style={inputStyle} data-testid="bf-cc"><option value="">Perusahaan (tanpa cost center)</option>{ccs.map((c) => <option key={c.id} value={c.id}>{c.code} — {c.name}</option>)}</select></FormField>
        <FormField label="Judul *" basis="28%"><input value={f.title} maxLength={100} onChange={(e) => setF({ ...f, title: e.target.value })} style={inputStyle} data-testid="bf-title" /></FormField>
        <FormField label="Asumsi perencanaan" basis="34%"><input value={f.assumptions} maxLength={1000} onChange={(e) => setF({ ...f, assumptions: e.target.value })} style={inputStyle} data-testid="bf-assump" /></FormField>
      </Grid>
      <div style={{ overflowX: 'auto' }}>
        <table style={tableStyle}>
          <thead><tr><th style={headCell}>Akun (pendapatan / beban)</th>{MONTHS.map((m) => <th key={m} style={headCell}>{m}</th>)}<th style={headCell}>Total</th><th style={headCell} /></tr></thead>
          <tbody>
            {lines.map((l, i) => (
              <tr key={i}>
                <td style={cell}><AccountSelect value={l.accountCode} onChange={(v) => setL(i, { accountCode: v })} accounts={accounts} testid={`bl-acc-${i}`} /></td>
                {l.months.map((m, k) => <td key={k} style={{ ...cell, padding: '3px' }}><input type="number" min="0" step="any" value={m} onChange={(e) => setM(i, k, e.target.value)} style={{ width: '82px', padding: '4px' }} data-testid={`bl-m-${i}-${k}`} /></td>)}
                <td style={{ ...cell, textAlign: 'right' }} data-testid={`bl-total-${i}`}>{fmtN(l.months.reduce((a, x) => a + num(x), 0))}</td>
                <td style={cell}><button onClick={() => spread(i)} style={btn('#6f42c1')} title="Bagi rata">÷12</button><button onClick={() => setLines(lines.filter((_, k) => k !== i))} style={btn('#dc3545')}>×</button></td>
              </tr>
            ))}
            {lines.length === 0 && <tr><td colSpan={15} style={{ ...cell, textAlign: 'center', color: '#888' }}>Belum ada akun.</td></tr>}
          </tbody>
        </table>
      </div>
      <div style={{ marginTop: '10px' }}>
        <button onClick={() => setLines([...lines, { accountCode: '', months: Array(12).fill(''), note: '' }])} style={btn('#17a2b8')} data-testid="bl-add">+ Akun</button>
        <button disabled={busy} onClick={save} style={btn('#28a745')} data-testid="bf-save">{busy ? 'Menyimpan…' : 'Simpan draft'}</button>
      </div>
    </Modal>
  );
}

function BudgetDetail({ b, role, onClose, onChanged, onError, onEdit }) {
  const [busy, setBusy] = useState(false);
  const notOwn = b.createdBy !== myUid() || role === 'super_admin';
  const run = async (fn, text) => { setBusy(true); try { await onChanged(await fn(), text); } catch (e) { onError(e.message); } finally { setBusy(false); } };
  const post = (p, body, text) => run(() => api.post(`/finance/budgets/${b.id}${p}`, body), text);
  const askNote = (l) => { const n = window.prompt(l); return n && n.trim() ? n.trim() : null; };
  return (
    <Modal title={`${b.budgetNumber} — ${b.title} (V${b.version})`} onClose={onClose} width={1200}>
      <Grid>
        <KV label="Status"><PStatus status={b.status} /></KV><KV label="Tahun">{b.year}</KV><KV label="Cost center">{b.costCenterName}</KV>
        <KV label="Pendapatan">{rp(b.totalRevenue)}</KV><KV label="Beban">{rp(b.totalExpense)}</KV><KV label="Hasil rencana"><b>{rp(b.plannedResult)}</b></KV>
        <KV label="Dibuat oleh">{b.createdByName}</KV><KV label="Direview oleh">{b.reviewedByName || '-'}</KV><KV label="Disetujui oleh">{b.approvedByName || '-'}</KV>
      </Grid>
      {b.assumptions && <p style={{ margin: '4px 0' }}><b>Asumsi:</b> {b.assumptions}</p>}
      {b.revisionReason && <p style={{ margin: '4px 0' }}><b>Alasan revisi:</b> {b.revisionReason}</p>}
      {b.decisionNote && <p style={{ margin: '4px 0', color: '#856404' }}><b>Catatan keputusan:</b> {b.decisionNote}</p>}
      <div style={{ overflowX: 'auto' }}>
        <table style={tableStyle}>
          <thead><tr><th style={headCell}>Akun</th>{MONTHS.map((m) => <th key={m} style={headCell}>{m}</th>)}<th style={headCell}>Total</th></tr></thead>
          <tbody>{(b.lines || []).map((l) => <tr key={l.accountCode} style={{ background: l.accountType === 'revenue' ? '#f6fff6' : undefined }}><td style={cell}>{l.accountCode} — {l.accountName}</td>{l.months.map((m, k) => <td key={k} style={{ ...cell, textAlign: 'right', fontSize: '12px' }}>{m ? fmtN(m) : ''}</td>)}<td style={{ ...cell, textAlign: 'right' }}><b>{fmtN(l.total)}</b></td></tr>)}</tbody>
        </table>
      </div>
      <div style={{ margin: '12px 0' }}>
        {['draft', 'revision'].includes(b.status) && <button disabled={busy} onClick={onEdit} style={btn('#007bff')}>Ubah</button>}
        {['draft', 'revision'].includes(b.status) && <button disabled={busy} onClick={() => post('/submit', {}, 'Anggaran diajukan.')} style={btn('#28a745')} data-testid="bdd-submit">Ajukan</button>}
        {b.status === 'submitted' && MGR.includes(role) && notOwn && <button disabled={busy} onClick={() => post('/review', { note: window.prompt('Catatan review/konsolidasi (opsional):') || '' }, 'Anggaran direview Finance.')} style={btn('#17a2b8')} data-testid="bdd-review">Review (Finance)</button>}
        {b.status === 'reviewed' && ADMIN.includes(role) && notOwn && <button disabled={busy} onClick={() => post('/approve', { note: window.prompt('Catatan persetujuan (opsional):') || '' }, 'Anggaran disetujui manajemen.')} style={btn('#28a745')} data-testid="bdd-approve">Setujui (manajemen)</button>}
        {['submitted', 'reviewed'].includes(b.status) && MGR.includes(role) && notOwn && (
          <>
            <button disabled={busy} onClick={() => { const n = askNote('Bagian yang perlu direvisi (wajib):'); if (n) post('/revise', { note: n }, 'Dikembalikan untuk revisi.'); }} style={btn('#ffc107', '#333')} data-testid="bdd-revise">Minta revisi</button>
            <button disabled={busy} onClick={() => { const n = askNote('Alasan penolakan (wajib):'); if (n) post('/reject', { note: n }, 'Anggaran ditolak.'); }} style={btn('#dc3545')}>Tolak</button>
          </>
        )}
        {b.status === 'reviewed' && !ADMIN.includes(role) && <span style={{ color: '#856404', fontSize: '13px' }}>Menunggu persetujuan manajemen (Admin).</span>}
        {b.status === 'approved' && <button disabled={busy} onClick={() => { const n = askNote('Alasan revisi anggaran (wajib):'); if (n) post('/new-version', { note: n }, 'Versi baru dibuat sebagai draft.'); }} style={btn('#fd7e14')} data-testid="bdd-newver">Buat versi baru</button>}
        {['draft', 'revision', 'rejected'].includes(b.status) && <button disabled={busy} onClick={async () => { if (window.confirm('Hapus anggaran?')) { setBusy(true); try { await api.del(`/finance/budgets/${b.id}`); await onChanged(null, 'Dihapus.'); } catch (e) { onError(e.message); } finally { setBusy(false); } } }} style={btn('#6c757d')}>Hapus</button>}
      </div>
      <HistoryTable history={b.history} />
    </Modal>
  );
}

/* ----------------------------- Konsolidasi ----------------------------- */
function Consolidated() {
  const [year, setYear] = useState(thisYear);
  const [inc, setInc] = useState('approved');
  const [data, setData] = useState(null);
  const [msg, setMsg] = useState(null);
  const load = async () => { try { setData(await api.get(`/finance/budgets/consolidated?year=${year}&include=${inc}`)); } catch (e) { setMsg({ type: 'err', text: e.message }); } };
  return (
    <div>
      <Notice msg={msg} onClose={() => setMsg(null)} />
      <div style={{ display: 'flex', gap: '10px', alignItems: 'flex-end', marginBottom: '10px' }}>
        <label style={{ fontSize: '12px', color: '#555' }}>Tahun<br /><select value={year} onChange={(e) => setYear(e.target.value)} style={{ padding: '6px' }} data-testid="co-year">{[thisYear - 1, thisYear, thisYear + 1, thisYear + 2, thisYear + 3].map((y) => <option key={y} value={y}>{y}</option>)}</select></label>
        <label style={{ fontSize: '12px', color: '#555' }}>Cakupan<br /><select value={inc} onChange={(e) => setInc(e.target.value)} style={{ padding: '6px' }} data-testid="co-inc"><option value="approved">Disetujui saja</option><option value="pipeline">Termasuk yang sedang diproses</option></select></label>
        <button onClick={load} style={btn('#17a2b8')} data-testid="co-load">Tampilkan</button>
      </div>
      {data && (
        <div data-testid="co-result">
          <p>Pendapatan <b>{rp(data.totalRevenue)}</b> · Beban <b>{rp(data.totalExpense)}</b> · Hasil rencana <b data-testid="co-result-total">{rp(data.plannedResult)}</b> · dari {data.budgets.length} anggaran</p>
          <table style={tableStyle}>
            <thead><tr>{['Anggaran', 'Cost center', 'Status', 'Pendapatan', 'Beban', 'Hasil', 'Asumsi'].map((h) => <th key={h} style={headCell}>{h}</th>)}</tr></thead>
            <tbody>{data.byCostCenter.map((c) => <tr key={c.budgetId}><td style={cell}>{c.budgetNumber}</td><td style={cell}>{c.costCenterName}</td><td style={cell}><PStatus status={c.status} /></td><td style={{ ...cell, textAlign: 'right' }}>{fmtN(c.revenue)}</td><td style={{ ...cell, textAlign: 'right' }}>{fmtN(c.expense)}</td><td style={{ ...cell, textAlign: 'right' }}>{fmtN(c.result)}</td><td style={{ ...cell, fontSize: '12px' }}>{c.assumptions || '-'}</td></tr>)}</tbody>
          </table>
          <h4 style={{ margin: '10px 0 4px' }}>Konsolidasi per akun</h4>
          <div style={{ overflowX: 'auto' }}>
            <table style={tableStyle}>
              <thead><tr><th style={headCell}>Akun</th>{MONTHS.map((m) => <th key={m} style={headCell}>{m}</th>)}<th style={headCell}>Total</th></tr></thead>
              <tbody>{data.rows.map((r) => <tr key={r.accountCode} style={{ background: r.accountType === 'revenue' ? '#f6fff6' : undefined }}><td style={cell}>{r.accountCode} — {r.accountName}</td>{r.months.map((m, k) => <td key={k} style={{ ...cell, textAlign: 'right', fontSize: '12px' }}>{m ? fmtN(m) : ''}</td>)}<td style={{ ...cell, textAlign: 'right' }}><b>{fmtN(r.total)}</b></td></tr>)}</tbody>
            </table>
          </div>
        </div>
      )}
    </div>
  );
}

/* ---------------------------- Budget vs actual ---------------------------- */
function VsActual() {
  const ccs = useData('/cost-centers');
  const [year, setYear] = useState(thisYear);
  const [month, setMonth] = useState(new Date().getMonth() + 1);
  const [cc, setCc] = useState('');
  const [data, setData] = useState(null);
  const [msg, setMsg] = useState(null);
  const load = async () => { try { setData(await api.get(`/finance/budgets/vs-actual?year=${year}&month=${month}${cc !== '' ? `&costCenterId=${cc}` : ''}`)); } catch (e) { setMsg({ type: 'err', text: e.message }); } };
  const s = data?.summary;
  return (
    <div>
      <Notice msg={msg} onClose={() => setMsg(null)} />
      <div style={{ display: 'flex', gap: '10px', alignItems: 'flex-end', marginBottom: '10px', flexWrap: 'wrap' }}>
        <label style={{ fontSize: '12px', color: '#555' }}>Tahun<br /><select value={year} onChange={(e) => setYear(e.target.value)} style={{ padding: '6px' }} data-testid="va-year">{[thisYear - 1, thisYear, thisYear + 1].map((y) => <option key={y} value={y}>{y}</option>)}</select></label>
        <label style={{ fontSize: '12px', color: '#555' }}>s/d bulan<br /><select value={month} onChange={(e) => setMonth(e.target.value)} style={{ padding: '6px' }} data-testid="va-month">{MONTHS.map((m, i) => <option key={m} value={i + 1}>{m}</option>)}</select></label>
        <label style={{ fontSize: '12px', color: '#555' }}>Cost center<br /><select value={cc} onChange={(e) => setCc(e.target.value)} style={{ padding: '6px' }} data-testid="va-cc"><option value="">Semua</option>{ccs.data.map((c) => <option key={c.id} value={c.id}>{c.code}</option>)}</select></label>
        <button onClick={load} style={btn('#17a2b8')} data-testid="va-load">Tampilkan</button>
      </div>
      {data && (
        <div data-testid="va-result">
          <p>Pendapatan: anggaran {rp(s.revenueBudget)} vs realisasi <b>{rp(s.revenueActual)}</b> · Beban: anggaran {rp(s.expenseBudget)} vs realisasi <b>{rp(s.expenseActual)}</b> · Hasil: anggaran {rp(s.resultBudget)} vs realisasi <b>{rp(s.resultActual)}</b></p>
          <table style={tableStyle}>
            <thead><tr>{['Cost center', 'Akun', 'Anggaran YTD', 'Realisasi YTD', 'Selisih', 'Pemakaian', 'Anggaran setahun', 'Sisa'].map((h) => <th key={h} style={headCell}>{h}</th>)}</tr></thead>
            <tbody>
              {data.rows.map((r) => (
                <tr key={`${r.costCenterId}|${r.accountCode}`} data-testid={`va-row-${r.accountCode}`}>
                  <td style={cell}>{r.costCenterName}</td><td style={cell}>{r.accountCode} — {r.accountName}</td><td style={{ ...cell, textAlign: 'right' }}>{fmtN(r.budgetYTD)}</td><td style={{ ...cell, textAlign: 'right' }}>{fmtN(r.actualYTD)}</td>
                  <td style={{ ...cell, textAlign: 'right', color: r.favorable ? '#155724' : '#a71d2a' }}>{r.favorable ? '▲' : '▼'} {fmtN(Math.abs(r.variance))}</td>
                  <td style={cell}><div style={{ background: '#e9ecef', width: '90px', height: '9px', borderRadius: '5px', display: 'inline-block', marginRight: '6px' }}><div style={{ width: `${Math.min(100, r.utilizationPct)}%`, height: '9px', borderRadius: '5px', background: r.type === 'expense' && r.utilizationPct > 100 ? '#dc3545' : '#28a745' }} /></div>{r.utilizationPct}%</td>
                  <td style={{ ...cell, textAlign: 'right' }}>{fmtN(r.annualBudget)}</td><td style={{ ...cell, textAlign: 'right' }}>{fmtN(r.remaining)}</td>
                </tr>
              ))}
              {data.rows.length === 0 && <tr><td colSpan={8} style={{ ...cell, textAlign: 'center', color: '#888' }}>Belum ada anggaran yang disetujui pada filter ini.</td></tr>}
            </tbody>
          </table>
          <p style={{ fontSize: '12px', color: '#777' }}>▲ hijau = menguntungkan (beban lebih hemat / pendapatan melebihi target); ▼ merah = tidak menguntungkan. Realisasi dari jurnal GL terposting.</p>
        </div>
      )}
    </div>
  );
}

/* ------------------------------ Laporan keuangan ------------------------------ */
function IncomeStatement() {
  const ccs = useData('/cost-centers');
  const [from, setFrom] = useState(yearStart());
  const [to, setTo] = useState(todayISO());
  const [cc, setCc] = useState('');
  const [cmp, setCmp] = useState(false);
  const [data, setData] = useState(null);
  const [msg, setMsg] = useState(null);
  const load = async () => { try { setData(await api.get(`/finance/reports/income-statement?from=${from}&to=${to}${cc ? `&costCenterId=${cc}` : ''}${cmp ? '&compare=1' : ''}`)); } catch (e) { setMsg({ type: 'err', text: e.message }); } };
  const prevTotal = (key) => data?.previous?.sections.find((s) => s.key === key)?.total;
  return (
    <div>
      <Notice msg={msg} onClose={() => setMsg(null)} />
      <RangeBar from={from} to={to} setFrom={setFrom} setTo={setTo} onLoad={load} testid="is">
        <label style={{ fontSize: '12px', color: '#555' }}>Cost center<br /><select value={cc} onChange={(e) => setCc(e.target.value)} style={{ padding: '6px' }}><option value="">Semua</option>{ccs.data.map((c) => <option key={c.id} value={c.id}>{c.code}</option>)}</select></label>
        <label style={{ fontSize: '13px' }}><input type="checkbox" checked={cmp} onChange={(e) => setCmp(e.target.checked)} /> bandingkan periode sebelumnya</label>
      </RangeBar>
      {data && (
        <table style={{ ...tableStyle, maxWidth: '760px' }} data-testid="is-result">
          <thead><tr><th style={headCell}>Laporan laba rugi</th><th style={headCell}>{data.from} s/d {data.to}</th>{data.previous && <th style={headCell}>Periode sebelumnya</th>}</tr></thead>
          <tbody>
            {data.sections.map((sec) => (
              <React.Fragment key={sec.key}>
                <tr style={{ background: '#f6f6f6' }}><td style={cell}><b>{sec.title}</b></td><td style={{ ...cell, textAlign: 'right' }}><b>{fmtN(sec.total)}</b></td>{data.previous && <td style={{ ...cell, textAlign: 'right' }}>{fmtN(prevTotal(sec.key))}</td>}</tr>
                {sec.rows.map((r) => <tr key={r.code}><td style={{ ...cell, paddingLeft: '24px' }}>{r.code} {r.name}</td><td style={{ ...cell, textAlign: 'right' }}>{fmtN(r.amount)}</td>{data.previous && <td style={cell} />}</tr>)}
                {sec.key === 'cogs' && <tr style={{ fontWeight: 600 }}><td style={cell}>Laba kotor</td><td style={{ ...cell, textAlign: 'right' }} data-testid="is-gross">{fmtN(data.grossProfit)}</td>{data.previous && <td style={{ ...cell, textAlign: 'right' }}>{fmtN(data.previous.grossProfit)}</td>}</tr>}
                {sec.key === 'opex' && <tr style={{ fontWeight: 600 }}><td style={cell}>Laba operasional</td><td style={{ ...cell, textAlign: 'right' }}>{fmtN(data.operatingIncome)}</td>{data.previous && <td style={{ ...cell, textAlign: 'right' }}>{fmtN(data.previous.operatingIncome)}</td>}</tr>}
              </React.Fragment>
            ))}
            <tr style={{ fontWeight: 700, background: '#eef7ee' }}><td style={cell}>LABA (RUGI) BERSIH</td><td style={{ ...cell, textAlign: 'right', color: data.netIncome >= 0 ? '#155724' : '#a71d2a' }} data-testid="is-net">{fmtN(data.netIncome)}</td>{data.previous && <td style={{ ...cell, textAlign: 'right' }}>{fmtN(data.previous.netIncome)}</td>}</tr>
          </tbody>
        </table>
      )}
    </div>
  );
}

function BalanceSheet() {
  const [asOf, setAsOf] = useState(todayISO());
  const [data, setData] = useState(null);
  const [msg, setMsg] = useState(null);
  const load = async () => { try { setData(await api.get(`/finance/reports/balance-sheet?asOf=${asOf}`)); } catch (e) { setMsg({ type: 'err', text: e.message }); } };
  const Block = ({ title, groups, total, testid }) => (
    <div style={{ flex: 1, minWidth: '340px' }}>
      <table style={tableStyle}>
        <thead><tr><th style={headCell}>{title}</th><th style={headCell} /></tr></thead>
        <tbody>
          {groups.map((g) => (
            <React.Fragment key={g.title}>
              {g.rows.length > 0 && <tr style={{ background: '#f6f6f6' }}><td style={cell}><b>{g.title}</b></td><td style={{ ...cell, textAlign: 'right' }}><b>{fmtN(g.total)}</b></td></tr>}
              {g.rows.map((r) => <tr key={r.code}><td style={{ ...cell, paddingLeft: '22px' }}>{r.code} {r.name}</td><td style={{ ...cell, textAlign: 'right' }}>{fmtN(r.amount)}</td></tr>)}
            </React.Fragment>
          ))}
          <tr style={{ fontWeight: 700, background: '#eef3f8' }}><td style={cell}>Total {title}</td><td style={{ ...cell, textAlign: 'right' }} data-testid={testid}>{fmtN(total)}</td></tr>
        </tbody>
      </table>
    </div>
  );
  return (
    <div>
      <Notice msg={msg} onClose={() => setMsg(null)} />
      <div style={{ display: 'flex', gap: '10px', alignItems: 'flex-end', marginBottom: '10px' }}>
        <label style={{ fontSize: '12px', color: '#555' }}>Per tanggal<br /><input type="date" value={asOf} onChange={(e) => setAsOf(e.target.value)} style={{ padding: '6px' }} data-testid="bs-asof" /></label>
        <button onClick={load} style={btn('#17a2b8')} data-testid="bs-load">Tampilkan</button>
      </div>
      {data && (
        <div data-testid="bs-result">
          <p style={{ color: data.balanced ? '#155724' : '#a71d2a' }} data-testid="bs-balanced">{data.balanced ? '✔ Neraca seimbang (Aset = Kewajiban + Ekuitas)' : '⚠ Neraca tidak seimbang'}</p>
          <div style={{ display: 'flex', gap: '16px', flexWrap: 'wrap' }}>
            <Block title="ASET" groups={data.assets} total={data.totalAssets} testid="bs-assets" />
            <div style={{ flex: 1, minWidth: '340px' }}>
              <Block title="KEWAJIBAN" groups={data.liabilities} total={data.totalLiabilities} testid="bs-liab" />
              <table style={{ ...tableStyle, marginTop: '10px' }}>
                <thead><tr><th style={headCell}>EKUITAS</th><th style={headCell} /></tr></thead>
                <tbody>
                  {data.equityRows.map((r) => <tr key={r.code}><td style={{ ...cell, paddingLeft: '22px' }}>{r.code} {r.name}</td><td style={{ ...cell, textAlign: 'right' }}>{fmtN(r.amount)}</td></tr>)}
                  <tr><td style={{ ...cell, paddingLeft: '22px' }}>Laba tahun-tahun sebelumnya (belum ditutup)</td><td style={{ ...cell, textAlign: 'right' }}>{fmtN(data.priorEarnings)}</td></tr>
                  <tr><td style={{ ...cell, paddingLeft: '22px' }}>Laba (rugi) tahun berjalan</td><td style={{ ...cell, textAlign: 'right' }}>{fmtN(data.currentEarnings)}</td></tr>
                  <tr style={{ fontWeight: 700, background: '#eef3f8' }}><td style={cell}>Total EKUITAS</td><td style={{ ...cell, textAlign: 'right' }} data-testid="bs-equity">{fmtN(data.totalEquity)}</td></tr>
                  <tr style={{ fontWeight: 700 }}><td style={cell}>Total KEWAJIBAN + EKUITAS</td><td style={{ ...cell, textAlign: 'right' }} data-testid="bs-le">{fmtN(data.totalLiabEquity)}</td></tr>
                </tbody>
              </table>
            </div>
          </div>
        </div>
      )}
    </div>
  );
}
