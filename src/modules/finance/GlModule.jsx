import React, { useState } from 'react';
import { api } from '../../api';
import { TabBar } from '../../components/hrShared';
import {
  useData, PStatus, Notice, Modal, KV, Grid, FormField, HistoryTable, btn, inputStyle, fmtDate, cell, headCell, tableStyle, todayISO, normRole, myUid,
} from '../procurement/procShared';
import { num, rp, fmtN, MGR, ADMIN, monthStart, TYPE_LABEL, useAccounts, AccountSelect, RangeBar } from './finShared';

const JTYPE = { manual: 'Manual', adjusting: 'Penyesuaian', opening: 'Saldo awal', auto: 'Otomatis (modul)', reversal: 'Pembalik', closing: 'Penutup' };

export default function GlModule({ role }) {
  const [tab, setTab] = useState('journals');
  const r = normRole(role);
  return (
    <div>
      <h2 style={{ marginTop: 0 }}>📒 General Ledger (GL)</h2>
      <p style={{ color: '#666' }}>
        Pusat pencatatan transaksi keuangan: bagan akun, jurnal (manual &amp; otomatis dari modul), buku besar, trial balance, dan saldo akun.
        Jurnal harus seimbang, berada di periode yang terbuka, dan dapat memerlukan approval sesuai kebijakan.
      </p>
      <TabBar tabs={[['journals', 'Jurnal'], ['ledger', 'Buku besar'], ['tb', 'Trial balance'], ['accounts', 'Bagan akun'], ['sync', 'Sinkronisasi modul'], ['settings', 'Pengaturan']]} value={tab} onChange={setTab} />
      {tab === 'journals' && <Journals role={r} />}
      {tab === 'ledger' && <Ledger />}
      {tab === 'tb' && <TrialBalance />}
      {tab === 'accounts' && <Accounts role={r} />}
      {tab === 'sync' && <SyncPanel role={r} />}
      {tab === 'settings' && <Settings role={r} />}
    </div>
  );
}

/* ------------------------------- Jurnal ------------------------------- */
function Journals({ role }) {
  const list = useData('/finance/journals');
  const accts = useAccounts();
  const ccs = useData('/cost-centers');
  const [msg, setMsg] = useState(null);
  const [detail, setDetail] = useState(null);
  const [form, setForm] = useState(null);
  const [f, setF] = useState({ status: '', type: '', q: '' });
  const ok = (text) => setMsg({ type: 'ok', text });
  const err = (text) => setMsg({ type: 'err', text });
  const open = async (id) => { try { setDetail(await api.get(`/finance/journals/${id}`)); } catch (e) { err(e.message); } };
  const changed = async (doc, text) => { await list.reload(); setDetail(doc ? await api.get(`/finance/journals/${doc.id}`).catch(() => doc) : null); if (text) ok(text); };
  const shown = list.data.filter((j) => (!f.status || j.status === f.status) && (!f.type || j.type === f.type) && (!f.q || `${j.journalNumber} ${j.description} ${j.sourceNumber}`.toLowerCase().includes(f.q.toLowerCase())));
  return (
    <div>
      <Notice msg={msg} onClose={() => setMsg(null)} />
      {list.error && <Notice msg={{ type: 'err', text: list.error }} onClose={() => {}} />}
      {accts.data.length === 0 && !accts.loading && <Notice msg={{ type: 'err', text: 'Bagan akun masih kosong. Buka tab "Bagan akun" lalu isi bagan akun standar (Admin).' }} onClose={() => {}} />}
      <div style={{ display: 'flex', gap: '8px', marginBottom: '10px', flexWrap: 'wrap' }}>
        <button onClick={() => setForm({})} style={btn('#28a745')} data-testid="jr-new">+ Jurnal manual</button>
        <input placeholder="Cari nomor / keterangan…" value={f.q} onChange={(e) => setF({ ...f, q: e.target.value })} style={{ ...inputStyle, width: '240px' }} data-testid="jr-search" />
        <select value={f.status} onChange={(e) => setF({ ...f, status: e.target.value })} style={{ padding: '6px' }} data-testid="jr-status"><option value="">Semua status</option>{['draft', 'pending_approval', 'posted', 'rejected', 'revision'].map((s) => <option key={s} value={s}>{s}</option>)}</select>
        <select value={f.type} onChange={(e) => setF({ ...f, type: e.target.value })} style={{ padding: '6px' }}><option value="">Semua jenis</option>{Object.entries(JTYPE).map(([k, v]) => <option key={k} value={k}>{v}</option>)}</select>
      </div>
      <table style={tableStyle}>
        <thead><tr>{['No. jurnal', 'Tanggal', 'Jenis', 'Keterangan', 'Debit = Kredit', 'Status', ''].map((h) => <th key={h} style={headCell}>{h}</th>)}</tr></thead>
        <tbody>
          {shown.map((j) => (
            <tr key={j.id} data-testid={`jr-row-${j.journalNumber}`}>
              <td style={cell}><b>{j.journalNumber}</b></td><td style={cell}>{fmtDate(j.date)}</td><td style={cell}>{JTYPE[j.type] || j.type}</td>
              <td style={cell}>{j.description}{j.reversed ? <span style={{ color: '#856404', fontSize: '11px' }}> · dibalik {j.reversedByNumber}</span> : null}</td>
              <td style={{ ...cell, textAlign: 'right' }}>{rp(j.totalDebit)}</td><td style={cell}><PStatus status={j.status} /></td>
              <td style={cell}><button onClick={() => open(j.id)} style={btn('#17a2b8')} data-testid={`jr-open-${j.journalNumber}`}>Rincian</button></td>
            </tr>
          ))}
          {shown.length === 0 && <tr><td colSpan={7} style={{ ...cell, textAlign: 'center', color: '#888' }}>Belum ada jurnal.</td></tr>}
        </tbody>
      </table>
      {form && <JournalForm journal={form.journal} accounts={accts.active} ccs={ccs.data} onClose={() => setForm(null)} onError={err} onSaved={async (doc) => { setForm(null); await list.reload(); setDetail(doc); ok(`Jurnal ${doc.journalNumber} tersimpan sebagai draft.`); }} />}
      {detail && <JournalDetail j={detail} role={role} onClose={() => setDetail(null)} onChanged={changed} onError={err} onEdit={() => { setForm({ journal: detail }); setDetail(null); }} />}
    </div>
  );
}

