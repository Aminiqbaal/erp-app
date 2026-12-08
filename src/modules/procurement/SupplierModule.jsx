import React, { useState, useEffect } from 'react';
import { api } from '../../api';
import { TabBar } from '../../components/hrShared';
import {
  useData, PStatus, Notice, Modal, KV, Grid, FormField, ApprovalPanel, HistoryTable, btn, inputStyle, rupiah, fmtDate, fmtTime,
  cell, headCell, tableStyle, normRole, todayISO,
} from './procShared';

const DOC_TYPES = ['NPWP', 'NIB', 'SIUP', 'Akta Pendirian', 'SK Kemenkumham', 'SPPKP', 'Surat Domisili', 'KTP Direksi', 'Sertifikat ISO', 'Lainnya'];
const emptyForm = () => ({
  name: '', legalName: '', supplierType: 'goods', category: '', npwp: '', isPkp: false, address: '', city: '', province: '', country: 'Indonesia',
  phone: '', email: '', website: '', paymentTermDays: 30, source: 'procurement_proposal', notes: '',
  contacts: [{ name: '', position: '', phone: '', email: '' }], bankAccounts: [{ bankName: '', accountNumber: '', accountName: '', branch: '' }],
});

export default function SupplierModule({ role }) {
  const r = normRole(role);
  const sups = useData('/suppliers');
  const [msg, setMsg] = useState(null);
  const [showForm, setShowForm] = useState(false);
  const [editing, setEditing] = useState(null);
  const [form, setForm] = useState(emptyForm());
  const [saving, setSaving] = useState(false);
  const [detail, setDetail] = useState(null);
  const [filter, setFilter] = useState('');
  const [search, setSearch] = useState('');
  const ok = (text) => setMsg({ type: 'ok', text });
  const err = (text) => setMsg({ type: 'err', text });

  const openNew = () => { setEditing(null); setForm(emptyForm()); setShowForm(true); setMsg(null); };
  const openEdit = (s) => {
    setEditing(s.id);
    setForm({ ...emptyForm(), ...s, contacts: s.contacts?.length ? s.contacts : emptyForm().contacts, bankAccounts: s.bankAccounts?.length ? s.bankAccounts : emptyForm().bankAccounts });
    setShowForm(true); setDetail(null); setMsg(null);
  };
  const reloadDetail = async (id, text) => {
    await sups.reload();
    try { setDetail(await api.get(`/suppliers/${id}`)); } catch { setDetail(null); }
    if (text) ok(text);
  };
  const save = async () => {
    setSaving(true); setMsg(null);
    try {
      const body = { ...form, paymentTermDays: Number(form.paymentTermDays) };
      const saved = editing ? await api.put(`/suppliers/${editing}`, body) : await api.post('/suppliers', body);
      await sups.reload(); setShowForm(false); setDetail(saved);
      ok(`Supplier ${saved.code} tersimpan (${saved.status}).`);
    } catch (e) { err(e.message); } finally { setSaving(false); }
  };
  const setList = (key, i, patch) => setForm({ ...form, [key]: form[key].map((x, idx) => (idx === i ? { ...x, ...patch } : x)) });

  const rows = sups.data.filter((s) => (!filter || s.status === filter) && (!search || `${s.code} ${s.name} ${s.npwp}`.toLowerCase().includes(search.toLowerCase())));

  return (
    <div>
      <h2 style={{ marginTop: 0 }}>🏭 Master Supplier</h2>
      <p style={{ color: '#666' }}>Pendaftaran, pemeriksaan dokumen legal, kualifikasi, serta evaluasi kinerja supplier. Hanya supplier berstatus <b>Aktif</b> yang dapat dipakai pada RFQ dan PO.</p>
      <Notice msg={msg} onClose={() => setMsg(null)} />
      {sups.error && <Notice msg={{ type: 'err', text: sups.error }} onClose={() => {}} />}

      {!showForm && (
        <div style={{ display: 'flex', gap: '8px', flexWrap: 'wrap', marginBottom: '10px' }}>
          <button onClick={openNew} style={btn('#28a745')} data-testid="new-supplier">+ Supplier baru</button>
          <select value={filter} onChange={(e) => setFilter(e.target.value)} style={{ padding: '6px' }}>
            <option value="">Semua status</option>
            {['draft', 'in_review', 'pending_approval', 'active', 'blocked', 'inactive', 'revision', 'rejected'].map((s) => <option key={s} value={s}>{s}</option>)}
          </select>
          <input placeholder="Cari kode / nama / NPWP" value={search} onChange={(e) => setSearch(e.target.value)} style={{ padding: '6px', minWidth: '220px' }} />
        </div>
      )}

      {showForm && (
        <div style={{ background: '#f9f9f9', padding: '16px', border: '1px solid #ddd', borderRadius: '8px', marginBottom: '16px' }}>
          <h3 style={{ marginTop: 0 }}>{editing ? 'Ubah supplier' : 'Supplier baru'}</h3>
          <Grid>
            <FormField label="Nama supplier *"><input value={form.name} onChange={(e) => setForm({ ...form, name: e.target.value })} style={inputStyle} data-testid="sup-name" /></FormField>
            <FormField label="Nama legal"><input value={form.legalName} onChange={(e) => setForm({ ...form, legalName: e.target.value })} style={inputStyle} /></FormField>
            <FormField label="Jenis">
              <select value={form.supplierType} onChange={(e) => setForm({ ...form, supplierType: e.target.value })} style={inputStyle}>
                <option value="goods">Barang</option><option value="services">Jasa</option><option value="both">Barang & Jasa</option>
              </select>
            </FormField>
            <FormField label="Kategori"><input value={form.category} onChange={(e) => setForm({ ...form, category: e.target.value })} style={inputStyle} /></FormField>
            <FormField label="NPWP (15/16 digit)"><input value={form.npwp} onChange={(e) => setForm({ ...form, npwp: e.target.value })} style={inputStyle} data-testid="sup-npwp" /></FormField>
            <FormField label="Termin pembayaran bawaan (hari)"><input type="number" min="0" max="365" value={form.paymentTermDays} onChange={(e) => setForm({ ...form, paymentTermDays: e.target.value })} style={inputStyle} /></FormField>
            <FormField label="Sumber pendaftaran">
              <select value={form.source} onChange={(e) => setForm({ ...form, source: e.target.value })} style={inputStyle}>
                <option value="procurement_proposal">Diusulkan procurement</option><option value="self_registration">Pendaftaran mandiri supplier</option>
              </select>
            </FormField>
            <FormField label="PKP (kena PPN)"><label><input type="checkbox" checked={!!form.isPkp} onChange={(e) => setForm({ ...form, isPkp: e.target.checked })} /> Supplier adalah PKP</label></FormField>
            <FormField label="Alamat *" basis="100%"><input value={form.address} onChange={(e) => setForm({ ...form, address: e.target.value })} style={inputStyle} data-testid="sup-address" /></FormField>
            <FormField label="Kota"><input value={form.city} onChange={(e) => setForm({ ...form, city: e.target.value })} style={inputStyle} /></FormField>
            <FormField label="Provinsi"><input value={form.province} onChange={(e) => setForm({ ...form, province: e.target.value })} style={inputStyle} /></FormField>
            <FormField label="Negara"><input value={form.country} onChange={(e) => setForm({ ...form, country: e.target.value })} style={inputStyle} /></FormField>
            <FormField label="Telepon"><input value={form.phone} onChange={(e) => setForm({ ...form, phone: e.target.value })} style={inputStyle} /></FormField>
            <FormField label="Email"><input value={form.email} onChange={(e) => setForm({ ...form, email: e.target.value })} style={inputStyle} /></FormField>
            <FormField label="Website"><input value={form.website} onChange={(e) => setForm({ ...form, website: e.target.value })} style={inputStyle} /></FormField>
          </Grid>
          <h4 style={{ marginBottom: '4px' }}>Kontak</h4>
          {form.contacts.map((c, i) => (
            <Grid key={i}>
              {['name', 'position', 'phone', 'email'].map((k) => (
                <FormField key={k} label={{ name: 'Nama', position: 'Jabatan', phone: 'Telepon', email: 'Email' }[k]} basis="22%">
                  <input value={c[k]} onChange={(e) => setList('contacts', i, { [k]: e.target.value })} style={inputStyle} data-testid={`contact-${k}-${i}`} />
                </FormField>
              ))}
              <button onClick={() => setForm({ ...form, contacts: form.contacts.filter((_, x) => x !== i) })} style={{ ...btn('#dc3545'), alignSelf: 'flex-end' }}>Hapus</button>
            </Grid>
          ))}
          <button onClick={() => setForm({ ...form, contacts: [...form.contacts, { name: '', position: '', phone: '', email: '' }] })} style={btn('#17a2b8')}>+ Kontak</button>
          <h4 style={{ marginBottom: '4px' }}>Rekening bank</h4>
          {form.bankAccounts.map((b, i) => (
            <Grid key={i}>
              {['bankName', 'accountNumber', 'accountName', 'branch'].map((k) => (
                <FormField key={k} label={{ bankName: 'Bank', accountNumber: 'No. rekening', accountName: 'Atas nama', branch: 'Cabang' }[k]} basis="22%">
                  <input value={b[k]} onChange={(e) => setList('bankAccounts', i, { [k]: e.target.value })} style={inputStyle} data-testid={`bank-${k}-${i}`} />
                </FormField>
              ))}
              <button onClick={() => setForm({ ...form, bankAccounts: form.bankAccounts.filter((_, x) => x !== i) })} style={{ ...btn('#dc3545'), alignSelf: 'flex-end' }}>Hapus</button>
            </Grid>
          ))}
          <button onClick={() => setForm({ ...form, bankAccounts: [...form.bankAccounts, { bankName: '', accountNumber: '', accountName: '', branch: '' }] })} style={btn('#17a2b8')}>+ Rekening</button>
          <FormField label="Catatan" basis="100%"><input value={form.notes} onChange={(e) => setForm({ ...form, notes: e.target.value })} style={inputStyle} /></FormField>
          <div style={{ marginTop: '12px' }}>
            <button disabled={saving} onClick={save} style={btn('#007bff')} data-testid="save-supplier">{saving ? 'Menyimpan…' : 'Simpan'}</button>
            <button onClick={() => setShowForm(false)} style={btn('#6c757d')}>Batal</button>
          </div>
        </div>
      )}

      {sups.loading ? <p>Memuat…</p> : (
        <div style={{ overflowX: 'auto' }}>
          <table style={tableStyle}>
            <thead><tr>{['Kode', 'Nama', 'Jenis', 'NPWP', 'Termin', 'Status', 'Evaluasi berikutnya', ''].map((h) => <th key={h} style={headCell}>{h}</th>)}</tr></thead>
            <tbody>
              {rows.map((s) => (
                <tr key={s.id} data-testid={`sup-row-${s.code}`}>
                  <td style={cell}><b>{s.code}</b></td><td style={cell}>{s.name}</td>
                  <td style={cell}>{{ goods: 'Barang', services: 'Jasa', both: 'Barang & Jasa' }[s.supplierType]}</td>
                  <td style={cell}>{s.npwp || '-'}</td><td style={cell}>Net {s.paymentTermDays}</td>
                  <td style={cell}><PStatus status={s.status} /></td>
                  <td style={cell}>{s.nextEvaluationDue ? <span style={{ color: s.nextEvaluationDue < todayISO() ? '#a71d2a' : '#333' }}>{fmtDate(s.nextEvaluationDue)}</span> : '-'}</td>
                  <td style={cell}><button onClick={() => reloadDetail(s.id)} style={btn('#17a2b8')}>Rincian</button></td>
                </tr>
              ))}
              {rows.length === 0 && <tr><td colSpan={8} style={{ ...cell, textAlign: 'center', color: '#888' }}>Belum ada supplier.</td></tr>}
            </tbody>
          </table>
        </div>
      )}

      {detail && <SupplierDetail s={detail} role={r} onClose={() => setDetail(null)} onEdit={() => openEdit(detail)} onChanged={(t) => reloadDetail(detail.id, t)} onError={err} onDeleted={async () => { await sups.reload(); setDetail(null); ok('Supplier dihapus.'); }} />}
    </div>
  );
}

