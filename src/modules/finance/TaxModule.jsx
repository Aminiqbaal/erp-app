import React, { useState } from 'react';
import { api } from '../../api';
import { TabBar } from '../../components/hrShared';
import {
  useData, PStatus, Notice, Modal, KV, Grid, FormField, HistoryTable, btn, inputStyle, fmtDate, cell, headCell, tableStyle, todayISO, normRole,
} from '../procurement/procShared';
import { num, rp, fmtN, MGR, ADMIN, useAccounts, AccountSelect } from './finShared';

const KIND = { output: 'PPN Keluaran', input: 'PPN Masukan', withholding: 'PPh dipotong' };
const CODE_KIND = { vat_output: 'PPN Keluaran', vat_input: 'PPN Masukan', withholding: 'PPh dipotong', other: 'Lainnya' };
const curPeriod = () => todayISO().slice(0, 7);

export default function TaxModule({ role }) {
  const [tab, setTab] = useState('entries');
  const r = normRole(role);
  return (
    <div>
      <h2 style={{ marginTop: 0 }}>🧮 Tax Management</h2>
      <p style={{ color: '#666' }}>
        Konfigurasi kode &amp; tarif pajak, buku pajak (komponen pajak tiap transaksi), rekonsiliasi terhadap GL, ringkasan SPT Masa PPN dan ekspor data, serta pencatatan pembayaran &amp; pelaporan.
        <i> Tarif/format bawaan hanya contoh — sesuaikan dengan ketentuan perpajakan yang berlaku.</i>
      </p>
      <TabBar tabs={[['entries', 'Buku pajak'], ['codes', 'Kode pajak'], ['recon', 'Rekonsiliasi'], ['report', 'Laporan PPN & ekspor'], ['filings', 'Pembayaran & pelaporan']]} value={tab} onChange={setTab} />
      {tab === 'entries' && <Entries role={r} />}
      {tab === 'codes' && <Codes role={r} />}
      {tab === 'recon' && <Recon />}
      {tab === 'report' && <Report />}
      {tab === 'filings' && <Filings role={r} />}
    </div>
  );
}

