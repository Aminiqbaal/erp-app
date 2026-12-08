import React, { useState } from 'react';
import { api } from '../../api';
import { TabBar } from '../../components/hrShared';
import {
  useData, PStatus, Notice, Modal, KV, Grid, FormField, HistoryTable, btn, inputStyle, fmtDate, cell, headCell, tableStyle, todayISO, normRole, myUid,
} from '../procurement/procShared';
import { num, rp, fmtN, MGR, ADMIN, yearStart, useAccounts, AccountSelect, RangeBar } from './finShared';

const METHOD = { straight_line: 'Garis lurus', declining_balance: 'Saldo menurun ganda' };
const DISP = { sale: 'Penjualan', scrap: 'Dihapus/dibuang', donation: 'Donasi', lost: 'Hilang' };
const MAINT = { preventive: 'Preventif', corrective: 'Korektif', inspection: 'Inspeksi' };
const thisPeriod = () => todayISO().slice(0, 7);

export default function AssetsModule({ role }) {
  const [tab, setTab] = useState('register');
  const r = normRole(role);
  return (
    <div>
      <h2 style={{ marginTop: 0 }}>🏗️ Asset Management &amp; Depreciation</h2>
      <p style={{ color: '#666' }}>
        Register aset tetap (nilai, lokasi, pemegang, masa manfaat), persetujuan &amp; jurnal perolehan, penyusutan bulanan (garis lurus / saldo menurun) yang diposting ke GL,
        mutasi lokasi, perawatan, pelepasan aset dengan laba/rugi, serta laporan register, jadwal penyusutan, mutasi, dan rekonsiliasi ke GL.
      </p>
      <TabBar tabs={[['register', 'Register aset'], ['dep', 'Penyusutan'], ['cats', 'Kategori'], ['move', 'Laporan mutasi'], ['recon', 'Rekonsiliasi & perawatan']]} value={tab} onChange={setTab} />
      {tab === 'register' && <Register role={r} />}
      {tab === 'dep' && <Depreciation role={r} />}
      {tab === 'cats' && <Categories role={r} />}
      {tab === 'move' && <Movement />}
      {tab === 'recon' && <Reconciliation />}
    </div>
  );
}

/* --------------------------------- Register --------------------------------- */
function Register({ role }) {
  const list = useData('/finance/assets');
  const cats = useData('/finance/asset-categories');
  const [msg, setMsg] = useState(null);
  const [form, setForm] = useState(null);
  const [detail, setDetail] = useState(null);
  const [f, setF] = useState({ status: '', q: '' });
  const ok = (text) => setMsg({ type: 'ok', text });
  const err = (text) => setMsg({ type: 'err', text });
  const open = async (id) => { try { setDetail(await api.get(`/finance/assets/${id}`)); } catch (e) { err(e.message); } };
  const changed = async (doc, text) => { await list.reload(); setDetail(doc ? await api.get(`/finance/assets/${doc.id}`).catch(() => doc) : null); if (text) ok(text); };
  const shown = list.data.filter((a) => (!f.status || a.status === f.status) && (!f.q || `${a.assetNumber} ${a.name} ${a.location} ${a.custodian}`.toLowerCase().includes(f.q.toLowerCase())));
  return (
    <div>
      <Notice msg={msg} onClose={() => setMsg(null)} />
      {list.error && <Notice msg={{ type: 'err', text: list.error }} onClose={() => {}} />}
      <div style={{ display: 'flex', gap: '8px', marginBottom: '10px', flexWrap: 'wrap' }}>
        <button onClick={() => setForm({})} style={btn('#28a745')} data-testid="as-new">+ Aset baru</button>
        <input placeholder="Cari nomor / nama / lokasi…" value={f.q} onChange={(e) => setF({ ...f, q: e.target.value })} style={{ ...inputStyle, width: '250px' }} data-testid="as-search" />
        <select value={f.status} onChange={(e) => setF({ ...f, status: e.target.value })} style={{ padding: '6px' }} data-testid="as-status"><option value="">Semua status</option>{['draft', 'pending_approval', 'active', 'disposed', 'rejected', 'revision'].map((s) => <option key={s} value={s}>{s}</option>)}</select>
      </div>
      <table style={tableStyle}>
        <thead><tr>{['No. aset', 'Nama', 'Kategori', 'Tgl perolehan', 'Harga perolehan', 'Lokasi / pemegang', 'Status', ''].map((h) => <th key={h} style={headCell}>{h}</th>)}</tr></thead>
        <tbody>
          {shown.map((a) => (
            <tr key={a.id} data-testid={`as-row-${a.assetNumber}`}>
              <td style={cell}><b>{a.assetNumber}</b></td><td style={cell}>{a.name}</td><td style={cell}>{a.categoryName}</td><td style={cell}>{fmtDate(a.acquisitionDate)}</td><td style={{ ...cell, textAlign: 'right' }}>{rp(a.cost)}</td>
              <td style={cell}>{a.location || '-'}<div style={{ fontSize: '11px', color: '#888' }}>{a.custodian}</div></td><td style={cell}><PStatus status={a.status} /></td>
              <td style={cell}><button onClick={() => open(a.id)} style={btn('#17a2b8')} data-testid={`as-open-${a.assetNumber}`}>Rincian</button></td>
            </tr>
          ))}
          {shown.length === 0 && <tr><td colSpan={8} style={{ ...cell, textAlign: 'center', color: '#888' }}>Belum ada aset.</td></tr>}
        </tbody>
      </table>
      {form && <AssetForm asset={form.asset} cats={cats.data.filter((c) => c.active !== false)} onClose={() => setForm(null)} onError={err} onSaved={async (doc) => { setForm(null); await list.reload(); setDetail(doc); ok(`Aset ${doc.assetNumber} tersimpan sebagai draft.`); }} />}
      {detail && <AssetDetail a={detail} role={role} onClose={() => setDetail(null)} onChanged={changed} onError={err} onEdit={() => { setForm({ asset: detail }); setDetail(null); }} />}
    </div>
  );
}