function SupplierDetail({ s, role, onClose, onEdit, onChanged, onError, onDeleted }) {
  const [tab, setTab] = useState('info');
  const [busy, setBusy] = useState(false);
  const priv = ['manager', 'admin', 'super_admin'].includes(role);
  const run = async (fn, text) => { setBusy(true); try { await fn(); await onChanged(text); } catch (e) { onError(e.message); } finally { setBusy(false); } };
  const today = todayISO();
  const post = (path, body, text) => run(() => api.post(`/suppliers/${s.id}${path}`, body), text);
  const editable = ['draft', 'revision', 'rejected'].includes(s.status) || (s.status === 'active' && ['admin', 'super_admin'].includes(role));
  const tabs = [['info', 'Profil'], ['docs', `Dokumen (${(s.documents || []).length})`], ['perf', 'Performa & evaluasi'], ['complaints', `Komplain (${(s.complaints || []).length})`]];

  return (
    <Modal title={`${s.code} — ${s.name}`} onClose={onClose}>
      <div style={{ marginBottom: '8px' }}><PStatus status={s.status} /> {s.statusNote ? <span style={{ fontSize: '12px', color: '#777' }}>({s.statusNote})</span> : null}</div>
      <TabBar tabs={tabs} value={tab} onChange={setTab} />

      {tab === 'info' && (
        <>
          <Grid>
            <KV label="Nama legal">{s.legalName}</KV><KV label="Jenis">{s.supplierType}</KV><KV label="Kategori">{s.category}</KV>
            <KV label="NPWP">{s.npwp}</KV><KV label="PKP">{s.isPkp ? 'Ya' : 'Tidak'}</KV><KV label="Termin">Net {s.paymentTermDays} hari</KV>
            <KV label="Alamat">{[s.address, s.city, s.province, s.country].filter(Boolean).join(', ')}</KV>
            <KV label="Telepon">{s.phone}</KV><KV label="Email">{s.email}</KV><KV label="Sumber">{s.source === 'self_registration' ? 'Pendaftaran mandiri' : 'Diusulkan procurement'}</KV>
          </Grid>
          <b>Kontak</b>
          <table style={{ ...tableStyle, marginBottom: '8px' }}><tbody>{(s.contacts || []).map((c, i) => <tr key={i}><td style={cell}>{c.name}</td><td style={cell}>{c.position}</td><td style={cell}>{c.phone}</td><td style={cell}>{c.email}</td></tr>)}</tbody></table>
          <b>Rekening bank</b>
          <table style={tableStyle}><tbody>{(s.bankAccounts || []).map((b, i) => <tr key={i}><td style={cell}>{b.bankName}</td><td style={cell}>{b.accountNumber}</td><td style={cell}>{b.accountName}</td><td style={cell}>{b.branch}</td></tr>)}</tbody></table>
          {s.qualification && <p style={{ fontSize: '13px' }}>Kualifikasi: skor <b>{s.qualification.score}</b> oleh {s.qualification.reviewedBy} ({fmtTime(s.qualification.reviewedAt)}) — {s.qualification.note || 'tanpa catatan'}</p>}

          <div style={{ margin: '12px 0' }}>
            {editable && <button onClick={onEdit} style={btn('#007bff')}>Ubah data</button>}
            {['draft', 'revision'].includes(s.status) && <button disabled={busy} onClick={() => post('/submit', {}, 'Supplier diajukan untuk pemeriksaan dokumen.')} style={btn('#28a745')} data-testid="submit-supplier">Ajukan pemeriksaan dokumen</button>}
            {['draft', 'rejected'].includes(s.status) && <button disabled={busy} onClick={async () => { if (window.confirm('Hapus supplier ini?')) { try { await api.del(`/suppliers/${s.id}`); await onDeleted(); } catch (e) { onError(e.message); } } }} style={btn('#dc3545')}>Hapus</button>}
          </div>
          {s.status === 'in_review' && priv && <ReviewBox onSubmit={(b) => post('/complete-review', b, 'Pemeriksaan selesai; supplier masuk approval kualifikasi.')} busy={busy} />}
          {s.status === 'in_review' && !priv && <p style={{ color: '#777' }}>Menunggu tim terkait (Manager/Admin) memverifikasi dokumen.</p>}
          <ApprovalPanel type="supplier" doc={s} role={role} onDone={onChanged} onError={onError} />
          {['active', 'blocked', 'inactive'].includes(s.status) && priv && (
            <div style={{ margin: '10px 0' }}>
              {s.status === 'active' && <button disabled={busy} onClick={() => { const n = window.prompt('Alasan memblokir (wajib):'); if (n && n.trim()) post('/status', { status: 'blocked', note: n }, 'Supplier diblokir.'); }} style={btn('#dc3545')}>Blokir</button>}
              {s.status === 'active' && <button disabled={busy} onClick={() => { const n = window.prompt('Alasan menonaktifkan (wajib):'); if (n && n.trim()) post('/status', { status: 'inactive', note: n }, 'Supplier dinonaktifkan.'); }} style={btn('#6c757d')}>Nonaktifkan</button>}
              {s.status !== 'active' && <button disabled={busy} onClick={() => { const n = window.prompt('Alasan mengaktifkan kembali (wajib):'); if (n && n.trim()) post('/status', { status: 'active', note: n }, 'Supplier diaktifkan kembali.'); }} style={btn('#28a745')}>Aktifkan kembali</button>}
            </div>
          )}
          <HistoryTable history={s.history} />
        </>
      )}

      {tab === 'docs' && <DocsTab s={s} priv={priv} today={today} post={post} run={run} busy={busy} />}
      {tab === 'perf' && <PerfTab s={s} post={post} busy={busy} onError={onError} />}
      {tab === 'complaints' && <ComplaintsTab s={s} post={post} busy={busy} />}
    </Modal>
  );
}

