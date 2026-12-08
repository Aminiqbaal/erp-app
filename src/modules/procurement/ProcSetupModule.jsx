import React, { useState, useEffect, useCallback } from 'react';
import { api } from '../../api';
import { TabBar } from '../../components/hrShared';
import { useData, Notice, Grid, FormField, btn, inputStyle, rupiah, cell, headCell, tableStyle, normRole } from './procShared';

export default function ProcSetupModule({ role }) {
  const r = normRole(role);
  const admin = r === 'admin' || r === 'super_admin';
  const [tab, setTab] = useState('cc');
  return (
    <div>
      <h2 style={{ marginTop: 0 }}>🛠️ Anggaran & Aturan Approval</h2>
      <p style={{ color: '#666' }}>Pengaturan cost center, anggaran tahunan, alur approval berdasarkan nominal/kategori/cost center, dan kebijakan pembelian.{!admin && ' (Hanya Admin yang dapat mengubah.)'}</p>
      <TabBar tabs={[['cc', 'Cost center'], ['budget', 'Anggaran tahunan'], ['rules', 'Aturan approval'], ['policy', 'Kebijakan']]} value={tab} onChange={setTab} />
      {tab === 'cc' && <CostCenters admin={admin} />}
      {tab === 'budget' && <Budgets admin={admin} />}
      {tab === 'rules' && <Rules admin={admin} />}
      {tab === 'policy' && <Policy admin={admin} />}
    </div>
  );
}

function CostCenters({ admin }) {
  const ccs = useData('/cost-centers');
  const users = useData('/procurement/users');
  const empty = { code: '', name: '', department: '', ownerUid: '', active: true, notes: '' };
  const [form, setForm] = useState(empty);
  const [editing, setEditing] = useState(null);
  const [msg, setMsg] = useState(null);
  const save = async () => {
    try {
      if (editing) await api.put(`/cost-centers/${editing}`, form); else await api.post('/cost-centers', form);
      setForm(empty); setEditing(null); await ccs.reload(); setMsg({ type: 'ok', text: 'Cost center tersimpan.' });
    } catch (e) { setMsg({ type: 'err', text: e.message }); }
  };
  const del = async (c) => {
    if (!window.confirm(`Hapus cost center ${c.code}?`)) return;
    try { await api.del(`/cost-centers/${c.id}`); await ccs.reload(); } catch (e) { setMsg({ type: 'err', text: e.message }); }
  };
  return (
    <div>
      <Notice msg={msg} onClose={() => setMsg(null)} />
      {admin && (
        <div style={{ background: '#f9f9f9', padding: '12px', border: '1px solid #ddd', borderRadius: '6px', marginBottom: '12px' }}>
          <Grid>
            <FormField label="Kode *" basis="14%"><input value={form.code} onChange={(e) => setForm({ ...form, code: e.target.value })} style={inputStyle} data-testid="cc-code" /></FormField>
            <FormField label="Nama *" basis="26%"><input value={form.name} onChange={(e) => setForm({ ...form, name: e.target.value })} style={inputStyle} data-testid="cc-name" /></FormField>
            <FormField label="Departemen" basis="18%"><input value={form.department} onChange={(e) => setForm({ ...form, department: e.target.value })} style={inputStyle} /></FormField>
            <FormField label="Pemilik anggaran (approver)" basis="26%">
              <select value={form.ownerUid} onChange={(e) => setForm({ ...form, ownerUid: e.target.value })} style={inputStyle} data-testid="cc-owner">
                <option value="">— tanpa pemilik (fallback Manager) —</option>
                {users.data.map((u) => <option key={u.uid} value={u.uid}>{u.name || u.email} ({u.role})</option>)}
              </select>
            </FormField>
            <FormField label="Aktif" basis="8%"><input type="checkbox" checked={form.active} onChange={(e) => setForm({ ...form, active: e.target.checked })} /></FormField>
          </Grid>
          <button onClick={save} style={btn('#007bff')} data-testid="save-cc">{editing ? 'Perbarui' : 'Tambah cost center'}</button>
          {editing && <button onClick={() => { setEditing(null); setForm(empty); }} style={btn('#6c757d')}>Batal</button>}
        </div>
      )}
      <table style={tableStyle}>
        <thead><tr>{['Kode', 'Nama', 'Departemen', 'Pemilik anggaran', 'Status', ''].map((h) => <th key={h} style={headCell}>{h}</th>)}</tr></thead>
        <tbody>
          {ccs.data.map((c) => (
            <tr key={c.id} data-testid={`cc-row-${c.code}`}>
              <td style={cell}><b>{c.code}</b></td><td style={cell}>{c.name}</td><td style={cell}>{c.department || '-'}</td><td style={cell}>{c.ownerName || '-'}</td><td style={cell}>{c.active === false ? 'Nonaktif' : 'Aktif'}</td>
              <td style={cell}>{admin && <><button onClick={() => { setEditing(c.id); setForm({ code: c.code, name: c.name, department: c.department || '', ownerUid: c.ownerUid || '', active: c.active !== false, notes: c.notes || '' }); }} style={btn('#17a2b8')}>Ubah</button><button onClick={() => del(c)} style={btn('#dc3545')}>Hapus</button></>}</td>
            </tr>
          ))}
          {ccs.data.length === 0 && <tr><td colSpan={6} style={{ ...cell, textAlign: 'center', color: '#888' }}>Belum ada cost center.</td></tr>}
        </tbody>
      </table>
    </div>
  );
}

