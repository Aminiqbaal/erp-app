import React, { useState } from 'react';
import { api } from '../../api';
import { TabBar } from '../../components/hrShared';
import {
  useData, PStatus, Notice, Modal, KV, Grid, FormField, HistoryTable, btn, inputStyle, fmtDate, cell, headCell, tableStyle, todayISO, normRole, myUid,
} from '../procurement/procShared';
import { num, rp, fmtN, MGR, monthStart, useAccounts, AccountSelect, RangeBar } from './finShared';

const TYPE = { receipt: 'Penerimaan', payment: 'Pengeluaran', transfer: 'Transfer' };
const CF = { operating: 'Operasional', investing: 'Investasi', financing: 'Pendanaan' };
const SRC = { manual: 'Manual', ap_payment: 'Bayar AP', ar_receipt: 'Terima AR', bank_import: 'Mutasi bank' };

export default function CashModule({ role }) {
  const [tab, setTab] = useState('accounts');
  const r = normRole(role);
  return (
    <div>
      <h2 style={{ marginTop: 0 }}>🏦 Cash &amp; Bank Management</h2>
      <p style={{ color: '#666' }}>Saldo kas &amp; bank, transaksi penerimaan/pengeluaran/transfer dengan approval, impor mutasi bank dan rekonsiliasi, laporan arus kas, serta proyeksi likuiditas.</p>
      <TabBar tabs={[['accounts', 'Rekening & saldo'], ['txns', 'Transaksi'], ['recon', 'Mutasi bank & rekonsiliasi'], ['flow', 'Arus kas'], ['forecast', 'Proyeksi likuiditas']]} value={tab} onChange={setTab} />
      {tab === 'accounts' && <Accounts role={r} />}
      {tab === 'txns' && <Txns role={r} />}
      {tab === 'recon' && <Recon />}
      {tab === 'flow' && <Flow />}
      {tab === 'forecast' && <Forecast />}
    </div>
  );
}

/* ------------------------------ Rekening ------------------------------ */
function Accounts({ role }) {
  const list = useData('/finance/bank-accounts');
  const coa = useAccounts();
  const [form, setForm] = useState(null);
  const [msg, setMsg] = useState(null);
  const isMgr = MGR.includes(role);
  const total = list.data.filter((a) => a.active !== false).reduce((s, a) => s + a.balance, 0);
  return (
    <div>
      <Notice msg={msg} onClose={() => setMsg(null)} />
      {isMgr && <button onClick={() => setForm({})} style={{ ...btn('#28a745'), marginBottom: '10px' }} data-testid="ba-new">+ Rekening / kas baru</button>}
      <p style={{ margin: '4px 0' }}>Total saldo kas &amp; bank aktif: <b data-testid="ba-total">{rp(total)}</b></p>
      <table style={tableStyle}>
        <thead><tr>{['Kode', 'Nama', 'Jenis', 'Bank / No. rekening', 'Akun GL', 'Saldo', 'Aktif', ''].map((h) => <th key={h} style={headCell}>{h}</th>)}</tr></thead>
        <tbody>
          {list.data.map((a) => (
            <tr key={a.id} data-testid={`ba-row-${a.code}`} style={{ opacity: a.active === false ? 0.5 : 1 }}>
              <td style={cell}><b>{a.code}</b></td><td style={cell}>{a.name}</td><td style={cell}>{a.type === 'cash' ? 'Kas' : 'Bank'}</td><td style={cell}>{a.bankName} {a.accountNumber}</td>
              <td style={cell}>{a.glAccount} — {a.glAccountName}</td><td style={{ ...cell, textAlign: 'right' }}>{rp(a.balance)}</td><td style={cell}>{a.active === false ? 'Tidak' : 'Ya'}</td>
              <td style={cell}>{isMgr && <button onClick={() => setForm({ acct: a })} style={btn('#17a2b8')}>Ubah</button>}</td>
            </tr>
          ))}
          {list.data.length === 0 && <tr><td colSpan={8} style={{ ...cell, textAlign: 'center', color: '#888' }}>Belum ada rekening.</td></tr>}
        </tbody>
      </table>
      {form && <BankForm acct={form.acct} accounts={coa.active} onClose={() => setForm(null)} onError={(t) => setMsg({ type: 'err', text: t })} onSaved={async () => { setForm(null); await list.reload(); setMsg({ type: 'ok', text: 'Rekening tersimpan.' }); }} />}
    </div>
  );
}