function JournalForm({ journal, accounts, ccs, onClose, onSaved, onError }) {
  const [f, setF] = useState({ date: journal?.date || todayISO(), type: journal?.type || 'manual', description: journal?.description || '', autoReverse: !!journal?.autoReverse });
  const [lines, setLines] = useState((journal?.lines || [{ accountCode: '', debit: 0, credit: 0 }, { accountCode: '', debit: 0, credit: 0 }]).map((l) => ({ accountCode: l.accountCode, debit: l.debit || '', credit: l.credit || '', memo: l.memo || '', costCenterId: l.costCenterId || '' })));
  const [busy, setBusy] = useState(false);
  const setL = (i, patch) => setLines(lines.map((l, k) => (k === i ? { ...l, ...patch } : l)));
  const td = lines.reduce((a, l) => a + num(l.debit), 0);
  const tc = lines.reduce((a, l) => a + num(l.credit), 0);
  const balanced = Math.abs(td - tc) < 0.005 && td > 0;
  const save = async () => {
    setBusy(true);
    try {
      const body = { ...f, lines: lines.map((l) => ({ accountCode: l.accountCode, debit: num(l.debit), credit: num(l.credit), memo: l.memo, costCenterId: l.costCenterId })) };
      onSaved(journal ? await api.put(`/finance/journals/${journal.id}`, body) : await api.post('/finance/journals', body));
    } catch (e) { onError(e.message); } finally { setBusy(false); }
  };
  return (
    <Modal title={journal ? `Ubah ${journal.journalNumber}` : 'Jurnal manual baru'} onClose={onClose} width={1100}>
      <Grid>
        <FormField label="Tanggal *" basis="16%"><input type="date" value={f.date} onChange={(e) => setF({ ...f, date: e.target.value })} style={inputStyle} data-testid="jf-date" /></FormField>
        <FormField label="Jenis" basis="18%"><select value={f.type} onChange={(e) => setF({ ...f, type: e.target.value })} style={inputStyle} data-testid="jf-type"><option value="manual">Jurnal umum</option><option value="adjusting">Penyesuaian</option><option value="opening">Saldo awal</option></select></FormField>
        <FormField label="Keterangan *" basis="46%"><input value={f.description} maxLength={300} onChange={(e) => setF({ ...f, description: e.target.value })} style={inputStyle} data-testid="jf-desc" /></FormField>
        {f.type === 'adjusting' && <FormField label="Pembalikan otomatis" basis="16%"><label><input type="checkbox" checked={f.autoReverse} onChange={(e) => setF({ ...f, autoReverse: e.target.checked })} data-testid="jf-autorev" /> awal periode berikut</label></FormField>}
      </Grid>
      <table style={tableStyle}>
        <thead><tr>{['Akun', 'Debit', 'Kredit', 'Cost center', 'Memo', ''].map((h) => <th key={h} style={headCell}>{h}</th>)}</tr></thead>
        <tbody>{lines.map((l, i) => (
          <tr key={i}>
            <td style={cell}><AccountSelect value={l.accountCode} onChange={(v) => setL(i, { accountCode: v })} accounts={accounts} testid={`jl-acc-${i}`} /></td>
            <td style={cell}><input type="number" min="0" step="any" value={l.debit} onChange={(e) => setL(i, { debit: e.target.value, credit: e.target.value ? '' : l.credit })} style={{ ...inputStyle, width: '130px' }} data-testid={`jl-debit-${i}`} /></td>
            <td style={cell}><input type="number" min="0" step="any" value={l.credit} onChange={(e) => setL(i, { credit: e.target.value, debit: e.target.value ? '' : l.debit })} style={{ ...inputStyle, width: '130px' }} data-testid={`jl-credit-${i}`} /></td>
            <td style={cell}><select value={l.costCenterId} onChange={(e) => setL(i, { costCenterId: e.target.value })} style={{ padding: '5px' }} data-testid={`jl-cc-${i}`}><option value="">—</option>{ccs.filter((c) => c.active !== false).map((c) => <option key={c.id} value={c.id}>{c.code}</option>)}</select></td>
            <td style={cell}><input value={l.memo} maxLength={200} onChange={(e) => setL(i, { memo: e.target.value })} style={inputStyle} /></td>
            <td style={cell}>{lines.length > 2 && <button onClick={() => setLines(lines.filter((_, k) => k !== i))} style={btn('#dc3545')}>×</button>}</td>
          </tr>
        ))}
          <tr style={{ background: '#f6f6f6', fontWeight: 600 }}><td style={cell}>Total</td><td style={cell} data-testid="jf-td">{fmtN(td)}</td><td style={cell} data-testid="jf-tc">{fmtN(tc)}</td><td colSpan={3} style={{ ...cell, color: balanced ? '#155724' : '#a71d2a' }} data-testid="jf-balance">{balanced ? '✔ Seimbang' : `Selisih ${fmtN(Math.abs(td - tc))}`}</td></tr>
        </tbody>
      </table>
      <div style={{ marginTop: '10px' }}>
        <button onClick={() => setLines([...lines, { accountCode: '', debit: '', credit: '', memo: '', costCenterId: '' }])} style={btn('#17a2b8')} data-testid="jf-add">+ Baris</button>
        <button disabled={busy || !balanced} onClick={save} style={btn('#28a745')} data-testid="jf-save">{busy ? 'Menyimpan…' : 'Simpan draft'}</button>
      </div>
    </Modal>
  );
}