function AssetForm({ asset, cats, onClose, onSaved, onError }) {
  const accts = useAccounts();
  const [f, setF] = useState({
    name: asset?.name || '', categoryId: asset?.categoryId || '', acquisitionDate: asset?.acquisitionDate || todayISO(), cost: asset?.cost || '', salvageValue: asset?.salvageValue || 0,
    usefulLifeMonths: asset?.usefulLifeMonths || '', method: asset?.method || '', depreciationStart: asset?.depreciationStart || '', openingAccumDep: asset?.openingAccumDep || 0,
    creditAccount: asset?.creditAccount || '', location: asset?.location || '', custodian: asset?.custodian || '', serialNumber: asset?.serialNumber || '', supplier: asset?.supplier || '',
    sourceRef: asset?.sourceRef || '', notes: asset?.notes || '',
  });
  const [busy, setBusy] = useState(false);
  const cat = cats.find((c) => c.id === f.categoryId);
  const pickCat = (id) => { const c = cats.find((x) => x.id === id); setF({ ...f, categoryId: id, usefulLifeMonths: c ? c.usefulLifeMonths : f.usefulLifeMonths, method: c ? c.method : f.method, salvageValue: c && !num(f.salvageValue) ? Math.round(num(f.cost) * (c.salvagePct || 0)) / 100 : f.salvageValue }); };
  const save = async () => {
    setBusy(true);
    try {
      const b = { ...f, cost: num(f.cost), salvageValue: num(f.salvageValue), usefulLifeMonths: Math.trunc(num(f.usefulLifeMonths)), openingAccumDep: num(f.openingAccumDep) };
      onSaved(asset ? await api.put(`/finance/assets/${asset.id}`, b) : await api.post('/finance/assets', b));
    } catch (e) { onError(e.message); } finally { setBusy(false); }
  };
  return (
    <Modal title={asset ? `Ubah ${asset.assetNumber}` : 'Aset baru'} onClose={onClose} width={1000}>
      <Grid>
        <FormField label="Nama aset *" basis="30%"><input value={f.name} maxLength={100} onChange={(e) => setF({ ...f, name: e.target.value })} style={inputStyle} data-testid="af-name" /></FormField>
        <FormField label="Kategori *" basis="24%"><select value={f.categoryId} onChange={(e) => pickCat(e.target.value)} style={inputStyle} data-testid="af-cat"><option value="">— pilih —</option>{cats.map((c) => <option key={c.id} value={c.id}>{c.code} — {c.name}</option>)}</select></FormField>
        <FormField label="Tgl perolehan *" basis="16%"><input type="date" max={todayISO()} value={f.acquisitionDate} onChange={(e) => setF({ ...f, acquisitionDate: e.target.value })} style={inputStyle} data-testid="af-date" /></FormField>
        <FormField label="Harga perolehan *" basis="20%"><input type="number" min="0" step="any" value={f.cost} onChange={(e) => setF({ ...f, cost: e.target.value })} style={inputStyle} data-testid="af-cost" /></FormField>
        <FormField label="Nilai residu" basis="16%"><input type="number" min="0" step="any" value={f.salvageValue} onChange={(e) => setF({ ...f, salvageValue: e.target.value })} style={inputStyle} data-testid="af-salvage" /></FormField>
        <FormField label="Masa manfaat (bulan) *" basis="16%"><input type="number" min="1" value={f.usefulLifeMonths} onChange={(e) => setF({ ...f, usefulLifeMonths: e.target.value })} style={inputStyle} data-testid="af-life" /></FormField>
        <FormField label="Metode *" basis="22%"><select value={f.method} onChange={(e) => setF({ ...f, method: e.target.value })} style={inputStyle} data-testid="af-method"><option value="">— pilih —</option>{Object.entries(METHOD).map(([k, v]) => <option key={k} value={k}>{v}</option>)}</select></FormField>
        <FormField label="Mulai disusutkan (YYYY-MM)" basis="18%"><input type="month" value={f.depreciationStart} onChange={(e) => setF({ ...f, depreciationStart: e.target.value })} style={inputStyle} data-testid="af-start" /></FormField>
        <FormField label="Akumulasi penyusutan awal" basis="18%"><input type="number" min="0" step="any" value={f.openingAccumDep} onChange={(e) => setF({ ...f, openingAccumDep: e.target.value })} style={inputStyle} data-testid="af-openacc" /></FormField>
        <FormField label="Akun lawan perolehan (Cr) *" basis="40%"><AccountSelect value={f.creditAccount} onChange={(v) => setF({ ...f, creditAccount: v })} accounts={accts.active} testid="af-credit" style={{ width: '100%' }} /></FormField>
        <FormField label="Lokasi" basis="22%"><input value={f.location} maxLength={100} onChange={(e) => setF({ ...f, location: e.target.value })} style={inputStyle} data-testid="af-location" /></FormField>
        <FormField label="Pemegang / penanggung jawab" basis="24%"><input value={f.custodian} maxLength={100} onChange={(e) => setF({ ...f, custodian: e.target.value })} style={inputStyle} data-testid="af-custodian" /></FormField>
        <FormField label="No. seri" basis="16%"><input value={f.serialNumber} maxLength={60} onChange={(e) => setF({ ...f, serialNumber: e.target.value })} style={inputStyle} /></FormField>
        <FormField label="Pemasok" basis="20%"><input value={f.supplier} maxLength={100} onChange={(e) => setF({ ...f, supplier: e.target.value })} style={inputStyle} /></FormField>
        <FormField label="Referensi (PO / invoice)" basis="20%"><input value={f.sourceRef} maxLength={60} onChange={(e) => setF({ ...f, sourceRef: e.target.value })} style={inputStyle} /></FormField>
        <FormField label="Catatan" basis="100%"><input value={f.notes} maxLength={300} onChange={(e) => setF({ ...f, notes: e.target.value })} style={inputStyle} /></FormField>
      </Grid>
      <p style={{ fontSize: '12px', color: '#777' }}>Akun lawan menentukan jurnal perolehan saat disetujui: Dr akun aset kategori{cat ? ` (${cat.assetAccount})` : ''} / Cr akun ini. Bila pembelian sudah tercatat sebagai persediaan/biaya lewat PO-invoice, pilih akun tersebut untuk reklasifikasi (mis. 2-1510 Barang Diterima Belum Ditagih). Akumulasi awal &gt; 0 untuk aset lama yang diregister belakangan.</p>
      <button disabled={busy} onClick={save} style={btn('#28a745')} data-testid="af-save">{busy ? 'Menyimpan…' : 'Simpan draft'}</button>
    </Modal>
  );
}