function BankForm({ acct, accounts, onClose, onSaved, onError }) {
  const [f, setF] = useState({ code: acct?.code || '', name: acct?.name || '', type: acct?.type || 'bank', bankName: acct?.bankName || '', accountNumber: acct?.accountNumber || '', glAccount: acct?.glAccount || '', openingBalance: acct?.openingBalance ?? 0, openingDate: acct?.openingDate || todayISO(), notes: acct?.notes || '', active: acct ? acct.active !== false : true });
  const [busy, setBusy] = useState(false);
  const save = async () => { setBusy(true); try { const b = { ...f, openingBalance: num(f.openingBalance) }; if (acct) await api.put(`/finance/bank-accounts/${acct.id}`, b); else await api.post('/finance/bank-accounts', b); await onSaved(); } catch (e) { onError(e.message); } finally { setBusy(false); } };
  return (
    <Modal title={acct ? `Ubah ${acct.code}` : 'Rekening / kas baru'} onClose={onClose} width={860}>
      <Grid>
        <FormField label="Kode *" basis="16%"><input value={f.code} maxLength={20} onChange={(e) => setF({ ...f, code: e.target.value.toUpperCase() })} style={inputStyle} data-testid="bf-code" /></FormField>
        <FormField label="Nama *" basis="30%"><input value={f.name} maxLength={80} onChange={(e) => setF({ ...f, name: e.target.value })} style={inputStyle} data-testid="bf-name" /></FormField>
        <FormField label="Jenis" basis="14%"><select value={f.type} onChange={(e) => setF({ ...f, type: e.target.value })} style={inputStyle} data-testid="bf-type"><option value="bank">Bank</option><option value="cash">Kas</option></select></FormField>
        <FormField label="Nama bank" basis="20%"><input value={f.bankName} maxLength={80} onChange={(e) => setF({ ...f, bankName: e.target.value })} style={inputStyle} /></FormField>
        <FormField label="No. rekening" basis="20%"><input value={f.accountNumber} maxLength={40} onChange={(e) => setF({ ...f, accountNumber: e.target.value })} style={inputStyle} data-testid="bf-number" /></FormField>
        <FormField label="Akun GL (aset) *" basis="36%"><AccountSelect value={f.glAccount} onChange={(v) => setF({ ...f, glAccount: v })} accounts={accounts} types={['asset']} testid="bf-gl" style={{ width: '100%' }} /></FormField>
        <FormField label="Saldo awal" basis="20%"><input type="number" step="any" value={f.openingBalance} onChange={(e) => setF({ ...f, openingBalance: e.target.value })} style={inputStyle} data-testid="bf-open" /></FormField>
        <FormField label="Tanggal saldo awal *" basis="18%"><input type="date" value={f.openingDate} onChange={(e) => setF({ ...f, openingDate: e.target.value })} style={inputStyle} data-testid="bf-opendate" /></FormField>
        {acct && <FormField label="Aktif" basis="10%"><select value={f.active ? '1' : '0'} onChange={(e) => setF({ ...f, active: e.target.value === '1' })} style={inputStyle}><option value="1">Ya</option><option value="0">Tidak</option></select></FormField>}
      </Grid>
      <p style={{ fontSize: '12px', color: '#777' }}>Saldo awal di rekening ini tidak otomatis menjurnal ke GL — catat jurnal saldo awal (jenis “Saldo awal”) di modul General Ledger.</p>
      <button disabled={busy} onClick={save} style={btn('#28a745')} data-testid="bf-save">{busy ? 'Menyimpan…' : 'Simpan'}</button>
    </Modal>
  );
}

