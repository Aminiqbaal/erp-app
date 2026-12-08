import React, { useState } from 'react';
import { api } from '../../api';
import { TabBar } from '../../components/hrShared';
import {
  useData, PStatus, Notice, Modal, KV, Grid, FormField, HistoryTable, btn, inputStyle, fmtDate, cell, headCell, tableStyle, normRole, myUid,
} from '../procurement/procShared';
import { num, rp, fmtN, MGR, ADMIN, useAccounts, AccountSelect } from './finShared';

const SEV = { ok: ['#d4edda', '#155724', 'OK'], warn: ['#fff3cd', '#856404', 'Peringatan'], error: ['#f8d7da', '#721c24', 'Kesalahan'] };
const Sev = ({ s }) => { const x = SEV[s] || SEV.ok; return <span style={{ background: x[0], color: x[1], padding: '2px 8px', borderRadius: '10px', fontSize: '12px' }}>{x[2]}</span>; };
const CSTAT = { in_progress: 'Berjalan', pending_approval: 'Menunggu approval', revision: 'Revisi', closed: 'Ditutup', rejected: 'Ditolak', cancelled: 'Dibatalkan', reopened: 'Dibuka kembali' };

export default function ClosingModule({ role }) {
  const [tab, setTab] = useState('periods');
  const r = normRole(role);
  return (
    <div>
      <h2 style={{ marginTop: 0 }}>🔒 Financial Closing &amp; Reconciliation</h2>
      <p style={{ color: '#666' }}>
        Penutupan periode akuntansi per bulan secara berurutan: checklist departemen, validasi otomatis (jurnal tertunda, penyusutan, sinkronisasi GL, rekonsiliasi bank/AP/AR/aset, trial balance),
        jurnal penyesuaian (accrual &amp; biaya dibayar dimuka), persetujuan, lalu periode dikunci dan laporan final disimpan. Periode berikutnya otomatis dibuka.
      </p>
      <TabBar tabs={[['periods', 'Periode & penutupan'], ['prepaid', 'Biaya dibayar dimuka']]} value={tab} onChange={setTab} />
      {tab === 'periods' && <Periods role={r} />}
      {tab === 'prepaid' && <Prepaids />}
    </div>
  );
}

