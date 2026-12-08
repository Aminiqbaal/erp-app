import React, { useState } from 'react';
import { api } from '../../api';
import { TabBar } from '../../components/hrShared';
import {
  useData, PStatus, Notice, Modal, KV, Grid, FormField, HistoryTable, btn, inputStyle, fmtDate, cell, headCell, tableStyle, todayISO, normRole, myUid,
} from '../procurement/procShared';
import { num, rp, fmtN, MGR } from './finShared';

const BUCKETS = [['current', 'Belum jatuh tempo'], ['d1_30', '1–30 hari'], ['d31_60', '31–60 hari'], ['d61_90', '61–90 hari'], ['d90p', '> 90 hari']];
const METHOD = { transfer: 'Transfer', cash: 'Tunai', giro: 'Giro' };

export default function AparModule({ role }) {
  const [tab, setTab] = useState('ap-open');
  const r = normRole(role);
  return (
    <div>
      <h2 style={{ marginTop: 0 }}>🧾 Accounts Payable &amp; Receivable</h2>
      <p style={{ color: '#666' }}>
        <b>Utang (AP)</b>: invoice pembelian yang sudah dicocokkan &amp; diposting di Procurement → daftar utang, aging, jadwal bayar, dan payment run dengan approval.
        <b> Piutang (AR)</b>: invoice pelanggan dari Sales Order → penerimaan, write-off selisih kecil, pengingat penagihan, dan aging.
      </p>
      <TabBar tabs={[['ap-open', 'AP: Utang terbuka'], ['ap-aging', 'AP: Aging'], ['ap-sched', 'AP: Jadwal bayar'], ['ap-runs', 'AP: Payment run'], ['ar-inv', 'AR: Invoice'], ['ar-aging', 'AR: Aging'], ['ar-rem', 'AR: Pengingat']]} value={tab} onChange={setTab} />
      {tab === 'ap-open' && <ApOpen />}
      {tab === 'ap-aging' && <Aging url="/finance/ap/aging" label="Supplier" testid="apag" />}
      {tab === 'ap-sched' && <ApSchedule />}
      {tab === 'ap-runs' && <ApRuns role={r} />}
      {tab === 'ar-inv' && <ArInvoices role={r} />}
      {tab === 'ar-aging' && <Aging url="/finance/ar/aging" label="Pelanggan" testid="arag" />}
      {tab === 'ar-rem' && <ArReminders />}
    </div>
  );
}

/* --------------------------------- AP --------------------------------- */
function ApOpen() {
  const list = useData('/finance/ap/open');
  return (
    <div>
      {list.error && <Notice msg={{ type: 'err', text: list.error }} onClose={() => {}} />}
      <p style={{ fontSize: '13px', color: '#666' }}>Total utang terbuka: <b data-testid="ap-total">{rp(list.data.reduce((a, p) => a + p.outstanding, 0))}</b> dari {list.data.length} invoice. Untuk membayar, buat <i>Payment run</i> di tab AP: Payment run.</p>
      <table style={tableStyle}>
        <thead><tr>{['Invoice', 'Invoice supplier', 'Supplier', 'PO', 'Tgl invoice', 'Jatuh tempo', 'Total', 'Sisa utang', 'Terlambat', 'Payment run'].map((h) => <th key={h} style={headCell}>{h}</th>)}</tr></thead>
        <tbody>
          {list.data.map((p) => (
            <tr key={p.invoiceId} style={{ background: p.daysOverdue > 0 ? '#fff7f0' : undefined }} data-testid={`apo-row-${p.invoiceNumber}`}>
              <td style={cell}><b>{p.invoiceNumber}</b></td><td style={cell}>{p.supplierInvoiceNumber}</td><td style={cell}>{p.supplierName}</td><td style={cell}>{p.poNumber}</td>
              <td style={cell}>{fmtDate(p.invoiceDate)}</td><td style={cell}>{fmtDate(p.dueDate)}</td><td style={{ ...cell, textAlign: 'right' }}>{rp(p.amount)}</td><td style={{ ...cell, textAlign: 'right' }}>{rp(p.outstanding)}</td>
              <td style={cell}>{p.daysOverdue > 0 ? `${p.daysOverdue} hari` : '-'}</td><td style={cell}>{p.inRun || '-'}</td>
            </tr>
          ))}
          {list.data.length === 0 && <tr><td colSpan={10} style={{ ...cell, textAlign: 'center', color: '#888' }}>Tidak ada utang terbuka.</td></tr>}
        </tbody>
      </table>
    </div>
  );
}