/* ------------------------------ Transaksi ------------------------------ */
function Txns({ role }) {
  const list = useData('/finance/cash/txns');
  const banks = useData('/finance/bank-accounts');
  const coa = useAccounts();
  const ccs = useData('/cost-centers');
  const [msg, setMsg] = useState(null);
  const [form, setForm] = useState(null);
  const [detail, setDetail] = useState(null);
  const [f, setF] = useState({ status: '', type: '' });
  const ok = (text) => setMsg({ type: 'ok', text });
  const err = (text) => setMsg({ type: 'err', text });
  const changed = async (doc, text) => { await list.reload(); await banks.reload(); setDetail(doc ? await api.get(`/finance/cash/txns/${doc.id}`).catch(() => doc) : null); if (text) ok(text + (doc?.warning ? ` ⚠ ${doc.warning}` : '')); };
  const shown = list.data.filter((t) => (!f.status || t.status === f.status) && (!f.type || t.type === f.type));
  return (
    <div>
      <Notice msg={msg} onClose={() => setMsg(null)} />
      {list.error && <Notice msg={{ type: 'err', text: list.error }} onClose={() => {}} />}
      <div style={{ display: 'flex', gap: '8px', marginBottom: '10px' }}>
        <button onClick={() => setForm({})} style={btn('#28a745')} data-testid="tx-new">+ Transaksi</button>
        <select value={f.type} onChange={(e) => setF({ ...f, type: e.target.value })} style={{ padding: '6px' }}><option value="">Semua jenis</option>{Object.entries(TYPE).map(([k, v]) => <option key={k} value={k}>{v}</option>)}</select>
        <select value={f.status} onChange={(e) => setF({ ...f, status: e.target.value })} style={{ padding: '6px' }} data-testid="tx-status"><option value="">Semua status</option>{['draft', 'pending_approval', 'posted', 'rejected', 'revision', 'voided'].map((s) => <option key={s} value={s}>{s}</option>)}</select>
      </div>
      <table style={tableStyle}>
        <thead><tr>{['No.', 'Tanggal', 'Jenis', 'Rekening', 'Pihak / keterangan', 'Nominal', 'Sumber', 'Status', ''].map((h) => <th key={h} style={headCell}>{h}</th>)}</tr></thead>
        <tbody>
          {shown.map((t) => (
            <tr key={t.id} data-testid={`tx-row-${t.txnNumber}`}>
              <td style={cell}><b>{t.txnNumber}</b></td><td style={cell}>{fmtDate(t.date)}</td><td style={cell}>{TYPE[t.type]}</td><td style={cell}>{t.accountName}{t.type === 'transfer' ? ` → ${t.toAccountName}` : ''}</td>
              <td style={cell}>{t.counterparty ? `${t.counterparty} · ` : ''}{t.description}</td><td style={{ ...cell, textAlign: 'right', color: t.type === 'receipt' ? '#155724' : t.type === 'payment' ? '#a71d2a' : '#333' }}>{rp(t.amount)}</td>
              <td style={cell}>{SRC[t.source] || t.source}</td><td style={cell}><PStatus status={t.status} /></td>
              <td style={cell}><button onClick={() => setDetail(t)} style={btn('#17a2b8')} data-testid={`tx-open-${t.txnNumber}`}>Rincian</button></td>
            </tr>
          ))}
          {shown.length === 0 && <tr><td colSpan={9} style={{ ...cell, textAlign: 'center', color: '#888' }}>Belum ada transaksi.</td></tr>}
        </tbody>
      </table>
      {form && <TxnForm txn={form.txn} banks={banks.data.filter((b) => b.active !== false)} accounts={coa.active} ccs={ccs.data} onClose={() => setForm(null)} onError={err} onSaved={async (doc) => { setForm(null); await list.reload(); setDetail(doc); ok(`Transaksi ${doc.txnNumber} tersimpan sebagai draft.`); }} />}
      {detail && <TxnDetail t={detail} role={role} onClose={() => setDetail(null)} onChanged={changed} onError={err} onEdit={() => { setForm({ txn: detail }); setDetail(null); }} />}
    </div>
  );
}