function Budgets({ admin }) {
  const ccs = useData('/cost-centers');
  const [year, setYear] = useState(new Date().getFullYear());
  const [rows, setRows] = useState({});
  const [edit, setEdit] = useState({});
  const [msg, setMsg] = useState(null);
  const load = useCallback(async () => {
    try {
      const list = await api.get(`/budgets?year=${year}`);
      setRows(Object.fromEntries(list.map((b) => [b.costCenterId, b]))); setEdit({});
    } catch (e) { setMsg({ type: 'err', text: e.message }); }
  }, [year]);
  useEffect(() => { load(); }, [load]);
  const save = async (c) => {
    try { await api.put(`/budgets/${c.id}/${year}`, { amount: Number(edit[c.id]), notes: '' }); await load(); setMsg({ type: 'ok', text: `Anggaran ${c.code} ${year} tersimpan.` }); } catch (e) { setMsg({ type: 'err', text: e.message }); }
  };
  const del = async (c) => { try { await api.del(`/budgets/${c.id}/${year}`); await load(); } catch (e) { setMsg({ type: 'err', text: e.message }); } };
  return (
    <div>
      <Notice msg={msg} onClose={() => setMsg(null)} />
      <label>Tahun anggaran <input type="number" value={year} onChange={(e) => setYear(Number(e.target.value))} style={{ padding: '6px', width: '90px' }} data-testid="setup-year" /></label>
      <table style={{ ...tableStyle, marginTop: '10px' }}>
        <thead><tr>{['Cost center', 'Anggaran tahun ini', 'Ubah', ''].map((h) => <th key={h} style={headCell}>{h}</th>)}</tr></thead>
        <tbody>
          {ccs.data.filter((c) => c.active !== false).map((c) => (
            <tr key={c.id} data-testid={`bud-row-${c.code}`}>
              <td style={cell}><b>{c.code}</b> — {c.name}</td>
              <td style={{ ...cell, textAlign: 'right' }}>{rows[c.id] ? rupiah(rows[c.id].amount) : <i style={{ color: '#a71d2a' }}>belum ditetapkan</i>}</td>
              <td style={cell}>{admin && <><input type="number" min="0" placeholder="nominal" value={edit[c.id] ?? ''} onChange={(e) => setEdit({ ...edit, [c.id]: e.target.value })} style={{ padding: '6px', width: '170px' }} data-testid={`bud-input-${c.code}`} /> <button disabled={edit[c.id] === undefined || edit[c.id] === ''} onClick={() => save(c)} style={btn('#28a745')} data-testid={`bud-save-${c.code}`}>Simpan</button></>}</td>
              <td style={cell}>{admin && rows[c.id] && <button onClick={() => del(c)} style={btn('#dc3545')}>Hapus</button>}</td>
            </tr>
          ))}
        </tbody>
      </table>
    </div>
  );
}