/* ------------------------------ Buku pajak ------------------------------ */
function Entries({ role }) {
  const list = useData('/finance/tax/entries');
  const codes = useData('/finance/tax/codes');
  const coa = useAccounts();
  const [period, setPeriod] = useState('');
  const [kind, setKind] = useState('');
  const [msg, setMsg] = useState(null);
  const [form, setForm] = useState(false);
  const [edit, setEdit] = useState(null);
  const ok = (text) => setMsg({ type: 'ok', text });
  const err = (e) => setMsg({ type: 'err', text: e.message || e });
  const shown = list.data.filter((e) => (!period || e.period === period) && (!kind || e.kind === kind));
  const sync = async () => {
    const from = `${(period || curPeriod())}-01`;
    const to = todayISO();
    try { const r = await api.post('/finance/tax/sync', { from: period ? from : `${todayISO().slice(0, 4)}-01-01`, to }); ok(`${r.created} entri pajak baru ditarik dari invoice.`); await list.reload(); } catch (e) { err(e); }
  };
  const totals = shown.filter((e) => e.status !== 'voided').reduce((a, e) => ({ ...a, [e.kind]: (a[e.kind] || 0) + e.amount }), {});
  return (
    <div>
      <Notice msg={msg} onClose={() => setMsg(null)} />
      {list.error && <Notice msg={{ type: 'err', text: list.error }} onClose={() => {}} />}
      <div style={{ display: 'flex', gap: '8px', marginBottom: '10px', flexWrap: 'wrap', alignItems: 'center' }}>
        <button onClick={() => setForm(true)} style={btn('#28a745')} data-testid="te-new">+ Catat manual</button>
        <button onClick={sync} style={btn('#6f42c1')} data-testid="te-sync">Tarik data pajak dari invoice</button>
        <input type="month" value={period} onChange={(e) => setPeriod(e.target.value)} style={{ padding: '6px' }} data-testid="te-period" />
        <select value={kind} onChange={(e) => setKind(e.target.value)} style={{ padding: '6px' }} data-testid="te-kind"><option value="">Semua jenis</option>{Object.entries(KIND).map(([k, v]) => <option key={k} value={k}>{v}</option>)}</select>
      </div>
      <p style={{ margin: '4px 0' }}>{Object.entries(KIND).map(([k, v]) => `${v}: ${rp(totals[k] || 0)}`).join(' · ')}</p>
      <table style={tableStyle}>
        <thead><tr>{['Tanggal', 'Jenis', 'Dokumen', 'Pihak', 'NPWP', 'No. faktur pajak', 'DPP', 'Tarif', 'Pajak', 'Kode', 'Status', ''].map((h) => <th key={h} style={headCell}>{h}</th>)}</tr></thead>
        <tbody>
          {shown.map((e) => (
            <tr key={e.id} style={{ opacity: e.status === 'voided' ? 0.5 : 1, background: e.codeMatched === false ? '#fff7f0' : undefined }} data-testid={`te-row-${e.docNumber}`}>
              <td style={cell}>{fmtDate(e.date)}</td><td style={cell}>{KIND[e.kind]}</td><td style={cell}>{e.docNumber}</td><td style={cell}>{e.partnerName}</td><td style={cell}>{e.partnerNpwp || <span style={{ color: '#a71d2a' }}>kosong</span>}</td>
              <td style={cell}>{e.taxInvoiceNumber || '-'}</td><td style={{ ...cell, textAlign: 'right' }}>{fmtN(e.base)}</td><td style={cell}>{e.rate}%</td><td style={{ ...cell, textAlign: 'right' }}>{fmtN(e.amount)}</td>
              <td style={cell}>{e.taxCode || '-'}</td><td style={cell}>{e.status === 'recorded' ? (e.filingNumber ? `Dilaporkan ${e.filingNumber}` : e.reviewed ? 'Diperiksa' : 'Tercatat') : <PStatus status="cancelled" />}</td>
              <td style={cell}>
                {e.status === 'recorded' && !e.filingId && <button onClick={() => setEdit(e)} style={btn('#17a2b8')} data-testid={`te-edit-${e.docNumber}`}>Lengkapi</button>}
                {e.status === 'recorded' && !e.reviewed && <button onClick={async () => { try { await api.post(`/finance/tax/entries/${e.id}/review`, {}); await list.reload(); } catch (x) { err(x); } }} style={btn('#28a745')} data-testid={`te-review-${e.docNumber}`}>Tandai diperiksa</button>}
                {e.status === 'recorded' && e.source === 'manual' && !e.filingId && MGR.includes(role) && <button onClick={async () => { const n = window.prompt('Alasan pembatalan (wajib):'); if (n && n.trim()) { try { await api.post(`/finance/tax/entries/${e.id}/void`, { note: n.trim() }); await list.reload(); } catch (x) { err(x); } } }} style={btn('#6c757d')}>Batalkan</button>}
              </td>
            </tr>
          ))}
          {shown.length === 0 && <tr><td colSpan={12} style={{ ...cell, textAlign: 'center', color: '#888' }}>Belum ada entri pajak. Gunakan “Tarik data pajak dari invoice” atau catat manual.</td></tr>}
        </tbody>
      </table>
      {form && <ManualForm codes={codes.data.filter((c) => c.active !== false)} accounts={coa.active} onClose={() => setForm(false)} onError={err} onSaved={async () => { setForm(false); await list.reload(); ok('Entri pajak dicatat.'); }} />}
      {edit && <EditForm e={edit} onClose={() => setEdit(null)} onError={err} onSaved={async () => { setEdit(null); await list.reload(); ok('Data entri dilengkapi.'); }} />}
    </div>
  );
}