function TxnForm({ txn, banks, accounts, ccs, onClose, onSaved, onError }) {
  const [f, setF] = useState({ type: txn?.type || 'payment', accountId: txn?.accountId || '', toAccountId: txn?.toAccountId || '', date: txn?.date || todayISO(), amount: txn?.amount || '', counterparty: txn?.counterparty || '', reference: txn?.reference || '', description: txn?.description || '', counterAccount: txn?.counterAccount || '', costCenterId: txn?.costCenterId || '', cfCategory: txn?.cfCategory || 'operating' });
  const [busy, setBusy] = useState(false);
  const save = async () => { setBusy(true); try { const b = { ...f, amount: num(f.amount) }; onSaved(txn ? await api.put(`/finance/cash/txns/${txn.id}`, b) : await api.post('/finance/cash/txns', b)); } catch (e) { onError(e.message); } finally { setBusy(false); } };
  return (
    <Modal title={txn ? `Ubah ${txn.txnNumber}` : 'Transaksi kas/bank baru'} onClose={onClose} width={900}>
      <Grid>
        <FormField label="Jenis *" basis="16%"><select value={f.type} onChange={(e) => setF({ ...f, type: e.target.value })} style={inputStyle} data-testid="tf-type">{Object.entries(TYPE).map(([k, v]) => <option key={k} value={k}>{v}</option>)}</select></FormField>
        <FormField label={f.type === 'transfer' ? 'Dari rekening *' : 'Rekening / kas *'} basis="26%"><select value={f.accountId} onChange={(e) => setF({ ...f, accountId: e.target.value })} style={inputStyle} data-testid="tf-account"><option value="">— pilih —</option>{banks.map((b) => <option key={b.id} value={b.id}>{b.name} ({rp(b.balance)})</option>)}</select></FormField>
        {f.type === 'transfer' && <FormField label="Ke rekening *" basis="26%"><select value={f.toAccountId} onChange={(e) => setF({ ...f, toAccountId: e.target.value })} style={inputStyle} data-testid="tf-to"><option value="">— pilih —</option>{banks.filter((b) => b.id !== f.accountId).map((b) => <option key={b.id} value={b.id}>{b.name}</option>)}</select></FormField>}
        <FormField label="Tanggal *" basis="14%"><input type="date" max={todayISO()} value={f.date} onChange={(e) => setF({ ...f, date: e.target.value })} style={inputStyle} data-testid="tf-date" /></FormField>
        <FormField label="Nominal *" basis="16%"><input type="number" min="0" step="any" value={f.amount} onChange={(e) => setF({ ...f, amount: e.target.value })} style={inputStyle} data-testid="tf-amount" /></FormField>
      </Grid>
      {f.type !== 'transfer' && (
        <Grid>
          <FormField label="Akun lawan (GL) *" basis="34%"><AccountSelect value={f.counterAccount} onChange={(v) => setF({ ...f, counterAccount: v })} accounts={accounts} testid="tf-counter" style={{ width: '100%' }} /></FormField>
          <FormField label="Cost center" basis="16%"><select value={f.costCenterId} onChange={(e) => setF({ ...f, costCenterId: e.target.value })} style={inputStyle} data-testid="tf-cc"><option value="">—</option>{ccs.filter((c) => c.active !== false).map((c) => <option key={c.id} value={c.id}>{c.code}</option>)}</select></FormField>
          <FormField label="Kategori arus kas" basis="18%"><select value={f.cfCategory} onChange={(e) => setF({ ...f, cfCategory: e.target.value })} style={inputStyle}>{Object.entries(CF).map(([k, v]) => <option key={k} value={k}>{v}</option>)}</select></FormField>
          <FormField label="Pihak (pembayar/penerima)" basis="26%"><input value={f.counterparty} maxLength={100} onChange={(e) => setF({ ...f, counterparty: e.target.value })} style={inputStyle} /></FormField>
        </Grid>
      )}
      <Grid>
        <FormField label="Keterangan *" basis="64%"><input value={f.description} maxLength={300} onChange={(e) => setF({ ...f, description: e.target.value })} style={inputStyle} data-testid="tf-desc" /></FormField>
        <FormField label="Referensi" basis="30%"><input value={f.reference} maxLength={100} onChange={(e) => setF({ ...f, reference: e.target.value })} style={inputStyle} /></FormField>
      </Grid>
      <button disabled={busy} onClick={save} style={btn('#28a745')} data-testid="tf-save">{busy ? 'Menyimpan…' : 'Simpan draft'}</button>
    </Modal>
  );
}

function TxnDetail({ t, role, onClose, onChanged, onError, onEdit }) {
  const [busy, setBusy] = useState(false);
  const canDecide = MGR.includes(role) && (t.createdBy !== myUid() || role === 'super_admin');
  const run = async (fn, text) => { setBusy(true); try { await onChanged(await fn(), text); } catch (e) { onError(e.message); } finally { setBusy(false); } };
  const post = (p, body, text) => run(() => api.post(`/finance/cash/txns/${t.id}${p}`, body), text);
  const askNote = (l) => { const n = window.prompt(l); return n && n.trim() ? n.trim() : null; };
  const manual = t.source === 'manual';
  return (
    <Modal title={`${t.txnNumber} — ${TYPE[t.type]}`} onClose={onClose} width={850}>
      <Grid>
        <KV label="Status"><PStatus status={t.status} /></KV><KV label="Tanggal">{fmtDate(t.date)}</KV><KV label="Nominal"><b>{rp(t.amount)}</b></KV>
        <KV label="Rekening">{t.accountName}{t.type === 'transfer' ? ` → ${t.toAccountName}` : ''}</KV><KV label="Akun lawan">{t.counterAccount ? `${t.counterAccount} — ${t.counterAccountName}` : '-'}</KV><KV label="Kategori arus kas">{CF[t.cfCategory]}</KV>
        <KV label="Sumber">{SRC[t.source] || t.source}</KV><KV label="Jurnal GL">{t.journalNumber || (t.noGL ? 'dibuat modul asal' : '-')}</KV><KV label="Rekonsiliasi">{t.reconciled ? `Selesai (${t.reconNumber})` : t.matchedLineId ? 'Dicocokkan' : 'Belum'}</KV>
      </Grid>
      <p style={{ margin: '4px 0' }}>{t.counterparty ? <b>{t.counterparty}: </b> : null}{t.description}{t.reference ? ` (ref ${t.reference})` : ''}</p>
      {t.approvalReason && <p style={{ color: '#856404', fontSize: '13px' }}>Perlu approval: {t.approvalReason}</p>}
      {t.warning && <p style={{ color: '#a71d2a', fontSize: '13px' }}>⚠ {t.warning}</p>}
      {t.decisionNote && <p style={{ color: '#856404' }}><b>Catatan:</b> {t.decisionNote}</p>}
      <div style={{ margin: '12px 0' }}>
        {manual && ['draft', 'revision'].includes(t.status) && <button disabled={busy} onClick={onEdit} style={btn('#007bff')}>Ubah</button>}
        {manual && ['draft', 'revision'].includes(t.status) && <button disabled={busy} onClick={() => post('/submit', {}, 'Transaksi diproses.')} style={btn('#28a745')} data-testid="td-submit">Posting / ajukan</button>}
        {t.status === 'pending_approval' && canDecide && (
          <>
            <button disabled={busy} onClick={() => post('/approve', { note: window.prompt('Catatan (opsional):') || '' }, 'Transaksi disetujui dan diposting.')} style={btn('#28a745')} data-testid="td-approve">Setujui &amp; posting</button>
            <button disabled={busy} onClick={() => { const n = askNote('Alasan penolakan (wajib):'); if (n) post('/reject', { note: n }, 'Ditolak.'); }} style={btn('#dc3545')}>Tolak</button>
            <button disabled={busy} onClick={() => { const n = askNote('Bagian yang perlu direvisi (wajib):'); if (n) post('/revise', { note: n }, 'Dikembalikan untuk revisi.'); }} style={btn('#ffc107', '#333')}>Minta revisi</button>
          </>
        )}
        {t.status === 'pending_approval' && !canDecide && <span style={{ color: '#856404', fontSize: '13px' }}>Menunggu persetujuan Manager/Admin.</span>}
        {t.status === 'posted' && ['manual', 'bank_import'].includes(t.source) && MGR.includes(role) && !t.reconciled && <button disabled={busy} onClick={() => { const n = askNote('Alasan pembatalan (wajib):'); if (n) post('/void', { note: n }, 'Transaksi dibatalkan (jurnal dibalik).'); }} style={btn('#fd7e14')} data-testid="td-void">Batalkan</button>}
        {manual && ['draft', 'revision', 'rejected'].includes(t.status) && <button disabled={busy} onClick={async () => { if (window.confirm('Hapus transaksi?')) { setBusy(true); try { await api.del(`/finance/cash/txns/${t.id}`); await onChanged(null, 'Dihapus.'); } catch (e) { onError(e.message); } finally { setBusy(false); } } }} style={btn('#6c757d')}>Hapus</button>}
      </div>
      <HistoryTable history={t.history} />
    </Modal>
  );
}