const DOC_LABEL = { pr: 'Purchase Requisition', po: 'Purchase Order', rfq: 'Pemenang RFQ', gr: 'Goods Receipt', invoice: 'Purchase Invoice', supplier: 'Kualifikasi Supplier', shipplan: 'Rencana Pengiriman', forecast: 'Demand Forecast', stockdoc: 'Transaksi Stock In/Out', transfer: 'Transfer Antar-Gudang', stockcount: 'Penyesuaian Stock Opname', replen: 'Usulan Replenishment', campaign: 'Kampanye', bireport: 'Laporan Keuangan', project: 'Proyek', pmbudget: 'Anggaran Proyek', pmchange: 'Change Request Proyek', pmalloc: 'Alokasi Sumber Daya', customer: 'Aktivasi Customer', quotation: 'Quotation', so: 'Sales Order', sreturn: 'Retur Penjualan', creditnote: 'Credit Note Penjualan' };
const APPROVERS = { manager: 'Manager', admin: 'Admin', super_admin: 'Super Admin', budget_owner: 'Pemilik Anggaran' };

function Rules({ admin }) {
  const rules = useData('/approval-rules');
  const ccs = useData('/cost-centers');
  const empty = { docType: 'po', name: '', minAmount: 0, maxAmount: 0, costCenterId: '', category: '', steps: ['manager'], active: true };
  const [form, setForm] = useState(empty);
  const [editing, setEditing] = useState(null);
  const [msg, setMsg] = useState(null);
  const save = async () => {
    try {
      const body = { ...form, minAmount: Number(form.minAmount), maxAmount: Number(form.maxAmount) };
      if (editing) await api.put(`/approval-rules/${editing}`, body); else await api.post('/approval-rules', body);
      setForm(empty); setEditing(null); await rules.reload(); setMsg({ type: 'ok', text: 'Aturan tersimpan.' });
    } catch (e) { setMsg({ type: 'err', text: e.message }); }
  };
  const del = async (x) => { if (window.confirm('Hapus aturan ini?')) { try { await api.del(`/approval-rules/${x.id}`); await rules.reload(); } catch (e) { setMsg({ type: 'err', text: e.message }); } } };
  const setStep = (i, v) => setForm({ ...form, steps: form.steps.map((s, idx) => (idx === i ? v : s)) });
  return (
    <div>
      <Notice msg={msg} onClose={() => setMsg(null)} />
      <p style={{ fontSize: '13px', color: '#555' }}>Aturan paling spesifik (cost center + kategori) dipakai lebih dulu, lalu batas nominal terbesar yang sesuai. Tanpa aturan, berlaku bawaan sistem (PR/PO &lt; Rp 25 jt: Manager; ≥ 25 jt: + Admin; PO ≥ 100 jt: + Super Admin).</p>
      {admin && (
        <div style={{ background: '#f9f9f9', padding: '12px', border: '1px solid #ddd', borderRadius: '6px', marginBottom: '12px' }}>
          <Grid>
            <FormField label="Jenis dokumen" basis="18%"><select value={form.docType} onChange={(e) => setForm({ ...form, docType: e.target.value })} style={inputStyle} data-testid="rule-type">{Object.entries(DOC_LABEL).map(([k, v]) => <option key={k} value={k}>{v}</option>)}</select></FormField>
            <FormField label="Nama aturan *" basis="22%"><input value={form.name} onChange={(e) => setForm({ ...form, name: e.target.value })} style={inputStyle} data-testid="rule-name" /></FormField>
            <FormField label="Nominal minimum" basis="15%"><input type="number" min="0" value={form.minAmount} onChange={(e) => setForm({ ...form, minAmount: e.target.value })} style={inputStyle} data-testid="rule-min" /></FormField>
            <FormField label="Nominal maksimum (0 = tanpa batas)" basis="18%"><input type="number" min="0" value={form.maxAmount} onChange={(e) => setForm({ ...form, maxAmount: e.target.value })} style={inputStyle} data-testid="rule-max" /></FormField>
            <FormField label="Cost center (opsional)" basis="22%"><select value={form.costCenterId} onChange={(e) => setForm({ ...form, costCenterId: e.target.value })} style={inputStyle}><option value="">Semua</option>{ccs.data.map((c) => <option key={c.id} value={c.id}>{c.code}</option>)}</select></FormField>
            <FormField label="Kategori (opsional)" basis="18%"><input value={form.category} onChange={(e) => setForm({ ...form, category: e.target.value })} style={inputStyle} /></FormField>
          </Grid>
          <b style={{ fontSize: '13px' }}>Urutan approver</b>
          <div style={{ display: 'flex', gap: '8px', flexWrap: 'wrap', margin: '6px 0' }}>
            {form.steps.map((s, i) => (
              <span key={i}>
                {i + 1}. <select value={s} onChange={(e) => setStep(i, e.target.value)} style={{ padding: '5px' }} data-testid={`rule-step-${i}`}>{Object.entries(APPROVERS).map(([k, v]) => <option key={k} value={k}>{v}</option>)}</select>
                {form.steps.length > 1 && <button onClick={() => setForm({ ...form, steps: form.steps.filter((_, x) => x !== i) })} style={{ ...btn('#dc3545'), marginLeft: '3px' }}>×</button>}
              </span>
            ))}
            {form.steps.length < 5 && <button onClick={() => setForm({ ...form, steps: [...form.steps, 'admin'] })} style={btn('#17a2b8')} data-testid="rule-add-step">+ Tahap</button>}
          </div>
          <label><input type="checkbox" checked={form.active} onChange={(e) => setForm({ ...form, active: e.target.checked })} /> Aktif</label>
          <div style={{ marginTop: '8px' }}>
            <button onClick={save} style={btn('#007bff')} data-testid="save-rule">{editing ? 'Perbarui aturan' : 'Tambah aturan'}</button>
            {editing && <button onClick={() => { setEditing(null); setForm(empty); }} style={btn('#6c757d')}>Batal</button>}
          </div>
        </div>
      )}
      <table style={tableStyle}>
        <thead><tr>{['Dokumen', 'Aturan', 'Rentang nominal', 'Cost center', 'Kategori', 'Alur approval', 'Aktif', ''].map((h) => <th key={h} style={headCell}>{h}</th>)}</tr></thead>
        <tbody>
          {rules.data.map((x) => (
            <tr key={x.id}>
              <td style={cell}>{DOC_LABEL[x.docType]}</td><td style={cell}>{x.name}</td>
              <td style={cell}>{rupiah(x.minAmount)} – {x.maxAmount > 0 ? rupiah(x.maxAmount) : '∞'}</td>
              <td style={cell}>{ccs.data.find((c) => c.id === x.costCenterId)?.code || 'Semua'}</td><td style={cell}>{x.category || 'Semua'}</td>
              <td style={cell}>{(x.steps || []).map((s) => APPROVERS[s] || s).join(' → ')}</td><td style={cell}>{x.active === false ? 'Tidak' : 'Ya'}</td>
              <td style={cell}>{admin && <><button onClick={() => { setEditing(x.id); setForm({ docType: x.docType, name: x.name, minAmount: x.minAmount, maxAmount: x.maxAmount, costCenterId: x.costCenterId || '', category: x.category || '', steps: x.steps, active: x.active !== false }); }} style={btn('#17a2b8')}>Ubah</button><button onClick={() => del(x)} style={btn('#dc3545')}>Hapus</button></>}</td>
            </tr>
          ))}
          {rules.data.length === 0 && <tr><td colSpan={8} style={{ ...cell, textAlign: 'center', color: '#888' }}>Belum ada aturan khusus — memakai alur bawaan sistem.</td></tr>}
        </tbody>
      </table>
    </div>
  );
}