function Periods({ role }) {
  const periods = useData('/finance/periods');
  const closings = useData('/finance/closing');
  const [msg, setMsg] = useState(null);
  const [detail, setDetail] = useState(null);
  const ok = (text) => setMsg({ type: 'ok', text });
  const err = (e) => setMsg({ type: 'err', text: e.message || e });
  const reloadAll = async () => { await periods.reload(); await closings.reload(); };
  const start = async (p) => { try { const d = await api.post('/finance/closing', { period: p }); await reloadAll(); setDetail(d); ok(`Penutupan ${d.closingNumber} dimulai.`); } catch (e) { err(e); } };
  const open = async (id) => { try { setDetail(await api.get(`/finance/closing/${id}`)); } catch (e) { err(e); } };
  const changed = async (doc, text) => { await reloadAll(); setDetail(doc ? await api.get(`/finance/closing/${doc.id}`).catch(() => doc) : null); if (text) ok(text); };
  return (
    <div>
      <Notice msg={msg} onClose={() => setMsg(null)} />
      {periods.error && <Notice msg={{ type: 'err', text: periods.error }} onClose={() => {}} />}
      <table style={tableStyle}>
        <thead><tr>{['Periode', 'Status periode', 'Penutupan', 'Status penutupan', ''].map((h) => <th key={h} style={headCell}>{h}</th>)}</tr></thead>
        <tbody>
          {periods.data.slice(0, 14).map((p) => (
            <tr key={p.period} data-testid={`pd-row-${p.period}`}>
              <td style={cell}><b>{p.period}</b>{!p.ended ? <span style={{ fontSize: '11px', color: '#888' }}> (berjalan)</span> : null}</td>
              <td style={cell}><span style={{ color: p.status === 'closed' ? '#a71d2a' : '#155724' }}>{p.status === 'closed' ? '🔒 Ditutup' : '🔓 Terbuka'}</span></td>
              <td style={cell}>{p.closingNumber || '-'}</td><td style={cell}>{CSTAT[p.closingStatus] || '-'}</td>
              <td style={cell}>
                {p.closingId && <button onClick={() => open(p.closingId)} style={btn('#17a2b8')} data-testid={`pd-open-${p.period}`}>Rincian</button>}
                {!p.closingId && p.status !== 'closed' && p.ended && p.previousClosed && <button onClick={() => start(p.period)} style={btn('#28a745')} data-testid={`pd-start-${p.period}`}>Mulai penutupan</button>}
                {!p.closingId && p.status !== 'closed' && p.ended && !p.previousClosed && <span style={{ fontSize: '12px', color: '#856404' }}>tutup periode sebelumnya dulu</span>}
              </td>
            </tr>
          ))}
        </tbody>
      </table>
      <h4 style={{ margin: '14px 0 4px' }}>Riwayat penutupan</h4>
      <table style={tableStyle}>
        <thead><tr>{['No.', 'Periode', 'Status', 'Dibuat oleh', 'Disetujui oleh', ''].map((h) => <th key={h} style={headCell}>{h}</th>)}</tr></thead>
        <tbody>
          {closings.data.map((c) => <tr key={c.id}><td style={cell}>{c.closingNumber}</td><td style={cell}>{c.period}</td><td style={cell}>{CSTAT[c.status]}</td><td style={cell}>{c.createdByName}</td><td style={cell}>{c.approvedByName || '-'}</td><td style={cell}><button onClick={() => open(c.id)} style={btn('#6c757d')}>Buka</button></td></tr>)}
          {closings.data.length === 0 && <tr><td colSpan={6} style={{ ...cell, textAlign: 'center', color: '#888' }}>Belum ada penutupan.</td></tr>}
        </tbody>
      </table>
      {detail && <ClosingDetail c={detail} role={role} onClose={() => setDetail(null)} onChanged={changed} onError={err} />}
    </div>
  );
}