function ManualForm({ codes, accounts, onClose, onSaved, onError }) {
  const [f, setF] = useState({ kind: 'withholding', date: todayISO(), partnerName: '', partnerNpwp: '', docNumber: '', taxInvoiceNumber: '', base: '', taxCode: '', amount: '', counterAccount: '', notes: '' });
  const [busy, setBusy] = useState(false);
  const want = { output: 'vat_output', input: 'vat_input', withholding: 'withholding' }[f.kind];
  const list = codes.filter((c) => c.kind === want);
  const code = list.find((c) => c.code === f.taxCode);
  const calc = code ? Math.round(num(f.base) * code.ratePct) / 100 : 0;
  const save = async () => { setBusy(true); try { await api.post('/finance/tax/entries', { ...f, base: num(f.base), amount: num(f.amount) }); await onSaved(); } catch (e) { onError(e); } finally { setBusy(false); } };
  return (
    <Modal title="Catat entri pajak manual" onClose={onClose} width={900}>
      <Grid>
        <FormField label="Jenis *" basis="18%"><select value={f.kind} onChange={(e) => setF({ ...f, kind: e.target.value, taxCode: '' })} style={inputStyle} data-testid="tm-kind">{Object.entries(KIND).map(([k, v]) => <option key={k} value={k}>{v}</option>)}</select></FormField>
        <FormField label="Tanggal *" basis="14%"><input type="date" max={todayISO()} value={f.date} onChange={(e) => setF({ ...f, date: e.target.value })} style={inputStyle} data-testid="tm-date" /></FormField>
        <FormField label="Kode pajak *" basis="28%"><select value={f.taxCode} onChange={(e) => setF({ ...f, taxCode: e.target.value })} style={inputStyle} data-testid="tm-code"><option value="">— pilih —</option>{list.map((c) => <option key={c.code} value={c.code}>{c.code} ({c.ratePct}%)</option>)}</select></FormField>
        <FormField label="No. dokumen *" basis="20%"><input value={f.docNumber} maxLength={60} onChange={(e) => setF({ ...f, docNumber: e.target.value })} style={inputStyle} data-testid="tm-doc" /></FormField>
        <FormField label="Nama pihak *" basis="30%"><input value={f.partnerName} maxLength={100} onChange={(e) => setF({ ...f, partnerName: e.target.value })} style={inputStyle} data-testid="tm-partner" /></FormField>
        <FormField label="NPWP (15/16 digit)" basis="22%"><input value={f.partnerNpwp} onChange={(e) => setF({ ...f, partnerNpwp: e.target.value })} style={inputStyle} data-testid="tm-npwp" /></FormField>
        <FormField label="No. faktur pajak / bukti potong" basis="26%"><input value={f.taxInvoiceNumber} maxLength={40} onChange={(e) => setF({ ...f, taxInvoiceNumber: e.target.value })} style={inputStyle} /></FormField>
        <FormField label="DPP *" basis="16%"><input type="number" min="0" step="any" value={f.base} onChange={(e) => setF({ ...f, base: e.target.value })} style={inputStyle} data-testid="tm-base" /></FormField>
        <FormField label={`Pajak (hitung: ${fmtN(calc)})`} basis="20%"><input type="number" min="0" step="any" value={f.amount} placeholder={String(calc)} onChange={(e) => setF({ ...f, amount: e.target.value })} style={inputStyle} data-testid="tm-amount" /></FormField>
        <FormField label="Akun lawan untuk jurnal (opsional)" basis="40%"><AccountSelect value={f.counterAccount} onChange={(v) => setF({ ...f, counterAccount: v })} accounts={accounts} testid="tm-counter" style={{ width: '100%' }} /></FormField>
        <FormField label="Catatan" basis="50%"><input value={f.notes} maxLength={300} onChange={(e) => setF({ ...f, notes: e.target.value })} style={inputStyle} /></FormField>
      </Grid>
      <p style={{ fontSize: '12px', color: '#777' }}>Bila akun lawan diisi, jurnal dibuat otomatis (PPh/PPN keluaran: Dr akun lawan, Cr akun pajak; PPN masukan: Dr akun pajak, Cr akun lawan). Kosongkan bila transaksinya sudah dijurnal di tempat lain.</p>
      <button disabled={busy} onClick={save} style={btn('#28a745')} data-testid="tm-save">{busy ? 'Menyimpan…' : 'Simpan'}</button>
    </Modal>
  );
}

function EditForm({ e, onClose, onSaved, onError }) {
  const [f, setF] = useState({ taxInvoiceNumber: e.taxInvoiceNumber || '', partnerNpwp: e.partnerNpwp || '', partnerName: e.partnerName || '', notes: e.notes || '' });
  const [busy, setBusy] = useState(false);
  const save = async () => { setBusy(true); try { await api.put(`/finance/tax/entries/${e.id}`, f); await onSaved(); } catch (x) { onError(x); } finally { setBusy(false); } };
  return (
    <Modal title={`Lengkapi data pajak — ${e.docNumber}`} onClose={onClose} width={640}>
      <Grid>
        <FormField label="Nama pihak" basis="48%"><input value={f.partnerName} maxLength={100} onChange={(x) => setF({ ...f, partnerName: x.target.value })} style={inputStyle} data-testid="ef-name" /></FormField>
        <FormField label="NPWP (15/16 digit)" basis="48%"><input value={f.partnerNpwp} onChange={(x) => setF({ ...f, partnerNpwp: x.target.value })} style={inputStyle} data-testid="ef-npwp" /></FormField>
        <FormField label="No. faktur pajak" basis="48%"><input value={f.taxInvoiceNumber} maxLength={40} onChange={(x) => setF({ ...f, taxInvoiceNumber: x.target.value })} style={inputStyle} data-testid="ef-faktur" /></FormField>
        <FormField label="Catatan" basis="48%"><input value={f.notes} maxLength={300} onChange={(x) => setF({ ...f, notes: x.target.value })} style={inputStyle} /></FormField>
      </Grid>
      <button disabled={busy} onClick={save} style={btn('#28a745')} data-testid="ef-save">Simpan</button>
    </Modal>
  );
}