function JournalDetail({ j, role, onClose, onChanged, onError, onEdit }) {
  const [busy, setBusy] = useState(false);
  const canDecide = MGR.includes(role) && (j.createdBy !== myUid() || role === 'super_admin');
  const run = async (fn, text) => { setBusy(true); try { await onChanged(await fn(), text); } catch (e) { onError(e.message); } finally { setBusy(false); } };
  const post = (p, body, text) => run(() => api.post(`/finance/journals/${j.id}${p}`, body), text);
  const askNote = (l) => { const n = window.prompt(l); return n && n.trim() ? n.trim() : null; };
  const editable = ['draft', 'revision'].includes(j.status) && j.type !== 'auto';
  return (
    <Modal title={`${j.journalNumber} — ${j.description}`} onClose={onClose} width={1000}>
      <Grid>
        <KV label="Status"><PStatus status={j.status} /></KV><KV label="Tanggal / periode">{fmtDate(j.date)} · {j.period}</KV><KV label="Jenis">{JTYPE[j.type] || j.type}</KV>
        <KV label="Dibuat oleh">{j.createdByName}</KV><KV label="Diposting oleh">{j.postedByName || '-'}</KV><KV label="Sumber">{j.sourceType ? `${j.sourceType} ${j.sourceNumber || ''}` : 'Input manual'}</KV>
      </Grid>
      {j.reversed && <p style={{ color: '#856404' }}>Dibalik oleh {j.reversedByNumber}.</p>}
      {j.autoReverse && <p style={{ fontSize: '13px', color: '#666' }}>Dibalik otomatis pada awal periode berikutnya.{j.autoReverseError ? ` (gagal: ${j.autoReverseError})` : ''}</p>}
      {(j.budgetWarnings || []).length > 0 && <ul style={{ color: '#856404', fontSize: '12px' }}>{j.budgetWarnings.map((w, i) => <li key={i}>⚠ {w}</li>)}</ul>}
      {j.decisionNote && <p style={{ color: '#856404' }}><b>Catatan keputusan:</b> {j.decisionNote}</p>}
      <table style={tableStyle}>
        <thead><tr>{['Akun', 'Debit', 'Kredit', 'Cost center', 'Memo'].map((h) => <th key={h} style={headCell}>{h}</th>)}</tr></thead>
        <tbody>
          {(j.lines || []).map((l, i) => <tr key={i}><td style={cell}>{l.accountCode} — {l.accountName}</td><td style={{ ...cell, textAlign: 'right' }}>{l.debit ? fmtN(l.debit) : ''}</td><td style={{ ...cell, textAlign: 'right' }}>{l.credit ? fmtN(l.credit) : ''}</td><td style={cell}>{l.costCenterName || '-'}</td><td style={cell}>{l.memo || '-'}</td></tr>)}
          <tr style={{ background: '#f6f6f6', fontWeight: 600 }}><td style={cell}>Total</td><td style={{ ...cell, textAlign: 'right' }}>{fmtN(j.totalDebit)}</td><td style={{ ...cell, textAlign: 'right' }}>{fmtN(j.totalCredit)}</td><td colSpan={2} style={cell} /></tr>
        </tbody>
      </table>
      <div style={{ margin: '12px 0' }}>
        {editable && <button disabled={busy} onClick={onEdit} style={btn('#007bff')} data-testid="jd-edit">Ubah</button>}
        {editable && <button disabled={busy} onClick={() => post('/submit', {}, 'Jurnal diproses (diposting atau diajukan menurut kebijakan).')} style={btn('#28a745')} data-testid="jd-submit">Posting / ajukan</button>}
        {j.status === 'pending_approval' && canDecide && (
          <>
            <button disabled={busy} onClick={() => post('/approve', { note: window.prompt('Catatan (opsional):') || '' }, 'Jurnal disetujui dan diposting.')} style={btn('#28a745')} data-testid="jd-approve">Setujui &amp; posting</button>
            <button disabled={busy} onClick={() => { const n = askNote('Alasan penolakan (wajib):'); if (n) post('/reject', { note: n }, 'Jurnal ditolak.'); }} style={btn('#dc3545')}>Tolak</button>
            <button disabled={busy} onClick={() => { const n = askNote('Bagian yang perlu direvisi (wajib):'); if (n) post('/revise', { note: n }, 'Dikembalikan untuk revisi.'); }} style={btn('#ffc107', '#333')}>Minta revisi</button>
          </>
        )}
        {j.status === 'pending_approval' && !canDecide && <span style={{ color: '#856404', fontSize: '13px' }}>Menunggu persetujuan Manager/Admin.</span>}
        {j.status === 'posted' && j.type !== 'reversal' && !j.reversed && MGR.includes(role) && (
          <button disabled={busy} onClick={() => { const n = askNote('Alasan pembalikan (wajib):'); if (n) post('/reverse', { date: todayISO(), note: n }, 'Jurnal pembalik diposting.'); }} style={btn('#fd7e14')} data-testid="jd-reverse">Balik jurnal</button>
        )}
        {['draft', 'revision', 'rejected'].includes(j.status) && j.type !== 'auto' && (
          <button disabled={busy} onClick={async () => { if (window.confirm('Hapus jurnal ini?')) { setBusy(true); try { await api.del(`/finance/journals/${j.id}`); await onChanged(null, 'Jurnal dihapus.'); } catch (e) { onError(e.message); } finally { setBusy(false); } } }} style={btn('#6c757d')}>Hapus</button>
        )}
      </div>
      <HistoryTable history={j.history} />
    </Modal>
  );
}