function Aging({ url, label, testid }) {
  const [asOf, setAsOf] = useState(todayISO());
  const [data, setData] = useState(null);
  const [open, setOpen] = useState({});
  const [msg, setMsg] = useState(null);
  const load = async () => { try { setData(await api.get(`${url}?asOf=${asOf}`)); } catch (e) { setMsg({ type: 'err', text: e.message }); } };
  return (
    <div>
      <Notice msg={msg} onClose={() => setMsg(null)} />
      <div style={{ display: 'flex', gap: '10px', alignItems: 'flex-end', marginBottom: '10px' }}>
        <label style={{ fontSize: '12px', color: '#555' }}>Per tanggal<br /><input type="date" value={asOf} onChange={(e) => setAsOf(e.target.value)} style={{ padding: '6px' }} data-testid={`${testid}-asof`} /></label>
        <button onClick={load} style={btn('#17a2b8')} data-testid={`${testid}-load`}>Tampilkan</button>
      </div>
      {data && (
        <table style={tableStyle} data-testid={`${testid}-table`}>
          <thead><tr><th style={headCell}>{label}</th>{BUCKETS.map(([, l]) => <th key={l} style={headCell}>{l}</th>)}<th style={headCell}>Total</th></tr></thead>
          <tbody>
            {data.rows.map((r) => (
              <React.Fragment key={r.partyId}>
                <tr onClick={() => setOpen({ ...open, [r.partyId]: !open[r.partyId] })} style={{ cursor: 'pointer' }} data-testid={`${testid}-row-${r.partyName}`}>
                  <td style={cell}>{open[r.partyId] ? '▾' : '▸'} <b>{r.partyName}</b></td>{BUCKETS.map(([k]) => <td key={k} style={{ ...cell, textAlign: 'right' }}>{r[k] ? fmtN(r[k]) : ''}</td>)}<td style={{ ...cell, textAlign: 'right' }}><b>{fmtN(r.total)}</b></td>
                </tr>
                {open[r.partyId] && r.items.map((it) => (
                  <tr key={it.invoiceId} style={{ background: '#fafafa', fontSize: '12px' }}><td style={{ ...cell, paddingLeft: '28px' }}>{it.invoiceNumber} · jatuh tempo {fmtDate(it.dueDate)}{it.daysOverdue > 0 ? ` · ${it.daysOverdue} hari` : ''}</td>{BUCKETS.map(([k]) => <td key={k} style={{ ...cell, textAlign: 'right' }}>{it.bucket === k ? fmtN(it.outstanding) : ''}</td>)}<td style={{ ...cell, textAlign: 'right' }}>{fmtN(it.outstanding)}</td></tr>
                ))}
              </React.Fragment>
            ))}
            <tr style={{ background: '#f6f6f6', fontWeight: 600 }}><td style={cell}>Total</td>{BUCKETS.map(([k]) => <td key={k} style={{ ...cell, textAlign: 'right' }}>{fmtN(data.totals[k])}</td>)}<td style={{ ...cell, textAlign: 'right' }} data-testid={`${testid}-grand`}>{fmtN(data.totals.total)}</td></tr>
          </tbody>
        </table>
      )}
    </div>
  );
}

function ApSchedule() {
  const [days, setDays] = useState(30);
  const [data, setData] = useState(null);
  const [msg, setMsg] = useState(null);
  const load = async () => { try { setData(await api.get(`/finance/ap/schedule?days=${days}`)); } catch (e) { setMsg({ type: 'err', text: e.message }); } };
  const T = ({ title, rows, total, color }) => (
    <div style={{ marginBottom: '14px' }}>
      <h4 style={{ margin: '6px 0', color }}>{title} — {rp(total)}</h4>
      <table style={tableStyle}>
        <thead><tr>{['Jatuh tempo', 'Invoice', 'Supplier', 'Sisa utang'].map((h) => <th key={h} style={headCell}>{h}</th>)}</tr></thead>
        <tbody>{rows.map((p) => <tr key={p.invoiceId}><td style={cell}>{fmtDate(p.dueDate)}</td><td style={cell}>{p.invoiceNumber}</td><td style={cell}>{p.supplierName}</td><td style={{ ...cell, textAlign: 'right' }}>{rp(p.outstanding)}</td></tr>)}
          {rows.length === 0 && <tr><td colSpan={4} style={{ ...cell, textAlign: 'center', color: '#888' }}>-</td></tr>}</tbody>
      </table>
    </div>
  );
  return (
    <div>
      <Notice msg={msg} onClose={() => setMsg(null)} />
      <div style={{ display: 'flex', gap: '10px', alignItems: 'flex-end', marginBottom: '10px' }}>
        <label style={{ fontSize: '12px', color: '#555' }}>Jatuh tempo dalam (hari)<br /><input type="number" min="1" max="180" value={days} onChange={(e) => setDays(e.target.value)} style={{ padding: '6px', width: '90px' }} data-testid="aps-days" /></label>
        <button onClick={load} style={btn('#17a2b8')} data-testid="aps-load">Tampilkan</button>
      </div>
      {data && <div data-testid="aps-result"><T title="Sudah melewati jatuh tempo" rows={data.overdue} total={data.overdueTotal} color="#a71d2a" /><T title={`Jatuh tempo s/d ${fmtDate(data.until)}`} rows={data.upcoming} total={data.upcomingTotal} color="#333" /></div>}
    </div>
  );
}