/* -------------------------------- Kode pajak -------------------------------- */
function Codes({ role }) {
  const list = useData('/finance/tax/codes');
  const coa = useAccounts();
  const [form, setForm] = useState(null);
  const [msg, setMsg] = useState(null);
  const isAdmin = ADMIN.includes(role);
  const err = (e) => setMsg({ type: 'err', text: e.message || e });
  return (
    <div>
      <Notice msg={msg} onClose={() => setMsg(null)} />
      {isAdmin && <div style={{ marginBottom: '10px' }}>
        <button onClick={() => setForm({})} style={btn('#28a745')} data-testid="tc-new">+ Kode pajak</button>
        {list.data.length === 0 && <button onClick={async () => { try { const r = await api.post('/finance/tax/codes/seed', {}); setMsg({ type: 'ok', text: `${r.created} kode contoh dibuat.` }); await list.reload(); } catch (e) { err(e); } }} style={btn('#6f42c1')} data-testid="tc-seed">Isi kode contoh</button>}
      </div>}
      <table style={tableStyle}>
        <thead><tr>{['Kode', 'Nama', 'Jenis', 'Tarif', 'Berlaku untuk', 'Periode berlaku', 'Akun GL', 'Aktif', ''].map((h) => <th key={h} style={headCell}>{h}</th>)}</tr></thead>
        <tbody>
          {list.data.map((c) => (
            <tr key={c.id} data-testid={`tc-row-${c.code}`} style={{ opacity: c.active === false ? 0.5 : 1 }}>
              <td style={cell}><b>{c.code}</b></td><td style={cell}>{c.name}</td><td style={cell}>{CODE_KIND[c.kind]}</td><td style={cell}>{c.ratePct}%</td><td style={cell}>{c.appliesTo}</td>
              <td style={cell}>{fmtDate(c.effectiveFrom)} – {c.effectiveTo ? fmtDate(c.effectiveTo) : 'seterusnya'}</td><td style={cell}>{c.accountCode} {c.accountName}</td><td style={cell}>{c.active === false ? 'Tidak' : 'Ya'}</td>
              <td style={cell}>{isAdmin && <><button onClick={() => setForm({ code: c })} style={btn('#17a2b8')}>Ubah</button><button onClick={async () => { if (window.confirm('Hapus kode pajak?')) { try { await api.del(`/finance/tax/codes/${c.id}`); await list.reload(); } catch (e) { err(e); } } }} style={btn('#6c757d')}>Hapus</button></>}</td>
            </tr>
          ))}
          {list.data.length === 0 && <tr><td colSpan={9} style={{ ...cell, textAlign: 'center', color: '#888' }}>Belum ada kode pajak.</td></tr>}
        </tbody>
      </table>
      {form && <CodeForm code={form.code} accounts={coa.active} onClose={() => setForm(null)} onError={err} onSaved={async () => { setForm(null); await list.reload(); setMsg({ type: 'ok', text: 'Kode pajak tersimpan.' }); }} />}
    </div>
  );
}