function ReviewBox({ onSubmit, busy }) {
  const [score, setScore] = useState(80);
  const [note, setNote] = useState('');
  return (
    <div style={{ background: '#f3f8ff', padding: '10px', borderRadius: '6px', margin: '8px 0' }}>
      <b>Selesaikan pemeriksaan & ajukan kualifikasi</b>
      <Grid>
        <FormField label="Skor kualifikasi (0-100)" basis="20%"><input type="number" min="0" max="100" value={score} onChange={(e) => setScore(e.target.value)} style={inputStyle} /></FormField>
        <FormField label="Catatan" basis="60%"><input value={note} onChange={(e) => setNote(e.target.value)} style={inputStyle} /></FormField>
      </Grid>
      <button disabled={busy} onClick={() => onSubmit({ score: Number(score), note })} style={btn('#28a745')} data-testid="complete-review">Kirim ke approval</button>
    </div>
  );
}

function DocsTab({ s, priv, today, post, run, busy }) {
  const [d, setD] = useState({ type: 'NPWP', number: '', issuedDate: '', expiryDate: '', reference: '', note: '' });
  return (
    <div>
      <table style={tableStyle}>
        <thead><tr>{['Jenis', 'Nomor', 'Terbit', 'Kedaluwarsa', 'Referensi', 'Verifikasi', ''].map((h) => <th key={h} style={headCell}>{h}</th>)}</tr></thead>
        <tbody>
          {(s.documents || []).map((x) => (
            <tr key={x.id}>
              <td style={cell}>{x.type}</td><td style={cell}>{x.number || '-'}</td><td style={cell}>{fmtDate(x.issuedDate)}</td>
              <td style={{ ...cell, color: x.expiryDate && x.expiryDate < today ? '#a71d2a' : '#333' }}>{x.expiryDate ? `${fmtDate(x.expiryDate)}${x.expiryDate < today ? ' (kedaluwarsa)' : ''}` : '-'}</td>
              <td style={cell}>{x.reference || '-'}</td>
              <td style={cell}>{x.verified ? <PStatus status="matched" /> : <PStatus status="pending" />}{x.verifiedBy ? <div style={{ fontSize: '11px' }}>{x.verifiedBy}</div> : null}</td>
              <td style={cell}>
                {priv && <button disabled={busy} onClick={() => post(`/documents/${x.id}/verify`, { verified: !x.verified, note: '' }, x.verified ? 'Verifikasi dicabut.' : 'Dokumen terverifikasi.')} style={btn(x.verified ? '#6c757d' : '#28a745')} data-testid={`verify-${x.type}`}>{x.verified ? 'Cabut' : 'Verifikasi'}</button>}
                {s.status !== 'pending_approval' && <button disabled={busy} onClick={() => run(() => api.del(`/suppliers/${s.id}/documents/${x.id}`), 'Dokumen dihapus.')} style={btn('#dc3545')}>Hapus</button>}
              </td>
            </tr>
          ))}
          {(s.documents || []).length === 0 && <tr><td colSpan={7} style={{ ...cell, color: '#888', textAlign: 'center' }}>Belum ada dokumen.</td></tr>}
        </tbody>
      </table>
      {s.status !== 'pending_approval' && (
        <div style={{ background: '#f9f9f9', padding: '10px', marginTop: '10px', borderRadius: '6px' }}>
          <b>Tambah dokumen legal</b>
          <Grid>
            <FormField label="Jenis" basis="20%"><input list="doc-types" value={d.type} onChange={(e) => setD({ ...d, type: e.target.value })} style={inputStyle} data-testid="doc-type" /><datalist id="doc-types">{DOC_TYPES.map((t) => <option key={t} value={t} />)}</datalist></FormField>
            <FormField label="Nomor" basis="20%"><input value={d.number} onChange={(e) => setD({ ...d, number: e.target.value })} style={inputStyle} /></FormField>
            <FormField label="Tgl terbit" basis="15%"><input type="date" value={d.issuedDate} onChange={(e) => setD({ ...d, issuedDate: e.target.value })} style={inputStyle} /></FormField>
            <FormField label="Tgl kedaluwarsa" basis="15%"><input type="date" value={d.expiryDate} onChange={(e) => setD({ ...d, expiryDate: e.target.value })} style={inputStyle} /></FormField>
            <FormField label="Referensi/arsip (tautan atau lokasi)" basis="100%"><input value={d.reference} onChange={(e) => setD({ ...d, reference: e.target.value })} style={inputStyle} /></FormField>
          </Grid>
          <button disabled={busy} onClick={() => post('/documents', d, 'Dokumen ditambahkan.')} style={btn('#17a2b8')} data-testid="add-doc">+ Tambah dokumen</button>
        </div>
      )}
    </div>
  );
}