function ApRuns({ role }) {
  const runs = useData('/finance/ap/runs');
  const [msg, setMsg] = useState(null);
  const [form, setForm] = useState(null);
  const [detail, setDetail] = useState(null);
  const ok = (text) => setMsg({ type: 'ok', text });
  const err = (text) => setMsg({ type: 'err', text });
  const changed = async (doc, text) => { await runs.reload(); setDetail(doc ? await api.get(`/finance/ap/runs/${doc.id}`).catch(() => doc) : null); if (text) ok(text); };
  return (
    <div>
      <Notice msg={msg} onClose={() => setMsg(null)} />
      {runs.error && <Notice msg={{ type: 'err', text: runs.error }} onClose={() => {}} />}
      <button onClick={() => setForm({})} style={{ ...btn('#28a745'), marginBottom: '10px' }} data-testid="apr-new">+ Payment run baru</button>
      <table style={tableStyle}>
        <thead><tr>{['No.', 'Rencana bayar', 'Rekening', 'Metode', 'Invoice', 'Total', 'Dibuat oleh', 'Status', ''].map((h) => <th key={h} style={headCell}>{h}</th>)}</tr></thead>
        <tbody>
          {runs.data.map((r) => (
            <tr key={r.id} data-testid={`apr-row-${r.runNumber}`}><td style={cell}><b>{r.runNumber}</b></td><td style={cell}>{fmtDate(r.paymentDate)}</td><td style={cell}>{r.bankAccountName}</td><td style={cell}>{METHOD[r.method]}</td><td style={cell}>{r.itemCount}</td><td style={{ ...cell, textAlign: 'right' }}>{rp(r.total)}</td><td style={cell}>{r.createdByName}</td><td style={cell}><PStatus status={r.status} /></td>
              <td style={cell}><button onClick={async () => { try { setDetail(await api.get(`/finance/ap/runs/${r.id}`)); } catch (e) { err(e.message); } }} style={btn('#17a2b8')} data-testid={`apr-open-${r.runNumber}`}>Rincian</button></td></tr>
          ))}
          {runs.data.length === 0 && <tr><td colSpan={9} style={{ ...cell, textAlign: 'center', color: '#888' }}>Belum ada payment run.</td></tr>}
        </tbody>
      </table>
      {form && <ApRunForm run={form.run} onClose={() => setForm(null)} onError={err} onSaved={async (doc) => { setForm(null); await runs.reload(); setDetail(doc); ok(`Payment run ${doc.runNumber} tersimpan sebagai draft.`); }} />}
      {detail && <ApRunDetail run={detail} role={role} onClose={() => setDetail(null)} onChanged={changed} onError={err} onEdit={() => { setForm({ run: detail }); setDetail(null); }} />}
    </div>
  );
}

function ApRunForm({ run, onClose, onSaved, onError }) {
  const open = useData('/finance/ap/open');
  const banks = useData('/finance/bank-accounts');
  const [f, setF] = useState({ paymentDate: run?.paymentDate || todayISO(), bankAccountId: run?.bankAccountId || '', method: run?.method || 'transfer', notes: run?.notes || '' });
  const [sel, setSel] = useState(() => Object.fromEntries((run?.items || []).map((i) => [i.invoiceId, i.amount])));
  const [busy, setBusy] = useState(false);
  const rows = open.data.filter((p) => !p.inRun || (run?.items || []).some((i) => i.invoiceId === p.invoiceId));
  const total = Object.values(sel).reduce((a, v) => a + num(v), 0);
  const toggle = (p) => { const n = { ...sel }; if (n[p.invoiceId] !== undefined) delete n[p.invoiceId]; else n[p.invoiceId] = p.outstanding; setSel(n); };
  const save = async () => {
    setBusy(true);
    try {
      const body = { ...f, items: Object.entries(sel).map(([invoiceId, amount]) => ({ invoiceId, amount: num(amount) })) };
      onSaved(run ? await api.put(`/finance/ap/runs/${run.id}`, body) : await api.post('/finance/ap/runs', body));
    } catch (e) { onError(e.message); } finally { setBusy(false); }
  };
  return (
    <Modal title={run ? `Ubah ${run.runNumber}` : 'Payment run baru'} onClose={onClose} width={1000}>
      <Grid>
        <FormField label="Rencana tanggal bayar *" basis="20%"><input type="date" min={todayISO()} value={f.paymentDate} onChange={(e) => setF({ ...f, paymentDate: e.target.value })} style={inputStyle} data-testid="prf-date" /></FormField>
        <FormField label="Metode" basis="16%"><select value={f.method} onChange={(e) => setF({ ...f, method: e.target.value })} style={inputStyle} data-testid="prf-method">{Object.entries(METHOD).map(([k, v]) => <option key={k} value={k}>{v}</option>)}</select></FormField>
        <FormField label="Rekening / kas sumber dana *" basis="34%"><select value={f.bankAccountId} onChange={(e) => setF({ ...f, bankAccountId: e.target.value })} style={inputStyle} data-testid="prf-bank"><option value="">— pilih —</option>{banks.data.filter((b) => b.active !== false && (f.method === 'cash') === (b.type === 'cash')).map((b) => <option key={b.id} value={b.id}>{b.name} (saldo {rp(b.balance)})</option>)}</select></FormField>
        <FormField label="Catatan" basis="26%"><input value={f.notes} maxLength={500} onChange={(e) => setF({ ...f, notes: e.target.value })} style={inputStyle} /></FormField>
      </Grid>
      <table style={tableStyle}>
        <thead><tr>{['', 'Invoice', 'Supplier', 'Jatuh tempo', 'Sisa utang', 'Dibayar'].map((h) => <th key={h} style={headCell}>{h}</th>)}</tr></thead>
        <tbody>{rows.map((p) => (
          <tr key={p.invoiceId}>
            <td style={cell}><input type="checkbox" checked={sel[p.invoiceId] !== undefined} onChange={() => toggle(p)} data-testid={`prf-sel-${p.invoiceNumber}`} /></td>
            <td style={cell}>{p.invoiceNumber}</td><td style={cell}>{p.supplierName}</td><td style={cell}>{fmtDate(p.dueDate)}{p.daysOverdue > 0 ? ` (${p.daysOverdue} hr)` : ''}</td><td style={{ ...cell, textAlign: 'right' }}>{rp(p.outstanding)}</td>
            <td style={cell}>{sel[p.invoiceId] !== undefined && <input type="number" min="0" step="any" value={sel[p.invoiceId]} onChange={(e) => setSel({ ...sel, [p.invoiceId]: e.target.value })} style={{ ...inputStyle, width: '130px' }} data-testid={`prf-amt-${p.invoiceNumber}`} />}</td>
          </tr>
        ))}
          {rows.length === 0 && <tr><td colSpan={6} style={{ ...cell, textAlign: 'center', color: '#888' }}>Tidak ada invoice yang dapat dibayar.</td></tr>}</tbody>
      </table>
      <p style={{ margin: '8px 0' }}>Total pembayaran: <b data-testid="prf-total">{rp(total)}</b></p>
      <button disabled={busy || total <= 0} onClick={save} style={btn('#28a745')} data-testid="prf-save">{busy ? 'Menyimpan…' : 'Simpan draft'}</button>
    </Modal>
  );
}