function AssetDetail({ a, role, onClose, onChanged, onError, onEdit }) {
  const banks = useData('/finance/bank-accounts');
  const [sch, setSch] = useState(null);
  const [panel, setPanel] = useState(null);
  const [busy, setBusy] = useState(false);
  const [tr, setTr] = useState({ date: todayISO(), location: a.location || '', custodian: a.custodian || '', note: '' });
  const [mt, setMt] = useState({ date: todayISO(), type: 'preventive', cost: 0, vendor: '', note: '', nextDueDate: '' });
  const [dp, setDp] = useState({ date: todayISO(), type: 'sale', proceeds: 0, bankAccountId: '', note: '' });
  const canDecide = MGR.includes(role) && (a.createdBy !== myUid() || role === 'super_admin');
  const run = async (fn, text) => { setBusy(true); try { await onChanged(await fn(), text); setPanel(null); setSch(null); } catch (e) { onError(e.message); } finally { setBusy(false); } };
  const post = (p, body, text) => run(() => api.post(`/finance/assets/${a.id}${p}`, body), text);
  const askNote = (l) => { const n = window.prompt(l); return n && n.trim() ? n.trim() : null; };
  const loadSch = async () => { try { setSch(await api.get(`/finance/assets/${a.id}/schedule`)); } catch (e) { onError(e.message); } };
  const editable = ['draft', 'revision'].includes(a.status);
  const posted = sch?.posted || [];
  const lastBook = posted.length ? posted[posted.length - 1].bookValue : null;
  return (
    <Modal title={`${a.assetNumber} — ${a.name}`} onClose={onClose} width={1000}>
      <Grid>
        <KV label="Status"><PStatus status={a.status} /></KV><KV label="Kategori">{a.categoryName}</KV><KV label="Tgl perolehan">{fmtDate(a.acquisitionDate)}</KV>
        <KV label="Harga perolehan"><b>{rp(a.cost)}</b></KV><KV label="Nilai residu">{rp(a.salvageValue)}</KV><KV label="Nilai buku">{lastBook === null ? '(lihat jadwal)' : rp(lastBook)}</KV>
        <KV label="Masa manfaat">{a.usefulLifeMonths} bln · {METHOD[a.method]}</KV><KV label="Mulai disusutkan">{a.depreciationStart}</KV><KV label="Akun lawan">{a.creditAccount || '-'}</KV>
        <KV label="Lokasi">{a.location || '-'}</KV><KV label="Pemegang">{a.custodian || '-'}</KV><KV label="No. seri / pemasok">{a.serialNumber || '-'} / {a.supplier || '-'}</KV>
      </Grid>
      {a.journalNumber && <p style={{ margin: '4px 0', fontSize: '13px' }}>Jurnal perolehan: <b>{a.journalNumber}</b></p>}
      {a.disposal && <p style={{ margin: '4px 0', color: '#856404' }}>Dilepas {fmtDate(a.disposal.date)} ({DISP[a.disposal.type] || a.disposal.type}); hasil {rp(a.disposal.proceeds)}; laba/rugi <b>{rp(a.disposal.gainLoss)}</b></p>}
      {a.decisionNote && <p style={{ margin: '4px 0', color: '#856404' }}><b>Catatan keputusan:</b> {a.decisionNote}</p>}

      <div style={{ margin: '10px 0' }}>
        {editable && <button disabled={busy} onClick={onEdit} style={btn('#007bff')}>Ubah</button>}
        {editable && <button disabled={busy} onClick={() => post('/submit', {}, 'Aset diajukan untuk persetujuan.')} style={btn('#28a745')} data-testid="ad-submit">Ajukan</button>}
        {a.status === 'pending_approval' && canDecide && (
          <>
            <button disabled={busy} onClick={() => post('/approve', { note: window.prompt('Catatan (opsional):') || '' }, 'Aset disetujui, masuk register, dan jurnal perolehan diposting.')} style={btn('#28a745')} data-testid="ad-approve">Setujui &amp; daftarkan</button>
            <button disabled={busy} onClick={() => { const n = askNote('Bagian yang perlu direvisi (wajib):'); if (n) post('/revise', { note: n }, 'Dikembalikan untuk revisi.'); }} style={btn('#ffc107', '#333')}>Minta revisi</button>
            <button disabled={busy} onClick={() => { const n = askNote('Alasan penolakan (wajib):'); if (n) post('/reject', { note: n }, 'Aset ditolak.'); }} style={btn('#dc3545')}>Tolak</button>
          </>
        )}
        {a.status === 'pending_approval' && !canDecide && <span style={{ color: '#856404', fontSize: '13px' }}>Menunggu persetujuan Manager/Admin.</span>}
        {a.status === 'active' && <button disabled={busy} onClick={() => setPanel(panel === 'tr' ? null : 'tr')} style={btn('#17a2b8')} data-testid="ad-transfer-open">Pindah lokasi / pemegang</button>}
        {a.status === 'active' && <button disabled={busy} onClick={() => setPanel(panel === 'mt' ? null : 'mt')} style={btn('#fd7e14')} data-testid="ad-maint-open">Catat perawatan</button>}
        {a.status === 'active' && MGR.includes(role) && <button disabled={busy} onClick={() => setPanel(panel === 'dp' ? null : 'dp')} style={btn('#6f42c1')} data-testid="ad-dispose-open">Pelepasan aset</button>}
        {['draft', 'revision', 'rejected'].includes(a.status) && <button disabled={busy} onClick={async () => { if (window.confirm('Hapus aset?')) { setBusy(true); try { await api.del(`/finance/assets/${a.id}`); await onChanged(null, 'Aset dihapus.'); } catch (e) { onError(e.message); } finally { setBusy(false); } } }} style={btn('#6c757d')}>Hapus</button>}
        {['active', 'disposed'].includes(a.status) && <button onClick={loadSch} style={btn('#343a40')} data-testid="ad-schedule">Jadwal penyusutan</button>}
      </div>

      {panel === 'tr' && (
        <div style={{ background: '#f6fbff', padding: '12px', borderRadius: '6px', margin: '8px 0' }} data-testid="ad-transfer-box">
          <Grid>
            <FormField label="Tanggal" basis="18%"><input type="date" max={todayISO()} value={tr.date} onChange={(e) => setTr({ ...tr, date: e.target.value })} style={inputStyle} data-testid="tr-date" /></FormField>
            <FormField label="Lokasi baru" basis="28%"><input value={tr.location} onChange={(e) => setTr({ ...tr, location: e.target.value })} style={inputStyle} data-testid="tr-location" /></FormField>
            <FormField label="Pemegang baru" basis="26%"><input value={tr.custodian} onChange={(e) => setTr({ ...tr, custodian: e.target.value })} style={inputStyle} data-testid="tr-custodian" /></FormField>
            <FormField label="Catatan" basis="22%"><input value={tr.note} onChange={(e) => setTr({ ...tr, note: e.target.value })} style={inputStyle} /></FormField>
          </Grid>
          <button disabled={busy} onClick={() => post('/transfer', tr, 'Mutasi aset dicatat.')} style={btn('#17a2b8')} data-testid="tr-save">Simpan mutasi</button>
        </div>
      )}
      {panel === 'mt' && (
        <div style={{ background: '#fffaf0', padding: '12px', borderRadius: '6px', margin: '8px 0' }} data-testid="ad-maint-box">
          <Grid>
            <FormField label="Tanggal" basis="16%"><input type="date" max={todayISO()} value={mt.date} onChange={(e) => setMt({ ...mt, date: e.target.value })} style={inputStyle} /></FormField>
            <FormField label="Jenis" basis="16%"><select value={mt.type} onChange={(e) => setMt({ ...mt, type: e.target.value })} style={inputStyle} data-testid="mt-type">{Object.entries(MAINT).map(([k, v]) => <option key={k} value={k}>{v}</option>)}</select></FormField>
            <FormField label="Biaya" basis="16%"><input type="number" min="0" step="any" value={mt.cost} onChange={(e) => setMt({ ...mt, cost: e.target.value })} style={inputStyle} data-testid="mt-cost" /></FormField>
            <FormField label="Vendor" basis="20%"><input value={mt.vendor} onChange={(e) => setMt({ ...mt, vendor: e.target.value })} style={inputStyle} /></FormField>
            <FormField label="Jadwal berikutnya" basis="16%"><input type="date" value={mt.nextDueDate} onChange={(e) => setMt({ ...mt, nextDueDate: e.target.value })} style={inputStyle} data-testid="mt-next" /></FormField>
            <FormField label="Catatan" basis="100%"><input value={mt.note} onChange={(e) => setMt({ ...mt, note: e.target.value })} style={inputStyle} /></FormField>
          </Grid>
          <p style={{ fontSize: '12px', color: '#777', margin: '2px 0 6px' }}>Biaya perawatan dicatat sebagai riwayat; pembayarannya dibukukan lewat AP/Cash &amp; Bank.</p>
          <button disabled={busy} onClick={() => post('/maintenance', { ...mt, cost: num(mt.cost) }, 'Perawatan dicatat.')} style={btn('#fd7e14')} data-testid="mt-save">Simpan perawatan</button>
        </div>
      )}
      {panel === 'dp' && (
        <div style={{ background: '#f8f4ff', padding: '12px', borderRadius: '6px', margin: '8px 0' }} data-testid="ad-dispose-box">
          <p style={{ fontSize: '13px', margin: '0 0 6px' }}>Penyusutan harus sudah diproses sampai bulan sebelum tanggal pelepasan. Laba/rugi = hasil − nilai buku.</p>
          <Grid>
            <FormField label="Tanggal" basis="16%"><input type="date" max={todayISO()} value={dp.date} onChange={(e) => setDp({ ...dp, date: e.target.value })} style={inputStyle} data-testid="dp-date" /></FormField>
            <FormField label="Jenis" basis="18%"><select value={dp.type} onChange={(e) => setDp({ ...dp, type: e.target.value })} style={inputStyle} data-testid="dp-type">{Object.entries(DISP).map(([k, v]) => <option key={k} value={k}>{v}</option>)}</select></FormField>
            <FormField label="Hasil pelepasan" basis="18%"><input type="number" min="0" step="any" value={dp.proceeds} onChange={(e) => setDp({ ...dp, proceeds: e.target.value })} style={inputStyle} data-testid="dp-proceeds" /></FormField>
            <FormField label="Rekening penerima" basis="26%"><select value={dp.bankAccountId} onChange={(e) => setDp({ ...dp, bankAccountId: e.target.value })} style={inputStyle} data-testid="dp-bank"><option value="">—</option>{banks.data.filter((b) => b.active !== false).map((b) => <option key={b.id} value={b.id}>{b.name}</option>)}</select></FormField>
            <FormField label="Catatan" basis="100%"><input value={dp.note} onChange={(e) => setDp({ ...dp, note: e.target.value })} style={inputStyle} /></FormField>
          </Grid>
          <button disabled={busy} onClick={() => { if (window.confirm('Lepas aset ini? Tindakan membentuk jurnal pelepasan.')) post('/dispose', { ...dp, proceeds: num(dp.proceeds) }, 'Aset dilepas dan jurnal diposting.'); }} style={btn('#6f42c1')} data-testid="dp-save">Proses pelepasan</button>
        </div>
      )}

      {sch && (
        <div data-testid="ad-schedule-box">
          <h4 style={{ margin: '8px 0 4px' }}>Penyusutan terposting ({posted.length})</h4>
          <table style={tableStyle}>
            <thead><tr>{['Periode', 'Penyusutan', 'Akumulasi', 'Nilai buku', 'Jurnal'].map((h) => <th key={h} style={headCell}>{h}</th>)}</tr></thead>
            <tbody>{posted.map((p) => <tr key={p.period}><td style={cell}>{p.period}</td><td style={{ ...cell, textAlign: 'right' }}>{fmtN(p.amount)}</td><td style={{ ...cell, textAlign: 'right' }}>{fmtN(p.accumulated)}</td><td style={{ ...cell, textAlign: 'right' }}>{fmtN(p.bookValue)}</td><td style={cell}>{p.journalNumber}</td></tr>)}
              {posted.length === 0 && <tr><td colSpan={5} style={{ ...cell, textAlign: 'center', color: '#888' }}>Belum ada penyusutan diposting.</td></tr>}</tbody>
          </table>
          {(sch.projected || []).length > 0 && (
            <>
              <h4 style={{ margin: '8px 0 4px' }}>Proyeksi ({sch.projected.length} bulan)</h4>
              <div style={{ maxHeight: '220px', overflow: 'auto' }}>
                <table style={tableStyle}>
                  <thead><tr>{['Periode', 'Penyusutan', 'Akumulasi', 'Nilai buku'].map((h) => <th key={h} style={headCell}>{h}</th>)}</tr></thead>
                  <tbody>{sch.projected.map((p) => <tr key={p.period} style={{ color: '#666' }}><td style={cell}>{p.period}</td><td style={{ ...cell, textAlign: 'right' }}>{fmtN(p.amount)}</td><td style={{ ...cell, textAlign: 'right' }}>{fmtN(p.accumulated)}</td><td style={{ ...cell, textAlign: 'right' }}>{fmtN(p.bookValue)}</td></tr>)}</tbody>
                </table>
              </div>
            </>
          )}
        </div>
      )}
      {(a.movements || []).length > 0 && (
        <>
          <h4 style={{ margin: '10px 0 4px' }}>Riwayat mutasi</h4>
          <table style={tableStyle}>
            <thead><tr>{['Tanggal', 'Dari', 'Ke', 'Catatan', 'Oleh'].map((h) => <th key={h} style={headCell}>{h}</th>)}</tr></thead>
            <tbody>{a.movements.map((m, i) => <tr key={i}><td style={cell}>{fmtDate(m.date)}</td><td style={cell}>{m.fromLocation || '-'} / {m.fromCustodian || '-'}</td><td style={cell}>{m.toLocation || '-'} / {m.toCustodian || '-'}</td><td style={cell}>{m.note || '-'}</td><td style={cell}>{m.by}</td></tr>)}</tbody>
          </table>
        </>
      )}
      {(a.maintenanceLog || []).length > 0 && (
        <>
          <h4 style={{ margin: '10px 0 4px' }}>Riwayat perawatan</h4>
          <table style={tableStyle}>
            <thead><tr>{['Tanggal', 'Jenis', 'Biaya', 'Vendor', 'Berikutnya', 'Catatan'].map((h) => <th key={h} style={headCell}>{h}</th>)}</tr></thead>
            <tbody>{a.maintenanceLog.map((m, i) => <tr key={i}><td style={cell}>{fmtDate(m.date)}</td><td style={cell}>{MAINT[m.type] || m.type}</td><td style={{ ...cell, textAlign: 'right' }}>{rp(m.cost)}</td><td style={cell}>{m.vendor || '-'}</td><td style={cell}>{m.nextDueDate ? fmtDate(m.nextDueDate) : '-'}</td><td style={cell}>{m.note || '-'}</td></tr>)}</tbody>
          </table>
        </>
      )}
      <HistoryTable history={a.history} />
    </Modal>
  );
}