/* ------------------------- Buku besar & Trial balance ------------------------- */
function Ledger() {
  const accts = useAccounts();
  const [acc, setAcc] = useState('');
  const [from, setFrom] = useState(monthStart());
  const [to, setTo] = useState(todayISO());
  const [data, setData] = useState(null);
  const [msg, setMsg] = useState(null);
  const load = async () => { try { setData(await api.get(`/finance/gl/ledger?account=${acc}&from=${from}&to=${to}`)); } catch (e) { setMsg({ type: 'err', text: e.message }); } };
  return (
    <div>
      <Notice msg={msg} onClose={() => setMsg(null)} />
      <RangeBar from={from} to={to} setFrom={setFrom} setTo={setTo} onLoad={load} testid="lg">
        <label style={{ fontSize: '12px', color: '#555' }}>Akun<br /><AccountSelect value={acc} onChange={setAcc} accounts={accts.data} testid="lg-acc" /></label>
      </RangeBar>
      {data && (
        <div data-testid="lg-result">
          <p><b>{data.code} — {data.name}</b> ({TYPE_LABEL[data.type]}) · saldo awal <b>{fmtN(data.opening)}</b> · mutasi D {fmtN(data.totalDebit)} / K {fmtN(data.totalCredit)} · saldo akhir <b data-testid="lg-closing">{fmtN(data.closing)}</b></p>
          <table style={tableStyle}>
            <thead><tr>{['Tanggal', 'No. jurnal', 'Keterangan', 'Debit', 'Kredit', 'Saldo'].map((h) => <th key={h} style={headCell}>{h}</th>)}</tr></thead>
            <tbody>{data.entries.map((e, i) => <tr key={i}><td style={cell}>{fmtDate(e.date)}</td><td style={cell}>{e.journalNumber}</td><td style={cell}>{e.description}{e.memo ? ` · ${e.memo}` : ''}</td><td style={{ ...cell, textAlign: 'right' }}>{e.debit ? fmtN(e.debit) : ''}</td><td style={{ ...cell, textAlign: 'right' }}>{e.credit ? fmtN(e.credit) : ''}</td><td style={{ ...cell, textAlign: 'right' }}>{fmtN(e.balance)}</td></tr>)}
              {data.entries.length === 0 && <tr><td colSpan={6} style={{ ...cell, textAlign: 'center', color: '#888' }}>Tidak ada mutasi pada rentang ini.</td></tr>}</tbody>
          </table>
        </div>
      )}
    </div>
  );
}