function CodeForm({ code, accounts, onClose, onSaved, onError }) {
  const [f, setF] = useState({ code: code?.code || '', name: code?.name || '', kind: code?.kind || 'vat_output', ratePct: code?.ratePct ?? 11, appliesTo: code?.appliesTo || 'both', accountCode: code?.accountCode || '', effectiveFrom: code?.effectiveFrom || todayISO(), effectiveTo: code?.effectiveTo || '', description: code?.description || '', active: code ? code.active !== false : true });
  const [busy, setBusy] = useState(false);
  const save = async () => { setBusy(true); try { const b = { ...f, ratePct: num(f.ratePct) }; if (code) await api.put(`/finance/tax/codes/${code.id}`, b); else await api.post('/finance/tax/codes', b); await onSaved(); } catch (e) { onError(e); } finally { setBusy(false); } };
  return (
    <Modal title={code ? `Ubah ${code.code}` : 'Kode pajak baru'} onClose={onClose} width={860}>
      <Grid>
        <FormField label="Kode *" basis="22%"><input value={f.code} disabled={!!code} maxLength={25} onChange={(e) => setF({ ...f, code: e.target.value.toUpperCase() })} style={inputStyle} data-testid="cf-code" /></FormField>
        <FormField label="Nama *" basis="34%"><input value={f.name} maxLength={100} onChange={(e) => setF({ ...f, name: e.target.value })} style={inputStyle} data-testid="cf-name" /></FormField>
        <FormField label="Jenis" basis="20%"><select value={f.kind} onChange={(e) => setF({ ...f, kind: e.target.value })} style={inputStyle} data-testid="cf-kind">{Object.entries(CODE_KIND).map(([k, v]) => <option key={k} value={k}>{v}</option>)}</select></FormField>
        <FormField label="Tarif (%)" basis="12%"><input type="number" min="0" max="100" step="any" value={f.ratePct} onChange={(e) => setF({ ...f, ratePct: e.target.value })} style={inputStyle} data-testid="cf-rate" /></FormField>
        <FormField label="Berlaku untuk" basis="16%"><select value={f.appliesTo} onChange={(e) => setF({ ...f, appliesTo: e.target.value })} style={inputStyle}><option value="both">Penjualan &amp; pembelian</option><option value="sales">Penjualan</option><option value="purchase">Pembelian</option></select></FormField>
        <FormField label="Akun GL pajak *" basis="38%"><AccountSelect value={f.accountCode} onChange={(v) => setF({ ...f, accountCode: v })} accounts={accounts} testid="cf-account" style={{ width: '100%' }} /></FormField>
        <FormField label="Berlaku mulai *" basis="16%"><input type="date" value={f.effectiveFrom} onChange={(e) => setF({ ...f, effectiveFrom: e.target.value })} style={inputStyle} data-testid="cf-from" /></FormField>
        <FormField label="Berlaku sampai" basis="16%"><input type="date" value={f.effectiveTo} onChange={(e) => setF({ ...f, effectiveTo: e.target.value })} style={inputStyle} data-testid="cf-to" /></FormField>
        {code && <FormField label="Aktif" basis="10%"><select value={f.active ? '1' : '0'} onChange={(e) => setF({ ...f, active: e.target.value === '1' })} style={inputStyle}><option value="1">Ya</option><option value="0">Tidak</option></select></FormField>}
      </Grid>
      <button disabled={busy} onClick={save} style={btn('#28a745')} data-testid="cf-save">{busy ? 'Menyimpan…' : 'Simpan'}</button>
    </Modal>
  );
}

/* ------------------------------ Rekonsiliasi ------------------------------ */
function Recon() {
  const [period, setPeriod] = useState(curPeriod());
  const [data, setData] = useState(null);
  const [msg, setMsg] = useState(null);
  const load = async () => { try { setData(await api.get(`/finance/tax/reconciliation?period=${period}`)); } catch (e) { setMsg({ type: 'err', text: e.message }); } };
  return (
    <div>
      <Notice msg={msg} onClose={() => setMsg(null)} />
      <div style={{ display: 'flex', gap: '10px', alignItems: 'flex-end', marginBottom: '10px' }}>
        <label style={{ fontSize: '12px', color: '#555' }}>Periode<br /><input type="month" value={period} onChange={(e) => setPeriod(e.target.value)} style={{ padding: '6px' }} data-testid="tr-period" /></label>
        <button onClick={load} style={btn('#17a2b8')} data-testid="tr-load">Periksa</button>
      </div>
      {data && (
        <div data-testid="tr-result">
          <table style={tableStyle}>
            <thead><tr>{['Pajak', 'Akun GL', 'Entri', 'Buku pajak', 'Mutasi GL', 'Selisih', ''].map((h) => <th key={h} style={headCell}>{h}</th>)}</tr></thead>
            <tbody>{data.checks.map((c) => <tr key={c.kind} data-testid={`tr-row-${c.kind}`}><td style={cell}>{c.label}</td><td style={cell}>{c.account}</td><td style={cell}>{c.entries}</td><td style={{ ...cell, textAlign: 'right' }}>{fmtN(c.ledger)}</td><td style={{ ...cell, textAlign: 'right' }}>{fmtN(c.gl)}</td><td style={{ ...cell, textAlign: 'right', color: c.ok ? '#155724' : '#a71d2a' }}>{fmtN(c.difference)}</td><td style={cell}>{c.ok ? '✔ cocok' : '✗ selisih'}</td></tr>)}</tbody>
          </table>
          <p style={{ margin: '8px 0' }}>{data.reviewedCount} dari {data.entryCount} entri sudah ditandai diperiksa.</p>
          {data.issues.length > 0 ? (
            <>
              <h4 style={{ margin: '6px 0' }}>Temuan kelengkapan data ({data.issues.length})</h4>
              <ul style={{ fontSize: '13px' }} data-testid="tr-issues">{data.issues.map((i, k) => <li key={k}>{i.docNumber} — {i.partner}: {i.issue}</li>)}</ul>
            </>
          ) : <p style={{ color: '#155724' }}>✔ Tidak ada temuan kelengkapan data.</p>}
          <p style={{ fontSize: '12px', color: '#777' }}>Selisih buku pajak vs GL dapat berasal dari jurnal manual langsung ke akun pajak atau dokumen yang belum ditarik ke buku pajak (jalankan “Tarik data pajak”) / belum disinkronkan ke GL.</p>
        </div>
      )}
    </div>
  );
}