function ApRunDetail({ run, role, onClose, onChanged, onError, onEdit }) {
  const [busy, setBusy] = useState(false);
  const canDecide = MGR.includes(role) && (run.createdBy !== myUid() || role === 'super_admin');
  const act = async (fn, text) => { setBusy(true); try { await onChanged(await fn(), text); } catch (e) { onError(e.message); } finally { setBusy(false); } };
  const post = (p, body, text) => act(() => api.post(`/finance/ap/runs/${run.id}${p}`, body), text);
  const askNote = (l) => { const n = window.prompt(l); return n && n.trim() ? n.trim() : null; };
  return (
    <Modal title={`${run.runNumber} — payment run`} onClose={onClose} width={900}>
      <Grid>
        <KV label="Status"><PStatus status={run.status} /></KV><KV label="Rencana bayar">{fmtDate(run.paymentDate)}</KV><KV label="Rekening">{run.bankAccountName}</KV>
        <KV label="Metode">{METHOD[run.method]}</KV><KV label="Total"><b>{rp(run.total)}</b></KV><KV label="Dibuat oleh">{run.createdByName}</KV>
      </Grid>
      {run.decisionNote && <p style={{ color: '#856404' }}><b>Catatan:</b> {run.decisionNote}</p>}
      {(run.executeErrors || []).length > 0 && <ul style={{ color: '#a71d2a', fontSize: '12px' }} data-testid="apr-errors">{run.executeErrors.map((e, i) => <li key={i}>{e}</li>)}</ul>}
      <table style={tableStyle}>
        <thead><tr>{['Invoice', 'Supplier', 'Jatuh tempo', 'Dibayar', 'Status', 'Jurnal'].map((h) => <th key={h} style={headCell}>{h}</th>)}</tr></thead>
        <tbody>{(run.items || []).map((i) => <tr key={i.invoiceId}><td style={cell}>{i.invoiceNumber}</td><td style={cell}>{i.supplierName}</td><td style={cell}>{fmtDate(i.dueDate)}</td><td style={{ ...cell, textAlign: 'right' }}>{rp(i.amount)}</td><td style={cell}>{i.executed ? `Dibayar ${fmtDate(i.paidDate)}` : 'Belum'}</td><td style={cell}>{i.journalNumber || '-'}</td></tr>)}</tbody>
      </table>
      <div style={{ margin: '12px 0' }}>
        {['draft', 'revision'].includes(run.status) && <button disabled={busy} onClick={onEdit} style={btn('#007bff')}>Ubah</button>}
        {['draft', 'revision'].includes(run.status) && <button disabled={busy} onClick={() => post('/submit', {}, 'Diajukan untuk approval.')} style={btn('#28a745')} data-testid="apr-submit">Ajukan approval</button>}
        {run.status === 'pending_approval' && canDecide && (
          <>
            <button disabled={busy} onClick={() => post('/approve', { note: window.prompt('Catatan (opsional):') || '' }, 'Payment run disetujui.')} style={btn('#28a745')} data-testid="apr-approve">Setujui</button>
            <button disabled={busy} onClick={() => { const n = askNote('Alasan penolakan (wajib):'); if (n) post('/reject', { note: n }, 'Ditolak.'); }} style={btn('#dc3545')}>Tolak</button>
            <button disabled={busy} onClick={() => { const n = askNote('Bagian yang perlu direvisi (wajib):'); if (n) post('/revise', { note: n }, 'Dikembalikan untuk revisi.'); }} style={btn('#ffc107', '#333')}>Minta revisi</button>
          </>
        )}
        {run.status === 'pending_approval' && !canDecide && <span style={{ color: '#856404', fontSize: '13px' }}>Menunggu persetujuan Manager/Admin.</span>}
        {run.status === 'approved' && <button disabled={busy} onClick={() => { if (window.confirm('Eksekusi pembayaran sekarang?')) post('/execute', {}, 'Pembayaran dieksekusi.'); }} style={btn('#17a2b8')} data-testid="apr-execute">Eksekusi pembayaran</button>}
        {['draft', 'revision', 'pending_approval', 'approved'].includes(run.status) && <button disabled={busy} onClick={() => { const n = askNote('Alasan pembatalan (wajib):'); if (n) post('/cancel', { note: n }, 'Dibatalkan.'); }} style={btn('#6c757d')}>Batalkan</button>}
        {['draft', 'revision', 'rejected', 'cancelled'].includes(run.status) && <button disabled={busy} onClick={async () => { if (window.confirm('Hapus payment run?')) { setBusy(true); try { await api.del(`/finance/ap/runs/${run.id}`); await onChanged(null, 'Dihapus.'); } catch (e) { onError(e.message); } finally { setBusy(false); } } }} style={btn('#dc3545')}>Hapus</button>}
      </div>
      <HistoryTable history={run.history} />
    </Modal>
  );
}