function TrialBalance() {
  const [from, setFrom] = useState(monthStart());
  const [to, setTo] = useState(todayISO());
  const [zero, setZero] = useState(false);
  const [data, setData] = useState(null);
  const [msg, setMsg] = useState(null);
  const load = async () => { try { setData(await api.get(`/finance/gl/trial-balance?from=${from}&to=${to}${zero ? '&includeZero=1' : ''}`)); } catch (e) { setMsg({ type: 'err', text: e.message }); } };
  return (
    <div>
      <Notice msg={msg} onClose={() => setMsg(null)} />
      <RangeBar from={from} to={to} setFrom={setFrom} setTo={setTo} onLoad={load} testid="tb">
        <label style={{ fontSize: '13px' }}><input type="checkbox" checked={zero} onChange={(e) => setZero(e.target.checked)} /> tampilkan akun bersaldo nol</label>
      </RangeBar>
      {data && (
        <div data-testid="tb-result">
          <p style={{ color: data.balanced ? '#155724' : '#a71d2a' }} data-testid="tb-balanced">{data.balanced ? '✔ Trial balance seimbang' : '⚠ Trial balance TIDAK seimbang'}</p>
          <table style={tableStyle}>
            <thead>
              <tr><th style={headCell} rowSpan={2}>Akun</th><th style={headCell} colSpan={2}>Saldo awal</th><th style={headCell} colSpan={2}>Mutasi</th><th style={headCell} colSpan={2}>Saldo akhir</th></tr>
              <tr>{['Debit', 'Kredit', 'Debit', 'Kredit', 'Debit', 'Kredit'].map((h, i) => <th key={i} style={headCell}>{h}</th>)}</tr>
            </thead>
            <tbody>
              {data.rows.map((r) => <tr key={r.code} data-testid={`tb-row-${r.code}`}><td style={cell}>{r.code} — {r.name}</td>{[r.openDebit, r.openCredit, r.periodDebit, r.periodCredit, r.endDebit, r.endCredit].map((v, i) => <td key={i} style={{ ...cell, textAlign: 'right' }}>{v ? fmtN(v) : ''}</td>)}</tr>)}
              <tr style={{ background: '#f6f6f6', fontWeight: 600 }}><td style={cell}>Total</td>{['openDebit', 'openCredit', 'periodDebit', 'periodCredit', 'endDebit', 'endCredit'].map((k) => <td key={k} style={{ ...cell, textAlign: 'right' }}>{fmtN(data.totals[k])}</td>)}</tr>
            </tbody>
          </table>
        </div>
      )}
    </div>
  );
}