/* -------------------------------- Penyusutan -------------------------------- */
function Depreciation({ role }) {
  const [through, setThrough] = useState(thisPeriod());
  const [prev, setPrev] = useState(null);
  const [res, setRes] = useState(null);
  const [period, setPeriod] = useState(thisPeriod());
  const [hist, setHist] = useState(null);
  const [msg, setMsg] = useState(null);
  const err = (e) => setMsg({ type: 'err', text: e.message || e });
  const preview = async () => { try { setPrev(await api.get(`/finance/assets/depreciation/preview?through=${through}`)); setRes(null); } catch (e) { err(e); } };
  const runIt = async () => {
    if (!window.confirm(`Posting penyusutan sampai ${through}?`)) return;
    try { setRes(await api.post('/finance/assets/depreciation/run', { through })); setMsg({ type: 'ok', text: 'Penyusutan diposting ke GL.' }); setPrev(null); } catch (e) { err(e); }
  };
  const loadHist = async () => { try { setHist(await api.get(`/finance/assets/depreciations?period=${period}`)); } catch (e) { err(e); } };
  return (
    <div>
      <Notice msg={msg} onClose={() => setMsg(null)} />
      <div style={{ background: '#f9f9f9', padding: '12px', borderRadius: '6px', marginBottom: '12px' }}>
        <b>Proses penyusutan</b>
        <p style={{ fontSize: '13px', color: '#666', margin: '4px 0' }}>Memproses seluruh bulan yang belum disusutkan sampai periode yang dipilih (maks. 60 bulan per proses). Satu jurnal per periode: Dr Beban Penyusutan / Cr Akumulasi per kategori.</p>
        <div style={{ display: 'flex', gap: '10px', alignItems: 'flex-end' }}>
          <label style={{ fontSize: '12px', color: '#555' }}>Sampai periode<br /><input type="month" value={through} onChange={(e) => setThrough(e.target.value)} style={{ padding: '6px' }} data-testid="dr-through" /></label>
          <button onClick={preview} style={btn('#17a2b8')} data-testid="dr-preview">Pratinjau</button>
          {MGR.includes(role) && <button onClick={runIt} style={btn('#28a745')} data-testid="dr-run">Posting penyusutan</button>}
        </div>
        {prev && (
          <div data-testid="dr-preview-result" style={{ marginTop: '10px' }}>
            {prev.periods.length === 0 && <p style={{ color: '#155724' }}>✔ Tidak ada penyusutan yang tertunda sampai {prev.through}.</p>}
            {prev.periods.map((p) => (
              <div key={p.period} style={{ marginBottom: '8px' }}>
                <b>{p.period}</b> — total {rp(p.total)} {p.closed && <span style={{ color: '#a71d2a' }}>(periode ditutup — tidak dapat diposting)</span>}
                <table style={tableStyle}><tbody>{p.items.map((i) => <tr key={i.assetId}><td style={cell}>{i.assetNumber} {i.name}</td><td style={cell}>{i.category}</td><td style={{ ...cell, textAlign: 'right' }}>{fmtN(i.amount)}</td></tr>)}</tbody></table>
              </div>
            ))}
          </div>
        )}
        {res && (
          <div data-testid="dr-run-result" style={{ marginTop: '10px' }}>
            <p>Diposting <b data-testid="dr-posted">{res.posted}</b> entri · total <b>{rp(res.total)}</b></p>
            {(res.skipped || []).length > 0 && <ul style={{ color: '#856404', fontSize: '12px' }}>{res.skipped.map((s, i) => <li key={i}>{s}</li>)}</ul>}
          </div>
        )}
      </div>
      <div style={{ display: 'flex', gap: '10px', alignItems: 'flex-end', marginBottom: '8px' }}>
        <label style={{ fontSize: '12px', color: '#555' }}>Riwayat periode<br /><input type="month" value={period} onChange={(e) => setPeriod(e.target.value)} style={{ padding: '6px' }} data-testid="dh-period" /></label>
        <button onClick={loadHist} style={btn('#17a2b8')} data-testid="dh-load">Tampilkan</button>
      </div>
      {hist && (
        <table style={tableStyle} data-testid="dh-result">
          <thead><tr>{['Periode', 'Aset', 'Kategori', 'Penyusutan', 'Akumulasi', 'Nilai buku', 'Jurnal'].map((h) => <th key={h} style={headCell}>{h}</th>)}</tr></thead>
          <tbody>{hist.map((d) => <tr key={d.id}><td style={cell}>{d.period}</td><td style={cell}>{d.assetNumber} {d.assetName}</td><td style={cell}>{d.categoryName}</td><td style={{ ...cell, textAlign: 'right' }}>{fmtN(d.amount)}</td><td style={{ ...cell, textAlign: 'right' }}>{fmtN(d.accumulated)}</td><td style={{ ...cell, textAlign: 'right' }}>{fmtN(d.bookValue)}</td><td style={cell}>{d.journalNumber}</td></tr>)}
            {hist.length === 0 && <tr><td colSpan={7} style={{ ...cell, textAlign: 'center', color: '#888' }}>Belum ada penyusutan pada periode ini.</td></tr>}</tbody>
        </table>
      )}
    </div>
  );
}