/* ------------------------- Mutasi bank & rekonsiliasi ------------------------- */
const parseStatement = (text) => text.split(/\r?\n/).map((l) => l.trim()).filter(Boolean).map((l) => {
  const sep = l.includes('\t') ? '\t' : l.includes(';') ? ';' : ',';
  const p = l.split(sep).map((x) => x.trim());
  return { date: p[0], description: p[1] || '', reference: p[2] || '', amount: Number((p[3] || '').replace(/\s/g, '')) };
});

function Recon() {
  const banks = useData('/finance/bank-accounts');
  const coa = useAccounts();
  const [acc, setAcc] = useState('');
  const [lines, setLines] = useState([]);
  const [text, setText] = useState('');
  const [sug, setSug] = useState([]);
  const [sum, setSum] = useState(null);
  const [st, setSt] = useState({ date: todayISO(), balance: '' });
  const [create, setCreate] = useState(null);
  const [msg, setMsg] = useState(null);
  const ok = (t) => setMsg({ type: 'ok', text: t });
  const err = (e) => setMsg({ type: 'err', text: e.message || e });
  const load = async (id = acc) => { if (!id) return; try { setLines(await api.get(`/finance/bank/statement-lines?accountId=${id}`)); setSug(await api.get(`/finance/bank/reconcile/suggest?accountId=${id}`)); setSum(null); } catch (e) { err(e); } };
  const imp = async () => { try { const r = await api.post('/finance/bank/statements/import', { accountId: acc, lines: parseStatement(text) }); ok(`${r.imported} baris diimpor, ${r.duplicates} duplikat dilewati.`); setText(''); await load(); } catch (e) { err(e); } };
  const act = async (fn, t) => { try { await fn(); if (t) ok(t); await load(); } catch (e) { err(e); } };
  const compute = async () => { try { setSum(await api.get(`/finance/bank/reconcile/summary?accountId=${acc}&statementDate=${st.date}&statementBalance=${num(st.balance)}`)); } catch (e) { err(e); } };
  const finalize = async () => { try { const r = await api.post('/finance/bank/reconciliations', { accountId: acc, statementDate: st.date, statementBalance: num(st.balance), note: '' }); ok(`Rekonsiliasi ${r.reconNumber} selesai.`); await load(); } catch (e) { err(e); } };
  const sugFor = (l) => sug.find((s) => s.line.id === l.id);
  return (
    <div>
      <Notice msg={msg} onClose={() => setMsg(null)} />
      <FormField label="Rekening" basis="34%"><select value={acc} onChange={(e) => { setAcc(e.target.value); load(e.target.value); }} style={inputStyle} data-testid="rc-account"><option value="">— pilih rekening bank —</option>{banks.data.filter((b) => b.active !== false && b.type === 'bank').map((b) => <option key={b.id} value={b.id}>{b.name}</option>)}</select></FormField>
      {acc && (
        <>
          <div style={{ background: '#f9f9f9', padding: '10px 12px', borderRadius: '6px', margin: '10px 0' }}>
            <b>Impor mutasi bank</b> <span style={{ fontSize: '12px', color: '#777' }}>— satu baris per mutasi: <code>tanggal;uraian;referensi;nominal</code> (nominal + = uang masuk, − = uang keluar). Contoh: <code>2026-11-03;Transfer dari PT ABC;INV-001;1500000</code></span>
            <textarea value={text} onChange={(e) => setText(e.target.value)} rows={4} style={{ ...inputStyle, fontFamily: 'monospace', margin: '6px 0' }} data-testid="rc-text" />
            <button disabled={!text.trim()} onClick={imp} style={btn('#28a745')} data-testid="rc-import">Impor</button>
            <button onClick={() => act(async () => { const r = await api.post('/finance/bank/reconcile/auto-match', { accountId: acc }); ok(`${r.matched} mutasi dicocokkan otomatis.`); }, null)} style={btn('#6f42c1')} data-testid="rc-auto">Cocokkan otomatis</button>
          </div>
          <table style={tableStyle}>
            <thead><tr>{['Tanggal', 'Uraian', 'Referensi', 'Nominal', 'Status', 'Usulan / tindakan'].map((h) => <th key={h} style={headCell}>{h}</th>)}</tr></thead>
            <tbody>
              {lines.map((l) => {
                const s = sugFor(l);
                return (
                  <tr key={l.id} data-testid={`rl-row-${l.reference || l.description}`}>
                    <td style={cell}>{fmtDate(l.date)}</td><td style={cell}>{l.description}</td><td style={cell}>{l.reference}</td><td style={{ ...cell, textAlign: 'right', color: l.amount >= 0 ? '#155724' : '#a71d2a' }}>{fmtN(l.amount)}</td><td style={cell}>{l.status}</td>
                    <td style={{ ...cell, fontSize: '12px' }}>
                      {l.status === 'unmatched' && (
                        <>
                          {s && <button onClick={() => act(() => api.post(`/finance/bank/statement-lines/${l.id}/match`, { txnId: s.txn.id }), 'Dicocokkan.')} style={btn('#17a2b8')} data-testid={`rl-match-${l.reference || l.description}`}>Cocokkan: {s.txn.txnNumber}</button>}
                          <button onClick={() => setCreate({ line: l, counterAccount: '', description: l.description })} style={btn('#fd7e14')} data-testid={`rl-create-${l.reference || l.description}`}>Buat transaksi</button>
                          <button onClick={() => { const n = window.prompt('Alasan diabaikan (wajib):'); if (n && n.trim()) act(() => api.post(`/finance/bank/statement-lines/${l.id}/ignore`, { note: n.trim() }), 'Diabaikan.'); }} style={btn('#6c757d')}>Abaikan</button>
                        </>
                      )}
                      {l.status === 'matched' && <button onClick={() => act(() => api.post(`/finance/bank/statement-lines/${l.id}/unmatch`, {}), 'Pencocokan dibatalkan.')} style={btn('#6c757d')}>Batalkan cocok</button>}
                    </td>
                  </tr>
                );
              })}
              {lines.length === 0 && <tr><td colSpan={6} style={{ ...cell, textAlign: 'center', color: '#888' }}>Belum ada mutasi bank.</td></tr>}
            </tbody>
          </table>

          <div style={{ background: '#f6fbff', padding: '12px', borderRadius: '6px', margin: '14px 0' }}>
            <b>Rekonsiliasi</b>
            <div style={{ display: 'flex', gap: '10px', alignItems: 'flex-end', flexWrap: 'wrap', margin: '6px 0' }}>
              <label style={{ fontSize: '12px', color: '#555' }}>Tanggal laporan bank<br /><input type="date" max={todayISO()} value={st.date} onChange={(e) => setSt({ ...st, date: e.target.value })} style={{ padding: '6px' }} data-testid="rs-date" /></label>
              <label style={{ fontSize: '12px', color: '#555' }}>Saldo akhir menurut bank<br /><input type="number" step="any" value={st.balance} onChange={(e) => setSt({ ...st, balance: e.target.value })} style={{ padding: '6px' }} data-testid="rs-balance" /></label>
              <button onClick={compute} style={btn('#17a2b8')} data-testid="rs-compute">Hitung selisih</button>
            </div>
            {sum && (
              <div data-testid="rs-result">
                <table style={tableStyle}><tbody>
                  <tr><td style={cell}>Saldo menurut bank</td><td style={{ ...cell, textAlign: 'right' }}>{fmtN(sum.statementBalance)}</td></tr>
                  <tr><td style={cell}>Saldo buku (ERP) per tanggal</td><td style={{ ...cell, textAlign: 'right' }}>{fmtN(sum.bookBalance)}</td></tr>
                  <tr><td style={cell}>Mutasi bank belum tercatat di ERP</td><td style={{ ...cell, textAlign: 'right' }}>{fmtN(sum.unmatchedStatement)}</td></tr>
                  <tr><td style={cell}>Transaksi ERP belum muncul di bank</td><td style={{ ...cell, textAlign: 'right' }}>{fmtN(sum.unmatchedBook)}</td></tr>
                  <tr style={{ fontWeight: 600, background: sum.balanced ? '#f1fbf3' : '#fdf1f2' }}><td style={cell}>Selisih</td><td style={{ ...cell, textAlign: 'right' }} data-testid="rs-diff">{fmtN(sum.difference)} {sum.balanced ? '✔' : '✗'}</td></tr>
                </tbody></table>
                {sum.unmatchedTxns.length > 0 && <p style={{ fontSize: '12px', color: '#666' }}>Transaksi ERP belum di bank: {sum.unmatchedTxns.map((t) => `${t.txnNumber} (${fmtN(t.signed)})`).join(', ')}</p>}
                <button disabled={!sum.balanced || sum.unmatchedLines.length > 0} onClick={finalize} style={btn('#28a745')} data-testid="rs-finalize">Selesaikan rekonsiliasi</button>
                {sum.unmatchedLines.length > 0 && <span style={{ color: '#856404', fontSize: '12px' }}> {sum.unmatchedLines.length} mutasi bank belum ditangani.</span>}
              </div>
            )}
          </div>
          <ReconHistory accId={acc} />
        </>
      )}
      {create && (
        <Modal title="Buat transaksi dari mutasi bank" onClose={() => setCreate(null)} width={620}>
          <p style={{ fontSize: '13px' }}>{fmtDate(create.line.date)} · {create.line.description} · <b>{fmtN(create.line.amount)}</b></p>
          <Grid>
            <FormField label="Akun lawan (GL) *" basis="100%"><AccountSelect value={create.counterAccount} onChange={(v) => setCreate({ ...create, counterAccount: v })} accounts={coa.active} testid="ct-account" style={{ width: '100%' }} /></FormField>
            <FormField label="Keterangan" basis="100%"><input value={create.description} maxLength={300} onChange={(e) => setCreate({ ...create, description: e.target.value })} style={inputStyle} /></FormField>
          </Grid>
          <button disabled={!create.counterAccount} onClick={() => act(async () => { await api.post(`/finance/bank/statement-lines/${create.line.id}/create-txn`, { counterAccount: create.counterAccount, description: create.description }); setCreate(null); }, 'Transaksi dibuat, diposting, dan dicocokkan.')} style={btn('#28a745')} data-testid="ct-save">Buat &amp; cocokkan</button>
        </Modal>
      )}
    </div>
  );
}