/* ------------------------------- Bagan akun ------------------------------- */
function Accounts({ role }) {
  const list = useData('/finance/accounts?withBalance=1');
  const [form, setForm] = useState(null);
  const [msg, setMsg] = useState(null);
  const isAdmin = ADMIN.includes(role);
  const err = (e) => setMsg({ type: 'err', text: e.message || e });
  const seed = async () => { try { const r = await api.post('/finance/accounts/seed', {}); setMsg({ type: 'ok', text: `${r.created} akun standar dibuat.` }); await list.reload(); } catch (e) { err(e); } };
  return (
    <div>
      <Notice msg={msg} onClose={() => setMsg(null)} />
      {isAdmin && <div style={{ marginBottom: '10px' }}>
        <button onClick={() => setForm({})} style={btn('#28a745')} data-testid="ac-new">+ Akun baru</button>
        {list.data.length === 0 && <button onClick={seed} style={btn('#6f42c1')} data-testid="ac-seed">Isi bagan akun standar</button>}
      </div>}
      <table style={tableStyle}>
        <thead><tr>{['Kode', 'Nama', 'Jenis', 'Kelompok', 'Saldo (hari ini)', 'Aktif', ''].map((h) => <th key={h} style={headCell}>{h}</th>)}</tr></thead>
        <tbody>
          {list.data.map((a) => (
            <tr key={a.code} data-testid={`ac-row-${a.code}`} style={{ opacity: a.active === false ? 0.5 : 1 }}>
              <td style={cell}><b>{a.code}</b></td><td style={cell}>{a.name}</td><td style={cell}>{TYPE_LABEL[a.type]}</td><td style={cell}>{a.group}</td><td style={{ ...cell, textAlign: 'right' }}>{fmtN(a.balance)}</td><td style={cell}>{a.active === false ? 'Tidak' : 'Ya'}</td>
              <td style={cell}>{isAdmin && <><button onClick={() => setForm({ account: a })} style={btn('#17a2b8')}>Ubah</button><button onClick={async () => { if (window.confirm('Hapus akun ini?')) { try { await api.del(`/finance/accounts/${a.code}`); await list.reload(); } catch (e) { err(e); } } }} style={btn('#6c757d')}>Hapus</button></>}</td>
            </tr>
          ))}
          {list.data.length === 0 && <tr><td colSpan={7} style={{ ...cell, textAlign: 'center', color: '#888' }}>Bagan akun kosong.</td></tr>}
        </tbody>
      </table>
      {form && <AccountForm account={form.account} onClose={() => setForm(null)} onError={err} onSaved={async () => { setForm(null); await list.reload(); setMsg({ type: 'ok', text: 'Akun tersimpan.' }); }} />}
    </div>
  );
}

const GROUPS = {
  asset: ['cash_bank', 'receivable', 'inventory', 'other_current_asset', 'fixed_asset', 'other_asset'], liability: ['payable', 'tax_payable', 'other_current_liability', 'long_term_liability'],
  equity: ['equity'], revenue: ['operating_revenue', 'other_income'], expense: ['cogs', 'operating_expense', 'other_expense'],
};

function AccountForm({ account, onClose, onSaved, onError }) {
  const [f, setF] = useState({ code: account?.code || '', name: account?.name || '', type: account?.type || 'asset', group: account?.group || 'cash_bank', description: account?.description || '', active: account ? account.active !== false : true });
  const [busy, setBusy] = useState(false);
  const save = async () => { setBusy(true); try { if (account) await api.put(`/finance/accounts/${account.code}`, f); else await api.post('/finance/accounts', f); await onSaved(); } catch (e) { onError(e); } finally { setBusy(false); } };
  return (
    <Modal title={account ? `Ubah akun ${account.code}` : 'Akun baru'} onClose={onClose} width={720}>
      <Grid>
        <FormField label="Kode (X-NNNN) *" basis="20%"><input value={f.code} disabled={!!account} maxLength={6} onChange={(e) => setF({ ...f, code: e.target.value })} style={inputStyle} data-testid="af-code" /></FormField>
        <FormField label="Nama *" basis="40%"><input value={f.name} maxLength={100} onChange={(e) => setF({ ...f, name: e.target.value })} style={inputStyle} data-testid="af-name" /></FormField>
        <FormField label="Jenis" basis="16%"><select value={f.type} disabled={!!account} onChange={(e) => setF({ ...f, type: e.target.value, group: GROUPS[e.target.value][0] })} style={inputStyle} data-testid="af-type">{Object.entries(TYPE_LABEL).map(([k, v]) => <option key={k} value={k}>{v}</option>)}</select></FormField>
        <FormField label="Kelompok laporan" basis="20%"><select value={f.group} onChange={(e) => setF({ ...f, group: e.target.value })} style={inputStyle} data-testid="af-group">{GROUPS[f.type].map((g) => <option key={g} value={g}>{g}</option>)}</select></FormField>
        <FormField label="Deskripsi" basis="70%"><input value={f.description} maxLength={200} onChange={(e) => setF({ ...f, description: e.target.value })} style={inputStyle} /></FormField>
        {account && <FormField label="Aktif" basis="14%"><select value={f.active ? '1' : '0'} onChange={(e) => setF({ ...f, active: e.target.value === '1' })} style={inputStyle}><option value="1">Ya</option><option value="0">Tidak</option></select></FormField>}
      </Grid>
      <button disabled={busy} onClick={save} style={btn('#28a745')} data-testid="af-save">{busy ? 'Menyimpan…' : 'Simpan'}</button>
    </Modal>
  );
}