/* -------------------------------- Kategori -------------------------------- */
function Categories({ role }) {
  const list = useData('/finance/asset-categories');
  const accts = useAccounts();
  const [form, setForm] = useState(null);
  const [msg, setMsg] = useState(null);
  const isMgr = MGR.includes(role);
  const err = (e) => setMsg({ type: 'err', text: e.message || e });
  const seed = async () => { try { const r = await api.post('/finance/asset-categories/seed', {}); setMsg({ type: 'ok', text: `${r.created ?? ''} kategori contoh dibuat.` }); await list.reload(); } catch (e) { err(e); } };
  return (
    <div>
      <Notice msg={msg} onClose={() => setMsg(null)} />
      {isMgr && <div style={{ marginBottom: '10px' }}><button onClick={() => setForm({})} style={btn('#28a745')} data-testid="ac-new">+ Kategori</button>{ADMIN.includes(role) && list.data.length === 0 && <button onClick={seed} style={btn('#6f42c1')} data-testid="ac-seed">Isi kategori contoh</button>}</div>}
      <table style={tableStyle}>
        <thead><tr>{['Kode', 'Nama', 'Masa manfaat', 'Metode', 'Akun aset', 'Akun akumulasi', 'Akun beban', 'Aktif', ''].map((h) => <th key={h} style={headCell}>{h}</th>)}</tr></thead>
        <tbody>
          {list.data.map((c) => (
            <tr key={c.id} data-testid={`acat-row-${c.code}`} style={{ opacity: c.active === false ? 0.5 : 1 }}>
              <td style={cell}><b>{c.code}</b></td><td style={cell}>{c.name}</td><td style={cell}>{c.usefulLifeMonths} bln</td><td style={cell}>{METHOD[c.method]}</td><td style={cell}>{c.assetAccount}</td><td style={cell}>{c.accumAccount}</td><td style={cell}>{c.expenseAccount}</td><td style={cell}>{c.active === false ? 'Tidak' : 'Ya'}</td>
              <td style={cell}>{isMgr && <><button onClick={() => setForm({ cat: c })} style={btn('#17a2b8')}>Ubah</button><button onClick={async () => { if (window.confirm('Hapus kategori?')) { try { await api.del(`/finance/asset-categories/${c.id}`); await list.reload(); } catch (e) { err(e); } } }} style={btn('#6c757d')}>Hapus</button></>}</td>
            </tr>
          ))}
          {list.data.length === 0 && <tr><td colSpan={9} style={{ ...cell, textAlign: 'center', color: '#888' }}>Belum ada kategori aset.</td></tr>}
        </tbody>
      </table>
      {form && <CatForm cat={form.cat} accounts={accts.active} onClose={() => setForm(null)} onError={err} onSaved={async () => { setForm(null); setMsg({ type: 'ok', text: 'Kategori tersimpan.' }); await list.reload(); }} />}
    </div>
  );
}