/* ------------------------------ Laporan & ekspor ------------------------------ */
function Report() {
  const [period, setPeriod] = useState(curPeriod());
  const [data, setData] = useState(null);
  const [msg, setMsg] = useState(null);
  const load = async () => { try { setData(await api.get(`/finance/tax/report/ppn?period=${period}`)); } catch (e) { setMsg({ type: 'err', text: e.message }); } };
  const exportCsv = async (kind) => {
    try {
      const r = await api.get(`/finance/tax/export?kind=${kind}&period=${period}`);
      const url = URL.createObjectURL(new Blob([r.csv], { type: 'text/csv;charset=utf-8' }));
      const a = document.createElement('a');
      a.href = url; a.download = r.filename; a.click(); URL.revokeObjectURL(url);
      setMsg({ type: 'ok', text: `${r.count} baris diekspor ke ${r.filename}.` });
    } catch (e) { setMsg({ type: 'err', text: e.message }); }
  };
  return (
    <div>
      <Notice msg={msg} onClose={() => setMsg(null)} />
      <div style={{ display: 'flex', gap: '10px', alignItems: 'flex-end', marginBottom: '10px' }}>
        <label style={{ fontSize: '12px', color: '#555' }}>Masa pajak<br /><input type="month" value={period} onChange={(e) => setPeriod(e.target.value)} style={{ padding: '6px' }} data-testid="rp-period" /></label>
        <button onClick={load} style={btn('#17a2b8')} data-testid="rp-load">Tampilkan</button>
        {['output', 'input', 'withholding'].map((k) => <button key={k} onClick={() => exportCsv(k)} style={btn('#6f42c1')} data-testid={`rp-export-${k}`}>Ekspor {KIND[k]} (CSV)</button>)}
      </div>
      {data && (
        <div data-testid="rp-result">
          <table style={{ ...tableStyle, maxWidth: '640px' }}>
            <tbody>
              <tr><td style={cell}>Pajak Keluaran — DPP {fmtN(data.outputBase)} ({data.outputs.length} dokumen)</td><td style={{ ...cell, textAlign: 'right' }} data-testid="rp-out">{fmtN(data.outputTax)}</td></tr>
              <tr><td style={cell}>Pajak Masukan — DPP {fmtN(data.inputBase)} ({data.inputs.length} dokumen)</td><td style={{ ...cell, textAlign: 'right' }} data-testid="rp-in">{fmtN(data.inputTax)}</td></tr>
              <tr><td style={cell}>Kredit pajak bawaan (PPN lebih bayar masa lalu)</td><td style={{ ...cell, textAlign: 'right' }}>{fmtN(data.carryIn)}</td></tr>
              <tr style={{ fontWeight: 700, background: data.net > 0 ? '#fff7f0' : '#f1fbf3' }}><td style={cell}>{data.net > 0 ? 'PPN KURANG BAYAR' : 'PPN LEBIH BAYAR'}</td><td style={{ ...cell, textAlign: 'right' }} data-testid="rp-net">{fmtN(Math.abs(data.net))}</td></tr>
            </tbody>
          </table>
          <h4 style={{ margin: '10px 0 4px' }}>Pajak Keluaran</h4>
          <MiniTable rows={data.outputs} />
          <h4 style={{ margin: '10px 0 4px' }}>Pajak Masukan</h4>
          <MiniTable rows={data.inputs} />
        </div>
      )}
    </div>
  );
}

function MiniTable({ rows }) {
  return (
    <table style={tableStyle}>
      <thead><tr>{['Tanggal', 'Dokumen', 'Pihak', 'NPWP', 'No. faktur', 'DPP', 'Pajak'].map((h) => <th key={h} style={headCell}>{h}</th>)}</tr></thead>
      <tbody>{rows.map((e) => <tr key={e.id}><td style={cell}>{fmtDate(e.date)}</td><td style={cell}>{e.docNumber}</td><td style={cell}>{e.partnerName}</td><td style={cell}>{e.partnerNpwp || '-'}</td><td style={cell}>{e.taxInvoiceNumber || '-'}</td><td style={{ ...cell, textAlign: 'right' }}>{fmtN(e.base)}</td><td style={{ ...cell, textAlign: 'right' }}>{fmtN(e.amount)}</td></tr>)}
        {rows.length === 0 && <tr><td colSpan={7} style={{ ...cell, textAlign: 'center', color: '#888' }}>-</td></tr>}</tbody>
    </table>
  );
}