/* ----------------------------- Sinkronisasi modul ----------------------------- */
function SyncPanel({ role }) {
  const accts = useAccounts();
  const map = useData('/finance/account-map');
  const [from, setFrom] = useState(monthStart());
  const [to, setTo] = useState(todayISO());
  const [res, setRes] = useState(null);
  const [pick, setPick] = useState({});
  const [msg, setMsg] = useState(null);
  const isAdmin = ADMIN.includes(role);
  const err = (e) => setMsg({ type: 'err', text: e.message || e });
  const run = async (dryRun) => { try { setRes(await api.post('/finance/gl/sync', { from, to, dryRun })); if (!dryRun) setMsg({ type: 'ok', text: 'Sinkronisasi selesai.' }); } catch (e) { err(e); } };
  const mapIt = async (name) => { try { await api.put('/finance/account-map', { name, code: pick[name] }); await map.reload(); setMsg({ type: 'ok', text: `"${name}" dipetakan. Jalankan ulang sinkronisasi.` }); } catch (e) { err(e); } };
  const custom = Array.isArray(map.data) ? [] : map.data.custom || [];
  const defaults = Array.isArray(map.data) ? [] : map.data.defaults || [];
  return (
    <div>
      <Notice msg={msg} onClose={() => setMsg(null)} />
      <p style={{ color: '#666', fontSize: '13px' }}>Membawa jurnal dari modul lain ke buku besar (invoice &amp; pembayaran pembelian, transaksi stok, stock opname, transfer, payroll, produksi, costing). Aman dijalankan berulang — dokumen yang sudah masuk tidak diposting dua kali.</p>
      <RangeBar from={from} to={to} setFrom={setFrom} setTo={setTo} onLoad={() => run(true)} label="Pratinjau" testid="sy">
        <button onClick={() => run(false)} style={btn('#28a745')} data-testid="sy-run">Sinkronkan sekarang</button>
      </RangeBar>
      {res && (
        <div data-testid="sy-result" style={{ background: '#f9f9f9', padding: '10px 12px', borderRadius: '6px', marginBottom: '12px' }}>
          <b>{res.dryRun ? 'Pratinjau' : 'Hasil'}:</b> dipindai {res.scanned} · {res.dryRun ? 'akan diposting' : 'diposting'} <b data-testid="sy-posted">{res.posted}</b> · sudah ada {res.already} · dilewati {res.skipped.length}
          {res.skipped.length > 0 && <ul style={{ fontSize: '12px', color: '#856404' }}>{res.skipped.slice(0, 30).map((s, i) => <li key={i}>{s.number || s.key}: {s.reason}</li>)}</ul>}
          {res.unmapped.length > 0 && (
            <div style={{ marginTop: '8px' }}>
              <b style={{ color: '#a71d2a' }}>Akun belum dipetakan:</b>
              {res.unmapped.map((n) => (
                <div key={n} style={{ margin: '4px 0' }}>“{n}” → <AccountSelect value={pick[n] || ''} onChange={(v) => setPick({ ...pick, [n]: v })} accounts={accts.active} testid={`sy-map-${n}`} />
                  {isAdmin && <button disabled={!pick[n]} onClick={() => mapIt(n)} style={btn('#17a2b8')}>Petakan</button>}</div>
              ))}
            </div>
          )}
        </div>
      )}
      <h4 style={{ margin: '8px 0 4px' }}>Pemetaan akun modul → bagan akun</h4>
      <table style={tableStyle}>
        <thead><tr>{['Nama akun di modul', 'Kode akun GL', 'Sumber', ''].map((h) => <th key={h} style={headCell}>{h}</th>)}</tr></thead>
        <tbody>
          {custom.map((c) => <tr key={c.id}><td style={cell}>{c.name}</td><td style={cell}>{c.code}</td><td style={cell}>Kustom</td><td style={cell}>{isAdmin && <button onClick={async () => { try { await api.del(`/finance/account-map/${c.id}`); await map.reload(); } catch (e) { err(e); } }} style={btn('#6c757d')}>Hapus</button>}</td></tr>)}
          {defaults.map((c) => <tr key={c.name}><td style={cell}>{c.name}</td><td style={cell}>{c.code}</td><td style={cell}>Bawaan</td><td style={cell} /></tr>)}
        </tbody>
      </table>
      <p style={{ fontSize: '12px', color: '#777' }}>Jurnal payroll sudah memakai kode akun langsung (mis. 5-1100, 2-1100). Pembayaran gaji (kas keluar) dicatat lewat Cash &amp; Bank dengan akun lawan Hutang Gaji.</p>
    </div>
  );
}