function CatForm({ cat, accounts, onClose, onSaved, onError }) {
  const [f, setF] = useState({ code: cat?.code || '', name: cat?.name || '', usefulLifeMonths: cat?.usefulLifeMonths || 60, method: cat?.method || 'straight_line', salvagePct: cat?.salvagePct || 0, assetAccount: cat?.assetAccount || '', accumAccount: cat?.accumAccount || '', expenseAccount: cat?.expenseAccount || '', active: cat ? cat.active !== false : true });
  const [busy, setBusy] = useState(false);
  const save = async () => { setBusy(true); try { const b = { ...f, usefulLifeMonths: Math.trunc(num(f.usefulLifeMonths)), salvagePct: num(f.salvagePct) }; if (cat) await api.put(`/finance/asset-categories/${cat.id}`, b); else await api.post('/finance/asset-categories', b); await onSaved(); } catch (e) { onError(e); } finally { setBusy(false); } };
  return (
    <Modal title={cat ? `Ubah ${cat.code}` : 'Kategori aset baru'} onClose={onClose} width={860}>
      <Grid>
        <FormField label="Kode *" basis="16%"><input value={f.code} disabled={!!cat} maxLength={20} onChange={(e) => setF({ ...f, code: e.target.value.toUpperCase() })} style={inputStyle} data-testid="cf-code" /></FormField>
        <FormField label="Nama *" basis="30%"><input value={f.name} maxLength={80} onChange={(e) => setF({ ...f, name: e.target.value })} style={inputStyle} data-testid="cf-name" /></FormField>
        <FormField label="Masa manfaat (bln) *" basis="16%"><input type="number" min="1" value={f.usefulLifeMonths} onChange={(e) => setF({ ...f, usefulLifeMonths: e.target.value })} style={inputStyle} data-testid="cf-life" /></FormField>
        <FormField label="Metode *" basis="22%"><select value={f.method} onChange={(e) => setF({ ...f, method: e.target.value })} style={inputStyle} data-testid="cf-method">{Object.entries(METHOD).map(([k, v]) => <option key={k} value={k}>{v}</option>)}</select></FormField>
        <FormField label="Residu (%)" basis="12%"><input type="number" min="0" max="100" step="any" value={f.salvagePct} onChange={(e) => setF({ ...f, salvagePct: e.target.value })} style={inputStyle} /></FormField>
        <FormField label="Akun aset *" basis="32%"><AccountSelect value={f.assetAccount} onChange={(v) => setF({ ...f, assetAccount: v })} accounts={accounts} types={['asset']} testid="cf-asset" style={{ width: '100%' }} /></FormField>
        <FormField label="Akun akumulasi *" basis="32%"><AccountSelect value={f.accumAccount} onChange={(v) => setF({ ...f, accumAccount: v })} accounts={accounts} types={['asset']} testid="cf-accum" style={{ width: '100%' }} /></FormField>
        <FormField label="Akun beban penyusutan *" basis="32%"><AccountSelect value={f.expenseAccount} onChange={(v) => setF({ ...f, expenseAccount: v })} accounts={accounts} types={['expense']} testid="cf-expense" style={{ width: '100%' }} /></FormField>
        {cat && <FormField label="Aktif" basis="10%"><select value={f.active ? '1' : '0'} onChange={(e) => setF({ ...f, active: e.target.value === '1' })} style={inputStyle}><option value="1">Ya</option><option value="0">Tidak</option></select></FormField>}
      </Grid>
      <button disabled={busy} onClick={save} style={btn('#28a745')} data-testid="cf-save">{busy ? 'Menyimpan…' : 'Simpan'}</button>
    </Modal>
  );
}