/* --------------------------------- AR --------------------------------- */
function ArInvoices({ role }) {
  const list = useData('/finance/ar/invoices');
  const [msg, setMsg] = useState(null);
  const [form, setForm] = useState(null);
  const [detail, setDetail] = useState(null);
  const ok = (text) => setMsg({ type: 'ok', text });
  const err = (text) => setMsg({ type: 'err', text });
  const changed = async (doc, text) => { await list.reload(); setDetail(doc ? await api.get(`/finance/ar/invoices/${doc.id}`).catch(() => doc) : null); if (text) ok(text); };
  return (
    <div>
      <Notice msg={msg} onClose={() => setMsg(null)} />
      {list.error && <Notice msg={{ type: 'err', text: list.error }} onClose={() => {}} />}
      <button onClick={() => setForm({})} style={{ ...btn('#28a745'), marginBottom: '10px' }} data-testid="ari-new">+ Invoice dari Sales Order</button>
      <table style={tableStyle}>
        <thead><tr>{['No. invoice', 'SO', 'Pelanggan', 'Tgl', 'Jatuh tempo', 'Total', 'Sisa piutang', 'Status', ''].map((h) => <th key={h} style={headCell}>{h}</th>)}</tr></thead>
        <tbody>
          {list.data.map((i) => (
            <tr key={i.id} style={{ background: i.daysOverdue > 0 ? '#fff7f0' : undefined }} data-testid={`ari-row-${i.invoiceNumber}`}>
              <td style={cell}><b>{i.invoiceNumber}</b></td><td style={cell}>{i.soNumber}</td><td style={cell}>{i.customerName}</td><td style={cell}>{fmtDate(i.invoiceDate)}</td><td style={cell}>{fmtDate(i.dueDate)}{i.daysOverdue > 0 ? ` (${i.daysOverdue} hr)` : ''}</td>
              <td style={{ ...cell, textAlign: 'right' }}>{rp(i.total)}</td><td style={{ ...cell, textAlign: 'right' }}>{rp(i.outstanding)}</td><td style={cell}><PStatus status={i.status} /></td>
              <td style={cell}><button onClick={() => setDetail(i)} style={btn('#17a2b8')} data-testid={`ari-open-${i.invoiceNumber}`}>Rincian</button></td>
            </tr>
          ))}
          {list.data.length === 0 && <tr><td colSpan={9} style={{ ...cell, textAlign: 'center', color: '#888' }}>Belum ada invoice pelanggan.</td></tr>}
        </tbody>
      </table>
      {form && <ArForm inv={form.inv} onClose={() => setForm(null)} onError={err} onSaved={async (doc) => { setForm(null); await list.reload(); setDetail(doc); ok(`Invoice ${doc.invoiceNumber} tersimpan sebagai draft.`); }} />}
      {detail && <ArDetail inv={detail} role={role} onClose={() => setDetail(null)} onChanged={changed} onError={err} onEdit={() => { setForm({ inv: detail }); setDetail(null); }} />}
    </div>
  );
}