/* --------------------------- Pembayaran & pelaporan --------------------------- */
function Filings({ role }) {
  const list = useData('/finance/tax/filings');
  const banks = useData('/finance/bank-accounts');
  const [msg, setMsg] = useState(null);
  const [f, setF] = useState({ taxType: 'ppn', period: curPeriod() });
  const [detail, setDetail] = useState(null);
  const isMgr = MGR.includes(role);
  const ok = (text) => setMsg({ type: 'ok', text });
  const err = (e) => setMsg({ type: 'err', text: e.message || e });
  const create = async () => { try { const d = await api.post('/finance/tax/filings', f); await list.reload(); setDetail(d); ok(`Pelaporan ${d.filingNumber} dibuat.`); } catch (e) { err(e); } };
  const refresh = async (d, t) => { await list.reload(); setDetail(await api.get(`/finance/tax/filings/${d.id}`)); if (t) ok(t); };
  return (
    <div>
      <Notice msg={msg} onClose={() => setMsg(null)} />
      <div style={{ display: 'flex', gap: '10px', alignItems: 'flex-end', marginBottom: '10px' }}>
        <label style={{ fontSize: '12px', color: '#555' }}>Jenis<br /><select value={f.taxType} onChange={(e) => setF({ ...f, taxType: e.target.value })} style={{ padding: '6px' }} data-testid="fl-type"><option value="ppn">PPN</option><option value="pph">PPh (dipotong)</option></select></label>
        <label style={{ fontSize: '12px', color: '#555' }}>Masa<br /><input type="month" value={f.period} onChange={(e) => setF({ ...f, period: e.target.value })} style={{ padding: '6px' }} data-testid="fl-period" /></label>
        <button onClick={create} style={btn('#28a745')} data-testid="fl-create">Buat pelaporan</button>
      </div>
      <table style={tableStyle}>
        <thead><tr>{['No.', 'Jenis', 'Masa', 'Jumlah', 'Dibayar', 'Bukti lapor', 'Status', ''].map((h) => <th key={h} style={headCell}>{h}</th>)}</tr></thead>
        <tbody>
          {list.data.map((x) => (
            <tr key={x.id} data-testid={`fl-row-${x.filingNumber}`}>
              <td style={cell}><b>{x.filingNumber}</b></td><td style={cell}>{x.taxType.toUpperCase()}</td><td style={cell}>{x.period}</td><td style={{ ...cell, textAlign: 'right' }}>{fmtN(x.snapshot?.net)}</td><td style={{ ...cell, textAlign: 'right' }}>{x.paidAmount ? fmtN(x.paidAmount) : '-'}</td><td style={cell}>{x.receiptNumber || '-'}</td><td style={cell}><PStatus status={x.status === 'paid' ? 'posted' : x.status === 'reported' ? 'completed' : x.status} /></td>
              <td style={cell}><button onClick={() => setDetail(x)} style={btn('#17a2b8')} data-testid={`fl-open-${x.filingNumber}`}>Rincian</button></td>
            </tr>
          ))}
          {list.data.length === 0 && <tr><td colSpan={8} style={{ ...cell, textAlign: 'center', color: '#888' }}>Belum ada pelaporan pajak.</td></tr>}
        </tbody>
      </table>
      {detail && <FilingDetail f={detail} isMgr={isMgr} banks={banks.data.filter((b) => b.active !== false && b.type === 'bank')} onClose={() => setDetail(null)} onChanged={refresh} onError={err} />}
    </div>
  );
}