function ReconHistory({ accId }) {
  const list = useData('/finance/bank/reconciliations');
  const rows = list.data.filter((r) => r.accountId === accId);
  if (rows.length === 0) return null;
  return (
    <div>
      <h4 style={{ margin: '8px 0 4px' }}>Riwayat rekonsiliasi</h4>
      <table style={tableStyle}>
        <thead><tr>{['No.', 'Tanggal laporan', 'Saldo bank', 'Saldo buku', 'Selisih', 'Oleh'].map((h) => <th key={h} style={headCell}>{h}</th>)}</tr></thead>
        <tbody>{rows.map((r) => <tr key={r.id}><td style={cell}>{r.reconNumber}</td><td style={cell}>{fmtDate(r.statementDate)}</td><td style={cell}>{fmtN(r.statementBalance)}</td><td style={cell}>{fmtN(r.bookBalance)}</td><td style={cell}>{fmtN(r.difference)}</td><td style={cell}>{r.createdByName}</td></tr>)}</tbody>
      </table>
    </div>
  );
}

/* --------------------------- Arus kas & proyeksi --------------------------- */
function Flow() {
  const [from, setFrom] = useState(monthStart());
  const [to, setTo] = useState(todayISO());
  const [data, setData] = useState(null);
  const [msg, setMsg] = useState(null);
  const load = async () => { try { setData(await api.get(`/finance/cash/flow?from=${from}&to=${to}`)); } catch (e) { setMsg({ type: 'err', text: e.message }); } };
  return (
    <div>
      <Notice msg={msg} onClose={() => setMsg(null)} />
      <RangeBar from={from} to={to} setFrom={setFrom} setTo={setTo} onLoad={load} testid="cf" />
      {data && (
        <div data-testid="cf-result">
          <p>Saldo awal <b>{rp(data.opening)}</b> + masuk <b style={{ color: '#155724' }}>{rp(data.inflow)}</b> − keluar <b style={{ color: '#a71d2a' }}>{rp(data.outflow)}</b> = saldo akhir <b data-testid="cf-closing">{rp(data.closing)}</b> <span style={{ color: '#777', fontSize: '12px' }}>(transfer antar-rekening {rp(data.transfers)} tidak mengubah total)</span></p>
          <table style={tableStyle}>
            <thead><tr>{['Aktivitas', 'Rincian', 'Masuk', 'Keluar', 'Bersih'].map((h) => <th key={h} style={headCell}>{h}</th>)}</tr></thead>
            <tbody>{data.rows.map((r, i) => <tr key={i}><td style={cell}>{CF[r.category]}</td><td style={cell}>{r.label}</td><td style={{ ...cell, textAlign: 'right' }}>{fmtN(r.inflow)}</td><td style={{ ...cell, textAlign: 'right' }}>{fmtN(r.outflow)}</td><td style={{ ...cell, textAlign: 'right' }}>{fmtN(r.net)}</td></tr>)}
              {data.rows.length === 0 && <tr><td colSpan={5} style={{ ...cell, textAlign: 'center', color: '#888' }}>Tidak ada transaksi pada rentang ini.</td></tr>}</tbody>
          </table>
          <h4 style={{ margin: '10px 0 4px' }}>Per rekening</h4>
          <table style={tableStyle}>
            <thead><tr>{['Rekening', 'Saldo awal', 'Saldo akhir'].map((h) => <th key={h} style={headCell}>{h}</th>)}</tr></thead>
            <tbody>{data.accounts.map((a) => <tr key={a.accountId}><td style={cell}>{a.name}</td><td style={{ ...cell, textAlign: 'right' }}>{fmtN(a.opening)}</td><td style={{ ...cell, textAlign: 'right' }}>{fmtN(a.closing)}</td></tr>)}</tbody>
          </table>
        </div>
      )}
    </div>
  );
}