function ArForm({ inv, onClose, onSaved, onError }) {
  const orders = useData('/finance/ar/billable-orders');
  const [f, setF] = useState({ soId: inv?.soId || '', invoiceDate: inv?.invoiceDate || todayISO(), termDays: inv?.termDays ?? 30, dueDate: inv?.dueDate || '', notes: inv?.notes || '', reference: inv?.reference || '' });
  const [qty, setQty] = useState(() => Object.fromEntries((inv?.items || []).map((i) => [i.soLine, i.qty])));
  const [busy, setBusy] = useState(false);
  const order = orders.data.find((o) => o.soId === f.soId);
  // saat mengubah draft, baris yang sudah ada pada invoice ini tetap tampil
  const lines = order ? order.lines : (inv?.items || []).map((i) => ({ soLine: i.soLine, name: i.name, remaining: i.qty, price: i.price }));
  const subtotal = lines.reduce((a, l) => a + num(qty[l.soLine]) * l.price, 0);
  const taxPct = order ? order.taxPercent : inv?.taxPercent || 0;
  const pick = (soId) => { const o = orders.data.find((x) => x.soId === soId); setF({ ...f, soId }); setQty(o ? Object.fromEntries(o.lines.map((l) => [l.soLine, l.remaining])) : {}); };
  const save = async () => {
    setBusy(true);
    try {
      const body = { soId: f.soId, invoiceDate: f.invoiceDate, termDays: num(f.termDays), dueDate: f.dueDate, notes: f.notes, reference: f.reference, items: lines.filter((l) => num(qty[l.soLine]) > 0).map((l) => ({ soLine: l.soLine, qty: num(qty[l.soLine]) })) };
      onSaved(inv ? await api.put(`/finance/ar/invoices/${inv.id}`, body) : await api.post('/finance/ar/invoices', body));
    } catch (e) { onError(e.message); } finally { setBusy(false); }
  };
  return (
    <Modal title={inv ? `Ubah ${inv.invoiceNumber}` : 'Invoice pelanggan baru'} onClose={onClose} width={900}>
      <Grid>
        <FormField label="Sales Order *" basis="40%"><select value={f.soId} disabled={!!inv} onChange={(e) => pick(e.target.value)} style={inputStyle} data-testid="arf-so"><option value="">— pilih SO yang belum ditagih —</option>{orders.data.map((o) => <option key={o.soId} value={o.soId}>{o.soNumber} — {o.customerName}</option>)}</select></FormField>
        <FormField label="Tanggal invoice *" basis="16%"><input type="date" value={f.invoiceDate} onChange={(e) => setF({ ...f, invoiceDate: e.target.value })} style={inputStyle} data-testid="arf-date" /></FormField>
        <FormField label="Termin (hari)" basis="12%"><input type="number" min="0" value={f.termDays} onChange={(e) => setF({ ...f, termDays: e.target.value, dueDate: '' })} style={inputStyle} data-testid="arf-term" /></FormField>
        <FormField label="Jatuh tempo (opsional)" basis="18%"><input type="date" value={f.dueDate} onChange={(e) => setF({ ...f, dueDate: e.target.value })} style={inputStyle} /></FormField>
        <FormField label="Referensi pelanggan (mis. no. PO)" basis="40%"><input value={f.reference} maxLength={100} onChange={(e) => setF({ ...f, reference: e.target.value })} style={inputStyle} /></FormField>
        <FormField label="Catatan" basis="52%"><input value={f.notes} maxLength={500} onChange={(e) => setF({ ...f, notes: e.target.value })} style={inputStyle} /></FormField>
      </Grid>
      <table style={tableStyle}>
        <thead><tr>{['Barang', 'Sisa belum ditagih', 'Qty ditagih', 'Harga', 'Jumlah'].map((h) => <th key={h} style={headCell}>{h}</th>)}</tr></thead>
        <tbody>{lines.map((l) => <tr key={l.soLine}><td style={cell}>{l.name}</td><td style={cell}>{l.remaining}</td><td style={cell}><input type="number" min="0" max={l.remaining} value={qty[l.soLine] ?? ''} onChange={(e) => setQty({ ...qty, [l.soLine]: e.target.value })} style={{ ...inputStyle, width: '90px' }} data-testid={`arf-qty-${l.soLine}`} /></td><td style={{ ...cell, textAlign: 'right' }}>{rp(l.price)}</td><td style={{ ...cell, textAlign: 'right' }}>{rp(num(qty[l.soLine]) * l.price)}</td></tr>)}
          {lines.length === 0 && <tr><td colSpan={5} style={{ ...cell, textAlign: 'center', color: '#888' }}>Pilih Sales Order.</td></tr>}</tbody>
      </table>
      <p style={{ margin: '8px 0' }}>Subtotal {rp(subtotal)} · PPN {taxPct}% {rp(subtotal * taxPct / 100)} · <b data-testid="arf-total">Total {rp(subtotal * (1 + taxPct / 100))}</b></p>
      <button disabled={busy || !f.soId} onClick={save} style={btn('#28a745')} data-testid="arf-save">{busy ? 'Menyimpan…' : 'Simpan draft'}</button>
    </Modal>
  );
}