function ClosingDetail({ c, role, onClose, onChanged, onError }) {
  const accts = useAccounts();
  const ccs = useData('/cost-centers');
  const [busy, setBusy] = useState(false);
  const [tab, setTab] = useState('check');
  const [ack, setAck] = useState('');
  const [acc, setAcc] = useState(null);
  const [custom, setCustom] = useState('');
  const editable = ['in_progress', 'revision'].includes(c.status);
  const canDecide = MGR.includes(role) && (c.createdBy !== myUid() || role === 'super_admin');
  const run = async (fn, text) => { setBusy(true); try { await onChanged(await fn(), text); setAcc(null); } catch (e) { onError(e); } finally { setBusy(false); } };
  const post = (p, body, text) => run(() => api.post(`/finance/closing/${c.id}${p}`, body), text);
  const askNote = (l) => { const n = window.prompt(l); return n && n.trim() ? n.trim() : null; };
  const setItem = (key, patch) => post('/checklist', { items: [{ ...(c.checklist.find((i) => i.key === key)), ...patch, key }] }, null);
  const checks = c.checks || [];
  const reports = c.reports || {};
  const tb = reports.trialBalance;
  return (
    <Modal title={`${c.closingNumber} — penutupan ${c.period}`} onClose={onClose} width={1150}>
      <Grid>
        <KV label="Status"><b>{CSTAT[c.status]}</b></KV><KV label="Dibuat oleh">{c.createdByName}</KV><KV label="Disetujui oleh">{c.approvedByName || '-'}</KV>
        <KV label="Kesalahan / peringatan">{c.errorCount ?? '-'} / {c.warnCount ?? '-'}</KV><KV label="Jurnal penutup tahun">{c.yearEndJournal || '-'}</KV><KV label="Divalidasi">{c.validatedAt ? new Date(c.validatedAt).toLocaleString('id-ID') : '-'}</KV>
      </Grid>
      {c.decisionNote && <p style={{ color: '#856404', margin: '4px 0' }}><b>Catatan:</b> {c.decisionNote}</p>}
      {c.ackNote && <p style={{ margin: '4px 0', fontSize: '13px' }}><b>Pengakuan peringatan:</b> {c.ackNote}</p>}
      <TabBar tabs={[['check', 'Checklist & validasi'], ['adj', `Penyesuaian (${(c.adjustments || []).length})`], ['reports', 'Laporan final']]} value={tab} onChange={setTab} />

      {tab === 'check' && (
        <div>
          <h4 style={{ margin: '4px 0' }}>Checklist penutupan</h4>
          <table style={tableStyle}>
            <thead><tr>{['Selesai', 'Butir', 'Penanggung jawab', 'Catatan'].map((h) => <th key={h} style={headCell}>{h}</th>)}</tr></thead>
            <tbody>{(c.checklist || []).map((i) => (
              <tr key={i.key}>
                <td style={cell}><input type="checkbox" disabled={!editable || busy} checked={!!i.done} onChange={(e) => setItem(i.key, { done: e.target.checked })} data-testid={`cl-${i.key}`} /></td>
                <td style={cell}>{i.label}{i.done && i.doneBy ? <div style={{ fontSize: '11px', color: '#888' }}>oleh {i.doneBy}</div> : null}</td>
                <td style={cell}>{editable ? <input defaultValue={i.assignee} maxLength={80} onBlur={(e) => e.target.value !== i.assignee && setItem(i.key, { assignee: e.target.value })} style={{ ...inputStyle, width: '150px' }} /> : i.assignee || '-'}</td>
                <td style={cell}>{editable ? <input defaultValue={i.note} maxLength={200} onBlur={(e) => e.target.value !== i.note && setItem(i.key, { note: e.target.value })} style={inputStyle} /> : i.note || '-'}</td>
              </tr>
            ))}</tbody>
          </table>
          {editable && <div style={{ margin: '6px 0' }}><input placeholder="Tambah butir checklist…" value={custom} maxLength={200} onChange={(e) => setCustom(e.target.value)} style={{ ...inputStyle, width: '320px' }} /><button disabled={!custom.trim() || busy} onClick={() => post('/checklist', { items: [], add: custom.trim() }, null).then(() => setCustom(''))} style={btn('#17a2b8')}>+ Butir</button></div>}

          <h4 style={{ margin: '12px 0 4px' }}>Validasi otomatis</h4>
          {editable && <button disabled={busy} onClick={() => post('/validate', {}, 'Validasi dijalankan.')} style={btn('#6f42c1')} data-testid="cl-validate">Jalankan validasi</button>}
          <table style={{ ...tableStyle, marginTop: '6px' }} data-testid="cl-checks">
            <thead><tr>{['Pemeriksaan', 'Hasil', 'Rincian'].map((h) => <th key={h} style={headCell}>{h}</th>)}</tr></thead>
            <tbody>{checks.map((k) => <tr key={k.key} data-testid={`ck-${k.key}`}><td style={cell}>{k.label}</td><td style={cell}><Sev s={k.severity} /></td><td style={{ ...cell, fontSize: '12px' }}>{k.detail || '-'}</td></tr>)}
              {checks.length === 0 && <tr><td colSpan={3} style={{ ...cell, textAlign: 'center', color: '#888' }}>Belum divalidasi.</td></tr>}</tbody>
          </table>
        </div>
      )}

      {tab === 'adj' && (
        <div>
          {editable && (
            <div style={{ display: 'flex', gap: '8px', margin: '4px 0 10px', flexWrap: 'wrap' }}>
              <button disabled={busy} onClick={() => setAcc({ description: '', expenseAccount: '', amount: '', costCenterId: '' })} style={btn('#fd7e14')} data-testid="adj-accrual-open">+ Accrual</button>
              <button disabled={busy} onClick={() => post('/prepaid-run', {}, 'Amortisasi biaya dibayar dimuka dijalankan.')} style={btn('#17a2b8')} data-testid="adj-prepaid-run">Jalankan amortisasi prepaid</button>
            </div>
          )}
          {acc && (
            <div style={{ background: '#fffaf0', padding: '12px', borderRadius: '6px', marginBottom: '10px' }} data-testid="adj-accrual-box">
              <b>Accrual akhir periode</b> <span style={{ fontSize: '12px', color: '#777' }}>(Dr beban / Cr biaya yang masih harus dibayar; dibalik otomatis awal periode berikutnya)</span>
              <Grid>
                <FormField label="Uraian *" basis="34%"><input value={acc.description} maxLength={200} onChange={(e) => setAcc({ ...acc, description: e.target.value })} style={inputStyle} data-testid="acc-desc" /></FormField>
                <FormField label="Akun beban *" basis="30%"><AccountSelect value={acc.expenseAccount} onChange={(v) => setAcc({ ...acc, expenseAccount: v })} accounts={accts.active} types={['expense']} testid="acc-account" style={{ width: '100%' }} /></FormField>
                <FormField label="Nominal *" basis="16%"><input type="number" min="0" step="any" value={acc.amount} onChange={(e) => setAcc({ ...acc, amount: e.target.value })} style={inputStyle} data-testid="acc-amount" /></FormField>
                <FormField label="Cost center" basis="14%"><select value={acc.costCenterId} onChange={(e) => setAcc({ ...acc, costCenterId: e.target.value })} style={inputStyle}><option value="">—</option>{ccs.data.filter((x) => x.active !== false).map((x) => <option key={x.id} value={x.id}>{x.code}</option>)}</select></FormField>
              </Grid>
              <button disabled={busy} onClick={() => post('/accrual', { ...acc, amount: num(acc.amount) }, 'Accrual diposting dan dijadwalkan dibalik.')} style={btn('#28a745')} data-testid="acc-save">Posting accrual</button>
            </div>
          )}
          <table style={tableStyle}>
            <thead><tr>{['Jenis', 'Uraian', 'Nominal', 'Jurnal', 'Pembalik', 'Oleh'].map((h) => <th key={h} style={headCell}>{h}</th>)}</tr></thead>
            <tbody>{(c.adjustments || []).map((a, i) => <tr key={i}><td style={cell}>{a.kind === 'accrual' ? 'Accrual' : 'Amortisasi prepaid'}</td><td style={cell}>{a.description}</td><td style={{ ...cell, textAlign: 'right' }}>{fmtN(a.amount)}</td><td style={cell}>{a.journalNumber}</td><td style={cell}>{a.reversalNumber || '-'}</td><td style={cell}>{a.by}</td></tr>)}
              {(c.adjustments || []).length === 0 && <tr><td colSpan={6} style={{ ...cell, textAlign: 'center', color: '#888' }}>Belum ada jurnal penyesuaian pada penutupan ini. Jurnal penyesuaian lain dapat dibuat di modul General Ledger (jenis “Penyesuaian”).</td></tr>}</tbody>
          </table>
        </div>
      )}

      {tab === 'reports' && (
        <div>
          {!tb && <p style={{ color: '#888' }}>Laporan final tersedia setelah penutupan disetujui.</p>}
          {tb && (
            <div data-testid="cl-reports">
              <p>Laba bersih bulan ini <b>{rp(reports.incomeStatementMonth.netIncome)}</b> · YTD <b>{rp(reports.incomeStatementYTD.netIncome)}</b> · total aset <b>{rp(reports.balanceSheet.totalAssets)}</b> · neraca {reports.balanceSheet.balanced ? '✔ seimbang' : '⚠ tidak seimbang'} · trial balance {tb.balanced ? '✔ seimbang' : '⚠ tidak seimbang'}</p>
              <div style={{ maxHeight: '320px', overflow: 'auto' }}>
                <table style={tableStyle}>
                  <thead><tr><th style={headCell}>Akun</th><th style={headCell}>Saldo akhir Debit</th><th style={headCell}>Saldo akhir Kredit</th></tr></thead>
                  <tbody>{tb.rows.map((r) => <tr key={r.code}><td style={cell}>{r.code} — {r.name}</td><td style={{ ...cell, textAlign: 'right' }}>{r.endDebit ? fmtN(r.endDebit) : ''}</td><td style={{ ...cell, textAlign: 'right' }}>{r.endCredit ? fmtN(r.endCredit) : ''}</td></tr>)}
                    <tr style={{ background: '#f6f6f6', fontWeight: 600 }}><td style={cell}>Total</td><td style={{ ...cell, textAlign: 'right' }}>{fmtN(tb.totals.endDebit)}</td><td style={{ ...cell, textAlign: 'right' }}>{fmtN(tb.totals.endCredit)}</td></tr></tbody>
                </table>
              </div>
            </div>
          )}
        </div>
      )}

      <div style={{ margin: '14px 0', padding: '10px', background: '#f6f6f6', borderRadius: '6px' }}>
        {editable && (
          <>
            <input placeholder="Catatan pengakuan peringatan (wajib bila ada peringatan)" value={ack} maxLength={300} onChange={(e) => setAck(e.target.value)} style={{ ...inputStyle, width: '380px', marginRight: '8px' }} data-testid="cl-ack" />
            <button disabled={busy} onClick={() => post('/submit', { ackNote: ack }, 'Penutupan diajukan untuk persetujuan.')} style={btn('#28a745')} data-testid="cl-submit">Ajukan penutupan</button>
            <button disabled={busy} onClick={() => { const n = askNote('Alasan pembatalan (wajib):'); if (n) post('/cancel', { note: n }, 'Penutupan dibatalkan.'); }} style={btn('#6c757d')}>Batalkan proses</button>
          </>
        )}
        {c.status === 'pending_approval' && canDecide && (
          <>
            <button disabled={busy} onClick={() => post('/approve', { note: window.prompt('Catatan persetujuan (opsional):') || '' }, 'Periode ditutup dan laporan final disimpan.')} style={btn('#28a745')} data-testid="cl-approve">Setujui &amp; tutup periode</button>
            <button disabled={busy} onClick={() => { const n = askNote('Bagian yang perlu direvisi (wajib):'); if (n) post('/revise', { note: n }, 'Dikembalikan untuk revisi.'); }} style={btn('#ffc107', '#333')} data-testid="cl-revise">Minta revisi</button>
            <button disabled={busy} onClick={() => { const n = askNote('Alasan penolakan (wajib):'); if (n) post('/reject', { note: n }, 'Penutupan ditolak.'); }} style={btn('#dc3545')}>Tolak</button>
          </>
        )}
        {c.status === 'pending_approval' && !canDecide && <span style={{ color: '#856404', fontSize: '13px' }}>Menunggu persetujuan Manager/Admin (pembuat tidak dapat menyetujui sendiri).</span>}
        {c.status === 'closed' && ADMIN.includes(role) && <button disabled={busy} onClick={() => { const n = askNote('Alasan membuka kembali periode (wajib):'); if (n) post('/reopen', { note: n }, 'Periode dibuka kembali.'); }} style={btn('#dc3545')} data-testid="cl-reopen">Buka kembali periode</button>}
      </div>
      <HistoryTable history={c.history} />
    </Modal>
  );
}