function PerfTab({ s, post, busy, onError }) {
  const [perf, setPerf] = useState(null);
  const [ev, setEv] = useState({ period: `${new Date().getFullYear()}-S${new Date().getMonth() < 6 ? 1 : 2}`, qualityScore: 4, deliveryScore: 4, priceScore: 4, serviceScore: 4, notes: '', statusAfter: '' });
  useEffect(() => {
    api.get(`/suppliers/${s.id}/performance`).then(setPerf).catch((e) => onError(e.message));   // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [s.id, s.evaluations?.length, s.complaints?.length]);
  const pct = (v) => (v === null || v === undefined ? 'n/a' : `${v}%`);
  const evaluable = ['active', 'blocked', 'inactive'].includes(s.status);
  return (
    <div>
      {perf && (
        <>
          <Grid>
            <KV label="Skor performa"><b style={{ fontSize: '20px' }}>{perf.performanceScore}</b> (grade {perf.grade})</KV>
            <KV label="Jumlah PO / nilai">{perf.poCount} PO · {rupiah(perf.poValue)}</KV>
            <KV label="Ketepatan pengiriman">{pct(perf.onTimeRate)} <span style={{ fontSize: '11px', color: '#777' }}>({perf.onTimeSample} penerimaan)</span></KV>
            <KV label="Kualitas (lolos periksa)">{pct(perf.qualityRate)}</KV><KV label="Pemenuhan qty PO">{pct(perf.fulfillmentRate)}</KV>
            <KV label="Komplain">{perf.complaintsOpen} terbuka / {perf.complaintsTotal} total</KV>
            <KV label="Evaluasi berikutnya"><span style={{ color: perf.evaluationOverdue ? '#a71d2a' : '#333' }}>{perf.nextEvaluationDue ? fmtDate(perf.nextEvaluationDue) : '-'}{perf.evaluationOverdue ? ' (terlambat)' : ''}</span></KV>
          </Grid>
        </>
      )}
      <b>Riwayat evaluasi berkala</b>
      <table style={{ ...tableStyle, marginBottom: '10px' }}>
        <thead><tr>{['Periode', 'Kualitas', 'Pengiriman', 'Harga', 'Layanan', 'Skor (1-5)', 'Evaluator', 'Catatan'].map((h) => <th key={h} style={headCell}>{h}</th>)}</tr></thead>
        <tbody>
          {(s.evaluations || []).map((e) => <tr key={e.id}><td style={cell}>{e.period}</td><td style={cell}>{e.qualityScore}</td><td style={cell}>{e.deliveryScore}</td><td style={cell}>{e.priceScore}</td><td style={cell}>{e.serviceScore}</td><td style={cell}><b>{e.overall}</b></td><td style={cell}>{e.evaluatedBy}</td><td style={cell}>{e.notes}{e.statusAfter ? ` → ${e.statusAfter}` : ''}</td></tr>)}
          {!(s.evaluations || []).length && <tr><td colSpan={8} style={{ ...cell, color: '#888', textAlign: 'center' }}>Belum ada evaluasi.</td></tr>}
        </tbody>
      </table>
      {evaluable && (
        <div style={{ background: '#f9f9f9', padding: '10px', borderRadius: '6px' }}>
          <b>Evaluasi baru</b>
          <Grid>
            <FormField label="Periode" basis="14%"><input value={ev.period} onChange={(e) => setEv({ ...ev, period: e.target.value })} style={inputStyle} /></FormField>
            {[['qualityScore', 'Kualitas'], ['deliveryScore', 'Pengiriman'], ['priceScore', 'Harga'], ['serviceScore', 'Layanan']].map(([k, l]) => (
              <FormField key={k} label={`${l} (1-5)`} basis="12%"><input type="number" min="1" max="5" step="0.5" value={ev[k]} onChange={(e) => setEv({ ...ev, [k]: e.target.value })} style={inputStyle} data-testid={`ev-${k}`} /></FormField>
            ))}
            <FormField label="Status setelah evaluasi" basis="18%">
              <select value={ev.statusAfter} onChange={(e) => setEv({ ...ev, statusAfter: e.target.value })} style={inputStyle}>
                <option value="">Tidak berubah</option><option value="active">Aktif</option><option value="blocked">Blokir</option><option value="inactive">Nonaktif</option>
              </select>
            </FormField>
            <FormField label="Catatan" basis="100%"><input value={ev.notes} onChange={(e) => setEv({ ...ev, notes: e.target.value })} style={inputStyle} /></FormField>
          </Grid>
          <button disabled={busy} onClick={() => post('/evaluations', { ...ev, qualityScore: +ev.qualityScore, deliveryScore: +ev.deliveryScore, priceScore: +ev.priceScore, serviceScore: +ev.serviceScore }, 'Evaluasi tersimpan.')} style={btn('#28a745')} data-testid="save-eval">Simpan evaluasi</button>
        </div>
      )}
    </div>
  );
}

function ComplaintsTab({ s, post, busy }) {
  const [c, setC] = useState({ severity: 'medium', description: '' });
  return (
    <div>
      <table style={tableStyle}>
        <thead><tr>{['Tanggal', 'Tingkat', 'Deskripsi', 'PO', 'Status', ''].map((h) => <th key={h} style={headCell}>{h}</th>)}</tr></thead>
        <tbody>
          {(s.complaints || []).map((x) => (
            <tr key={x.id}>
              <td style={cell}>{fmtDate(x.date)}</td><td style={cell}>{x.severity}</td><td style={cell}>{x.description}{x.resolution ? <div style={{ fontSize: '11px', color: '#155724' }}>Penyelesaian: {x.resolution}</div> : null}</td>
              <td style={cell}>{x.poNumber || '-'}</td><td style={cell}><PStatus status={x.status === 'open' ? 'pending' : 'closed'} /></td>
              <td style={cell}>{x.status === 'open' && <button disabled={busy} onClick={() => { const n = window.prompt('Catatan penyelesaian:'); if (n && n.trim()) post(`/complaints/${x.id}/resolve`, { note: n }, 'Komplain diselesaikan.'); }} style={btn('#28a745')}>Selesaikan</button>}</td>
            </tr>
          ))}
          {!(s.complaints || []).length && <tr><td colSpan={6} style={{ ...cell, color: '#888', textAlign: 'center' }}>Belum ada komplain.</td></tr>}
        </tbody>
      </table>
      <div style={{ background: '#f9f9f9', padding: '10px', marginTop: '10px', borderRadius: '6px' }}>
        <b>Catat komplain</b>
        <Grid>
          <FormField label="Tingkat" basis="15%">
            <select value={c.severity} onChange={(e) => setC({ ...c, severity: e.target.value })} style={inputStyle}><option value="low">Rendah</option><option value="medium">Sedang</option><option value="high">Tinggi</option></select>
          </FormField>
          <FormField label="Deskripsi" basis="70%"><input value={c.description} onChange={(e) => setC({ ...c, description: e.target.value })} style={inputStyle} data-testid="complaint-desc" /></FormField>
        </Grid>
        <button disabled={busy} onClick={() => post('/complaints', c, 'Komplain dicatat.')} style={btn('#dc3545')} data-testid="add-complaint">Catat komplain</button>
      </div>
    </div>
  );
}
