import React, { useState } from 'react';
import { api } from '../../api';
import {
  useData, Notice, Modal, PStatus, FormField, Grid, KV, ApprovalPanel, HistoryTable, btn, inputStyle, cell, headCell, tableStyle, rupiah, normRole,
} from '../procurement/procShared';
import { FilterBar, matches } from './salesShared';

const STATUS = [['draft', 'Draft'], ['pending_approval', 'Menunggu approval'], ['active', 'Aktif'], ['blocked', 'Diblokir'], ['inactive', 'Nonaktif'], ['rejected', 'Ditolak'], ['revision', 'Perlu revisi']];
const blank = () => ({
  type: 'company', name: '', contactPerson: '', phone: '', email: '', address: '', city: '', npwp: '', taxStatus: '', paymentTermDays: 30, creditLimit: 0,
  region: '', segment: '', salesName: '', notes: '', shippingAddresses: [],
});
const blankShip = () => ({ label: '', recipient: '', phone: '', address: '', city: '', default: false });

// 4.1 Customer Management
export default function CustomerModule({ role }) {
  const r = normRole(role);
  const mgr = ['manager', 'admin', 'super_admin'].includes(r);
  const { data: customers, reload, loading } = useData('/customers');
  const [q, setQ] = useState('');
  const [st, setSt] = useState('');
  const [msg, setMsg] = useState(null);
  const [form, setForm] = useState(null); // {id?, ...}
  const [dups, setDups] = useState({ block: [], warn: [] });
  const [detail, setDetail] = useState(null);
  const [busy, setBusy] = useState(false);
  const ok = (text) => setMsg({ type: 'ok', text });
  const bad = (text) => setMsg({ type: 'err', text });

  const rows = customers.filter((c) => (!st || c.status === st) && matches(c, q, ['code', 'name', 'city', 'npwp', 'region', 'salesName']));

  const checkDup = async (f) => {
    if (!f.name.trim()) { setDups({ block: [], warn: [] }); return; }
    try { setDups(await api.post('/customers/check-duplicates', { id: f.id || '', name: f.name, npwp: f.npwp, email: f.email, phone: f.phone })); } catch { /* abaikan */ }
  };
  const open = (c) => {
    const f = c ? { ...blank(), ...c, paymentTermDays: c.paymentTermDays ?? 30, shippingAddresses: (c.shippingAddresses || []).map((a) => ({ ...blankShip(), ...a })) } : blank();
    setForm(f); setDups({ block: [], warn: [] });
  };
  const payload = (f) => ({
    type: f.type, name: f.name, contactPerson: f.contactPerson, phone: f.phone, email: f.email, address: f.address, city: f.city, npwp: f.npwp,
    taxStatus: f.taxStatus, paymentTermDays: Number(f.paymentTermDays || 0), creditLimit: Number(f.creditLimit || 0), region: f.region, segment: f.segment,
    salesName: f.salesName, notes: f.notes, shippingAddresses: f.shippingAddresses,
  });
  const save = async () => {
    setBusy(true);
    try {
      if (form.id) await api.put(`/customers/${form.id}`, payload(form)); else await api.post('/customers', payload(form));
      setForm(null); ok('Data customer disimpan.'); await reload();
    } catch (e) { bad(e.message); } finally { setBusy(false); }
  };
  const act = async (c, path, body, text) => {
    setBusy(true);
    try { await api.post(`/customers/${c.id}/${path}`, body); ok(text); await reload(); setDetail(null); } catch (e) { bad(e.message); } finally { setBusy(false); }
  };
  const setStatus = (c, status) => {
    const note = window.prompt(`Alasan mengubah status menjadi "${status}" (wajib):`, '');
    if (note === null) return;
    act(c, 'status', { status, note }, 'Status customer diperbarui.');
  };
  const del = async (c) => {
    if (!window.confirm(`Hapus customer ${c.name}?`)) return;
    try { await api.del(`/customers/${c.id}`); ok('Customer dihapus.'); await reload(); } catch (e) { bad(e.message); }
  };
  const setShip = (i, patch) => setForm({ ...form, shippingAddresses: form.shippingAddresses.map((a, idx) => (idx === i ? { ...a, ...patch } : (patch.default ? { ...a, default: false } : a))) });
  const editable = (c) => ['draft', 'revision', 'rejected', 'active', 'blocked', 'inactive'].includes(c.status);

  return (
    <div data-testid="customer-module">
      <h2 style={{ marginTop: 0 }}>🤝 Customer Management</h2>
      <p style={{ color: '#666', marginTop: 0 }}>Satu sumber data pelanggan: identitas, alamat, pajak, termin, limit kredit, dan status. Pelanggan baru harus lengkap dan disetujui sebelum dipakai di transaksi.</p>
      <Notice msg={msg} onClose={() => setMsg(null)} />
      <button onClick={() => open(null)} style={btn('#28a745')} data-testid="add-customer">+ Pelanggan baru</button>
      <FilterBar q={q} setQ={setQ} status={st} setStatus={setSt} statuses={STATUS} placeholder="Cari kode / nama / kota / NPWP…" />
      {loading ? <p>Memuat…</p> : (
        <div style={{ overflowX: 'auto' }}>
          <table style={tableStyle}>
            <thead><tr><th style={headCell}>Kode</th><th style={headCell}>Nama</th><th style={headCell}>Kota / wilayah</th><th style={headCell}>Pajak</th><th style={headCell}>Termin</th><th style={headCell}>Limit kredit</th><th style={headCell}>Status</th><th style={headCell}>Aksi</th></tr></thead>
            <tbody>
              {rows.map((c) => (
                <tr key={c.id} data-testid={`customer-row-${c.code}`}>
                  <td style={cell}>{c.code || '-'}</td>
                  <td style={cell}><b>{c.name}</b><div style={{ fontSize: '11px', color: '#777' }}>{c.contactPerson} {c.phone}</div></td>
                  <td style={cell}>{c.city || '-'}{c.region ? ` / ${c.region}` : ''}</td>
                  <td style={cell}>{c.taxStatus === 'pkp' ? 'PKP' : c.taxStatus === 'non_pkp' ? 'Non-PKP' : '-'}{c.npwp ? <div style={{ fontSize: '11px' }}>{c.npwp}</div> : null}</td>
                  <td style={cell}>{c.paymentTermDays ?? '-'} hari</td>
                  <td style={{ ...cell, textAlign: 'right' }}>{Number(c.creditLimit) > 0 ? rupiah(c.creditLimit) : 'Tanpa batas'}</td>
                  <td style={cell}><PStatus status={c.status} /></td>
                  <td style={cell}>
                    <button onClick={() => setDetail(c)} style={btn('#17a2b8')} data-testid={`detail-${c.code}`}>Detail</button>
                    {editable(c) && <button onClick={() => open(c)} style={btn('#ffc107', '#000')}>Ubah</button>}
                    {['draft', 'revision', 'rejected'].includes(c.status) && <button disabled={busy} onClick={() => act(c, 'submit', {}, 'Customer diajukan.')} style={btn('#28a745')} data-testid={`submit-${c.code}`}>Ajukan</button>}
                    <button onClick={() => del(c)} style={btn('#dc3545')}>Hapus</button>
                  </td>
                </tr>
              ))}
              {rows.length === 0 && <tr><td style={cell} colSpan={8}>Tidak ada customer.</td></tr>}
            </tbody>
          </table>
        </div>
      )}

      {form && (
        <Modal title={form.id ? `Ubah customer ${form.code || ''}` : 'Pelanggan baru'} onClose={() => setForm(null)}>
          {dups.block.length > 0 && <div style={{ background: '#f8d7da', color: '#721c24', padding: '8px 12px', borderRadius: '4px', marginBottom: '8px' }} data-testid="dup-block"><b>Kemungkinan duplikasi (tidak dapat disimpan):</b> {dups.block.join('; ')}</div>}
          {dups.warn.length > 0 && <div style={{ background: '#fff3cd', color: '#856404', padding: '8px 12px', borderRadius: '4px', marginBottom: '8px' }} data-testid="dup-warn"><b>Perhatian:</b> {dups.warn.join('; ')}</div>}
          <Grid>
            <FormField label="Tipe"><select value={form.type} onChange={(e) => setForm({ ...form, type: e.target.value })} style={inputStyle}><option value="company">Perusahaan</option><option value="individual">Perorangan</option></select></FormField>
            <FormField label="Nama *" basis="40%"><input value={form.name} onChange={(e) => setForm({ ...form, name: e.target.value })} onBlur={() => checkDup(form)} style={inputStyle} data-testid="cust-name" /></FormField>
            <FormField label="Kontak person"><input value={form.contactPerson} onChange={(e) => setForm({ ...form, contactPerson: e.target.value })} style={inputStyle} /></FormField>
            <FormField label="Telepon"><input value={form.phone} onChange={(e) => setForm({ ...form, phone: e.target.value })} onBlur={() => checkDup(form)} style={inputStyle} data-testid="cust-phone" /></FormField>
            <FormField label="Email"><input value={form.email} onChange={(e) => setForm({ ...form, email: e.target.value })} onBlur={() => checkDup(form)} style={inputStyle} /></FormField>
            <FormField label="Wilayah"><input value={form.region} onChange={(e) => setForm({ ...form, region: e.target.value })} style={inputStyle} placeholder="mis. Jawa Timur" /></FormField>
            <FormField label="Segmen"><input value={form.segment} onChange={(e) => setForm({ ...form, segment: e.target.value })} style={inputStyle} placeholder="mis. Retail / Grosir" /></FormField>
            <FormField label="Sales penanggung jawab"><input value={form.salesName} onChange={(e) => setForm({ ...form, salesName: e.target.value })} style={inputStyle} /></FormField>
          </Grid>
          <h4 style={{ margin: '8px 0' }}>Alamat penagihan</h4>
          <Grid>
            <FormField label="Alamat *" basis="60%"><input value={form.address} onChange={(e) => setForm({ ...form, address: e.target.value })} style={inputStyle} data-testid="cust-address" /></FormField>
            <FormField label="Kota *"><input value={form.city} onChange={(e) => setForm({ ...form, city: e.target.value })} style={inputStyle} data-testid="cust-city" /></FormField>
          </Grid>
          <h4 style={{ margin: '8px 0' }}>Pajak & pembayaran</h4>
          <Grid>
            <FormField label="Status pajak *"><select value={form.taxStatus} onChange={(e) => setForm({ ...form, taxStatus: e.target.value })} style={inputStyle} data-testid="cust-tax"><option value="">— pilih —</option><option value="pkp">PKP</option><option value="non_pkp">Non-PKP</option></select></FormField>
            <FormField label={`NPWP${form.taxStatus === 'pkp' ? ' *' : ''}`}><input value={form.npwp} onChange={(e) => setForm({ ...form, npwp: e.target.value })} onBlur={() => checkDup(form)} style={inputStyle} data-testid="cust-npwp" /></FormField>
            <FormField label="Termin (hari)"><input type="number" min="0" value={form.paymentTermDays} disabled={!mgr && !!form.id} onChange={(e) => setForm({ ...form, paymentTermDays: e.target.value })} style={inputStyle} /></FormField>
            <FormField label="Limit kredit (0 = tanpa batas)"><input type="number" min="0" value={form.creditLimit} disabled={!mgr && !!form.id} onChange={(e) => setForm({ ...form, creditLimit: e.target.value })} style={inputStyle} data-testid="cust-credit" /></FormField>
          </Grid>
          {!mgr && form.id && <div style={{ fontSize: '12px', color: '#777' }}>Limit kredit dan termin pada pelanggan yang sudah ada hanya dapat diubah Manager/Admin.</div>}
          <h4 style={{ margin: '8px 0' }}>Alamat pengiriman</h4>
          {form.shippingAddresses.map((a, i) => (
            <div key={i} style={{ border: '1px solid #ddd', borderRadius: '6px', padding: '8px', marginBottom: '8px' }}>
              <Grid>
                <FormField label="Label" basis="18%"><input value={a.label} onChange={(e) => setShip(i, { label: e.target.value })} style={inputStyle} placeholder="Gudang / Toko" /></FormField>
                <FormField label="Penerima" basis="22%"><input value={a.recipient} onChange={(e) => setShip(i, { recipient: e.target.value })} style={inputStyle} /></FormField>
                <FormField label="Telepon" basis="18%"><input value={a.phone} onChange={(e) => setShip(i, { phone: e.target.value })} style={inputStyle} /></FormField>
                <FormField label="Alamat *" basis="40%"><input value={a.address} onChange={(e) => setShip(i, { address: e.target.value })} style={inputStyle} /></FormField>
                <FormField label="Kota" basis="18%"><input value={a.city} onChange={(e) => setShip(i, { city: e.target.value })} style={inputStyle} /></FormField>
              </Grid>
              <label style={{ fontSize: '13px' }}><input type="checkbox" checked={a.default} onChange={(e) => setShip(i, { default: e.target.checked })} /> Alamat pengiriman utama</label>
              <button onClick={() => setForm({ ...form, shippingAddresses: form.shippingAddresses.filter((_, idx) => idx !== i) })} style={{ ...btn('#dc3545'), marginLeft: '12px' }}>Hapus</button>
            </div>
          ))}
          <button onClick={() => setForm({ ...form, shippingAddresses: [...form.shippingAddresses, blankShip()] })} style={btn('#17a2b8')}>+ Alamat pengiriman</button>
          <FormField label="Catatan" basis="100%"><textarea value={form.notes} onChange={(e) => setForm({ ...form, notes: e.target.value })} style={{ ...inputStyle, minHeight: '56px' }} /></FormField>
          <div style={{ marginTop: '12px' }}>
            <button disabled={busy || dups.block.length > 0} onClick={save} style={btn('#28a745')} data-testid="save-customer">Simpan</button>
            <button onClick={() => setForm(null)} style={btn('#6c757d')}>Batal</button>
          </div>
        </Modal>
      )}

      {detail && (() => {
        const c = customers.find((x) => x.id === detail.id) || detail;
        return (
          <Modal title={`${c.code || ''} — ${c.name}`} onClose={() => setDetail(null)}>
            <Grid>
              <KV label="Status"><PStatus status={c.status} /></KV><KV label="Tipe">{c.type === 'individual' ? 'Perorangan' : 'Perusahaan'}</KV>
              <KV label="Kontak">{[c.contactPerson, c.phone, c.email].filter(Boolean).join(' · ')}</KV>
              <KV label="Alamat penagihan">{[c.address, c.city].filter(Boolean).join(', ')}</KV>
              <KV label="Pajak">{c.taxStatus === 'pkp' ? 'PKP' : c.taxStatus === 'non_pkp' ? 'Non-PKP' : '-'} {c.npwp}</KV>
              <KV label="Termin">{c.paymentTermDays} hari</KV><KV label="Limit kredit">{Number(c.creditLimit) > 0 ? rupiah(c.creditLimit) : 'Tanpa batas'}</KV>
              <KV label="Wilayah / segmen">{[c.region, c.segment].filter(Boolean).join(' / ')}</KV><KV label="Sales">{c.salesName}</KV>
            </Grid>
            {(c.duplicateWarnings || []).length > 0 && <div style={{ background: '#fff3cd', padding: '8px 12px', borderRadius: '4px', marginBottom: '8px' }}>Catatan duplikasi: {c.duplicateWarnings.join('; ')}</div>}
            {c.statusNote && <p style={{ fontSize: '13px' }}>Catatan status: {c.statusNote}</p>}
            <h4>Alamat pengiriman</h4>
            {(c.shippingAddresses || []).length === 0 ? <p style={{ color: '#777' }}>Belum ada (memakai alamat penagihan).</p> : (
              <ul style={{ marginTop: 0 }}>{c.shippingAddresses.map((a, i) => <li key={i}>{a.default ? '★ ' : ''}<b>{a.label || 'Alamat'}</b> — {a.address}{a.city ? `, ${a.city}` : ''} {a.recipient ? `(${a.recipient} ${a.phone || ''})` : ''}</li>)}</ul>
            )}
            <ApprovalPanel type="customer" doc={c} role={role} onDone={async (m) => { ok(m); await reload(); }} onError={bad} />
            <div style={{ margin: '10px 0' }}>
              {mgr && c.status === 'active' && <><button onClick={() => setStatus(c, 'blocked')} style={btn('#dc3545')} data-testid="block-btn">Blokir</button><button onClick={() => setStatus(c, 'inactive')} style={btn('#6c757d')}>Nonaktifkan</button></>}
              {mgr && c.status === 'blocked' && <><button onClick={() => setStatus(c, 'active')} style={btn('#28a745')}>Buka blokir</button><button onClick={() => setStatus(c, 'inactive')} style={btn('#6c757d')}>Nonaktifkan</button></>}
              {mgr && c.status === 'inactive' && <button onClick={() => setStatus(c, 'active')} style={btn('#28a745')}>Aktifkan kembali</button>}
            </div>
            <HistoryTable history={c.history} />
          </Modal>
        );
      })()}
    </div>
  );
}