function Forecast() {
  const [days, setDays] = useState(60);
  const [data, setData] = useState(null);
  const [msg, setMsg] = useState(null);
  const load = async () => { try { setData(await api.get(`/finance/cash/forecast?days=${days}`)); } catch (e) { setMsg({ type: 'err', text: e.message }); } };
  return (
    <div>
      <Notice msg={msg} onClose={() => setMsg(null)} />
      <p style={{ fontSize: '13px', color: '#666' }}>Proyeksi mingguan dari saldo kas &amp; bank saat ini, piutang jatuh tempo (masuk) dan utang jatuh tempo (keluar). Yang sudah lewat jatuh tempo dimasukkan ke minggu pertama.</p>
      <div style={{ display: 'flex', gap: '10px', alignItems: 'flex-end', marginBottom: '10px' }}>
        <label style={{ fontSize: '12px', color: '#555' }}>Horizon (hari)<br /><input type="number" min="7" max="180" value={days} onChange={(e) => setDays(e.target.value)} style={{ padding: '6px', width: '90px' }} data-testid="fc-days" /></label>
        <button onClick={load} style={btn('#17a2b8')} data-testid="fc-load">Hitung</button>
      </div>
      {data && (
        <div data-testid="fc-result">
          <p>Saldo sekarang <b>{rp(data.currentBalance)}</b> · saldo terendah proyeksi <b>{rp(data.minimumBalance)}</b> · {data.fundingNeed > 0 ? <b style={{ color: '#a71d2a' }} data-testid="fc-need">kebutuhan dana tambahan {rp(data.fundingNeed)}</b> : <span style={{ color: '#155724' }}>likuiditas mencukupi</span>}</p>
          <table style={tableStyle}>
            <thead><tr>{['Minggu', 'Piutang masuk', 'Utang keluar', 'Proyeksi saldo akhir'].map((h) => <th key={h} style={headCell}>{h}</th>)}</tr></thead>
            <tbody>{data.rows.map((r) => <tr key={r.weekStart} style={{ background: r.projected < 0 ? '#fdf1f2' : undefined }}><td style={cell}>{fmtDate(r.weekStart)} – {fmtDate(r.weekEnd)}{r.overdueIncluded ? ' (+ yang sudah lewat tempo)' : ''}</td><td style={{ ...cell, textAlign: 'right' }}>{fmtN(r.inflow)}</td><td style={{ ...cell, textAlign: 'right' }}>{fmtN(r.outflow)}</td><td style={{ ...cell, textAlign: 'right', color: r.projected < 0 ? '#a71d2a' : '#333' }}>{fmtN(r.projected)}</td></tr>)}</tbody>
          </table>
        </div>
      )}
    </div>
  );
}