function Prepaids() {
  const list = useData('/finance/prepaids');
  const accts = useAccounts();
  const [form, setForm] = useState(null);
  const [msg, setMsg] = useState(null);
  const err = (e) => setMsg({ type: 'err', text: e.message || e });
  const save = async () => { try { await api.post('/finance/prepaids', { ...form, totalAmount: num(form.totalAmount), months: Math.trunc(num(form.months)) }); setForm(null); setMsg({ type: 'ok', text: 'Jadwal amortisasi dibuat.' }); await list.reload(); } catch (e) { err(e); } };
  return (
    <div>
      <Notice msg={msg} onClose={() => setMsg(null)} />
      <p style={{ fontSize: '13px', color: '#666' }}>Daftar biaya dibayar dimuka yang diamortisasi bulanan (Dr beban / Cr biaya dibayar dimuka) saat penutupan. Pembayaran awalnya dicatat terpisah (mis. transaksi kas dengan akun lawan 1-1700).</p>
      <button onClick={() => setForm({ description: '', totalAmount: '', startPeriod: new Date().toISOString().slice(0, 7), months: 12, expenseAccount: '', prepaidAccount: '' })} style={{ ...btn('#28a745'), marginBottom: '10px' }} data-testid="pp-new">+ Biaya dibayar dimuka</button>
      <table style={tableStyle}>
        <thead><tr>{['Uraian', 'Total', 'Mulai', 'Bulan', 'Akun beban', 'Sudah diamortisasi', 'Sisa', 'Aktif', ''].map((h) => <th key={h} style={headCell}>{h}</th>)}</tr></thead>
        <tbody>
          {list.data.map((p) => <tr key={p.id} data-testid={`pp-row-${p.description}`}><td style={cell}>{p.description}</td><td style={{ ...cell, textAlign: 'right' }}>{fmtN(p.totalAmount)}</td><td style={cell}>{p.startPeriod}</td><td style={cell}>{p.months}</td><td style={cell}>{p.expenseAccount}</td><td style={{ ...cell, textAlign: 'right' }}>{fmtN(p.amortizedTotal)}</td><td style={{ ...cell, textAlign: 'right' }}>{fmtN(p.remaining)}</td><td style={cell}>{p.active === false ? 'Tidak' : 'Ya'}</td>
            <td style={cell}>{p.active !== false && <button onClick={async () => { if (window.confirm('Nonaktifkan jadwal ini?')) { try { await api.post(`/finance/prepaids/${p.id}/deactivate`, {}); await list.reload(); } catch (e) { err(e); } } }} style={btn('#6c757d')}>Nonaktifkan</button>}</td></tr>)}
          {list.data.length === 0 && <tr><td colSpan={9} style={{ ...cell, textAlign: 'center', color: '#888' }}>Belum ada biaya dibayar dimuka.</td></tr>}
        </tbody>
      </table>
      {form && (
        <Modal title="Biaya dibayar dimuka baru" onClose={() => setForm(null)} width={760}>
          <Grid>
            <FormField label="Uraian *" basis="48%"><input value={form.description} maxLength={200} onChange={(e) => setForm({ ...form, description: e.target.value })} style={inputStyle} data-testid="ppf-desc" /></FormField>
            <FormField label="Total *" basis="20%"><input type="number" min="0" step="any" value={form.totalAmount} onChange={(e) => setForm({ ...form, totalAmount: e.target.value })} style={inputStyle} data-testid="ppf-total" /></FormField>
            <FormField label="Mulai (YYYY-MM) *" basis="16%"><input type="month" value={form.startPeriod} onChange={(e) => setForm({ ...form, startPeriod: e.target.value })} style={inputStyle} data-testid="ppf-start" /></FormField>
            <FormField label="Jumlah bulan *" basis="12%"><input type="number" min="2" max="120" value={form.months} onChange={(e) => setForm({ ...form, months: e.target.value })} style={inputStyle} data-testid="ppf-months" /></FormField>
            <FormField label="Akun beban *" basis="46%"><AccountSelect value={form.expenseAccount} onChange={(v) => setForm({ ...form, expenseAccount: v })} accounts={accts.active} types={['expense']} testid="ppf-expense" style={{ width: '100%' }} /></FormField>
            <FormField label="Akun biaya dibayar dimuka (opsional)" basis="46%"><AccountSelect value={form.prepaidAccount} onChange={(v) => setForm({ ...form, prepaidAccount: v })} accounts={accts.active} types={['asset']} testid="ppf-prepaid" style={{ width: '100%' }} /></FormField>
          </Grid>
          <button onClick={save} style={btn('#28a745')} data-testid="ppf-save">Simpan</button>
        </Modal>
      )}
    </div>
  );
}