/* --------------------------- Laporan mutasi & rekonsiliasi --------------------------- */
function Movement() {
  const [asOf, setAsOf] = useState(todayISO());
  const [reg, setReg] = useState(null);
  const [from, setFrom] = useState(yearStart());
  const [to, setTo] = useState(todayISO());
  const [mv, setMv] = useState(null);
  const [msg, setMsg] = useState(null);
  const err = (e) => setMsg({ type: 'err', text: e.message });
  const loadReg = async () => { try { setReg(await api.get(`/finance/assets/register?asOf=${asOf}`)); } catch (e) { err(e); } };
  const loadMv = async () => { try { setMv(await api.get(`/finance/assets/movement-report?from=${from}&to=${to}`)); } catch (e) { err(e); } };
  return (
    <div>
      <Notice msg={msg} onClose={() => setMsg(null)} />
      <h4 style={{ margin: '0 0 6px' }}>Register aset &amp; nilai buku</h4>
      <div style={{ display: 'flex', gap: '10px', alignItems: 'flex-end', marginBottom: '8px' }}>
        <label style={{ fontSize: '12px', color: '#555' }}>Per tanggal<br /><input type="date" value={asOf} onChange={(e) => setAsOf(e.target.value)} style={{ padding: '6px' }} data-testid="rg-asof" /></label>
        <button onClick={loadReg} style={btn('#17a2b8')} data-testid="rg-load">Tampilkan</button>
      </div>
      {reg && (
        <div data-testid="rg-result" style={{ marginBottom: '16px' }}>
          <p>Harga perolehan <b>{rp(reg.totals.cost)}</b> · akumulasi <b>{rp(reg.totals.accumulated)}</b> · nilai buku <b data-testid="rg-book">{rp(reg.totals.bookValue)}</b></p>
          <table style={tableStyle}>
            <thead><tr>{['No. aset', 'Nama', 'Kategori', 'Perolehan', 'Akumulasi', 'Nilai buku', 'Lokasi'].map((h) => <th key={h} style={headCell}>{h}</th>)}</tr></thead>
            <tbody>{reg.rows.map((r) => <tr key={r.id}><td style={cell}>{r.assetNumber}</td><td style={cell}>{r.name}</td><td style={cell}>{r.category}</td><td style={{ ...cell, textAlign: 'right' }}>{fmtN(r.cost)}</td><td style={{ ...cell, textAlign: 'right' }}>{fmtN(r.accumulated)}</td><td style={{ ...cell, textAlign: 'right' }}>{fmtN(r.bookValue)}</td><td style={cell}>{r.location || '-'}</td></tr>)}</tbody>
          </table>
        </div>
      )}
      <h4 style={{ margin: '8px 0 6px' }}>Laporan mutasi aset per kategori</h4>
      <RangeBar from={from} to={to} setFrom={setFrom} setTo={setTo} onLoad={loadMv} testid="mv" />
      {mv && (
        <table style={tableStyle} data-testid="mv-result">
          <thead><tr>{['Kategori', 'Perolehan awal', 'Penambahan', 'Pelepasan', 'Perolehan akhir', 'Akum. awal', 'Penyusutan', 'Akum. pelepasan', 'Akum. akhir', 'Nilai buku akhir'].map((h) => <th key={h} style={headCell}>{h}</th>)}</tr></thead>
          <tbody>
            {mv.rows.map((r) => <tr key={r.category}><td style={cell}>{r.category}</td>{['openingCost', 'additions', 'disposals', 'closingCost', 'openingAccum', 'depreciation', 'disposalAccum', 'closingAccum', 'closingBook'].map((k) => <td key={k} style={{ ...cell, textAlign: 'right' }}>{fmtN(r[k])}</td>)}</tr>)}
            <tr style={{ background: '#f6f6f6', fontWeight: 600 }}><td style={cell}>Total</td>{['openingCost', 'additions', 'disposals', 'closingCost', 'openingAccum', 'depreciation', 'disposalAccum', 'closingAccum', 'closingBook'].map((k) => <td key={k} style={{ ...cell, textAlign: 'right' }}>{fmtN(mv.totals[k])}</td>)}</tr>
          </tbody>
        </table>
      )}
    </div>
  );
}