/* ------------------------------- Pengaturan ------------------------------- */
const ACC_FIELDS = [
  ['defaultCashAccount', 'Akun kas bawaan'], ['defaultBankAccount', 'Akun bank bawaan'], ['arAccount', 'Piutang usaha'], ['apAccount', 'Utang usaha'], ['salesAccount', 'Penjualan'],
  ['vatOutAccount', 'PPN keluaran'], ['vatInAccount', 'PPN masukan'], ['vatRefundAccount', 'PPN lebih bayar'], ['customerCreditAccount', 'Kelebihan bayar pelanggan'], ['writeOffAccount', 'Selisih pembayaran'],
  ['bankFeeAccount', 'Biaya administrasi bank'], ['retainedEarnings', 'Laba ditahan'], ['accruedAccount', 'Biaya masih harus dibayar'], ['prepaidAccount', 'Biaya dibayar dimuka'],
  ['assetGainAccount', 'Laba pelepasan aset'], ['assetLossAccount', 'Rugi pelepasan aset'],
];
function Settings({ role }) {
  const st = useData('/finance/settings');
  const accts = useAccounts();
  const [f, setF] = useState(null);
  const [msg, setMsg] = useState(null);
  const isAdmin = ADMIN.includes(role);
  const cur = f || (Array.isArray(st.data) ? null : st.data);
  if (!cur) return <p style={{ color: '#888' }}>Memuat…</p>;
  const set = (k, v) => setF({ ...cur, [k]: v });
  const save = async () => { try { await api.put('/finance/settings', { ...cur, journalApprovalThreshold: num(cur.journalApprovalThreshold), cashApprovalThreshold: num(cur.cashApprovalThreshold), arWriteOffLimit: num(cur.arWriteOffLimit), reminderGapDays: num(cur.reminderGapDays) }); setF(null); await st.reload(); setMsg({ type: 'ok', text: 'Pengaturan tersimpan.' }); } catch (e) { setMsg({ type: 'err', text: e.message }); } };
  return (
    <div>
      <Notice msg={msg} onClose={() => setMsg(null)} />
      <Grid>
        <FormField label="Approval jurnal" basis="22%"><select disabled={!isAdmin} value={cur.journalApprovalMode} onChange={(e) => set('journalApprovalMode', e.target.value)} style={inputStyle} data-testid="fs-mode"><option value="threshold">Di atas ambang</option><option value="always">Selalu</option><option value="never">Tidak perlu</option></select></FormField>
        <FormField label="Ambang approval jurnal (Rp)" basis="22%"><input disabled={!isAdmin} type="number" min="0" value={cur.journalApprovalThreshold} onChange={(e) => set('journalApprovalThreshold', e.target.value)} style={inputStyle} data-testid="fs-threshold" /></FormField>
        <FormField label="Ambang approval kas/bank (Rp)" basis="22%"><input disabled={!isAdmin} type="number" min="0" value={cur.cashApprovalThreshold} onChange={(e) => set('cashApprovalThreshold', e.target.value)} style={inputStyle} /></FormField>
        <FormField label="Kebijakan anggaran terlampaui" basis="22%"><select disabled={!isAdmin} value={cur.budgetPolicy} onChange={(e) => set('budgetPolicy', e.target.value)} style={inputStyle} data-testid="fs-budget"><option value="warn">Peringatan saja</option><option value="approval">Wajib approval</option><option value="block">Blokir</option></select></FormField>
        <FormField label="Batas write-off piutang (Rp)" basis="22%"><input disabled={!isAdmin} type="number" min="0" value={cur.arWriteOffLimit} onChange={(e) => set('arWriteOffLimit', e.target.value)} style={inputStyle} /></FormField>
        <FormField label="Jeda pengingat piutang (hari)" basis="22%"><input disabled={!isAdmin} type="number" min="1" max="90" value={cur.reminderGapDays} onChange={(e) => set('reminderGapDays', e.target.value)} style={inputStyle} /></FormField>
      </Grid>
      <h4 style={{ margin: '8px 0' }}>Akun konfigurasi akuntansi</h4>
      <Grid>
        {ACC_FIELDS.map(([k, label]) => <FormField key={k} label={label} basis="31%"><AccountSelect value={cur[k]} onChange={(v) => isAdmin && set(k, v)} accounts={accts.active} style={{ width: '100%' }} /></FormField>)}
      </Grid>
      {isAdmin ? <button onClick={save} style={btn('#28a745')} data-testid="fs-save">Simpan pengaturan</button> : <p style={{ color: '#888', fontSize: '12px' }}>Hanya Admin yang dapat mengubah pengaturan.</p>}
    </div>
  );
}