function Policy({ admin }) {
  const [s, setS] = useState(null);
  const [msg, setMsg] = useState(null);
  useEffect(() => { api.get('/procurement/settings').then(setS).catch((e) => setMsg({ type: 'err', text: e.message })); }, []);
  if (!s) return <Notice msg={msg} onClose={() => setMsg(null)} />;
  const num = (k) => (e) => setS({ ...s, [k]: e.target.value === '' ? '' : Number(e.target.value) });
  const save = async () => {
    try { setS(await api.put('/procurement/settings', { ...s, requiredSupplierDocs: (Array.isArray(s.requiredSupplierDocs) ? s.requiredSupplierDocs : String(s.requiredSupplierDocs).split(',')).map((x) => x.trim()).filter(Boolean) })); setMsg({ type: 'ok', text: 'Kebijakan tersimpan.' }); } catch (e) { setMsg({ type: 'err', text: e.message }); }
  };
  const d = !admin;
  const docs = Array.isArray(s.requiredSupplierDocs) ? s.requiredSupplierDocs.join(', ') : s.requiredSupplierDocs;
  return (
    <div>
      <Notice msg={msg} onClose={() => setMsg(null)} />
      <Grid>
        <FormField label="Kebijakan anggaran tidak cukup" basis="30%">
          <select disabled={d} value={s.budgetMode} onChange={(e) => setS({ ...s, budgetMode: e.target.value })} style={inputStyle} data-testid="pol-budget">
            <option value="block">Blokir pengajuan</option><option value="warn">Peringatan saja</option><option value="exception">Wajib pengecualian + approval Admin</option>
          </select>
        </FormField>
        <FormField label="Minimal supplier diundang pada RFQ" basis="22%"><input disabled={d} type="number" min="1" max="20" value={s.minInvitedSuppliers} onChange={num('minInvitedSuppliers')} style={inputStyle} /></FormField>
        <FormField label="Ambang approval pemenang RFQ (Rp)" basis="22%"><input disabled={d} type="number" min="0" value={s.rfqApprovalThreshold} onChange={num('rfqApprovalThreshold')} style={inputStyle} /></FormField>
        <FormField label="PO wajib dikonfirmasi supplier" basis="22%"><label><input disabled={d} type="checkbox" checked={!!s.poConfirmationRequired} onChange={(e) => setS({ ...s, poConfirmationRequired: e.target.checked })} /> Ya</label></FormField>
        <FormField label="Approval penerimaan barang" basis="22%">
          <select disabled={d} value={s.grApproval} onChange={(e) => setS({ ...s, grApproval: e.target.value })} style={inputStyle}><option value="exceptions">Hanya bila ada exception</option><option value="always">Selalu</option><option value="never">Tidak pernah</option></select>
        </FormField>
        <FormField label="Toleransi kelebihan penerimaan (%)" basis="22%"><input disabled={d} type="number" min="0" max="100" value={s.grTolerancePct} onChange={num('grTolerancePct')} style={inputStyle} /></FormField>
        <FormField label="Mode matching invoice" basis="22%">
          <select disabled={d} value={s.matchingMode} onChange={(e) => setS({ ...s, matchingMode: e.target.value })} style={inputStyle}><option value="3way">3 arah (PO + GR + Invoice)</option><option value="2way">2 arah (PO + Invoice)</option></select>
        </FormField>
        <FormField label="Toleransi selisih harga (%)" basis="22%"><input disabled={d} type="number" min="0" max="100" value={s.priceTolerancePct} onChange={num('priceTolerancePct')} style={inputStyle} /></FormField>
        <FormField label="Toleransi selisih pajak (Rp)" basis="22%"><input disabled={d} type="number" min="0" value={s.taxTolerance} onChange={num('taxTolerance')} style={inputStyle} /></FormField>
        <FormField label="Invoice ≥ nilai ini wajib approval (Rp)" basis="26%"><input disabled={d} type="number" min="0" value={s.invoiceApprovalThreshold} onChange={num('invoiceApprovalThreshold')} style={inputStyle} /></FormField>
        {[['weightPrice', 'Bobot harga'], ['weightQuality', 'Bobot kualitas'], ['weightLeadTime', 'Bobot lead time'], ['weightTerms', 'Bobot termin']].map(([k, l]) => (
          <FormField key={k} label={`Evaluasi RFQ — ${l}`} basis="14%"><input disabled={d} type="number" min="0" value={s[k]} onChange={num(k)} style={inputStyle} /></FormField>
        ))}
        <FormField label="Jeda evaluasi supplier (hari)" basis="18%"><input disabled={d} type="number" min="1" value={s.evalIntervalDays} onChange={num('evalIntervalDays')} style={inputStyle} /></FormField>
        <FormField label="Dokumen legal wajib supplier (pisahkan koma)" basis="100%"><input disabled={d} value={docs} onChange={(e) => setS({ ...s, requiredSupplierDocs: e.target.value })} style={inputStyle} data-testid="pol-docs" /></FormField>
      </Grid>
      {admin && <button onClick={save} style={btn('#007bff')} data-testid="save-policy">Simpan kebijakan</button>}
    </div>
  );
}