function Reconciliation() {
  const [asOf, setAsOf] = useState(todayISO());
  const [data, setData] = useState(null);
  const [due, setDue] = useState(null);
  const [msg, setMsg] = useState(null);
  const err = (e) => setMsg({ type: 'err', text: e.message });
  const load = async () => { try { setData(await api.get(`/finance/assets/reconciliation?asOf=${asOf}`)); setDue(await api.get('/finance/assets/maintenance-due?days=30')); } catch (e) { err(e); } };
  return (
    <div>
      <Notice msg={msg} onClose={() => setMsg(null)} />
      <div style={{ display: 'flex', gap: '10px', alignItems: 'flex-end', marginBottom: '10px' }}>
        <label style={{ fontSize: '12px', color: '#555' }}>Per tanggal<br /><input type="date" value={asOf} onChange={(e) => setAsOf(e.target.value)} style={{ padding: '6px' }} data-testid="ar-asof" /></label>
        <button onClick={load} style={btn('#17a2b8')} data-testid="ar-load">Rekonsiliasi</button>
      </div>
      {data && (
        <div data-testid="ar-result">
          <p style={{ color: data.ok ? '#155724' : '#a71d2a' }} data-testid="ar-ok">{data.ok ? '✔ Register aset sesuai dengan saldo GL' : '⚠ Ada selisih antara register aset dan GL'}</p>
          <table style={tableStyle}>
            <thead><tr>{['Akun GL', 'Register aset', 'Saldo GL', 'Selisih', ''].map((h) => <th key={h} style={headCell}>{h}</th>)}</tr></thead>
            <tbody>{data.rows.map((r) => <tr key={r.account}><td style={cell}>{r.account} — {r.name}</td><td style={{ ...cell, textAlign: 'right' }}>{fmtN(r.register)}</td><td style={{ ...cell, textAlign: 'right' }}>{fmtN(r.gl)}</td><td style={{ ...cell, textAlign: 'right', color: r.ok ? '#155724' : '#a71d2a' }}>{fmtN(r.difference)}</td><td style={cell}>{r.ok ? '✔' : '✗'}</td></tr>)}</tbody>
          </table>
        </div>
      )}
      {due && (
        <div style={{ marginTop: '14px' }}>
          <h4 style={{ margin: '0 0 4px' }}>Perawatan jatuh tempo (30 hari)</h4>
          <table style={tableStyle}>
            <thead><tr>{['No. aset', 'Nama', 'Lokasi / pemegang', 'Jadwal', ''].map((h) => <th key={h} style={headCell}>{h}</th>)}</tr></thead>
            <tbody>{due.map((d) => <tr key={d.id} style={{ background: d.overdue ? '#fff7f0' : undefined }}><td style={cell}>{d.assetNumber}</td><td style={cell}>{d.name}</td><td style={cell}>{d.location || '-'} / {d.custodian || '-'}</td><td style={cell}>{fmtDate(d.dueDate)}</td><td style={cell}>{d.overdue ? 'terlambat' : ''}</td></tr>)}
              {due.length === 0 && <tr><td colSpan={5} style={{ ...cell, textAlign: 'center', color: '#888' }}>Tidak ada jadwal perawatan jatuh tempo.</td></tr>}</tbody>
          </table>
        </div>
      )}
    </div>
  );
}