function ArDetail({ inv, role, onClose, onChanged, onError, onEdit }) {
  const banks = useData('/finance/bank-accounts');
  const [busy, setBusy] = useState(false);
  const [rc, setRc] = useState(null);
  const [rm, setRm] = useState({ channel: 'whatsapp', note: '' });
  const [showRem, setShowRem] = useState(false);
  const act = async (fn, text) => { setBusy(true); try { await onChanged(await fn(), text); setRc(null); setShowRem(false); } catch (e) { onError(e.message); } finally { setBusy(false); } };
  const post = (p, body, text) => act(() => api.post(`/finance/ar/invoices/${inv.id}${p}`, body), text);
  const running = ['issued', 'partial'].includes(inv.status);
  const overdue = running && inv.daysOverdue > 0;
  const startReceipt = () => setRc({ amount: inv.outstanding, date: todayISO(), method: 'transfer', bankAccountId: '', reference: '', note: '' });
  return (
    <Modal title={`${inv.invoiceNumber} — ${inv.customerName}`} onClose={onClose} width={950}>
      <Grid>
        <KV label="Status"><PStatus status={inv.status} /></KV><KV label="Sales Order">{inv.soNumber}</KV><KV label="Tanggal / jatuh tempo">{fmtDate(inv.invoiceDate)} / {fmtDate(inv.dueDate)}</KV>
        <KV label="Total"><b>{rp(inv.total)}</b></KV><KV label="Sisa piutang"><b data-testid="ard-outstanding">{rp(inv.outstanding)}</b></KV><KV label="Jurnal">{inv.journalNumber || '-'}</KV>
      </Grid>
      {overdue && <p style={{ color: '#a71d2a' }}>⚠ Terlambat {inv.daysOverdue} hari.</p>}
      <table style={tableStyle}>
        <thead><tr>{['Barang', 'Qty', 'Harga', 'Jumlah'].map((h) => <th key={h} style={headCell}>{h}</th>)}</tr></thead>
        <tbody>{(inv.items || []).map((i) => <tr key={i.soLine}><td style={cell}>{i.name}</td><td style={cell}>{i.qty}</td><td style={{ ...cell, textAlign: 'right' }}>{rp(i.price)}</td><td style={{ ...cell, textAlign: 'right' }}>{rp(i.amount)}</td></tr>)}
          <tr><td colSpan={3} style={{ ...cell, textAlign: 'right' }}>Subtotal</td><td style={{ ...cell, textAlign: 'right' }}>{rp(inv.subtotal)}</td></tr>
          <tr><td colSpan={3} style={{ ...cell, textAlign: 'right' }}>PPN {inv.taxPercent}%</td><td style={{ ...cell, textAlign: 'right' }}>{rp(inv.taxAmount)}</td></tr>
          <tr style={{ fontWeight: 600 }}><td colSpan={3} style={{ ...cell, textAlign: 'right' }}>Total</td><td style={{ ...cell, textAlign: 'right' }}>{rp(inv.total)}</td></tr></tbody>
      </table>
      {(inv.receipts || []).length > 0 && (<><h4 style={{ margin: '10px 0 4px' }}>Penerimaan</h4>
        <table style={tableStyle}><thead><tr>{['Tanggal', 'Metode', 'Diterima', 'Dialokasikan', 'Kelebihan', 'Referensi'].map((h) => <th key={h} style={headCell}>{h}</th>)}</tr></thead>
          <tbody>{inv.receipts.map((r, i) => <tr key={i}><td style={cell}>{fmtDate(r.date)}</td><td style={cell}>{METHOD[r.method]}</td><td style={cell}>{rp(r.amount)}</td><td style={cell}>{rp(r.applied)}</td><td style={cell}>{r.excess > 0 ? rp(r.excess) : '-'}</td><td style={cell}>{r.reference || '-'}</td></tr>)}</tbody></table></>)}
      {(inv.writeOffs || []).length > 0 && <p style={{ fontSize: '13px' }}>Write-off: {inv.writeOffs.map((w) => `${rp(w.amount)} (${w.reason})`).join('; ')}</p>}
      {(inv.reminders || []).length > 0 && <p style={{ fontSize: '13px' }}>Pengingat: {inv.reminders.map((r) => `#${r.level} ${fmtDate(r.date)} via ${r.channel}`).join(' · ')}</p>}

      {rc && (
        <div style={{ background: '#f1fbf3', padding: '12px', borderRadius: '6px', margin: '10px 0' }} data-testid="ard-receipt-box">
          <b>Catat penerimaan pembayaran</b>
          <Grid>
            <FormField label="Nominal diterima *" basis="20%"><input type="number" min="0" step="any" value={rc.amount} onChange={(e) => setRc({ ...rc, amount: e.target.value })} style={inputStyle} data-testid="rc-amount" /></FormField>
            <FormField label="Tanggal *" basis="16%"><input type="date" max={todayISO()} value={rc.date} onChange={(e) => setRc({ ...rc, date: e.target.value })} style={inputStyle} data-testid="rc-date" /></FormField>
            <FormField label="Metode" basis="14%"><select value={rc.method} onChange={(e) => setRc({ ...rc, method: e.target.value, bankAccountId: '' })} style={inputStyle} data-testid="rc-method">{Object.entries(METHOD).map(([k, v]) => <option key={k} value={k}>{v}</option>)}</select></FormField>
            <FormField label="Rekening / kas penerima *" basis="28%"><select value={rc.bankAccountId} onChange={(e) => setRc({ ...rc, bankAccountId: e.target.value })} style={inputStyle} data-testid="rc-bank"><option value="">— pilih —</option>{banks.data.filter((b) => b.active !== false && (rc.method === 'cash') === (b.type === 'cash')).map((b) => <option key={b.id} value={b.id}>{b.name}</option>)}</select></FormField>
            <FormField label="Referensi" basis="20%"><input value={rc.reference} maxLength={100} onChange={(e) => setRc({ ...rc, reference: e.target.value })} style={inputStyle} /></FormField>
          </Grid>
          {num(rc.amount) > inv.outstanding && <p style={{ color: '#856404', fontSize: '13px' }}>Kelebihan {rp(num(rc.amount) - inv.outstanding)} dicatat sebagai uang muka/kelebihan bayar pelanggan.</p>}
          <button disabled={busy || !rc.bankAccountId} onClick={() => post('/receipts', { ...rc, amount: num(rc.amount) }, 'Penerimaan dicatat.')} style={btn('#28a745')} data-testid="rc-save">Simpan penerimaan</button>
        </div>
      )}
      {showRem && (
        <div style={{ background: '#fffaf0', padding: '12px', borderRadius: '6px', margin: '10px 0' }} data-testid="ard-reminder-box">
          <b>Catat pengingat penagihan (tingkat {Math.min((inv.reminders || []).length + 1, 3)})</b>
          <div style={{ display: 'flex', gap: '8px', margin: '6px 0' }}>
            <select value={rm.channel} onChange={(e) => setRm({ ...rm, channel: e.target.value })} style={{ padding: '6px' }} data-testid="rm-channel">{['email', 'phone', 'whatsapp', 'letter', 'visit'].map((c) => <option key={c} value={c}>{c}</option>)}</select>
            <input placeholder="Catatan" value={rm.note} maxLength={300} onChange={(e) => setRm({ ...rm, note: e.target.value })} style={{ ...inputStyle, width: '320px' }} />
            <button disabled={busy} onClick={() => post('/reminder', rm, 'Pengingat dicatat.')} style={btn('#fd7e14')} data-testid="rm-save">Catat</button>
          </div>
        </div>
      )}
      <div style={{ margin: '12px 0' }}>
        {inv.status === 'draft' && <button disabled={busy} onClick={onEdit} style={btn('#007bff')}>Ubah</button>}
        {inv.status === 'draft' && <button disabled={busy} onClick={() => post('/issue', {}, 'Invoice diterbitkan dan jurnal diposting.')} style={btn('#28a745')} data-testid="ard-issue">Terbitkan</button>}
        {running && <button disabled={busy} onClick={startReceipt} style={btn('#17a2b8')} data-testid="ard-receipt">Catat penerimaan</button>}
        {overdue && <button disabled={busy} onClick={() => setShowRem(!showRem)} style={btn('#fd7e14')} data-testid="ard-remind">Pengingat</button>}
        {running && MGR.includes(role) && <button disabled={busy} onClick={() => { const a = window.prompt('Nominal write-off:'); if (!a) return; const rs = window.prompt('Alasan (wajib):'); if (rs && rs.trim()) post('/writeoff', { amount: num(a), reason: rs.trim() }, 'Write-off dicatat.'); }} style={btn('#6f42c1')} data-testid="ard-writeoff">Write-off</button>}
        {inv.status === 'issued' && MGR.includes(role) && <button disabled={busy} onClick={() => { const n = window.prompt('Alasan pembatalan (wajib):'); if (n && n.trim()) post('/void', { note: n.trim() }, 'Invoice dibatalkan.'); }} style={btn('#dc3545')} data-testid="ard-void">Batalkan</button>}
        {['draft', 'cancelled'].includes(inv.status) && <button disabled={busy} onClick={async () => { if (window.confirm('Hapus invoice?')) { setBusy(true); try { await api.del(`/finance/ar/invoices/${inv.id}`); await onChanged(null, 'Invoice dihapus.'); } catch (e) { onError(e.message); } finally { setBusy(false); } } }} style={btn('#6c757d')}>Hapus</button>}
      </div>
      <HistoryTable history={inv.history} />
    </Modal>
  );
}