function FilingDetail({ f, isMgr, banks, onClose, onChanged, onError }) {
  const s = f.snapshot || {};
  const [pay, setPay] = useState({ date: todayISO(), bankAccountId: '', billingCode: '', note: '' });
  const [rep, setRep] = useState({ reportDate: todayISO(), receiptNumber: '' });
  const [busy, setBusy] = useState(false);
  const act = async (fn, t) => { setBusy(true); try { await onChanged(await fn(), t); } catch (e) { onError(e); } finally { setBusy(false); } };
  const needBank = s.net > 0.005;
  return (
    <Modal title={`${f.filingNumber} — ${f.taxType.toUpperCase()} masa ${f.period}`} onClose={onClose} width={780}>
      <Grid><KV label="Status"><PStatus status={f.status === 'paid' ? 'posted' : f.status === 'reported' ? 'completed' : f.status} /></KV><KV label="Dibuat oleh">{f.createdByName}</KV><KV label="Jurnal">{f.journalNumber || '-'}</KV><KV label="Mutasi bank">{f.cashTxnNumber || '-'}</KV></Grid>
      {f.taxType === 'ppn' ? (
        <table style={{ ...tableStyle, maxWidth: '560px' }}><tbody>
          <tr><td style={cell}>Pajak Keluaran ({s.outputCount} dokumen)</td><td style={{ ...cell, textAlign: 'right' }}>{fmtN(s.outputTax)}</td></tr>
          <tr><td style={cell}>Pajak Masukan ({s.inputCount} dokumen)</td><td style={{ ...cell, textAlign: 'right' }}>{fmtN(s.inputTax)}</td></tr>
          <tr><td style={cell}>Kredit bawaan</td><td style={{ ...cell, textAlign: 'right' }}>{fmtN(s.carryIn)}</td></tr>
          <tr style={{ fontWeight: 700 }}><td style={cell}>{s.net > 0 ? 'Kurang bayar (disetor)' : 'Lebih bayar (dikompensasi)'}</td><td style={{ ...cell, textAlign: 'right' }} data-testid="fd-net">{fmtN(Math.abs(s.net))}</td></tr>
        </tbody></table>
      ) : (
        <table style={{ ...tableStyle, maxWidth: '460px' }}><tbody>{(s.byCode || []).map((c) => <tr key={c.code}><td style={cell}>{c.code}</td><td style={{ ...cell, textAlign: 'right' }}>{fmtN(c.amount)}</td></tr>)}<tr style={{ fontWeight: 700 }}><td style={cell}>Total disetor</td><td style={{ ...cell, textAlign: 'right' }} data-testid="fd-net">{fmtN(s.total)}</td></tr></tbody></table>
      )}
      {f.status === 'paid' || f.status === 'reported' ? <p style={{ fontSize: '13px' }}>Disetor {fmtDate(f.paidDate)} {f.billingCode ? `· billing ${f.billingCode}` : ''} {f.receiptNumber ? `· bukti lapor ${f.receiptNumber} (${fmtDate(f.reportDate)})` : ''}</p> : null}
      {f.status === 'draft' && isMgr && (
        <div style={{ background: '#f6fbff', padding: '12px', borderRadius: '6px', margin: '10px 0' }}>
          <b>Catat pembayaran / penyelesaian</b>
          <Grid>
            <FormField label="Tanggal setor *" basis="20%"><input type="date" max={todayISO()} value={pay.date} onChange={(e) => setPay({ ...pay, date: e.target.value })} style={inputStyle} data-testid="fp-date" /></FormField>
            {needBank && <FormField label="Rekening sumber dana *" basis="30%"><select value={pay.bankAccountId} onChange={(e) => setPay({ ...pay, bankAccountId: e.target.value })} style={inputStyle} data-testid="fp-bank"><option value="">— pilih —</option>{banks.map((b) => <option key={b.id} value={b.id}>{b.name}</option>)}</select></FormField>}
            <FormField label="Kode billing" basis="24%"><input value={pay.billingCode} maxLength={30} onChange={(e) => setPay({ ...pay, billingCode: e.target.value })} style={inputStyle} data-testid="fp-billing" /></FormField>
          </Grid>
          <button disabled={busy || (needBank && !pay.bankAccountId)} onClick={() => act(() => api.post(`/finance/tax/filings/${f.id}/pay`, pay), 'Pembayaran/penyelesaian dicatat dan jurnal diposting.')} style={btn('#28a745')} data-testid="fp-save">Catat &amp; posting</button>
          <button disabled={busy} onClick={() => { const n = window.prompt('Alasan pembatalan (wajib):'); if (n && n.trim()) act(() => api.post(`/finance/tax/filings/${f.id}/cancel`, { note: n.trim() }), 'Pelaporan dibatalkan.'); }} style={btn('#6c757d')}>Batalkan</button>
        </div>
      )}
      {f.status === 'paid' && isMgr && (
        <div style={{ background: '#fffaf0', padding: '12px', borderRadius: '6px', margin: '10px 0' }}>
          <b>Catat pelaporan</b>
          <Grid>
            <FormField label="Tanggal lapor *" basis="22%"><input type="date" max={todayISO()} value={rep.reportDate} onChange={(e) => setRep({ ...rep, reportDate: e.target.value })} style={inputStyle} data-testid="fr-date" /></FormField>
            <FormField label="Nomor bukti penerimaan (NTPN/BPE) *" basis="40%"><input value={rep.receiptNumber} maxLength={60} onChange={(e) => setRep({ ...rep, receiptNumber: e.target.value })} style={inputStyle} data-testid="fr-receipt" /></FormField>
          </Grid>
          <button disabled={busy || !rep.receiptNumber.trim()} onClick={() => act(() => api.post(`/finance/tax/filings/${f.id}/report`, rep), 'Pelaporan dicatat.')} style={btn('#fd7e14')} data-testid="fr-save">Catat pelaporan</button>
        </div>
      )}
      <HistoryTable history={f.history} />
    </Modal>
  );
}