function ArReminders() {
  const list = useData('/finance/ar/reminders');
  return (
    <div>
      <p style={{ fontSize: '13px', color: '#666' }}>Invoice jatuh tempo yang belum diingatkan dalam jeda waktu pengaturan. Buka invoice di tab AR: Invoice → <i>Pengingat</i> untuk mencatat penagihan.</p>
      <table style={tableStyle}>
        <thead><tr>{['Invoice', 'Pelanggan', 'Jatuh tempo', 'Terlambat', 'Sisa piutang', 'Pengingat sebelumnya', 'Berikutnya'].map((h) => <th key={h} style={headCell}>{h}</th>)}</tr></thead>
        <tbody>
          {list.data.map((i) => <tr key={i.invoiceId} data-testid={`arr-row-${i.invoiceNumber}`}><td style={cell}>{i.invoiceNumber}</td><td style={cell}>{i.customerName}</td><td style={cell}>{fmtDate(i.dueDate)}</td><td style={cell}>{i.daysOverdue} hari</td><td style={{ ...cell, textAlign: 'right' }}>{rp(i.outstanding)}</td><td style={cell}>{i.reminders}× {i.lastReminderDate ? `(terakhir ${fmtDate(i.lastReminderDate)})` : ''}</td><td style={cell}>Tingkat {i.nextLevel}</td></tr>)}
          {list.data.length === 0 && <tr><td colSpan={7} style={{ ...cell, textAlign: 'center', color: '#888' }}>Tidak ada invoice yang perlu diingatkan.</td></tr>}
        </tbody>
      </table>
    </div>
  );
}
